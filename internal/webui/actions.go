package webui

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/Amraa1/plugyard/internal/charger"
	"github.com/Amraa1/plugyard/internal/charger/core"
	"github.com/Amraa1/plugyard/internal/control"
	"github.com/Amraa1/plugyard/internal/datadir"
	"github.com/Amraa1/plugyard/internal/operations"
	"github.com/Amraa1/plugyard/internal/preferences"
)

// refused is the outcome of a tag that the CSMS turned down. The charger did
// what it was asked, so it is neither a success nor a failed delivery.
const refused operations.Outcome = "refused"

var browserActions = []string{
	control.ActionPlug, control.ActionUnplug, control.ActionTap, control.ActionStop, control.ActionUnlock,
	control.ActionFault, control.ActionClear, control.ActionOffline, control.ActionOnline, control.ActionReboot, control.ActionFail,
}

type chargerAction struct {
	Action    string       `json:"action"`
	Chargers  []chargerRef `json:"chargers"`
	EVSE      int          `json:"evse"`
	Connector int          `json:"connector"`
	Tag       string       `json:"tag"`
	// Preset names an EV of the site file. EV describes one instead.
	Preset string          `json:"preset"`
	EV     *preferences.EV `json:"ev"`
	Fault  charger.Fault   `json:"fault"`
	// Seconds is how long an offline action lasts, or 0 for until online.
	Seconds int `json:"seconds"`
	// Fail is the firmware or diagnostics step that fails next.
	Fail string `json:"fail"`
}

// servePresets names the EVs that a site file defines.
func servePresets(w http.ResponseWriter, r *http.Request) {
	dir, err := datadir.Path()
	if err != nil {
		writeFailure(w, err)
		return
	}
	writeJSON(w, http.StatusOK, operations.EVPresets(r.Context(), dir, r.URL.Query().Get("site")))
}

// serveAction does on chargers what plugyard exec does. Like the lifecycle
// operations it only accepts exact references.
func (l *liveInventory) serveAction(w http.ResponseWriter, r *http.Request) {
	var request chargerAction
	if !readRequest(w, r, &request) {
		return
	}
	l.change(w, r, func(ctx context.Context) (any, error) {
		if !slices.Contains(browserActions, request.Action) {
			return nil, &operations.Error{Kind: operations.InvalidRequest, Err: errors.New("unknown charger action")}
		}
		exec := control.ExecRequest{
			Action: request.Action, EVSE: request.EVSE, Connector: request.Connector, Tag: request.Tag, EVPreset: request.Preset,
			Fault: request.Fault, For: time.Duration(request.Seconds) * time.Second, Fail: request.Fail,
		}
		if request.EV != nil {
			var err error
			if exec.EV, err = request.EV.Overrides(); err != nil {
				return nil, &operations.Error{Kind: operations.InvalidRequest, Err: err}
			}
		}
		refs := make([]operations.ChargerRef, len(request.Chargers))
		for i, c := range request.Chargers {
			refs[i] = operations.ChargerRef{Site: c.Site, ChargePointID: c.ID}
		}
		session, err := operations.Open(ctx, "")
		if err != nil {
			return nil, err
		}
		defer session.Close()
		results, err := session.Exec(ctx, operations.Selection{Refs: refs, Partial: len(refs) > 1}, exec)
		if err != nil {
			return nil, err
		}
		shown := make([]chargerResult, len(results))
		for i, result := range results {
			outcome := result.Outcome
			if request.Action == control.ActionTap && outcome != operations.Unknown && core.CSMSRefusedTag(result.Reply.Message) {
				outcome = refused
			}
			shown[i] = chargerResult{
				chargerRef{result.Charger.Site, result.Charger.ChargePointID}, outcome, hideURLs(result.Reply.Message),
			}
		}
		return map[string]any{"results": shown}, nil
	})
}
