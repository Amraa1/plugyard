package cli

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/Amraa1/plugyard/internal/datadir"
	"github.com/Amraa1/plugyard/internal/desktop"
	"github.com/Amraa1/plugyard/internal/operations"
	"github.com/Amraa1/plugyard/internal/uilifecycle"
)

// openFromDesktop opens the Web UI for a user without a terminal. The window
// that Windows gave the program closes with it, so a problem waits there.
func openFromDesktop(cmd *cobra.Command) error {
	dir, err := datadir.Path()
	if err == nil {
		err = openBackground(cmd, dir, 0, false, (*exec.Cmd).Run)
	}
	if err != nil {
		fmt.Fprintf(cmd.ErrOrStderr(), "Plugyard could not open: %v\n\nPress Enter to close this window.", err)
		_, _ = bufio.NewReader(stdin).ReadString('\n')
		return errFailed
	}
	return nil
}

// openBackground reuses the running Web UI, or starts one that outlives this
// command, and opens it in the browser.
func openBackground(cmd *cobra.Command, dir string, port int, noOpen bool, open func(*exec.Cmd) error) error {
	ctx := cmd.Context()
	launch, err := uilifecycle.Reopen(ctx, dir, port, "")
	if err != nil {
		return err
	}
	if launch.URL == "" {
		if launch, err = startUIBackground(ctx, dir, port); err != nil {
			return err
		}
	}
	out := cmd.OutOrStdout()
	fmt.Fprintf(out, "Web UI: %s (running in the background; stop it with 'plugyard ui stop')\n", launch.URL)
	if noOpen {
		fmt.Fprintf(out, "Open manually: %s\n", launch.File)
		return nil
	}
	if err := open(browserCommand(launch.File)); err != nil {
		return fmt.Errorf("could not open the browser (%w). Open %s manually", err, launch.File)
	}
	return nil
}

// startUIBackground starts a copy of plugyard that serves the Web UI, and
// waits until it answers.
func startUIBackground(ctx context.Context, dir string, port int) (uilifecycle.Launch, error) {
	var none uilifecycle.Launch
	outPath, err := uilifecycle.OutputPath(dir)
	if err != nil {
		return none, err
	}
	outFile, err := os.OpenFile(outPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return none, err
	}
	defer outFile.Close()
	exe, err := operations.Executable()
	if err != nil {
		return none, err
	}
	args := []string{"ui", "serve"}
	if port != 0 {
		args = append(args, "--port", strconv.Itoa(port))
	}
	child := exec.Command(exe, args...)
	child.Stdout, child.Stderr = outFile, outFile
	child.Dir = filepath.Dir(outPath)
	operations.SetDetached(child)
	if err := child.Start(); err != nil {
		return none, fmt.Errorf("cannot start the background process: %w", err)
	}
	exited := make(chan error, 1)
	go func() { exited <- child.Wait() }()

	deadline := time.After(operations.DetachTimeout)
	for {
		if launch, err := uilifecycle.Reopen(ctx, dir, port, ""); err == nil && launch.URL != "" {
			return launch, nil
		}
		select {
		case <-exited:
			// Another start at the same moment may have won.
			if launch, err := uilifecycle.Reopen(ctx, dir, port, ""); err != nil || launch.URL != "" {
				return launch, err
			}
			return none, fmt.Errorf("the Web UI did not start:\n%s", strings.TrimSpace(operations.TailFrom(outPath, 0, 20)))
		case <-deadline:
			return none, fmt.Errorf("the Web UI did not answer within %s; see %s", operations.DetachTimeout, outPath)
		case <-ctx.Done():
			return none, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// newUIServe is the background copy itself.
func newUIServe() *cobra.Command {
	var port int
	cmd := &cobra.Command{
		Use: "serve", Hidden: true, Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			dir, err := datadir.Path()
			if err != nil {
				return err
			}
			launch, err := uilifecycle.Open(cmd.Context(), dir, port, newBrowser)
			if err != nil || launch.Done == nil {
				return err
			}
			ctx, cancel := context.WithCancel(context.WithoutCancel(cmd.Context()))
			var ended error
			go func() {
				defer cancel()
				ended = <-launch.Done
			}()
			desktop.Tray{
				Counts: func() string { return chargerCounts(ctx) },
				Open: func(page string) {
					launch, err := uilifecycle.Reopen(ctx, dir, 0, page)
					if err == nil && launch.URL != "" {
						err = browserCommand(launch.File).Run()
					}
					if err != nil {
						fmt.Fprintln(cmd.ErrOrStderr(), err)
					}
				},
				Quit: func() { _, _ = uilifecycle.Stop(ctx, dir) },
			}.Run(ctx)
			return ended
		},
	}
	cmd.Flags().IntVar(&port, "port", 0, "")
	return cmd
}

// chargerCounts sums up the chargers for the tray icon.
func chargerCounts(ctx context.Context) string {
	sites, err := operations.ReadInventory(ctx)
	if err != nil {
		return "Chargers unknown"
	}
	return describeCounts(sites)
}

func describeCounts(sites []operations.InventorySite) string {
	total, online, charging := 0, 0, 0
	for _, site := range sites {
		for _, charger := range site.Chargers {
			total++
			if charger.Connection == "online" {
				online++
			}
			for _, connector := range charger.Connectors {
				if connector.Transaction {
					charging++
					break
				}
			}
		}
	}
	if total == 0 {
		return "No chargers"
	}
	text := fmt.Sprintf("%s, %d online", countChargers(total), online)
	if charging > 0 {
		text += fmt.Sprintf(", %d charging", charging)
	}
	return text
}
