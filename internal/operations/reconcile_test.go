package operations

import (
	"regexp"
	"strings"
	"testing"

	"github.com/Amraa1/plugyard/internal/charger"
	"github.com/Amraa1/plugyard/internal/model"
	"github.com/Amraa1/plugyard/internal/store"
)

func TestReconcile(t *testing.T) {
	spec := func(connectors int) store.Spec {
		m := &model.Model{}
		for i := 1; i <= connectors; i++ {
			m.Connectors = append(m.Connectors, model.Connector{ID: i})
		}
		return store.Spec{Model: m}
	}
	ran := &charger.State{}
	have := []store.Charger{
		{ID: "KEEP", Name: "keeper", Spec: spec(1), State: ran},
		{ID: "GROW", Name: "grower", Spec: spec(1), State: ran},
		{ID: "GONE", Name: "leaver", Spec: spec(1), State: ran},
		{ID: "FRESH-GONE", Name: "unused", Spec: spec(1)},
	}
	others := []store.Site{
		{Meta: store.Meta{Name: "depot"}, Chargers: have},
		{Meta: store.Meta{Name: "yard"}, Chargers: []store.Charger{{ID: "Y", Name: "elsewhere", Spec: spec(1)}}},
	}
	want := []Desired{
		{ID: "KEEP", Spec: spec(1)},
		{ID: "GROW", Name: "renamed", Spec: spec(2)},
		{ID: "NEW", Spec: spec(1)},
		{ID: "NAMED", Name: "leaver", Spec: spec(1)},
	}

	p, err := reconcile("depot", want, have, others)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(p.change.Remove, ","); got != "GONE,FRESH-GONE" {
		t.Errorf("Remove = %s", got)
	}
	if got := strings.Join(p.change.Reset, ","); got != "GROW" {
		t.Errorf("Reset = %s", got)
	}
	// Only chargers that would lose state need a yes: not the one that
	// never ran.
	if len(p.confirm) != 2 || p.confirm[0][0] != "GONE" || p.confirm[1][0] != "GROW" {
		t.Errorf("confirm = %v, want GONE and GROW", p.confirm)
	}
	names := map[string]string{}
	for _, c := range p.change.Put {
		names[c.ID] = c.Name
		if !c.Power {
			t.Errorf("%s is not marked to be powered on", c.ID)
		}
	}
	// A kept charger keeps its name, a given name wins, and a name freed by
	// a removed charger can be given again.
	if names["KEEP"] != "keeper" || names["GROW"] != "renamed" || names["NAMED"] != "leaver" {
		t.Errorf("names = %v", names)
	}
	if !regexp.MustCompile(`^[a-z]+_[a-z]+$`).MatchString(names["NEW"]) {
		t.Errorf("the new charger is named %q, want a made-up name", names["NEW"])
	}

	// A name in use, in this site or another, is refused.
	for name, where := range map[string]string{"keeper": "charger KEEP", "elsewhere": "charger Y of site yard"} {
		_, err := reconcile("depot", []Desired{{ID: "KEEP", Spec: spec(1)}, {ID: "X", Name: name, Spec: spec(1)}}, have, others)
		if err == nil || !strings.Contains(err.Error(), "is already used by "+where) {
			t.Errorf("reconcile with the taken name %q returned %v", name, err)
		}
	}
}
