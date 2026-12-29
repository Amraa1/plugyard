package webui

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Amraa1/plugyard/internal/model"
	"github.com/Amraa1/plugyard/internal/store"
)

// stoppedYard needs no process, since its chargers are declared stopped.
const stoppedYard = "name: Yard\ncsms: { url: \"ws://user:hunter2-hunter2@localhost:1\" }\nchargers:\n" +
	"  a: { model: ./Chargerfile, id: A, state: { connection: stopped } }\n" +
	"  b: { model: ./Chargerfile, id: B, state: { connection: stopped } }\n"

func (b tab) projectOf(site string) map[string]any {
	b.t.Helper()
	for _, p := range b.files()["projects"].([]any) {
		if p := p.(map[string]any); p["name"] == site {
			return p
		}
	}
	b.t.Fatalf("%s is not listed", site)
	return nil
}

func TestAFileIsReviewedBeforeItIsApplied(t *testing.T) {
	b, data := lifecycleTab(t)
	dir := t.TempDir()
	put(t, filepath.Join(dir, "Chargerfile"), chargerfile)
	path := put(t, filepath.Join(dir, "site.yaml"), stoppedYard)
	at := `{"path":` + quote(path)
	b.send("/_ui/files/review", at+`}`, http.StatusBadRequest)
	b.send("/_ui/files/open", at+`}`, http.StatusOK)
	b.send("/_ui/files/add", at+`,"start":false}`, http.StatusOK)
	if p := b.projectOf("Yard"); p["pending"] != nil {
		t.Errorf("a file that is in use as it is: %v", p)
	}
	ids := func() string {
		t.Helper()
		st := must(store.OpenExisting(data, "Yard"))
		defer st.Close()
		var ids []string
		for _, c := range must(st.Chargers()) {
			ids = append(ids, c.ID)
		}
		return strings.Join(ids, " ")
	}

	// Applying the file as it is again is allowed.
	same := b.send("/_ui/files/review", at+`}`, http.StatusOK)
	expect(t, same["changed"], `[]`)
	if got := b.send("/_ui/files/apply", at+`,"token":`+quote(same["token"].(string))+`}`, http.StatusOK); got["result"] != "all_declared_stopped" {
		t.Errorf("applied again: %v", got)
	}

	next := strings.Replace(stoppedYard, "id: B", "id: C", 1)
	next = strings.Replace(next, "hunter2-hunter2", "hunter3-hunter3", 1) + "speed: 5\n"
	put(t, path, next)
	if p := b.projectOf("Yard"); p["pending"] != true {
		t.Errorf("a file with changes: %v", p)
	}
	review := b.send("/_ui/files/review", at+`}`, http.StatusOK)
	token := review["token"].(string)
	delete(review, "token")
	expect(t, review, `{"site":"Yard","saved":true,"running":false,"renamed":[],"added":["C"],"removed":["B"],"reset":[],
		"changed":[{"id":"A","settings":["csmsUrl"]}],"settings":["speed"],"starts":0}`)
	if ids() != "A B" {
		t.Errorf("the review changed the chargers to %s", ids())
	}

	// What is applied is what was reviewed.
	put(t, path, strings.Replace(next, "id: A", "id: D", 1))
	if got := b.send("/_ui/files/apply", at+`,"token":`+quote(token)+`}`, http.StatusOK); got["result"] != "outdated" || ids() != "A B" {
		t.Errorf("a file changed after the review: %v, chargers %s", got, ids())
	}
	put(t, path, next)
	if got := b.send("/_ui/files/apply", at+`,"token":`+quote(token)+`}`, http.StatusOK); got["result"] != "all_declared_stopped" || ids() != "A C" {
		t.Errorf("applied: %v, chargers %s", got, ids())
	}
	if p := b.projectOf("Yard"); p["pending"] != nil {
		t.Errorf("a file that was applied: %v", p)
	}

	// A new name makes a new site, and leaves the old one.
	put(t, path, strings.Replace(next, "name: Yard", "name: Court", 1))
	renamed := b.send("/_ui/files/review", at+`}`, http.StatusOK)
	expect(t, []any{renamed["saved"], renamed["renamed"]}, `[false,["Yard"]]`)
}

func TestARunningSiteThatDoesNotStopKeepsItsSettings(t *testing.T) {
	yard := &process{name: "Yard", chargers: `[]`}
	b, data := lifecycleTab(t, yard)
	dir := t.TempDir()
	put(t, filepath.Join(dir, "Chargerfile"), chargerfile)
	path := put(t, filepath.Join(dir, "site.yaml"), stoppedYard)
	at := `{"path":` + quote(path)
	b.send("/_ui/files/open", at+`}`, http.StatusOK)
	review := b.send("/_ui/files/review", at+`}`, http.StatusOK)
	if review["running"] != true {
		t.Errorf("review: %v", review)
	}
	// The process knows no request to shut down.
	b.send("/_ui/files/apply", at+`,"token":`+quote(review["token"].(string))+`}`, http.StatusServiceUnavailable)
	if store.Exists(data, "Yard") {
		t.Error("the file was applied")
	}
}

func TestAChargerfileIsUpdatedOrSavedAsANewModel(t *testing.T) {
	b, _ := lifecycleTab(t)
	source := put(t, filepath.Join(t.TempDir(), "Duo.yaml"), "# keep me\n"+chargerfile)
	path := b.send("/_ui/models/import", `{"path":`+quote(source)+`}`, http.StatusOK)["path"].(string)
	opened := b.send("/_ui/files/read", `{"path":`+quote(path)+`}`, http.StatusOK)
	version := opened["version"].(string)
	next := strings.Replace(opened["text"].(string), "50kW", "60kW", 1)
	body := func(text, more string) string {
		return `{"path":` + quote(path) + `,"kind":"model","text":` + quote(text) + `,"version":"` + version + `"` + more + `}`
	}

	bad := b.send("/_ui/files/write", body(strings.Replace(next, "60kW", "60", 1), ""), http.StatusUnprocessableEntity)
	if p := bad["problems"].([]any)[0].(map[string]any); p["line"] != 6.0 {
		t.Errorf("problem: %v", p)
	}
	same := b.send("/_ui/files/copy", body(next, `,"name":"Duo"`), http.StatusUnprocessableEntity)
	expect(t, same["errors"], `{"name":"sameName"}`)
	copied := b.send("/_ui/files/copy", body(next, `,"name":"Duo 60"`), http.StatusOK)
	if text := string(must(os.ReadFile(copied["path"].(string)))); !strings.HasPrefix(text, "# keep me\n") || must(model.Parse([]byte(text))).Name != "Duo 60" {
		t.Errorf("the new model:\n%s", text)
	}
	if text := string(must(os.ReadFile(path))); text != "# keep me\n"+chargerfile {
		t.Errorf("the model it was made from:\n%s", text)
	}
	b.send("/_ui/files/write", body(next, ""), http.StatusOK)
	if text := string(must(os.ReadFile(path))); text != strings.Replace("# keep me\n"+chargerfile, "50kW", "60kW", 1) {
		t.Errorf("the updated model:\n%s", text)
	}
}

func TestANewPasswordNeedsAnotherReview(t *testing.T) {
	b, _ := lifecycleTab(t)
	dir := t.TempDir()
	put(t, filepath.Join(dir, "Chargerfile"), chargerfile)
	text := "name: Yard\ncsms: { url: \"ws://localhost:1\", password: hunter2 }\nchargers:\n" +
		"  a: { model: ./Chargerfile, id: A, state: { connection: stopped } }\n"
	path := put(t, filepath.Join(dir, "site.yaml"), text)
	at := `{"path":` + quote(path)
	b.send("/_ui/files/open", at+`}`, http.StatusOK)
	b.send("/_ui/files/add", at+`,"start":false}`, http.StatusOK)
	token := b.send("/_ui/files/review", at+`}`, http.StatusOK)["token"].(string)
	put(t, path, strings.Replace(text, "hunter2", "hunter3", 1))
	if got := b.send("/_ui/files/apply", at+`,"token":`+quote(token)+`}`, http.StatusOK); got["result"] != "outdated" {
		t.Errorf("a password changed after the review: %v", got)
	}
}
