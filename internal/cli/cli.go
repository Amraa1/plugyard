// Package cli defines the plugyard command line.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/Amraa1/plugyard/internal/desktop"
	"github.com/Amraa1/plugyard/internal/operations"
)

// Exit codes, as defined in docs/SPEC.md.
const (
	ExitOK      = 0
	ExitFailure = 1 // runtime failure
	ExitUsage   = 2 // usage or validation error
)

// UsageError marks an error raised by a command as a usage or validation
// error, so that Run exits with ExitUsage instead of ExitFailure.
type UsageError struct{ Err error }

func (e *UsageError) Error() string { return e.Err.Error() }
func (e *UsageError) Unwrap() error { return e.Err }

// errFailed makes Run exit with ExitFailure without printing anything more.
// A command returns it after it has already reported what went wrong.
var errFailed = errors.New("failed")

// errTerminalClosed is why a command is asked to shut down when the window it
// runs in was closed, and not the command itself interrupted.
var errTerminalClosed = errors.New("the terminal was closed")

// Run executes plugyard with the given arguments (without the program name)
// and returns the process exit code. Ctrl+C or a termination signal asks the
// running command to shut down in an orderly way.
func Run(args []string, stdout, stderr io.Writer) int {
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(signals)
	go func() {
		select {
		case s := <-signals:
			// Windows has no SIGTERM: Go gives it when the console window is
			// closed. Elsewhere that is SIGHUP, which ends the process at once.
			if s == syscall.SIGTERM && runtime.GOOS == "windows" {
				cancel(errTerminalClosed)
				return
			}
			cancel(nil)
		case <-ctx.Done():
		}
	}()
	return RunContext(ctx, args, stdout, stderr)
}

// RunContext is Run with a caller-supplied context; cancelling it asks the
// running command to shut down.
func RunContext(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	// started becomes true once cobra has accepted the command, flags and
	// arguments. An error before that point is a usage error.
	started := false

	cleanAfterUpdate()

	root := newRoot()
	root.SetArgs(args)
	root.SetOut(stdout)
	root.SetErr(stderr)
	markStarted(root, &started)

	failed, err := root.ExecuteContextC(ctx)
	if err == nil {
		return ExitOK
	}

	if errors.Is(err, errFailed) {
		return ExitFailure
	}

	fmt.Fprintf(stderr, "plugyard: %v\n", err)

	var usage *UsageError
	var opErr *operations.Error
	if !started || errors.As(err, &usage) || (errors.As(err, &opErr) && opErr.Kind == operations.InvalidRequest) {
		// The help of the command that was refused, which is where its
		// flags and arguments are.
		fmt.Fprintf(stderr, "Run '%s --help' for usage.\n", failed.CommandPath())
		return ExitUsage
	}
	return ExitFailure
}

// unknownCommand is the error for a word that is not a command of cmd. It
// names the commands the word comes close to, since a misspelling is the
// usual cause.
func unknownCommand(cmd *cobra.Command, word string) error {
	msg := fmt.Sprintf("unknown command %q for %q", word, cmd.CommandPath())
	if cmd.SuggestionsMinimumDistance <= 0 {
		cmd.SuggestionsMinimumDistance = 2
	}
	if near := cmd.SuggestionsFor(word); len(near) > 0 {
		for i, name := range near {
			near[i] = strconv.Quote(name)
		}
		msg += "; did you mean " + strings.Join(near, " or ") + "?"
	}
	return &UsageError{Err: errors.New(msg)}
}

// markStarted wraps the run function of cmd and of every command below it so
// that *started is set once cobra has finished its own checks.
func markStarted(cmd *cobra.Command, started *bool) {
	if run := cmd.RunE; run != nil {
		cmd.RunE = func(c *cobra.Command, args []string) error {
			*started = true
			return run(c, args)
		}
	}
	for _, sub := range cmd.Commands() {
		markStarted(sub, started)
	}
}

const aliasPathsAnnotation = "aliasPaths"

func newRoot() *cobra.Command {
	root := &cobra.Command{
		Use:   "plugyard",
		Short: "Simulate EV chargers for testing a CSMS",
		Long: "Plugyard simulates EV chargers so you can develop and test a CSMS without hardware.\n\n" +
			"Use it in your browser with the Web UI, or in your terminal with the commands\n" +
			"below. Both control the same chargers. Without a command it opens the Web UI.",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				return unknownCommand(cmd, args[0])
			}
			return nil
		},
		SilenceUsage:  true,
		SilenceErrors: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			switch {
			case desktop.Clicked():
				return openFromDesktop(cmd)
			case stdoutIsTerminal() && desktop.Available() && !inContainer():
				fmt.Fprintf(cmd.OutOrStdout(), "Run '%s --help' for the other commands.\n", cmd.Root().Name())
				ui, _, err := cmd.Root().Find([]string{"ui"})
				if err != nil {
					return err
				}
				ui.SetContext(cmd.Context())
				return ui.RunE(ui, nil)
			default:
				// A script or an agent asks what Plugyard can do.
				return cmd.Help()
			}
		},
	}
	root.CompletionOptions.DisableDefaultCmd = true
	// Opening Plugyard from Explorer opens the Web UI instead of a warning.
	cobra.MousetrapHelpText = ""

	root.AddCommand(newDesktop(), newExec(), newInfo(), newInit(), newInspect(), newLogs(), newPs(), newRun(), newScenario(), newSchema(), newSite(), newStats(), newUI(), newUninstall(), newUpdate(), newVersion(), newWait())
	root.AddCommand(newPowerCommands()...)
	root.AddCommand(newAgents(), newAPI(), newCharger(), newSiteLs("sites"))

	// Cobra's default section lists only aliases under the same parent.
	// Commands with aliases elsewhere can supply their full command paths.
	const cobraAliases = "{{if gt (len .Aliases) 0}}\n\nAliases:\n  {{.NameAndAliases}}{{end}}"
	root.SetUsageTemplate(strings.Replace(root.UsageTemplate(), cobraAliases,
		"{{with index .Annotations \""+aliasPathsAnnotation+"\"}}\n\nAliases:\n  {{.}}{{else}}"+cobraAliases+"{{end}}", 1))

	// The help of the root command ends with a line for AI agents, which
	// read the help before anything else.
	help := root.HelpFunc()
	root.SetHelpFunc(func(cmd *cobra.Command, args []string) {
		help(cmd, args)
		if cmd == root {
			fmt.Fprintln(cmd.OutOrStdout(), "\n"+agentsHint)
		}
	})
	return root
}
