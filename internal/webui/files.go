package webui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"

	"github.com/Amraa1/plugyard/internal/datadir"
	"github.com/Amraa1/plugyard/internal/model"
	"github.com/Amraa1/plugyard/internal/operations"
	"github.com/Amraa1/plugyard/internal/preferences"
	"github.com/Amraa1/plugyard/internal/sitefile"
	"github.com/Amraa1/plugyard/internal/store"
	"github.com/Amraa1/plugyard/internal/workspace"
)

// projectFiles decides which files the interface may use: those in the
// workspace, and site files elsewhere that the user opened by name while this
// server runs, with the Chargerfiles they refer to.
type projectFiles struct {
	preferences *Preferences
	// show opens a folder in the system's file manager.
	show func(folder string) error

	// writing keeps two requests from writing the same files.
	writing sync.Mutex
	mu      sync.Mutex
	opened  map[string]bool
	// key makes the marks that stand for secrets in an editor.
	key []byte
}

// projectView is a site file as the interface lists it. It holds no value from
// the file except the site's name and the paths of its models.
type projectView struct {
	Path      string   `json:"path"`
	Name      string   `json:"name"`
	Models    []string `json:"models"`
	Workspace bool     `json:"workspace"`
	// Saved says that Plugyard has a site from this file.
	Saved bool `json:"saved"`
	// Pending says that Plugyard's site has other settings than the file.
	Pending bool `json:"pending,omitempty"`
	// Problem says why the file cannot be used as it is.
	Problem string `json:"problem,omitempty"`
}

func (f *projectFiles) workspace() (workspace.Workspace, error) {
	root := workspace.DefaultRoot()
	if f.preferences != nil {
		reading, err := f.preferences.Store.Read()
		if err != nil {
			return workspace.Workspace{}, err
		}
		root = reading.Values.Workspace
	}
	if root == "" {
		return workspace.Workspace{}, refuse("choose a workspace folder in Preferences first")
	}
	return workspace.Workspace{Root: root}, nil
}

func refuse(format string, args ...any) error {
	return &operations.Error{Kind: operations.InvalidRequest, Err: fmt.Errorf(format, args...)}
}

// real is the one name of a file, whatever links lead to it.
func real(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	return filepath.Clean(path)
}

func (f *projectFiles) allowed(w workspace.Workspace, path string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.opened[real(path)] || w.Contains(path)
}

// project opens a site file that the user may use here.
func (f *projectFiles) project(path string) (*workspace.Project, workspace.Workspace, error) {
	w, err := f.workspace()
	if err != nil {
		return nil, w, err
	}
	if !filepath.IsAbs(path) || !f.allowed(w, path) {
		return nil, w, refuse("%s is outside the workspace; open it first", path)
	}
	p, err := workspace.OpenProject(path)
	if err != nil {
		return nil, w, refuse("%w", err)
	}
	return p, w, nil
}

// describe checks a site file the way "site up" would.
func describe(ctx context.Context, w workspace.Workspace, path string, saved map[string]bool) projectView {
	view := projectView{Path: path, Name: filepath.Base(filepath.Dir(path)), Models: []string{}, Workspace: w.Contains(path), Saved: saved[real(path)]}
	// The path is shown beside the problem already.
	problem := func(err error) string {
		return strings.TrimSpace(strings.TrimPrefix(hideURLs(err.Error()), path+":"))
	}
	p, err := workspace.OpenProject(path)
	if err != nil {
		view.Problem = problem(err)
		return view
	}
	view.Name, view.Models = p.Name, append(view.Models, p.Models...)
	site, err := loadSite(path)
	if err != nil {
		view.Problem = problem(err)
		return view
	}
	view.Pending = pending(ctx, site, view.Saved)
	return view
}

func loadSite(path string) (*sitefile.Site, error) {
	site, err := sitefile.Load(path)
	if err != nil {
		return nil, refuse("%w", err)
	}
	if _, err := operations.CheckSiteFile(site); err != nil {
		return nil, err
	}
	return site, nil
}

func savedFiles(sites []operations.InventorySite) map[string]bool {
	saved := map[string]bool{}
	for _, s := range sites {
		// Adding the file again is what brings back a site that is down.
		if s.File != "" && s.Status != operations.SiteDown {
			saved[real(s.File)] = true
		}
	}
	return saved
}

// serveFiles lists the site files that can be used here, the saved sites whose
// file is elsewhere, and the ones that have none.
func (l *liveInventory) serveFiles(w http.ResponseWriter, r *http.Request) {
	space, err := l.files.workspace()
	if err != nil {
		writeFailure(w, err)
		return
	}
	paths, err := space.Sites()
	if err != nil {
		writeFailure(w, err)
		return
	}
	sites, err := l.refresh(r.Context())
	if err != nil {
		writeFailure(w, err)
		return
	}
	type elsewhere struct {
		Site string `json:"site"`
		Path string `json:"path"`
	}
	answer := struct {
		Workspace string        `json:"workspace"`
		Projects  []projectView `json:"projects"`
		Elsewhere []elsewhere   `json:"elsewhere"`
		Unfiled   []string      `json:"unfiled"`
	}{space.Root, []projectView{}, []elsewhere{}, []string{}}
	saved := savedFiles(sites)
	listed := map[string]bool{}
	for _, path := range append(paths, l.files.list()...) {
		if !listed[real(path)] {
			listed[real(path)] = true
			answer.Projects = append(answer.Projects, describe(r.Context(), space, path, saved))
		}
	}
	for _, s := range sites {
		switch {
		case s.Standalone || s.Unsaved || s.SavedIssue != "" || s.Name == "" || s.Status == operations.SiteDown:
		case s.File == "":
			answer.Unfiled = append(answer.Unfiled, s.Name)
		case !listed[real(s.File)]:
			answer.Elsewhere = append(answer.Elsewhere, elsewhere{s.Name, s.File})
		}
	}
	writeJSON(w, http.StatusOK, answer)
}

func (f *projectFiles) list() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var paths []string
	for path := range f.opened {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	return paths
}

type pathRequest struct {
	Path string `json:"path"`
}

// openProjects reads every site file that is known, including those of saved
// sites, to find which models they use.
func (l *liveInventory) openProjects(space workspace.Workspace, sites []operations.InventorySite) []*workspace.Project {
	paths, _ := space.Sites()
	paths = append(paths, l.files.list()...)
	for _, s := range sites {
		if s.File != "" {
			paths = append(paths, s.File)
		}
	}
	var projects []*workspace.Project
	seen := map[string]bool{}
	for _, path := range paths {
		if seen[real(path)] {
			continue
		}
		seen[real(path)] = true
		if p, err := workspace.OpenProject(path); err == nil {
			projects = append(projects, p)
		}
	}
	return projects
}

// serveBrowse lists the folders and YAML files of a folder, to choose a site
// file from. It reads no file.
func serveBrowse(w http.ResponseWriter, r *http.Request) {
	var form struct {
		pathRequest
		// Models asks for the names that Chargerfiles have, too.
		Models bool `json:"models"`
	}
	if !readRequest(w, r, &form) {
		return
	}
	path := preferences.CleanPath(form.Path)
	if path == "" {
		path, _ = os.UserHomeDir()
	}
	if !filepath.IsAbs(path) {
		writeFailure(w, refuse("enter a complete path"))
		return
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		writeFailure(w, refuse("%w", err))
		return
	}
	answer := struct {
		Path    string   `json:"path"`
		Parent  string   `json:"parent"`
		Folders []string `json:"folders"`
		Files   []string `json:"files"`
	}{path, filepath.Dir(path), []string{}, []string{}}
	if answer.Parent == path {
		answer.Parent = ""
	}
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		// Follow a link to tell a folder from a file.
		info, err := os.Stat(filepath.Join(path, name))
		if err != nil {
			continue
		}
		switch ext := strings.ToLower(filepath.Ext(name)); {
		case info.IsDir():
			answer.Folders = append(answer.Folders, name)
		case info.Mode().IsRegular() && (ext == ".yaml" || ext == ".yml" || form.Models && workspace.IsChargerfileName(name)):
			answer.Files = append(answer.Files, name)
		}
	}
	writeJSON(w, http.StatusOK, answer)
}

// serveOpen lets the interface use a site file that the user named.
func (l *liveInventory) serveOpen(w http.ResponseWriter, r *http.Request) {
	var form pathRequest
	if !readRequest(w, r, &form) {
		return
	}
	space, err := l.files.workspace()
	if err != nil {
		writeFailure(w, err)
		return
	}
	path := preferences.CleanPath(form.Path)
	if !filepath.IsAbs(path) {
		writeFailure(w, refuse("enter the complete path of a site file"))
		return
	}
	// A file that is no site file stays closed.
	p, err := workspace.OpenProject(path)
	if err != nil {
		writeFailure(w, refuse("%w", err))
		return
	}
	sites, err := l.refresh(r.Context())
	if err != nil {
		writeFailure(w, err)
		return
	}
	l.files.mu.Lock()
	if !space.Contains(p.Path) {
		l.files.opened[real(p.Path)] = true
	}
	l.files.mu.Unlock()
	writeJSON(w, http.StatusOK, describe(r.Context(), space, p.Path, savedFiles(sites)))
}

// serveReveal shows the folder of a file, or the workspace without one, in the
// system's file manager.
func (f *projectFiles) serveReveal(w http.ResponseWriter, r *http.Request) {
	var form pathRequest
	if !readRequest(w, r, &form) {
		return
	}
	space, err := f.workspace()
	folder := space.Root
	if err == nil && form.Path != "" {
		if folder = filepath.Dir(form.Path); !filepath.IsAbs(form.Path) || !f.allowed(space, form.Path) {
			err = refuse("%s is outside the workspace; open it first", form.Path)
		}
	}
	if err == nil {
		if info, statErr := os.Stat(folder); statErr != nil || !info.IsDir() {
			err = refuse("the folder %s does not exist yet", folder)
		}
	}
	if err == nil {
		err = f.show(folder)
	}
	if err != nil {
		writeFailure(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"folder": folder})
}

func showFolder(folder string) error {
	name := "xdg-open"
	switch runtime.GOOS {
	case "windows":
		name = "explorer.exe"
	case "darwin":
		name = "open"
	}
	cmd := exec.Command(name, folder)
	if err := cmd.Start(); err != nil {
		return err
	}
	// Explorer reports a failure even when it opened the folder.
	go cmd.Wait()
	return nil
}

// serveImport copies an opened site file and its models into the workspace.
func (l *liveInventory) serveImport(w http.ResponseWriter, r *http.Request) {
	var form pathRequest
	if !readRequest(w, r, &form) {
		return
	}
	l.files.writing.Lock()
	defer l.files.writing.Unlock()
	p, space, err := l.files.project(form.Path)
	if err != nil {
		writeFailure(w, err)
		return
	}
	if space.Contains(p.Path) {
		writeFailure(w, refuse("%s is in the workspace already", p.Path))
		return
	}
	path, err := space.Import(p)
	if err != nil {
		writeFailure(w, err)
		return
	}
	writeJSON(w, http.StatusOK, describe(r.Context(), space, path, nil))
}

// serveAdd saves the site of a file with its chargers stopped, as "site up
// --no-start" does, and then starts it if asked to.
func (l *liveInventory) serveAdd(w http.ResponseWriter, r *http.Request) {
	var form struct {
		pathRequest
		Start bool `json:"start"`
	}
	if !readRequest(w, r, &form) {
		return
	}
	l.create(w, r, form.Start, func(context.Context, string) (operations.Definition, func(), error) {
		var none operations.Definition
		p, _, err := l.files.project(form.Path)
		if err != nil {
			return none, nil, err
		}
		site, err := loadSite(p.Path)
		if err != nil {
			return none, nil, err
		}
		return operations.SiteDefinition(site), nil, nil
	})
}

// writeSite writes a new site to the workspace, and returns the definition as
// the written file gives it.
func (l *liveInventory) writeSite(draft workspace.Draft) (def operations.Definition, undo func(), err error) {
	space, err := l.files.workspace()
	if err != nil {
		return def, nil, err
	}
	l.files.writing.Lock()
	defer l.files.writing.Unlock()
	path, undo, err := space.CreateSite(draft)
	if err != nil {
		return def, nil, err
	}
	site, err := loadSite(path)
	if err != nil {
		undo()
		return def, nil, err
	}
	return operations.SiteDefinition(site), undo, nil
}

// serveSaveAsFiles writes the files of a site that has none. The site keeps
// its state and may be running.
func (l *liveInventory) serveSaveAsFiles(w http.ResponseWriter, r *http.Request) {
	var form struct {
		Site string `json:"site"`
	}
	if !readRequest(w, r, &form) {
		return
	}
	l.change(w, r, func(ctx context.Context) (any, error) {
		dir, err := datadir.Path()
		if err != nil {
			return nil, err
		}
		if !store.Exists(dir, form.Site) {
			return nil, &operations.Error{Kind: operations.NotFound, Err: fmt.Errorf("no site is named %q", form.Site)}
		}
		saved, issue := store.Observe(ctx, store.Path(dir, form.Site))
		if issue != "" {
			return nil, &operations.Error{Kind: operations.Unavailable, Err: fmt.Errorf("the saved settings of site %q cannot be read", form.Site)}
		}
		draft, err := draftOf(saved)
		if err != nil {
			return nil, err
		}
		def, undo, err := l.writeSite(draft)
		if err != nil {
			return nil, err
		}
		if err := operations.AttachFile(ctx, dir, def); err != nil {
			undo()
			return nil, err
		}
		return map[string]string{"site": form.Site, "file": def.Meta.File}, nil
	})
}

// draftOf turns a saved site back into files. A site without a file came from
// the form, so its models are ready-made ones and its chargers share a CSMS.
// AttachFile checks the result against everything that is saved.
func draftOf(saved store.Site) (workspace.Draft, error) {
	d := workspace.Draft{Name: saved.Meta.Name, Speed: saved.Meta.Speed}
	if saved.Meta.File != "" || saved.Meta.Implicit || len(saved.Chargers) == 0 {
		return d, &operations.Error{Kind: operations.Conflict, Err: fmt.Errorf("site %q has a file already or cannot have one", d.Name)}
	}
	ready := map[string]model.Generic{}
	for _, g := range model.Generics() {
		text, err := json.Marshal(g.Model)
		if err != nil {
			return d, err
		}
		ready[string(text)] = g
	}
	groups := map[string]int{}
	for _, c := range saved.Chargers {
		text, err := json.Marshal(c.Spec.Model)
		if err != nil {
			return d, err
		}
		g, ok := ready[string(text)]
		if !ok {
			return d, &operations.Error{Kind: operations.Conflict, Err: fmt.Errorf("the model of charger %q is not a ready-made one, so its file cannot be written", c.ID)}
		}
		d.CSMSURL, d.InsecureSkipVerify = c.Spec.CSMSURL, c.Spec.InsecureSkipVerify
		at, ok := groups[g.ID]
		if !ok {
			at = len(d.Groups)
			groups[g.ID] = at
			d.Groups = append(d.Groups, workspace.Group{Model: workspace.Source{ReadyMade: g}})
		}
		d.Groups[at].IDs = append(d.Groups[at].IDs, c.ID)
	}
	return d, nil
}

// fileExists finds the file that a write would have replaced.
func fileExists(err error) (string, bool) {
	var exists *workspace.ExistsError
	if errors.As(err, &exists) {
		return exists.Path, true
	}
	return "", false
}
