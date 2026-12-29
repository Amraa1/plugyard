package cli

import (
	"context"

	"github.com/spf13/cobra"

	"github.com/Amraa1/plugyard/internal/control"
	"github.com/Amraa1/plugyard/internal/operations"
)

// newPowerCommands returns start, stop, restart, kill and rm: the commands
// that power chargers on and off, or remove them.
func newPowerCommands() []*cobra.Command {
	specs := []struct {
		op, use, short, long string
	}{
		{control.OpStart, "start <charger>...", "Power on stopped chargers",
			"Power on chargers by charge point ID, name, or pattern such as 'FAST-*'.\n" +
				"The charger comes back as it was saved, or in the state its site file\n" +
				"declares for it: it boots, reports its connectors, and sends anything it\n" +
				"still owed the CSMS. When its site is not running, the site is started in\n" +
				"the background with only the named chargers on."},
		{control.OpStop, "stop <charger>...", "Shut chargers down in an orderly way",
			"Shut down the selected chargers in an orderly way. Transactions end,\n" +
				"connections close, and saved state is kept for \"plugyard start\".\n" +
				"Stopping the last running charger of a site ends the site's process."},
		{control.OpRestart, "restart <charger>...", "Stop chargers and start them again",
			"Stop the selected chargers and power them back on. Transactions end,\n" +
				"then each charger boots and reports its connectors again.\n" +
				"A charger whose site file declares a state comes back in that state, which\n" +
				"undoes what was changed by hand since. The CSMS sees a new BootNotification;\n" +
				"for a reboot the charger does by itself, use \"plugyard exec <charger> reboot\"."},
		{control.OpKill, "kill <charger>...", "Cut the power of chargers",
			"Cut the power of the selected chargers. Their connections drop with no\n" +
				"message, as in a real power cut. State is kept.\n" +
				"On the next start the charger boots and reports any transaction that was\n" +
				"running with StopTransaction, reason PowerLoss, and the last meter reading\n" +
				"it saved."},
		{control.OpRemove, "rm <charger>...", "Wipe the saved state of chargers",
			"Remove the selected chargers and their saved state. Use -f to stop any\n" +
				"running targets before removing them. The next \"plugyard site up\"\n" +
				"recreates any charger still declared in the site file."},
	}

	var cmds []*cobra.Command
	for _, spec := range specs {
		var (
			siteName string
			format   string
			force    bool
		)
		cmd := &cobra.Command{
			Use:   spec.use,
			Short: spec.short,
			Long:  spec.long,
			Args:  cobra.MinimumNArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error {
				return runPower(cmd, spec.op, args, siteName, format, force)
			},
		}
		cmd.Flags().StringVarP(&siteName, "site", "s", "", "only act on chargers of this site")
		addFormatFlag(cmd, &format)
		if spec.op == control.OpRemove {
			cmd.Flags().BoolVarP(&force, "force", "f", false, "stop a running charger first")
		}
		cmds = append(cmds, cmd)
	}
	return cmds
}

func runPower(cmd *cobra.Command, op string, args []string, siteName, format string, force bool) error {
	if err := checkFormat(format); err != nil {
		return err
	}
	for _, arg := range args {
		if err := operations.CheckPattern(arg); err != nil {
			return err
		}
	}
	ctx := cmd.Context()
	w, err := operations.Open(ctx, siteName)
	if err != nil {
		return err
	}
	defer w.Close()

	results, started, err := powerOn(ctx, w, op, args, force)
	if err != nil {
		return err
	}

	failed := 0
	for _, r := range results {
		if !r.OK {
			failed++
		}
	}
	out := cmd.OutOrStdout()
	if format == formatJSON {
		if err := writeJSONLines(out, results); err != nil {
			return err
		}
	} else {
		writeExecResults(out, results, failed)
		for _, info := range started {
			reportBackground(out, w.Dir, info)
		}
	}
	if failed > 0 {
		return errFailed
	}
	return nil
}

// Keep the public CLI, API and scenario result shape unchanged.
func replies(results []operations.Result) []control.ExecResult {
	var out []control.ExecResult
	for _, r := range results {
		out = append(out, r.Reply)
	}
	return out
}
func powerOn(ctx context.Context, w *operations.Session, op string, args []string, force bool) ([]control.ExecResult, []control.Info, error) {
	results, started, err := w.Power(ctx, operations.Selection{Patterns: args}, op, force)
	return replies(results), started, err
}
