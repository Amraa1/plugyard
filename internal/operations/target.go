package operations

import (
	"fmt"
	"path"
	"sort"
	"strings"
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
	for _, t := range w.Targets {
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
