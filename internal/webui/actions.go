package webui

import (
	"context"
	"errors"
	"net/http"
	"slices"

	"github.com/Amraa1/plugyard/internal/charger/core"
	"github.com/Amraa1/plugyard/internal/control"
	"github.com/Amraa1/plugyard/internal/operations"
)

// refused is the outcome of a tag that the CSMS turned down. The charger did
// what it was asked, so it is neither a success nor a failed delivery.
const refused operations.Outcome = "refused"

var browserActions = []string{
	control.ActionPlug, control.ActionUnplug, control.ActionTap, control.ActionStop, control.ActionUnlock,
}

type chargerAction struct {
	Action    string       `json:"action"`
	Chargers  []chargerRef `json:"chargers"`
	EVSE      int          `json:"evse"`
	Connector int          `json:"connector"`
	Tag       string       `json:"tag"`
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
		refs := make([]operations.ChargerRef, len(request.Chargers))
		for i, c := range request.Chargers {
			refs[i] = operations.ChargerRef{Site: c.Site, ChargePointID: c.ID}
		}
		session, err := operations.Open(ctx, "")
		if err != nil {
			return nil, err
		}
		defer session.Close()
		results, err := session.Exec(ctx, operations.Selection{Refs: refs}, control.ExecRequest{
			Action: request.Action, EVSE: request.EVSE, Connector: request.Connector, Tag: request.Tag,
		})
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
