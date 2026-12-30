package cli

import (
	"bytes"
	"compress/gzip"
	"io"
	"os"
	"testing"

	"github.com/Amraa1/plugyard/internal/store"
)

// v1.2.0.db.gz was saved by running the Acme Wallbox from testChargerfile
// with --id OLD --name legacy --csms ws://127.0.0.1:1, then stopping OLD.
func TestV120StoppedCharger(t *testing.T) {
	dir := useTempDataDir(t)
	data, err := os.ReadFile("testdata/v1.2.0.db.gz")
	if err != nil {
		t.Fatal(err)
	}
	r, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	db, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(store.Path(dir, "OLD"), db, 0600); err != nil {
		t.Fatal(err)
	}
	if got := mustRun(t, "ps", "-a"); got != "CHARGE POINT ID  NAME    SITE  STATE    CONNECTORS\nOLD              legacy  OLD   stopped  1:idle\n" {
		t.Fatalf("ps -a: %q", got)
	}
	if got := mustRun(t, "site", "ls", "-a", "--format", "json"); got != "{\"site\":\"OLD\",\"status\":\"stopped\",\"chargers\":1,\"csms\":[\"ws://127.0.0.1:1\"]}\n" {
		t.Fatalf("site ls: %q", got)
	}
}
