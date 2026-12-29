package webui

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Amraa1/plugyard/internal/control"
)

func TestAPartOfAScenarioRunsAgainstOneSite(t *testing.T) {
	yard := &process{name: "Yard", chargers: twoChargers, speed: 5}
	depot := &process{name: "Depot", chargers: twoChargers}
	b, _ := lifecycleTab(t, yard, depot)
	path := b.send("/_ui/scenarios", `{"name":"Rush"}`, http.StatusOK)["path"].(string)
	body := `{"path":` + quote(path) + `,"text":` + quote(rush)

	run := b.send("/_ui/runs", body+`,"site":"Yard","from":2,"failFast":true}`, http.StatusOK)
	if run["id"] != "r1" || run["site"] != "Yard" {
		t.Errorf("run: %v", run)
	}
	got := yard.run
	if got.Scenario != "Rush" || len(got.Steps) != 1 || got.Steps[0].Number != 2 || got.Base != 90*time.Second || got.Speed != 5 || !got.FailFast {
		t.Errorf("asked: %+v", got)
	}
	b.send("/_ui/runs", body+`,"site":"Yard","speed":60}`, http.StatusOK)
	if got := yard.run; len(got.Steps) != 2 || got.Base != 0 || got.Speed != 60 || got.FailFast {
		t.Errorf("asked: %+v", got)
	}
	if len(depot.run.Steps) != 0 {
		t.Errorf("the other site was asked: %+v", depot.run)
	}

	yard.run = control.RunRequest{}
	b.send("/_ui/runs", body+`,"site":"Yard","from":2,"to":1}`, http.StatusBadRequest)
	b.send("/_ui/runs", body+`,"site":"Yard","speed":-1}`, http.StatusBadRequest)
	b.send("/_ui/runs", body+`,"site":""}`, http.StatusBadRequest)
	b.send("/_ui/runs", body+`,"site":"Gone"}`, http.StatusNotFound)
	b.send("/_ui/runs", `{"path":`+quote(path)+`,"text":"name: a","site":"Yard"}`, http.StatusUnprocessableEntity)
	if len(yard.run.Steps) != 0 {
		t.Errorf("a refused run was started: %+v", yard.run)
	}
}

func TestRunsAreListedFollowedAndCancelled(t *testing.T) {
	yard := &process{name: "Yard", chargers: twoChargers,
		runs: `[{"id":"old","status":"finished","startedAt":"2026-01-01T00:00:00Z"},{"id":"r1","status":"running","startedAt":"2026-01-02T00:00:00Z"}]`,
		follow: `{"run":{"id":"r1","status":"running"}}` + "\n" +
			`{"step":{"number":1,"results":[{"chargePointId":"A","ok":false,"message":"no answer from wss://me:secret@host/x"}]}}` + "\n" +
			`{"run":{"id":"r1","status":"finished"}}` + "\n"}
	// This site is of a version that knows no runs.
	b, _ := lifecycleTab(t, yard, &process{name: "Old", protocol: control.ProtocolVersion - 1, chargers: twoChargers})
	runs := b.get("/_ui/runs")["runs"].([]any)
	if len(runs) != 2 || runs[0].(map[string]any)["id"] != "r1" || runs[1].(map[string]any)["id"] != "old" {
		t.Errorf("runs: %v", runs)
	}

	res := b.do(http.MethodGet, "/_ui/runs/Yard/r1", "")
	text, _ := io.ReadAll(res.Body)
	const start = "event: run\ndata: {\"id\":\"r1\""
	if got := string(text); res.StatusCode != http.StatusOK || got[:len(start)] != start || !containsAll(got, "event: step\n", "no answer from wss://host", `"status":"finished"`) || strings.Contains(got, "secret") {
		t.Errorf("%d %s", res.StatusCode, got)
	}
	if res := b.do(http.MethodGet, "/_ui/runs/Yard/gone", ""); res.StatusCode != http.StatusNotFound {
		t.Errorf("a run that is gone: %d", res.StatusCode)
	}

	if run := b.send("/_ui/runs/Yard/r1/cancel", `{}`, http.StatusOK); run["status"] != "cancelled" || len(yard.asked) != 1 {
		t.Errorf("%v %v", run, yard.asked)
	}
}

func containsAll(text string, parts ...string) bool {
	for _, part := range parts {
		if !strings.Contains(text, part) {
			return false
		}
	}
	return true
}
