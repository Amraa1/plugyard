package webui

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/Amraa1/plugyard/internal/control"
	"github.com/Amraa1/plugyard/internal/datadir"
	"github.com/Amraa1/plugyard/internal/store"
)

// process stands in for the process of a running site and records what it is
// asked to do.
type process struct {
	name     string
	protocol int
	chargers string
	inspect  map[string]any
	power    func(control.PowerRequest) []control.ExecResult
	exec     func(control.ExecRequest) []control.ExecResult
	speed    float64
	// run is the run that was asked for, runs what the site lists and
	// follow how its run r1 goes.
	run          control.RunRequest
	runs, follow string

	mu    sync.Mutex
	asked []string
}

func (p *process) requests() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return strings.Join(p.asked, " ")
}

// lifecycleTab is a browser tab in an environment with these running sites.
func lifecycleTab(t *testing.T, sites ...*process) (tab, string) {
	t.Helper()
	b := openTab(t, t.TempDir())
	// Unix sockets need a short path.
	dir, err := os.MkdirTemp("", "py")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	t.Setenv(datadir.Env, dir)
	for _, p := range sites {
		if p.protocol == 0 {
			p.protocol = control.ProtocolVersion
		}
		listener, err := net.Listen("unix", control.SocketPath(dir, p.name))
		if err != nil {
			t.Fatal(err)
		}
		srv := &http.Server{Handler: p}
		t.Cleanup(func() { srv.Close() })
		go srv.Serve(listener)
	}
	return b, dir
}

func (p *process) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/v1/info":
		json.NewEncoder(w).Encode(control.Info{Site: p.name, Protocol: p.protocol, Chargers: 2, Speed: p.speed})
	case "/v1/chargers":
		fmt.Fprintf(w, p.chargers, p.name)
	case "/v1/inspect":
		json.NewEncoder(w).Encode(p.inspect)
	case "/v1/power":
		var req control.PowerRequest
		json.NewDecoder(r.Body).Decode(&req)
		p.mu.Lock()
		p.asked = append(p.asked, fmt.Sprintf("%s:%s:%t", req.Op, strings.Join(req.ChargePointIDs, "+"), req.Force))
		p.mu.Unlock()
		json.NewEncoder(w).Encode(p.power(req))
	case "/v1/exec":
		var req control.ExecRequest
		json.NewDecoder(r.Body).Decode(&req)
		p.mu.Lock()
		p.asked = append(p.asked, fmt.Sprintf("%s:%s:%d/%d:%s", req.Action, strings.Join(req.ChargePointIDs, "+"), req.EVSE, req.Connector, req.Tag))
		p.mu.Unlock()
		json.NewEncoder(w).Encode(p.exec(req))
	case "/v1/runs":
		if r.Method == http.MethodPost {
			json.NewDecoder(r.Body).Decode(&p.run)
			json.NewEncoder(w).Encode(control.Run{ID: "r1", Site: p.name, Scenario: p.run.Scenario, Status: control.RunActive, Speed: p.run.Speed})
			return
		}
		fmt.Fprint(w, p.runs)
	case "/v1/runs/r1":
		fmt.Fprint(w, p.follow)
	case "/v1/runs/r1/cancel":
		p.asked = append(p.asked, "cancel r1")
		fmt.Fprint(w, `{"id":"r1","status":"cancelled"}`)
	case "/v1/runs/gone":
		http.Error(w, control.ErrNoRun.Error(), http.StatusGone)
	default:
		http.NotFound(w, r)
	}
}

func (b tab) send(path, body string, status int) map[string]any {
	b.t.Helper()
	res := b.do(http.MethodPost, path, body)
	text, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != status {
		b.t.Fatalf("%s %s: %d %s %v, want %d", path, body, res.StatusCode, text, err, status)
	}
	var got map[string]any
	if err := json.Unmarshal(text, &got); err != nil {
		b.t.Fatalf("%s: %v", text, err)
	}
	return got
}

const twoChargers = `[{"site":"%[1]s","chargePointId":"CP-1","powered":true,"connectors":[{"evse":1,"connector":1,"state":"suspended","transactionRunning":true}]},{"site":"%[1]s","chargePointId":"CP-2","powered":true}]`

func TestPowerReachesOnlyTheNamedChargers(t *testing.T) {
	north := &process{name: "North", chargers: twoChargers, power: func(control.PowerRequest) []control.ExecResult {
		return []control.ExecResult{
			{ChargePointID: "CP-1", OK: true, Message: "stopped"},
			{ChargePointID: "CP-2", Message: `cannot reach "wss://user:secret@csms.example.org/private?token=secret"`},
		}
	}}
	south := &process{name: "South", chargers: twoChargers}
	b, _ := lifecycleTab(t, north, south)

	got := b.send("/_ui/chargers/power",
		`{"op":"stop","chargers":[{"site":"North","id":"CP-1"},{"site":"North","id":"CP-2"}]}`, http.StatusOK)
	expect(t, got["results"], `[
		{"site":"North","id":"CP-1","outcome":"succeeded","message":"stopped"},
		{"site":"North","id":"CP-2","outcome":"rejected","message":"cannot reach \"wss://csms.example.org\""}]`)
	if north.requests() != "stop:CP-1+CP-2:false" || south.requests() != "" {
		t.Errorf("North was asked %q, South %q", north.requests(), south.requests())
	}
}

func TestInventoryNamesActiveTransactions(t *testing.T) {
	b, _ := lifecycleTab(t, &process{name: "North", chargers: twoChargers})
	body, _ := io.ReadAll(b.do(http.MethodGet, "/_ui/inventory", "").Body)
	if text := string(body); strings.Count(text, `"transaction":true`) != 1 || !strings.Contains(text, `"unsaved":true`) {
		t.Errorf("inventory lacks the transaction or that nothing is saved: %s", text)
	}
}

func TestPowerRefusals(t *testing.T) {
	north := &process{name: "North", chargers: twoChargers}
	b, _ := lifecycleTab(t, north)
	for _, test := range []struct {
		path, body, kind string
		status           int
	}{
		{"chargers/power", `{"op":"stop","chargers":[{"site":"North","id":"CP-*"}]}`, "not_found", 404},
		{"chargers/power", `{"op":"stop","chargers":[{"site":"South","id":"CP-1"}]}`, "not_found", 404},
		{"chargers/power", `{"op":"stop","chargers":[{"id":"CP-1"}]}`, "invalid_request", 400},
		{"chargers/power", `{"op":"stop","chargers":[]}`, "invalid_request", 400},
		{"chargers/power", `{"op":"explode","chargers":[{"site":"North","id":"CP-1"}]}`, "invalid_request", 400},
		{"chargers/power", `CP-1`, "invalid_request", 400},
		{"sites/power", `{"op":"restart","site":"North"}`, "invalid_request", 400},
		{"sites/power", `{"op":"stop"}`, "invalid_request", 400},
		{"sites/power", `{"op":"start","site":"North"}`, "conflict", 409},
		{"sites/power", `{"op":"start","site":"South"}`, "not_found", 404},
	} {
		if got := b.send("/_ui/"+test.path, test.body, test.status); got["kind"] != test.kind || got["message"] == "" {
			t.Errorf("%s %s: %v, want kind %s", test.path, test.body, got, test.kind)
		}
	}
	if north.requests() != "" {
		t.Errorf("a refused request reached the site: %s", north.requests())
	}
}

func TestLifecycleLeavesOtherVersionsAlone(t *testing.T) {
	old := &process{name: "Old", protocol: control.ProtocolVersion - 1, chargers: twoChargers}
	b, dir := lifecycleTab(t, old)
	db, err := store.Open(dir, "Old")
	if err != nil {
		t.Fatal(err)
	}
	db.Close()
	for _, request := range []struct{ path, body string }{
		{"chargers/power", `{"op":"restart","chargers":[{"site":"Old","id":"CP-1"}]}`},
		{"sites/power", `{"op":"stop","site":"Old"}`},
		{"sites/power", `{"op":"remove","site":"Old","reset":true}`},
	} {
		got := b.send("/_ui/"+request.path, request.body, http.StatusConflict)
		if got["kind"] != "version_conflict" || !strings.Contains(fmt.Sprint(got["message"]), "different version") {
			t.Errorf("%s: %v", request.body, got)
		}
	}
	if old.requests() != "" || !store.Exists(dir, "Old") {
		t.Errorf("the site was changed: asked %q, saved %t", old.requests(), store.Exists(dir, "Old"))
	}
}

func TestRemoveForcesOnlyTheChargersAskedFor(t *testing.T) {
	north := &process{name: "North", chargers: twoChargers}
	b, _ := lifecycleTab(t, north)
	b.send("/_ui/chargers/power", `{"op":"rm","chargers":[{"site":"North","id":"CP-1","force":true},{"site":"North","id":"CP-2"}]}`, 200)
	if got := north.requests(); got != "rm:CP-2:false rm:CP-1:true" {
		t.Errorf("asked %q", got)
	}
}

func TestRemoveSiteKeepsSavedStateUnlessReset(t *testing.T) {
	b, dir := lifecycleTab(t)
	for _, name := range []string{"North", "South"} {
		db, err := store.Open(dir, name)
		if err != nil {
			t.Fatal(err)
		}
		err = db.Apply(store.Change{Put: []store.Charger{{ID: "CP-1", Name: name}}})
		db.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
	expect(t, b.send("/_ui/sites/power", `{"op":"stop","site":"North"}`, 200), `{"result":"already_stopped"}`)
	expect(t, b.send("/_ui/sites/power", `{"op":"remove","site":"North"}`, 200), `{"result":"removed"}`)
	if !store.Exists(dir, "North") {
		t.Fatal("taking the site down deleted its saved state")
	}
	if got := b.send("/_ui/sites/power", `{"op":"start","site":"North"}`, 409); got["kind"] != "conflict" {
		t.Errorf("starting a site that is down: %v", got)
	}
	expect(t, b.send("/_ui/sites/power", `{"op":"remove","site":"North","reset":true}`, 200), `{"result":"removed"}`)
	if store.Exists(dir, "North") || !store.Exists(dir, "South") {
		t.Error("a reset must delete the saved state of that site only")
	}
}
