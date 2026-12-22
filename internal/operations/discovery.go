// Package operations shares local charger and site operations across interfaces.
package operations

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"github.com/Amraa1/plugyard/internal/charger"
	"github.com/Amraa1/plugyard/internal/control"
	"github.com/Amraa1/plugyard/internal/datadir"
	"github.com/Amraa1/plugyard/internal/store"
)

// Target is a charger a command can name: one of a running site, powered on
// or not, or one that exists only as saved state.
type Target struct {
	// Client is nil when the charger's site has no process.
	Client *control.Client
	State  control.ChargerState
}

// Session is every charger plugyard knows of on this machine.
type Session struct {
	Dir     string
	Clients []*control.Client
	Targets []Target
	// Saved holds the saved state of every site, running or not.
	Saved []store.Site
}

// Open finds the running sites and the saved ones, narrowed to one
// site when siteName is given. The caller closes it.
func Open(ctx context.Context, siteName string) (*Session, error) {
	dir, err := datadir.Path()
	if err != nil {
		return nil, err
	}
	w := &Session{Dir: dir}
	if w.Clients, err = control.Discover(ctx, dir); err != nil {
		var conflict *control.VersionError
		if errors.As(err, &conflict) {
			return nil, &Error{Kind: VersionConflict, Err: err}
		}
		return nil, err
	}
	if w.Saved, err = store.All(dir); err != nil {
		w.Close()
		return nil, err
	}

	found := false
	running := map[string]bool{}
	for _, client := range w.Clients {
		running[client.Info.Site] = true
		if siteName != "" && client.Info.Site != siteName {
			continue
		}
		found = true
		chargers, err := client.Chargers(ctx)
		if err != nil {
			w.Close()
			return nil, &Error{Kind: Unavailable, Err: fmt.Errorf("site %q did not answer: %w", client.Info.Site, err)}
		}
		for _, c := range chargers {
			w.Targets = append(w.Targets, Target{Client: client, State: c})
		}
	}
	for _, s := range w.Saved {
		if running[s.Meta.Name] || (siteName != "" && s.Meta.Name != siteName) {
			continue
		}
		found = true
		// The chargers of a site that was taken down are not listed.
		if s.Meta.Down {
			continue
		}
		for _, c := range s.Chargers {
			w.Targets = append(w.Targets, Target{State: control.ChargerState{
				Site:     s.Meta.Name,
				Name:     c.Name,
				Snapshot: charger.SavedSnapshot(c.State, c.ID, c.Spec.Model, c.Spec.Declared),
			}})
		}
	}
	if siteName != "" && !found {
		w.Close()
		return nil, &Error{Kind: NotFound, Err: fmt.Errorf("no site is named %q", siteName)}
	}

	sort.SliceStable(w.Targets, func(i, j int) bool {
		a, b := w.Targets[i].State, w.Targets[j].State
		if a.ChargePointID != b.ChargePointID {
			return a.ChargePointID < b.ChargePointID
		}
		return a.Site < b.Site
	})
	return w, nil
}

func (w *Session) Close() {
	for _, c := range w.Clients {
		c.Close()
	}
}
