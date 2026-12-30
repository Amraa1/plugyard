package operations

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/Amraa1/plugyard/internal/control"
	"github.com/Amraa1/plugyard/internal/store"
)

// DetachTimeout is how long a command waits for a background copy of
// plugyard to report that its site is running.
const DetachTimeout = 30 * time.Second

// Executable is the program that background processes run. An installer sets
// it to the program that it installed.
var Executable = os.Executable

// StartBackground starts a background copy of plugyard that runs a site
// from its saved state, and waits until it answers.
func StartBackground(ctx context.Context, dir, siteName string) (control.Info, error) {
	var none control.Info
	if client, err := control.Probe(ctx, dir, siteName); err == nil {
		client.Close()
		return none, fmt.Errorf("site %q: %w", siteName, control.ErrAlreadyRunning)
	}

	// The background copy has no terminal. The log of its chargers goes to
	// the site's log files; what the process itself prints, which is only
	// what goes wrong with it, goes to a file of its own that starts empty
	// each time.
	logPath := store.OutputPath(dir, siteName)
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return none, err
	}
	defer logFile.Close()
	before := int64(0)

	exe, err := Executable()
	if err != nil {
		return none, err
	}
	child := exec.Command(exe, "site", "serve", "--site", siteName)
	child.Stdout = logFile
	child.Stderr = logFile
	child.Dir = filepath.Dir(logPath)
	SetDetached(child)
	if err := child.Start(); err != nil {
		return none, fmt.Errorf("cannot start the background process: %w", err)
	}

	exited := make(chan error, 1)
	go func() { exited <- child.Wait() }()

	deadline := time.After(DetachTimeout)
	for {
		if client, err := control.Probe(ctx, dir, siteName); err == nil {
			info := client.Info
			client.Close()
			return info, nil
		}
		select {
		case <-exited:
			// Another start at the same moment may have won.
			if client, err := control.Probe(ctx, dir, siteName); err == nil {
				client.Close()
				return none, fmt.Errorf("site %q: %w", siteName, control.ErrAlreadyRunning)
			}
			return none, fmt.Errorf("the site did not start:\n%s", strings.TrimSpace(TailFrom(logPath, before, 20)))
		case <-deadline:
			return none, fmt.Errorf("the site did not report as running within %s; see %s", DetachTimeout, logPath)
		case <-ctx.Done():
			return none, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// TailFrom returns the last lines of what a text file holds after offset.
func TailFrom(path string, offset int64, lines int) string {
	data, err := os.ReadFile(path)
	if err != nil || int64(len(data)) < offset {
		return ""
	}
	all := strings.Split(strings.TrimRight(string(data[offset:]), "\n"), "\n")
	if len(all) > lines {
		all = all[len(all)-lines:]
	}
	return strings.Join(all, "\n")
}
