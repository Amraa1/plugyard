package cli

import (
	"bytes"
	"context"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Amraa1/plugyard/internal/uilifecycle"
)

func uiCommand(t *testing.T, code int, args ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var out bytes.Buffer
	got := RunContext(ctx, append([]string{"ui"}, args...), &out, &out)
	if got != code || ctx.Err() != nil {
		t.Fatalf("ui %v: got %d, expected %d: %s", args, got, code, &out)
	}
	return out.String()
}

func TestUIStatusStopAndValidation(t *testing.T) {
	dir := useTempDataDir(t)
	for _, action := range []string{"status", "stop"} {
		if got := uiCommand(t, ExitOK, action); !strings.Contains(got, "not running") {
			t.Fatal(got)
		}
	}
	for _, port := range []string{"0", "-1", "65536", "abc"} {
		uiCommand(t, ExitUsage, "--no-open", "--port", port)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatalf("unexpected data %v %v", entries, err)
	}
}

func TestUIHeadless(t *testing.T) {
	dir := useTempDataDir(t)
	t.Setenv("PATH", "")
	occupied, err := net.Listen("tcp4", "127.0.0.1:7455")
	if err == nil {
		defer occupied.Close()
	}
	if got := uiCommand(t, ExitFailure, "--port", "7455", "--no-open"); !strings.Contains(got, "7455") {
		t.Fatal(got)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	var output syncBuffer
	done := make(chan int, 1)
	go func() { done <- RunContext(ctx, []string{"ui", "--no-open"}, &output, &output) }()
	for !strings.Contains(output.String(), "Open manually: ") {
		select {
		case code := <-done:
			t.Fatalf("unexpected exit %d: %s", code, output.String())
		case <-ctx.Done():
			t.Fatal(output.String())
		case <-time.After(10 * time.Millisecond):
		}
	}
	status := uiCommand(t, ExitOK, "status")
	url := strings.TrimSpace(strings.TrimPrefix(status, "Web UI is running at "))
	if !strings.HasPrefix(url, "http://127.0.0.1:") || strings.Contains(url, ":7455/") || !strings.Contains(output.String(), url) {
		t.Fatalf("%s %s", status, output.String())
	}
	resp, err := (&http.Client{Timeout: 3 * time.Second}).Get(url)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatal(resp.Status)
	}
	reopened := uiCommand(t, ExitOK, "--no-open")
	if !strings.Contains(reopened, url) || !strings.Contains(reopened, "already running") || !strings.Contains(reopened, "Open manually: ") {
		t.Fatal(reopened)
	}
	if got := uiCommand(t, ExitFailure, "--no-open", "--port", "7455"); !strings.Contains(got, "ui stop") {
		t.Fatal(got)
	}
	if got := uiCommand(t, ExitOK, "stop"); !strings.Contains(got, url) {
		t.Fatal(got)
	}
	if code := <-done; code != ExitOK || ctx.Err() != nil || strings.Contains(output.String(), "Could not open") {
		t.Fatalf("code %d: %s", code, output.String())
	}
	if got, err := uilifecycle.Status(ctx, dir); err != nil || got != "" {
		t.Fatalf("still running %q: %v", got, err)
	}
	addr := strings.TrimSuffix(strings.TrimPrefix(url, "http://"), "/")
	listener, err := net.Listen("tcp4", addr)
	if err != nil {
		t.Fatal(err)
	}
	listener.Close()
	port := strings.Split(addr, ":")[1]
	start, err := uilifecycle.Open(ctx, dir, listener.Addr().(*net.TCPAddr).Port, newBrowser)
	if err != nil {
		t.Fatal(err)
	}
	if start.URL != url {
		t.Errorf("explicit port %s: got %s", port, start.URL)
	}
	cancel()
	if err := <-start.Done; err != nil {
		t.Fatal(err)
	}
}

func TestUIConcurrentLaunch(t *testing.T) {
	dir := useTempDataDir(t)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	const count = 6
	results := make(chan uilifecycle.Launch, count)
	for range count {
		go func() {
			result, err := uilifecycle.Open(ctx, dir, 0, newBrowser)
			if err != nil {
				t.Error(err)
			}
			results <- result
		}()
	}
	var owner uilifecycle.Launch
	urls := map[string]bool{}
	for range count {
		result := <-results
		urls[result.URL] = true
		if result.Done != nil {
			if owner.Done != nil {
				t.Error("multiple owners")
			}
			owner = result
		}
	}
	if len(urls) != 1 || owner.Done == nil {
		t.Fatalf("unexpected launches: %v", urls)
	}
	if got, err := uilifecycle.Status(ctx, dir+"-other"); got != "" || err != nil {
		t.Fatalf("unexpected other environment %q %v", got, err)
	}
	if got, err := uilifecycle.Stop(ctx, dir); got != owner.URL || err != nil {
		t.Fatalf("stop: %q %v", got, err)
	}
	if err := <-owner.Done; err != nil {
		t.Fatal(err)
	}
}
