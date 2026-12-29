package cli

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"time"

	"github.com/spf13/cobra"

	"github.com/Amraa1/plugyard/internal/control"
	"github.com/Amraa1/plugyard/internal/operations"
)

// cancelTimeout bounds how long an interrupted command waits for its run to
// end.
const cancelTimeout = 10 * time.Second

// stepResult is one line of what a scenario did, as --format json prints it.
type stepResult struct {
	Step int    `json:"step"`
	At   string `json:"at"`
	Do   string `json:"do"`
	control.ExecResult
}

// runLine is a scenario run as --format json prints it.
type runLine struct {
	control.Run
	Length string `json:"length"`
}

func newRunLine(run control.Run) runLine { return runLine{run, run.Length.String()} }

// runPrinter prints what a scenario run does, as it happens.
type runPrinter struct {
	out  io.Writer
	text bool
	// interrupted says that the user of this command ended the run.
	interrupted bool
	// run is the latest that is known of the run as a whole.
	run control.Run
}

func newRunPrinter(out io.Writer, format string) *runPrinter {
	return &runPrinter{out: out, text: format != formatJSON}
}

func (p *runPrinter) print(update control.RunUpdate) error {
	if update.Step != nil {
		return p.step(*update.Step)
	}
	first := p.run.ID == ""
	p.run = *update.Run
	switch {
	case !p.text:
	case first:
		line := fmt.Sprintf("Running scenario %s against site %s: %s over %s", p.run.Scenario, p.run.Site, countSteps(p.run.Steps), p.run.Length)
		if p.run.Speed != 1 && p.run.Length > 0 {
			real := time.Duration(float64(p.run.Length) / p.run.Speed).Round(time.Millisecond)
			line += fmt.Sprintf(" (%s at speed %s)", real, strconv.FormatFloat(p.run.Speed, 'f', -1, 64))
		}
		fmt.Fprintln(p.out, line)
	default:
		fmt.Fprintf(p.out, "\n%s\n", p.ending())
	}
	return nil
}

func (p *runPrinter) step(step control.RunStep) error {
	if !p.text {
		lines := make([]stepResult, 0, len(step.Results))
		for _, r := range step.Results {
			lines = append(lines, stepResult{Step: step.Number, At: step.At.String(), Do: step.Do, ExecResult: r})
		}
		return writeJSONLines(p.out, lines)
	}
	failed := 0
	for _, r := range step.Results {
		if !r.OK {
			failed++
		}
	}
	fmt.Fprintf(p.out, "\n%s step %d: %s on %s\n", newPalette(p.out).bold("["+step.At.String()+"]"), step.Number, step.Text, step.Charger)
	writeExecResults(p.out, step.Results, failed)
	return nil
}

// ending says how the run ended.
func (p *runPrinter) ending() string {
	run, colors := p.run, newPalette(p.out)
	scenario := "Scenario " + run.Scenario
	switch {
	case run.Status == control.RunCancelled && p.interrupted:
		return fmt.Sprintf("%s was interrupted after %s; the site keeps running", scenario, countSteps(run.Done))
	case run.Status == control.RunCancelled:
		return fmt.Sprintf("%s was cancelled after %s; the site keeps running", scenario, countSteps(run.Done))
	case run.Status == control.RunInterrupted:
		return fmt.Sprintf("%s was interrupted after %s, because site %s stopped", scenario, countSteps(run.Done), run.Site)
	case run.Status == control.RunStopped:
		return fmt.Sprintf("%s stopped at the first failure, after %s of %d", scenario, countSteps(run.Done), run.Steps)
	case run.Failed > 0:
		return fmt.Sprintf("%s finished: %s, %s", scenario, countSteps(run.Done), colors.red(fmt.Sprintf("%d of %d actions failed", run.Failed, run.Actions)))
	}
	return fmt.Sprintf("%s finished: %s, %s", scenario, countSteps(run.Done), colors.green(countSucceeded(run.Actions)))
}

// result turns how the run ended into the result of the command.
func (p *runPrinter) result() error {
	if p.run.Status != control.RunFinished || p.run.Failed > 0 {
		return errFailed
	}
	return nil
}

// followOwnRun prints a run that this command starts, until it has ended.
// Interrupting the command cancels the run. Closing its terminal does not.
func followOwnRun(ctx context.Context, w *operations.Session, p *runPrinter, follow func(context.Context, func(control.RunUpdate) error) error) error {
	// The end of a cancelled run is still to be shown, so following it does
	// not stop with ctx.
	following, leave := context.WithCancel(context.WithoutCancel(ctx))
	defer leave()
	id, interrupted := make(chan string, 1), make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		if context.Cause(ctx) == errTerminalClosed {
			leave()
			return
		}
		close(interrupted)
		limited, cancel := context.WithTimeout(following, cancelTimeout)
		defer cancel()
		select {
		case run := <-id:
			if _, err := w.CancelRun(limited, run); err == nil {
				return
			}
			// A run that had just ended is still being shown.
			<-limited.Done()
		case <-limited.Done():
		}
		leave()
	})
	defer stop()

	err := follow(following, func(update control.RunUpdate) error {
		if update.Run != nil {
			if p.run.ID == "" {
				id <- update.Run.ID
			}
			select {
			case <-interrupted:
				p.interrupted = true
			default:
			}
		}
		return p.print(update)
	})
	switch {
	case err == nil:
		return p.result()
	case following.Err() != nil && context.Cause(ctx) == errTerminalClosed:
		return errFailed
	case following.Err() != nil:
		return fmt.Errorf("the run was asked to stop, but its site did not confirm it; check with \"plugyard scenario ps\"")
	}
	return err
}

func newScenarioPs() *cobra.Command {
	var (
		all      bool
		siteName string
		format   string
	)
	cmd := &cobra.Command{
		Use:   "ps",
		Short: "List scenario runs",
		Long: "List the scenario runs that are active, whichever terminal or interface\n" +
			"started them. With -a, include the last 20 that ended in each site. A site\n" +
			"forgets its runs when it stops.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := checkFormat(format); err != nil {
				return err
			}
			w, err := operations.Open(cmd.Context(), siteName)
			if err != nil {
				return err
			}
			defer w.Close()
			runs, err := w.Runs(cmd.Context())
			if err != nil {
				return err
			}
			listed := make([]runLine, 0, len(runs))
			for _, run := range runs {
				if all || run.Status == control.RunActive {
					listed = append(listed, newRunLine(run))
				}
			}
			if format == formatJSON {
				return writeJSONLines(cmd.OutOrStdout(), listed)
			}
			writeRunTable(cmd.OutOrStdout(), listed)
			return nil
		},
	}
	cmd.Flags().BoolVarP(&all, "all", "a", false, "include runs that have ended")
	cmd.Flags().StringVarP(&siteName, "site", "s", "", "only show runs of this site")
	addFormatFlag(cmd, &format)
	return cmd
}

func writeRunTable(out io.Writer, runs []runLine) {
	p := newPalette(out)
	rows := [][]cell{{
		plain("RUN ID"), plain("SCENARIO"), plain("SITE"), plain("STATUS"), plain("STEPS"), plain("FAILED ACTIONS"), plain("STARTED"),
	}}
	for _, run := range runs {
		failed := cell{plain: strconv.Itoa(run.Failed), rendered: strconv.Itoa(run.Failed)}
		if run.Failed > 0 {
			failed.rendered = p.red(failed.plain)
		}
		rows = append(rows, []cell{
			plain(run.ID), plain(run.Scenario), plain(run.Site), plain(string(run.Status)),
			plain(fmt.Sprintf("%d/%d", run.Done, run.Steps)), failed,
			plain(run.Started.Local().Format(time.DateTime)),
		})
	}
	writeTable(out, rows)
}

func newScenarioAttach() *cobra.Command {
	var format string
	cmd := &cobra.Command{
		Use:   "attach <run>",
		Short: "Follow a scenario run",
		Long: "Print what a scenario run has done so far, and follow it until it ends. The\n" +
			"output and exit code are those of \"plugyard scenario run\".\n\n" +
			"Ctrl+C stops following the run and does not end it. Use \"plugyard scenario\n" +
			"cancel\" for that.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := checkFormat(format); err != nil {
				return err
			}
			ctx := cmd.Context()
			w, err := operations.Open(ctx, "")
			if err != nil {
				return err
			}
			defer w.Close()
			p := newRunPrinter(cmd.OutOrStdout(), format)
			if err := w.FollowRun(ctx, args[0], p.print); err != nil {
				if ctx.Err() == nil {
					return err
				}
				if p.text {
					fmt.Fprintf(p.out, "\nStopped following run %s; it continues\n", args[0])
				}
				return nil
			}
			return p.result()
		},
	}
	addFormatFlag(cmd, &format)
	return cmd
}

func newScenarioCancel() *cobra.Command {
	return &cobra.Command{
		Use:   "cancel <run>",
		Short: "End a scenario run before its next step",
		Long: "End a scenario run before its next step. What its steps have already done\n" +
			"is not undone, and the site keeps running.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			w, err := operations.Open(cmd.Context(), "")
			if err != nil {
				return err
			}
			defer w.Close()
			run, err := w.CancelRun(cmd.Context(), args[0])
			if err != nil {
				return err
			}
			if run.Status != control.RunCancelled {
				return fmt.Errorf("run %s had already ended: %s", run.ID, run.Status)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Scenario %s was cancelled after %s of %d; the site keeps running\n", run.Scenario, countSteps(run.Done), run.Steps)
			return nil
		},
	}
}
