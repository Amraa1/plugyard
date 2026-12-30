package control

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// StepStopTransaction is what a scenario calls ActionStop, because "stop"
// powers a charger off there.
const StepStopTransaction = "stop-transaction"

// Step is one timed action.
type Step struct {
	// Number is the step's position in the scenario, counting from 1.
	Number int `json:"number"`
	// At is when the step runs, counted from the start of the run.
	At time.Duration `json:"at"`
	// Charger is a charge point ID, a name, or a pattern.
	Charger string `json:"charger"`
	// Do is the action, as a scenario file names it.
	Do string `json:"do"`
	// Request holds the action with its options, for the actions of
	// "plugyard exec". Its list of chargers is filled in when the step runs.
	Request ExecRequest `json:"request"`
}

// Power reports whether the step powers chargers on or off, as "plugyard
// start", "stop", "restart" and "kill" do.
func (s Step) Power() bool {
	switch s.Do {
	case OpStop, OpStart, OpRestart, OpKill:
		return true
	}
	return false
}

// Describe returns the action with its options as it would be typed after
// "plugyard exec <charger>".
func (s Step) Describe() string {
	parts := []string{s.Do}
	if s.Do == StepStopTransaction {
		parts[0] = ActionStop
	}
	req := s.Request
	switch s.Do {
	case ActionTap:
		parts = append(parts, req.Tag)
		if req.TagType != "" && req.TagType != "ISO14443" {
			parts = append(parts, "--type", req.TagType)
		}
	case ActionFault:
		parts = append(parts, req.Fault.Kind)
		if req.Fault.StopsCharging != nil {
			if *req.Fault.StopsCharging {
				parts = append(parts, "--stops-charging")
			} else {
				parts = append(parts, "--keeps-charging")
			}
		}
	case ActionFail:
		parts = append(parts, req.Fail)
	case ActionPlug:
		if req.EVPreset != "" {
			parts = append(parts, "--ev", req.EVPreset)
		}
	case ActionOffline:
		if req.For > 0 {
			parts = append(parts, "--for", req.For.String())
		}
	}
	if req.EVSE > 0 {
		parts = append(parts, "--evse", fmt.Sprint(req.EVSE))
	}
	if req.Connector > 0 {
		parts = append(parts, "-n", fmt.Sprint(req.Connector))
	}
	return strings.Join(parts, " ")
}

// RunStatus says how far a scenario run is, or how it ended.
type RunStatus string

const (
	RunActive   RunStatus = "running"
	RunFinished RunStatus = "finished"
	// RunStopped is a run with FailFast after its first failure.
	RunStopped   RunStatus = "stopped"
	RunCancelled RunStatus = "cancelled"
	// RunInterrupted is a run whose site shut down.
	RunInterrupted RunStatus = "interrupted"
)

// RunRequest asks a site to carry out the steps of a scenario.
type RunRequest struct {
	Scenario string `json:"scenario"`
	Steps    []Step `json:"steps"`
	// Base is the scenario time at which the run starts. A part of a
	// scenario starts at its first step.
	Base     time.Duration `json:"base"`
	Speed    float64       `json:"speed"`
	FailFast bool          `json:"failFast"`
}

// Run is one execution of a scenario by a site.
type Run struct {
	// ID is random, so that runs of different sites do not share one.
	ID       string    `json:"id"`
	Site     string    `json:"site"`
	Scenario string    `json:"scenario"`
	Status   RunStatus `json:"status"`
	Speed    float64   `json:"speed"`
	FailFast bool      `json:"failFast"`
	// Steps is how many steps the run has, and Done how many of them it has
	// carried out.
	Steps int `json:"steps"`
	Done  int `json:"done"`
	// Actions counts the results of those steps, and Failed the failures.
	Actions int `json:"actions"`
	Failed  int `json:"failed"`
	// Length is the scenario time from the start to the last step.
	Length  time.Duration `json:"length"`
	Started time.Time     `json:"startedAt"`
	Ended   *time.Time    `json:"endedAt,omitempty"`
}

// RunStep is a step that a run has carried out.
type RunStep struct {
	Number  int           `json:"number"`
	At      time.Duration `json:"at"`
	Do      string        `json:"do"`
	Charger string        `json:"charger"`
	// Text is the action with its options, and with the real time of an
	// outage when that is not the time the scenario gives.
	Text    string       `json:"text"`
	Results []ExecResult `json:"results"`
}

// RunUpdate is news of a run: a step that was carried out, or else the run
// itself. The first update is the run as it started, the last as it ended.
type RunUpdate struct {
	Run  *Run     `json:"run,omitempty"`
	Step *RunStep `json:"step,omitempty"`
}

// ErrNoRun is returned for a run ID that the site does not know.
var ErrNoRun = errors.New("no such scenario run")

// ErrRunsUnsupported is returned by a site whose process is of a version that
// could not run scenarios by itself. Runs came without a new ProtocolVersion,
// because all else still works with such a site.
var ErrRunsUnsupported = errors.New("it was started by an older version of plugyard, which cannot run scenarios by itself; stop it and start it again")

// Runs carries out scenarios for a site.
type Runs interface {
	Start(RunRequest) (Run, error)
	// List returns the active runs and the latest that ended, oldest first.
	List() []Run
	// Follow reports a run from its beginning until it has ended.
	Follow(ctx context.Context, id string, report func(RunUpdate) error) error
	// Cancel ends a run before its next step and returns how it ended. A run
	// that has ended stays as it is.
	Cancel(id string) (Run, error)
}

func (srv *Server) handleStartRun(w http.ResponseWriter, r *http.Request) {
	var req RunRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "the request is not valid JSON", http.StatusBadRequest)
		return
	}
	run, err := srv.runs.Start(req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	srv.broadcast()
	if r.URL.Query().Has("follow") {
		srv.follow(w, r, run.ID)
		return
	}
	writeJSON(w, run)
}

func (srv *Server) handleRuns(w http.ResponseWriter, _ *http.Request) { writeJSON(w, srv.runs.List()) }

func (srv *Server) handleFollowRun(w http.ResponseWriter, r *http.Request) {
	srv.follow(w, r, r.PathValue("id"))
}

func (srv *Server) handleCancelRun(w http.ResponseWriter, r *http.Request) {
	run, err := srv.runs.Cancel(r.PathValue("id"))
	if err != nil {
		http.Error(w, err.Error(), http.StatusGone)
		return
	}
	srv.broadcast()
	writeJSON(w, run)
}

// follow writes one JSON object per line and update. An observer that leaves
// or falls behind does not affect the run.
func (srv *Server) follow(w http.ResponseWriter, r *http.Request, id string) {
	encoder := json.NewEncoder(w)
	flusher, _ := w.(http.Flusher)
	err := srv.runs.Follow(r.Context(), id, func(update RunUpdate) error {
		w.Header().Set("Content-Type", "application/x-ndjson")
		if err := encoder.Encode(update); err != nil {
			return err
		}
		if flusher != nil {
			flusher.Flush()
		}
		return nil
	})
	if errors.Is(err, ErrNoRun) {
		http.Error(w, err.Error(), http.StatusGone)
	}
}

// StartRun starts a run and returns without waiting for it.
func (c *Client) StartRun(ctx context.Context, req RunRequest) (Run, error) {
	var run Run
	err := c.doRuns(ctx, http.MethodPost, "/v1/runs", req, &run)
	return run, err
}

// Runs returns the active runs of the site and the latest that ended.
func (c *Client) Runs(ctx context.Context) ([]Run, error) {
	var runs []Run
	err := c.doRuns(ctx, http.MethodGet, "/v1/runs", nil, &runs)
	return runs, err
}

// CancelRun ends a run and returns how it ended.
func (c *Client) CancelRun(ctx context.Context, id string) (Run, error) {
	var run Run
	err := c.doRuns(ctx, http.MethodPost, "/v1/runs/"+url.PathEscape(id)+"/cancel", struct{}{}, &run)
	return run, err
}

// StartAndFollowRun starts a run and reports it until it has ended.
// Cancelling ctx stops the reports and not the run.
func (c *Client) StartAndFollowRun(ctx context.Context, req RunRequest, report func(RunUpdate) error) error {
	return c.followRun(ctx, http.MethodPost, "/v1/runs?follow", req, report)
}

// FollowRun reports a run from its beginning until it has ended.
func (c *Client) FollowRun(ctx context.Context, id string, report func(RunUpdate) error) error {
	return c.followRun(ctx, http.MethodGet, "/v1/runs/"+url.PathEscape(id), nil, report)
}

func (c *Client) doRuns(ctx context.Context, method, path string, body, result any) error {
	response, err := c.requestRuns(ctx, method, path, body)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	return json.NewDecoder(response.Body).Decode(result)
}

func (c *Client) requestRuns(ctx context.Context, method, path string, body any) (*http.Response, error) {
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://plugyard"+path, reader)
	if err != nil {
		return nil, err
	}
	response, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	if response.StatusCode == http.StatusOK {
		return response, nil
	}
	defer response.Body.Close()
	text, _ := io.ReadAll(io.LimitReader(response.Body, 1024))
	switch response.StatusCode {
	case http.StatusGone:
		return nil, ErrNoRun
	case http.StatusNotFound:
		return nil, fmt.Errorf("site %q cannot be used: %w", c.Info.Site, ErrRunsUnsupported)
	}
	return nil, errors.New(strings.TrimSpace(string(text)))
}

func (c *Client) followRun(ctx context.Context, method, path string, body any, report func(RunUpdate) error) error {
	response, err := c.requestRuns(ctx, method, path, body)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	decoder := json.NewDecoder(bufio.NewReader(response.Body))
	for {
		var update RunUpdate
		if err := decoder.Decode(&update); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return fmt.Errorf("site %q stopped answering: %w", c.Info.Site, err)
		}
		if err := report(update); err != nil {
			return err
		}
		if update.Run != nil && update.Run.Status != RunActive {
			return nil
		}
	}
}
