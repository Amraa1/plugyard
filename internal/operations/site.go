package operations

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/Amraa1/plugyard/internal/control"
	"github.com/Amraa1/plugyard/internal/store"
)

// probeSite returns nil only for a missing or stale socket.
func probeSite(ctx context.Context, dir, name string) (*control.Client, error) {
	client, err := control.Probe(ctx, dir, name)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		_, statErr := os.Lstat(control.SocketPath(dir, name))
		if errors.Is(statErr, os.ErrNotExist) || control.NobodyListens(err) {
			return nil, nil
		}
		return nil, &Error{Kind: Unavailable, Err: fmt.Errorf("site %q did not answer: %w", name, err)}
	}

	if client.Info.Protocol != control.ProtocolVersion {
		client.Close()
		return nil, &Error{Kind: VersionConflict, Err: &control.VersionError{Site: name, Protocol: client.Info.Protocol}}
	}

	return client, nil
}

// ShutdownSite asks a running site to shut down in an orderly way and waits
// for it. It reports whether the site was running.
func ShutdownSite(ctx context.Context, dir, name string) (bool, error) {
	client, err := probeSite(ctx, dir, name)
	if client == nil {
		return false, err
	}
	defer client.Close()
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	if err := client.Shutdown(ctx); err != nil {
		return true, &Error{Kind: Unavailable, Err: fmt.Errorf("site %q did not shut down: %w", name, err)}
	}
	return true, nil
}

// markToPowerOn marks the chargers of a saved site that "site start" powers
// on: every one but those declared stopped, as reconcile marks them for
// "site up". It returns how many that is, and how many chargers the site
// has.
func markToPowerOn(st *store.Store) (powered, total int, err error) {
	chargers, err := st.Chargers()
	if err != nil {
		return 0, 0, err
	}
	// Not nil, which would stand for every charger.
	ids := []string{}
	for _, c := range chargers {
		if !c.Spec.Declared.Stopped() {
			ids = append(ids, c.ID)
		}
	}
	return len(ids), len(chargers), st.SetPower(ids)
}

// StopSite reports whether the site was running. Saved chargers remain visible.
func StopSite(ctx context.Context, dir, name string) (bool, error) {
	running, err := ShutdownSite(ctx, dir, name)
	if err == nil && !running && !store.Exists(dir, name) {
		return false, &Error{Kind: NotFound, Err: fmt.Errorf("site %q is not running", name)}
	}
	return running, err
}

// StartSite powers on every saved charger except those declared stopped.
// If all are declared stopped, the returned Info has no process and total counts them.
func StartSite(ctx context.Context, dir, name string) (control.Info, int, error) {
	var none control.Info
	if err := ctx.Err(); err != nil {
		return none, 0, err
	}
	if client, err := control.Probe(ctx, dir, name); err == nil {
		client.Close()
		return none, 0, fmt.Errorf("site %q: %w", name, control.ErrAlreadyRunning)
	}
	st, err := store.OpenExisting(dir, name)
	if err != nil {
		return none, 0, &Error{Kind: NotFound, Err: fmt.Errorf("site %q has no saved state; bring it up with \"plugyard site up\"", name)}
	}
	meta, err := st.Meta()
	if err == nil && meta.Down {
		err = &Error{Kind: Conflict, Err: fmt.Errorf("site %q was taken down; bring it back with \"plugyard site up\"", name)}
	}
	powered, total := 0, 0
	if err == nil {
		powered, total, err = markToPowerOn(st)
	}
	st.Close()
	if err != nil {
		return none, 0, err
	}
	if powered == 0 {
		return none, total, nil
	}

	info, err := StartBackground(ctx, dir, name)
	return info, total, err
}

// DownSite hides a site, deleting its saved state only when reset is requested.
func DownSite(ctx context.Context, dir, name string, reset bool) error {
	wasRunning, err := ShutdownSite(ctx, dir, name)
	if err != nil {
		return err
	}
	if !wasRunning && !store.Exists(dir, name) {
		return &Error{Kind: NotFound, Err: fmt.Errorf("site %q is not running and has no saved state", name)}
	}

	if err := ctx.Err(); err != nil {
		return err
	}
	if reset {
		if err := store.Delete(dir, name); err != nil {
			return fmt.Errorf("cannot wipe the saved state of site %q: %w", name, err)
		}
		return nil
	}
	if store.Exists(dir, name) {
		st, err := store.OpenExisting(dir, name)
		if errors.Is(err, store.ErrNoSite) {
			return nil // It ended without a charger, and left nothing.
		}
		if err != nil {
			return err
		}
		defer st.Close()
		meta, err := st.Meta()
		if err != nil {
			return err
		}
		meta.Down = true
		if err := st.SetMeta(meta); err != nil {
			return err
		}
	}
	return nil
}
