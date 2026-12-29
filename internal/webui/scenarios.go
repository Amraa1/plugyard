package webui

import (
	"net/http"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Amraa1/plugyard/internal/operations"
	"github.com/Amraa1/plugyard/internal/preferences"
	"github.com/Amraa1/plugyard/internal/scenario"
	"github.com/Amraa1/plugyard/internal/workspace"
)

// scenarioView is a scenario file as the interface lists it.
type scenarioView struct {
	Path  string `json:"path"`
	Name  string `json:"name"`
	Steps int    `json:"steps"`
	// Length is the time of the last step, in milliseconds.
	Length    int64 `json:"length"`
	Workspace bool  `json:"workspace"`
	// Problem says why the scenario cannot run as it is.
	Problem string `json:"problem,omitempty"`
}

func describeScenario(space workspace.Workspace, path string) scenarioView {
	view := scenarioView{Path: path, Name: filepath.Base(path), Workspace: space.Contains(path)}
	s, err := scenario.Load(path)
	if err != nil {
		view.Problem = strings.TrimSpace(strings.TrimPrefix(hideURLs(err.Error()), path+":"))
		return view
	}
	view.Name, view.Steps, view.Length = s.Name, len(s.Steps), s.Duration().Milliseconds()
	return view
}

// serveScenarios lists the scenarios of the workspace and those that the user
// opened.
func (f *projectFiles) serveScenarios(w http.ResponseWriter, r *http.Request) {
	space, err := f.workspace()
	if err != nil {
		writeFailure(w, err)
		return
	}
	paths, err := space.Scenarios()
	if err != nil {
		writeFailure(w, err)
		return
	}
	listed := map[string]bool{}
	for _, path := range paths {
		listed[real(path)] = true
	}
	f.mu.Lock()
	var opened []string
	for path := range f.scenarios {
		if listed[path] {
			continue
		}
		opened = append(opened, path)
	}
	f.mu.Unlock()
	sort.Strings(opened)
	views := []scenarioView{}
	for _, path := range append(paths, opened...) {
		views = append(views, describeScenario(space, path))
	}
	writeJSON(w, http.StatusOK, map[string]any{"scenarios": views})
}

// addScenario saves a new file in the workspace and answers with it.
func (f *projectFiles) addScenario(w http.ResponseWriter, name string, text []byte) {
	f.writing.Lock()
	defer f.writing.Unlock()
	space, err := f.workspace()
	if err != nil {
		writeFailure(w, err)
		return
	}
	path, err := space.AddScenario(name, text)
	if err != nil {
		writeFailure(w, err)
		return
	}
	writeJSON(w, http.StatusOK, describeScenario(space, path))
}

func (f *projectFiles) serveNewScenario(w http.ResponseWriter, r *http.Request) {
	var form struct {
		Name string `json:"name"`
	}
	if !readRequest(w, r, &form) {
		return
	}
	name := strings.TrimSpace(form.Name)
	if name == "" {
		writeFailure(w, refuse("enter a name"))
		return
	}
	f.addScenario(w, name, workspace.NewScenario(name))
}

// serveOpenScenario lets the interface use a scenario file that the user named.
func (f *projectFiles) serveOpenScenario(w http.ResponseWriter, r *http.Request) {
	var form pathRequest
	if !readRequest(w, r, &form) {
		return
	}
	space, err := f.workspace()
	if err != nil {
		writeFailure(w, err)
		return
	}
	path := preferences.CleanPath(form.Path)
	if !filepath.IsAbs(path) {
		writeFailure(w, refuse("enter the complete path of a scenario file"))
		return
	}
	if _, err := workspace.ReadScenario(path); err != nil {
		writeFailure(w, refuse("%w", err))
		return
	}
	// The workspace lists only its own folder of scenarios.
	f.mu.Lock()
	f.scenarios[real(path)] = true
	f.mu.Unlock()
	if !space.Contains(path) {
		path = real(path)
	}
	writeJSON(w, http.StatusOK, describeScenario(space, path))
}

// serveImportScenario copies an opened scenario into the workspace as it is.
func (f *projectFiles) serveImportScenario(w http.ResponseWriter, r *http.Request) {
	var form pathRequest
	if !readRequest(w, r, &form) {
		return
	}
	if err := f.permit(form.Path); err != nil {
		writeFailure(w, err)
		return
	}
	text, err := workspace.ReadScenario(form.Path)
	if err != nil {
		writeFailure(w, refuse("%w", err))
		return
	}
	f.addScenario(w, filepath.Base(form.Path), text)
}

// permit refuses a file that the user has not let the interface use.
func (f *projectFiles) permit(path string) error {
	space, err := f.workspace()
	if err != nil {
		return err
	}
	if !filepath.IsAbs(path) || !f.allowed(space, path) {
		return refuse("%s is outside the workspace; open it first", path)
	}
	return nil
}

type stepView struct {
	Number int `json:"number"`
	// At is scenario time in milliseconds.
	At      int64  `json:"at"`
	Charger string `json:"charger"`
	Action  string `json:"action"`
}

// matchView is what the charger argument of a step finds in one site.
type matchView struct {
	Chargers []string `json:"chargers"`
	Problem  string   `json:"problem,omitempty"`
}

// servePreview shows the plan of an edited scenario, and which chargers of one
// site its steps would act on. It sends nothing to a charger.
func (f *projectFiles) servePreview(w http.ResponseWriter, r *http.Request) {
	var form struct {
		editRequest
		Site string `json:"site"`
	}
	if !readRequest(w, r, &form) {
		return
	}
	current, _, err := f.editing(form.Path)
	if err != nil {
		writeFailure(w, err)
		return
	}
	form.Kind = scenarioKind
	restored, problems := check(current, form.editRequest)
	if cannotSave(w, problems) {
		return
	}
	s, err := scenario.Parse([]byte(restored))
	if err != nil {
		writeFailure(w, refuse("%w", err))
		return
	}
	answer := struct {
		Name  string     `json:"name"`
		Steps []stepView `json:"steps"`
		// Matches is by the charger argument, which steps often share.
		Matches map[string]matchView `json:"matches"`
	}{s.Name, []stepView{}, map[string]matchView{}}
	for _, step := range s.Steps {
		answer.Steps = append(answer.Steps, stepView{step.Number, int64(step.At / time.Millisecond), step.Charger, step.Describe()})
	}
	if form.Site != "" {
		session, err := operations.Open(r.Context(), form.Site)
		if err != nil {
			writeFailure(w, err)
			return
		}
		defer session.Close()
		for _, step := range s.Steps {
			if _, done := answer.Matches[step.Charger]; done {
				continue
			}
			found := matchView{Chargers: []string{}}
			targets, err := session.Match(step.Charger, nil)
			if err != nil {
				found.Problem = err.Error()
			}
			for _, target := range targets {
				found.Chargers = append(found.Chargers, target.State.ChargePointID)
			}
			answer.Matches[step.Charger] = found
		}
	}
	writeJSON(w, http.StatusOK, answer)
}
