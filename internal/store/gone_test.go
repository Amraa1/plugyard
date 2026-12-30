package store

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// A site can be deleted between finding its file and opening it. Reading must
// not bring it back as an empty file, which would fail every later command.
func TestReadingADeletedSiteDoesNotCreateIt(t *testing.T) {
	// The path has characters that mean something in a URI.
	dir := filepath.Join(t.TempDir(), "It's 100% a #folder ü")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	st, err := openFile(Path(dir, "gone"), "")
	if !errors.Is(err, os.ErrNotExist) {
		t.Errorf("opening a deleted site = %v, want %v", err, os.ErrNotExist)
	}
	if st != nil {
		st.Close()
	}
	if left, err := os.ReadDir(dir); err != nil || len(left) != 0 {
		t.Errorf("reading left %v behind, %v", left, err)
	}
}

// Earlier versions could leave a file without a site behind, and a site that
// is being created has one for a moment.
func TestAFileWithoutASiteIsNoSite(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "It's 100% a #folder ü")
	depot, err := Open(dir, "depot")
	if err != nil {
		t.Fatal(err)
	}
	defer depot.Close()
	empty, err := open(Path(dir, "empty"), Path(dir, "empty"))
	if err != nil {
		t.Fatal(err)
	}
	empty.Close()

	sites, err := All(dir)
	if err != nil || len(sites) != 1 || sites[0].Meta.Name != "depot" {
		t.Fatalf("All = %+v, %v; want depot alone", sites, err)
	}
	if st, err := OpenExisting(dir, "empty"); !errors.Is(err, ErrNoSite) {
		t.Errorf("OpenExisting = %v, want %v", err, ErrNoSite)
		if st != nil {
			st.Close()
		}
	}
	// Its name can be used again.
	st, err := Open(dir, "empty")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if meta, err := st.Meta(); err != nil || meta.Name != "empty" {
		t.Errorf("Meta = %+v, %v", meta, err)
	}
}
