package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/Amraa1/plugyard/internal/datadir"
	"github.com/Amraa1/plugyard/internal/operations"
	"github.com/Amraa1/plugyard/internal/selfupdate"
)

// newDesktopInstall is what the Windows installer runs from the program that
// it carries: it copies itself into a folder, over an earlier version if
// there is one.
func newDesktopInstall() *cobra.Command {
	var check, restart bool
	cmd := &cobra.Command{
		Use: "install FOLDER", Hidden: true, Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx, out := cmd.Context(), cmd.OutOrStdout()
			dataDir, err := datadir.Path()
			if err != nil {
				return err
			}
			live, err := findRunning(ctx, dataDir)
			if err != nil {
				return err
			}
			if check {
				if live.any() {
					fmt.Fprintf(out, "Running now: %s.%s\n", live.describe(), live.ending())
				}
				return nil
			}
			if live.any() && !restart {
				return fmt.Errorf("running now: %s. Stop them first, or install with --restart. Nothing was changed", live.describe())
			}

			folder, err := filepath.Abs(args[0])
			if err != nil {
				return err
			}
			source, err := executablePath()
			if err != nil {
				return err
			}
			program, err := os.ReadFile(source)
			if err != nil {
				return err
			}
			if err := os.MkdirAll(folder, 0o755); err != nil {
				return err
			}
			// The full name, as executablePath gives it. The launcher and the PATH
			// entry are found by it later.
			if folder, err = filepath.EvalSymlinks(folder); err != nil {
				return err
			}
			exe := filepath.Join(folder, "plugyard"+filepath.Ext(source))
			if err := live.stop(ctx, dataDir, out); err != nil {
				return fmt.Errorf("%w. Nothing was changed", err)
			}
			if _, err = os.Stat(exe); errors.Is(err, fs.ErrNotExist) {
				err = os.WriteFile(exe, program, 0o755)
			} else if err == nil {
				err = selfupdate.Replace(exe, program)
			}
			// What was stopped comes back on the program that is there now,
			// which is the earlier one after a failure.
			operations.Executable = func() (string, error) { return exe, nil }
			failed := live.start(cmd, dataDir, out)
			for _, f := range failed {
				fmt.Fprintf(cmd.ErrOrStderr(), "plugyard: %s\n", f)
			}
			if err != nil {
				return fmt.Errorf("cannot install into %s: %w", folder, err)
			}
			if err := newLauncher(exe).Add(); err != nil {
				return fmt.Errorf("the program is installed, but not the launcher: %w", err)
			}
			if err := addToUserPath(folder); err != nil {
				return fmt.Errorf("the program is installed, but not on your PATH: %w", err)
			}
			fmt.Fprintf(out, "Installed plugyard %s in %s\n", currentVersion(), folder)
			if len(failed) > 0 {
				return errFailed
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&check, "check", false, "only name what is running")
	cmd.Flags().BoolVar(&restart, "restart", false, "stop what is running and start it again on this version")
	return cmd
}
