package webui

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"testing"

	"github.com/Amraa1/plugyard/internal/model"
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

func TestCorrectingAChargerReplacesOnlyAStandaloneOne(t *testing.T) {
	b, dir := lifecycleTab(t)
	form := func(id, url, replaces string) string {
		return fmt.Sprintf(`{"id":%q,"csmsUrl":%q,"model":%q,"name":"","speed":"1","replaces":%q}`, id, url, model.Generics()[0].ID, replaces)
	}
	address := func(id string) string {
		saved, issue := store.Observe(t.Context(), store.Path(dir, id))
		if issue != "" {
			return ""
		}
		return saved.Chargers[0].Spec.CSMSURL
	}
	b.send("/_ui/chargers", form("CP-1", "ws://localhost:1", ""), http.StatusOK)
	b.send("/_ui/chargers", form("CP-1", "ws://localhost:2", ""), http.StatusConflict)
	// Settings that cannot work delete nothing.
	b.send("/_ui/chargers", form("CP-1", "http://localhost:2", "CP-1"), http.StatusUnprocessableEntity)
	if got := address("CP-1"); got != "ws://localhost:1" {
		t.Fatalf("address = %q", got)
	}
	b.send("/_ui/chargers", form("CP-1", "ws://localhost:2", "CP-1"), http.StatusOK)
	if got := address("CP-1"); got != "ws://localhost:2" {
		t.Errorf("address = %q", got)
	}
	// Another charger is in the way of the new ID.
	b.send("/_ui/chargers", form("CP-2", "ws://localhost:1", ""), http.StatusOK)
	b.send("/_ui/chargers", form("CP-2", "ws://localhost:3", "CP-1"), http.StatusConflict)
	if address("CP-1") == "" || address("CP-2") != "ws://localhost:1" {
		t.Error("a conflict changed a charger")
	}
	b.send("/_ui/chargers", form("CP-3", "ws://localhost:3", "CP-1"), http.StatusOK)
	if address("CP-1") != "" || address("CP-3") == "" {
		t.Error("the corrected ID did not replace the old one")
	}
	// A site from a file is not the guide's to replace.
	site, err := store.Open(dir, "Depot")
	if err != nil {
		t.Fatal(err)
	}
	if err := site.Apply(store.Change{Put: []store.Charger{{ID: "D-1", Name: "one"}}}); err != nil {
		t.Fatal(err)
	}
	site.Close()
	b.send("/_ui/chargers", form("CP-4", "ws://localhost:3", "Depot"), http.StatusConflict)
	if !store.Exists(dir, "Depot") || store.Exists(dir, "CP-4") {
		t.Error("a site from a file was replaced")
	}
}
