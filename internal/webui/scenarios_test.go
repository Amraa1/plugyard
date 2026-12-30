package webui

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const rush = "name: Rush\nsteps:\n" +
	"  - { at: 0s, charger: \"A*\", do: plug, evse: 1 }\n" +
	"  - { at: 1m30s, charger: Z, do: unplug }\n"

func (b tab) scenarios() []any {
	b.t.Helper()
	return b.get("/_ui/scenarios")["scenarios"].([]any)
}

func TestScenariosAreCreatedOpenedAndSaved(t *testing.T) {
	b, _ := lifecycleTab(t)
	if got := b.scenarios(); len(got) != 0 {
		t.Fatalf("%v", got)
	}
	created := b.send("/_ui/scenarios", `{"name":"Evening rush"}`, http.StatusOK)
	path := created["path"].(string)
	if filepath.Base(path) != "Evening rush.yaml" || created["workspace"] != true || created["problem"] != nil {
		t.Errorf("created: %v", created)
	}
	b.send("/_ui/scenarios", `{"name":"Evening rush"}`, http.StatusConflict)
	b.send("/_ui/scenarios", `{"name":" "}`, http.StatusBadRequest)

	// The editor's routes check and save a scenario as one.
	at := `{"path":` + quote(path) + `,"kind":"scenario"`
	version := b.send("/_ui/files/read", at+`}`, http.StatusOK)["version"].(string)
	bad := b.send("/_ui/files/check", at+`,"text":"name: a\nsteps: []\n"}`, http.StatusOK)
	expect(t, bad["problems"], `[{"line":2,"message":"steps: at least one step is required"}]`)
	b.send("/_ui/files/write", at+`,"text":"name: a","version":`+quote(version)+`}`, http.StatusUnprocessableEntity)
	b.send("/_ui/files/write", at+`,"text":`+quote(rush)+`,"version":`+quote(version)+`}`, http.StatusOK)
	if text := string(must(os.ReadFile(path))); text != rush {
		t.Errorf("saved:\n%s", text)
	}
	expect(t, b.scenarios()[0], `{"path":`+quote(path)+`,"name":"Rush","steps":2,"length":90000,"workspace":true}`)
}

func TestAnOutsideScenarioIsOnlyUsedOnceOpened(t *testing.T) {
	b, _ := lifecycleTab(t)
	dir := t.TempDir()
	outside := put(t, filepath.Join(dir, "rush.yaml"), rush)
	other := put(t, filepath.Join(dir, "site.yaml"), stoppedYard)
	at := `{"path":` + quote(outside) + `,"kind":"scenario"`
	b.send("/_ui/files/read", at+`}`, http.StatusBadRequest)
	b.send("/_ui/scenarios/preview", at+`,"text":`+quote(rush)+`}`, http.StatusBadRequest)
	b.send("/_ui/scenarios/import", at+`}`, http.StatusBadRequest)
	b.send("/_ui/scenarios/open", `{"path":`+quote(other)+`}`, http.StatusBadRequest)

	b.send("/_ui/scenarios/open", `{"path":`+quote(outside)+`}`, http.StatusOK)
	b.send("/_ui/files/read", at+`}`, http.StatusOK)
	if projects := b.files()["projects"].([]any); len(projects) != 0 {
		t.Errorf("a scenario is listed as a site file: %v", projects)
	}
	copied := b.send("/_ui/scenarios/import", at+`}`, http.StatusOK)["path"].(string)
	if text := string(must(os.ReadFile(copied))); text != rush || len(b.scenarios()) != 2 {
		t.Errorf("%v\n%s", b.scenarios(), text)
	}
	b.send("/_ui/scenarios/import", at+`}`, http.StatusConflict)
}

func TestAPreviewMatchesOneSiteAndSendsNothing(t *testing.T) {
	charger := func(id string) string {
		return `{"site":"%[1]s","chargePointId":"` + id + `","name":"` + strings.ToLower(id) + `"}`
	}
	yard := &process{name: "Yard", chargers: "[" + charger("A1") + "," + charger("A2") + "," + charger("B") + "]"}
	depot := &process{name: "Depot", chargers: "[" + charger("A1") + "," + charger("Z") + "]"}
	b, _ := lifecycleTab(t, yard, depot)
	path := b.send("/_ui/scenarios", `{"name":"Rush"}`, http.StatusOK)["path"].(string)
	preview := func(site string) map[string]any {
		return b.send("/_ui/scenarios/preview", `{"path":`+quote(path)+`,"text":`+quote(rush)+`,"site":`+quote(site)+`}`, http.StatusOK)
	}
	expect(t, preview("Yard"), `{"name":"Rush","steps":[
		{"number":1,"at":0,"charger":"A*","action":"plug --evse 1"},
		{"number":2,"at":90000,"charger":"Z","action":"unplug"}],
		"matches":{"A*":{"chargers":["A1","A2"]},"Z":{"chargers":[]}}}`)
	expect(t, preview("Depot")["matches"], `{"A*":{"chargers":["A1"]},"Z":{"chargers":["Z"]}}`)
	expect(t, preview("")["matches"], `{}`)
	if len(yard.asked)+len(depot.asked) != 0 {
		t.Errorf("sent: %v %v", yard.asked, depot.asked)
	}
	b.send("/_ui/scenarios/preview", `{"path":`+quote(path)+`,"text":"name: a","site":"Yard"}`, http.StatusUnprocessableEntity)
	b.send("/_ui/scenarios/preview", `{"path":`+quote(path)+`,"text":`+quote(rush)+`,"site":"Gone"}`, http.StatusNotFound)
}

func TestAnOpenedScenarioIsListedWhereverItIs(t *testing.T) {
	b, _ := lifecycleTab(t)
	space := b.files()["workspace"].(string)
	nested := put(t, filepath.Join(space, "sites", "Yard", "rush.yaml"), rush)
	listed := put(t, filepath.Join(space, "scenarios", "night.yaml"), rush)
	for _, path := range []string{nested, listed} {
		b.send("/_ui/scenarios/open", `{"path":`+quote(path)+`}`, http.StatusOK)
	}
	var names []string
	for _, s := range b.scenarios() {
		names = append(names, filepath.Base(s.(map[string]any)["path"].(string)))
	}
	if strings.Join(names, " ") != "night.yaml rush.yaml" {
		t.Errorf("listed: %v", names)
	}
}
