package cli

import (
	"fmt"
	"net"
	"net/http"
	"os/exec"
	"runtime"
	"time"

	"github.com/Amraa1/plugyard/internal/webui"
	"github.com/spf13/cobra"
)

const uiAddress = "127.0.0.1:7455"

func newUI() *cobra.Command {
	return &cobra.Command{
		Use:   "ui",
		Short: "Open the local Web UI in your browser",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			listener, err := net.Listen("tcp4", uiAddress)
			if err != nil {
				return fmt.Errorf("cannot start Web UI on %s (check whether the port is in use): %w", uiAddress, err)
			}
			server := &http.Server{Handler: webui.Handler(), ReadHeaderTimeout: 5 * time.Second}
			done := make(chan error, 1)
			go func() { done <- server.Serve(listener) }()
			defer server.Close()

			url := "http://" + uiAddress + "/"
			fmt.Fprintf(cmd.OutOrStdout(), "Web UI: %s (Ctrl+C to stop)\n", url)
			opened := make(chan error, 1)
			go func() { opened <- browserCommand(url).Run() }()
			for {
				select {
				case err := <-opened:
					if err != nil {
						fmt.Fprintf(cmd.ErrOrStderr(), "Could not open the browser (%v). Open %s manually.\n", err, url)
					}
				case <-cmd.Context().Done():
					return nil
				case err := <-done:
					return err
				}
			}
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
