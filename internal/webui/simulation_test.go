package webui

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/Amraa1/plugyard/internal/control"
	"github.com/Amraa1/plugyard/internal/ev"
	"github.com/Amraa1/plugyard/internal/store"
)

func TestSavedTagsAndEVs(t *testing.T) {
	b := openTab(t, t.TempDir())
	const van = `{"name":"Van","batteryKwh":100,"soc":35,"targetSoc":80,"maxPowerKw":0,"curve":"dc-fast"}`
	got := b.preferences(http.MethodPatch, `{"tags":[{"name":"Alice","tag":"04A1"}],"evs":[`+van+`]}`, http.StatusOK)
	values := got["values"].(map[string]any)
	expect(t, values["tags"], `[{"name":"Alice","tag":"04A1"}]`)
	expect(t, values["evs"], `[`+van+`]`)

	for _, change := range []string{
		`{"tags":[{"name":"","tag":"04A1"}]}`,
		`{"tags":[{"name":"Alice","tag":""}]}`,
		`{"tags":[{"name":"Alice","tag":"` + strings.Repeat("x", 37) + `"}]}`,
		`{"tags":[{"name":"Alice","tag":"1"},{"name":"Alice","tag":"2"}]}`,
		`{"tags":"Alice"}`,
		`{"evs":[` + strings.Replace(van, "100", "0", 1) + `]}`,
		`{"evs":[` + strings.Replace(van, "35", "120", 1) + `]}`,
		`{"evs":[` + strings.Replace(van, "35", "90", 1) + `]}`,
		`{"evs":[` + strings.Replace(van, `"maxPowerKw":0`, `"maxPowerKw":-1`, 1) + `]}`,
		`{"evs":[` + strings.Replace(van, "dc-fast", "steep", 1) + `]}`,
	} {
		if got := b.preferences(http.MethodPatch, change, http.StatusUnprocessableEntity); got["errors"] == nil {
			t.Errorf("%s: %v", change, got)
		}
	}
	values = b.preferences(http.MethodPatch, `{"tags":null}`, http.StatusOK)["values"].(map[string]any)
	expect(t, values["tags"], `[]`)
	expect(t, values["evs"], `[`+van+`]`)
}

func TestPluggingInAnEV(t *testing.T) {
	var asked control.ExecRequest
	north := &process{name: "North", chargers: twoChargers, exec: func(req control.ExecRequest) []control.ExecResult {
		asked = req
		return []control.ExecResult{{ChargePointID: "CP-1", OK: true, Message: "plugged in"}}
	}}
	b, dir := lifecycleTab(t, north)
	const target = `"chargers":[{"site":"North","id":"CP-1"}],"evse":1,"connector":1`
	b.send("/_ui/chargers/action", `{"action":"plug",`+target+`,"ev":{"batteryKwh":75.5,"soc":10,"targetSoc":80,"maxPowerKw":11,"curve":"dc-fast"}}`, 200)
	if got := ev.Defaults().With(asked.EV); got.BatteryWh != 75500 || got.SoC != 0.1 || got.TargetSoC != 0.8 || got.MaxPowerW != 11000 || got.Curve.Name != "dc-fast" {
		t.Errorf("EV: %+v", got)
	}
	b.send("/_ui/chargers/action", `{"action":"plug",`+target+`,"preset":"compact"}`, 200)
	if asked.EVPreset != "compact" || asked.EV != (ev.Overrides{}) {
		t.Errorf("preset: %+v", asked)
	}
	b.send("/_ui/chargers/action", `{"action":"plug",`+target+`,"ev":{"batteryKwh":0,"soc":10,"targetSoc":80,"curve":"standard"}}`, 400)
	if len(strings.Fields(north.requests())) != 2 {
		t.Errorf("an invalid EV reached the site: %s", north.requests())
	}

	db, err := store.Open(dir, "South")
	if err != nil {
		t.Fatal(err)
	}
	battery := 40000.0
	err = db.Apply(store.Change{Meta: &store.Meta{Name: "South", EVs: map[string]ev.Overrides{"van": {}, "compact": {BatteryWh: &battery}}}})
	db.Close()
	if err != nil {
		t.Fatal(err)
	}
	for site, want := range map[string]string{"South": `["compact","van"]`, "North": `[]`, "Nowhere": `[]`} {
		var got any
		if err := json.NewDecoder(b.do(http.MethodGet, "/_ui/presets?site="+site, "").Body).Decode(&got); err != nil {
			t.Fatal(err)
		}
		expect(t, got, want)
	}
}
