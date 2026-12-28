package webui

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/Amraa1/plugyard/internal/model"
	"github.com/Amraa1/plugyard/internal/store"
)

func (b tab) details(query string, status int) string {
	b.t.Helper()
	res := b.do(http.MethodGet, "/_ui/charger?"+query, "")
	text, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != status {
		b.t.Fatalf("%s: %d %s %v, want %d", query, res.StatusCode, text, err, status)
	}
	return string(text)
}

func parsed(t *testing.T, text string) map[string]any {
	t.Helper()
	var got map[string]any
	if err := json.Unmarshal([]byte(text), &got); err != nil {
		t.Fatalf("%s: %v", text, err)
	}
	return got
}

func TestDetailsShowOneRunningCharger(t *testing.T) {
	const charging = `[
		{"site":"%[1]s","name":"%[1]s-one","chargePointId":"CP-1","powered":true,"state":"online","ocpp":{"version":"1.6","bootStatus":"Accepted"},
		 "connectors":[{"evse":1,"connector":1,"state":"charging","ocpp":{"connectorId":1,"status":"Charging"},"powerW":7400,"meterWh":1500,"soc":0.42,"transactionRunning":true}]},
		{"site":"%[1]s","name":"CP-1","chargePointId":"CP-2","powered":true,"state":"offline"}]`
	generic := model.Generics()[0].Model
	north := &process{name: "North", chargers: charging, inspect: map[string]any{
		"model": generic, "csmsUrl": "wss://user:secret@csms.example.org:9000/private?token=secret",
	}}
	south := &process{name: "South", chargers: twoChargers, inspect: map[string]any{"model": generic, "csmsUrl": "ws://south"}}
	// A site that cannot be read does not get in the way of another.
	old := &process{name: "Old", protocol: 1, chargers: twoChargers}
	b, _ := lifecycleTab(t, north, south, old)

	text := b.details("site=North&id=CP-1", http.StatusOK)
	if strings.Contains(text, "secret") || strings.Contains(text, "private") {
		t.Errorf("details expose the CSMS address: %s", text)
	}
	got := parsed(t, text)
	for field, want := range map[string]any{
		"site": "North", "id": "CP-1", "name": "North-one", "power": true, "connection": "online", "boot": "Accepted",
		"protocol": "1.6", "endpoint": "wss://csms.example.org:9000", "vendor": "Generic", "model": "AC 7.4 kW", "firmware": "1.0.0",
	} {
		if got[field] != want {
			t.Errorf("%s: %v, want %v", field, got[field], want)
		}
	}
	expect(t, got["connectors"], `[{"evse":1,"connector":1,"type":"Type2","maxPowerW":7400,"state":"charging","status":"Charging","powerW":7400,"meterWh":1500,"transaction":{}}]`)

	if got := parsed(t, b.details("site=South&id=CP-1", http.StatusOK)); got["endpoint"] != "ws://south" {
		t.Errorf("CP-1 of South: %v", got)
	}
	b.details("site=North&id=north-one", http.StatusNotFound)
	b.details("site=North&id=CP-*", http.StatusNotFound)
	b.details("site=Nowhere&id=CP-1", http.StatusNotFound)
	b.details("id=CP-1", http.StatusBadRequest)
	b.details("site=Old&id=CP-1", http.StatusConflict)
}

func TestDetailsOfAStoppedChargerChangeNothing(t *testing.T) {
	b, dir := lifecycleTab(t)
	b.send("/_ui/chargers", `{"id":"CP-1","csmsUrl":"ws://localhost:9000/ocpp","model":"dc-50-2.0.1"}`, http.StatusOK)
	path := store.Path(dir, "CP-1")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got := parsed(t, b.details("site=CP-1&id=CP-1", http.StatusOK))
	if got["power"] != false || got["connection"] != nil || got["model"] != "DC 50 kW" || got["protocol"] != "2.0.1" {
		t.Errorf("stopped charger: %v", got)
	}
	// A charger that is off has no live readings.
	expect(t, got["connectors"], `[{"evse":1,"connector":1,"type":"CCS2","maxPowerW":50000}]`)
	after, err := os.ReadFile(path)
	if err != nil || string(before) != string(after) {
		t.Errorf("looking at a charger changed its saved state (%v)", err)
	}
}
