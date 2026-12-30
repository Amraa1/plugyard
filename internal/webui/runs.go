package webui

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/Amraa1/plugyard/internal/control"
	"github.com/Amraa1/plugyard/internal/datadir"
	"github.com/Amraa1/plugyard/internal/operations"
	"github.com/Amraa1/plugyard/internal/scenario"
)

// runsTimeout bounds how long one site may take to list its runs.
const runsTimeout = 3 * time.Second

// reachSite connects to one running site, so that another one that does not
// answer cannot get in the way.
func reachSite(ctx context.Context, site string) (*control.Client, error) {
	dir, err := datadir.Path()
	if err != nil {
		return nil, err
	}
	if site == "" {
		return nil, refuse("choose a running site")
	}
	client, err := control.Probe(ctx, dir, site)
	switch {
	case err != nil && (control.NobodyListens(err) || errors.Is(err, os.ErrNotExist)):
		return nil, siteError(operations.NotFound, "site %q is not running", site)
	case err != nil:
		return nil, siteError(operations.Unavailable, "site %q did not answer: %w", site, err)
	case client.Info.Protocol != control.ProtocolVersion:
		defer client.Close()
		return nil, &operations.Error{Kind: operations.VersionConflict, Err: &control.VersionError{Site: site, Protocol: client.Info.Protocol}}
	}
	return client, nil
}

func siteError(kind operations.Kind, format string, args ...any) error {
	return &operations.Error{Kind: kind, Err: fmt.Errorf(format, args...)}
}

func runFailure(err error) error {
	switch {
	case errors.Is(err, control.ErrNoRun):
		return &operations.Error{Kind: operations.NotFound, Err: err}
	case errors.Is(err, control.ErrRunsUnsupported):
		return &operations.Error{Kind: operations.VersionConflict, Err: err}
	}
	return err
}

// serveRuns lists the scenario runs of the running sites, whichever interface
// started them: active ones first, then the latest.
func (l *liveInventory) serveRuns(w http.ResponseWriter, r *http.Request) {
	names, err := l.logSites(r.Context())
	if err != nil {
		writeFailure(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), runsTimeout)
	defer cancel()
	found := make([][]control.Run, len(names))
	var wg sync.WaitGroup
	slots := make(chan struct{}, 8)
	for i, name := range names {
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			if client, err := reachSite(ctx, name); err == nil {
				defer client.Close()
				found[i], _ = client.Runs(ctx)
			}
		})
	}
	wg.Wait()
	runs := slices.Concat(found...)
	slices.SortStableFunc(runs, func(a, b control.Run) int {
		if active := a.Status == control.RunActive; active != (b.Status == control.RunActive) {
			if active {
				return -1
			}
			return 1
		}
		return b.Started.Compare(a.Started)
	})
	writeJSON(w, http.StatusOK, map[string]any{"runs": append([]control.Run{}, runs...)})
}

// serveStartRun runs the scenario text that the user sees, or a part of it,
// against one site. The site carries it out, whatever happens to this server.
func (l *liveInventory) serveStartRun(w http.ResponseWriter, r *http.Request) {
	var form struct {
		editRequest
		Site string `json:"site"`
		// Speed is that of the site when it is 0.
		Speed float64 `json:"speed"`
		// From and To are the first and the last step when they are 0.
		From     int  `json:"from"`
		To       int  `json:"to"`
		FailFast bool `json:"failFast"`
	}
	if !readRequest(w, r, &form) {
		return
	}
	current, _, err := l.files.editing(form.Path)
	if err != nil {
		writeFailure(w, err)
		return
	}
	form.Kind = scenarioKind
	restored, problems := check(current, form.editRequest)
	if cannotSave(w, problems) {
		return
	}
	l.change(w, r, func(ctx context.Context) (any, error) {
		s, err := scenario.Parse([]byte(restored))
		if err != nil {
			return nil, refuse("%w", err)
		}
		request := control.RunRequest{Scenario: s.Name, Steps: s.Steps, Speed: form.Speed, FailFast: form.FailFast}
		if form.From != 0 || form.To != 0 {
			if form.From == 0 {
				form.From = 1
			}
			if form.To == 0 {
				form.To = len(s.Steps)
			}
			if request.Steps, request.Base, err = s.Part(form.From, form.To); err != nil {
				return nil, refuse("%w", err)
			}
		}
		if form.Speed < 0 {
			return nil, refuse("the speed must be above 0")
		}
		client, err := reachSite(ctx, form.Site)
		if err != nil {
			return nil, err
		}
		defer client.Close()
		if request.Speed == 0 {
			if request.Speed = client.Info.Speed; request.Speed <= 0 {
				request.Speed = 1
			}
		}
		run, err := client.StartRun(ctx, request)
		return run, runFailure(err)
	})
}

// serveCancelRun ends a run before its next step.
func (l *liveInventory) serveCancelRun(w http.ResponseWriter, r *http.Request) {
	l.change(w, r, func(ctx context.Context) (any, error) {
		client, err := reachSite(ctx, r.PathValue("site"))
		if err != nil {
			return nil, err
		}
		defer client.Close()
		run, err := client.CancelRun(ctx, r.PathValue("id"))
		return run, runFailure(err)
	})
}

// serveRun streams a run from its beginning until it has ended. A tab that
// leaves does not affect the run.
func serveRun(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "Streaming is unavailable.", http.StatusInternalServerError)
		return
	}
	client, err := reachSite(r.Context(), r.PathValue("site"))
	if err != nil {
		writeFailure(w, err)
		return
	}
	defer client.Close()
	started := false
	err = client.FollowRun(r.Context(), r.PathValue("id"), func(update control.RunUpdate) error {
		if !started {
			started = true
			w.Header().Set("Content-Type", "text/event-stream")
			w.Header().Set("Cache-Control", "no-cache")
		}
		if update.Step != nil {
			for i := range update.Step.Results {
				update.Step.Results[i].Message = hideURLs(update.Step.Results[i].Message)
			}
			return writeEvent(w, flusher, "step", update.Step, "")
		}
		return writeEvent(w, flusher, "run", update.Run, "")
	})
	if err != nil && !started {
		writeFailure(w, runFailure(err))
	}
}
