package webui

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/Amraa1/plugyard/internal/store"
)

const mixedSite = `{"name":"Depot","csmsUrl":"ws://localhost:1/ocpp","speed":"2","groups":[
	{"model":"dc-50-1.6","id":"FAST-{n:03}","count":"20"},
	{"model":"ac-22-2.0.1","list":true,"ids":"WALL-A"}]}`

func TestSitePreviewExpandsWithoutSaving(t *testing.T) {
	b, dir := lifecycleTab(t)
	got := b.send("/_ui/sites/preview", mixedSite, http.StatusOK)
	expect(t, got, `{"errors":{},"groups":[{"count":20,"first":["FAST-001","FAST-002","FAST-003"],"last":"FAST-020"},{"count":1,"first":["WALL-A"],"last":""}],"total":21}`)
	if store.Exists(dir, "Depot") {
		t.Error("the preview saved the site")
	}
	for _, test := range []struct{ groups, want string }{
		{`{"id":"A-{n}","count":"3"},{"list":true,"ids":"B, A-2"}`, `{"groups.1.ids":"A-2 is already used by group 1"}`},
		{`{"list":true,"ids":"A\nA"}`, `{"groups.0.ids":"A is already used by group 1"}`},
		{`{"id":"A-{n}","count":"1000000000"}`, `{"groups.0.count":"count"}`},
		{`{"id":"A-{n}","count":"6000"},{"id":"B-{n}","count":"6000"}`, `{"groups.1.id":"tooMany"}`},
		{`{"id":"A-{n}","count":"2","from":"-1"}`, `{"groups.0.from":"from"}`},
		{`{"id":"","count":"2"},{"list":true,"ids":" , "}`, `{"groups.0.id":"required","groups.1.ids":"required"}`},
	} {
		got := b.send("/_ui/sites/preview", `{"groups":[`+test.groups+`]}`, http.StatusOK)
		expect(t, got["errors"], test.want)
	}
	// The simulator's own words explain a template.
	got = b.send("/_ui/sites/preview", `{"groups":[{"id":"A","count":"2"}]}`, http.StatusOK)
	if text := fmt.Sprint(got["errors"]); !strings.Contains(text, "add {n} to the template") {
		t.Error(text)
	}
}

func TestCreatingASiteWithMixedProtocols(t *testing.T) {
	b, dir := lifecycleTab(t)
	b.send("/_ui/sites", strings.Replace(mixedSite, "WALL-A", "FAST-007", 1), http.StatusUnprocessableEntity)
	expect(t, b.send("/_ui/sites", `{"groups":[]}`, http.StatusUnprocessableEntity)["errors"],
		`{"csmsUrl":"required","groups":"required","name":"required"}`)
	if store.Exists(dir, "Depot") {
		t.Fatal("an invalid site was saved")
	}
	if got := b.send("/_ui/sites", mixedSite, http.StatusOK); got["result"] != "created" {
		t.Fatalf("%v", got)
	}
	saved, issue := store.Observe(t.Context(), store.Path(dir, "Depot"))
	if issue != "" || saved.Meta.Implicit || saved.Meta.Speed != 2 || len(saved.Chargers) != 21 {
		t.Fatalf("%s %+v, %d chargers", issue, saved.Meta, len(saved.Chargers))
	}
	protocols := map[string]int{}
	for _, c := range saved.Chargers {
		protocols[c.Spec.Model.OCPPVersion()]++
		if c.Power || c.Name == "" {
			t.Errorf("%s: power %v, name %q", c.ID, c.Power, c.Name)
		}
	}
	if protocols["1.6"] != 20 || protocols["2.0.1"] != 1 {
		t.Errorf("protocols %v", protocols)
	}
	// A repeated request finds the site, and another one does not change it.
	if got := b.send("/_ui/sites", mixedSite, http.StatusOK); got["result"] != "existing" {
		t.Errorf("%v", got)
	}
	b.send("/_ui/sites", strings.Replace(mixedSite, `"20"`, `"21"`, 1), http.StatusConflict)
}
