package webui

import (
	"encoding/json"
	"errors"
	"net/http"
	"sync"

	"github.com/Amraa1/plugyard/internal/preferences"
)

// Preferences is the user's saved choices and the port they resulted in.
type Preferences struct {
	Store               *preferences.Store
	Port, PreferredPort int
	// Quit stops the Web UI alone. SignIn is nil where launching at sign-in is
	// not offered.
	Quit   func()
	SignIn SignIn

	mu   sync.Mutex
	tabs map[chan struct{}]struct{}
}

type preferencesView struct {
	Values   preferences.Values `json:"values"`
	Revision uint64             `json:"revision"`
	Damaged  bool               `json:"damaged"`
	Server   serverView         `json:"server"`
}

type serverView struct {
	Port          int `json:"port"`
	PreferredPort int `json:"preferredPort"`
}

func (p *Preferences) view(r preferences.Reading) preferencesView {
	return preferencesView{r.Values, r.Revision, r.Damaged, serverView{p.Port, p.PreferredPort}}
}

func (p *Preferences) serveRead(w http.ResponseWriter, _ *http.Request) {
	reading, err := p.Store.Read()
	if err != nil {
		http.Error(w, "Unable to read the preferences.", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, p.view(reading))
}

func (p *Preferences) serveSave(w http.ResponseWriter, r *http.Request) {
	var changes map[string]json.RawMessage
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 128<<10)).Decode(&changes); err != nil {
		http.Error(w, "Send the changed preferences as a JSON object.", http.StatusBadRequest)
		return
	}
	saved, err := p.Store.Save(changes)
	var invalid preferences.Invalid
	switch {
	case errors.As(err, &invalid):
		writeJSON(w, http.StatusUnprocessableEntity, map[string]preferences.Invalid{"errors": invalid})
	case err != nil:
		http.Error(w, "Unable to save the preferences.", http.StatusInternalServerError)
	default:
		p.announce()
		writeJSON(w, http.StatusOK, p.view(saved))
	}
}

// follow signals the returned channel after each save. Saves that a slow tab
// has not seen yet collapse into one signal, because it reads the latest.
func (p *Preferences) follow() (saved <-chan struct{}, leave func()) {
	if p == nil {
		return nil, func() {}
	}
	tab := make(chan struct{}, 1)
	tab <- struct{}{} // A new tab starts with the current preferences.
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.tabs == nil {
		p.tabs = make(map[chan struct{}]struct{})
	}
	p.tabs[tab] = struct{}{}
	return tab, func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		delete(p.tabs, tab)
	}
}

func (p *Preferences) announce() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for tab := range p.tabs {
		select {
		case tab <- struct{}{}:
		default:
		}
	}
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
