package webui

import (
	"bytes"
	"errors"
	"net/http"
	"path/filepath"
	"sort"

	"github.com/Amraa1/plugyard/internal/model"
	"github.com/Amraa1/plugyard/internal/workspace"
)

// editing reads a configuration file that the user may use here, with its secrets
// hidden.
func (f *projectFiles) editing(path string) (*workspace.Text, workspace.Workspace, error) {
	w, err := f.workspace()
	if err != nil {
		return nil, w, err
	}
	if !filepath.IsAbs(path) || !f.allowed(w, path) {
		return nil, w, refuse("%s is outside the workspace; open it first", path)
	}
	text, err := workspace.ReadText(path, f.key)
	if err != nil {
		return nil, w, refuse("%w", err)
	}
	return text, w, nil
}

type editRequest struct {
	pathRequest
	Text string `json:"text"`
	// Version is that of the file the text was made from.
	Version string   `json:"version"`
	Kind    fileKind `json:"kind"`
}

// fileKind says what a text is, and so how to check it. A site file has none.
type fileKind string

const (
	chargerfileKind fileKind = "model"
	scenarioKind    fileKind = "scenario"
)

func (f *projectFiles) serveRead(w http.ResponseWriter, r *http.Request) {
	var form pathRequest
	if !readRequest(w, r, &form) {
		return
	}
	text, _, err := f.editing(form.Path)
	if err != nil {
		writeFailure(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"text": text.Shown, "version": text.Version})
}

// check restores the secrets of an edited text and finds what is wrong with it.
func check(current *workspace.Text, form editRequest) (string, []workspace.Problem) {
	restored, problems := current.Restore(form.Text)
	if len(problems) == 0 {
		switch form.Kind {
		case chargerfileKind:
			problems = workspace.CheckModel(restored)
		case scenarioKind:
			problems = workspace.CheckScenario(restored)
		default:
			problems = workspace.CheckSite(restored, filepath.Dir(form.Path))
		}
	}
	for i := range problems {
		problems[i].Message = hideURLs(current.Conceal(problems[i].Message))
	}
	return restored, append([]workspace.Problem{}, problems...)
}

// refModel names a model that a site file refers to.
type refModel struct {
	Ref string `json:"ref"`
	// ID is that of the model in the list of models, if it is there.
	ID        string `json:"id,omitempty"`
	Name      string `json:"name"`
	Protocol  string `json:"protocol"`
	Connector string `json:"connector"`
}

// libraryIDs gives the IDs that the models of the library have in the list of
// models, by their files.
func libraryIDs(space workspace.Workspace) map[string]string {
	ids := map[string]string{}
	library, _ := space.Models()
	for _, m := range library {
		ids[real(m.Path)] = libraryID(m.File)
		for _, g := range model.Generics() {
			if bytes.Equal(workspace.ReadyMade(g), m.Text) {
				ids[real(m.Path)] = g.ID
			}
		}
	}
	return ids
}

// cannotSave answers with the problems of a text that cannot be saved.
func cannotSave(w http.ResponseWriter, problems []workspace.Problem) bool {
	for _, p := range problems {
		if !p.Warning {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"problems": problems})
			return true
		}
	}
	return false
}

// serveCopyModel saves an edited Chargerfile as a new model of the library,
// and leaves the one it was made from as it is.
func (f *projectFiles) serveCopyModel(w http.ResponseWriter, r *http.Request) {
	var form struct {
		editRequest
		Name string `json:"name"`
	}
	if !readRequest(w, r, &form) {
		return
	}
	current, _, err := f.editing(form.Path)
	if err != nil {
		writeFailure(w, err)
		return
	}
	form.Kind = chargerfileKind
	restored, problems := check(current, form.editRequest)
	if cannotSave(w, problems) {
		return
	}
	old := ""
	if m, err := workspace.LoadModel(form.Path); err == nil {
		old = m.Name
	}
	f.addRenamed(w, []byte(restored), old, form.Name)
}

// serveCheck finds what is wrong with an edited text, without saving it.
func (f *projectFiles) serveCheck(w http.ResponseWriter, r *http.Request) {
	var form editRequest
	if !readRequest(w, r, &form) {
		return
	}
	current, space, err := f.editing(form.Path)
	if err != nil {
		writeFailure(w, err)
		return
	}
	restored, problems := check(current, form)
	known := libraryIDs(space)
	models := []refModel{}
	for ref, path := range workspace.SiteModels(restored, filepath.Dir(form.Path)) {
		if m, err := workspace.LoadModel(path); err == nil {
			models = append(models, refModel{ref, known[real(path)], m.Name, m.OCPPVersion(), m.Connectors[0].Type})
		}
	}
	sort.Slice(models, func(i, j int) bool { return models[i].Ref < models[j].Ref })
	writeJSON(w, http.StatusOK, map[string]any{"problems": problems, "models": models, "version": current.Version})
}

// serveWrite saves an edited text over the file it was made from. It refuses
// a text that "site up" would, and a file that has changed since.
func (f *projectFiles) serveWrite(w http.ResponseWriter, r *http.Request) {
	var form editRequest
	if !readRequest(w, r, &form) {
		return
	}
	f.writing.Lock()
	defer f.writing.Unlock()
	current, _, err := f.editing(form.Path)
	if err != nil {
		writeFailure(w, err)
		return
	}
	changed := func() {
		writeJSON(w, http.StatusConflict, map[string]string{"kind": "fileChanged", "message": workspace.ErrChanged.Error()})
	}
	if current.Version != form.Version {
		changed()
		return
	}
	restored, problems := check(current, form)
	if cannotSave(w, problems) {
		return
	}
	err = current.Replace(form.Path, restored)
	if errors.Is(err, workspace.ErrChanged) {
		changed()
		return
	}
	if err != nil {
		writeFailure(w, err)
		return
	}
	saved, _, err := f.editing(form.Path)
	if err != nil {
		writeFailure(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"text": saved.Shown, "version": saved.Version})
}

// serveModelRef says how a site file refers to a model.
func (f *projectFiles) serveModelRef(w http.ResponseWriter, r *http.Request) {
	var form struct {
		pathRequest
		ID string `json:"id"`
	}
	if !readRequest(w, r, &form) {
		return
	}
	f.writing.Lock()
	defer f.writing.Unlock()
	_, space, err := f.editing(form.Path)
	if err != nil {
		writeFailure(w, err)
		return
	}
	choice, ok := f.models()[form.ID]
	if !ok {
		writeFailure(w, refuse("there is no model %q", form.ID))
		return
	}
	ref, err := space.ModelRef(form.Path, choice.source)
	if err != nil {
		writeFailure(w, err)
		return
	}
	m := choice.model
	writeJSON(w, http.StatusOK, refModel{ref, form.ID, m.Name, m.OCPPVersion(), m.Connectors[0].Type})
}
