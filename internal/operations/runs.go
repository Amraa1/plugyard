package operations

import (
	"context"
	"errors"
	"fmt"

	"github.com/Amraa1/plugyard/internal/control"
)

// StartRun starts a scenario run in the process of a running site and returns
// without waiting for it.
func (w *Session) StartRun(ctx context.Context, site string, req control.RunRequest) (control.Run, error) {
	client, err := w.running(site)
	if err != nil {
		return control.Run{}, err
	}
	return client.StartRun(ctx, req)
}

// StartAndFollowRun starts a scenario run and reports it until it has ended.
func (w *Session) StartAndFollowRun(ctx context.Context, site string, req control.RunRequest, report func(control.RunUpdate) error) error {
	client, err := w.running(site)
	if err != nil {
		return err
	}
	return client.StartAndFollowRun(ctx, req, report)
}

func (w *Session) running(site string) (*control.Client, error) {
	for _, c := range w.clients {
		if c.Info.Site == site {
			return c, nil
		}
	}
	return nil, &Error{Kind: NotFound, Err: fmt.Errorf("site %q is not running", site)}
}

// Runs returns the scenario runs of every running site, active or not, by
// site and then oldest first. A site of an older version has none.
func (w *Session) Runs(ctx context.Context) ([]control.Run, error) {
	runs := []control.Run{}
	for _, c := range w.clients {
		got, err := c.Runs(ctx)
		if errors.Is(err, control.ErrRunsUnsupported) {
			continue
		}
		if err != nil {
			if w.hasEnded(ctx, c.Info.Site) {
				continue
			}
			return nil, &Error{Kind: Unavailable, Err: fmt.Errorf("site %q did not answer: %w", c.Info.Site, err)}
		}
		runs = append(runs, got...)
	}
	return runs, nil
}

// FollowRun reports a run from its beginning until it has ended. Cancelling
// ctx stops the reports and not the run.
func (w *Session) FollowRun(ctx context.Context, id string, report func(control.RunUpdate) error) error {
	client, err := w.siteOfRun(ctx, id)
	if err != nil {
		return err
	}
	return client.FollowRun(ctx, id, report)
}

// CancelRun ends a run before its next step and returns how it ended.
func (w *Session) CancelRun(ctx context.Context, id string) (control.Run, error) {
	client, err := w.siteOfRun(ctx, id)
	if err != nil {
		return control.Run{}, err
	}
	return client.CancelRun(ctx, id)
}

func (w *Session) siteOfRun(ctx context.Context, id string) (*control.Client, error) {
	runs, err := w.Runs(ctx)
	if err != nil {
		return nil, err
	}
	for _, r := range runs {
		if r.ID == id {
			return w.running(r.Site)
		}
	}
	return nil, &Error{Kind: NotFound, Err: fmt.Errorf("no scenario run %q; \"plugyard scenario ps -a\" lists them", id)}
}
