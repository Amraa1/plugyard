package webui

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/Amraa1/plugyard/internal/datadir"
	"github.com/Amraa1/plugyard/internal/operations"
	"github.com/Amraa1/plugyard/internal/preferences"
	"github.com/Amraa1/plugyard/internal/store"
)

// serveSettings answers with the form that a standalone charger can be
// corrected with. It refuses when the form cannot hold all of the settings,
// since saving it would lose the rest.
func (l *liveInventory) serveSettings(w http.ResponseWriter, r *http.Request) {
	dir, err := datadir.Path()
	if err != nil {
		writeFailure(w, err)
		return
	}
	site, id := r.URL.Query().Get("site"), r.URL.Query().Get("id")
	if site == "" || !store.Exists(dir, site) {
		writeFailure(w, &operations.Error{Kind: operations.NotFound, Err: errors.New("there is no such charger")})
		return
	}
	saved, issue := store.Observe(r.Context(), store.Path(dir, site))
	fixed := &operations.Error{Kind: operations.Conflict, Err: errors.New("the settings of this charger cannot be changed here")}
	if issue != "" || !saved.Meta.Implicit || saved.Meta.Down || len(saved.Chargers) != 1 || saved.Chargers[0].ID != id {
		writeFailure(w, fixed)
		return
	}
	c := saved.Chargers[0]
	form := newCharger{
		ID: c.ID, CSMSURL: c.Spec.CSMSURL, Name: c.Name, Speed: "1", InsecureSkipVerify: c.Spec.InsecureSkipVerify,
	}
	if saved.Meta.Speed > 0 {
		form.Speed = strconv.FormatFloat(saved.Meta.Speed, 'f', -1, 64)
	}
	// A saved model has been through JSON, which drops what is empty.
	model, _ := json.Marshal(c.Spec.Model)
	for choice, known := range l.files.models() {
		if text, err := json.Marshal(known.model); err == nil && bytes.Equal(text, model) && (form.Model == "" || choice < form.Model) {
			form.Model = choice
		}
	}
	if form.Model == "" || c.Spec.HasPassword || c.Spec.EV != "" || c.Spec.Declared != nil ||
		len(saved.Meta.AllowUploads) > 0 || saved.Meta.UploadsInsecureSkipVerify || preferences.CheckCSMSURL(form.CSMSURL) != "" {
		writeFailure(w, fixed)
		return
	}
	writeJSON(w, http.StatusOK, form)
}
