package webui

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"

	"github.com/Amraa1/plugyard/internal/datadir"
	"github.com/Amraa1/plugyard/internal/operations"
	"github.com/Amraa1/plugyard/internal/preferences"
	"github.com/Amraa1/plugyard/internal/sitefile"
	"github.com/Amraa1/plugyard/internal/store"
	"github.com/Amraa1/plugyard/internal/workspace"
)

// recovery is a saved site without a file: it never had one, or the file is
// gone. Its saved settings are enough to run it, except for passwords.
type recovery struct {
	Site string `json:"site"`
	// Path is where the file was.
	Path string `json:"path,omitempty"`
	// Down says that the site was taken down, so only a file brings it back.
	Down bool `json:"down,omitempty"`
	// Passwords counts the chargers that connect with a password.
	Passwords int `json:"passwords,omitempty"`
}

// gone reports whether there is no file at path. A file that cannot be read
// is still there.
func gone(path string) bool {
	_, err := os.Stat(path)
	return errors.Is(err, fs.ErrNotExist)
}

// savedWithoutFile reads a saved site, which must have no file or one that is
// gone.
func savedWithoutFile(ctx context.Context, name string) (dir string, saved store.Site, err error) {
	if dir, err = datadir.Path(); err != nil {
		return dir, saved, err
	}
	if !store.Exists(dir, name) {
		return dir, saved, &operations.Error{Kind: operations.NotFound, Err: fmt.Errorf("no site is named %q", name)}
	}
	saved, issue := store.Observe(ctx, store.Path(dir, name))
	if issue != "" {
		return dir, saved, &operations.Error{Kind: operations.Unavailable, Err: fmt.Errorf("the saved settings of site %q cannot be read", name)}
	}
	if saved.Meta.Implicit || len(saved.Chargers) == 0 || saved.Meta.File != "" && !gone(saved.Meta.File) {
		return dir, saved, &operations.Error{Kind: operations.Conflict, Err: fmt.Errorf("site %q has a file already or cannot have one", name)}
	}
	return dir, saved, nil
}

func passwords(saved store.Site) (n int) {
	for _, c := range saved.Chargers {
		if c.Spec.HasPassword {
			n++
		}
	}
	return n
}

// serveSaveAsFiles writes the files of a saved site that has none. The site
// keeps its state and may be running.
func (l *liveInventory) serveSaveAsFiles(w http.ResponseWriter, r *http.Request) {
	var form struct {
		Site string `json:"site"`
	}
	if !readRequest(w, r, &form) {
		return
	}
	l.change(w, r, func(ctx context.Context) (any, error) {
		dir, saved, err := savedWithoutFile(ctx, form.Site)
		if err != nil {
			return nil, err
		}
		space, err := l.files.workspace()
		if err != nil {
			return nil, err
		}
		l.files.writing.Lock()
		defer l.files.writing.Unlock()
		path, secrets, undo, err := space.Rebuild(saved)
		if err != nil {
			return nil, &operations.Error{Kind: operations.Conflict, Err: err}
		}
		def, err := rebuiltDefinition(path, secrets)
		if err == nil {
			err = operations.AttachFile(ctx, dir, def, saved.Meta.File)
		}
		if err != nil {
			undo()
			return nil, err
		}
		answer := map[string]any{"site": form.Site, "file": path}
		if passwords(saved) > 0 {
			answer["passwordVariable"] = workspace.PasswordVariable
		}
		if len(secrets) > 0 {
			answer["variables"] = slices.Sorted(maps.Keys(secrets))
		}
		return answer, nil
	})
}

// rebuiltDefinition reads a file that was just written. Its passwords are not
// known, only that there are some.
func rebuiltDefinition(path string, secrets map[string]string) (def operations.Definition, err error) {
	text, err := os.ReadFile(path)
	if err != nil {
		return def, err
	}
	site, err := sitefile.Parse(text, filepath.Dir(path), func(name string) (string, bool) {
		if name == workspace.PasswordVariable {
			return "unknown", true
		}
		value, ok := secrets[name]
		return value, ok
	})
	if err != nil {
		return def, &operations.Error{Kind: operations.Conflict, Err: err}
	}
	site.Path = path
	return operations.SiteDefinition(site), nil
}

// serveRelink uses the file that the user named for a saved site whose own is
// gone. It changes no setting: other ones in the file wait to be applied.
func (l *liveInventory) serveRelink(w http.ResponseWriter, r *http.Request) {
	var form struct {
		pathRequest
		Site string `json:"site"`
	}
	if !readRequest(w, r, &form) {
		return
	}
	l.change(w, r, func(ctx context.Context) (any, error) {
		dir, saved, err := savedWithoutFile(ctx, form.Site)
		if err != nil {
			return nil, err
		}
		space, err := l.files.workspace()
		if err != nil {
			return nil, err
		}
		path := preferences.CleanPath(form.Path)
		if !filepath.IsAbs(path) {
			return nil, refuse("enter the complete path of a site file")
		}
		p, err := workspace.OpenProject(path)
		if err != nil {
			return nil, refuse("%w", err)
		}
		if p.Name != form.Site {
			return nil, refuse("%s is the file of site %q, not of %q", p.Path, p.Name, form.Site)
		}
		if err := operations.RelinkFile(ctx, dir, form.Site, saved.Meta.File, p.Path); err != nil {
			return nil, err
		}
		l.files.open(space, p.Path)
		return describe(ctx, space, p.Path, map[string]bool{real(p.Path): !saved.Meta.Down}), nil
	})
}

// open lets the interface use a file outside the workspace.
func (f *projectFiles) open(space workspace.Workspace, path string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !space.Contains(path) {
		f.opened[real(path)] = true
	}
}
