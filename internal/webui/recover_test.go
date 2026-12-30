package webui

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Amraa1/plugyard/internal/store"
	"github.com/Amraa1/plugyard/internal/workspace"
)

// yard uses every setting that a site file and a Chargerfile can have.
const yard = `
name: Yard $1
csms: { url: "ws://localhost:9001/a$$b", password: hunter2 }
speed: 2.5
connectRate: 12.5
log: { maxSize: 1500kB, files: 3 }
uploads: { allow: [files.example.com], insecureSkipVerify: true }
evs:
  van: { battery: 77.4kWh, soc: 33.3%, maxPower: 7.4kW, targetSoc: 90% }
  bus: { battery: 350kWh, curve: [[0%, 100%], [70%, 55.5%], [100%, 7%]] }
  car: { curve: dc-fast }
chargers:
  fast: { model: ./fast.yaml, id: "F-{n:02}", count: 3, ev: van }
  lobby:
    model: ./fast.yaml
    name: lobby
    id: "L$$1"
    settings: { heartbeatInterval: 90s, stopOnInvalidTag: false }
    state:
      connectors:
        1: { ev: bus, renew: 90s }
        2: { fault: { kind: ground-failure, info: "wet: yes", vendorCode: "007" } }
        3: {}
  other:
    model: ./new.yaml
    ids: [N-1, "2"]
    csms: { url: wss://elsewhere.example/ocpp, insecureSkipVerify: true }
    state: { connection: stopped, evses: { 2: { ev: car } } }
  offline:
    model: ./new.yaml
    ids: [N-3]
    state: { connection: offline, fault: null }
`

const evses = `
evses:
  - { id: 1, maxPower: 7.4kW, connectors: [{ id: 1, type: CCS2 }] }
  - { id: 2, maxPower: 150kW, connectors: [{ id: 1, type: CCS2 }, { id: 2, type: CHAdeMO }] }
`

const yardFast = `
vendor: "Acme: AC"
model: Fast
firmware: "1.0"
voltage: 400.5
phases: 1
onEvFull: suspend
startOn: plug
startTag: "0123"
dataTransfer: [Acme, "42"]
settings: { meterValues: "Energy.Active.Import.Register, SoC", meterValueSampleInterval: 1m30s }
ocppConfig: { Custom: "yes", Number: 5 }
` + evses

const yardNew = `
vendor: Acme
model: New
firmware: 2.0.0
ocpp: 2.0.1
settings: { txStopPoints: [EVConnected, Authorized] }
ocppConfig:
  - { component: Custom, variable: Mode, value: "off" }
  - { component: Custom, variable: Mode, evse: 2, connector: 1, value: "1" }
` + evses

// moveYard adds a site and then moves the folder of its files away.
func moveYard(t *testing.T, b tab) (was, now string) {
	t.Helper()
	parent := t.TempDir()
	put(t, filepath.Join(parent, "old", "fast.yaml"), yardFast)
	put(t, filepath.Join(parent, "old", "new.yaml"), yardNew)
	was = put(t, filepath.Join(parent, "old", "site.yaml"), yard)
	b.send("/_ui/files/open", `{"path":`+quote(was)+`}`, http.StatusOK)
	b.send("/_ui/files/add", `{"path":`+quote(was)+`}`, http.StatusOK)
	if err := os.Rename(filepath.Join(parent, "old"), filepath.Join(parent, "new")); err != nil {
		t.Fatal(err)
	}
	return was, filepath.Join(parent, "new", "site.yaml")
}

func observe(t *testing.T, dir, site string) store.Site {
	t.Helper()
	saved, issue := store.Observe(t.Context(), store.Path(dir, site))
	if issue != "" {
		t.Fatal(issue)
	}
	return saved
}

func TestLostFilesAreWrittenAgainFromWhatIsSaved(t *testing.T) {
	b, dir := lifecycleTab(t)
	was, _ := moveYard(t, b)
	expect(t, b.files()["recover"], `[{"site":"Yard $1","path":`+quote(was)+`,"passwords":7}]`)
	expect(t, b.files()["projects"], `[]`)
	before := observe(t, dir, "Yard $1")

	got := b.send("/_ui/files/save", `{"site":"Yard $1"}`, http.StatusOK)
	file, _ := got["file"].(string)
	if got["passwordVariable"] != workspace.PasswordVariable || file == "" {
		t.Fatalf("%v", got)
	}
	text := string(must(os.ReadFile(file)))
	if strings.Contains(text, "hunter2") || !strings.Contains(text, "${"+workspace.PasswordVariable+"}") || !strings.Contains(text, "name: lobby") {
		t.Errorf("the site file is\n%s", text)
	}
	// Nothing but the place of the file changed.
	after := observe(t, dir, "Yard $1")
	if after.Meta.File != file {
		t.Errorf("the file is %q", after.Meta.File)
	}
	after.Meta.File = before.Meta.File
	if got, want := string(must(json.Marshal(after))), string(must(json.Marshal(before))); got != want {
		t.Errorf("saved\n%s, want\n%s", got, want)
	}

	// The file waits for the password, and then says what is saved.
	p := b.projectOf("Yard $1")
	if problem, _ := p["problem"].(string); !strings.Contains(problem, workspace.PasswordVariable+" is not set") {
		t.Errorf("without the password: %v", p)
	}
	t.Setenv(workspace.PasswordVariable, "hunter2")
	if p := b.projectOf("Yard $1"); p["problem"] != nil || p["saved"] != true || p["pending"] != nil {
		t.Errorf("with the password: %v", p)
	}
	b.send("/_ui/files/save", `{"site":"Yard $1"}`, http.StatusConflict)
}

func TestLostFilesAreNotWrittenOverOthers(t *testing.T) {
	b, dir := lifecycleTab(t)
	was, _ := moveYard(t, b)
	space := b.files()["workspace"].(string)
	mine := "name: Yard $1\nchargers: {}\n"
	other := put(t, filepath.Join(space, "sites", "Yard -1", "site.yaml"), mine)
	model := put(t, filepath.Join(space, "models", "Fast.yaml"), "mine")
	b.send("/_ui/files/save", `{"site":"Yard $1"}`, http.StatusConflict)
	if string(must(os.ReadFile(other))) != mine || string(must(os.ReadFile(model))) != "mine" {
		t.Error("a file was written over")
	}
	if left := must(os.ReadDir(filepath.Join(space, "models"))); len(left) != 1 {
		t.Errorf("models were left behind: %v", left)
	}
	if file := observe(t, dir, "Yard $1").Meta.File; file != was {
		t.Errorf("the file is %q", file)
	}
}

func TestAMovedFileIsUsedAgain(t *testing.T) {
	b, dir := lifecycleTab(t)
	was, now := moveYard(t, b)
	relink := func(path string, status int) map[string]any {
		return b.send("/_ui/files/relink", `{"site":"Yard $1","path":`+quote(path)+`}`, status)
	}
	other := put(t, filepath.Join(t.TempDir(), "site.yaml"), strings.Replace(yard, "Yard $1", "Elsewhere", 1))
	got := relink(other, http.StatusBadRequest)
	if message, _ := got["message"].(string); !strings.Contains(message, `is the file of site "Elsewhere"`) {
		t.Errorf("the file of another site: %v", got)
	}
	relink(was, http.StatusBadRequest)
	if file := observe(t, dir, "Yard $1").Meta.File; file != was {
		t.Errorf("the file is %q", file)
	}

	// Its changes wait to be applied.
	put(t, now, strings.Replace(yard, "speed: 2.5", "speed: 5", 1))
	if got := relink(now, http.StatusOK); got["saved"] != true || got["pending"] != true || got["path"] != now {
		t.Errorf("%v", got)
	}
	saved := observe(t, dir, "Yard $1")
	if saved.Meta.File != now || saved.Meta.Speed != 2.5 {
		t.Errorf("the saved site is %+v", saved.Meta)
	}
	expect(t, b.files()["recover"], `[]`)
	relink(now, http.StatusConflict)
}

func TestASiteThatIsDownGetsItsFileBack(t *testing.T) {
	b, dir := lifecycleTab(t)
	was, now := moveYard(t, b)
	st, err := store.OpenExisting(dir, "Yard $1")
	if err != nil {
		t.Fatal(err)
	}
	meta, _ := st.Meta()
	meta.Down = true
	if err := st.SetMeta(meta); err != nil {
		t.Fatal(err)
	}
	st.Close()
	expect(t, b.files()["recover"], `[{"site":"Yard $1","path":`+quote(was)+`,"down":true,"passwords":7}]`)
	if got := b.send("/_ui/files/relink", `{"site":"Yard $1","path":`+quote(now)+`}`, http.StatusOK); got["saved"] != false {
		t.Errorf("%v", got)
	}
	b.send("/_ui/files/add", `{"path":`+quote(now)+`}`, http.StatusOK)
	if p := b.projectOf("Yard $1"); p["saved"] != true || p["pending"] != nil {
		t.Errorf("the project is %v", p)
	}
}

// Windows has short names for folders, and on a Mac the folder for temporary
// files is a link.
func TestAFileKeepsItsNameWhenItIsGone(t *testing.T) {
	folder := must(filepath.EvalSymlinks(t.TempDir()))
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(folder, link); err != nil {
		t.Skip(err)
	}
	put(t, filepath.Join(folder, "yard", "site.yaml"), "")
	path, want := filepath.Join(link, "yard", "site.yaml"), filepath.Join(folder, "yard", "site.yaml")
	if got := real(path); got != want {
		t.Errorf("before: got %q, want %q", got, want)
	}
	if err := os.RemoveAll(filepath.Join(folder, "yard")); err != nil {
		t.Fatal(err)
	}
	if got := real(path); got != want {
		t.Errorf("after: got %q, want %q", got, want)
	}
}

func TestSecretsAreNotWrittenAgain(t *testing.T) {
	b, dir := lifecycleTab(t)
	secrets := map[string]string{
		"MY_URL": "ws://user:hunter2@localhost:9001/ocpp", "MY_OTHER_URL": "ws://localhost:9001/ocpp?token=hunter3", "MY_KEY": "0123456789012345",
	}
	for name, value := range secrets {
		t.Setenv(name, value)
	}
	parent := t.TempDir()
	put(t, filepath.Join(parent, "old", "fast.yaml"), yardFast)
	was := put(t, filepath.Join(parent, "old", "site.yaml"), `
name: Keys
csms: { url: "${MY_URL}" }
chargers:
  a: { model: ./fast.yaml, ids: [A, B] }
  c: { model: ./fast.yaml, id: C, csms: { url: "${MY_OTHER_URL}" } }
  d: { model: ./fast.yaml, id: D, ocppConfig: { AuthorizationKey: "${MY_KEY}", Other: "open" } }
`)
	b.send("/_ui/files/open", `{"path":`+quote(was)+`}`, http.StatusOK)
	b.send("/_ui/files/add", `{"path":`+quote(was)+`}`, http.StatusOK)
	if err := os.Rename(filepath.Join(parent, "old"), filepath.Join(parent, "new")); err != nil {
		t.Fatal(err)
	}
	before := observe(t, dir, "Keys")

	got := b.send("/_ui/files/save", `{"site":"Keys"}`, http.StatusOK)
	expect(t, got["variables"], `["PLUGYARD_CSMS_URL","PLUGYARD_CSMS_URL_2","PLUGYARD_OCPP_AUTHORIZATIONKEY"]`)
	written := []string{got["file"].(string)}
	written = append(written, must(filepath.Glob(filepath.Join(b.files()["workspace"].(string), "models", "*")))...)
	for _, path := range written {
		text := string(must(os.ReadFile(path)))
		for _, secret := range []string{"hunter2", "hunter3", "0123456789012345"} {
			if strings.Contains(text, secret) {
				t.Errorf("%s has a secret:\n%s", path, text)
			}
		}
	}
	after := observe(t, dir, "Keys")
	after.Meta.File = before.Meta.File
	if got, want := string(must(json.Marshal(after))), string(must(json.Marshal(before))); got != want {
		t.Errorf("saved\n%s, want\n%s", got, want)
	}

	t.Setenv("PLUGYARD_CSMS_URL", secrets["MY_URL"])
	t.Setenv("PLUGYARD_CSMS_URL_2", secrets["MY_OTHER_URL"])
	t.Setenv("PLUGYARD_OCPP_AUTHORIZATIONKEY", secrets["MY_KEY"])
	if p := b.projectOf("Keys"); p["problem"] != nil || p["pending"] != nil {
		t.Errorf("with the variables: %v", p)
	}
}
