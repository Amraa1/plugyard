package webui

import (
	"bytes"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/Amraa1/plugyard/internal/model"
	"github.com/Amraa1/plugyard/internal/preferences"
	"github.com/Amraa1/plugyard/internal/workspace"
)

// modelChoice is a model that a charger can have: a ready-made one, or a
// Chargerfile in the library.
type modelChoice struct {
	source workspace.Source
	model  *model.Model
	text   []byte
}

type modelChoices map[string]modelChoice

// libraryID tells the ID of a library model from that of a ready-made one.
func libraryID(file string) string { return "file:" + file }

// models returns the models to choose from. The ready-made ones are there even
// when the library cannot be read.
func (f *projectFiles) models() modelChoices {
	all := modelChoices{}
	for _, g := range model.Generics() {
		all[g.ID] = modelChoice{workspace.Source{ReadyMade: g}, g.Model, workspace.ReadyMade(g)}
	}
	if space, err := f.workspace(); err == nil {
		library, _ := space.Models()
		for _, m := range library {
			if m.Model != nil {
				all[libraryID(m.File)] = modelChoice{workspace.Source{File: m.File}, m.Model, m.Text}
			}
		}
	}
	return all
}

type modelView struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Protocol  string `json:"protocol"`
	Connector string `json:"connector"`

	Vendor   string     `json:"vendor"`
	Firmware string     `json:"firmware"`
	EVSEs    []evseView `json:"evses"`
	// Path is empty for a ready-made model that no site uses yet.
	Path    string `json:"path,omitempty"`
	Library bool   `json:"library,omitempty"`
	// UsedBy names the sites whose files refer to the model.
	UsedBy  []string `json:"usedBy"`
	Problem string   `json:"problem,omitempty"`
}

type evseView struct {
	Power      float64  `json:"power"`
	Connectors []string `json:"connectors"`
}

func viewModel(id string, m *model.Model) modelView {
	view := modelView{ID: id, UsedBy: []string{}, EVSEs: []evseView{}}
	if m == nil {
		return view
	}
	view.Name, view.Protocol, view.Vendor, view.Firmware = m.Name, m.OCPPVersion(), m.Vendor, m.Firmware
	view.Connector = m.Connectors[0].Type
	for _, e := range m.EVSEs {
		one := evseView{Power: float64(e.MaxPower)}
		for _, c := range e.Connectors {
			one.Connectors = append(one.Connectors, c.Type)
		}
		view.EVSEs = append(view.EVSEs, one)
	}
	return view
}

func libraryView(m workspace.LibraryModel) modelView {
	view := viewModel(libraryID(m.File), m.Model)
	view.Path, view.Library = m.Path, true
	if m.Problem != nil {
		view.Name, view.Problem = m.File, m.Problem.Error()
	}
	return view
}

// serveModels lists the ready-made models and the library, with the sites that
// use each. A ready-made model that a site uses is a file too, which is listed
// as that model for as long as it is unchanged.
func (l *liveInventory) serveModels(w http.ResponseWriter, r *http.Request) {
	views := []modelView{}
	ready := map[string]int{}
	for _, g := range model.Generics() {
		ready[string(workspace.ReadyMade(g))] = len(views)
		views = append(views, viewModel(g.ID, g.Model))
	}
	space, err := l.files.workspace()
	if err != nil {
		// The ready-made models need no workspace.
		writeJSON(w, http.StatusOK, views)
		return
	}
	library, err := space.Models()
	if err != nil {
		writeFailure(w, err)
		return
	}
	sites, err := l.refresh(r.Context())
	if err != nil {
		writeFailure(w, err)
		return
	}
	users := map[string][]string{}
	for _, p := range l.openProjects(space, sites) {
		for _, path := range p.Models {
			users[real(path)] = append(users[real(path)], p.Name)
		}
	}
	for _, m := range library {
		at, same := ready[string(m.Text)]
		if same {
			views[at].Path = m.Path
		} else {
			at = len(views)
			views = append(views, libraryView(m))
		}
		names := append(views[at].UsedBy, users[real(m.Path)]...)
		slices.Sort(names)
		views[at].UsedBy = slices.Compact(names)
	}
	writeJSON(w, http.StatusOK, views)
}

// newModel is the form for a model, with every value as typed.
type newModel struct {
	Vendor   string `json:"vendor"`
	Model    string `json:"model"`
	Firmware string `json:"firmware"`
	Protocol string `json:"protocol"`
	Phases   string `json:"phases"`
	Voltage  string `json:"voltage"`
	EVSEs    []struct {
		Power      string `json:"power"`
		Connectors string `json:"connectors"`
	} `json:"evses"`
}

// modelProblem finds the field that a problem with a Chargerfile is about.
var modelProblem = regexp.MustCompile(`^(vendor|model|firmware|voltage|phases|evses\[(\d+)\]: (maxPower|connectors)|evses\[(\d+)\]\.connectors)(?:\[\d+\])?\b:? *`)

// chargerfile writes the form as a Chargerfile. The errors name the invalid
// fields, such as evses.0.power, in the simulator's own words.
func (n newModel) chargerfile() ([]byte, map[string]string, error) {
	invalid := map[string]string{}
	m := workspace.NewModel{Vendor: strings.TrimSpace(n.Vendor), Model: strings.TrimSpace(n.Model), Firmware: strings.TrimSpace(n.Firmware), OCPP: n.Protocol}
	for field, value := range map[string]string{"vendor": m.Vendor, "model": m.Model, "firmware": m.Firmware, "protocol": m.OCPP} {
		if value == "" {
			invalid[field] = "required"
		}
	}
	var err error
	if m.Phases, err = strconv.Atoi(strings.TrimSpace(n.Phases)); err != nil {
		invalid["phases"] = "phases"
	}
	if m.Voltage, err = strconv.ParseFloat(strings.TrimSpace(n.Voltage), 64); err != nil {
		invalid["voltage"] = "voltage"
	}
	if len(n.EVSEs) == 0 {
		return nil, nil, refuse("a model needs at least one EVSE")
	}
	for i, e := range n.EVSEs {
		at := "evses." + strconv.Itoa(i)
		one := workspace.NewEVSE{ID: i + 1, MaxPower: strings.TrimSpace(e.Power)}
		if one.MaxPower == "" {
			invalid[at+".power"] = "required"
		}
		for _, kind := range strings.Split(e.Connectors, ",") {
			if kind = strings.TrimSpace(kind); kind != "" {
				one.Connectors = append(one.Connectors, workspace.NewConnector{Type: kind})
			}
		}
		if len(one.Connectors) == 0 {
			invalid[at+".connectors"] = "required"
		}
		m.EVSEs = append(m.EVSEs, one)
	}
	if len(invalid) > 0 {
		return nil, invalid, nil
	}
	text, err := workspace.WriteModel(m)
	if err != nil {
		return nil, nil, err
	}
	if _, err := model.Parse(text); err != nil {
		for _, line := range strings.Split(err.Error(), "\n") {
			found := modelProblem.FindStringSubmatch(line)
			if found == nil {
				return nil, nil, refuse("%w", err)
			}
			field := found[1]
			if index := found[2] + found[4]; index != "" {
				field = "evses." + index + ".power"
				if found[3] != "maxPower" {
					field = "evses." + index + ".connectors"
				}
			}
			invalid[field] = line
		}
		return nil, invalid, nil
	}
	return text, nil, nil
}

// add saves a Chargerfile to the library and answers with it.
func (f *projectFiles) add(w http.ResponseWriter, name string, text []byte) {
	space, err := f.workspace()
	if err != nil {
		writeFailure(w, err)
		return
	}
	f.writing.Lock()
	defer f.writing.Unlock()
	m, err := space.AddModel(name, text)
	if err != nil {
		writeFailure(w, err)
		return
	}
	writeJSON(w, http.StatusOK, libraryView(m))
}

// modelFile names a new Chargerfile after its model.
func modelFile(vendor, name string) string {
	return strings.ToLower(strings.Join(strings.Fields(vendor+" "+name), "-")) + ".yaml"
}

func (f *projectFiles) serveNewModel(w http.ResponseWriter, r *http.Request) {
	var form newModel
	if !readRequest(w, r, &form) {
		return
	}
	text, invalid, err := form.chargerfile()
	if err != nil {
		writeFailure(w, err)
		return
	}
	if len(invalid) > 0 {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"errors": invalid})
		return
	}
	f.add(w, modelFile(form.Vendor, form.Model), text)
}

// serveDuplicateModel copies a model under another name, with everything else
// that its Chargerfile says.
func (f *projectFiles) serveDuplicateModel(w http.ResponseWriter, r *http.Request) {
	var form struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if !readRequest(w, r, &form) {
		return
	}
	from, ok := f.models()[form.ID]
	if !ok {
		writeFailure(w, refuse("there is no model %q", form.ID))
		return
	}
	f.addRenamed(w, from.text, from.model.Name, form.Name)
}

// addRenamed saves a Chargerfile to the library under a new name of its model,
// which must not be the old one.
func (f *projectFiles) addRenamed(w http.ResponseWriter, source []byte, old, name string) {
	name, reason := strings.TrimSpace(name), ""
	if name == "" {
		reason = "required"
	} else if name == old {
		reason = "sameName"
	}
	var text []byte
	vendor := ""
	if reason == "" {
		var err error
		if text, err = workspace.RenameModel(source, name); err != nil {
			writeFailure(w, refuse("%w", err))
			return
		}
		if m, err := model.Parse(text); err != nil {
			reason = err.Error()
		} else {
			vendor = m.Vendor
		}
	}
	if reason != "" {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"errors": map[string]string{"name": reason}})
		return
	}
	f.add(w, modelFile(vendor, name), text)
}

// serveImportModel copies a Chargerfile that the user named to the library.
func (f *projectFiles) serveImportModel(w http.ResponseWriter, r *http.Request) {
	var form pathRequest
	if !readRequest(w, r, &form) {
		return
	}
	path := preferences.CleanPath(form.Path)
	if !filepath.IsAbs(path) {
		writeFailure(w, refuse("enter the complete path of a Chargerfile"))
		return
	}
	text, err := workspace.ReadModel(path)
	if err != nil {
		writeFailure(w, refuse("%w", err))
		return
	}
	for _, known := range f.models() {
		if known.source.File != "" && bytes.Equal(known.text, text) {
			f.add(w, known.source.File, text) // The library has it, whatever its name.
			return
		}
	}
	f.add(w, filepath.Base(path), text)
}

// serveExportModel copies a model to a folder that the user named.
func (f *projectFiles) serveExportModel(w http.ResponseWriter, r *http.Request) {
	var form struct {
		ID     string `json:"id"`
		Folder string `json:"folder"`
	}
	if !readRequest(w, r, &form) {
		return
	}
	folder := preferences.CleanPath(form.Folder)
	from, ok := f.models()[form.ID]
	if !ok || !filepath.IsAbs(folder) {
		writeFailure(w, refuse("choose a model and a folder to copy it to"))
		return
	}
	var path string
	var err error
	if from.source.File == "" {
		path, err = workspace.ExportReadyMade(from.source.ReadyMade, folder)
	} else {
		var space workspace.Workspace
		if space, err = f.workspace(); err == nil {
			path, err = space.ExportModel(from.source.File, folder)
		}
	}
	if err != nil {
		writeFailure(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"path": path})
}
