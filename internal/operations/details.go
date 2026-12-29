package operations

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"time"

	"github.com/Amraa1/plugyard/internal/charger"
	"github.com/Amraa1/plugyard/internal/control"
	"github.com/Amraa1/plugyard/internal/store"
)

// ObserveCharger returns what Inspect does for exactly one charger. Like
// ReadInventory it never changes saved state or sockets, and it reads no
// other site.
func ObserveCharger(ctx context.Context, dir string, ref ChargerRef) (Inspection, error) {
	var none Inspection
	if ref.Site == "" || ref.ChargePointID == "" {
		return none, &Error{Kind: InvalidRequest, Err: errors.New("a charger requires a site and charge point ID")}
	}
	missing := &Error{Kind: NotFound, Err: fmt.Errorf("site %q has no charger %q", ref.Site, ref.ChargePointID)}

	socket := control.SocketPath(dir, ref.Site)
	if fi, err := os.Lstat(socket); err == nil && fi.Mode()&os.ModeSymlink == 0 {
		_, rows, err := control.Observe(ctx, socket)
		if err != nil {
			return none, unobserved(ref.Site, err)
		}
		for _, row := range rows {
			if row.ChargePointID != ref.ChargePointID {
				continue
			}
			client, err := control.ProbePath(ctx, socket)
			if err != nil {
				return none, unobserved(ref.Site, err)
			}
			defer client.Close()
			ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
			defer cancel()
			details, err := client.Inspect(ctx, ref.ChargePointID)
			if err != nil {
				return none, unobserved(ref.Site, err)
			}
			if details.Model == nil {
				return none, missing
			}
			row.Site = ref.Site
			return inspect(row, details), nil
		}
		return none, missing
	}

	path := store.Path(dir, ref.Site)
	if fi, err := os.Lstat(path); err != nil || !fi.Mode().IsRegular() {
		return none, missing
	}
	saved, issue := store.Observe(ctx, path)
	if issue != "" {
		return none, &Error{Kind: Unavailable, Err: fmt.Errorf("the saved state of site %q cannot be read", ref.Site)}
	}
	if saved.Meta.Name != ref.Site || saved.Meta.Down {
		return none, missing
	}
	for _, c := range saved.Chargers {
		if c.ID == ref.ChargePointID && c.Spec.Model != nil {
			return inspect(control.ChargerState{
				Site: ref.Site, Name: c.Name,
				Snapshot: charger.SavedSnapshot(c.State, c.ID, c.Spec.Model, c.Spec.Declared),
			}, control.Inspection{Model: c.Spec.Model, CSMSURL: c.Spec.CSMSURL, State: c.State, Declared: c.Spec.Declared}), nil
		}
	}
	return none, missing
}

// EVPresets names the EV presets that the site file of a site defined when it
// was last applied. A site without saved state has none that can be known.
func EVPresets(ctx context.Context, dir, site string) []string {
	names := []string{}
	path := store.Path(dir, site)
	if fi, err := os.Lstat(path); err != nil || !fi.Mode().IsRegular() {
		return names
	}
	saved, issue := store.Observe(ctx, path)
	if issue != "" || saved.Meta.Name != site {
		return names
	}
	names = slices.AppendSeq(names, maps.Keys(saved.Meta.EVs))
	slices.Sort(names)
	return names
}

func unobserved(site string, err error) error {
	var conflict *control.VersionError
	if errors.As(err, &conflict) {
		return &Error{Kind: VersionConflict, Err: err}
	}
	return &Error{Kind: Unavailable, Err: fmt.Errorf("site %q did not answer: %w", site, err)}
}
