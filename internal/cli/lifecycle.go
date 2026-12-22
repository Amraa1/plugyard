package cli

import (
	"context"
	"fmt"
	"sort"

	"github.com/spf13/cobra"

	"github.com/Amraa1/plugyard/internal/control"
	"github.com/Amraa1/plugyard/internal/operations"
	"github.com/Amraa1/plugyard/internal/store"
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

// powerOn resolves every selector before acting. It returns one result per
// charger, sorted by charge point ID, and the sites started in the background.
func powerOn(ctx context.Context, w *operations.Session, op string, args []string, force bool) ([]control.ExecResult, []control.Info, error) {
	var targets []operations.Target
	type chargerKey struct{ site, id string }
	seen := map[chargerKey]bool{}
	for _, arg := range args {
		matches, err := w.Match(arg, nil)
		if err != nil {
			return nil, nil, err
		}
		if len(matches) == 0 {
			return nil, nil, fmt.Errorf("no charger matches %q", arg)
		}
		for _, match := range matches {
			key := chargerKey{match.State.Site, match.State.ChargePointID}
			if !seen[key] {
				seen[key] = true
				targets = append(targets, match)
			}
		}
	}

	// Group the chargers by site: a running site is asked to act, and a
	// site with no process is acted on through its saved state.
	type group struct {
		client *control.Client
		ids    []string
	}
	groups := map[string]*group{}
	var order []string
	for _, t := range targets {
		g := groups[t.State.Site]
		if g == nil {
			g = &group{client: t.Client}
			groups[t.State.Site] = g
			order = append(order, t.State.Site)
		}
		g.ids = append(g.ids, t.State.ChargePointID)
	}

	var results []control.ExecResult
	var started []control.Info
	failAll := func(ids []string, reason string) {
		for _, id := range ids {
			results = append(results, control.ExecResult{ChargePointID: id, Message: reason})
		}
	}
	okAll := func(ids []string, message string) {
		for _, id := range ids {
			results = append(results, control.ExecResult{ChargePointID: id, OK: true, Message: message})
		}
	}

	for _, name := range order {
		g := groups[name]
		if g.client != nil {
			got, err := g.client.Power(ctx, control.PowerRequest{ChargePointIDs: g.ids, Op: op, Force: force})
			if err != nil {
				failAll(g.ids, fmt.Sprintf("site %q did not answer: %v", name, err))
				continue
			}
			results = append(results, got...)
			continue
		}

		switch op {
		case control.OpStop:
			okAll(g.ids, "already stopped")
		case control.OpKill:
			failAll(g.ids, "the charger is not running")
		case control.OpStart, control.OpRestart:
			st, err := store.OpenExisting(w.Dir, name)
			if err == nil {
				err = st.SetPower(g.ids)
				st.Close()
			}
			var info control.Info
			if err == nil {
				info, err = operations.StartBackground(ctx, w.Dir, name)
			}
			if err != nil {
				failAll(g.ids, err.Error())
				continue
			}
			started = append(started, info)
			okAll(g.ids, "started")
		case control.OpRemove:
			st, err := store.OpenExisting(w.Dir, name)
			if err == nil {
				err = st.Apply(store.Change{Remove: g.ids})
			}
			if err != nil {
				if st != nil {
					st.Close()
				}
				failAll(g.ids, err.Error())
				continue
			}
			left, _ := st.Chargers()
			st.Close()
			if len(left) == 0 {
				_ = store.Delete(w.Dir, name)
			}
			okAll(g.ids, "removed")
		}
	}
	sort.SliceStable(results, func(i, j int) bool { return results[i].ChargePointID < results[j].ChargePointID })
	return results, started, nil
}
