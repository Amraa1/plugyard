package webui

import (
	"bufio"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Amraa1/plugyard/internal/datadir"
	"github.com/Amraa1/plugyard/internal/store"
)

func TestInventoryBoundary(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(datadir.Env, dir)
	db, err := store.Open(dir, "north")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	err = db.Apply(store.Change{Put: []store.Charger{{ID: "CP-1", Name: "visitor", Spec: store.Spec{CSMSURL: "wss://private:private@csms.example.org:443/private?private#private"}}}})
	if err != nil {
		t.Fatal(err)
	}
	srv := NewServer("127.0.0.1:7080", Management())
	defer srv.Close()
	_, key := readLaunch(t, srv)
	token := srv.exchange(key)
	for _, test := range []struct {
		path, method, auth string
		status             int
	}{
		{"_ui/inventory", "GET", "", 401}, {"_ui/inventory", "GET", token, 200}, {"_ui/inventory", "POST", token, 405}, {"v1/inventory", "GET", token, 404}, {"mcp", "GET", token, 404},
	} {
		r := httptest.NewRequest(test.method, srv.URL()+test.path, nil)
		r.Header.Set("Origin", strings.TrimSuffix(srv.URL(), "/"))
		if test.auth != "" {
			r.Header.Set("Authorization", "Bearer "+test.auth)
		}
		w := httptest.NewRecorder()
		srv.ServeHTTP(w, r)
		body := w.Body.String()
		if w.Code != test.status || strings.Contains(body, "private") || strings.Contains(body, "CP-1") != (test.status == 200) {
			t.Errorf("%s %s got %d, expected %d, or unsafe response", test.method, test.path, w.Code, test.status)
		}
		if test.status == 200 && !strings.Contains(body, "wss://csms.example.org:443") {
			t.Error("missing sanitized endpoint")
		}
	}
}

func TestInventoryEventsSnapshotAndReconnect(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(datadir.Env, dir)
	db, err := store.Open(dir, "north")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.Apply(store.Change{Put: []store.Charger{{ID: "CP-1", Name: "visitor", Spec: store.Spec{CSMSURL: "ws://localhost:9001/private"}}}}); err != nil {
		t.Fatal(err)
	}

	srv := NewServer("127.0.0.1:7081", Management())
	defer srv.Close()
	_, key := readLaunch(t, srv)
	token := srv.exchange(key)

	httpServer := httptest.NewUnstartedServer(srv)
	httpServer.Start()
	defer httpServer.Close()
	srv.addr = strings.TrimPrefix(httpServer.URL, "http://")

	request, err := http.NewRequest(http.MethodGet, httpServer.URL+"/_ui/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Accept", "text/event-stream")
	response, err := httpServer.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("events status = %d, want 200", response.StatusCode)
	}
	if response.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatalf("events content type = %q", response.Header.Get("Content-Type"))
	}

	scanner := bufio.NewScanner(response.Body)
	deadline := time.After(3 * time.Second)
	var event, data string
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "event: ") {
			event = strings.TrimPrefix(line, "event: ")
		}
		if strings.HasPrefix(line, "data: ") {
			data = strings.TrimPrefix(line, "data: ")
		}
		if line == "" && event != "" {
			break
		}
		select {
		case <-deadline:
			t.Fatal("timed out waiting for initial inventory snapshot")
		default:
		}
	}
	if event != "snapshot" || !strings.Contains(data, `"name":"north"`) || !strings.Contains(data, `"CP-1"`) {
		t.Fatalf("first event = %q data = %q", event, data)
	}

	if err := db.Apply(store.Change{Put: []store.Charger{{ID: "CP-2", Name: "visitor two", Spec: store.Spec{CSMSURL: "ws://localhost:9002/private"}}}}); err != nil {
		t.Fatal(err)
	}
	refresh, err := http.NewRequest(http.MethodGet, httpServer.URL+"/_ui/inventory", nil)
	if err != nil {
		t.Fatal(err)
	}
	refresh.Header.Set("Authorization", "Bearer "+token)
	refresh.Header.Set("Origin", httpServer.URL)
	refreshResult, err := httpServer.Client().Do(refresh)
	if err != nil {
		t.Fatal(err)
	}
	refreshResult.Body.Close()
	if refreshResult.StatusCode != http.StatusOK {
		t.Fatalf("inventory refresh status = %d, want 200", refreshResult.StatusCode)
	}

	event, data = "", ""
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "event: ") {
			event = strings.TrimPrefix(line, "event: ")
		}
		if strings.HasPrefix(line, "data: ") {
			data = strings.TrimPrefix(line, "data: ")
		}
		if line == "" && event != "" {
			break
		}
	}
	if event != "inventory" || !strings.Contains(data, `"name":"north"`) || !strings.Contains(data, `"CP-2"`) {
		t.Fatalf("incremental event = %q data = %q", event, data)
	}
}
