package workspace

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"

	"github.com/Amraa1/plugyard/internal/model"
	"github.com/Amraa1/plugyard/internal/operations"
	"github.com/Amraa1/plugyard/internal/sitefile"
)

// maxEditSize keeps a file and its request within what the Web UI accepts.
const maxEditSize = 512 << 10

const bom = "\ufeff"

// ErrChanged says that a file is not the one that was read before.
var ErrChanged = errors.New("the file has changed since it was opened")

// Text is a configuration file as it can be shown in an editor. Passwords and
// other secrets are replaced by marks, from which Restore gets them back.
type Text struct {
	Shown   string
	Version string

	raw     []byte
	secrets []secret
}

type secret struct {
	mark string
	// source is the secret as the file writes it, with any quotes.
	source, value string
}

// SecretName recognizes the names of settings that hold a secret.
var SecretName = regexp.MustCompile(`(?i)password|passwd|passphrase|secret|authorizationkey|privatekey|token$`)

var (
	markForm = regexp.MustCompile(`•••[0-9a-f]{8}`)
	// A reference without a fallback says where a secret is, not what it is.
	reference = regexp.MustCompile(`^\$\{[A-Za-z_][A-Za-z0-9_]*\}$`)
	// An address can carry a user name, a password or a key.
	secretURL     = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*://([^/?#]*@|[^?#]*\?.)`)
	secretComment = regexp.MustCompile(`(?im)(?:^|\s)#[^\n]*?(?:password|passwd|passphrase|secret|authorizationkey|privatekey|token)["']?\s*[:=]\s*["']?([^\s"'][^\n"']*)`)
)

// ReadText reads a file to edit. The marks depend on the key, so that they
// tell nothing about a secret, and stay the same when the file is read again.
func ReadText(path string, key []byte) (*Text, error) {
	raw, err := readFile(path)
	if err != nil {
		return nil, err
	}
	if len(raw) > maxEditSize || !utf8.Valid(raw) {
		return nil, fmt.Errorf("%s is too large or not a text file", path)
	}
	sum := sha256.Sum256(raw)
	t := &Text{Version: hex.EncodeToString(sum[:]), raw: raw}
	t.Shown = strings.ReplaceAll(strings.TrimPrefix(string(raw), bom), "\r\n", "\n")
	return t, t.hide(key)
}

type span struct {
	start, end int
	value      string
}

func (t *Text) hide(key []byte) error {
	var root yaml.Node
	if err := yaml.Unmarshal([]byte(t.Shown), &root); err != nil {
		return err
	}
	var spans []span
	var failed error
	seen := map[*yaml.Node]bool{}
	var walk func(node *yaml.Node, secret bool)
	walk = func(node *yaml.Node, secret bool) {
		if node.Kind == yaml.ScalarNode {
			if node.Value == "" || reference.MatchString(node.Value) || !secret && !secretURL.MatchString(node.Value) ||
				node.Tag == "!!bool" || node.Tag == "!!null" {
				return
			}
			start, end, err := scalarSpan(t.Shown, node)
			if err != nil {
				failed = fmt.Errorf("line %d: a secret is written in a way that cannot be hidden here, so the file cannot be shown", node.Line)
				return
			}
			spans = append(spans, span{start, end, node.Value})
			return
		}
		if node = follow(node); seen[node] && !secret {
			return
		}
		seen[node] = true
		for i, child := range node.Content {
			if child.Kind == yaml.AliasNode {
				if child = child.Alias; seen[child] && child.Kind != yaml.ScalarNode {
					continue
				}
			}
			if node.Kind != yaml.MappingNode {
				walk(child, secret)
			} else if i%2 == 1 {
				walk(child, secret || SecretName.MatchString(node.Content[i-1].Value))
			}
		}
	}
	walk(&root, false)
	if failed != nil {
		return failed
	}
	for _, at := range secretComment.FindAllStringSubmatchIndex(t.Shown, -1) {
		if value := strings.TrimSpace(t.Shown[at[2]:at[3]]); !reference.MatchString(value) {
			spans = append(spans, span{at[2], at[2] + len(value), value})
		}
	}
	sort.Slice(spans, func(i, j int) bool { return spans[i].start < spans[j].start })
	var out strings.Builder
	last := 0
	for _, s := range spans {
		if s.start < last {
			continue // An alias leads to the same place again.
		}
		source := t.Shown[s.start:s.end]
		mac := hmac.New(sha256.New, key)
		mac.Write([]byte(source))
		mark := "•••" + hex.EncodeToString(mac.Sum(nil))[:8]
		t.secrets = append(t.secrets, secret{mark, source, s.value})
		out.WriteString(t.Shown[last:s.start])
		out.WriteString(mark)
		last = s.end
	}
	t.Shown = out.String() + t.Shown[last:]
	return nil
}

// Restore puts the secrets back into an edited text. Marks can be moved and
// copied, with or without quotes.
func (t *Text) Restore(edited string) (string, []Problem) {
	for _, s := range t.secrets {
		for _, form := range []string{`"` + s.mark + `"`, `'` + s.mark + `'`, s.mark} {
			edited = strings.ReplaceAll(edited, form, s.source)
		}
	}
	var problems []Problem
	for _, at := range markForm.FindAllStringIndex(edited, -1) {
		problems = append(problems, Problem{Line: 1 + strings.Count(edited[:at[0]], "\n"), Message: "the hidden value is no longer in the file; type it again"})
	}
	return edited, problems
}

// Conceal takes the secrets out of a message about the text.
func (t *Text) Conceal(message string) string {
	for _, s := range t.secrets {
		message = strings.ReplaceAll(strings.ReplaceAll(message, s.source, "•••"), s.value, "•••")
	}
	return message
}

// Replace writes a restored text to the file, which must still be the one
// that was read. It keeps the file's line endings and permissions. A reader
// sees the old or the new file, never a part of one.
func (t *Text) Replace(path, text string) error {
	if bytes.Contains(t.raw, []byte("\r\n")) {
		text = strings.ReplaceAll(text, "\n", "\r\n")
	}
	if bytes.HasPrefix(t.raw, []byte(bom)) {
		text = bom + text
	}
	path, err := filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	now, err := readFile(path)
	if err != nil {
		return err
	}
	if !bytes.Equal(now, t.raw) {
		return ErrChanged
	}
	// A new file could take the place of one that must not be written.
	f, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	info, err := f.Stat()
	f.Close()
	if err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(path), ".plugyard-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	_, err = temp.WriteString(text)
	err = errors.Join(err, temp.Sync(), temp.Close())
	if err == nil {
		err = os.Chmod(temp.Name(), info.Mode().Perm())
	}
	if err == nil {
		err = os.Rename(temp.Name(), path)
	}
	return err
}

// Problem is something wrong with a text, at a line that counts from 1.
type Problem struct {
	Line    int    `json:"line"`
	Message string `json:"message"`
	// Warning marks what depends on the environment, and is no reason to
	// refuse the text.
	Warning bool `json:"warning,omitempty"`
}

var unsetVariable = regexp.MustCompile(`^line \d+: the environment variable \S+ is not set`)

// CheckSite checks the text of a site file in the given folder the way "site
// up" would. A variable that is not set here is a warning. The rest is then
// checked as far as it does not depend on the variable.
func CheckSite(text, dir string) []Problem {
	check := func(lookup func(string) (string, bool)) error {
		site, err := sitefile.Parse([]byte(text), dir, lookup)
		if err == nil {
			_, err = operations.CheckSiteFile(site)
		}
		return err
	}
	problems := locate(text, check(os.LookupEnv))
	if len(problems) == 0 || !unsetVariable.MatchString(problems[0].Message) {
		return problems
	}
	for i := range problems {
		problems[i].Warning = true
		_, problems[i].Message, _ = strings.Cut(problems[i].Message, ": ")
	}
	// What is wrong whatever the value is does not depend on it.
	with := func(value string) []Problem {
		return locate(text, check(func(name string) (string, bool) {
			if set, ok := os.LookupEnv(name); ok {
				return set, true
			}
			return value, true
		}))
	}
	other := map[Problem]bool{}
	for _, p := range with("ws://value.invalid:1") {
		other[p] = true
	}
	for _, p := range with("1") {
		if other[p] {
			problems = append(problems, p)
		}
	}
	return problems
}

// CheckModel checks the text of a Chargerfile.
func CheckModel(text string) []Problem {
	_, err := model.Parse([]byte(text))
	return locate(text, err)
}

var (
	atLine     = regexp.MustCompile(`^(?:yaml: )?line (\d+): `)
	unknownKey = regexp.MustCompile(`^\s*line \d+: field (.+) not found in type \S+$`)
	wrongKind  = regexp.MustCompile("^\\s*line \\d+: cannot unmarshal \\S+ (?:`(.*?)(?:\\.\\.\\.)?` )?into \\S+$")
)

// locate finds the lines that the problems in err are about.
func locate(text string, err error) []Problem {
	if err == nil {
		return nil
	}
	var root yaml.Node
	var top *yaml.Node
	if yaml.Unmarshal([]byte(text), &root) == nil && len(root.Content) > 0 {
		top = root.Content[0]
	}
	var problems []Problem
	prefix := ""
	for _, message := range strings.Split(err.Error(), "\n") {
		if head, ok := strings.CutSuffix(message, "yaml: unmarshal errors:"); ok {
			prefix = head
			continue
		}
		p := Problem{Line: 1, Message: message}
		// The decoder counts the lines of a part of the file.
		if found := unknownKey.FindStringSubmatch(message); found != nil {
			at, node := walkPath(top, prefix)
			p.Line, p.Message = at, prefix+"there is no setting "+strconv.Quote(found[1])
			if key := findNode(node, func(n *yaml.Node, isKey bool) bool { return isKey && n.Value == found[1] }); key != nil {
				p.Line = key.Line
			}
		} else if found := wrongKind.FindStringSubmatch(message); found != nil {
			at, node := walkPath(top, prefix)
			p.Line, p.Message = at, prefix+"a value has the wrong form"
			if found[1] != "" {
				p.Message = prefix + strconv.Quote(found[1]) + " has the wrong form"
				if value := findNode(node, func(n *yaml.Node, isKey bool) bool { return !isKey && strings.HasPrefix(n.Value, found[1]) }); value != nil {
					p.Line = value.Line
				}
			}
		} else if found := atLine.FindStringSubmatch(message); found != nil {
			p.Line, _ = strconv.Atoi(found[1])
			p.Message = strings.TrimPrefix(message, "yaml: ")
		} else {
			p.Line, _ = walkPath(top, message)
		}
		problems = append(problems, p)
	}
	return problems
}

// walkPath follows a path such as chargers.fast at the start of a message as
// far as the file goes, and returns the line and the node it leads to.
func walkPath(node *yaml.Node, rest string) (int, *yaml.Node) {
	line := 1
	for node != nil {
		node = follow(node)
		rest = strings.TrimLeft(rest, ".: ")
		var next *yaml.Node
		length := 0
		switch node.Kind {
		case yaml.MappingNode:
			for i := 0; i+1 < len(node.Content); i += 2 {
				key := node.Content[i].Value
				after, ok := strings.CutPrefix(rest, key)
				if ok && len(key) > length && (after == "" || strings.ContainsAny(after[:1], ".:[ ")) {
					next, length, line = node.Content[i+1], len(key), node.Content[i].Line
				}
			}
		case yaml.SequenceNode:
			if index, _, ok := strings.Cut(strings.TrimPrefix(rest, "["), "]"); ok && strings.HasPrefix(rest, "[") {
				if i, err := strconv.Atoi(index); err == nil && i < len(node.Content) {
					next, length, line = node.Content[i], len(index)+2, node.Content[i].Line
				}
			}
		}
		if next == nil {
			break
		}
		node, rest = next, rest[length:]
	}
	return line, node
}

func findNode(node *yaml.Node, match func(n *yaml.Node, isKey bool) bool) *yaml.Node {
	if node == nil {
		return nil
	}
	for i, child := range node.Content {
		if child.Kind == yaml.ScalarNode && match(child, node.Kind == yaml.MappingNode && i%2 == 0) {
			return child
		}
		if found := findNode(child, match); found != nil {
			return found
		}
	}
	return nil
}

// SiteModels returns the paths of the Chargerfiles that the text of a site
// file in the given folder refers to, by the way it writes them.
func SiteModels(text, dir string) map[string]string {
	refs, err := findModels([]byte(text), dir)
	if err != nil {
		return nil
	}
	paths := map[string]string{}
	for _, ref := range refs {
		paths[ref.node.Value] = ref.path
	}
	return paths
}

// ModelRef returns how a site file refers to a model. A ready-made model is
// saved to the library first.
func (w Workspace) ModelRef(site string, source Source) (string, error) {
	var m LibraryModel
	var err error
	if source.File != "" {
		m, err = w.Model(source.File)
	} else {
		m, err = w.AddModel(source.ReadyMade.ID, ReadyMade(source.ReadyMade))
	}
	if err != nil {
		return "", err
	}
	ref, err := filepath.Rel(filepath.Dir(site), m.Path)
	if err != nil {
		ref = m.Path // It is on another drive.
	}
	return literal(filepath.ToSlash(ref)), nil
}
