package cli

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Amraa1/plugyard/internal/ocpp/ocppj"
	"github.com/coder/websocket"
)

// A charger created in the browser starts with either protocol, and the
// command line sees and controls it.
func TestUICreatesChargersWithBothProtocols(t *testing.T) {
	useTempDataDir(t)
	t.Setenv(asCLIEnv, "1")
	connected := make(chan string, 16)
	csms := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"ocpp1.6", "ocpp2.0.1"}})
		if err != nil {
			return
		}
		connected <- ws.Subprotocol() + " " + r.URL.Path
		conn := ocppj.NewConn(ws, ocppj.Options{Handler: func(context.Context, string, json.RawMessage) (any, *ocppj.CallError) {
			return map[string]any{"status": "Accepted", "currentTime": time.Now().UTC(), "interval": 60}, nil
		}})
		<-conn.Done()
	}))
	t.Cleanup(csms.Close)
	address := "ws" + strings.TrimPrefix(csms.URL, "http") + "/ocpp"

	origin, session := openUI(t)
	post := func(path, body string) (int, string) {
		r, _ := http.NewRequest(http.MethodPost, origin+path, strings.NewReader(body))
		r.Header.Set("Origin", origin)
		r.Header.Set("Authorization", "Bearer "+session)
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			return 0, err.Error()
		}
		defer res.Body.Close()
		text, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(text)
	}

	for id, protocol := range map[string]string{"CP-16": "1.6", "CP-201": "2.0.1"} {
		form := `{"id":"` + id + `","csmsUrl":"` + address + `","model":"ac-22-` + protocol + `","start":true}`
		t.Cleanup(func() { run("stop", id) })
		// Asking twice must not make a second instance.
		started := make(chan bool, 2)
		for range 2 {
			go func() {
				status, text := post("/_ui/chargers", form)
				ok := status == http.StatusOK && strings.Contains(text, `"started"`)
				// The later one may find the charger already running.
				if !ok && (status != http.StatusConflict || !strings.Contains(text, "already running")) {
					t.Errorf("%s: %d %s", id, status, text)
				}
				started <- ok
			}()
		}
		if a, b := <-started, <-started; !a && !b {
			t.Fatalf("%s did not start", id)
		}
		mustRun(t, "wait", id, "online", "--timeout", "10s")
		if got, want := <-connected, "ocpp"+protocol+" /ocpp/"+id; got != want {
			t.Errorf("connected as %q, want %q", got, want)
		}
	}
	if len(connected) != 0 {
		t.Errorf("an extra connection: %s", <-connected)
	}
	if out := mustRun(t, "ps"); strings.Count(out, "online") != 2 {
		t.Errorf("ps: %s", out)
	}
	mustRun(t, "stop", "CP-16")
	mustRun(t, "stop", "CP-201")
}

// openUI runs the Web UI and opens a browser session on it.
func openUI(t *testing.T) (origin, session string) {
	t.Helper()
	var out, stderr syncBuffer
	exit := make(chan int, 1)
	go func() { exit <- RunContext(t.Context(), []string{"ui", "--no-open"}, &out, &stderr) }()
	t.Cleanup(func() {
		run("ui", "stop")
		<-exit
	})
	link := regexp.MustCompile(`file://\S+\.html`)
	eventually(t, "the UI prints its launch file", func() bool { return link.MatchString(out.String()) })
	u, err := url.Parse(link.FindString(out.String()))
	if err != nil {
		t.Fatal(err)
	}
	path := u.Path
	if runtime.GOOS == "windows" {
		path = strings.TrimPrefix(path, "/")
	}
	page, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	launch := regexp.MustCompile(`(http://[^/"]+)/#launch=([^"]+)"`).FindSubmatch(page)
	if launch == nil {
		t.Fatal("the launch file names no address")
	}
	r, _ := http.NewRequest(http.MethodPost, string(launch[1])+"/_ui/session", nil)
	r.Header.Set("Origin", string(launch[1]))
	r.Header.Set("Authorization", "Bearer "+string(launch[2]))
	res, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	token, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("session: %d %v", res.StatusCode, err)
	}
	return string(launch[1]), string(token)
}
