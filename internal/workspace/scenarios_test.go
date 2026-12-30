package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/Amraa1/plugyard/internal/scenario"
)

func TestScenarioProblemsNameTheLinesTheyAreAbout(t *testing.T) {
	for _, test := range []struct {
		name, text string
		want       []Problem
	}{
		{"valid", "name: a\nsteps:\n  - { at: 0s, charger: A, do: unplug }\n", nil},
		{"several", `name: ""
steps:
  - at: 10m
    charger: A
    do: tap
  - charger: B
    do: jump
  - at: 5m
    charger: "["
    do: unplug
    tag: X
`, []Problem{
			{Line: 1, Message: "name is required"},
			{Line: 3, Message: "step 1: tag is required for tap"},
			{Line: 6, Message: "step 2: at is required: when the step runs, counted from the start, such as 0s, 30s or 10m"},
			{Line: 7, Message: "step 2: do \"jump\" is unknown: want one of plug, unplug, tap, stop-transaction, unlock, fault, clear, offline, online, reboot, fail, stop, start, restart, kill"},
			{Line: 9, Message: "step 3: charger \"[\" is not a valid pattern"},
			{Line: 11, Message: "step 3: tag does not apply to unplug"},
			{Line: 8, Message: "step 3: at 5m0s is earlier than the step before it (10m0s); write the steps in time order"},
		}},
		{"unknown setting", "name: a\nsteps:\n  - at: 0s\n    charger: A\n    do: plug\n    color: red\n", []Problem{{Line: 6, Message: `there is no setting "color"`}}},
		{"wrong form", "name: a\nsteps:\n  - at: 0s\n    charger: A\n    do: plug\n    connector: one\n", []Problem{{Line: 6, Message: `"one" has the wrong form`}}},
		{"empty", "", []Problem{{Line: 1, Message: "the file is empty"}}},
	} {
		if got := CheckScenario(test.text); !reflect.DeepEqual(got, test.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", test.name, got, test.want)
		}
	}
}

func TestANewScenarioIsValidAndTakesNoOthersPlace(t *testing.T) {
	w := Workspace{Root: filepath.Join(t.TempDir(), "Plugyard")}
	if paths, err := w.Scenarios(); err != nil || paths != nil {
		t.Fatalf("%v, %v", paths, err)
	}
	name := `Evening: "rush" #1`
	path, err := w.AddScenario(name, NewScenario(name))
	if err != nil {
		t.Fatal(err)
	}
	s, err := scenario.Load(path)
	if err != nil || s.Name != name || len(s.Steps) == 0 {
		t.Errorf("%+v, %v", s, err)
	}
	if paths, err := w.Scenarios(); err != nil || !reflect.DeepEqual(paths, []string{path}) {
		t.Errorf("%v, %v", paths, err)
	}
	var exists *ExistsError
	if _, err := w.AddScenario(name, []byte("other")); !errors.As(err, &exists) || exists.Path != path {
		t.Errorf("a taken name: %v", err)
	}
}

func TestOnlyAScenarioIsReadAsOne(t *testing.T) {
	dir := t.TempDir()
	for text, want := range map[string]bool{
		"name: a\nsteps: []\n":    true, // It has a mistake to correct.
		"name: a\nchargers: {}\n": false,
		"password: hunter2\n":     false,
		"steps\n":                 false,
		"name: a\nchargers: {}\nsteps: []\ncsms: {}\n": false,
	} {
		path := filepath.Join(dir, "a.yaml")
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadScenario(path); (err == nil) != want {
			t.Errorf("%q: %v", text, err)
		}
	}
}
