package webui

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Amraa1/plugyard/internal/charger"
	"github.com/Amraa1/plugyard/internal/control"
	"github.com/Amraa1/plugyard/internal/datadir"
	"github.com/Amraa1/plugyard/internal/model"
	"github.com/Amraa1/plugyard/internal/names"
	"github.com/Amraa1/plugyard/internal/operations"
	"github.com/Amraa1/plugyard/internal/preferences"
	"github.com/Amraa1/plugyard/internal/store"
)

// newCharger is the form for a standalone charger, with every value as typed.
type newCharger struct {
	ID                 string `json:"id"`
	CSMSURL            string `json:"csmsUrl"`
	Model              string `json:"model"`
	Name               string `json:"name"`
	Speed              string `json:"speed"`
	InsecureSkipVerify bool   `json:"insecureSkipVerify"`
	Start              bool   `json:"start"`
	// Replaces names a standalone charger that this one takes the place of.
	Replaces string `json:"replaces"`
}

type modelChoice struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Protocol  string `json:"protocol"`
	Connector string `json:"connector"`
}

func serveModels(w http.ResponseWriter, _ *http.Request) {
	var choices []modelChoice
	for _, g := range model.Generics() {
		choices = append(choices, modelChoice{g.ID, g.Model.Name, g.Model.OCPPVersion(), g.Model.Connectors[0].Type})
	}
	writeJSON(w, http.StatusOK, choices)
}

// config resolves the form. The returned errors name each invalid field with
// a reason that the interface explains.
func (n newCharger) config() (charger.Config, map[string]string) {
	invalid := map[string]string{}
	config := charger.Config{
		ID: strings.TrimSpace(n.ID), Speed: 1,
		CSMS: charger.CSMS{URL: strings.TrimSpace(n.CSMSURL), InsecureSkipVerify: n.InsecureSkipVerify},
	}
	if config.ID == "" {
		invalid["id"] = "required"
	}
	if config.CSMS.URL == "" {
		invalid["csmsUrl"] = "required"
	} else if reason := preferences.CheckCSMSURL(config.CSMS.URL); reason != "" {
		invalid["csmsUrl"] = reason
	}
	for _, g := range model.Generics() {
		if g.ID == n.Model {
			config.Model = g.Model
		}
	}
	if config.Model == nil {
		invalid["model"] = "required"
	}
	if name := strings.TrimSpace(n.Name); name != "" && names.Validate(name) != nil {
		invalid["name"] = "name"
	}
	if text := strings.TrimSpace(n.Speed); text != "" {
		speed, err := strconv.ParseFloat(text, 64)
		if err != nil || !(speed > 0) || math.IsInf(speed, 0) {
			invalid["speed"] = "speed"
		}
		config.Speed = speed
	}
	return config, invalid
}

// servePreview answers with the address the charger would connect to, or an
// empty one while the form cannot say. It saves nothing.
func servePreview(w http.ResponseWriter, r *http.Request) {
	var form newCharger
	if !readRequest(w, r, &form) {
		return
	}
	address := ""
	config, invalid := form.config()
	if invalid["id"] == "" && invalid["csmsUrl"] == "" && invalid["model"] == "" {
		config.Speed = 1
		if c, err := charger.New(config); err == nil {
			address = c.URL()
		}
	}
	writeJSON(w, http.StatusOK, map[string]string{"url": address})
}

// discard deletes a standalone charger whose settings are corrected, unless
// the charger that takes its place would then fail on another one.
func discard(ctx context.Context, dir, old, next string) error {
	if !store.Exists(dir, old) {
		return nil
	}
	saved, issue := store.Observe(ctx, store.Path(dir, old))
	if issue != "" || !saved.Meta.Implicit {
		return &operations.Error{Kind: operations.Conflict, Err: fmt.Errorf("%q is not a standalone charger, so its settings cannot be replaced", old)}
	}
	if next != old && store.Exists(dir, next) {
		return &operations.Error{Kind: operations.Conflict, Err: fmt.Errorf("%q already exists", next)}
	}
	return operations.DownSite(ctx, dir, old, true)
}

// serveCreate saves a stopped charger in its implicit site, and then starts
// it if asked to. It never changes a saved charger, so a repeated request
// finds the one it made.
func (l *liveInventory) serveCreate(w http.ResponseWriter, r *http.Request) {
	var form newCharger
	if !readRequest(w, r, &form) {
		return
	}
	config, invalid := form.config()
	if len(invalid) > 0 {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"errors": invalid})
		return
	}
	def, err := operations.ChargerDefinition(config, strings.TrimSpace(form.Name))
	if err != nil {
		writeFailure(w, err)
		return
	}
	l.create(w, r, form.Start, func(ctx context.Context, dir string) (operations.Definition, func(), error) {
		if form.Replaces == "" {
			return def, nil, nil
		}
		return def, nil, discard(ctx, dir, form.Replaces, config.ID)
	})
}

// create saves a definition with its chargers stopped, and then starts it if
// asked to. define makes the definition, and may return what takes its own
// changes back when the definition cannot be saved.
func (l *liveInventory) create(w http.ResponseWriter, r *http.Request, start bool, define func(ctx context.Context, dir string) (operations.Definition, func(), error)) {
	l.change(w, r, func(ctx context.Context) (any, error) {
		dir, err := datadir.Path()
		if err != nil {
			return nil, err
		}
		def, undo, err := define(ctx, dir)
		if err != nil {
			return nil, err
		}
		prepared, err := operations.Prepare(ctx, dir, def, operations.PrepareOptions{NoStart: true})
		if err != nil {
			if undo != nil {
				undo()
			}
			return nil, err
		}
		if err := prepared.Store.Close(); err != nil {
			return nil, err
		}
		result := map[string]string{
			"result": "created", "site": prepared.Site, "ref": filepath.Base(datadir.SiteBase(dir, prepared.Site)),
		}
		if prepared.Existing {
			result["result"] = "existing"
		}
		if def.Meta.File != "" {
			result["file"] = def.Meta.File
		}
		if !start {
			return result, nil
		}
		// It is saved, so a failed start is not a failed creation.
		if _, _, err := operations.StartSite(ctx, dir, prepared.Site); err != nil && !errors.Is(err, control.ErrAlreadyRunning) {
			result["startError"] = hideURLs(err.Error())
		} else {
			result["result"] = "started"
		}
		return result, nil
	})
}
