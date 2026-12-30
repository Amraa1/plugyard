// Package operations shares local charger and site operations across interfaces.
package operations

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"

	"github.com/Amraa1/plugyard/internal/charger"
	"github.com/Amraa1/plugyard/internal/control"
	"github.com/Amraa1/plugyard/internal/datadir"
	"github.com/Amraa1/plugyard/internal/store"
)

// Target is a charger a command can name: one of a running site, powered on
// or not, or one that exists only as saved state.
type Target struct {
	// client is nil when the charger's site has no process.
	client *control.Client
	State  control.ChargerState
}

// Session is every charger plugyard knows of on this machine.
type Session struct {
	Dir     string
	clients []*control.Client
	targets []Target
	// saved holds the saved state of every site, running or not.
	saved []store.Site
}

// Open finds the running sites and the saved ones, narrowed to one
// site when siteName is given. The caller closes it.
func Open(ctx context.Context, siteName string) (*Session, error) {
	dir, err := datadir.Path()
	if err != nil {
		return nil, err
	}
	w := &Session{Dir: dir}
	if w.clients, err = control.Discover(ctx, dir); err != nil {
		var conflict *control.VersionError
		if errors.As(err, &conflict) {
			return nil, &Error{Kind: VersionConflict, Err: err}
		}
		return nil, err
	}
	if siteName != "" {
		w.clients = slices.DeleteFunc(w.clients, func(c *control.Client) bool {
			if c.Info.Site == siteName {
				return false
			}
			c.Close()
			return true
		})
	}
	if err := w.readChargers(ctx); err != nil {
		w.Close()
		return nil, err
	}
	// The saved sites come second: one that has just ended has saved itself,
	// or has deleted its state.
	if w.saved, err = store.All(dir); err != nil {
		w.Close()
		return nil, err
	}

	if siteName != "" {
		w.saved = slices.DeleteFunc(w.saved, func(s store.Site) bool { return s.Meta.Name != siteName })
	}
	found := false
	running := map[string]bool{}
	for _, client := range w.clients {
		running[client.Info.Site] = true
		found = true
	}
	for _, s := range w.saved {
		if running[s.Meta.Name] {
			continue
		}
		found = true
		// The chargers of a site that was taken down are not listed.
		if s.Meta.Down {
			continue
		}
		for _, c := range s.Chargers {
			w.targets = append(w.targets, Target{State: control.ChargerState{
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

	sort.SliceStable(w.targets, func(i, j int) bool {
		a, b := w.targets[i].State, w.targets[j].State
		if a.ChargePointID != b.ChargePointID {
			return a.ChargePointID < b.ChargePointID
		}
		return a.Site < b.Site
	})
	return w, nil
}

// readChargers asks every running site for its chargers, and drops the sites
// that have ended since they were found.
func (w *Session) readChargers(ctx context.Context) error {
	var running []*control.Client
	for i, client := range w.clients {
		chargers, err := client.Chargers(ctx)
		if err != nil {
			if w.hasEnded(ctx, client.Info.Site) {
				client.Close()
				continue
			}
			w.clients = append(running, w.clients[i:]...)
			return &Error{Kind: Unavailable, Err: fmt.Errorf("site %q did not answer: %w", client.Info.Site, err)}
		}
		running = append(running, client)
		for _, c := range chargers {
			w.targets = append(w.targets, Target{client: client, State: c})
		}
	}
	w.clients = running
	return nil
}

// hasEnded reports whether a site that did not answer has no process any
// more. A process that is only slow or busy has not ended.
func (w *Session) hasEnded(ctx context.Context, site string) bool {
	client, err := probeSite(ctx, w.Dir, site)
	if client != nil {
		client.Close()
	}
	return client == nil && err == nil
}

func (w *Session) Close() {
	for _, c := range w.clients {
		c.Close()
	}
}

// RunningSites returns process metadata without handing out live clients.
func (w *Session) RunningSites() []control.Info {
	infos := make([]control.Info, len(w.clients))
	for i, c := range w.clients {
		infos[i] = c.Info
	}
	return infos
}
