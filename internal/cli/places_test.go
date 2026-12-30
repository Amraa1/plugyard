package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Amraa1/plugyard/internal/charger/ocpp16/csmstest"
	"github.com/Amraa1/plugyard/internal/control"
	"github.com/Amraa1/plugyard/internal/ocpp/v16"
)

func TestExecAddressesNativeConnectorsAndEVSEs(t *testing.T) {
	useTempDataDir(t)
	csms := csmstest.Start(t)
	path := writeSite(t, csms.URL(), `
name: places
chargers:
  a: { model: ./Chargerfile, id: CP-1 }
`)
	if err := os.WriteFile(filepath.Join(filepath.Dir(path), "Chargerfile"), []byte(`
vendor: Acme
model: FastOne
firmware: "1.0"
evses:
  - id: 1
    maxPower: 150kW
    connectors: [{ type: CCS2 }, { type: CHAdeMO }]
  - id: 2
    maxPower: 7.4kW
    connectors: [{ type: Type2 }]
`), 0o600); err != nil {
		t.Fatal(err)
	}
	startSiteUp(t, csms, path, []string{"CP-1"})

	if code, out, _ := run("exec", "CP-1", "plug"); code != ExitFailure || !strings.Contains(out, "name an EVSE") {
		t.Fatalf("unaddressed plug returned %d: %s", code, out)
	}
	mustRun(t, "exec", "CP-1", "tap", "TAG-1", "--type", "eMAID", "--evse", "1", "--connector", "2")
	mustRun(t, "wait", "CP-1", "authorized", "--evse", "1")
	mustRun(t, "wait", "CP-1", "Preparing", "--connector", "2")
	mustRun(t, "exec", "CP-1", "plug", "--evse", "1")
	mustRun(t, "wait", "CP-1", "charging", "--evse", "1")
	if inspect := mustRun(t, "inspect", "CP-1", "--format", "json"); !strings.Contains(inspect, `"type":"eMAID"`) {
		t.Fatalf("inspect does not show the typed tag: %s", inspect)
	}
	var start v16.StartTransactionRequest
	csms.WaitForCalls(t, "CP-1", v16.ActionStartTransaction, 1)[0].Decode(t, &start)
	if start.ConnectorID != 2 || start.IDTag != "TAG-1" {
		t.Fatalf("StartTransaction = %+v", start)
	}
	if code, out, _ := run("exec", "CP-1", "plug", "--connector", "1"); code != ExitFailure || !strings.Contains(out, "already in use") {
		t.Fatalf("plug into the other connector of the same EVSE returned %d: %s", code, out)
	}

	mustRun(t, "exec", "CP-1", "fault", "weak-signal", "--evse", "1")
	mustRun(t, "wait", "CP-1", "charging", "--evse", "1")
	eventually(t, "the CSMS sees WeakSignal and Charging together", func() bool {
		for _, call := range csms.Calls("CP-1") {
			if call.Action != v16.ActionStatusNotification {
				continue
			}
			var status v16.StatusNotificationRequest
			call.Decode(t, &status)
			if status.ConnectorID == 2 && status.Status == v16.StatusCharging && status.ErrorCode == "WeakSignal" {
				return true
			}
		}
		return false
	})
	var chargers control.ChargerState
	if err := json.Unmarshal([]byte(mustRun(t, "ps", "--format", "json")), &chargers); err != nil {
		t.Fatal(err)
	}
	if got := chargers.Connectors[1]; got.EVSE != 1 || got.Connector != 2 || got.OCPP.Status != v16.StatusCharging || got.OCPP.ErrorCode != "WeakSignal" {
		t.Fatalf("connector reading = %+v", got)
	}
	mustRun(t, "exec", "CP-1", "clear", "--evse", "1")
	mustRun(t, "exec", "CP-1", "fault", "ReaderFailure", "--evse", "1", "--stops-charging")
	csms.WaitForCalls(t, "CP-1", v16.ActionStopTransaction, 1)
	mustRun(t, "wait", "CP-1", "faulted", "--connector", "1")
	mustRun(t, "wait", "CP-1", "faulted", "--connector", "2")
	mustRun(t, "wait", "CP-1", "idle", "--evse", "2")
}

func TestPsNamesTheEVSEOfAnOCPP201Connector(t *testing.T) {
	useTempDataDir(t)
	path := writeSite(t, "ws://localhost:1/ocpp", `
name: places
chargers:
  a: { model: ./Chargerfile, id: CP-1, name: duo }
`)
	if err := os.WriteFile(filepath.Join(filepath.Dir(path), "Chargerfile"), []byte(`
vendor: Acme
model: Duo
firmware: "1.0"
ocpp: "2.0.1"
evses:
  - id: 1
    maxPower: 150kW
    connectors: [{ type: CCS2 }]
  - id: 2
    maxPower: 150kW
    connectors: [{ type: CCS2 }, { type: CHAdeMO }]
`), 0o600); err != nil {
		t.Fatal(err)
	}
	mustRun(t, "site", "up", "-f", path, "--no-start")

	want := "CHARGE POINT ID  NAME  SITE    STATE    CONNECTORS\n" +
		"CP-1             duo   places  stopped  1/1:idle 2/1:idle 2/2:idle\n"
	if got := mustRun(t, "ps", "-a"); got != want {
		t.Errorf("ps -a printed:\n%s\nwant:\n%s", got, want)
	}
}

func TestHelpShowsTheEVSEFlag(t *testing.T) {
	for _, command := range []string{"exec", "wait"} {
		if help := mustRun(t, command, "--help"); !strings.Contains(help, "--evse int") {
			t.Errorf("%s --help does not list --evse:\n%s", command, help)
		}
	}
}
