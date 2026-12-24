package cli

import (
	"strings"
	"testing"
	"time"

	"github.com/Amraa1/plugyard/internal/charger/ocpp16/csmstest"
)

func TestUIStopLeavesChargingAndAPIActive(t *testing.T) {
	useTempDataDir(t)
	base := apiUp(t)
	startRun(t, csmstest.Start(t), "CP-1")
	mustRun(t, "exec", "CP-1", "plug")
	mustRun(t, "exec", "CP-1", "tap", "04A1B2C3")
	mustRun(t, "wait", "CP-1", "Charging", "--timeout", "10s")
	if strings.Contains(mustRun(t, "ui", "status"), "http://") {
		t.Fatal("starting the charger or API launched the UI")
	}

	var out, stderr syncBuffer
	exit := make(chan int, 1)
	go func() { exit <- RunContext(t.Context(), []string{"ui", "--no-open"}, &out, &stderr) }()
	eventually(t, "the UI reports its own address", func() bool {
		return strings.Contains(out.String(), "http://127.0.0.1:")
	})
	mustRun(t, "ui", "stop")
	select {
	case code := <-exit:
		if code != ExitOK {
			t.Fatalf("UI exited with %d: %s", code, stderr.String())
		}
	case <-time.After(5 * time.Second):
		t.Fatal("UI did not stop")
	}

	status, body := apiCall(t, base, "GET", "/v1/chargers/CP-1", "", "")
	if status != 200 || !strings.Contains(body, `"state":"charging"`) {
		t.Fatalf("charger through the original API after ui stop: %d %s", status, body)
	}
}
