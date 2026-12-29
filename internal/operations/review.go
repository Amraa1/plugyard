package operations

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"sort"

	"github.com/Amraa1/plugyard/internal/control"
	"github.com/Amraa1/plugyard/internal/store"
)

// ChargerChange names the settings of a saved charger that a file changes.
type ChargerChange struct {
	ID       string
	Settings []string
}

// Review is what applying a site file would change. Passwords are not in it:
// they are never saved, so there is nothing to compare them with.
type Review struct {
	Site string
	// Saved says that the site exists. Running says that applying the file
	// stops it first.
	Saved, Running bool
	// From is the file that the saved site came from, if it is another one.
	From string
	// Renamed lists the saved sites that came from this file under another
	// name. Applying the file leaves them as they are.
	Renamed []string

	Added   []string
	Removed []string
	// Reset lists the chargers whose saved state no longer fits their model.
	Reset    []string
	Changed  []ChargerChange
	Settings []string
	// Starts counts the chargers that are powered on afterwards.
	Starts int
	// Fingerprint identifies the file's settings and what they were compared
	// with. It is made from settings that are not to be shown.
	Fingerprint string
}

// ErrReviewOutdated says that a file or its site is not as it was reviewed.
var ErrReviewOutdated = errors.New("the file or the site has changed since you reviewed it")

// sameFile tells whether two paths lead to one file, however they are written.
func sameFile(a, b string) bool {
	if a == b {
		return true
	}
	x, err := os.Stat(a)
	if err != nil {
		return false
	}
	y, err := os.Stat(b)
	return err == nil && os.SameFile(x, y)
}

// SameAsSaved tells whether a site is saved with exactly the settings of a
// definition. It reads without disturbing the site.
func SameAsSaved(ctx context.Context, dir string, def Definition) bool {
	saved, issue := store.Observe(ctx, store.Path(dir, def.Meta.Name))
	if issue != "" {
		return false
	}
	if sameFile(def.Meta.File, saved.Meta.File) {
		def.Meta.File = saved.Meta.File
	}
	return sameDefinition(def, saved.Meta, saved.Chargers)
}

// ReviewSite compares a definition with the saved site. It changes nothing.
// It fails where applying the definition would.
func ReviewSite(ctx context.Context, dir string, def Definition) (Review, error) {
	r := Review{Site: def.Meta.Name, Starts: def.StartCount()}
	client, err := probeSite(ctx, dir, r.Site)
	if err != nil {
		return r, err
	}
	if client != nil {
		client.Close()
		r.Running = true
	}
	sites, err := store.All(dir)
	if err != nil {
		return r, err
	}
	var old store.Site
	for _, s := range sites {
		if s.Meta.Name == r.Site {
			old, r.Saved = s, true
		} else if !s.Meta.Down && s.Meta.File != "" && sameFile(s.Meta.File, def.Meta.File) {
			r.Renamed = append(r.Renamed, s.Meta.Name)
		}
	}
	if err := checkOwner(def.Meta, old.Meta, old.Chargers); err != nil {
		return r, err
	}
	if _, err := reconcile(r.Site, def.Chargers, old.Chargers, sites); err != nil {
		return r, &Error{Kind: InvalidRequest, Err: err}
	}
	if old.Meta.File != "" && !sameFile(old.Meta.File, def.Meta.File) {
		r.From = old.Meta.File
	}

	before := map[string]store.Charger{}
	for _, c := range old.Chargers {
		before[c.ID] = c
	}
	for _, d := range def.Chargers {
		c, exists := before[d.ID]
		if !exists {
			r.Added = append(r.Added, d.ID)
			continue
		}
		delete(before, d.ID)
		if len(c.Spec.Model.Connectors) != len(d.Spec.Model.Connectors) {
			r.Reset = append(r.Reset, d.ID)
		}
		settings, err := differences(c.Spec, d.Spec)
		if err != nil {
			return r, err
		}
		if d.Name != "" && d.Name != c.Name {
			settings = append(settings, "name")
		}
		if len(settings) > 0 {
			r.Changed = append(r.Changed, ChargerChange{d.ID, settings})
		}
	}
	for _, c := range old.Chargers {
		if _, left := before[c.ID]; left {
			r.Removed = append(r.Removed, c.ID)
		}
	}
	if r.Saved {
		// The file has a place of its own in the review, and "down" is not
		// a setting.
		a, b := old.Meta, def.Meta
		a.File, b.File, a.Down = "", "", false
		if r.Settings, err = differences(a, b); err != nil {
			return r, err
		}
	}

	hash := sha256.New()
	enc := json.NewEncoder(hash)
	err = errors.Join(enc.Encode(r), enc.Encode(def))
	for _, c := range old.Chargers {
		err = errors.Join(err, enc.Encode([]any{c.ID, c.Name, c.Spec}))
	}
	r.Fingerprint = hex.EncodeToString(hash.Sum(nil))
	return r, errors.Join(err, enc.Encode(old.Meta))
}

// differences names the saved settings in which two values differ.
func differences[T store.Meta | store.Spec](a, b T) ([]string, error) {
	fields := func(v T) (map[string]json.RawMessage, error) {
		text, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		var all map[string]json.RawMessage
		return all, json.Unmarshal(text, &all)
	}
	x, err := fields(a)
	if err != nil {
		return nil, err
	}
	y, err := fields(b)
	if err != nil {
		return nil, err
	}
	var names []string
	for name, value := range x {
		if string(y[name]) != string(value) {
			names = append(names, name)
		}
	}
	for name := range y {
		if _, both := x[name]; !both {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names, nil
}

// ApplyReviewed does what "site stop" and "site up -d" do, if the definition
// and the site are still as they were reviewed. It loses no saved state that
// the review did not name. The returned Info has no process when all chargers
// are declared stopped.
//
// saved says whether the settings were saved, which a failed start does not
// change.
func ApplyReviewed(ctx context.Context, dir string, def Definition, fingerprint string) (info control.Info, saved bool, err error) {
	r, err := ReviewSite(ctx, dir, def)
	if err != nil {
		return info, false, err
	}
	if r.Fingerprint != fingerprint {
		return info, false, &Error{Kind: Conflict, Err: ErrReviewOutdated}
	}
	stopped, err := ShutdownSite(ctx, dir, r.Site)
	if err != nil {
		return info, false, err
	}
	prepared, err := Prepare(ctx, dir, def, PrepareOptions{Confirm: func(losses []StateLoss) error {
		for _, loss := range losses {
			if !slices.Contains(r.Removed, loss.ID) && !slices.Contains(r.Reset, loss.ID) {
				return &Error{Kind: Conflict, Err: ErrReviewOutdated}
			}
		}
		return nil
	}})
	if err == nil {
		err = prepared.Store.Close()
	}
	if err != nil {
		if stopped {
			err = fmt.Errorf("the site was stopped, but the file was not applied: %w", err)
		}
		return info, false, err
	}
	if r.Starts == 0 {
		return info, true, nil
	}
	info, err = StartBackground(ctx, dir, r.Site)
	return info, true, err
}
