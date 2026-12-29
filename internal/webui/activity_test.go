package webui

import (
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/Amraa1/plugyard/internal/store"
)

func TestActivityAddsUpSitesAndKeepsRecentFailures(t *testing.T) {
	const chargers = `[
		{"site":"%[1]s","chargePointId":"CP-1","powered":true,"messagesSent":5,"messagesReceived":4,"connectors":[
			{"evse":1,"connector":1,"powerW":7000,"meterWh":1500,"transactionRunning":true},{"evse":2,"connector":1,"powerW":3000,"meterWh":500}]},
		{"site":"%[1]s","chargePointId":"CP-2","powered":true,"messagesSent":1,"messagesReceived":1}]`
	b, dir := lifecycleTab(t, &process{name: "North", chargers: chargers}, &process{name: "Old", chargers: chargers, protocol: 1})
	log := func(lines ...string) {
		t.Helper()
		f, err := os.OpenFile(store.LogPath(dir, "North"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		for _, line := range lines {
			fmt.Fprintln(f, line)
		}
	}
	shown := func() string {
		var texts []string
		for _, line := range b.send("/_ui/activity", "{}", http.StatusOK)["failures"].([]any) {
			texts = append(texts, line.(map[string]any)["text"].(string))
		}
		return strings.Join(texts, "\n")
	}
	log("2026-01-02T15:04:01.000Z CP-1 | connected to ws://localhost",
		"2026-01-02T15:04:02.000Z CP-1 | connector 1: tag X rejected by the CSMS (Invalid)",
		`2026-01-02T15:04:02.500Z CP-1 < [3,"1",{"idTagInfo":{"status":"Rejected"}}]`,
		"2026-01-02T15:04:03.000Z CP-1 | connector 1: fault GroundFailure",
		"2026-01-02T15:04:04.000Z CP-1 | connector 1: fault GroundFailure cleared")
	got := b.send("/_ui/activity", "{}", http.StatusOK)
	expect(t, got["sites"], `[{"site":"North","powerW":10000,"energyWh":2000,"transactions":1,"messagesSent":6,"messagesReceived":5}]`)
	if want := "connector 1: fault GroundFailure\nconnector 1: tag X rejected by the CSMS (Invalid)"; shown() != want {
		t.Errorf("failures:\n%s", shown())
	}
	log(`2026-01-02T15:04:05.000Z CP-2 | the CSMS answered BootNotification with "Rejected"; asking again in 10s`)
	if !strings.HasPrefix(shown(), "the CSMS answered BootNotification") {
		t.Errorf("newest first:\n%s", shown())
	}
	log(`2026-01-02T15:04:06.000Z CP-2 | could not connect: failed to WebSocket dial: failed to send handshake request: Get "http://u:p@localhost:1/private/CP-2?key=private": refused`)
	if got, _, _ := strings.Cut(shown(), "\n"); !strings.HasSuffix(got, `Get "http://localhost:1": refused`) {
		t.Errorf("address not hidden: %s", got)
	}
	for i := range 30 {
		log(fmt.Sprintf("2026-01-02T15:05:%02d.000Z CP-2 | diagnostics: the upload failed: %d", i, i))
	}
	if lines := strings.Split(shown(), "\n"); len(lines) != maxFailures || !strings.HasSuffix(lines[0], ": 29") {
		t.Errorf("kept %d, first %q", len(lines), lines[0])
	}
}
