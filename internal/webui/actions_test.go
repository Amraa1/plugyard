package webui

import (
	"net/http"
	"testing"
	"time"

	"github.com/Amraa1/plugyard/internal/control"
)

func TestActionsReachOneConnectorOfTheNamedCharger(t *testing.T) {
	north := &process{name: "North", chargers: twoChargers, exec: func(control.ExecRequest) []control.ExecResult {
		return []control.ExecResult{{ChargePointID: "CP-1", OK: true, Message: "EV plugged in (60 kWh, 20%)"}}
	}}
	south := &process{name: "South", chargers: twoChargers}
	b, _ := lifecycleTab(t, north, south)

	got := b.send("/_ui/chargers/action",
		`{"action":"plug","chargers":[{"site":"North","id":"CP-1"}],"evse":2,"connector":1}`, http.StatusOK)
	expect(t, got["results"], `[{"site":"North","id":"CP-1","outcome":"succeeded","message":"EV plugged in (60 kWh, 20%)"}]`)
	if north.requests() != "plug:CP-1:2/1:" || south.requests() != "" {
		t.Errorf("North was asked %q, South %q", north.requests(), south.requests())
	}
}

func TestInterruptionsKeepTheirDetails(t *testing.T) {
	var asked control.ExecRequest
	north := &process{name: "North", chargers: twoChargers, exec: func(req control.ExecRequest) []control.ExecResult {
		asked = req
		return []control.ExecResult{{ChargePointID: "CP-1", OK: true, Message: "done"}}
	}}
	b, _ := lifecycleTab(t, north)
	const target = `"chargers":[{"site":"North","id":"CP-1"}]`
	b.send("/_ui/chargers/action", `{"action":"offline","seconds":90,`+target+`}`, http.StatusOK)
	if asked.Action != control.ActionOffline || asked.For != 90*time.Second {
		t.Errorf("offline: %+v", asked)
	}
	b.send("/_ui/chargers/action", `{"action":"fail","fail":"upload",`+target+`}`, http.StatusOK)
	if asked.Action != control.ActionFail || asked.Fail != "upload" {
		t.Errorf("fail: %+v", asked)
	}
	b.send("/_ui/chargers/action",
		`{"action":"fault","fault":{"kind":"other","info":"RCD","vendorCode":"E42","stopsCharging":false},"evse":2,"connector":1,`+target+`}`, http.StatusOK)
	if f := asked.Fault; f.Kind != "other" || f.Info != "RCD" || f.VendorCode != "E42" || f.StopsCharging == nil || *f.StopsCharging || asked.EVSE != 2 {
		t.Errorf("fault: %+v", asked)
	}
}

func TestActionsReportEveryTargetOnItsOwn(t *testing.T) {
	const chargers = `[{"site":"%[1]s","chargePointId":"CP-1","powered":true},{"site":"%[1]s","chargePointId":"CP-2","powered":true},{"site":"%[1]s","chargePointId":"CP-3"}]`
	north := &process{name: "North", chargers: chargers, exec: func(control.ExecRequest) []control.ExecResult {
		return []control.ExecResult{{ChargePointID: "CP-1", OK: true, Message: "plugged in"}, {ChargePointID: "CP-2", Message: "an EV is already plugged in"}}
	}}
	b, _ := lifecycleTab(t, north)
	got := b.send("/_ui/chargers/action", `{"action":"plug","evse":1,"connector":1,"chargers":[
		{"site":"North","id":"CP-1"},{"site":"North","id":"CP-2"},{"site":"North","id":"CP-3"},{"site":"South","id":"CP-4"}]}`, http.StatusOK)
	expect(t, got["results"], `[
		{"site":"North","id":"CP-1","outcome":"succeeded","message":"plugged in"},
		{"site":"North","id":"CP-2","outcome":"rejected","message":"an EV is already plugged in"},
		{"site":"North","id":"CP-3","outcome":"rejected","message":"charger \"CP-3\" of site \"North\" is stopped"},
		{"site":"South","id":"CP-4","outcome":"rejected","message":"site \"South\" has no charger \"CP-4\""}]`)
	if north.requests() != "plug:CP-1+CP-2:1/1:" {
		t.Errorf("asked %q", north.requests())
	}
}

// A CSMS that refuses a tag did answer, unlike a charger that could not ask.
func TestARefusedTagIsNotAFailedDelivery(t *testing.T) {
	for _, test := range []struct {
		reply   control.ExecResult
		outcome string
	}{
		{control.ExecResult{OK: true, Message: "tag rejected by the CSMS (Invalid)"}, "refused"},
		{control.ExecResult{OK: true, Message: "tag rejected by the CSMS (Blocked), transaction continues"}, "refused"},
		{control.ExecResult{Message: "the CSMS refused the tag: Invalid"}, "refused"},
		{control.ExecResult{Message: "the CSMS is offline"}, "rejected"},
		{control.ExecResult{OK: true, Message: "authorized"}, "succeeded"},
	} {
		north := &process{name: "North", chargers: twoChargers, exec: func(control.ExecRequest) []control.ExecResult {
			test.reply.ChargePointID = "CP-1"
			return []control.ExecResult{test.reply}
		}}
		b, _ := lifecycleTab(t, north)
		got := b.send("/_ui/chargers/action",
			`{"action":"tap","tag":"04A1","chargers":[{"site":"North","id":"CP-1"}],"evse":1,"connector":1}`, http.StatusOK)
		if outcome := got["results"].([]any)[0].(map[string]any)["outcome"]; outcome != test.outcome {
			t.Errorf("%s: %v, want %s", test.reply.Message, outcome, test.outcome)
		}
		if north.requests() != "tap:CP-1:1/1:04A1" {
			t.Errorf("asked %q", north.requests())
		}
	}
}

func TestActionRefusals(t *testing.T) {
	north := &process{name: "North", chargers: twoChargers}
	b, _ := lifecycleTab(t, north)
	for _, test := range []struct {
		body, kind string
		status     int
	}{
		{`{"action":"plug","chargers":[{"site":"North","id":"CP-*"}]}`, "not_found", 404},
		{`{"action":"plug","chargers":[{"site":"South","id":"CP-1"}]}`, "not_found", 404},
		{`{"action":"plug","chargers":[]}`, "invalid_request", 400},
		{`{"action":"explode","chargers":[{"site":"North","id":"CP-1"}]}`, "invalid_request", 400},
		{`{"action":"plug","chargers":[{"site":"North","id":"CP-1"}],"evse":-1}`, "invalid_request", 400},
	} {
		if got := b.send("/_ui/chargers/action", test.body, test.status); got["kind"] != test.kind || got["message"] == "" {
			t.Errorf("%s: %v, want kind %s", test.body, got, test.kind)
		}
	}
	if north.requests() != "" {
		t.Errorf("a refused request reached the site: %s", north.requests())
	}
}
