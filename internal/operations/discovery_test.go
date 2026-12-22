package operations_test

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"testing"

	"github.com/Amraa1/plugyard/internal/control"
	"github.com/Amraa1/plugyard/internal/datadir"
	"github.com/Amraa1/plugyard/internal/operations"
)

func socketDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "py")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	t.Setenv(datadir.Env, dir)
	return dir
}

func serve(t *testing.T, dir, site string, handler http.HandlerFunc) {
	t.Helper()
	l, err := net.Listen("unix", control.SocketPath(dir, site))
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: handler}
	t.Cleanup(func() { srv.Close() })
	go srv.Serve(l)
}

func TestDiscoveryRejectsIncompatibleSiteBeforeFiltering(t *testing.T) {
	dir := socketDir(t)
	serve(t, dir, "old", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/info" {
			t.Errorf("unexpected request %s", r.URL.Path)
		}
		json.NewEncoder(w).Encode(control.Info{Site: "old", Protocol: control.ProtocolVersion - 1})
	})
	_, err := operations.Open(t.Context(), "other")
	var conflict *operations.Error
	if !errors.As(err, &conflict) || conflict.Kind != operations.VersionConflict || err.Error() != `site "old" is run by a different version of plugyard; use that version to control it` {
		t.Fatalf("discovery: %v", err)
	}
	if err := operations.DownSite(t.Context(), dir, "old", true); !errors.As(err, &conflict) || conflict.Kind != operations.VersionConflict {
		t.Fatalf("down --reset: %v", err)
	}
}
