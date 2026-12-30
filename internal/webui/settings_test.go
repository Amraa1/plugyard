package webui

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/Amraa1/plugyard/internal/store"
)

func (b tab) settings(query string, status int) map[string]any {
	b.t.Helper()
	res := b.do(http.MethodGet, "/_ui/chargers/settings?"+query, "")
	var got map[string]any
	if err := json.NewDecoder(res.Body).Decode(&got); err != nil || res.StatusCode != status {
		b.t.Fatalf("%s: %d %v %v, want %d", query, res.StatusCode, got, err, status)
	}
	return got
}

func TestSettingsFillTheFormAgain(t *testing.T) {
	b, dir := lifecycleTab(t)
	b.send("/_ui/chargers", `{"id":"CP-1","csmsUrl":"wss://localhost:1/ocpp","model":"dc-50-1.6","name":"lobby","speed":"2.5","insecureSkipVerify":true}`, http.StatusOK)
	got := b.settings("site=CP-1&id=CP-1", http.StatusOK)
	for field, want := range map[string]any{
		"id": "CP-1", "csmsUrl": "wss://localhost:1/ocpp", "model": "dc-50-1.6", "name": "lobby", "speed": "2.5", "insecureSkipVerify": true,
	} {
		if got[field] != want {
			t.Errorf("%s = %v, want %v", field, got[field], want)
		}
	}
	b.settings("site=CP-2&id=CP-2", http.StatusNotFound)

	// What the form cannot hold would be lost, and secrets stay here.
	change := func(change func(*store.Charger)) {
		t.Helper()
		site, err := store.Open(dir, "CP-1")
		if err != nil {
			t.Fatal(err)
		}
		defer site.Close()
		saved, err := site.Load()
		if err != nil {
			t.Fatal(err)
		}
		c := saved.Chargers[0]
		change(&c)
		if err := site.Apply(store.Change{Put: []store.Charger{c}}); err != nil {
			t.Fatal(err)
		}
	}
	change(func(c *store.Charger) { c.Spec.HasPassword = true })
	b.settings("site=CP-1&id=CP-1", http.StatusConflict)
	change(func(c *store.Charger) { c.Spec.HasPassword, c.Spec.CSMSURL = false, "ws://localhost:1/?token=secret" })
	b.settings("site=CP-1&id=CP-1", http.StatusConflict)

	// The settings of a site from a file belong to the file.
	b.send("/_ui/sites", `{"name":"Depot","csmsUrl":"ws://localhost:1","groups":[{"model":"dc-50-1.6","list":true,"ids":"D-1"}]}`, http.StatusOK)
	b.settings("site=Depot&id=D-1", http.StatusConflict)
}
