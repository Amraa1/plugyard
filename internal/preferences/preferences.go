// Package preferences keeps a user's choices for the Web UI in one readable
// file per Plugyard environment. They never affect the other CLI commands.
package preferences

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/Amraa1/plugyard/internal/workspace"
)

// DefaultPort is where the Web UI starts looking for a port until the user
// prefers another.
const DefaultPort = 7455

const fileName = "preferences.json"

// Values holds every preference, with defaults where the user made no choice.
type Values struct {
	Theme    string `json:"theme"`
	Sidebar  string `json:"sidebar"`
	Port     int    `json:"port"`
	CSMSURL  string `json:"csmsUrl"`
	Protocol string `json:"protocol"`
	// ChargerView is how the Chargers page lists chargers.
	ChargerView string `json:"chargerView"`
	// Guide is whether Overview offers the guide to a first charge.
	Guide string `json:"guide"`
	// Tags and EVs are the test tags and EVs that the Web UI offers by name.
	Tags []Tag `json:"tags"`
	EVs  []EV  `json:"evs"`
	// Workspace is the folder for the files that the Web UI creates.
	Workspace string `json:"workspace"`
}

// Reading is what the file said at one moment.
type Reading struct {
	Values Values
	// Revision counts the saves of this store, so that a reader can tell
	// which of two readings is newer.
	Revision uint64
	// Damaged reports a file whose contents are not preferences. The
	// values are then defaults, and the next save keeps the file as a backup.
	Damaged bool
}

// Invalid maps the name of each rejected preference to the reason.
type Invalid map[string]string

func (e Invalid) Error() string { return fmt.Sprintf("invalid preferences: %v", map[string]string(e)) }

// Reasons a value is rejected. The Web UI turns them into text.
const (
	ReasonUnknown  = "unknown"
	ReasonChoice   = "choice"
	ReasonPort     = "port"
	ReasonURL      = "url"
	ReasonScheme   = "scheme"
	ReasonUserInfo = "userinfo"
	ReasonQuery    = "query"
	ReasonList     = "list"
	ReasonFolder   = "folder"
)

// Store reads the file on every use, so an edit made by hand is picked up.
type Store struct {
	dir      string
	mu       sync.Mutex
	revision uint64
}

// Open returns the store kept in dir, which must be private to the user. The
// file is created by the first save.
func Open(dir string) *Store { return &Store{dir: dir} }

// Read returns the preferences. A missing or damaged file, or an invalid
// value within it, yields defaults. So does a file that cannot be read, along
// with an error.
func (s *Store) Read() (Reading, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fields, damaged, err := s.load()
	return s.reading(fields, damaged), err
}

// Save changes only the named preferences. A JSON null restores the default.
// Either all changes are saved or, with an Invalid error, none.
func (s *Store) Save(changes map[string]json.RawMessage) (Reading, error) {
	invalid := Invalid{}
	for name, raw := range changes {
		var v Values
		if reason := v.set(name, raw); reason != "" && !isNull(raw) || reason == ReasonUnknown {
			invalid[name] = reason
		}
	}
	if len(invalid) > 0 {
		return Reading{}, invalid
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	fields, damaged, err := s.load()
	if err != nil {
		return Reading{}, err // The file may be intact, so do not replace it.
	}
	if fields == nil {
		fields = map[string]json.RawMessage{}
	}
	for name, raw := range changes {
		if isNull(raw) {
			delete(fields, name)
		} else {
			fields[name] = raw
		}
	}
	text, err := json.MarshalIndent(fields, "", "  ")
	if err != nil {
		return Reading{}, err
	}
	if damaged {
		if err := s.backUp(); err != nil {
			return Reading{}, err
		}
	}
	if err := s.write(append(text, '\n')); err != nil {
		return Reading{}, err
	}
	s.revision++
	return s.reading(fields, false), nil
}

// load returns the fields as written, including those this version of
// plugyard does not know.
func (s *Store) load() (fields map[string]json.RawMessage, damaged bool, err error) {
	text, err := os.ReadFile(filepath.Join(s.dir, fileName))
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	// Some Windows editors save a byte order mark, which JSON does not allow.
	if err := json.Unmarshal(bytes.TrimPrefix(text, []byte("\ufeff")), &fields); err != nil || fields == nil {
		return nil, true, nil
	}
	return fields, false, nil
}

func (s *Store) reading(fields map[string]json.RawMessage, damaged bool) Reading {
	v := Values{Theme: "system", Sidebar: "expanded", Port: DefaultPort, Protocol: "1.6", ChargerView: "table", Guide: "offered", Tags: []Tag{}, EVs: []EV{}, Workspace: workspace.DefaultRoot()}
	for name, raw := range fields {
		v.set(name, raw)
	}
	return Reading{Values: v, Revision: s.revision, Damaged: damaged}
}

// backUp moves the damaged file aside without replacing an earlier backup.
func (s *Store) backUp() error {
	for n := 1; ; n++ {
		path := filepath.Join(s.dir, fmt.Sprintf("preferences.damaged-%d.json", n))
		if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
			return os.Rename(filepath.Join(s.dir, fileName), path)
		} else if err != nil {
			return err
		}
	}
}

// write replaces the file in one step, so a crash leaves the old or the new.
func (s *Store) write(text []byte) error {
	f, err := os.CreateTemp(s.dir, "preferences-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(text)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(s.dir, fileName))
}

// set stores one value if it is valid and otherwise returns the reason.
func (v *Values) set(name string, raw json.RawMessage) string {
	if name == "port" {
		var port int
		if isNull(raw) || json.Unmarshal(raw, &port) != nil || port < 1 || port > 65535 {
			return ReasonPort
		}
		v.Port = port
		return ""
	}
	switch name {
	case "tags":
		return setList(&v.Tags, raw)
	case "evs":
		return setList(&v.EVs, raw)
	}
	var text string
	ok := !isNull(raw) && json.Unmarshal(raw, &text) == nil
	choose := func(target *string, choices ...string) string {
		for _, choice := range choices {
			if ok && text == choice {
				*target = text
				return ""
			}
		}
		return ReasonChoice
	}
	switch name {
	case "theme":
		return choose(&v.Theme, "light", "system", "dark")
	case "sidebar":
		return choose(&v.Sidebar, "expanded", "collapsed")
	case "chargerView":
		return choose(&v.ChargerView, "table", "cards")
	case "guide":
		return choose(&v.Guide, "offered", "dismissed")
	case "protocol":
		return choose(&v.Protocol, "1.6", "2.0.1")
	case "csmsUrl":
		if !ok {
			return ReasonURL
		}
		if reason := CheckCSMSURL(text); reason != "" {
			return reason
		}
		v.CSMSURL = text
		return ""
	}
	if name == "workspace" {
		if path := CleanPath(text); ok && filepath.IsAbs(path) {
			v.Workspace = path
			return ""
		}
		return ReasonFolder
	}
	return ReasonUnknown
}

// CleanPath tidies a path as a person gives it. Windows puts quotes around a
// path that is copied from its file manager.
func CleanPath(text string) string {
	text = strings.TrimSpace(text)
	if len(text) > 1 && text[0] == '"' && text[len(text)-1] == '"' {
		text = text[1 : len(text)-1]
	}
	if text == "" {
		return ""
	}
	return filepath.Clean(text)
}

// CheckCSMSURL accepts an empty URL, which means no default. It refuses the
// parts that commonly carry credentials.
func CheckCSMSURL(text string) string {
	if text == "" {
		return ""
	}
	u, err := url.Parse(text)
	switch {
	case err != nil:
		return ReasonURL
	case u.Scheme != "ws" && u.Scheme != "wss":
		return ReasonScheme
	case u.User != nil:
		return ReasonUserInfo
	case strings.ContainsAny(text, "?#"):
		return ReasonQuery
	case u.Hostname() == "":
		return ReasonURL
	}
	return ""
}

func isNull(raw json.RawMessage) bool { return string(bytes.TrimSpace(raw)) == "null" }
