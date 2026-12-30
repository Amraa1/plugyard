package webui

import (
	"encoding/json"
	"net/http"
	"time"
)

// SignIn is the system's record of whether the Web UI starts at sign-in.
type SignIn interface {
	Registered() (bool, error)
	Set(on bool) error
}

type appView struct {
	// SignIn is absent where launching at sign-in is not offered.
	SignIn *bool `json:"signIn,omitempty"`
}

// serveApp reads the system every time, since the user can change it there.
func (p *Preferences) serveApp(w http.ResponseWriter, _ *http.Request) {
	var view appView
	if p.SignIn != nil {
		on, err := p.SignIn.Registered()
		if err != nil {
			http.Error(w, "Unable to read whether Plugyard starts at sign-in.", http.StatusInternalServerError)
			return
		}
		view.SignIn = &on
	}
	writeJSON(w, http.StatusOK, view)
}

func (p *Preferences) serveSignIn(w http.ResponseWriter, r *http.Request) {
	var on bool
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16)).Decode(&on); err != nil {
		http.Error(w, "Send true or false.", http.StatusBadRequest)
		return
	}
	if p.SignIn == nil {
		http.NotFound(w, r)
		return
	}
	if err := p.SignIn.Set(on); err != nil {
		http.Error(w, "Unable to change whether Plugyard starts at sign-in.", http.StatusInternalServerError)
		return
	}
	p.serveApp(w, r)
}

// serveQuit stops the Web UI alone, once this answer is on its way.
func (p *Preferences) serveQuit(w http.ResponseWriter, _ *http.Request) {
	if p.Quit == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	w.WriteHeader(http.StatusAccepted)
	time.AfterFunc(200*time.Millisecond, p.Quit)
}
