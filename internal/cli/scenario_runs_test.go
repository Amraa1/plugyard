package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Amraa1/plugyard/internal/charger/ocpp16/csmstest"
)

// slow plugs an EV in at once and unplugs it an hour later.
const slow = "name: slow\nsteps:\n  - { at: 0s, charger: CP-1, do: plug }\n  - { at: 1h, charger: CP-1, do: unplug }\n"

// startDetached starts a scenario in the background and returns the run's ID.
func startDetached(t *testing.T, args ...string) string {
	t.Helper()
	var started struct{ ID, Status string }
	out := mustRun(t, append([]string{"scenario", "run", "-d", "--format", "json"}, args...)...)
	if err := json.Unmarshal([]byte(out), &started); err != nil || started.ID == "" || started.Status != "running" {
		t.Fatalf("scenario run -d --format json printed %q: %v", out, err)
	}
	return started.ID
}

// runRow returns the line of "scenario ps" for a run, with runs of spaces
// collapsed, or nothing when it is not listed.
func runRow(t *testing.T, id string, args ...string) string {
	t.Helper()
	for _, line := range lines(mustRun(t, append([]string{"scenario", "ps"}, args...)...)) {
		if strings.HasPrefix(line, id) {
			return strings.Join(strings.Fields(line), " ")
		}
	}
	return ""
}

func TestScenarioRunCanBeListedAndCancelledFromElsewhere(t *testing.T) {
	useTempDataDir(t)
	csms := csmstest.Start(t)
	startRun(t, csms, "CP-1")

	id := startDetached(t, writeScenario(t, slow))
	eventually(t, "the first step is done", func() bool { return strings.Contains(runRow(t, id), "slow CP-1 running 1/2") })

	out := mustRun(t, "scenario", "cancel", id)
	if want := "Scenario slow was cancelled after 1 step of 2; the site keeps running\n"; out != want {
		t.Errorf("scenario cancel printed %q, want %q", out, want)
	}
	// It is no longer active, and nothing of it is left to run.
	if row := runRow(t, id); row != "" {
		t.Errorf("scenario ps still lists the cancelled run: %q", row)
	}
	if row := runRow(t, id, "-a"); !strings.Contains(row, "slow CP-1 cancelled 1/2") {
		t.Errorf("scenario ps -a = %q", row)
	}
	if row := psRow(t, "CP-1"); !strings.Contains(row, "online 1:plugged") {
		t.Errorf("ps row after the cancel = %q", row)
	}

	// What it did can still be read.
	code, stdout, _ := run("scenario", "attach", id)
	if code != ExitFailure || !strings.Contains(stdout, "step 1: plug on CP-1\nCP-1  connector 1  ok  EV plugged in") || !strings.Contains(stdout, "Scenario slow was cancelled after 1 step; the site keeps running\n") {
		t.Errorf("scenario attach to a cancelled run: exit %d:\n%s", code, stdout)
	}

	for _, verb := range []string{"attach", "cancel"} {
		code, _, stderr := run("scenario", verb, "nope")
		if code != ExitFailure || !strings.Contains(stderr, `no scenario run "nope"`) {
			t.Errorf("scenario %s nope: exit %d, stderr %q", verb, code, stderr)
		}
	}
}

func TestScenarioRunOutlivesItsTerminal(t *testing.T) {
	useTempDataDir(t)
	csms := csmstest.Start(t)
	startRun(t, csms, "CP-1")

	// At 60x the second step comes two seconds after the first.
	path := writeScenario(t, "name: short\nsteps:\n  - { at: 0s, charger: CP-1, do: plug }\n  - { at: 2m, charger: CP-1, do: unplug }\n")
	ctx, end := context.WithCancelCause(context.Background())
	defer end(nil)
	stdout, stderr := &syncBuffer{}, &syncBuffer{}
	exit := make(chan int, 1)
	go func() { exit <- RunContext(ctx, []string{"scenario", "run", path, "--speed", "60"}, stdout, stderr) }()
	eventually(t, "the first step has run", func() bool { return strings.Contains(stdout.String(), "EV plugged in") })
	end(errTerminalClosed)
	select {
	case <-exit:
	case <-time.After(5 * time.Second):
		t.Fatal("scenario run did not exit when its terminal closed")
	}

	// Another terminal finds the run, sees all of it, and learns how it ended.
	fields := strings.Fields(lines(mustRun(t, "scenario", "ps"))[1])
	out := mustRun(t, "scenario", "attach", fields[0])
	for _, want := range []string{
		"Running scenario short against site CP-1: 2 steps over 2m0s (2s at speed 60)\n",
		"[0s] step 1: plug on CP-1\n",
		"[2m0s] step 2: unplug on CP-1\nCP-1  connector 1  ok",
		"Scenario short finished: 2 steps, all 2 actions succeeded\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("scenario attach is missing %q:\n%s", want, out)
		}
	}
	if row := psRow(t, "CP-1"); !strings.Contains(row, "online 1:idle") {
		t.Errorf("ps row after the run = %q", row)
	}
}

func TestLeavingAnAttachedRunLetsItContinue(t *testing.T) {
	useTempDataDir(t)
	csms := csmstest.Start(t)
	startRun(t, csms, "CP-1")
	id := startDetached(t, writeScenario(t, slow))

	stdout, stop := background(t, "scenario", "attach", id)
	eventually(t, "the first step is shown", func() bool { return strings.Contains(stdout.String(), "EV plugged in") })
	if code := stop(); code != ExitOK || !strings.Contains(stdout.String(), "Stopped following run "+id+"; it continues\n") {
		t.Errorf("leaving scenario attach: exit %d:\n%s", code, stdout.String())
	}
	if row := runRow(t, id); !strings.Contains(row, "running 1/2") {
		t.Errorf("scenario ps after leaving = %q", row)
	}
}

func TestSeveralScenariosRunAgainstOneSite(t *testing.T) {
	useTempDataDir(t)
	csms := csmstest.Start(t)
	startSiteUp(t, csms, writeSite(t, csms.URL(), fiveChargers), fiveIDs)

	ids := map[string]bool{}
	for _, charger := range []string{"FAST-01", "FAST-02"} {
		id := startDetached(t, writeScenario(t, strings.ReplaceAll(slow, "CP-1", charger)))
		ids[id] = true
		eventually(t, charger+" is plugged in", func() bool { return strings.Contains(psRow(t, charger), "1:plugged") })
	}
	for id := range ids {
		if row := runRow(t, id); !strings.Contains(row, "running 1/2") {
			t.Errorf("run %s = %q", id, row)
		}
	}
	if len(ids) != 2 {
		t.Errorf("the runs share an ID: %v", ids)
	}
}

func TestScenarioRunEndsWithItsSite(t *testing.T) {
	useTempDataDir(t)
	csms := csmstest.Start(t)
	_, exited := startSiteUp(t, csms, writeSite(t, csms.URL(), fiveChargers), fiveIDs)

	stdout := &syncBuffer{}
	exit := make(chan int, 1)
	go func() {
		exit <- RunContext(context.Background(), []string{"scenario", "run", writeScenario(t, strings.ReplaceAll(slow, "CP-1", "LOBBY-1"))}, stdout, &syncBuffer{})
	}()
	eventually(t, "the first step has run", func() bool { return strings.Contains(stdout.String(), "EV plugged in") })

	mustRun(t, "site", "down", "-s", "depot")
	if code := exited(); code != ExitOK {
		t.Errorf("site up: exit %d", code)
	}
	select {
	case code := <-exit:
		if code != ExitFailure || !strings.Contains(stdout.String(), "Scenario slow was interrupted after 1 step, because site depot stopped\n") {
			t.Errorf("scenario run after its site stopped: exit %d:\n%s", code, stdout.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("scenario run went on after its site stopped")
	}
	if out := mustRun(t, "scenario", "ps", "-a"); len(lines(out)) != 1 {
		t.Errorf("scenario ps -a after the site stopped:\n%s", out)
	}
}

func TestScenarioCutsThePowerOfTheOnlyCharger(t *testing.T) {
	useTempDataDir(t)
	csms := csmstest.Start(t)
	_, exited := startSiteUp(t, csms, writeSite(t, csms.URL(), "\nname: solo\nchargers:\n  only: { model: ./Chargerfile, id: CP-1 }\n"), []string{"CP-1"})

	// The site stays up between the steps, so the run can bring it back.
	out := mustRun(t, "scenario", "run", writeScenario(t, "name: cut\nsteps:\n  - { at: 0s, charger: CP-1, do: kill }\n  - { at: 100ms, charger: CP-1, do: start }\n"))
	if !strings.Contains(out, "CP-1  ok  started\n") || !strings.Contains(out, "all 2 actions succeeded") {
		t.Errorf("scenario run:\n%s", out)
	}
	eventually(t, "the charger is back", func() bool { return strings.Contains(psRow(t, "CP-1"), "online") })

	// A run that ends with the power off ends the site, as "plugyard stop"
	// does, and still reports everything.
	out = mustRun(t, "scenario", "run", writeScenario(t, "name: last\nsteps:\n  - { at: 0s, charger: CP-1, do: stop }\n"))
	if !strings.Contains(out, "CP-1  ok  stopped\n") || !strings.Contains(out, "Scenario last finished: 1 step, its 1 action succeeded\n") {
		t.Errorf("scenario run with a final stop:\n%s", out)
	}
	if code := exited(); code != ExitOK {
		t.Errorf("site up: exit %d", code)
	}
}

func TestRemovingTheLastChargerEndsItsRuns(t *testing.T) {
	useTempDataDir(t)
	csms := csmstest.Start(t)
	startRun(t, csms, "CP-1")
	startDetached(t, writeScenario(t, slow))
	mustRun(t, "rm", "-f", "CP-1")
	eventually(t, "the site has ended", func() bool {
		_, _, stderr := run("scenario", "run", writeScenario(t, slow))
		return strings.Contains(stderr, "no site is running")
	})
}

func TestTheLatestScenarioRunsAreKept(t *testing.T) {
	useTempDataDir(t)
	csms := csmstest.Start(t)
	startRun(t, csms, "CP-1")

	path := writeScenario(t, "name: quick\nsteps:\n  - { at: 0s, charger: CP-1, do: clear }\n")
	long := startDetached(t, writeScenario(t, slow))
	first := startDetached(t, path)
	eventually(t, "the first run has ended", func() bool { return runRow(t, first) == "" })
	var last string
	for range 20 {
		last = startDetached(t, path)
		eventually(t, fmt.Sprintf("run %s has ended", last), func() bool { return runRow(t, last) == "" })
	}
	if runRow(t, long, "-a") == "" || runRow(t, last, "-a") == "" {
		t.Error("the active run or the latest one is missing")
	}
	if row := runRow(t, first, "-a"); row != "" {
		t.Errorf("the oldest of 21 ended runs is still kept: %q", row)
	}
}
