package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/Amraa1/plugyard/internal/ocpp/v16"
)

// Exercise the actual released updater with a private copy of the executable,
// temporary user data, a loopback release mirror and both test CSMSs.
func TestPublishedUpgrade(t *testing.T) {
	previous, candidate := os.Getenv("PLUGYARD_PREVIOUS_BINARY"), os.Getenv("PLUGYARD_CANDIDATE_BINARY")
	if previous == "" && candidate == "" {
		t.Skip("requires published and candidate binaries")
	}
	useTempDataDir(t)
	t.Setenv(containerEnv, "")
	read := func(path string) []byte {
		t.Helper()
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	next := read(candidate)
	exe := fakeRelease(t, "v1.2.0", "v1.3.0", string(next), false)
	if err := os.WriteFile(exe, read(previous), 0755); err != nil {
		t.Fatal(err)
	}
	command := func(args ...string) *exec.Cmd {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		t.Cleanup(cancel)
		cmd := exec.CommandContext(ctx, exe, args...)
		cmd.Dir = filepath.Dir(exe)
		return cmd
	}
	cli := func(args ...string) string {
		t.Helper()
		out, err := command(args...).CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	if v := cli("version"); v != "v1.2.0" {
		t.Fatalf("expected v1.2.0, got %q", v)
	}
	csms, site, _ := mixedProtocolSite(t)
	stopped := writeSite(t, csms.URL(), "name: parked\nchargers:\n  spare: { model: ./Chargerfile, id: SPARE }\n")
	files := map[string][]byte{}
	for _, path := range []string{site, stopped, filepath.Join(filepath.Dir(site), "Chargerfile"), filepath.Join(filepath.Dir(site), "Chargerfile201"), filepath.Join(filepath.Dir(stopped), "Chargerfile")} {
		files[path] = read(path)
	}
	for name, path := range map[string]string{"mixed": site, "parked": stopped} {
		t.Cleanup(func() {
			if b, err := command("site", "down", "-s", name).CombinedOutput(); err != nil {
				t.Logf("cleanup %s: %v %s", name, err, b)
			}
		})
		cli("site", "up", "-d", "-f", path)
	}
	cli("wait", "*", "online", "--timeout", "12s")
	cli("exec", "SPARE", "plug")
	cli("site", "stop", "-s", "parked")
	cli("exec", "CP-16", "plug")
	cli("exec", "CP-16", "tap", "TEST")
	csms.WaitForCalls(t, "CP-16", v16.ActionStartTransaction, 1)
	logs := cli("site", "logs", "-s", "mixed", "--format", "json")
	if !strings.Contains(logs, "StartTransaction") {
		t.Fatal("missing transaction evidence before upgrade")
	}
	inventory := func() string { return cli("ps", "-a", "--format", "json") }
	// End the transaction at upgrade. Compare stable identity and lifecycle fields only.
	before := upgradeInventory(t, inventory())
	update := command("update", "--yes")
	var stderr bytes.Buffer
	update.Stderr = &stderr
	out, err := update.Output()
	if !bytes.Equal(read(exe), next) {
		t.Fatalf("updater did not install candidate: %v\n%s%s", err, out, stderr.String())
	}
	if err != nil {
		// The published Linux v1.2.0 updater resolves its own executable
		// after replacing it. Only accept its exact deleted-path failure.
		want := "plugyard: site mixed did not start again: cannot start the background process: fork/exec " +
			exe + ".old: no such file or directory. Start it with \"plugyard site start -s mixed\""
		if runtime.GOOS != "linux" || strings.TrimSpace(stderr.String()) != want {
			t.Fatalf("update: %v\n%s%s", err, out, stderr.String())
		}
		t.Logf("v1.2.0 restart failed, testing recovery with the installed candidate: %s", want)
		cli("site", "start", "-s", "mixed")
	}
	csms.WaitForCalls(t, "CP-16", v16.ActionStopTransaction, 1)
	cli("wait", "CP-*", "online", "--timeout", "12s")
	if after := upgradeInventory(t, inventory()); after != before {
		t.Fatalf("inventory changed: %s -> %s", before, after)
	}
	if !strings.Contains(cli("site", "logs", "-s", "mixed", "--format", "json"), logs) {
		t.Fatal("lost pre-upgrade log entries")
	}
	for file, original := range files {
		if !bytes.Equal(original, read(file)) {
			t.Errorf("configuration changed: %s", file)
		}
	}
	cli("site", "start", "-s", "parked")
	cli("wait", "SPARE", "online", "--timeout", "12s")
}

func upgradeInventory(t *testing.T, text string) string {
	t.Helper()
	var ids []string
	for _, line := range strings.Split(text, "\n") {
		var row struct {
			Site, ChargePointID, Name, State string
			OCPP                             struct{ Version string }
			Connectors                       []struct{ CablePlugged bool }
		}
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			t.Fatal(err)
		}
		if row.Site == "" || row.Name == "" || row.ChargePointID == "" || row.State == "" {
			t.Fatal(line)
		}
		if row.ChargePointID == "SPARE" && (len(row.Connectors) != 1 || !row.Connectors[0].CablePlugged) {
			t.Fatal("stopped charger lost its plugged EV", line)
		}
		ids = append(ids, strings.Join([]string{row.Site, row.ChargePointID, row.Name, row.OCPP.Version, row.State}, "/"))
	}
	sort.Strings(ids)
	if len(ids) != 3 || !strings.HasPrefix(ids[2], "parked/SPARE/") || !strings.HasSuffix(ids[2], "/stopped") {
		t.Fatal(ids)
	}
	return strings.Join(ids, ",")
}
