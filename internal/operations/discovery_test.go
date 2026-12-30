package operations_test

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"testing"

	"github.com/Amraa1/plugyard/internal/control"
	"github.com/Amraa1/plugyard/internal/datadir"
	"github.com/Amraa1/plugyard/internal/operations"
)

func socketDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "py")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	t.Setenv(datadir.Env, dir)
	return dir
}

func serve(t *testing.T, dir, site string, handler http.HandlerFunc) {
	t.Helper()
	l, err := net.Listen("unix", control.SocketPath(dir, site))
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: handler}
	t.Cleanup(func() { srv.Close() })
	go srv.Serve(l)
}

func TestDiscoveryRejectsIncompatibleSiteBeforeFiltering(t *testing.T) {
	dir := socketDir(t)
	serve(t, dir, "old", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/info" {
			t.Errorf("unexpected request %s", r.URL.Path)
		}
		json.NewEncoder(w).Encode(control.Info{Site: "old", Protocol: control.ProtocolVersion - 1})
	})
	_, err := operations.Open(t.Context(), "other")
	var conflict *operations.Error
	if !errors.As(err, &conflict) || conflict.Kind != operations.VersionConflict || err.Error() != `site "old" is run by a different version of plugyard; use that version to control it` {
		t.Fatalf("discovery: %v", err)
	}
	if err := operations.DownSite(t.Context(), dir, "old", true); !errors.As(err, &conflict) || conflict.Kind != operations.VersionConflict {
		t.Fatalf("down --reset: %v", err)
	}
}

func TestDownRefusesUnresponsiveSite(t *testing.T) {
	dir := socketDir(t)
	serve(t, dir, "depot", func(w http.ResponseWriter, r *http.Request) { http.Error(w, "busy", http.StatusServiceUnavailable) })
	err := operations.DownSite(t.Context(), dir, "depot", true)
	var failure *operations.Error
	if !errors.As(err, &failure) || failure.Kind != operations.Unavailable {
		t.Fatalf("down --reset: %v", err)
	}
}

func TestScopedInventory(t *testing.T) {
	dir := socketDir(t)
	for _, site := range []string{"north", "south"} {
		serve(t, dir, site, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/v1/info" {
				json.NewEncoder(w).Encode(control.Info{Site: site, Protocol: control.ProtocolVersion})
				return
			}
			json.NewEncoder(w).Encode([]control.ChargerState{})
		})
	}
	s, err := operations.Open(t.Context(), "north")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if got := s.Sites(true); len(got) != 1 || got[0].Site != "north" {
		t.Fatalf("scoped inventory: %+v", got)
	}
}

func TestReadInventoryIsolatesProcesses(t *testing.T) {
	dir := socketDir(t)
	for _, name := range []string{"old", "busy", "north", "south"} {
		serve(t, dir, name, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "GET" {
				t.Errorf("unexpected %s", r.Method)
			}
			switch r.URL.Path {
			case "/v1/info":
				if name == "busy" {
					http.Error(w, "busy", 503)
					return
				}
				version := control.ProtocolVersion
				if name == "old" {
					version--
				}
				json.NewEncoder(w).Encode(control.Info{Site: name, Protocol: version, Chargers: 1})
			case "/v1/chargers":
				if name == "old" {
					t.Error("read incompatible process")
				}
				json.NewEncoder(w).Encode([]map[string]any{{"site": name, "chargePointId": "CP-1", "powered": true, "state": "offline", "connectors": []map[string]any{{"state": "charging"}}}})
			default:
				t.Errorf("unexpected %s", r.URL)
			}
		})
	}
	sites, err := operations.ReadInventory(t.Context())
	if err != nil || len(sites) != 4 {
		t.Fatalf("%+v %v", sites, err)
	}
	counts := map[string]int{}
	for _, s := range sites {
		counts[s.Status]++
		if s.Status == "running" && (len(s.Chargers) != 1 || s.Chargers[0].ID != "CP-1" || s.Chargers[0].Connection != "offline" || s.Chargers[0].Connectors[0].State != "charging") {
			t.Errorf("%+v", s)
		}
	}
	if counts["incompatible"] != 1 || counts["unresponsive"] != 1 || counts["running"] != 2 {
		t.Fatal(counts)
	}
	if _, err := os.Stat(control.SocketPath(dir, "busy")); err != nil {
		t.Fatal(err)
	}
}

// A site can end between being found and being asked for its chargers. The
// other sites must still be listed.
func TestDiscoveryLeavesOutASiteThatEndsMeanwhile(t *testing.T) {
	dir := socketDir(t)
	info := func(w http.ResponseWriter, site string) {
		json.NewEncoder(w).Encode(control.Info{Site: site, Protocol: control.ProtocolVersion})
	}
	l, err := net.Listen("unix", control.SocketPath(dir, "ending"))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	ending := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/info" {
			info(w, "ending")
			return
		}
		l.Close()
		panic(http.ErrAbortHandler)
	})}
	defer ending.Close()
	go ending.Serve(l)
	serve(t, dir, "staying", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/info" {
			info(w, "staying")
			return
		}
		w.Write([]byte("[]"))
	})

	w, err := operations.Open(t.Context(), "")
	if err != nil {
		t.Fatalf("discovery: %v", err)
	}
	defer w.Close()
	if sites := w.RunningSites(); len(sites) != 1 || sites[0].Site != "staying" {
		t.Errorf("running sites = %+v, want staying alone", sites)
	}
}

func TestRunsLeaveOutASiteThatEndsMeanwhile(t *testing.T) {
	dir := socketDir(t)
	l, err := net.Listen("unix", control.SocketPath(dir, "ending"))
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	ending := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/info":
			json.NewEncoder(w).Encode(control.Info{Site: "ending", Protocol: control.ProtocolVersion})
		case "/v1/chargers":
			w.Write([]byte("[]"))
		default:
			l.Close()
			panic(http.ErrAbortHandler)
		}
	})}
	defer ending.Close()
	go ending.Serve(l)

	w, err := operations.Open(t.Context(), "")
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	if runs, err := w.Runs(t.Context()); err != nil || len(runs) != 0 {
		t.Errorf("runs = %+v, %v; want none", runs, err)
	}
}

func TestDiscoveryReportsARunningSiteThatDoesNotAnswer(t *testing.T) {
	dir := socketDir(t)
	serve(t, dir, "depot", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/info" {
			json.NewEncoder(w).Encode(control.Info{Site: "depot", Protocol: control.ProtocolVersion})
			return
		}
		http.Error(w, "busy", http.StatusServiceUnavailable)
	})
	w, err := operations.Open(t.Context(), "")
	var failure *operations.Error
	if !errors.As(err, &failure) || failure.Kind != operations.Unavailable {
		t.Errorf("discovery = %v, want that the site did not answer", err)
	}
	if w != nil {
		w.Close()
	}
}
