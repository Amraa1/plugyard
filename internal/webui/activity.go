package webui

import (
	"context"
	"net/http"
	"regexp"
	"slices"
	"sync"

	"github.com/Amraa1/plugyard/internal/charger"
	"github.com/Amraa1/plugyard/internal/control"
	"github.com/Amraa1/plugyard/internal/datadir"
	"github.com/Amraa1/plugyard/internal/operations"
	"github.com/Amraa1/plugyard/internal/sitelog"
	"github.com/Amraa1/plugyard/internal/store"
)

const (
	// maxFailures is how many recent failures Overview shows.
	maxFailures = 20
	// failureLog is how much of each log is searched for them at first.
	failureLog = 512 << 10
)

// failedEvent matches the events that tell of something that went wrong between a
// charger and its CSMS, a fault included.
var failedEvent = regexp.MustCompile(`(?i)reject|\bfailed|refused|could not|cannot|not entitled|with an error|csms error|answered BootNotification with|: fault \S+$`)

type siteActivity struct {
	Site string `json:"site"`
	operations.Stats
}

type activity struct {
	// Sites holds the running sites that answered.
	Sites    []siteActivity `json:"sites"`
	Failures []logLine      `json:"failures"`
}

// failures remembers the newest failures of each site between requests, so
// that every request reads only what is new in the logs.
type failures struct {
	mu    sync.Mutex
	sites map[string]*siteFailures
}

type siteFailures struct {
	log    sitelog.Source
	recent []charger.Entry
}

func (f *failures) read(dir string, sites []string) []logLine {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sites == nil {
		f.sites = map[string]*siteFailures{}
	}
	for site := range f.sites {
		if !slices.Contains(sites, site) {
			delete(f.sites, site)
		}
	}
	lines := []logLine{}
	for _, name := range sites {
		site := f.sites[name]
		if site == nil || site.log.Behind() > recentLog {
			site = &siteFailures{log: sitelog.Source{Path: store.LogPath(dir, name), Wanted: func(e charger.Entry) bool {
				return e.Kind == charger.Event && failedEvent.MatchString(e.Text)
			}}}
			f.sites[name] = site
			site.recent, _ = site.log.Recent(failureLog)
		} else {
			site.recent = append(site.recent, site.log.More()...)
		}
		site.recent = slices.Clone(site.recent[max(0, len(site.recent)-maxFailures):])
		for _, e := range site.recent {
			lines = append(lines, newLogLine(name, e))
		}
	}
	slices.SortStableFunc(lines, func(a, b logLine) int { return b.when.Compare(a.when) })
	return lines[:min(len(lines), maxFailures)]
}

// serveActivity reads what "plugyard stats" shows, added up by site.
func (l *liveInventory) serveActivity(w http.ResponseWriter, r *http.Request) {
	dir, err := datadir.Path()
	if err != nil {
		writeFailure(w, err)
		return
	}
	names, err := l.logSites(r.Context())
	if err != nil {
		writeFailure(w, err)
		return
	}
	writeJSON(w, http.StatusOK, activity{Sites: readActivity(r.Context(), dir, names), Failures: l.failures.read(dir, names)})
}

func readActivity(ctx context.Context, dir string, names []string) []siteActivity {
	read := make([]*siteActivity, len(names))
	var wg sync.WaitGroup
	slots := make(chan struct{}, 8)
	for i, name := range names {
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			_, chargers, err := control.Observe(ctx, control.SocketPath(dir, name))
			if err != nil {
				return
			}
			site := &siteActivity{Site: name}
			for _, c := range chargers {
				if c.Powered {
					site.Add(operations.ReadStats(c))
				}
			}
			read[i] = site
		})
	}
	wg.Wait()
	sites := []siteActivity{}
	for _, site := range read {
		if site != nil {
			sites = append(sites, *site)
		}
	}
	return sites
}
