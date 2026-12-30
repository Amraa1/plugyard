// Package workspace keeps the site files and Chargerfiles that the Web UI
// creates in a folder of the user's, as ordinary files that every command can
// use (see docs/adr/0020). It never overwrites a file.
package workspace

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	"go.yaml.in/yaml/v3"

	"github.com/Amraa1/plugyard/internal/model"
	"github.com/Amraa1/plugyard/internal/sitefile"
	"github.com/Amraa1/plugyard/schemas"
)

// maxFileSize is far more than a site file or Chargerfile needs. It keeps a
// file chosen by mistake from filling the memory.
const maxFileSize = 4 << 20

// Workspace is the folder at Root. It has the folders sites and models, which
// the first file saved to them creates.
type Workspace struct{ Root string }

// DefaultRoot is the workspace until the user chooses another, or empty when
// the user has no home folder.
func DefaultRoot() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, "Plugyard")
}

// ExistsError says that a file was left alone because it is there already.
type ExistsError struct{ Path string }

func (e *ExistsError) Error() string {
	return fmt.Sprintf("%s already exists and was left alone", e.Path)
}

// Draft is a site to write as files.
type Draft struct {
	Name               string
	CSMSURL            string
	InsecureSkipVerify bool
	Speed              float64
	Groups             []Group
}

// Group is one entry of a site file: chargers of one model. They have the
// listed IDs, or those of the template ID with Count and Start.
type Group struct {
	Model Source
	IDs   []string
	ID    string
	Count int
	Start int
}

// Source is where the model of a group comes from: a file of the library, or
// a ready-made model, which becomes one.
type Source struct {
	File      string
	ReadyMade model.Generic
}

func (s Source) key() string {
	if s.File != "" {
		return "file:" + s.File
	}
	return s.ReadyMade.ID
}

type siteYAML struct {
	Name        string            `yaml:"name"`
	CSMS        *csmsYAML         `yaml:"csms,omitempty"`
	Speed       float64           `yaml:"speed,omitempty"`
	ConnectRate float64           `yaml:"connectRate,omitempty"`
	EVs         map[string]evYAML `yaml:"evs,omitempty"`
	Log         *logYAML          `yaml:"log,omitempty"`
	Uploads     *uploadsYAML      `yaml:"uploads,omitempty"`
	Chargers    yaml.Node         `yaml:"chargers"`

	refs references
}

type csmsYAML struct {
	URL string `yaml:"url"`
	// Password is an environment reference, never a password.
	Password           string `yaml:"password,omitempty"`
	InsecureSkipVerify bool   `yaml:"insecureSkipVerify,omitempty"`
}

type logYAML struct {
	MaxSize string `yaml:"maxSize,omitempty"`
	Files   int    `yaml:"files,omitempty"`
}

type uploadsYAML struct {
	Allow              []string `yaml:"allow"`
	InsecureSkipVerify bool     `yaml:"insecureSkipVerify,omitempty"`
}

type entryYAML struct {
	Model string     `yaml:"model"`
	Name  string     `yaml:"name,omitempty"`
	ID    string     `yaml:"id,omitempty"`
	Count int        `yaml:"count,omitempty"`
	Start *int       `yaml:"start,omitempty"`
	IDs   []string   `yaml:"ids,omitempty"`
	EV    string     `yaml:"ev,omitempty"`
	CSMS  *csmsYAML  `yaml:"csms,omitempty"`
	State *stateYAML `yaml:"state,omitempty"`
	// OCPPConfig has environment references only.
	OCPPConfig map[string]string `yaml:"ocppConfig,omitempty"`
}

// CreateSite writes a site file for the draft, and a Chargerfile for each of
// its models that the workspace does not have yet. An identical site file is
// used as it is, so that a repeated request changes nothing. undo removes
// what was written, for a caller that could not use it.
func (w Workspace) CreateSite(draft Draft) (path string, undo func(), err error) {
	files := &written{}
	defer func() {
		if err != nil {
			files.undo()
		}
	}()
	refs := map[string]string{}
	for _, g := range draft.Groups {
		key := g.Model.key()
		if refs[key] != "" {
			continue
		}
		if g.Model.File != "" {
			m, err := w.Model(g.Model.File)
			if err != nil {
				return "", nil, err
			}
			refs[key] = m.Path
			continue
		}
		at, err := w.addModel(files, key+".yaml", ReadyMade(g.Model.ReadyMade))
		if err != nil {
			return "", nil, err
		}
		refs[key] = at
	}
	// A site folder is two levels below the workspace.
	text, err := draft.render(func(s Source) string { return "../../models/" + filepath.Base(refs[s.key()]) })
	if err != nil {
		return "", nil, err
	}
	path, err = w.addSite(files, draft.Name, text, 0o644, false)
	if err != nil {
		return "", nil, err
	}
	return path, files.undo, nil
}

func schemaLine(kind string) string {
	return "# yaml-language-server: $schema=" + schemas.URL(kind) + "\n"
}

// literal writes a value so that a site file does not read an environment
// reference in it.
func literal(value string) string { return strings.ReplaceAll(value, "$", "$$") }

func (d Draft) render(modelRef func(Source) string) ([]byte, error) {
	file := siteYAML{
		Name:     d.Name,
		CSMS:     &csmsYAML{URL: d.CSMSURL, InsecureSkipVerify: d.InsecureSkipVerify},
		Chargers: yaml.Node{Kind: yaml.MappingNode},
	}
	if d.Speed != 1 {
		file.Speed = d.Speed
	}
	for _, g := range d.Groups {
		entry := entryYAML{Model: modelRef(g.Model), ID: g.ID, IDs: g.IDs}
		if len(g.IDs) == 0 && strings.Contains(g.ID, "{") {
			entry.Count = g.Count
			if g.Start != 1 {
				entry.Start = &g.Start
			}
		}
		if err := file.add(entry); err != nil {
			return nil, err
		}
	}
	return file.encode()
}

func (f *siteYAML) add(entry entryYAML) error {
	var value yaml.Node
	if err := value.Encode(entry); err != nil {
		return err
	}
	f.Chargers.Content = append(f.Chargers.Content,
		&yaml.Node{Kind: yaml.ScalarNode, Value: fmt.Sprintf("group-%d", len(f.Chargers.Content)/2+1)}, &value)
	return nil
}

func (f *siteYAML) encode() ([]byte, error) {
	var root yaml.Node
	if err := root.Encode(f); err != nil {
		return nil, err
	}
	f.escape(&root)
	var out bytes.Buffer
	out.WriteString(schemaLine("site"))
	enc := yaml.NewEncoder(&out)
	enc.SetIndent(2)
	if err := enc.Encode(&root); err != nil {
		return nil, err
	}
	return out.Bytes(), enc.Close()
}

// escape makes every text of a site file literal, except for environment
// references: a password, and what stands for another secret.
func (f *siteYAML) escape(node *yaml.Node) {
	if f.refs.has(node.Value) {
		node.Style = yaml.DoubleQuotedStyle // The value stays a text.
		return
	}
	node.Value = literal(node.Value)
	for i, child := range node.Content {
		if node.Kind == yaml.MappingNode && i%2 == 1 && node.Content[i-1].Value == "password" {
			continue
		}
		f.escape(child)
	}
}

// addModel returns the path of a file in models with the given text. A file
// of that name with another text is left alone, and the new one gets a number.
func (w Workspace) addModel(files *written, name string, text []byte) (string, error) {
	dir := filepath.Join(w.Root, "models")
	if err := files.mkdir(dir); err != nil {
		return "", err
	}
	ext := filepath.Ext(name)
	for n := 1; ; n++ {
		path := filepath.Join(dir, name)
		if n > 1 {
			path = filepath.Join(dir, fmt.Sprintf("%s-%d%s", strings.TrimSuffix(name, ext), n, ext))
		}
		have, err := readFile(path)
		if err == nil && bytes.Equal(have, text) {
			return path, nil
		}
		if err == nil || !errors.Is(err, os.ErrNotExist) {
			if _, statErr := os.Lstat(path); statErr != nil {
				return "", err
			}
			continue
		}
		return path, files.create(path, text, 0o644)
	}
}

// addSite writes a site file to a folder of its own, named after the site.
// With fresh, an identical site file counts as a conflict too.
func (w Workspace) addSite(files *written, name string, text []byte, mode os.FileMode, fresh bool) (string, error) {
	for n := 1; ; n++ {
		folder := folderName(name)
		if n > 1 {
			folder = fmt.Sprintf("%s-%d", folder, n)
		}
		path := filepath.Join(w.Root, "sites", folder, sitefile.DefaultName)
		entries, err := os.ReadDir(filepath.Dir(path))
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		if len(entries) == 0 {
			if err := files.mkdir(filepath.Dir(path)); err != nil {
				return "", err
			}
			return path, files.create(path, text, mode)
		}
		// Another site can have the same folder name, such as a/b and a-b.
		have, err := readFile(path)
		if err != nil {
			continue
		}
		if !fresh && bytes.Equal(have, text) {
			return path, nil
		}
		if other, err := sitefile.Name(path); err != nil || other == name {
			return "", &ExistsError{path}
		}
	}
}

// folderName turns a site name into a folder name that every system accepts.
func folderName(site string) string {
	name := strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("-_. ", r) {
			return r
		}
		return '-'
	}, site)
	if runes := []rune(name); len(runes) > 60 {
		name = string(runes[:60])
	}
	name = strings.Trim(name, ". ")
	base, _, _ := strings.Cut(strings.ToUpper(name), ".")
	base = strings.TrimSpace(base)
	device := len(base) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT"))
	if name == "" || device || base == "CON" || base == "PRN" || base == "AUX" || base == "NUL" {
		return "site-" + name
	}
	return name
}

// Sites returns the site files of the workspace, in order.
func (w Workspace) Sites() ([]string, error) {
	folders, err := os.ReadDir(filepath.Join(w.Root, "sites"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, folder := range folders {
		path := filepath.Join(w.Root, "sites", folder.Name(), sitefile.DefaultName)
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			paths = append(paths, path)
		}
	}
	sort.Strings(paths)
	return paths, nil
}

// Contains reports whether a path is inside the workspace, also after
// following links, so that a link does not lead out of it unnoticed.
func (w Workspace) Contains(path string) bool {
	root, err := filepath.EvalSymlinks(w.Root)
	if err != nil {
		return false
	}
	path, err = filepath.EvalSymlinks(path)
	return err == nil && within(root, path)
}

func within(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

func readFile(path string) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a file", path)
	}
	if info.Size() > maxFileSize {
		return nil, fmt.Errorf("%s is too large for a site file or Chargerfile", path)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, maxFileSize+1))
}

// written remembers new files and folders, so that they can be taken back.
type written struct{ paths []string }

func (f *written) mkdir(dir string) error {
	if info, err := os.Stat(dir); err == nil {
		if !info.IsDir() {
			return fmt.Errorf("%s is not a folder", dir)
		}
		return nil
	}
	if parent := filepath.Dir(dir); parent != dir {
		if err := f.mkdir(parent); err != nil {
			return err
		}
	}
	if err := os.Mkdir(dir, 0o755); err != nil {
		if errors.Is(err, os.ErrExist) {
			return nil
		}
		return err
	}
	f.paths = append(f.paths, dir)
	return nil
}

func (f *written) create(path string, text []byte, mode os.FileMode) error {
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode)
	if errors.Is(err, os.ErrExist) {
		return &ExistsError{path}
	}
	if err != nil {
		return err
	}
	f.paths = append(f.paths, path)
	_, err = file.Write(text)
	return errors.Join(err, file.Close())
}

// undo removes the files again, and the folders that are empty after that.
func (f *written) undo() {
	for i := len(f.paths) - 1; i >= 0; i-- {
		_ = os.Remove(f.paths[i])
	}
	f.paths = nil
}
