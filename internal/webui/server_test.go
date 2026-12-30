package webui

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func readLaunch(t *testing.T, s *Server) (path, token string) {
	t.Helper()
	link, err := s.LaunchFile("")
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(link)
	if err != nil || u.Scheme != "file" || u.Host != "" || u.Fragment != "" || u.RawQuery != "" {
		t.Fatal("expected a local file URL")
	}
	path = filepath.FromSlash(u.Path)
	if runtime.GOOS == "windows" {
		path = strings.TrimPrefix(path, `\`)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Fatalf("insecure launch file mode %v", info.Mode())
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	_, tail, found := strings.Cut(string(data), s.URL()+"#launch=")
	token, _, end := strings.Cut(tail, `"`)
	if !found || !end || len(token) < 20 || strings.Contains(link, token) {
		t.Fatal("missing or exposed launch credential")
	}
	return path, token
}

func TestManagementBoundary(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewUnstartedServer(nil)
	addr := server.Listener.Addr().String()
	if !server.Listener.Addr().(*net.TCPAddr).IP.IsLoopback() {
		t.Fatal("expected loopback")
	}
	s := NewServer(addr, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("Authorization") != "" {
			t.Error("credential reached management handler")
		}
		w.WriteHeader(http.StatusAccepted)
	}))
	defer s.Close()
	server.Config.Handler = s
	server.Start()
	defer server.Close()
	if s.URL() != server.URL+"/" {
		t.Fatal("unexpected status URL")
	}
	request := func(method, path, host, origin, token, site string, want int) string {
		t.Helper()
		r, err := http.NewRequest(method, server.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		r.Host = host
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		if site != "" {
			r.Header.Set("Sec-Fetch-Site", site)
		}
		res, err := server.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != want {
			t.Fatalf("%s %s: status %d, want %d", method, path, res.StatusCode, want)
		}
		if res.Header.Get("Access-Control-Allow-Origin") != "" || res.Header.Get("Cache-Control") != "no-store" || res.Header.Get("Referrer-Policy") != "same-origin" {
			t.Fatal("unsafe browser response headers")
		}
		body, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		if token != "" && strings.Contains(string(body), token) {
			t.Fatal("credential reflected")
		}
		return string(body)
	}
	origin := server.URL
	file, code := readLaunch(t, s)
	const exchange = "/_ui/session"
	request("GET", "/", "foreign.invalid", "", "", "", 403)
	request("GET", "/", addr, "", "", "", 200)
	request("POST", exchange, "foreign.invalid", origin, code, "", 403)
	request("POST", exchange, addr, "", code, "", 403)
	request("POST", exchange, addr, "null", code, "", 403)
	request("POST", exchange, addr, origin, code, "cross-site", 403)
	request("POST", exchange, addr, origin, "", "", 401)
	request("POST", exchange, addr, origin, "unknown", "", 401)
	session := request("POST", exchange, addr, origin, code, "same-origin", 200)
	if len(session) < 20 || session == code {
		t.Fatal("expected separate session credential")
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Error("launch file not removed")
	}
	request("POST", exchange, addr, origin, code, "", 401)
	request("GET", exchange, addr, "", session, "same-origin", 204)
	for _, path := range []string{"/v1/sites", "/mcp", "/assets/../../go.mod", "/assets/%2e%2e/index.html", "/etc/passwd", "/C:/Windows/win.ini"} {
		request("GET", path, addr, "", session, "", 404)
	}
	const action = "/_ui/action"
	request("GET", action, addr, "", "", "", 401)
	request("GET", action, addr, "http://other.invalid", session, "", 403)
	request("GET", action, addr, "", session, "same-site", 403)
	request("POST", action, "localhost", origin, session, "", 403)
	request("POST", action, addr, "", session, "same-origin", 403)
	request("POST", action, addr, origin+"/", session, "", 403)
	request("POST", action, addr, origin, code, "", 401)
	request("POST", action, addr, origin, "", "", 401)
	request("OPTIONS", action, addr, origin, session, "", 405)
	if calls.Load() != 0 {
		t.Fatal("invalid request caused a side effect")
	}
	request("POST", action, addr, origin, session, "same-origin", 202)
	request("GET", action, addr, "", session, "", 202)
	if calls.Load() != 2 {
		t.Fatal("missing authorized calls")
	}
	s.mu.Lock()
	s.sessions[session] = time.Now().Add(-time.Second)
	s.mu.Unlock()
	request("POST", action, addr, origin, session, "", 401)
	if calls.Load() != 2 {
		t.Fatal("expired session caused a side effect")
	}
}

func TestSingleUseAndShutdown(t *testing.T) {
	s := NewServer("127.0.0.1:7455", nil)
	defer s.Close()
	_, token := readLaunch(t, s)
	results := make(chan string, 10)
	for range cap(results) {
		go func() { results <- s.exchange(token) }()
	}
	var count int
	for range cap(results) {
		if <-results != "" {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("issued %d sessions", count)
	}
	file, expired := readLaunch(t, s)
	s.mu.Lock()
	s.launches[expired].expires = time.Now().Add(-time.Second)
	s.mu.Unlock()
	if s.exchange(expired) != "" {
		t.Error("accepted expired launch")
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Error("expired file not removed")
	}
	file, unused := readLaunch(t, s)
	s.Close()
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Error("unused file not removed")
	}
	if s.exchange(unused) != "" || len(s.sessions) != 0 {
		t.Error("session survived shutdown")
	}
	if _, err := s.LaunchFile(""); err == nil {
		t.Error("issued launch after shutdown")
	}
}
