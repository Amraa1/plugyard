package webui

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"

	"github.com/Amraa1/plugyard/internal/charger"
	"github.com/Amraa1/plugyard/internal/model"
	"github.com/Amraa1/plugyard/internal/operations"
	"github.com/Amraa1/plugyard/internal/preferences"
	"github.com/Amraa1/plugyard/internal/sitefile"
	"github.com/Amraa1/plugyard/internal/workspace"
)

// maxSiteChargers keeps a mistyped count from filling the memory.
const maxSiteChargers = 10000

// newSite is the form for a site, with every value as typed.
type newSite struct {
	Name               string     `json:"name"`
	CSMSURL            string     `json:"csmsUrl"`
	Speed              string     `json:"speed"`
	InsecureSkipVerify bool       `json:"insecureSkipVerify"`
	Groups             []newGroup `json:"groups"`
	Start              bool       `json:"start"`
}

// newGroup is chargers of one model. Their IDs come from a template and a
// count, or from a list.
type newGroup struct {
	Model string `json:"model"`
	List  bool   `json:"list"`
	ID    string `json:"id"`
	Count string `json:"count"`
	From  string `json:"from"`
	IDs   string `json:"ids"`
}

func (g newGroup) expand() (ids []string, field, reason string) {
	if g.List {
		list := strings.FieldsFunc(g.IDs, func(r rune) bool { return r == ',' || r == '\n' || r == '\r' })
		var given []string
		for _, id := range list {
			if id = strings.TrimSpace(id); id != "" {
				given = append(given, id)
			}
		}
		if len(given) == 0 {
			return nil, "ids", "required"
		}
		if len(given) > maxSiteChargers {
			return nil, "ids", "tooMany"
		}
		return given, "", ""
	}
	if strings.TrimSpace(g.ID) == "" {
		return nil, "id", "required"
	}
	count, err := strconv.Atoi(strings.TrimSpace(g.Count))
	if err != nil || count < 1 || count > maxSiteChargers {
		return nil, "count", "count"
	}
	from := 1
	if text := strings.TrimSpace(g.From); text != "" {
		if from, err = strconv.Atoi(text); err != nil || from < 0 || from > 1<<53 {
			return nil, "from", "from"
		}
	}
	ids, err = sitefile.ExpandIDs(nil, g.ID, &count, &from)
	if err != nil {
		return nil, "id", err.Error()
	}
	return ids, "", ""
}

// expand gives the IDs of every group. The errors name the invalid fields,
// such as groups.0.id, with a reason that the interface explains or shows.
func (n newSite) expand() ([][]string, map[string]string) {
	invalid := map[string]string{}
	expanded := make([][]string, len(n.Groups))
	usedBy := map[string]int{}
	total := 0
	for i, g := range n.Groups {
		at := func(field string) string { return fmt.Sprintf("groups.%d.%s", i, field) }
		ids, field, reason := g.expand()
		if reason != "" {
			invalid[at(field)] = reason
			continue
		}
		field = "id"
		if g.List {
			field = "ids"
		}
		if total += len(ids); total > maxSiteChargers {
			invalid[at(field)] = "tooMany"
			break
		}
		for _, id := range ids {
			if other, used := usedBy[id]; used {
				invalid[at(field)] = fmt.Sprintf("%s is already used by group %d", id, other+1)
				break
			}
			usedBy[id] = i
		}
		expanded[i] = ids
	}
	return expanded, invalid
}

// site resolves the form to what a site file with the same groups declares.
func (n newSite) site() (*sitefile.Site, map[string]string) {
	expanded, invalid := n.expand()
	site := &sitefile.Site{Name: strings.TrimSpace(n.Name), Speed: 1}
	if site.Name == "" {
		invalid["name"] = "required"
	}
	csms := charger.CSMS{URL: strings.TrimSpace(n.CSMSURL), InsecureSkipVerify: n.InsecureSkipVerify}
	if csms.URL == "" {
		invalid["csmsUrl"] = "required"
	} else if reason := preferences.CheckCSMSURL(csms.URL); reason != "" {
		invalid["csmsUrl"] = reason
	}
	if text := strings.TrimSpace(n.Speed); text != "" {
		speed, err := strconv.ParseFloat(text, 64)
		if err != nil || !(speed > 0) || math.IsInf(speed, 0) {
			invalid["speed"] = "speed"
		}
		site.Speed = speed
	}
	if len(n.Groups) == 0 {
		invalid["groups"] = "required"
	}
	models := map[string]*model.Model{}
	for _, g := range model.Generics() {
		models[g.ID] = g.Model
	}
	for i, g := range n.Groups {
		m := models[g.Model]
		if m == nil {
			invalid[fmt.Sprintf("groups.%d.model", i)] = "required"
		}
		entry := sitefile.Entry{Name: fmt.Sprintf("group-%d", i+1)}
		for _, id := range expanded[i] {
			entry.Chargers = append(entry.Chargers, sitefile.Charger{ID: id, Model: m, CSMS: csms})
		}
		site.Entries = append(site.Entries, entry)
	}
	return site, invalid
}

// draft is the site as files. The form is valid, and site is what it says.
func (n newSite) draft(site *sitefile.Site) workspace.Draft {
	d := workspace.Draft{Name: site.Name, CSMSURL: strings.TrimSpace(n.CSMSURL), InsecureSkipVerify: n.InsecureSkipVerify, Speed: site.Speed}
	for i, g := range n.Groups {
		group := workspace.Group{}
		for _, ready := range model.Generics() {
			if ready.ID == g.Model {
				group.Model = ready
			}
		}
		if g.List {
			for _, c := range site.Entries[i].Chargers {
				group.IDs = append(group.IDs, c.ID)
			}
		} else {
			group.ID, group.Start = strings.TrimSpace(g.ID), 1
			group.Count, _ = strconv.Atoi(strings.TrimSpace(g.Count))
			if from := strings.TrimSpace(g.From); from != "" {
				group.Start, _ = strconv.Atoi(from)
			}
		}
		d.Groups = append(d.Groups, group)
	}
	return d
}

// serveSitePreview answers with the IDs of each group. It saves nothing.
func serveSitePreview(w http.ResponseWriter, r *http.Request) {
	var form newSite
	if !readRequest(w, r, &form) {
		return
	}
	type group struct {
		Count int      `json:"count"`
		First []string `json:"first"`
		Last  string   `json:"last"`
	}
	expanded, invalid := form.expand()
	groups, total := []group{}, 0
	for _, ids := range expanded {
		g := group{Count: len(ids), First: ids[:min(len(ids), 3)]}
		if len(ids) > 3 {
			g.Last = ids[len(ids)-1]
		}
		groups = append(groups, g)
		total += len(ids)
	}
	writeJSON(w, http.StatusOK, map[string]any{"groups": groups, "total": total, "errors": invalid})
}

// serveCreateSite saves a site with its chargers stopped, and then starts it
// if asked to. It never changes a saved site.
func (l *liveInventory) serveCreateSite(w http.ResponseWriter, r *http.Request) {
	var form newSite
	if !readRequest(w, r, &form) {
		return
	}
	site, invalid := form.site()
	if len(invalid) > 0 {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"errors": invalid})
		return
	}
	if _, err := operations.CheckSiteFile(site); err != nil {
		writeFailure(w, err)
		return
	}
	l.create(w, r, form.Start, func(context.Context, string) (operations.Definition, func(), error) {
		return l.writeSite(form.draft(site))
	})
}
