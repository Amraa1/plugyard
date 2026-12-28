package webui

import (
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"github.com/Amraa1/plugyard/internal/store"
)

func TestModelsCoverBothProtocols(t *testing.T) {
	b, _ := lifecycleTab(t)
	var models []struct{ ID, Name, Protocol, Connector string }
	body, _ := io.ReadAll(b.do(http.MethodGet, "/_ui/models", "").Body)
	if err := json.Unmarshal(body, &models); err != nil {
		t.Fatalf("%s: %v", body, err)
	}
	count := map[string]int{}
	for _, m := range models {
		count[m.Protocol]++
		if m.ID == "" || m.Name == "" || m.Connector == "" {
			t.Errorf("incomplete model: %+v", m)
		}
	}
	if count["1.6"] != 5 || count["2.0.1"] != 5 {
		t.Errorf("models per protocol: %v", count)
	}
}

func TestPreviewShowsTheConnectionURL(t *testing.T) {
	b, dir := lifecycleTab(t)
	for body, want := range map[string]string{
		`{"id":"CP 1/a","csmsUrl":"ws://localhost:9000/ocpp/","model":"ac-22-1.6"}`: `{"url":"ws://localhost:9000/ocpp/CP%201%2Fa"}`,
		`{"id":"CP-1","csmsUrl":"wss://csms.example.org","model":"dc-50-2.0.1"}`:    `{"url":"wss://csms.example.org/CP-1"}`,
		`{"id":"","csmsUrl":"ws://localhost","model":"ac-22-1.6"}`:                  `{"url":""}`,
	} {
		expect(t, b.send("/_ui/chargers/preview", body, http.StatusOK), want)
	}
	if sites, _ := store.All(dir); len(sites) != 0 {
		t.Error("a preview saved something")
	}
}

func TestCreateExplainsEveryInvalidField(t *testing.T) {
	b, dir := lifecycleTab(t)
	for body, want := range map[string]string{
		`{}`: `{"id":"required","csmsUrl":"required","model":"required"}`,
		`{"id":" ","csmsUrl":"http://h","model":"x","name":"a b","speed":"fast"}`: `{"id":"required","csmsUrl":"scheme","model":"required","name":"name","speed":"speed"}`,
		`{"id":"CP-1","csmsUrl":"ws://u:p@h","model":"ac-22-1.6","speed":"0"}`:    `{"csmsUrl":"userinfo","speed":"speed"}`,
		`{"id":"CP-1","csmsUrl":"ws://h?token=x","model":"ac-22-1.6"}`:            `{"csmsUrl":"query"}`,
		`{"id":"CP-1","csmsUrl":"ws://h","model":"ac-22-1.6","speed":"NaN"}`:      `{"speed":"speed"}`,
	} {
		got := b.send("/_ui/chargers", body, http.StatusUnprocessableEntity)
		expect(t, got["errors"], want)
	}
	if sites, _ := store.All(dir); len(sites) != 0 {
		t.Error("an invalid charger was saved")
	}
}

func TestCreateSavesAStoppedChargerOnce(t *testing.T) {
	b, dir := lifecycleTab(t)
	charger := `{"id":" CP-1 ","csmsUrl":"ws://localhost:9000/ocpp","model":"ac-7.4-2.0.1","name":"lobby","speed":"10","insecureSkipVerify":true}`
	got := b.send("/_ui/chargers", charger, http.StatusOK)
	if got["result"] != "created" || got["site"] != "CP-1" || got["ref"] == "" {
		t.Errorf("created: %v", got)
	}
	if got := b.send("/_ui/chargers", charger, http.StatusOK); got["result"] != "existing" {
		t.Errorf("a repeated request: %v", got)
	}
	saved, err := store.All(dir)
	if err != nil || len(saved) != 1 || len(saved[0].Chargers) != 1 {
		t.Fatalf("saved %+v, %v", saved, err)
	}
	meta, c := saved[0].Meta, saved[0].Chargers[0]
	if !meta.Implicit || meta.Speed != 10 || c.ID != "CP-1" || c.Name != "lobby" || c.Power ||
		c.Spec.CSMSURL != "ws://localhost:9000/ocpp" || !c.Spec.InsecureSkipVerify || c.Spec.Model.OCPPVersion() != "2.0.1" {
		t.Errorf("saved %+v %+v", meta, c)
	}

	// The same ID with other settings must not replace what is saved.
	other := `{"id":"CP-1","csmsUrl":"ws://elsewhere","model":"ac-22-1.6","start":true}`
	if got := b.send("/_ui/chargers", other, http.StatusConflict); got["kind"] != "conflict" {
		t.Errorf("a conflicting charger: %v", got)
	}
	// Names are unique on the machine.
	taken := `{"id":"CP-2","csmsUrl":"ws://elsewhere","model":"ac-22-1.6","name":"lobby"}`
	expect(t, b.send("/_ui/chargers", taken, http.StatusUnprocessableEntity)["errors"], `{"name":"taken"}`)
	if again, _ := store.All(dir); len(again) != 1 || again[0].Chargers[0].Spec.CSMSURL != c.Spec.CSMSURL {
		t.Errorf("saved after conflicts: %+v", again)
	}
}
