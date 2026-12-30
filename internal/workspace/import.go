package workspace

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"

	"github.com/Amraa1/plugyard/internal/sitefile"
)

// Project is a site file anywhere on the machine, with the Chargerfiles it
// refers to.
type Project struct {
	Path string
	Name string
	// Models are the absolute paths of the Chargerfiles.
	Models []string

	text []byte
	mode os.FileMode
	refs []modelRef
}

// modelRef is one place in a site file that names a Chargerfile.
type modelRef struct {
	node *yaml.Node
	path string
}

// OpenProject reads the site file at path, or the site.yaml in the folder at
// path. It does not check the settings, and does not resolve environment
// references, apart from one in the site's name.
func OpenProject(path string) (*Project, error) {
	if info, err := os.Stat(path); err == nil && info.IsDir() {
		path = filepath.Join(path, sitefile.DefaultName)
	}
	text, err := readFile(path)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	p := &Project{Path: path, text: text, mode: info.Mode().Perm()}
	if p.Name, err = sitefile.Name(path); err != nil {
		return nil, err
	}
	if p.refs, err = findModels(text, filepath.Dir(path)); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	seen := map[string]bool{}
	for _, ref := range p.refs {
		if !seen[ref.path] {
			seen[ref.path] = true
			p.Models = append(p.Models, ref.path)
		}
	}
	return p, nil
}

func findModels(text []byte, dir string) ([]modelRef, error) {
	var root yaml.Node
	if err := yaml.Unmarshal(text, &root); err != nil {
		return nil, err
	}
	if len(root.Content) == 0 || root.Content[0].Kind != yaml.MappingNode {
		return nil, errors.New("it is not a site file")
	}
	chargers := field(root.Content[0], "chargers")
	if chargers == nil || chargers.Kind != yaml.MappingNode {
		return nil, errors.New("it is not a site file: it has no chargers")
	}
	var refs []modelRef
	seen := map[*yaml.Node]bool{}
	for i := 1; i < len(chargers.Content); i += 2 {
		node := field(follow(chargers.Content[i]), "model")
		if node == nil || node.Kind != yaml.ScalarNode || node.Value == "" || seen[node] {
			continue
		}
		seen[node] = true
		path := node.Value
		if strings.Contains(strings.ReplaceAll(path, "$$", ""), "$") {
			return nil, fmt.Errorf("line %d: the path of the model depends on an environment variable, so its file cannot be known here", node.Line)
		}
		path = strings.ReplaceAll(path, "$$", "$")
		if !filepath.IsAbs(path) {
			path = filepath.Join(dir, path)
		}
		refs = append(refs, modelRef{node, filepath.Clean(path)})
	}
	return refs, nil
}

func follow(node *yaml.Node) *yaml.Node {
	if node.Kind == yaml.AliasNode {
		return node.Alias
	}
	return node
}

func field(node *yaml.Node, name string) *yaml.Node {
	if node.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == name {
			return follow(node.Content[i+1])
		}
	}
	return nil
}

// Import copies a project into the workspace and returns the path of the new
// site file. The text stays as it was written, with its comments and
// environment references. Chargerfiles in the project's own folder keep their
// place in it. Others go to the workspace's models, and only the paths that
// name them are changed.
func (w Workspace) Import(p *Project) (path string, err error) {
	files := &written{}
	defer func() {
		if err != nil {
			files.undo()
		}
	}()
	from := filepath.Dir(p.Path)
	models := map[string][]byte{}
	renamed := map[string]string{}
	for _, path := range p.Models {
		text, err := readFile(path)
		if err != nil {
			return "", fmt.Errorf("the Chargerfile cannot be copied: %w", err)
		}
		if within(from, path) {
			if rel, _ := filepath.Rel(from, path); rel != sitefile.DefaultName {
				models[rel] = text
				continue
			}
		}
		at := path
		if !within(filepath.Join(w.Root, "models"), path) {
			if at, err = w.addModel(files, filepath.Base(path), text); err != nil {
				return "", err
			}
		}
		rel, err := filepath.Rel(filepath.Join(w.Root, "sites", "any"), at)
		if err != nil {
			return "", err
		}
		renamed[path] = filepath.ToSlash(rel)
	}

	text := string(p.text)
	// From the last to the first, so that earlier positions stay right.
	for i := len(p.refs) - 1; i >= 0; i-- {
		ref := p.refs[i]
		to, ok := renamed[ref.path]
		if !ok {
			// An absolute path into the project must not lead back to it.
			if !filepath.IsAbs(ref.node.Value) {
				continue
			}
			rel, err := filepath.Rel(from, ref.path)
			if err != nil {
				return "", err
			}
			to = "./" + filepath.ToSlash(rel)
		}
		if text, err = replaceScalar(text, ref.node, literal(to)); err != nil {
			return "", err
		}
	}

	path, err = w.addSite(files, p.Name, []byte(text), p.mode, true)
	if err != nil {
		return "", err
	}
	for rel, content := range models {
		to := filepath.Join(filepath.Dir(path), rel)
		if err := files.mkdir(filepath.Dir(to)); err != nil {
			return "", err
		}
		if err := files.create(to, content, 0o644); err != nil {
			return "", err
		}
	}
	// Make sure that the copy names files that are there, and the same ones.
	copied, err := OpenProject(path)
	if err != nil {
		return "", err
	}
	if copied.Name != p.Name || len(copied.Models) != len(p.Models) {
		return "", errors.New("the copy would not name the same models")
	}
	for i, at := range copied.Models {
		before, err := readFile(p.Models[i])
		if err != nil {
			return "", err
		}
		if after, err := readFile(at); err != nil || string(after) != string(before) {
			return "", errors.New("the copy would not name the same models")
		}
	}
	return path, nil
}

// replaceScalar puts a value in the place of a scalar, and leaves the rest of
// the text alone.
func replaceScalar(text string, node *yaml.Node, value string) (string, error) {
	start, end, err := scalarSpan(text, node)
	if err != nil {
		return "", err
	}
	quoted, err := yaml.Marshal(&yaml.Node{Kind: yaml.ScalarNode, Value: value, Style: yaml.DoubleQuotedStyle})
	if err != nil {
		return "", err
	}
	return text[:start] + strings.TrimSpace(string(quoted)) + text[end:], nil
}

var scalarPrefix = regexp.MustCompile(`^(?:[&!]\S*\s+)+`)

// scalarSpan finds the place of a scalar in the text, with its quotes.
func scalarSpan(text string, node *yaml.Node) (start, end int, err error) {
	unclear := fmt.Errorf("line %d: the value is written in a way that cannot be changed safely", node.Line)
	for range node.Line - 1 {
		next := strings.IndexByte(text[start:], '\n')
		if next < 0 {
			return 0, 0, unclear
		}
		start += next + 1
	}
	if start == 0 && strings.HasPrefix(text, bom) {
		start = len(bom)
	}
	for range node.Column - 1 {
		_, size := utf8.DecodeRuneInString(text[start:])
		if size == 0 {
			return 0, 0, unclear
		}
		start += size
	}
	// An anchor or a tag comes before the value.
	if node.Anchor != "" || node.Style&yaml.TaggedStyle != 0 {
		start += len(scalarPrefix.FindString(text[start:]))
	}
	rest := text[start:]
	if node.Style&(yaml.SingleQuotedStyle|yaml.DoubleQuotedStyle) == 0 {
		if node.Style&(yaml.LiteralStyle|yaml.FoldedStyle) != 0 || !strings.HasPrefix(rest, node.Value) {
			return 0, 0, unclear
		}
		return start, start + len(node.Value), nil
	}
	for i := 1; i < len(rest); i++ {
		switch {
		case rest[0] == '"' && rest[i] == '\\':
			i++
		case rest[i] != rest[0]:
		case rest[0] == '\'' && strings.HasPrefix(rest[i:], "''"):
			i++
		default:
			var value string
			if yaml.Unmarshal([]byte(rest[:i+1]), &value) != nil || value != node.Value {
				return 0, 0, unclear
			}
			return start, start + i + 1, nil
		}
	}
	return 0, 0, unclear
}
