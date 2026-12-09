package cli

import (
	"strings"
	"testing"

	"github.com/Amraa1/plugyard/internal/charger/ocpp16/csmstest"
	"github.com/Amraa1/plugyard/internal/ocpp/v16"
)

func TestChargerLifecycleWithMultipleSelectors(t *testing.T) {
	useTempDataDir(t)
	csms := csmstest.Start(t)
	upDetached(t, csms)
	name := strings.Fields(psRow(t, "FAST-02"))[1]
	mustRun(t, "site", "stop", "-s", "depot")

	out := mustRun(t, "charger", "start", "--site", "depot", "FAST-01", name, "FAST-0[12]")
	if lines := strings.Count(out, "Site depot is running in the background with 2 chargers"); lines != 1 {
		t.Fatalf("starting two chargers:\n%s", out)
	}
	for _, id := range []string{"FAST-01", "FAST-02"} {
		csms.WaitForCalls(t, id, v16.ActionBootNotification, 2)
	}

	code, stdout, stderr := run("kill", "FAST-01", "typo")
	if code != ExitFailure || stdout != "" || !strings.Contains(stderr, `no charger matches "typo"`) {
		t.Fatalf("kill with an unmatched selector: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if row := psRow(t, "FAST-01"); strings.Contains(row, " stopped ") {
		t.Fatalf("kill changed FAST-01 before discovering the unmatched selector: %s", row)
	}

	out = mustRun(t, "kill", "--format", "json", "FAST-01", "FAST-01*")
	if rows := lines(out); len(rows) != 1 || !strings.Contains(rows[0], `"chargePointId":"FAST-01"`) {
		t.Fatalf("kill returned more than one result for FAST-01:\n%s", out)
	}
	code, stdout, stderr = run("rm", "FAST-01", "FAST-02")
	if code != ExitFailure || !strings.Contains(stdout, "FAST-01  ok      removed") ||
		!strings.Contains(stdout, "FAST-02  failed  the charger is running") {
		t.Fatalf("rm with stopped and running chargers: exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if row := psRow(t, "FAST-01"); row != "" {
		t.Fatalf("removed charger is still listed: %s", row)
	}
	mustRun(t, "charger", "rm", "--force", "FAST-02", "FAST-03")
	for _, id := range []string{"FAST-02", "FAST-03"} {
		if row := psRow(t, id); row != "" {
			t.Errorf("removed charger is still listed: %s", row)
		}
	}
}
