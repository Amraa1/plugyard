package operations

import (
	"context"
	"fmt"

	"github.com/Amraa1/plugyard/internal/control"
	"github.com/Amraa1/plugyard/internal/store"
)

// Power resolves the full selection before changing any site.
func (w *Session) Power(ctx context.Context, sel Selection, op string, force bool) ([]Result, []control.Info, error) {
	switch op {
	case control.OpStart, control.OpStop, control.OpRestart, control.OpKill, control.OpRemove:
	default:
		return nil, nil, &Error{Kind: InvalidRequest, Err: fmt.Errorf("unknown power operation %q", op)}
	}
	targets, err := w.resolve(sel, false)
	if err != nil {
		return nil, nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	var results batch
	var started []control.Info
	for _, g := range groupBySite(targets) {
		if err := ctx.Err(); err != nil {
			results.all(g, Rejected, err.Error(), err)
			continue
		}
		if g.client != nil {
			got, err := g.client.Power(ctx, control.PowerRequest{ChargePointIDs: g.ids, Op: op, Force: force})
			results.replies(g, got, err)
			continue
		}
		switch op {
		case control.OpStop:
			results.all(g, Succeeded, "already stopped", nil)
		case control.OpKill:
			results.all(g, Rejected, "the charger is not running", nil)
		case control.OpStart, control.OpRestart:
			st, err := store.OpenExisting(w.Dir, g.site)
			if err == nil {
				err = st.SetPower(g.ids)
				st.Close()
			}
			if err != nil {
				results.all(g, Rejected, err.Error(), err)
				continue
			}
			info, err := StartBackground(ctx, w.Dir, g.site)
			if err != nil {
				results.all(g, Unknown, err.Error(), err)
				continue
			}
			started = append(started, info)
			results.all(g, Succeeded, "started", nil)
		case control.OpRemove:
			removed, err := removeSaved(w.Dir, g.site, g.ids)
			if !removed {
				results.all(g, Rejected, err.Error(), err)
				continue
			}
			// The removal committed even if cleanup of the empty site failed.
			results.all(g, Succeeded, "removed", err)
		}
	}
	return results.sorted(), started, nil
}

func removeSaved(dir, site string, ids []string) (bool, error) {
	st, err := store.OpenExisting(dir, site)
	if err != nil {
		return false, err
	}
	if err = st.Apply(store.Change{Remove: ids}); err != nil {
		st.Close()
		return false, err
	}
	left, err := st.Chargers()
	closeErr := st.Close()
	if err != nil {
		return true, err
	}
	if closeErr != nil {
		return true, closeErr
	}
	if len(left) == 0 {
		return true, store.Delete(dir, site)
	}
	return true, nil
}
