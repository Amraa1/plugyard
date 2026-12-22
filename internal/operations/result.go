package operations

import (
	"fmt"
	"sort"

	"github.com/Amraa1/plugyard/internal/control"
)

type Outcome string

const (
	Succeeded Outcome = "succeeded"
	Rejected  Outcome = "rejected"
	// Unknown means execution could not be confirmed. Retrying may repeat it.
	Unknown Outcome = "unknown"
)

// Result retains site identity separately from the compatible control reply.
// Err may describe cleanup after a successful removal. Outcome records execution.
type Result struct {
	Charger ChargerRef
	Outcome Outcome
	Reply   control.ExecResult
	Err     error
}

type group struct {
	site   string
	client *control.Client
	ids    []string
}

// groupBySite preserves the order of first selection within and across sites.
func groupBySite(targets []Target) []*group {
	var groups []*group
	bySite := map[string]*group{}
	seen := map[ChargerRef]bool{}
	for _, t := range targets {
		ref := t.Ref()
		if seen[ref] {
			continue
		}
		seen[ref] = true
		g := bySite[ref.Site]
		if g == nil {
			g = &group{site: ref.Site, client: t.client}
			groups = append(groups, g)
			bySite[ref.Site] = g
		}
		g.ids = append(g.ids, ref.ChargePointID)
	}
	return groups
}

type batch []Result

func (b *batch) add(site string, r control.ExecResult, outcome Outcome, err error) {
	*b = append(*b, Result{Charger: ChargerRef{site, r.ChargePointID}, Reply: r, Outcome: outcome, Err: err})
}

func (b *batch) all(g *group, outcome Outcome, message string, err error) {
	for _, id := range g.ids {
		b.add(g.site, control.ExecResult{ChargePointID: id, OK: outcome == Succeeded, Message: message}, outcome, err)
	}
}

func (b *batch) replies(g *group, got []control.ExecResult, err error) {
	if err != nil {
		cause := &Error{Kind: Unavailable, Err: fmt.Errorf("site %q did not answer: %w", g.site, err)}
		b.all(g, Unknown, cause.Error(), cause)
		return
	}
	for _, r := range got {
		status := Rejected
		if r.OK {
			status = Succeeded
		}
		b.add(g.site, r, status, nil)
	}
}

func (b batch) sorted() []Result {
	sort.SliceStable(b, func(i, j int) bool { return b[i].Charger.ChargePointID < b[j].Charger.ChargePointID })
	return b
}
