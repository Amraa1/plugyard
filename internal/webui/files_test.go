package webui

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Amraa1/plugyard/internal/operations"
	"github.com/Amraa1/plugyard/internal/sitefile"
	"github.com/Amraa1/plugyard/internal/store"
)

// quote writes a path as JSON text.
func quote(path string) string {
	text, _ := json.Marshal(path)
	return string(text)
}

func (b tab) files() map[string]any {
	b.t.Helper()
	return b.get("/_ui/files")
}

func (b tab) get(path string) map[string]any {
	b.t.Helper()
	res := b.do(http.MethodGet, path, "")
	text, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != http.StatusOK {
		b.t.Fatalf("%d %s %v", res.StatusCode, text, err)
	}
	var got map[string]any
	if err := json.Unmarshal(text, &got); err != nil {
		b.t.Fatal(err)
	}
	return got
}

func put(t *testing.T, path, text string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

const chargerfile = "vendor: Acme\nmodel: Duo\nfirmware: 1.0.0\nocpp: 1.6\nconnectors: [{ id: 1, type: CCS2, maxPower: 50kW }]\n"

func TestACreatedSiteIsSavedAsFilesTheCommandLineCanUse(t *testing.T) {
	b, dir := lifecycleTab(t)
	got := b.send("/_ui/sites", mixedSite, http.StatusOK)
	file, _ := got["file"].(string)
	space := b.files()["workspace"].(string)
	if file != filepath.Join(space, "sites", "Depot", "site.yaml") {
		t.Fatalf("the site file is %q", file)
	}
	// "site up -f" finds the saved site unchanged.
	site, err := sitefile.Load(file)
	if err != nil {
		t.Fatal(err)
	}
	prepared, err := operations.Prepare(t.Context(), dir, operations.SiteDefinition(site), operations.PrepareOptions{NoStart: true})
	if err != nil || !prepared.Existing {
		t.Fatalf("the file declares another site: %v", err)
	}
	prepared.Store.Close()

	// The files stay when the site is removed, and are not written over.
	if err := operations.DownSite(t.Context(), dir, "Depot", true); err != nil {
		t.Fatal(err)
	}
	put(t, file, strings.Replace(string(must(os.ReadFile(file))), "speed: 2", "speed: 3", 1))
	got = b.send("/_ui/sites", mixedSite, http.StatusConflict)
	if got["kind"] != "fileExists" || got["path"] != file || store.Exists(dir, "Depot") {
		t.Errorf("creating it again: %v", got)
	}
}

func must[T any](data T, err error) T {
	if err != nil {
		panic(err)
	}
	return data
}

func TestARefusedSiteLeavesNoFiles(t *testing.T) {
	b, dir := lifecycleTab(t)
	outside := put(t, filepath.Join(t.TempDir(), "site.yaml"),
		"name: Depot\ncsms: { url: ws://localhost:1 }\nchargers: { a: { model: ./Chargerfile, id: A } }\n")
	put(t, filepath.Join(filepath.Dir(outside), "Chargerfile"), chargerfile)
	b.send("/_ui/files/open", `{"path":`+quote(outside)+`}`, http.StatusOK)
	b.send("/_ui/files/add", `{"path":`+quote(outside)+`}`, http.StatusOK)

	b.send("/_ui/sites", mixedSite, http.StatusConflict)
	if _, err := os.Stat(b.files()["workspace"].(string)); !os.IsNotExist(err) {
		t.Error("a refused creation left files behind")
	}
	if saved, _ := store.Observe(t.Context(), store.Path(dir, "Depot")); len(saved.Chargers) != 1 {
		t.Error("the saved site changed")
	}
}

func TestOnlyOpenedFilesCanBeUsed(t *testing.T) {
	b, _ := lifecycleTab(t)
	dir := t.TempDir()
	path := put(t, filepath.Join(dir, "yard", "site.yaml"),
		"name: Yard\ncsms: { url: \"${YARD_URL}\", password: hunter2-secret }\nchargers: { a: { model: ../Chargerfile, id: A } }\n")
	put(t, filepath.Join(dir, "Chargerfile"), chargerfile)
	other := put(t, filepath.Join(dir, "other", "site.yaml"), "name: Other\nchargers: { a: { model: x, id: A } }\n")
	body := `{"path":` + quote(path) + `}`

	for _, action := range []string{"import", "add", "reveal"} {
		got := b.send("/_ui/files/"+action, body, http.StatusBadRequest)
		if !strings.Contains(got["message"].(string), "outside the workspace") {
			t.Errorf("%s: %v", action, got)
		}
	}
	// A file that is no site file is not opened.
	secret := put(t, filepath.Join(dir, "secret.yaml"), "token: hunter2-secret\n")
	if got := b.send("/_ui/files/open", `{"path":`+quote(secret)+`}`, http.StatusBadRequest); strings.Contains(got["message"].(string), "hunter2") {
		t.Errorf("the refusal shows the file: %v", got)
	}

	// Quotes come with a path that Windows copied. A folder means its site.yaml.
	got := b.send("/_ui/files/open", `{"path":`+quote(`"`+filepath.Dir(path)+`"`)+`}`, http.StatusOK)
	if got["name"] != "Yard" || got["workspace"] != false || !strings.HasPrefix(got["problem"].(string), "line 2: the environment variable YARD_URL is not set") {
		t.Errorf("the opened project is %v", got)
	}
	text, _ := json.Marshal(got)
	if strings.Contains(string(text), "hunter2") {
		t.Errorf("the project shows its password: %s", text)
	}
	b.send("/_ui/files/import", `{"path":`+quote(other)+`}`, http.StatusBadRequest)

	// An unset variable does not stop an import, and is not resolved by it.
	got = b.send("/_ui/files/import", body, http.StatusOK)
	copied := string(must(os.ReadFile(got["path"].(string))))
	if got["workspace"] != true || !strings.Contains(copied, `"${YARD_URL}"`) || !strings.Contains(copied, `"../../models/Chargerfile"`) {
		t.Errorf("imported as %v:\n%s", got, copied)
	}
	if again := b.send("/_ui/files/import", body, http.StatusConflict); again["kind"] != "fileExists" {
		t.Errorf("importing it again: %v", again)
	}
	// Adding it saves the site, and still not the password.
	t.Setenv("YARD_URL", "ws://localhost:1/ocpp")
	added := b.send("/_ui/files/add", `{"path":`+quote(got["path"].(string))+`}`, http.StatusOK)
	if added["result"] != "created" || added["site"] != "Yard" {
		t.Errorf("%v", added)
	}
	projects := b.files()["projects"].([]any)
	if len(projects) != 2 || projects[0].(map[string]any)["saved"] != true || projects[1].(map[string]any)["saved"] != false {
		t.Errorf("the projects are %v", projects)
	}
}

func TestBrowsingListsFoldersAndYAMLFiles(t *testing.T) {
	b, _ := lifecycleTab(t)
	dir := t.TempDir()
	put(t, filepath.Join(dir, "yard", "site.yaml"), "")
	put(t, filepath.Join(dir, "b.yml"), "")
	put(t, filepath.Join(dir, "key.pem"), "")
	got := b.send("/_ui/files/browse", `{"path":`+quote(dir)+`}`, http.StatusOK)
	expect(t, got["folders"], `["yard"]`)
	expect(t, got["files"], `["b.yml"]`)
	if got["parent"] != filepath.Dir(dir) {
		t.Errorf("the parent is %v", got["parent"])
	}
	b.send("/_ui/files/browse", `{"path":"yard"}`, http.StatusBadRequest)
	b.send("/_ui/files/browse", `{"path":`+quote(filepath.Join(dir, "gone"))+`}`, http.StatusBadRequest)
}

func TestASiteWithoutFilesGetsThem(t *testing.T) {
	b, dir := lifecycleTab(t)
	b.send("/_ui/sites", mixedSite, http.StatusOK)
	// Take the file away, as for a site that an earlier version created.
	st, err := store.OpenExisting(dir, "Depot")
	if err != nil {
		t.Fatal(err)
	}
	meta, _ := st.Meta()
	file := meta.File
	meta.File = ""
	if err := st.SetMeta(meta); err != nil {
		t.Fatal(err)
	}
	before, _ := st.Chargers()
	st.Close()
	if err := os.RemoveAll(filepath.Dir(filepath.Dir(file))); err != nil {
		t.Fatal(err)
	}

	expect(t, b.files()["recover"], `[{"site":"Depot"}]`)
	if got := b.send("/_ui/files/save", `{"site":"Depot"}`, http.StatusOK); got["file"] != file {
		t.Errorf("%v", got)
	}
	saved, _ := store.Observe(t.Context(), store.Path(dir, "Depot"))
	if saved.Meta.File != file || len(saved.Chargers) != len(before) || saved.Chargers[0].Name != before[0].Name {
		t.Errorf("the saved site is %+v", saved.Meta)
	}
	list := b.files()
	expect(t, list["recover"], `[]`)
	if p := list["projects"].([]any)[0].(map[string]any); p["saved"] != true || p["problem"] != nil {
		t.Errorf("the project is %v", p)
	}
	b.send("/_ui/files/save", `{"site":"Depot"}`, http.StatusConflict)
	b.send("/_ui/files/save", `{"site":"Nowhere"}`, http.StatusNotFound)
}

func TestTheWorkspaceIsAPreferenceAndItsFolderCanBeShown(t *testing.T) {
	var shown string
	live := Management(nil).(*inventoryManagement).live
	live.files.show = func(folder string) error { shown = folder; return nil }

	b, _ := lifecycleTab(t)
	next := filepath.Join(t.TempDir(), "elsewhere")
	b.preferences(http.MethodPatch, `{"workspace":`+quote(next)+`}`, http.StatusOK)
	expect(t, b.preferences(http.MethodPatch, `{"workspace":"sites"}`, http.StatusUnprocessableEntity)["errors"], `{"workspace":"folder"}`)
	b.send("/_ui/files/reveal", `{}`, http.StatusBadRequest)
	if got := b.send("/_ui/sites", mixedSite, http.StatusOK); !strings.HasPrefix(got["file"].(string), next) {
		t.Errorf("%v", got)
	}

	home, _ := os.UserHomeDir()
	path := put(t, filepath.Join(home, "Plugyard", "sites", "a", "site.yaml"), "name: a\n")
	res := httpPost(t, live.files.serveReveal, `{"path":`+quote(path)+`}`)
	if res != http.StatusOK || shown != filepath.Dir(path) {
		t.Errorf("%d, and it showed %q", res, shown)
	}
}

func httpPost(t *testing.T, handler http.HandlerFunc, body string) int {
	t.Helper()
	w := httptest.NewRecorder()
	handler(w, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body)))
	return w.Code
}
