package operations

import (
	"context"

	"github.com/Amraa1/plugyard/internal/control"
)

// Exec dispatches an action once per selected powered charger. The selection
// supplies the IDs. The site resolves EVSE and connector against its model.
func (w *Session) Exec(ctx context.Context, sel Selection, req control.ExecRequest) ([]Result, error) {
	var evse, connector *int
	if req.EVSE != 0 {
		evse = &req.EVSE
	}
	if req.Connector != 0 {
		connector = &req.Connector
	}
	if err := control.CheckAddress(req.Action, evse, connector); err != nil {
		return nil, &Error{Kind: InvalidRequest, Err: err}
	}
	var results batch
	if sel.Partial {
		if sel.Refs, results = w.reachable(sel.Refs); len(sel.Refs) == 0 && len(results) > 0 {
			return results.sorted(), nil
		}
	}
	targets, err := w.resolve(sel, true)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	for _, g := range groupBySite(targets) {
		if err := ctx.Err(); err != nil {
			results.all(g, Rejected, err.Error(), err)
			continue
		}
		req.ChargePointIDs = g.ids
		got, err := g.client.Exec(ctx, req)
		results.replies(g, got, err)
	}
	return results.sorted(), nil
}
