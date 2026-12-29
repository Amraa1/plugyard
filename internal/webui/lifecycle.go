package webui

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"time"

	"github.com/Amraa1/plugyard/internal/control"
	"github.com/Amraa1/plugyard/internal/datadir"
	"github.com/Amraa1/plugyard/internal/operations"
)

// lifecycleTimeout bounds an operation that no longer ends with its request.
const lifecycleTimeout = 5 * time.Minute

type chargerRef struct {
	Site string `json:"site"`
	ID   string `json:"id"`
}

type chargerPower struct {
	Op       string `json:"op"`
	Chargers []struct {
		chargerRef
		// Force removes the charger even while it runs.
		Force bool `json:"force"`
	} `json:"chargers"`
}

type sitePower struct {
	Op    string `json:"op"`
	Site  string `json:"site"`
	Reset bool   `json:"reset"`
}

type chargerResult struct {
	chargerRef
	Outcome operations.Outcome `json:"outcome"`
	Message string             `json:"message"`
}

// serveChargerPower powers chargers on or off, or removes them. It only
// accepts exact references, so it can never act on another site's charger.
func (l *liveInventory) serveChargerPower(w http.ResponseWriter, r *http.Request) {
	var request chargerPower
	if !readRequest(w, r, &request) {
		return
	}
	var refs, forced []operations.ChargerRef
	for _, c := range request.Chargers {
		ref := operations.ChargerRef{Site: c.Site, ChargePointID: c.ID}
		if c.Force {
			forced = append(forced, ref)
		} else {
			refs = append(refs, ref)
		}
	}
	l.change(w, r, func(ctx context.Context) (any, error) {
		if len(refs) == 0 || len(forced) == 0 {
			shown, err := powerChargers(ctx, append(refs, forced...), request.Op, len(forced) > 0)
			return map[string]any{"results": shown}, err
		}
		shown, err := powerChargers(ctx, refs, request.Op, false)
		if err != nil {
			return nil, err
		}
		rest, err := powerChargers(ctx, forced, request.Op, true)
		if err != nil {
			// The others have changed, so this is a partial result. An error
			// means that none of these did.
			for _, ref := range forced {
				rest = append(rest, chargerResult{chargerRef{ref.Site, ref.ChargePointID}, operations.Rejected, hideURLs(err.Error())})
			}
		}
		return map[string]any{"results": append(shown, rest...)}, nil
	})
}

func powerChargers(ctx context.Context, refs []operations.ChargerRef, op string, force bool) ([]chargerResult, error) {
	session, err := operations.Open(ctx, "")
	if err != nil {
		return nil, err
	}
	defer session.Close()
	results, _, err := session.Power(ctx, operations.Selection{Refs: refs}, op, force)
	if err != nil {
		return nil, err
	}
	shown := make([]chargerResult, len(results))
	for i, result := range results {
		shown[i] = chargerResult{
			chargerRef{result.Charger.Site, result.Charger.ChargePointID}, result.Outcome, hideURLs(result.Reply.Message),
		}
	}
	return shown, nil
}

// serveSitePower starts or stops a site, or takes it off the list. A site is
// restarted by restarting its chargers, which never leaves it without a
// process.
func (l *liveInventory) serveSitePower(w http.ResponseWriter, r *http.Request) {
	var request sitePower
	if !readRequest(w, r, &request) {
		return
	}
	l.change(w, r, func(ctx context.Context) (any, error) {
		if request.Site == "" {
			return nil, &operations.Error{Kind: operations.InvalidRequest, Err: errors.New("name a site")}
		}
		dir, err := datadir.Path()
		if err != nil {
			return nil, err
		}
		result := ""
		switch request.Op {
		case control.OpStart:
			var info control.Info
			info, _, err = operations.StartSite(ctx, dir, request.Site)
			result = "started"
			if info.Site == "" {
				result = "all_declared_stopped"
			}
		case control.OpStop:
			var wasRunning bool
			wasRunning, err = operations.StopSite(ctx, dir, request.Site)
			result = "stopped"
			if !wasRunning {
				result = "already_stopped"
			}
		case "remove":
			err = operations.DownSite(ctx, dir, request.Site, request.Reset)
			result = "removed"
		default:
			err = &operations.Error{Kind: operations.InvalidRequest, Err: errors.New("unknown site operation")}
		}
		if err != nil {
			return nil, err
		}
		return map[string]string{"result": result}, nil
	})
}

// change runs an operation to its end even when the tab that asked for it
// closes, then shows its effect in every tab.
func (l *liveInventory) change(w http.ResponseWriter, r *http.Request, run func(context.Context) (any, error)) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), lifecycleTimeout)
	defer cancel()
	result, err := run(ctx)
	_, _ = l.refresh(ctx)
	if err != nil {
		writeFailure(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func writeFailure(w http.ResponseWriter, err error) {
	if errors.Is(err, operations.ErrNameTaken) {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"errors": map[string]string{"name": "taken"}})
		return
	}
	if path, ok := fileExists(err); ok {
		writeJSON(w, http.StatusConflict, map[string]string{"kind": "fileExists", "message": err.Error(), "path": path})
		return
	}
	kind, status := failure(err)
	writeJSON(w, status, map[string]string{"kind": string(kind), "message": hideURLs(err.Error())})
}

func readRequest(w http.ResponseWriter, r *http.Request, into any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(into); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"kind": string(operations.InvalidRequest), "message": "send the operation as a JSON object",
		})
		return false
	}
	return true
}

func failure(err error) (operations.Kind, int) {
	if errors.Is(err, control.ErrAlreadyRunning) {
		return operations.Conflict, http.StatusConflict
	}
	var known *operations.Error
	if !errors.As(err, &known) {
		return "failed", http.StatusInternalServerError
	}
	switch known.Kind {
	case operations.InvalidRequest:
		return known.Kind, http.StatusBadRequest
	case operations.NotFound:
		return known.Kind, http.StatusNotFound
	case operations.Unavailable:
		return known.Kind, http.StatusServiceUnavailable
	default:
		return known.Kind, http.StatusConflict
	}
}

var socketURL = regexp.MustCompile(`(wss?://)(?:[^\s"'/?#]*@)?([^\s"'/?#]*)[^\s"']*`)

// hideURLs leaves only the scheme, host and port of the CSMS addresses in a
// message, as everywhere else in the browser.
func hideURLs(message string) string {
	return dialURL.ReplaceAllString(socketURL.ReplaceAllString(message, "$1$2"), "$1$2")
}

// A failed connection names the CSMS address as an HTTP one.
var dialURL = regexp.MustCompile(`(handshake request: Get "https?://)(?:[^"/?#]*@)?([^"/?#]*)[^"]*`)
