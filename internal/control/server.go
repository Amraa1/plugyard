package control

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/Amraa1/plugyard/internal/charger"
	"github.com/Amraa1/plugyard/internal/datadir"
	"github.com/Amraa1/plugyard/internal/model"
	"github.com/Amraa1/plugyard/internal/site"
)

// ErrAlreadyRunning is returned by Serve when a live process already serves
// a site of the same name.
var ErrAlreadyRunning = errors.New("the site is already running")

// maxSocketPath is the longest socket path that works on every supported
// system: macOS allows 103 characters, Linux and Windows 107.
const maxSocketPath = 103

// Server answers commands for one running site.
type Server struct {
	site     *site.Site
	runs     Runs
	shutdown func()
	listener net.Listener
	http     *http.Server

	subscriberMu sync.Mutex
	subscribers  map[chan struct{}]struct{}
}

// Serve starts answering commands for s on its socket in dataDir. shutdown
// is called when a command asks the site to shut down. runs carries out
// scenarios.
func Serve(dataDir string, s *site.Site, shutdown func(), runs Runs) (*Server, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	path := SocketPath(dataDir, s.Name())

	// A socket file may be left over from a process that died. Only a
	// process that answers counts as running.
	if _, err := probe(context.Background(), path); err == nil {
		return nil, fmt.Errorf("site %q: %w", s.Name(), ErrAlreadyRunning)
	}
	_ = os.Remove(path)

	// Operating systems cap socket paths at about 100 characters and report
	// a longer one as a bare "invalid argument".
	if len(path) > maxSocketPath {
		return nil, fmt.Errorf("the data directory path %s is too long for a socket (%d characters, limit %d); set %s to a shorter path",
			dataDir, len(path), maxSocketPath, datadir.Env)
	}

	listener, err := net.Listen("unix", path)
	if err != nil {
		return nil, fmt.Errorf("cannot open the control socket %s: %w", path, err)
	}
	_ = os.Chmod(path, 0o600)

	srv := &Server{
		site: s, runs: runs, shutdown: shutdown, listener: listener,
		subscribers: make(map[chan struct{}]struct{}),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/info", srv.handleInfo)
	mux.HandleFunc("GET /v1/chargers", srv.handleChargers)
	mux.HandleFunc("GET /v1/inspect", srv.handleInspect)
	mux.HandleFunc("GET /v1/events", srv.handleEvents)
	mux.HandleFunc("POST /v1/exec", srv.handleExec)
	mux.HandleFunc("POST /v1/power", srv.handlePower)
	mux.HandleFunc("POST /v1/shutdown", srv.handleShutdown)
	if runs != nil {
		mux.HandleFunc("POST /v1/runs", srv.handleStartRun)
		mux.HandleFunc("GET /v1/runs", srv.handleRuns)
		mux.HandleFunc("GET /v1/runs/{id}", srv.handleFollowRun)
		mux.HandleFunc("POST /v1/runs/{id}/cancel", srv.handleCancelRun)
	}
	srv.http = &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}

	go func() { _ = srv.http.Serve(listener) }()
	return srv, nil
}

// Close stops answering commands and removes the socket.
func (srv *Server) Close() {
	// This removes the socket file. Do not remove it again after waiting for
	// requests: by then the file can be the one of the next process that runs
	// this site.
	_ = srv.listener.Close()

	// Event streams never end by themselves, so they would hold up Shutdown.
	srv.subscriberMu.Lock()
	for subscriber := range srv.subscribers {
		delete(srv.subscribers, subscriber)
		close(subscriber)
	}
	srv.subscriberMu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := srv.http.Shutdown(ctx); err != nil {
		_ = srv.http.Close()
	}
}

func (srv *Server) broadcast() {
	srv.subscriberMu.Lock()
	defer srv.subscriberMu.Unlock()
	for subscriber := range srv.subscribers {
		select {
		case subscriber <- struct{}{}:
		default:
		}
	}
}

func (srv *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "Streaming is unavailable.", http.StatusInternalServerError)
		return
	}
	subscriber := make(chan struct{}, 1)
	srv.subscriberMu.Lock()
	srv.subscribers[subscriber] = struct{}{}
	srv.subscriberMu.Unlock()
	defer func() {
		srv.subscriberMu.Lock()
		delete(srv.subscribers, subscriber)
		srv.subscriberMu.Unlock()
	}()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	// Subscribe waits for the headers, so send them before the first event.
	flusher.Flush()
	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()
	for {
		select {
		case _, ok := <-subscriber:
			if !ok {
				return
			}
			if _, err := w.Write([]byte("event: changed\ndata: {}\n\n")); err != nil {
				return
			}
			flusher.Flush()
		case <-heartbeat.C:
			if _, err := w.Write([]byte("event: ping\ndata: {}\n\n")); err != nil {
				return
			}
			flusher.Flush()
		case <-r.Context().Done():
			return
		}
	}
}

func (srv *Server) handleInfo(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, Info{
		Protocol: ProtocolVersion,
		Site:     srv.site.Name(),
		PID:      os.Getpid(),
		Chargers: srv.site.Len(),
		Powered:  srv.site.Powered(),
		CSMS:     srv.site.CSMS(),
		Speed:    srv.site.Speed(),
	})
}

func (srv *Server) handleShutdown(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, struct{}{})
	srv.broadcast()
	if srv.shutdown != nil {
		// Answer first: shutting down closes this very connection.
		go srv.shutdown()
	}
}

func (srv *Server) handleChargers(w http.ResponseWriter, _ *http.Request) {
	states := []wireState{}
	for _, m := range srv.site.States() {
		states = append(states, wireState{
			ChargerState: ChargerState{Site: srv.site.Name(), Name: m.Name, Snapshot: m.Snapshot},
			Powered:      m.Powered,
		})
	}
	writeJSON(w, states)
}

func (srv *Server) handleInspect(w http.ResponseWriter, r *http.Request) {
	member, state, ok := srv.site.Inspect(r.URL.Query().Get("id"))
	if !ok {
		http.Error(w, "the site has no such charger", http.StatusNotFound)
		return
	}
	writeJSON(w, Inspection{Model: member.Model, CSMSURL: member.CSMS.URL, State: state, Declared: member.Declared})
}

func (srv *Server) handleExec(w http.ResponseWriter, r *http.Request) {
	var req ExecRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "the request is not valid JSON", http.StatusBadRequest)
		return
	}

	// Chargers are independent, so the action runs on all of them at once.
	results := make([]ExecResult, len(req.ChargePointIDs))
	var wg sync.WaitGroup
	for i, id := range req.ChargePointIDs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result := ExecResult{ChargePointID: id}
			message, err := srv.exec(r.Context(), id, req, &result)
			if err != nil {
				result.Message = err.Error()
			} else {
				result.OK = true
				result.Message = message
			}
			results[i] = result
		}()
	}
	wg.Wait()
	srv.broadcast()
	writeJSON(w, results)
}

func (srv *Server) exec(ctx context.Context, id string, req ExecRequest, result *ExecResult) (string, error) {
	c := srv.site.Charger(id)
	switch {
	case c != nil:
		place, native, err := c.ResolvePlace(req.EVSE, req.Connector, ChargerByDefault(req.Action))
		if err != nil {
			return "", err
		}
		result.Place = place
		if req.EVSE > 0 && req.Connector == 0 {
			switch req.Action {
			case ActionFault:
				result.Place.Connector = 0
				return c.FaultEVSE(req.EVSE, req.Fault)
			case ActionClear:
				result.Place.Connector = 0
				return c.ClearEVSEFault(req.EVSE)
			}
		}
		result.OCPP = native
		return srv.runAction(ctx, c, place, req)
	case srv.site.Has(id):
		return "", errors.New("the charger is stopped")
	default:
		return "", errors.New("no such charger in this site")
	}
}

func (srv *Server) handlePower(w http.ResponseWriter, r *http.Request) {
	var req PowerRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "the request is not valid JSON", http.StatusBadRequest)
		return
	}

	var op func(id string) (string, error)
	switch req.Op {
	case OpStart:
		op = srv.site.Start
	case OpStop:
		op = srv.site.Stop
	case OpRestart:
		op = srv.site.Restart
	case OpKill:
		op = srv.site.Kill
	case OpRemove:
		op = func(id string) (string, error) { return srv.site.Remove(id, req.Force) }
	default:
		http.Error(w, fmt.Sprintf("unknown operation %q", req.Op), http.StatusBadRequest)
		return
	}

	results := make([]ExecResult, len(req.ChargePointIDs))
	var wg sync.WaitGroup
	for i, id := range req.ChargePointIDs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result := ExecResult{ChargePointID: id}
			message, err := op(id)
			if err != nil {
				result.Message = err.Error()
			} else {
				result.OK = true
				result.Message = message
			}
			results[i] = result
		}()
	}
	wg.Wait()
	srv.broadcast()
	writeJSON(w, results)
}

func (srv *Server) runAction(ctx context.Context, c *charger.Charger, place model.Place, req ExecRequest) (string, error) {
	switch req.Action {
	case ActionPlug:
		params, err := srv.site.EVParams(c.ID(), req.EVPreset, req.EV)
		if err != nil {
			return "", err
		}
		return c.Plug(ctx, place, params)
	case ActionUnplug:
		return c.Unplug(place)
	case ActionTap:
		return c.TapTag(ctx, place, req.Tag, req.TagType)
	case ActionStop:
		return c.StopTransaction(place)
	case ActionUnlock:
		return c.Unlock(place)
	case ActionFault:
		return c.Fault(place, req.Fault)
	case ActionClear:
		return c.ClearFault(place)
	case ActionOffline:
		return c.Offline(req.For)
	case ActionOnline:
		return c.Online()
	case ActionReboot:
		return c.Reboot()
	case ActionFail:
		return c.Fail(req.Fail)
	default:
		return "", fmt.Errorf("unknown action %q", req.Action)
	}
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
