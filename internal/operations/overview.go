package operations

import (
	"context"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/Amraa1/plugyard/internal/control"
	"github.com/Amraa1/plugyard/internal/datadir"
	"github.com/Amraa1/plugyard/internal/store"
)

// InventorySite contains only the fields suitable for local inventory display.
// Ref stays stable when the site's name cannot be recovered.
type InventorySite struct {
	Ref        string  `json:"ref"`
	Name       string  `json:"name"`
	Status     string  `json:"status"`
	Speed      float64 `json:"speed,omitempty"`
	Standalone bool    `json:"standalone,omitempty"`
	SavedIssue string  `json:"savedIssue,omitempty"`
	// Unsaved marks a site that exists only in the memory of its process.
	Unsaved bool `json:"unsaved,omitempty"`
	// File is the site file the site came from, if any. Only the Files page
	// shows it.
	File     string             `json:"-"`
	Chargers []InventoryCharger `json:"chargers"`
}
type InventoryCharger struct {
	ID         string               `json:"id"`
	Name       string               `json:"name"`
	Model      string               `json:"model,omitempty"`
	Protocol   string               `json:"protocol,omitempty"`
	Endpoint   string               `json:"endpoint,omitempty"`
	Power      *bool                `json:"power"`
	Connection string               `json:"connection,omitempty"`
	Boot       string               `json:"boot,omitempty"`
	Fault      bool                 `json:"fault,omitempty"`
	Connectors []InventoryConnector `json:"connectors,omitempty"`
}
type InventoryConnector struct {
	EVSE      int    `json:"evse"`
	Connector int    `json:"connector"`
	State     string `json:"state"`
	Fault     bool   `json:"fault,omitempty"`
	// Transaction reports a running transaction, whatever the state shows.
	Transaction bool `json:"transaction,omitempty"`
}

// ReadInventory reports a failure of one site alongside the remaining results.
func ReadInventory(ctx context.Context) ([]InventorySite, error) {
	dir, err := datadir.Path()
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	type source struct{ socket, db string }
	sources := map[string]source{}
	for _, entry := range entries {
		name := entry.Name()
		ref, ext, _ := strings.Cut(name, ".")
		if !datadir.IsSiteRef(ref) || (ext != "db" && ext != "sock") {
			continue
		}
		paths := sources[ref]
		path := filepath.Join(dir, name)
		if ext == "sock" {
			paths.socket = path
		} else {
			paths.db = path
		}
		sources[ref] = paths
	}
	// Bound simultaneous probes and avoid serial timeouts across unrelated sites.
	sites := make([]InventorySite, 0, len(sources))
	var wg sync.WaitGroup
	slots := make(chan struct{}, 8)
	for ref, paths := range sources {
		if ctx.Err() != nil {
			break
		}
		slots <- struct{}{}
		sites = append(sites, InventorySite{Ref: ref, Chargers: []InventoryCharger{}})
		s := &sites[len(sites)-1]
		wg.Go(func() {
			defer func() { <-slots }()
			if paths.socket != "" {
				s.Status = "unresponsive"
				if fi, err := os.Lstat(paths.socket); err == nil && fi.Mode()&os.ModeSymlink == 0 {
					s.observe(ctx, paths.socket)
				}
			}
			if paths.db != "" {
				s.enrich(ctx, paths.db)
			} else {
				s.Unsaved = s.Status == SiteRunning
			}
		})
	}
	wg.Wait()
	sort.Slice(sites, func(i, j int) bool {
		if sites[i].Name == sites[j].Name {
			return sites[i].Ref < sites[j].Ref
		}
		if sites[i].Name == "" {
			return false
		}
		return sites[j].Name == "" || sites[i].Name < sites[j].Name
	})
	return sites, ctx.Err()
}

// PublicEndpoint leaves only the scheme, host and port of a CSMS address, as
// the rest may hold credentials.
func PublicEndpoint(address string) string {
	u, err := url.Parse(address)
	if err != nil || (u.Scheme != "ws" && u.Scheme != "wss") || u.Hostname() == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

func (s *InventorySite) observe(ctx context.Context, path string) {
	info, rows, err := control.Observe(ctx, path)
	s.Name = info.Site
	if err != nil {
		s.Status = "unresponsive"
		var conflict *control.VersionError
		if errors.As(err, &conflict) {
			s.Status = "incompatible"
		}
		return
	}
	s.Status = SiteRunning
	s.Speed = info.Speed
	for _, row := range rows {
		c := InventoryCharger{ID: row.ChargePointID, Name: row.Name, Protocol: row.OCPP.Version, Power: &row.Powered}
		if row.Powered {
			c.Connection = row.Connection
			c.Boot = row.OCPP.BootStatus
			c.Fault = row.Fault != nil
			for _, k := range row.Connectors {
				c.Connectors = append(c.Connectors, InventoryConnector{EVSE: k.EVSE, Connector: k.Connector, State: k.State, Fault: k.Fault != nil, Transaction: k.TransactionRunning})
			}
		}
		s.Chargers = append(s.Chargers, c)
	}
}

func (s *InventorySite) enrich(ctx context.Context, path string) {
	if s.Status == "" {
		s.Status = "unknown"
	}
	if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
		s.SavedIssue = string(store.Unreadable)
		return
	}
	saved, issue := store.Observe(ctx, path)
	name := saved.Meta.Name
	if name != "" && store.Path(filepath.Dir(path), name) == path {
		s.Name = name
	} else if issue == "" {
		issue = store.Unreadable
	}
	if issue != "" {
		s.SavedIssue = string(issue)
		return
	}
	s.Standalone, s.File = saved.Meta.Implicit, saved.Meta.File
	if s.Status == "unknown" {
		s.Status = SiteStopped
		if saved.Meta.Down {
			s.Status = SiteDown
			return
		}
	}
	if s.Status != SiteRunning {
		s.Speed = saved.Meta.Speed
	}
	live := map[string]*InventoryCharger{}
	for i := range s.Chargers {
		c := &s.Chargers[i]
		live[c.ID] = c
	}
	for _, row := range saved.Chargers {
		c := live[row.ID]
		if s.Status != SiteRunning {
			if saved.Meta.Down {
				continue
			}
			s.Chargers = append(s.Chargers, InventoryCharger{ID: row.ID, Name: row.Name})
			c = &s.Chargers[len(s.Chargers)-1]
			if s.Status == SiteStopped {
				c.Power = new(bool)
			}
		}
		if c == nil {
			continue
		}
		c.Endpoint = PublicEndpoint(row.Spec.CSMSURL)
		if m := row.Spec.Model; m != nil {
			c.Model = m.Name
			if s.Status != SiteRunning {
				c.Protocol = m.OCPPVersion()
			}
		}
	}
}
