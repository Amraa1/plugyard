package operations

import (
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/Amraa1/plugyard/internal/control"
)

// IsPattern reports whether a charger argument is a glob pattern and not a
// single charge point ID or name.
func IsPattern(arg string) bool { return strings.ContainsAny(arg, `*?[\`) }

// CheckPattern rejects a charger argument that is not a valid pattern.
func CheckPattern(arg string) error {
	if _, err := path.Match(arg, ""); err != nil {
		return &Error{Kind: InvalidRequest, Err: fmt.Errorf("invalid charger pattern %q", arg)}
	}
	return nil
}

// Match returns the chargers a charger argument names: those whose charge
// point ID or name matches it and that keep reports true for.
func (w *Session) Match(arg string, keep func(Target) bool) ([]Target, error) {
	if err := CheckPattern(arg); err != nil {
		return nil, err
	}
	var out []Target
	sites := map[string]bool{}
	for _, t := range w.targets {
		byID, _ := path.Match(arg, t.State.ChargePointID)
		byName, _ := path.Match(arg, t.State.Name)
		if (byID || byName) && (keep == nil || keep(t)) {
			out = append(out, t)
			sites[t.State.Site] = true
		}
	}
	if !IsPattern(arg) && len(out) > 1 {
		list := make([]string, 0, len(sites))
		for s := range sites {
			list = append(list, s)
		}
		sort.Strings(list)
		return nil, &Error{Kind: Ambiguous, Err: fmt.Errorf("charger %q exists in sites %s; choose one with -s, or use its name", arg, strings.Join(list, " and "))}
	}
	return out, nil
}

// ChargerRef identifies a charger even when another site uses the same ID.
type ChargerRef struct{ Site, ChargePointID string }

// Selection accepts either exact references or CLI selectors (IDs, names and globs).
// References never fall back to matching a name or a different site.
type Selection struct {
	Refs     []ChargerRef
	Patterns []string
	// Partial lets an action go on without the Refs that are gone or stopped
	// and reports each of those as rejected.
	Partial bool
}

func (t Target) Ref() ChargerRef { return ChargerRef{t.State.Site, t.State.ChargePointID} }

// reachable splits references into those that an action can reach and a
// rejected result for each of the others.
func (w *Session) reachable(refs []ChargerRef) ([]ChargerRef, batch) {
	var there []ChargerRef
	var missing batch
	seen := map[ChargerRef]bool{}
	for _, ref := range refs {
		if seen[ref] {
			continue
		}
		seen[ref] = true
		if _, err := w.resolve(Selection{Refs: []ChargerRef{ref}}, true); err != nil {
			missing.add(ref.Site, control.ExecResult{ChargePointID: ref.ChargePointID, Message: err.Error()}, Rejected, err)
			continue
		}
		there = append(there, ref)
	}
	return there, missing
}

func (w *Session) resolve(sel Selection, powered bool) ([]Target, error) {
	if (len(sel.Refs) == 0) == (len(sel.Patterns) == 0) {
		return nil, &Error{Kind: InvalidRequest, Err: fmt.Errorf("choose either charger references or selectors")}
	}
	var targets []Target
	if len(sel.Refs) > 0 {
		byRef := make(map[ChargerRef]Target, len(w.targets))
		for _, t := range w.targets {
			byRef[t.Ref()] = t
		}
		for _, ref := range sel.Refs {
			if ref.Site == "" || ref.ChargePointID == "" {
				return nil, &Error{Kind: InvalidRequest, Err: fmt.Errorf("a charger requires a site and charge point ID")}
			}
			t, ok := byRef[ref]
			if !ok {
				return nil, &Error{Kind: NotFound, Err: fmt.Errorf("site %q has no charger %q", ref.Site, ref.ChargePointID)}
			}
			if powered && !t.State.Powered {
				return nil, &Error{Kind: Stopped, Err: fmt.Errorf("charger %q of site %q is stopped", ref.ChargePointID, ref.Site)}
			}
			targets = append(targets, t)
		}
		return targets, nil
	}
	for _, arg := range sel.Patterns {
		matches, err := w.Match(arg, func(t Target) bool { return !powered || t.State.Powered })
		if err != nil {
			return nil, err
		}
		if len(matches) == 0 {
			if !powered {
				return nil, NoMatch(arg)
			}
			if stopped, _ := w.Match(arg, nil); len(stopped) > 0 && !IsPattern(arg) {
				return nil, &Error{Kind: Stopped, Err: fmt.Errorf("charger %q is stopped; start it with \"plugyard start %s\"", arg, arg)}
			}
			return nil, &Error{Kind: NotFound, Err: fmt.Errorf("no running charger matches %q", arg)}
		}
		targets = append(targets, matches...)
	}
	return targets, nil
}
