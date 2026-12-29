package cli

import (
	"context"
	"errors"
	"net/url"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestBrowserLaunch(t *testing.T) {
	useTempDataDir(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()

	// Capture the real platform command without opening a desktop browser.
	opened := make(chan *exec.Cmd, 4)
	runUI := func(out *syncBuffer, openErr error, args ...string) error {
		cmd := newUIWithOpener(func(c *exec.Cmd) error {
			opened <- c
			return openErr
		})
		cmd.SetArgs(append([]string{}, args...))
		cmd.SetOut(out)
		cmd.SetErr(out)
		return cmd.ExecuteContext(ctx)
	}
	nextFile := func() string {
		t.Helper()
		select {
		case c := <-opened:
			file := c.Args[len(c.Args)-1]
			u, err := url.Parse(file)
			if err != nil || u.Scheme != "file" || u.Host != "" || !strings.HasSuffix(u.Path, ".html") ||
				u.RawQuery != "" || u.Fragment != "" || strings.Contains(strings.Join(c.Args, " "), "#launch=") {
				t.Fatal("browser command must use a local HTML file without credentials")
			}
			return file
		case <-ctx.Done():
			t.Fatal("browser command was never issued")
			return ""
		}
	}

	var first syncBuffer
	done := make(chan error, 1)
	go func() { done <- runUI(&first, nil) }()
	initial := nextFile()
	var again syncBuffer
	if err := runUI(&again, nil); err != nil {
		t.Fatal(err)
	}
	if nextFile() == initial || !strings.Contains(again.String(), "already running") {
		t.Fatal("reopening must issue a fresh file from the same server")
	}

	var fallback syncBuffer
	if err := runUI(&fallback, errors.New("no browser")); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(fallback.String(), "Open "+nextFile()+" manually.") {
		t.Fatal("browser failure did not print the manual launch file")
	}
	var headless syncBuffer
	if err := runUI(&headless, nil, "--no-open"); err != nil {
		t.Fatal(err)
	}
	if len(opened) != 0 || !strings.Contains(headless.String(), "Open manually: file:") {
		t.Fatal("--no-open must print the file without invoking a browser")
	}
	uiCommand(t, ExitOK, "stop")
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if strings.Contains(first.String()+again.String(), "manually") {
		t.Fatal("successful launch unexpectedly printed the fallback")
	}
}
