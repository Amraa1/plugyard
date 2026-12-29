package cli

import (
	"fmt"
	"os/exec"
	"runtime"

	"github.com/Amraa1/plugyard/internal/datadir"
	"github.com/Amraa1/plugyard/internal/preferences"
	"github.com/Amraa1/plugyard/internal/uilifecycle"
	"github.com/spf13/cobra"
)

func newUI() *cobra.Command {
	return newUIWithOpener((*exec.Cmd).Run)
}

func newUIWithOpener(open func(*exec.Cmd) error) *cobra.Command {
	var port int
	var noOpen, background bool
	cmd := &cobra.Command{
		Use:   "ui",
		Short: "Open the local Web UI in your browser",
		Long: "Start a foreground Web UI for this data directory, or reopen the running UI.\n" +
			"Closing the tab leaves the server running. Press Ctrl+C or run 'plugyard ui stop'\n" +
			"to stop just the UI. Sites and the API run independently.\n\n" +
			"--background returns at once and leaves the UI running, with a tray icon on\n" +
			"Windows and Linux.",
		Example: "  plugyard ui\n  plugyard ui --no-open --port 8080\n  plugyard ui --background\n  plugyard ui status\n  plugyard ui stop",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if cmd.Flags().Changed("port") && (port < 1 || port > 65535) {
				return &UsageError{Err: fmt.Errorf("--port must be between 1 and 65535")}
			}
			dir, err := datadir.Path()
			if err != nil {
				return err
			}
			if background {
				return openBackground(cmd, dir, port, noOpen, open)
			}
			launch, err := uilifecycle.Open(cmd.Context(), dir, port, newBrowser)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if launch.Done == nil {
				fmt.Fprintf(out, "Web UI: %s (already running)\n", launch.URL)
			} else {
				fmt.Fprintf(out, "Web UI: %s (Ctrl+C to stop)\n", launch.URL)
			}
			if noOpen {
				fmt.Fprintf(out, "Open manually: %s\n", launch.File)
			} else {
				opened := make(chan error, 1)
				go func() { opened <- open(browserCommand(launch.File)) }()
				select {
				case err := <-launch.Done:
					return err
				case err := <-opened:
					if err != nil {
						fmt.Fprintf(cmd.ErrOrStderr(), "Could not open the browser (%v). Open %s manually.\n", err, launch.File)
					}
				}
			}
			if launch.Done != nil {
				return <-launch.Done
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&noOpen, "no-open", false, "print the address without opening a browser")
	cmd.Flags().IntVar(&port, "port", 0, fmt.Sprintf("require this port (otherwise start from the port saved in Preferences, or %d, and use the next one available)", preferences.DefaultPort))
	cmd.Flags().BoolVar(&background, "background", false, "keep the Web UI running without a terminal")
	cmd.AddCommand(newUIServe(), uiControl("status", "Report whether the Web UI is running"), uiControl("stop", "Stop the Web UI without stopping sites or the API"))
	return cmd
}

func uiControl(action, short string) *cobra.Command {
	return &cobra.Command{
		Use: action, Short: short, Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			dir, err := datadir.Path()
			if err != nil {
				return err
			}
			call := uilifecycle.Status
			if action == "stop" {
				call = uilifecycle.Stop
			}
			url, err := call(cmd.Context(), dir)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			switch {
			case url == "":
				fmt.Fprintln(out, "Web UI is not running")
			case action == "stop":
				fmt.Fprintf(out, "Stopped the Web UI at %s\n", url)
			default:
				fmt.Fprintf(out, "Web UI is running at %s\n", url)
			}
			return nil
		},
	}
}

func browserCommand(url string) *exec.Cmd {
	switch runtime.GOOS {
	case "windows":
		return exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", url)
	case "darwin":
		return exec.Command("open", url)
	default:
		return exec.Command("xdg-open", url)
	}
}
