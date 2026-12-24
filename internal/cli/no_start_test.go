package cli

import (
	"os"
	"strings"
	"testing"

	"github.com/Amraa1/plugyard/internal/charger/ocpp16/csmstest"
	"github.com/Amraa1/plugyard/internal/ocpp/v16"
)

func TestRunNoStart(t *testing.T) {
	useTempDataDir(t)
	t.Setenv(asCLIEnv, "1")
	csms := csmstest.Start(t)
	args := []string{"run", writeChargerfile(t, testChargerfile), "--id", "CP01", "--csms", csms.URL(), "--no-start"}
	if code, out, err := run(args...); code != ExitOK || !strings.Contains(out, "plugyard start -s CP01 CP01") {
		t.Fatalf("create: %d %s %s", code, out, err)
	}
	row := psRow(t, "CP01")
	if !strings.Contains(row, " CP01 stopped ") || csms.Connects("CP01") != 0 {
		t.Fatalf("before start: %s, connections %d", row, csms.Connects("CP01"))
	}
	t.Cleanup(func() { run("site", "stop", "-s", "CP01") })
	if code, _, err := run("start", "-s", "CP01", "CP01"); code != ExitOK {
		t.Fatal(err)
	}
	csms.WaitForCalls(t, "CP01", v16.ActionStatusNotification, 1)
	if strings.Count(strings.Join(csms.Actions("CP01"), ","), v16.ActionBootNotification) != 1 || csms.Connects("CP01") != 1 || !strings.Contains(psRow(t, "CP01"), strings.Fields(row)[1]) {
		t.Fatal("expected one connection under original identity")
	}
	if code, _, _ := run(args...); code == ExitOK || !strings.Contains(psRow(t, "CP01"), "online") {
		t.Fatal("accepted a running charger or interrupted it")
	}
	if code, _, err := run("exec", "CP01", "plug"); code != ExitOK {
		t.Fatal(err)
	}
	if code, _, err := run("site", "stop", "-s", "CP01"); code != ExitOK {
		t.Fatal(err)
	}
	stopped := psRow(t, "CP01")
	if code, _, err := run(args...); code != ExitOK || stopped == row || psRow(t, "CP01") != stopped {
		t.Fatalf("retry after use: %s, %s", stopped, err)
	}
	for _, change := range [][]string{{"--name", "changed"}, {"--csms", "ws://localhost:9091"}} {
		if code, _, _ := run(append(args, change...)...); code == ExitOK || psRow(t, "CP01") != stopped {
			t.Fatalf("accepted %v or changed saved state", change)
		}
	}
}

func TestSiteNoStart(t *testing.T) {
	useTempDataDir(t)
	t.Setenv(asCLIEnv, "1")
	csms := csmstest.Start(t)
	path := writeSite(t, csms.URL(), `name: depot
chargers:
  fast: { model: ./Chargerfile, id: CP01 }
  spare: { model: ./Chargerfile, id: CP02, state: { connection: stopped } }
`)
	args := []string{"site", "up", "-f", path, "--no-start", "--connect-rate", "2"}
	if code, out, err := run(args...); code != ExitOK || !strings.Contains(out, "plugyard site start -s depot") {
		t.Fatalf("create: %d %s %s", code, out, err)
	}
	for _, id := range []string{"CP01", "CP02"} {
		if !strings.Contains(psRow(t, id), " depot stopped ") || csms.Connects(id) != 0 {
			t.Fatalf("%s before start: %s", id, psRow(t, id))
		}
	}
	t.Cleanup(func() { run("site", "stop", "-s", "depot") })
	if code, _, err := run("site", "start", "-s", "depot"); code != ExitOK {
		t.Fatal(err)
	}
	csms.WaitForCalls(t, "CP01", v16.ActionStatusNotification, 1)
	if strings.Count(strings.Join(csms.Actions("CP01"), ","), v16.ActionBootNotification) != 1 || csms.Connects("CP01") != 1 || csms.Connects("CP02") != 0 || !strings.Contains(psRow(t, "CP02"), "stopped") {
		t.Fatal("declared startup state was lost")
	}
}

func TestNoStartRetries(t *testing.T) {
	useTempDataDir(t)
	csms := csmstest.Start(t)
	body := "name: depot\nchargers:\n  first: { model: ./Chargerfile, id: CP01 }\n"
	path := writeSite(t, csms.URL(), body)
	args := []string{"site", "up", "-f", path, "--no-start"}
	if code, _, err := run(args...); code != ExitOK {
		t.Fatal(err)
	}
	row := psRow(t, "CP01")
	if code, out, err := run(args...); code != ExitOK || !strings.Contains(out, "already") || psRow(t, "CP01") != row {
		t.Errorf("retry: %d %s %s", code, out, err)
	}
	for _, conflict := range [][]string{
		append(args, "--speed", "3"),
		{"site", "up", "-f", writeSite(t, csms.URL(), body), "--no-start"},
	} {
		if code, _, _ := run(conflict...); code == ExitOK {
			t.Errorf("accepted %v", conflict)
		}
	}
	if code, _, err := run("site", "down", "-s", "depot"); code != ExitOK {
		t.Fatal(err)
	}
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, append(original, []byte("  extra: { model: ./Chargerfile, id: CP02 }\n")...), 0600); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := run(args...); code == ExitOK || psRow(t, "CP01") != "" || psRow(t, "CP02") != "" {
		t.Fatal("changed down site")
	}
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	if code, _, err := run(args...); code != ExitOK || psRow(t, "CP01") != row || csms.Connects("CP01") != 0 {
		t.Fatalf("restore: %d %s", code, err)
	}
}

func TestNoStartOptions(t *testing.T) {
	useTempDataDir(t)
	url := "ws://localhost:9000"
	args := []string{"run", writeChargerfile(t, testChargerfile), "--id", "CP01", "--csms", url, "--no-start", "--password", "private-value"}
	for _, flag := range []string{"--rm", "--detach", "--yes"} {
		if code, _, err := run(append(args, flag)...); code != ExitUsage || !strings.Contains(err, "--no-start") {
			t.Errorf("%s: %d %s", flag, code, err)
		}
	}
	path := writeSite(t, url, fiveChargers)
	for _, flag := range []string{"--api=:7070", "--detach", "--yes"} {
		if code, _, err := run("site", "up", "-f", path, "--no-start", flag); code != ExitUsage || !strings.Contains(err, "--no-start") {
			t.Errorf("%s: %d %s", flag, code, err)
		}
	}
	if code, out, err := run(args...); code != ExitOK || !strings.Contains(out, passwordEnv) || strings.Contains(out+err, "private-value") {
		t.Fatalf("expected credential reminder, exit %d", code)
	}
}

func TestNoStartSameIDInTwoSites(t *testing.T) {
	useTempDataDir(t)
	t.Setenv(asCLIEnv, "1")
	first, second := csmstest.Start(t), csmstest.Start(t)
	if code, _, err := run("run", writeChargerfile(t, testChargerfile), "--id", "CP01", "--csms", first.URL(), "--no-start"); code != ExitOK {
		t.Fatal(err)
	}
	path := writeSite(t, second.URL(), "name: depot\nchargers:\n  spare: { model: ./Chargerfile, id: CP01, state: { connection: stopped } }\n")
	if code, out, err := run("site", "up", "-f", path, "--no-start"); code != ExitOK || !strings.Contains(out, "plugyard start -s depot CP01") {
		t.Fatalf("all declared stopped: %d %s %s", code, out, err)
	}
	t.Cleanup(func() { run("site", "stop", "-s", "depot") })
	if code, _, err := run("start", "-s", "depot", "CP01"); code != ExitOK {
		t.Fatal(err)
	}
	second.WaitForCalls(t, "CP01", v16.ActionStatusNotification, 1)
	if first.Connects("CP01") != 0 || second.Connects("CP01") != 1 {
		t.Fatal("started the wrong site")
	}
}

func TestNoStartLiteralHint(t *testing.T) {
	useTempDataDir(t)
	path := writeSite(t, "ws://localhost:9000", "name: depot\nchargers:\n  first: { model: ./Chargerfile, id: 'CP*', name: spare, state: { connection: stopped } }\n  other: { model: ./Chargerfile, id: CP02, state: { connection: stopped } }\n")
	if code, out, err := run("site", "up", "-f", path, "--no-start"); code != ExitOK || !strings.Contains(out, "plugyard start -s depot spare") {
		t.Fatalf("expected a literal selector: %d %s %s", code, out, err)
	}
}

func TestNoStartConcurrentName(t *testing.T) {
	useTempDataDir(t)
	path := writeChargerfile(t, testChargerfile)
	start := make(chan struct{})
	results := make(chan int, 2)
	for _, id := range []string{"CP01", "CP02"} {
		go func() {
			<-start
			code, _, _ := run("run", path, "--csms", "ws://localhost:9000", "--id", id, "--name", "shared", "--no-start")
			results <- code
		}()
	}
	close(start)
	a, b := <-results, <-results
	if (a == ExitOK) == (b == ExitOK) {
		t.Fatalf("expected one successful creation, got %d and %d", a, b)
	}
	if _, out, _ := run("ps", "-a"); strings.Count(out, "shared") != 1 {
		t.Fatalf("inventory: %s", out)
	}
}
