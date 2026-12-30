package cli

import (
	"net"
	"os/exec"
	"strconv"
	"strings"
	"testing"

	"github.com/Amraa1/plugyard/internal/operations"
)

func TestUIBackgroundOutlivesTheCommand(t *testing.T) {
	useTempDataDir(t)
	t.Setenv(asCLIEnv, "1")
	t.Cleanup(func() { run("ui", "stop") })
	first := mustRun(t, "ui", "--background", "--no-open")
	if !strings.Contains(first, "running in the background") || !strings.Contains(first, "Open manually: file:") {
		t.Fatal(first)
	}
	url := strings.Fields(strings.TrimPrefix(first, "Web UI: "))[0]
	if status := mustRun(t, "ui", "status"); !strings.Contains(status, url) {
		t.Fatalf("status = %q; want %s", status, url)
	}

	// Both ways of launching reuse it, and open the browser once each.
	for _, args := range [][]string{{"--background"}, {}} {
		var opened []string
		cmd := newUIWithOpener(func(c *exec.Cmd) error {
			opened = append(opened, c.Args[len(c.Args)-1])
			return nil
		})
		var out strings.Builder
		cmd.SetArgs(args)
		cmd.SetOut(&out)
		if err := cmd.ExecuteContext(t.Context()); err != nil {
			t.Fatal(err)
		}
		if len(opened) != 1 || !strings.Contains(out.String(), url) {
			t.Fatalf("%v opened %v: %s", args, opened, out.String())
		}
	}
	mustRun(t, "ui", "stop")
	if status := mustRun(t, "ui", "status"); !strings.Contains(status, "not running") {
		t.Fatal(status)
	}
}

func TestUIBackgroundTellsWhyItDidNotStart(t *testing.T) {
	useTempDataDir(t)
	t.Setenv(asCLIEnv, "1")
	busy, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	port := strconv.Itoa(busy.Addr().(*net.TCPAddr).Port)
	code, _, stderr := run("ui", "--background", "--no-open", "--port", port)
	if code != ExitFailure || !strings.Contains(stderr, "cannot start Web UI on 127.0.0.1:"+port) {
		t.Fatalf("exit %d: %s", code, stderr)
	}
}

func TestDescribeCounts(t *testing.T) {
	charger := func(connection string, transactions ...bool) operations.InventoryCharger {
		c := operations.InventoryCharger{Connection: connection}
		for _, active := range transactions {
			c.Connectors = append(c.Connectors, operations.InventoryConnector{Transaction: active})
		}
		return c
	}
	for want, sites := range map[string][]operations.InventorySite{
		"No chargers":                      nil,
		"1 charger, 0 online":              {{Chargers: []operations.InventoryCharger{charger("offline")}}},
		"3 chargers, 2 online, 1 charging": {{Chargers: []operations.InventoryCharger{charger("online", true, true), charger("online", false)}}, {Chargers: []operations.InventoryCharger{charger("")}}},
	} {
		if got := describeCounts(sites); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}
