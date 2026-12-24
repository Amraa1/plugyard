package operations_test

import (
	"database/sql"
	"maps"
	"os"
	"testing"

	"github.com/Amraa1/plugyard/internal/operations"
	"github.com/Amraa1/plugyard/internal/store"
)

func TestReadInventorySaved(t *testing.T) {
	dir := socketDir(t)
	for _, name := range []string{"depot", "retired"} {
		db, err := store.Open(dir, name)
		if err != nil {
			t.Fatal(err)
		}
		err = db.Apply(store.Change{Meta: &store.Meta{Name: name, Down: name == "retired"}, Put: []store.Charger{{ID: "CP-1", Name: "staff", Power: true}}})
		db.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
	for name, version := range map[string]string{"old": "1", "future": "999"} {
		db, err := sql.Open("sqlite", store.Path(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		_, err = db.Exec("PRAGMA user_version=" + version)
		db.Close()
		if err != nil {
			t.Fatal(err)
		}
	}
	bad := store.Path(dir, "broken")
	if err := os.WriteFile(bad, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	snapshot := func() map[string]string {
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for _, file := range entries {
			b, err := os.ReadFile(dir + "/" + file.Name())
			if err != nil {
				t.Fatal(err)
			}
			out[file.Name()] = string(b)
		}
		return out
	}
	before := snapshot()
	sites, err := operations.ReadInventory(t.Context())
	if err != nil || len(sites) != 5 {
		t.Fatalf("%+v %v", sites, err)
	}
	after := snapshot()
	if !maps.Equal(after, before) {
		t.Fatal("inventory changed saved files")
	}
	got := map[string]bool{}
	for _, s := range sites {
		got[s.SavedIssue] = true
		if s.Name == "depot" && s.Status == "stopped" && len(s.Chargers) == 1 && s.Chargers[0].ID == "CP-1" && s.Chargers[0].Power != nil && !*s.Chargers[0].Power {
			got["stopped"] = true
		}
		if s.Name == "retired" && s.Status == "down" && len(s.Chargers) == 0 {
			got["down"] = true
		}
	}
	for _, want := range []string{"stopped", "down", "upgrade", "newer", "unreadable"} {
		if !got[want] {
			t.Errorf("missing %s in %+v", want, sites)
		}
	}
}
