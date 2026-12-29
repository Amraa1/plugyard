package webui

import (
	"bufio"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Amraa1/plugyard/internal/datadir"
	"github.com/Amraa1/plugyard/internal/preferences"
	"github.com/Amraa1/plugyard/internal/workspace"
)

// tab is a browser tab with a session on a UI server.
type tab struct {
	t      *testing.T
	client *http.Client
	origin string
	token  string
}

// openTab serves the preferences in dir from a UI that wanted port 7455.
func openTab(t *testing.T, dir string) tab {
	t.Helper()
	t.Setenv(datadir.Env, t.TempDir())
	// Keep the workspace out of the real home folder.
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	listener := httptest.NewUnstartedServer(nil)
	srv := NewServer(listener.Listener.Addr().String(), Management(&Preferences{
		Store: preferences.Open(dir), Port: 7457, PreferredPort: 7455,
	}))
	listener.Config.Handler = srv
	listener.Start()
	t.Cleanup(func() { srv.Close(); listener.Close() })
	_, key := readLaunch(t, srv)
	return tab{t, listener.Client(), listener.URL, srv.exchange(key)}
}

func (b tab) do(method, path, body string) *http.Response {
	b.t.Helper()
	r, err := http.NewRequest(method, b.origin+path, strings.NewReader(body))
	if err != nil {
		b.t.Fatal(err)
	}
	r.Header.Set("Origin", b.origin)
	if b.token != "" {
		r.Header.Set("Authorization", "Bearer "+b.token)
	}
	res, err := b.client.Do(r)
	if err != nil {
		b.t.Fatal(err)
	}
	b.t.Cleanup(func() { res.Body.Close() })
	return res
}

func (b tab) preferences(method, body string, status int) map[string]any {
	b.t.Helper()
	res := b.do(method, "/_ui/preferences", body)
	text, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != status {
		b.t.Fatalf("%s %s: %d %s %v, want %d", method, body, res.StatusCode, text, err, status)
	}
	var got map[string]any
	if status < 300 || status == http.StatusUnprocessableEntity {
		if err := json.Unmarshal(text, &got); err != nil {
			b.t.Fatalf("%s: %v", text, err)
		}
	}
	return got
}

func expect(t *testing.T, got any, want string) {
	t.Helper()
	var value any
	// The default workspace depends on the home folder.
	want = strings.ReplaceAll(want, `"/w"`, quote(workspace.DefaultRoot()))
	if err := json.Unmarshal([]byte(want), &value); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, value) {
		t.Errorf("got %v, want %v", got, value)
	}
}

const defaults = `{"theme":"system","sidebar":"expanded","port":7455,"csmsUrl":"","protocol":"1.6","chargerView":"table","guide":"offered","tags":[],"evs":[],"workspace":"/w"}`

func TestPreferencesPersist(t *testing.T) {
	dir := t.TempDir()
	b := openTab(t, dir)
	got := b.preferences("GET", "", 200)
	expect(t, got["values"], defaults)
	expect(t, got["server"], `{"port":7457,"preferredPort":7455}`)
	b.preferences("PATCH", `{"theme":"dark","csmsUrl":"wss://csms.example.org/ocpp"}`, 200)
	b.preferences("PATCH", `{"port":8080,"protocol":"2.0.1","sidebar":"collapsed"}`, 200)

	b = openTab(t, dir) // A new server reads what the last one saved.
	const saved = `{"theme":"dark","sidebar":"collapsed","port":8080,"csmsUrl":"wss://csms.example.org/ocpp","protocol":"2.0.1","chargerView":"table","guide":"offered","tags":[],"evs":[],"workspace":"/w"}`
	expect(t, b.preferences("GET", "", 200)["values"], saved)
	got = b.preferences("PATCH", `{"port":null,"csmsUrl":null}`, 200)
	expect(t, got["values"], `{"theme":"dark","sidebar":"collapsed","port":7455,"csmsUrl":"","protocol":"2.0.1","chargerView":"table","guide":"offered","tags":[],"evs":[],"workspace":"/w"}`)
}

func TestPreferencesRejected(t *testing.T) {
	b := openTab(t, t.TempDir())
	for _, test := range []struct{ change, errors string }{
		{`{"csmsUrl":"http://csms.example.org"}`, `{"csmsUrl":"scheme"}`},
		{`{"csmsUrl":"ws://user:secret@csms.example.org/ocpp"}`, `{"csmsUrl":"userinfo"}`},
		{`{"csmsUrl":"ws://csms.example.org/ocpp?token=1"}`, `{"csmsUrl":"query"}`},
		{`{"csmsUrl":"ws://csms.example.org/ocpp#"}`, `{"csmsUrl":"query"}`},
		{`{"csmsUrl":"ws:///ocpp"}`, `{"csmsUrl":"url"}`},
		{`{"port":0}`, `{"port":"port"}`},
		{`{"port":65536}`, `{"port":"port"}`},
		{`{"port":"8080"}`, `{"port":"port"}`},
		{`{"theme":"blue","protocol":"1.5"}`, `{"theme":"choice","protocol":"choice"}`},
		{`{"colour":"red"}`, `{"colour":"unknown"}`},
		{`{"theme":"dark","port":-1}`, `{"port":"port"}`},
	} {
		expect(t, b.preferences("PATCH", test.change, 422)["errors"], test.errors)
	}
	b.preferences("PATCH", `[]`, 400)
	expect(t, b.preferences("GET", "", 200)["values"], defaults)
	b.token = ""
	b.preferences("GET", "", 401)
	b.preferences("PATCH", `{"theme":"dark"}`, 401)
}

func TestPreferencesFileFromElsewhere(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "preferences.json")
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	b := openTab(t, dir)

	// A newer version may know more fields and more themes.
	write(`{"theme":"sepia","port":8080,"density":{"rows":"compact"}}`)
	got := b.preferences("GET", "", 200)
	expect(t, got["values"], strings.Replace(defaults, "7455", "8080", 1))
	expect(t, got["damaged"], `false`)
	b.preferences("PATCH", `{"protocol":"2.0.1"}`, 200)
	text, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var file any
	if err := json.Unmarshal(text, &file); err != nil {
		t.Fatal(err)
	}
	expect(t, file, `{"theme":"sepia","port":8080,"density":{"rows":"compact"},"protocol":"2.0.1"}`)

	for i, broken := range []string{`{"theme":"dark"`, `null`} {
		write(broken)
		got = b.preferences("GET", "", 200)
		expect(t, got["values"], defaults)
		expect(t, got["damaged"], `true`)
		expect(t, b.preferences("PATCH", `{"theme":"light"}`, 200)["damaged"], `false`)
		backups, _ := filepath.Glob(filepath.Join(dir, "preferences.damaged-*.json"))
		if len(backups) != i+1 {
			t.Fatalf("backups %v, want %d", backups, i+1)
		}
		if kept, err := os.ReadFile(backups[i]); err != nil || string(kept) != broken {
			t.Errorf("backup %q %v, want %q", kept, err, broken)
		}
	}
}

// A file that cannot be read may be intact, so nothing may replace it.
func TestPreferencesUnreadable(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "preferences.json")
	if err := os.Mkdir(path, 0700); err != nil {
		t.Fatal(err)
	}
	b := openTab(t, dir)
	b.preferences("GET", "", 500)
	b.preferences("PATCH", `{"theme":"dark"}`, 500)
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 || entries[0].Name() != "preferences.json" {
		t.Errorf("files changed: %v %v", entries, err)
	}
}

func TestPreferencesReachOtherTabs(t *testing.T) {
	b := openTab(t, t.TempDir())
	stream := b.do("GET", "/_ui/events", "")
	scanner := bufio.NewScanner(stream.Body)
	next := func() map[string]any {
		t.Helper()
		found := false
		for scanner.Scan() {
			line := scanner.Text()
			if line == "event: preferences" {
				found = true
			}
			if data, ok := strings.CutPrefix(line, "data: "); ok && found {
				var got map[string]any
				if err := json.Unmarshal([]byte(data), &got); err != nil {
					t.Fatal(err)
				}
				return got
			}
		}
		t.Fatal("the stream ended")
		return nil
	}
	first := next()
	expect(t, first["values"], defaults)
	b.preferences("PATCH", `{"theme":"dark"}`, 200)
	second := next()
	expect(t, second["values"], strings.Replace(defaults, "system", "dark", 1))
	if second["revision"].(float64) <= first["revision"].(float64) {
		t.Errorf("revision went from %v to %v", first["revision"], second["revision"])
	}
}

func TestPageAddresses(t *testing.T) {
	b := openTab(t, t.TempDir())
	for path, status := range map[string]int{
		"/": 200, "/create": 200, "/chargers": 200, "/chargers/Depot/CP-1": 200, "/chargers/Depot%20A/CP%2F1": 200,
		"/chargers/": 404, "/chargers/Depot": 404, "/chargers/Depot/": 404, "/chargers/Depot/CP-1/x": 404, "/preferences": 200, "/help": 200,
		"/settings": 404, "/help/": 404, "/preferences/x": 404, "/index.html": 404,
	} {
		res := b.do("GET", path, "")
		if res.StatusCode != status {
			t.Errorf("%s: %d, want %d", path, res.StatusCode, status)
		}
		if status == 200 && !strings.HasPrefix(res.Header.Get("Content-Type"), "text/html") {
			t.Errorf("%s is %s", path, res.Header.Get("Content-Type"))
		}
	}
}
