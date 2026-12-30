// Package runner carries out the scenario runs of a site, inside the site's
// own process, so that a run does not depend on the interface that started it
// (see docs/adr/0021).
package runner

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"strconv"
	"sync"
	"time"

	"github.com/Amraa1/plugyard/internal/control"
	"github.com/Amraa1/plugyard/internal/operations"
)

const (
	// keep is how many ended runs a site remembers.
	keep = 20
	// grace is how long a step that is under way may still take once its run
	// is cancelled. Its actions have been sent, so their results matter.
	grace = 5 * time.Second
)

// Runner holds the runs of one site. It implements control.Runs.
type Runner struct {
	ctx  context.Context
	stop context.CancelFunc
	site string
	// hold keeps the site up until release is called.
	hold func() (release func(), err error)
	wg   sync.WaitGroup

	mu     sync.Mutex
	closed bool
	runs   []*run
}

type run struct {
	req control.RunRequest
	// cancelled is closed by the first cancellation, and done when the run
	// has ended.
	cancelled chan struct{}
	done      chan struct{}

	mu    sync.Mutex
	state control.Run
	steps []control.RunStep
	// news is closed, and replaced, whenever state or steps change.
	news chan struct{}
}

// New returns a runner for the named site. Its runs are interrupted when ctx
// is done. hold keeps the site up while a run may still power a charger on.
func New(ctx context.Context, site string, hold func() (release func(), err error)) *Runner {
	ctx, stop := context.WithCancel(ctx)
	return &Runner{ctx: ctx, stop: stop, site: site, hold: hold}
}

// Close interrupts the active runs and waits until they have ended.
func (r *Runner) Close() {
	r.mu.Lock()
	r.closed = true
	r.mu.Unlock()
	r.stop()
	r.wg.Wait()
}

// Start starts a run and returns without waiting for its first step.
func (r *Runner) Start(req control.RunRequest) (control.Run, error) {
	switch {
	case len(req.Steps) == 0:
		return control.Run{}, errors.New("a scenario run needs at least one step")
	case !(req.Speed > 0) || math.IsInf(req.Speed, 0):
		return control.Run{}, errors.New("the speed of a scenario run must be above 0")
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return control.Run{}, errors.New("the site is shutting down")
	}
	release, err := r.hold()
	if err != nil {
		return control.Run{}, err
	}
	n := &run{
		req:       req,
		cancelled: make(chan struct{}),
		done:      make(chan struct{}),
		news:      make(chan struct{}),
		state: control.Run{
			ID: r.newID(), Site: r.site, Scenario: req.Scenario, Status: control.RunActive,
			Speed: req.Speed, FailFast: req.FailFast, Steps: len(req.Steps),
			Length: req.Steps[len(req.Steps)-1].At - req.Base, Started: time.Now(),
		},
	}
	r.runs = append(r.runs, n)
	r.wg.Add(1)
	go func() {
		defer r.wg.Done()
		// The site may go once the run has ended, so release comes last.
		defer release()
		n.end(n.carryOut(r.ctx, r.site))
		r.forget()
	}()
	return n.snapshot(), nil
}

// newID returns an ID that no run of the site has. The caller holds r.mu.
func (r *Runner) newID() string {
	for {
		var b [4]byte
		_, _ = rand.Read(b[:])
		id := hex.EncodeToString(b[:])
		if r.find(id) == nil {
			return id
		}
	}
}

// find returns the run with an ID, or nil. The caller holds r.mu.
func (r *Runner) find(id string) *run {
	for _, n := range r.runs {
		if n.state.ID == id {
			return n
		}
	}
	return nil
}

func (r *Runner) lookup(id string) (*run, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if n := r.find(id); n != nil {
		return n, nil
	}
	return nil, control.ErrNoRun
}

// forget drops the oldest ended runs beyond those that are kept.
func (r *Runner) forget() {
	r.mu.Lock()
	defer r.mu.Unlock()
	ended := 0
	for i := len(r.runs) - 1; i >= 0; i-- {
		if r.runs[i].snapshot().Status == control.RunActive {
			continue
		}
		if ended++; ended > keep {
			r.runs = append(r.runs[:i], r.runs[i+1:]...)
		}
	}
}

// List returns the active runs and the latest that ended, oldest first.
func (r *Runner) List() []control.Run {
	r.mu.Lock()
	defer r.mu.Unlock()
	list := make([]control.Run, len(r.runs))
	for i, n := range r.runs {
		list[i] = n.snapshot()
	}
	return list
}

// Cancel ends a run before its next step and returns how it ended. A run
// that has ended stays as it is.
func (r *Runner) Cancel(id string) (control.Run, error) {
	n, err := r.lookup(id)
	if err != nil {
		return control.Run{}, err
	}
	n.mu.Lock()
	select {
	case <-n.cancelled:
	default:
		close(n.cancelled)
	}
	n.mu.Unlock()
	<-n.done
	return n.snapshot(), nil
}

// Follow reports a run from its beginning until it has ended: first the run
// as it started, then each step, then the run as it ended.
func (r *Runner) Follow(ctx context.Context, id string, report func(control.RunUpdate) error) error {
	n, err := r.lookup(id)
	if err != nil {
		return err
	}
	begun := n.snapshot()
	begun.Status, begun.Ended = control.RunActive, nil
	begun.Done, begun.Actions, begun.Failed = 0, 0, 0
	if err := report(control.RunUpdate{Run: &begun}); err != nil {
		return err
	}
	for reported := 0; ; {
		n.mu.Lock()
		steps, state, news := n.steps[reported:], n.state, n.news
		n.mu.Unlock()
		for i := range steps {
			if err := report(control.RunUpdate{Step: &steps[i]}); err != nil {
				return err
			}
		}
		reported += len(steps)
		if state.Status != control.RunActive {
			return report(control.RunUpdate{Run: &state})
		}
		select {
		case <-news:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (n *run) snapshot() control.Run {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.state
}

// changed tells the followers that there is news. The caller holds n.mu.
func (n *run) changed() {
	close(n.news)
	n.news = make(chan struct{})
}

func (n *run) end(status control.RunStatus) {
	n.mu.Lock()
	defer n.mu.Unlock()
	now := time.Now()
	n.state.Status, n.state.Ended = status, &now
	n.changed()
	close(n.done)
}

// carryOut runs the steps in turn and returns how the run ended.
func (n *run) carryOut(ctx context.Context, site string) control.RunStatus {
	// A step that is under way gets some time to finish after a cancellation.
	stepCtx, abort := context.WithCancel(ctx)
	defer abort()
	go func() {
		select {
		case <-n.cancelled:
		case <-stepCtx.Done():
			return
		}
		select {
		case <-time.After(grace):
			abort()
		case <-stepCtx.Done():
		}
	}()

	started := n.state.Started
	for _, step := range n.req.Steps {
		wait := time.Duration(float64(step.At-n.req.Base)/n.req.Speed) - time.Since(started)
		timer := time.NewTimer(max(wait, 0))
		select {
		case <-timer.C:
		case <-n.cancelled:
		case <-ctx.Done():
		}
		timer.Stop()
		// Both may be ready at once, and then the step must not run.
		select {
		case <-ctx.Done():
			return control.RunInterrupted
		case <-n.cancelled:
			return control.RunCancelled
		default:
		}

		// The time an offline step stays away is scenario time, as the step's
		// own time is (ADR 0008). The charger is told the real time.
		text := step.Describe()
		if step.Do == control.ActionOffline && step.Request.For > 0 && n.req.Speed != 1 {
			step.Request.For = realTime(step.Request.For, n.req.Speed)
			text += fmt.Sprintf(" (%s at speed %s)", step.Request.For, strconv.FormatFloat(n.req.Speed, 'f', -1, 64))
		}
		if failed := n.record(step, text, carryOutStep(stepCtx, site, step)); failed && n.req.FailFast && step.Number != n.req.Steps[len(n.req.Steps)-1].Number {
			return control.RunStopped
		}
	}
	return control.RunFinished
}

// record adds the results of a step and reports whether any was a failure.
func (n *run) record(step control.Step, text string, results []control.ExecResult) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	failed := 0
	for _, r := range results {
		if !r.OK {
			failed++
		}
	}
	n.state.Done++
	n.state.Actions += len(results)
	n.state.Failed += failed
	n.steps = append(n.steps, control.RunStep{
		Number: step.Number, At: step.At, Do: step.Do, Charger: step.Charger, Text: text, Results: results,
	})
	n.changed()
	return failed > 0
}

// carryOutStep carries out one step and returns one result per charger. A
// step that could act on no charger gives a single failed result that names
// none.
func carryOutStep(ctx context.Context, site string, step control.Step) []control.ExecResult {
	fail := func(err error) []control.ExecResult {
		return []control.ExecResult{{Message: err.Error()}}
	}
	// The site is looked at afresh for every step: earlier steps may have
	// stopped or started chargers. Going through the site's own control
	// channel makes a step do exactly what the command does.
	w, err := operations.Open(ctx, site)
	if err != nil {
		return fail(err)
	}
	defer w.Close()

	selection := operations.Selection{Patterns: []string{step.Charger}}
	var results []operations.Result
	if step.Power() {
		results, _, err = w.Power(ctx, selection, step.Do, false)
	} else {
		results, err = w.Exec(ctx, selection, step.Request)
	}
	if err != nil {
		return fail(err)
	}
	replies := make([]control.ExecResult, len(results))
	for i, r := range results {
		replies[i] = r.Reply
	}
	return replies
}

// realTime returns the real time that a length of scenario time takes at a
// speed, rounded to the millisecond when it is that long. It is never zero,
// which an offline action would read as staying away until brought back.
func realTime(d time.Duration, speed float64) time.Duration {
	d = time.Duration(float64(d) / speed)
	if d >= time.Millisecond {
		return d.Round(time.Millisecond)
	}
	return max(d, 1)
}
