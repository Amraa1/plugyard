package webui

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestASiteFileIsEditedInPlace(t *testing.T) {
	b, _ := lifecycleTab(t)
	dir := t.TempDir()
	put(t, filepath.Join(dir, "Chargerfile"), chargerfile)
	source := "# keep me\nname: Yard\ncsms:\n  url: ws://localhost:1\n  password: hunter2-hunter2\nchargers:\n  a:\n    model: ./Chargerfile\n    id: A\n    state: { connection: offline }\n"
	path := put(t, filepath.Join(dir, "site.yaml"), source)
	body := func(text, version string) string {
		return `{"path":` + quote(path) + `,"text":` + quote(text) + `,"version":"` + version + `"}`
	}

	b.send("/_ui/files/read", `{"path":`+quote(path)+`}`, http.StatusBadRequest)
	b.send("/_ui/files/open", `{"path":`+quote(path)+`}`, http.StatusOK)
	opened := b.send("/_ui/files/read", `{"path":`+quote(path)+`}`, http.StatusOK)
	text, version := opened["text"].(string), opened["version"].(string)
	if strings.Contains(text, "hunter2") {
		t.Fatalf("the password is shown:\n%s", text)
	}

	bad := strings.Replace(text, "id: A", "id: A\n    colour: red", 1)
	checked := b.send("/_ui/files/check", body(bad, ""), http.StatusOK)
	expect(t, checked["problems"], `[{"line":10,"message":"chargers.a: there is no setting \"colour\""}]`)
	expect(t, checked["models"], `[{"ref":"./Chargerfile","name":"Duo","protocol":"1.6","connector":"CCS2"}]`)
	b.send("/_ui/files/write", body(bad, version), http.StatusUnprocessableEntity)
	b.send("/_ui/files/write", body("name: [", version), http.StatusUnprocessableEntity)
	if got := string(must(os.ReadFile(path))); got != source {
		t.Errorf("a refused text was saved:\n%s", got)
	}

	ref := b.send("/_ui/files/model", `{"path":`+quote(path)+`,"id":"ac-22-2.0.1"}`, http.StatusOK)["ref"].(string)
	next := text + "  b:\n    model: " + quote(ref) + "\n    id: B\n"
	saved := b.send("/_ui/files/write", body(next, version), http.StatusOK)
	want := source + "  b:\n    model: " + quote(ref) + "\n    id: B\n"
	if got := string(must(os.ReadFile(path))); got != want {
		t.Errorf("saved:\n%s", got)
	}
	if saved["text"] != next || saved["version"] == version {
		t.Errorf("%v", saved)
	}
	if again := b.send("/_ui/files/write", body(text, version), http.StatusConflict); again["kind"] != "fileChanged" {
		t.Errorf("writing over another change: %v", again)
	}
}
