package cli

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Amraa1/plugyard/internal/uilifecycle"
)

// portRun finds count consecutive free ports, so a test can decide which of
// them the UI finds busy.
func portRun(t *testing.T, count int) int {
	t.Helper()
	for base := 21000; base < 60000; base += 97 {
		var held []net.Listener
		for i := range count {
			l, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", base+i))
			if err != nil {
				break
			}
			held = append(held, l)
		}
		for _, l := range held {
			l.Close()
		}
		if len(held) == count {
			return base
		}
	}
	t.Fatal("no run of free ports")
	return 0
}

func occupy(t *testing.T, port int) {
	t.Helper()
	l, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
}

// savePreferences writes the file as a user would find it, after a first
// launch has created the private UI directory.
func savePreferences(t *testing.T, dir, text string) string {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	launch, err := uilifecycle.Open(ctx, dir, portRun(t, 1), newBrowser)
	if err != nil {
		t.Fatal(err)
	}
	cancel()
	<-launch.Done
	homes, err := filepath.Glob(filepath.Join(dir, "ui-*"))
	if err != nil || len(homes) != 1 {
		t.Fatalf("UI directories %v: %v", homes, err)
	}
	path := filepath.Join(homes[0], "preferences.json")
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestUISavedPort(t *testing.T) {
	dir := useTempDataDir(t)
	base := portRun(t, 21)
	path := savePreferences(t, dir, fmt.Sprintf(`{"port": %d}`, base))
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	open := func(want int) {
		t.Helper()
		launch, err := uilifecycle.Open(ctx, dir, 0, newBrowser)
		if err != nil {
			t.Fatal(err)
		}
		if got := fmt.Sprintf("http://127.0.0.1:%d/", want); launch.URL != got {
			t.Errorf("UI at %s, want %s", launch.URL, got)
		}
		if _, err := uilifecycle.Stop(ctx, dir); err != nil {
			t.Fatal(err)
		}
		if err := <-launch.Done; err != nil {
			t.Fatal(err)
		}
	}
	open(base)
	occupy(t, base)
	occupy(t, base+1)
	open(base + 2)

	for i := 2; i <= 20; i++ {
		occupy(t, base+i)
	}
	got := uiCommand(t, ExitFailure, "--no-open")
	for _, want := range []string{fmt.Sprint(base), fmt.Sprint(base + 20), "--port"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q does not mention %s", got, want)
		}
	}
	if text, err := os.ReadFile(path); err != nil || string(text) != fmt.Sprintf(`{"port": %d}`, base) {
		t.Errorf("fallback changed the saved preference: %s %v", text, err)
	}
}

func TestUISavedPortNearTheEnd(t *testing.T) {
	dir := useTempDataDir(t)
	for port := 65534; port <= 65535; port++ {
		l, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", port))
		if err == nil { // Otherwise another program holds it, which serves as well.
			defer l.Close()
		}
	}
	savePreferences(t, dir, `{"port": 65534}`)
	if got := uiCommand(t, ExitFailure, "--no-open"); !strings.Contains(got, "ports 65534 to 65535") {
		t.Error(got)
	}
}
