package webui

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Amraa1/plugyard/internal/charger"
	"github.com/Amraa1/plugyard/internal/charger/ocpp16/csmstest"
	"github.com/Amraa1/plugyard/internal/control"
	"github.com/Amraa1/plugyard/internal/datadir"
	"github.com/Amraa1/plugyard/internal/ev"
	"github.com/Amraa1/plugyard/internal/model"
	"github.com/Amraa1/plugyard/internal/ocpp/v16"
	"github.com/Amraa1/plugyard/internal/site"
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
	srv := NewServer("127.0.0.1:7080", Management(nil))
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

	srv := NewServer("127.0.0.1:7081", Management(nil))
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

func TestInventoryEventsTrackTransactionOutage(t *testing.T) {
	dir, err := os.MkdirTemp("", "py")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	t.Setenv(datadir.Env, dir)

	csms := csmstest.Start(t)
	m := &model.Model{
		Vendor: "Acme", Name: "Wallbox", Firmware: "1.0",
		Connectors: []model.Connector{{ID: 1, Type: "Type2", MaxPower: 7400}},
		Config:     map[string]string{},
		OnEvFull:   model.OnEvFullStop,
		StartOn:    model.StartOnTap,
	}
	s, err := site.New(site.Config{
		Name:   "North",
		Timing: charger.Timing{CallTimeout: 2 * time.Second, Tick: 10 * time.Millisecond},
	}, []site.Member{{ID: "CP-1", Name: "charger", Model: m, CSMS: charger.CSMS{URL: csms.URL()}}})
	if err != nil {
		t.Fatal(err)
	}
	runCtx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		_ = s.Run(runCtx, nil)
		close(done)
	}()
	defer func() {
		cancel()
		<-done
	}()
	csms.WaitForCalls(t, "CP-1", v16.ActionStatusNotification, 1)
	controlServer, err := control.Serve(dir, s, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer controlServer.Close()

	srv := NewServer("127.0.0.1:7082", Management(nil))
	defer srv.Close()
	httpServer := httptest.NewUnstartedServer(srv)
	httpServer.Start()
	defer httpServer.Close()
	srv.addr = strings.TrimPrefix(httpServer.URL, "http://")
	_, key := readLaunch(t, srv)
	token := srv.exchange(key)

	openStream := func() (*http.Response, *bufio.Scanner) {
		request, requestErr := http.NewRequest(http.MethodGet, httpServer.URL+"/_ui/events", nil)
		if requestErr != nil {
			t.Fatal(requestErr)
		}
		request.Header.Set("Authorization", "Bearer "+token)
		request.Header.Set("Accept", "text/event-stream")
		response, requestErr := httpServer.Client().Do(request)
		if requestErr != nil {
			t.Fatal(requestErr)
		}
		return response, bufio.NewScanner(response.Body)
	}
	first, firstScanner := openStream()
	defer first.Body.Close()
	second, secondScanner := openStream()
	defer second.Body.Close()

	readSnapshot := func(scanner *bufio.Scanner) {
		event, data := "", ""
		for scanner.Scan() {
			line := scanner.Text()
			if strings.HasPrefix(line, "event: ") {
				event = strings.TrimPrefix(line, "event: ")
			}
			if strings.HasPrefix(line, "data: ") {
				data = strings.TrimPrefix(line, "data: ")
			}
			if line == "" && event == "snapshot" {
				if !strings.Contains(data, `"CP-1"`) {
					t.Fatalf("snapshot missing CP-1: %s", data)
				}
				return
			}
		}
		t.Fatal("missing SSE snapshot")
	}
	readSnapshot(firstScanner)
	readSnapshot(secondScanner)

	client, err := control.Probe(context.Background(), dir, "North")
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	soc := 0.5
	results, err := client.Exec(context.Background(), control.ExecRequest{
		ChargePointIDs: []string{"CP-1"}, Action: control.ActionPlug, Connector: 1, EV: ev.Overrides{SoC: &soc},
	})
	if err != nil || len(results) != 1 || !results[0].OK {
		t.Fatalf("plug = %+v, %v", results, err)
	}
	results, err = client.Exec(context.Background(), control.ExecRequest{
		ChargePointIDs: []string{"CP-1"}, Action: control.ActionTap, Connector: 1, Tag: "TAG-A",
	})
	if err != nil || len(results) != 1 || !results[0].OK {
		t.Fatalf("tap = %+v, %v", results, err)
	}
	csms.WaitForCalls(t, "CP-1", v16.ActionStartTransaction, 1)

	results, err = client.Exec(context.Background(), control.ExecRequest{
		ChargePointIDs: []string{"CP-1"}, Action: control.ActionOffline, For: time.Hour,
	})
	if err != nil || len(results) != 1 || !results[0].OK {
		t.Fatalf("offline = %+v, %v", results, err)
	}

	waitForOffline := func(scanner *bufio.Scanner) {
		event, data := "", ""
		deadline := time.After(5 * time.Second)
		for {
			select {
			case <-deadline:
				t.Fatal("timed out waiting for offline inventory event")
			default:
			}
			if !scanner.Scan() {
				t.Fatal("SSE stream ended before offline inventory event")
			}
			line := scanner.Text()
			if strings.HasPrefix(line, "event: ") {
				event = strings.TrimPrefix(line, "event: ")
			}
			if strings.HasPrefix(line, "data: ") {
				data = strings.TrimPrefix(line, "data: ")
			}
			if line == "" && event == "inventory" && strings.Contains(data, `"connection":"offline"`) {
				return
			}
		}
	}
	waitForOffline(firstScanner)
	waitForOffline(secondScanner)

	results, err = client.Exec(context.Background(), control.ExecRequest{
		ChargePointIDs: []string{"CP-1"}, Action: control.ActionOnline,
	})
	if err != nil || len(results) != 1 || !results[0].OK {
		t.Fatalf("online = %+v, %v", results, err)
	}

	waitForOnline := func(scanner *bufio.Scanner) {
		event, data := "", ""
		// A charger reconnects after the command has returned, so this can take
		// until the next reading of the inventory, five seconds later.
		deadline := time.After(15 * time.Second)
		for {
			select {
			case <-deadline:
				t.Fatal("timed out waiting for recovered inventory event")
			default:
			}
			if !scanner.Scan() {
				t.Fatal("SSE stream ended before recovered inventory event")
			}
			line := scanner.Text()
			if strings.HasPrefix(line, "event: ") {
				event = strings.TrimPrefix(line, "event: ")
			}
			if strings.HasPrefix(line, "data: ") {
				data = strings.TrimPrefix(line, "data: ")
			}
			if line == "" && event == "inventory" && strings.Contains(data, `"connection":"online"`) {
				return
			}
		}
	}
	waitForOnline(firstScanner)
	waitForOnline(secondScanner)

	states, err := client.Chargers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, state := range states {
		if state.ChargePointID == "CP-1" {
			if state.Connection != "online" {
				t.Fatalf("recovered connection = %q", state.Connection)
			}
			if len(state.Connectors) == 0 || !state.Connectors[0].TransactionRunning {
				t.Fatal("transaction ended after network recovery")
			}
			return
		}
	}
	t.Fatal("CP-1 missing after network recovery")
}

// A site cannot be read for a moment while its process opens the database.
func TestInventoryLooksAgainAtASiteItCouldNotRead(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(datadir.Env, dir)
	db, err := store.Open(dir, "north")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Apply(store.Change{Put: []store.Charger{{ID: "CP-1", Name: "visitor"}}}); err != nil {
		t.Fatal(err)
	}
	db.Close()
	path := store.Path(dir, "north")
	if err := os.Rename(path, path+".away"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("not yet"), 0o600); err != nil {
		t.Fatal(err)
	}
	live := Management(nil).(*inventoryManagement).live
	sites, err := live.refresh(t.Context())
	if err != nil || len(sites) != 1 || sites[0].Name != "" {
		t.Fatalf("first reading = %+v, %v", sites, err)
	}
	if err := os.Rename(path+".away", path); err != nil {
		t.Fatal(err)
	}
	name := func() string {
		live.mu.Lock()
		defer live.mu.Unlock()
		return live.sites[0].Name
	}
	for deadline := time.Now().Add(3 * time.Second); name() != "north"; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the site was not read again")
		}
	}
}
