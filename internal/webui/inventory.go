package webui

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Amraa1/plugyard/internal/control"
	"github.com/Amraa1/plugyard/internal/datadir"
	"github.com/Amraa1/plugyard/internal/operations"
	"github.com/Amraa1/plugyard/internal/store"
)

// Management is mounted only behind Server's browser session checks. A
// nil Preferences leaves out the preferences routes.
func Management(prefs *Preferences) http.Handler {
	live := &liveInventory{
		preferences: prefs,
		files:       &projectFiles{preferences: prefs, show: showFolder, opened: map[string]bool{}, scenarios: map[string]bool{}, key: []byte(rand.Text())},
		subscribers: make(map[chan inventoryEvent]struct{}),
		sources:     make(map[string]*control.Subscription),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /_ui/inventory", func(w http.ResponseWriter, r *http.Request) {
		if _, err := live.refresh(r.Context()); err != nil {
			http.Error(w, "Unable to read the local inventory.", http.StatusServiceUnavailable)
			return
		}
		// The answer can arrive after an event that is newer.
		live.mu.Lock()
		sites, revision := copySites(live.sites), live.revision
		live.mu.Unlock()
		w.Header().Set("Inventory-Revision", strconv.FormatUint(revision, 10))
		writeJSON(w, http.StatusOK, sites)
	})
	mux.HandleFunc("GET /_ui/events", live.serveEvents)
	mux.HandleFunc("GET /_ui/charger", serveCharger)
	mux.HandleFunc("GET /_ui/models", live.serveModels)
	mux.HandleFunc("POST /_ui/files/read", live.files.serveRead)
	mux.HandleFunc("POST /_ui/files/check", live.files.serveCheck)
	mux.HandleFunc("POST /_ui/files/write", live.files.serveWrite)
	mux.HandleFunc("POST /_ui/files/model", live.files.serveModelRef)
	mux.HandleFunc("POST /_ui/models", live.files.serveNewModel)
	mux.HandleFunc("POST /_ui/models/duplicate", live.files.serveDuplicateModel)
	mux.HandleFunc("POST /_ui/models/import", live.files.serveImportModel)
	mux.HandleFunc("POST /_ui/models/export", live.files.serveExportModel)
	mux.HandleFunc("GET /_ui/presets", servePresets)
	mux.HandleFunc("GET /_ui/chargers/settings", live.serveSettings)
	mux.HandleFunc("POST /_ui/chargers", live.serveCreate)
	mux.HandleFunc("POST /_ui/chargers/preview", live.servePreview)
	mux.HandleFunc("POST /_ui/sites/preview", serveSitePreview)
	mux.HandleFunc("POST /_ui/sites", live.serveCreateSite)
	mux.HandleFunc("POST /_ui/chargers/power", live.serveChargerPower)
	mux.HandleFunc("POST /_ui/chargers/action", live.serveAction)
	mux.HandleFunc("POST /_ui/sites/power", live.serveSitePower)
	mux.HandleFunc("POST /_ui/logs", live.serveLogs)
	mux.HandleFunc("POST /_ui/activity", live.serveActivity)
	mux.HandleFunc("GET /_ui/files", live.serveFiles)
	mux.HandleFunc("POST /_ui/files/browse", serveBrowse)
	mux.HandleFunc("POST /_ui/files/open", live.serveOpen)
	mux.HandleFunc("POST /_ui/files/reveal", live.files.serveReveal)
	mux.HandleFunc("POST /_ui/files/import", live.serveImport)
	mux.HandleFunc("POST /_ui/files/add", live.serveAdd)
	mux.HandleFunc("POST /_ui/files/review", live.serveReview)
	mux.HandleFunc("POST /_ui/files/apply", live.serveApply)
	mux.HandleFunc("POST /_ui/files/copy", live.files.serveCopyModel)
	mux.HandleFunc("POST /_ui/files/save", live.serveSaveAsFiles)
	mux.HandleFunc("POST /_ui/files/relink", live.serveRelink)
	mux.HandleFunc("GET /_ui/scenarios", live.files.serveScenarios)
	mux.HandleFunc("POST /_ui/scenarios", live.files.serveNewScenario)
	mux.HandleFunc("POST /_ui/scenarios/open", live.files.serveOpenScenario)
	mux.HandleFunc("POST /_ui/scenarios/import", live.files.serveImportScenario)
	mux.HandleFunc("POST /_ui/scenarios/preview", live.files.servePreview)
	mux.HandleFunc("GET /_ui/runs", live.serveRuns)
	mux.HandleFunc("POST /_ui/runs", live.serveStartRun)
	mux.HandleFunc("GET /_ui/runs/{site}/{id}", serveRun)
	mux.HandleFunc("POST /_ui/runs/{site}/{id}/cancel", live.serveCancelRun)
	if prefs != nil {
		mux.HandleFunc("GET /_ui/preferences", prefs.serveRead)
		mux.HandleFunc("PATCH /_ui/preferences", prefs.serveSave)
		mux.HandleFunc("GET /_ui/app", prefs.serveApp)
		mux.HandleFunc("PUT /_ui/app/sign-in", prefs.serveSignIn)
		mux.HandleFunc("POST /_ui/app/quit", prefs.serveQuit)
	}
	return &inventoryManagement{Handler: mux, live: live}
}

type inventoryManagement struct {
	http.Handler
	live *liveInventory
}

func (m *inventoryManagement) Close() { m.live.close() }

type inventoryEvent struct {
	name string
	data inventoryEventData
}

type inventoryEventData struct {
	Revision uint64                     `json:"revision"`
	Sites    []operations.InventorySite `json:"sites"`
	Removed  []string                   `json:"removed,omitempty"`
	Upserted []operations.InventorySite `json:"upserted,omitempty"`
}

const retryUnread = 300 * time.Millisecond

type liveInventory struct {
	preferences *Preferences
	files       *projectFiles
	mu          sync.Mutex
	revision    uint64
	sites       []operations.InventorySite
	subscribers map[chan inventoryEvent]struct{}
	ticker      *time.Ticker
	stop        chan struct{}
	closeOnce   sync.Once
	startOnce   sync.Once
	sources     map[string]*control.Subscription
	// reads counts the readings that began, and shown is the one that sites
	// holds, since readings can overtake each other.
	reads, shown uint64
	failures     failures
}

func (l *liveInventory) start() {
	l.startOnce.Do(func() {
		l.ticker = time.NewTicker(5 * time.Second)
		l.stop = make(chan struct{})
		l.syncSources(context.Background())
		go l.reconcile()
	})
}

func (l *liveInventory) syncSources(ctx context.Context) {
	dir, err := datadir.Path()
	if err != nil {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	wanted := make(map[string]struct{})
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".sock") {
			continue
		}
		ref := strings.TrimSuffix(name, ".sock")
		if !datadir.IsSiteRef(ref) {
			continue
		}
		wanted[filepath.Join(dir, name)] = struct{}{}
	}

	l.mu.Lock()
	for path, subscription := range l.sources {
		if _, ok := wanted[path]; ok {
			continue
		}
		subscription.Close()
		delete(l.sources, path)
	}
	existing := make(map[string]struct{}, len(l.sources))
	for path := range l.sources {
		existing[path] = struct{}{}
	}
	l.mu.Unlock()

	for path := range wanted {
		if _, ok := existing[path]; ok {
			continue
		}
		client, err := control.ProbePath(ctx, path)
		if err != nil {
			continue
		}
		subscription, err := client.Subscribe(ctx)
		client.Close()
		if err != nil {
			continue
		}
		l.mu.Lock()
		if l.stop == nil {
			subscription.Close()
			l.mu.Unlock()
			continue
		}
		l.sources[path] = subscription
		l.mu.Unlock()
		go func(changes <-chan struct{}) {
			for {
				if _, ok := <-changes; !ok {
					return
				}
				_, _ = l.refresh(context.Background())
			}
		}(subscription.Changes)
	}
}

func (l *liveInventory) close() {
	l.closeOnce.Do(func() {
		l.mu.Lock()
		if l.ticker != nil {
			l.ticker.Stop()
		}
		if l.stop != nil {
			close(l.stop)
		}
		for subscriber := range l.subscribers {
			delete(l.subscribers, subscriber)
			close(subscriber)
		}
		for path, subscription := range l.sources {
			subscription.Close()
			delete(l.sources, path)
		}
		l.mu.Unlock()
	})
}

func (l *liveInventory) reconcile() {
	for {
		select {
		case <-l.ticker.C:
			l.syncSources(context.Background())
			_, _ = l.refresh(context.Background())
		case <-l.stop:
			return
		}
	}
}

func (l *liveInventory) refresh(ctx context.Context) ([]operations.InventorySite, error) {
	l.mu.Lock()
	l.reads++
	read := l.reads
	l.mu.Unlock()
	sites, err := operations.ReadInventory(ctx)
	if err != nil {
		return nil, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if read < l.shown {
		return copySites(l.sites), nil
	}
	l.shown = read
	if reflect.DeepEqual(l.sites, sites) {
		return copySites(l.sites), nil
	}
	previous := make(map[string]operations.InventorySite, len(l.sites))
	for _, site := range l.sites {
		previous[site.Ref] = site
	}
	current := make(map[string]operations.InventorySite, len(sites))
	for _, site := range sites {
		current[site.Ref] = site
	}
	removed := make([]string, 0)
	upserted := make([]operations.InventorySite, 0)
	for ref := range previous {
		if _, ok := current[ref]; !ok {
			removed = append(removed, ref)
		}
	}
	sort.Strings(removed)
	for _, site := range sites {
		before, exists := previous[site.Ref]
		if !exists || !reflect.DeepEqual(before, site) {
			upserted = append(upserted, site)
		}
	}
	// A site that starts or stops cannot be read for a moment. Look again soon
	// instead of at the next tick, but only once for each such change.
	if slices.ContainsFunc(upserted, func(site operations.InventorySite) bool {
		return site.SavedIssue == string(store.Unreadable) || site.Status == "unresponsive"
	}) {
		time.AfterFunc(retryUnread, func() { _, _ = l.refresh(context.Background()) })
	}
	l.sites = copySites(sites)
	l.revision++
	event := inventoryEvent{name: "inventory", data: inventoryEventData{
		Revision: l.revision,
		Removed:  removed,
		Upserted: upserted,
	}}
	for subscriber := range l.subscribers {
		select {
		case subscriber <- event:
		default:
			select {
			case <-subscriber:
			default:
			}
			select {
			case subscriber <- inventoryEvent{name: "snapshot", data: inventoryEventData{
				Revision: l.revision,
				Sites:    copySites(l.sites),
			}}:
			default:
			}
		}
	}
	return copySites(l.sites), nil
}

func copySites(sites []operations.InventorySite) []operations.InventorySite {
	result := make([]operations.InventorySite, len(sites))
	copy(result, sites)
	for i := range result {
		result[i].Chargers = slices.Clone(sites[i].Chargers)
	}
	return result
}

func (l *liveInventory) serveEvents(w http.ResponseWriter, r *http.Request) {
	l.start()
	sites, revision, subscriber, err := l.subscribe(r.Context())
	if err != nil {
		http.Error(w, "Unable to read the local inventory.", http.StatusServiceUnavailable)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "Streaming is unavailable.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	_ = writeInventoryEvent(w, flusher, inventoryEvent{name: "snapshot", data: inventoryEventData{
		Revision: revision,
		Sites:    sites,
	}})
	defer func() {
		l.mu.Lock()
		delete(l.subscribers, subscriber)
		l.mu.Unlock()
	}()

	saved, leave := l.preferences.follow()
	defer leave()
	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()
	for {
		select {
		case event, ok := <-subscriber:
			if !ok {
				return
			}
			_ = writeInventoryEvent(w, flusher, event)
		case <-saved:
			if reading, err := l.preferences.Store.Read(); err == nil {
				_ = writeEvent(w, flusher, "preferences", l.preferences.view(reading), "")
			}
		case <-heartbeat.C:
			_ = writeInventoryEvent(w, flusher, inventoryEvent{name: "ping", data: inventoryEventData{Revision: l.currentRevision()}})
		case <-r.Context().Done():
			return
		}
	}
}

func (l *liveInventory) currentRevision() uint64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.revision
}

func (l *liveInventory) subscribe(ctx context.Context) ([]operations.InventorySite, uint64, chan inventoryEvent, error) {
	if _, err := l.refresh(ctx); err != nil {
		return nil, 0, nil, err
	}
	subscriber := make(chan inventoryEvent, 4)
	l.mu.Lock()
	l.subscribers[subscriber] = struct{}{}
	sites := copySites(l.sites)
	revision := l.revision
	l.mu.Unlock()
	return sites, revision, subscriber, nil
}

func writeInventoryEvent(w http.ResponseWriter, flusher http.Flusher, event inventoryEvent) error {
	return writeEvent(w, flusher, event.name, event.data, "id: "+strconv.FormatUint(event.data.Revision, 10)+"\n")
}

func writeEvent(w http.ResponseWriter, flusher http.Flusher, name string, value any, id string) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if _, err := w.Write([]byte("event: " + name + "\ndata: " + string(data) + "\n" + id + "\n")); err != nil {
		return err
	}
	flusher.Flush()
	return nil
}
