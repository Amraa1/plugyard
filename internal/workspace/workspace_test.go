package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Amraa1/plugyard/internal/model"
	"github.com/Amraa1/plugyard/internal/sitefile"
)

func generic(t *testing.T, id string) model.Generic {
	t.Helper()
	for _, g := range model.Generics() {
		if g.ID == id {
			return g
		}
	}
	t.Fatalf("no ready-made model %q", id)
	return model.Generic{}
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	text, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

// tree lists the files and folders below a folder.
func tree(t *testing.T, root string) string {
	t.Helper()
	var all []string
	err := filepath.WalkDir(root, func(path string, _ os.DirEntry, err error) error {
		if rel, _ := filepath.Rel(root, path); err == nil && rel != "." {
			all = append(all, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(all, " ")
}

func draft(t *testing.T) Draft {
	return Draft{Name: "Depot", CSMSURL: "wss://csms.example/$ocpp", InsecureSkipVerify: true, Speed: 60, Groups: []Group{
		{Model: Source{ReadyMade: generic(t, "dc-50-1.6")}, ID: "FAST-{n:03}", Count: 20, Start: 5},
		{Model: Source{ReadyMade: generic(t, "ac-22-2.0.1")}, IDs: []string{"WALL $1", "007"}},
		{Model: Source{ReadyMade: generic(t, "dc-50-1.6")}, ID: "SOLO", Count: 1, Start: 1},
	}}
}

func TestACreatedSiteIsAnOrdinarySiteFile(t *testing.T) {
	w := Workspace{filepath.Join(t.TempDir(), "Plugyard")}
	path, _, err := w.CreateSite(draft(t))
	if err != nil {
		t.Fatal(err)
	}
	if want := "models models/ac-22-2.0.1.yaml models/dc-50-1.6.yaml sites sites/Depot sites/Depot/site.yaml"; tree(t, w.Root) != want {
		t.Errorf("the workspace has %s", tree(t, w.Root))
	}
	site, err := sitefile.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	chargers := site.Chargers()
	if site.Name != "Depot" || site.Speed != 60 || len(chargers) != 23 {
		t.Fatalf("the file declares %q at speed %g with %d chargers", site.Name, site.Speed, len(chargers))
	}
	for i, want := range map[int]string{0: "FAST-005", 19: "FAST-024", 20: "WALL $1", 21: "007", 22: "SOLO"} {
		if c := chargers[i]; c.ID != want || c.CSMS.URL != "wss://csms.example/$ocpp" || !c.CSMS.InsecureSkipVerify {
			t.Errorf("charger %d = %s at %+v, want %s", i, c.ID, c.CSMS, want)
		}
	}
	if m := chargers[20].Model; m.OCPPVersion() != "2.0.1" || m.Name != "AC 22 kW" {
		t.Errorf("the model of the second group is %s %s", m.Name, m.OCPPVersion())
	}

	// The same request finds the same file.
	again, undo, err := w.CreateSite(draft(t))
	if err != nil || again != path {
		t.Fatalf("a repeated request gave %q: %v", again, err)
	}
	undo()
	if _, err := os.Stat(path); err != nil {
		t.Error("taking back the repeated request removed the file of the first one")
	}
}

func TestCreatingASiteOverwritesNothing(t *testing.T) {
	w := Workspace{t.TempDir()}
	path, _, err := w.CreateSite(draft(t))
	if err != nil {
		t.Fatal(err)
	}
	edited := read(t, path) + "# my own note\n"
	write(t, path, edited)
	myModel := filepath.Join(w.Root, "models", "dc-50-1.6.yaml")
	write(t, myModel, "vendor: Mine\n")

	before := tree(t, w.Root)
	var exists *ExistsError
	if _, _, err := w.CreateSite(draft(t)); !errors.As(err, &exists) || exists.Path != path {
		t.Fatalf("creating the site again: %v", err)
	}
	if read(t, path) != edited || tree(t, w.Root) != before {
		t.Errorf("a refused creation left %s", tree(t, w.Root))
	}

	// A model that was changed by hand is not what the form offered.
	other := draft(t)
	other.Name = "Second"
	second, undo, err := w.CreateSite(other)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(read(t, second), "../../models/dc-50-1.6-2.yaml") || read(t, myModel) != "vendor: Mine\n" {
		t.Errorf("the second site file is:\n%s", read(t, second))
	}
	undo()
	if tree(t, w.Root) != before {
		t.Errorf("taking the second site back left %s, want %s", tree(t, w.Root), before)
	}
}

func TestSiteFoldersAreValidAndDistinct(t *testing.T) {
	w := Workspace{t.TempDir()}
	for _, name := range []string{"a/b", "a:b", "../up", "con", "LPT1.x", "...", "Дэлгүүр 1", strings.Repeat("x", 200)} {
		d := draft(t)
		d.Name = name
		path, _, err := w.CreateSite(d)
		if err != nil {
			t.Fatalf("%q: %v", name, err)
		}
		if got, err := sitefile.Name(path); err != nil || got != name {
			t.Errorf("the folder of %q holds %q: %v", name, got, err)
		}
	}
	paths, err := w.Sites()
	if err != nil || len(paths) != 8 {
		t.Errorf("the workspace lists %d sites, want 8: %v", len(paths), err)
	}
}

const outside = `# My depot
name: ${DEPOT_NAME:-Harbour}
csms: { url: "${HARBOUR_URL}", password: "${HARBOUR_PASSWORD}" }   # kept
chargers:
  near: { model: ./models/Near.yaml, id: N-1 }  # in the project
  far:
    model: '../shared/Far'   # outside it
    id: F-1
  again: { model: "../shared/Far", id: F-2 }
`

func TestAnImportedProjectKeepsItsTextAndModels(t *testing.T) {
	dir := t.TempDir()
	near, far := generic(t, "ac-22-1.6").Chargerfile, "# far\n"+generic(t, "dc-350-2.0.1").Chargerfile
	path := filepath.Join(dir, "harbour", "site.yaml")
	write(t, path, outside)
	write(t, filepath.Join(dir, "harbour", "models", "Near.yaml"), near)
	write(t, filepath.Join(dir, "shared", "Far"), far)

	project, err := OpenProject(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if project.Name != "Harbour" || len(project.Models) != 2 {
		t.Fatalf("the project is %q with %q", project.Name, project.Models)
	}
	w := Workspace{filepath.Join(dir, "Plugyard")}
	copied, err := w.Import(project)
	if err != nil {
		t.Fatal(err)
	}
	want := strings.NewReplacer("'../shared/Far'", `"../../models/Far"`, `"../shared/Far"`, `"../../models/Far"`).Replace(outside)
	if got := read(t, copied); got != want {
		t.Errorf("the imported site file is:\n%s\nwant:\n%s", got, want)
	}
	if want := "models models/Far sites sites/Harbour sites/Harbour/models sites/Harbour/models/Near.yaml sites/Harbour/site.yaml"; tree(t, w.Root) != want {
		t.Errorf("the workspace has %s", tree(t, w.Root))
	}
	if read(t, path) != outside {
		t.Error("the original was changed")
	}

	before := tree(t, w.Root)
	var exists *ExistsError
	if _, err := w.Import(project); !errors.As(err, &exists) {
		t.Errorf("importing it again: %v", err)
	}
	if tree(t, w.Root) != before {
		t.Errorf("a refused import left %s", tree(t, w.Root))
	}

	t.Setenv("HARBOUR_URL", "ws://localhost:9000/ocpp")
	t.Setenv("HARBOUR_PASSWORD", "from-the-environment")
	site, err := sitefile.Load(copied)
	if err != nil {
		t.Fatal(err)
	}
	if m := site.Entries[1].Chargers[0].Model; m.Name != "DC 350 kW" {
		t.Errorf("the far model is %q", m.Name)
	}
}

func TestAnImportThatCannotBeCompleteLeavesNothing(t *testing.T) {
	for name, text := range map[string]string{
		"missing model": "name: X\nchargers: { a: { model: ../gone, id: A } }\n",
		"variable":      "name: X\nchargers: { a: { model: \"${MODELS}/a\", id: A } }\n",
		"not a site":    "vendor: Acme\nname: X\n",
		"broken":        "name: [\n",
	} {
		dir := t.TempDir()
		write(t, filepath.Join(dir, "p", "site.yaml"), text)
		w := Workspace{filepath.Join(dir, "Plugyard")}
		project, err := OpenProject(filepath.Join(dir, "p", "site.yaml"))
		if err == nil {
			_, err = w.Import(project)
		}
		if err == nil {
			t.Errorf("%s: imported", name)
		}
		if _, err := os.Stat(w.Root); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s: left %s", name, tree(t, w.Root))
		}
	}
}

func TestALinkDoesNotLeadOutOfTheWorkspace(t *testing.T) {
	dir := t.TempDir()
	w := Workspace{filepath.Join(dir, "Plugyard")}
	write(t, filepath.Join(w.Root, "sites", "in", "site.yaml"), "name: in\n")
	write(t, filepath.Join(dir, "secret", "site.yaml"), "name: out\n")
	if !w.Contains(filepath.Join(w.Root, "sites", "in", "site.yaml")) || w.Contains(filepath.Join(w.Root, "..", "secret", "site.yaml")) {
		t.Error("the workspace does not tell inside from outside")
	}
	if err := os.Symlink(filepath.Join(dir, "secret"), filepath.Join(w.Root, "sites", "link")); err != nil {
		t.Skip("links cannot be made here")
	}
	if w.Contains(filepath.Join(w.Root, "sites", "link", "site.yaml")) {
		t.Error("a link counts as inside the workspace")
	}
}

func TestTheLibraryKeepsOneFilePerModel(t *testing.T) {
	w := Workspace{t.TempDir()}
	text, err := WriteModel(NewModel{Vendor: "Acme", Model: "Fast: $One", Firmware: "1.10", OCPP: "2.0.1", Phases: 1, Voltage: 400,
		EVSEs: []NewEVSE{{ID: 1, MaxPower: "50kW", Connectors: []NewConnector{{"CCS2"}, {"CHAdeMO"}}}}})
	if err != nil {
		t.Fatal(err)
	}
	first, err := w.AddModel("Acme/Fast: $One", text)
	if err != nil {
		t.Fatal(err)
	}
	if m := first.Model; m.Name != "Fast: $One" || m.Firmware != "1.10" || m.OCPPVersion() != "2.0.1" || len(m.Connectors) != 2 {
		t.Errorf("the model is %+v", m)
	}
	if again, err := w.AddModel("Acme/Fast: $One", text); err != nil || again.Path != first.Path {
		t.Errorf("the same model became %q: %v", again.Path, err)
	}

	// Two sites refer to the one file.
	for _, name := range []string{"North", "South"} {
		path, _, err := w.CreateSite(Draft{Name: name, CSMSURL: "ws://localhost", Speed: 1, Groups: []Group{{Model: Source{File: first.File}, ID: "A", Count: 1, Start: 1}}})
		if err != nil {
			t.Fatal(err)
		}
		p, err := OpenProject(path)
		if err != nil || len(p.Models) != 1 || p.Models[0] != first.Path {
			t.Errorf("%s refers to %v: %v", name, p, err)
		}
		if _, err := sitefile.Load(path); err != nil {
			t.Error(err)
		}
	}
	if all, _ := w.Models(); len(all) != 1 {
		t.Errorf("the library has %d models", len(all))
	}
}

func TestADuplicateKeepsEverythingButTheName(t *testing.T) {
	text := "# mine\nvendor: Acme\nmodel: 'Old'   # name\nfirmware: 1.0.0\nconnectors: [{ id: 1, type: CCS2, maxPower: 50kW }]\nsettings: { heartbeatInterval: 5m }\n"
	got, err := RenameModel([]byte(text), "New: one")
	if want := strings.Replace(text, "'Old'", `"New: one"`, 1); err != nil || string(got) != want {
		t.Errorf("got %v\n%s", err, got)
	}
}

func TestModelsStayInTheirFolders(t *testing.T) {
	w := Workspace{t.TempDir()}
	write(t, filepath.Join(w.Root, "secret.yaml"), "x: 1\n")
	write(t, filepath.Join(w.Root, "models", "broken.yaml"), "vendor: Acme\n")
	for _, file := range []string{"", ".", "..", "../secret.yaml", `..\secret.yaml`, "gone.yaml"} {
		if _, err := w.Model(file); err == nil {
			t.Errorf("%q is a model", file)
		}
	}
	if m, err := w.Model("broken.yaml"); err != nil || m.Model != nil || m.Problem == nil {
		t.Errorf("a broken file is %+v: %v", m, err)
	}
	out := t.TempDir()
	path, err := w.ExportModel("broken.yaml", out)
	if err != nil || read(t, path) != "vendor: Acme\n" {
		t.Errorf("exported to %q: %v", path, err)
	}
	var exists *ExistsError
	if _, err := w.ExportModel("broken.yaml", out); !errors.As(err, &exists) {
		t.Errorf("exporting again: %v", err)
	}
}
