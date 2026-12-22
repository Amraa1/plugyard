package operations

import (
	"sort"

	"github.com/Amraa1/plugyard/internal/control"
)

// Site statuses shown by "site ls".
const (
	SiteRunning = "running"
	SiteStopped = "stopped"
	SiteDown    = "down"
)

// SiteRow is one line of "site ls".
type SiteRow struct {
	Site     string   `json:"site"`
	Status   string   `json:"status"`
	Chargers int      `json:"chargers"`
	CSMS     []string `json:"csms"`
	// PID is the site's process, or zero when it is not running.
	PID int `json:"pid,omitempty"`
}

// Sites lists the running sites and, with all, the stopped and the down
// ones too, sorted by name.
func (w *Session) Sites(all bool) []SiteRow {
	rows := []SiteRow{}
	running := map[string]bool{}
	for _, client := range w.Clients {
		running[client.Info.Site] = true
		rows = append(rows, SiteRow{
			Site:     client.Info.Site,
			Status:   SiteRunning,
			Chargers: client.Info.Chargers,
			CSMS:     client.Info.CSMS,
			PID:      client.Info.PID,
		})
	}
	if !all {
		return rows
	}
	for _, s := range w.Saved {
		if running[s.Meta.Name] {
			continue
		}
		row := SiteRow{Site: s.Meta.Name, Status: SiteStopped, Chargers: len(s.Chargers), CSMS: []string{}}
		if s.Meta.Down {
			row.Status = SiteDown
		}
		seen := map[string]bool{}
		for _, c := range s.Chargers {
			if !seen[c.Spec.CSMSURL] {
				seen[c.Spec.CSMSURL] = true
				row.CSMS = append(row.CSMS, c.Spec.CSMSURL)
			}
		}
		sort.Strings(row.CSMS)
		rows = append(rows, row)
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].Site < rows[j].Site })
	return rows
}

// Chargers lists visible chargers, including stopped ones when all is true.
func (w *Session) Chargers(all bool) []control.ChargerState {
	var chargers []control.ChargerState
	for _, t := range w.Targets {
		if all || t.State.Powered {
			chargers = append(chargers, t.State)
		}
	}
	return chargers
}
