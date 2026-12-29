package webui

import (
	"bufio"
	"context"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Amraa1/plugyard/internal/control"
)

// stuck answers like a running site, except that it never starts its stream
// of changes.
type stuck struct{ process }

func (s *stuck) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/v1/events" {
		<-r.Context().Done()
		return
	}
	s.process.ServeHTTP(w, r)
}

func TestASiteWithAStuckStreamDoesNotHideChangesOfOthers(t *testing.T) {
	b, dir := lifecycleTab(t)
	run := func(name string, handler http.Handler) {
		listener, err := net.Listen("unix", control.SocketPath(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		srv := &http.Server{Handler: handler}
		t.Cleanup(func() { srv.Close() })
		go srv.Serve(listener)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	run("Stuck", &stuck{process{name: "Stuck", protocol: control.ProtocolVersion, chargers: `[]`}})
	res := b.do(http.MethodGet, "/_ui/events", "")
	defer context.AfterFunc(ctx, func() { res.Body.Close() })()
	time.AfterFunc(time.Second, func() {
		run("Late", &process{name: "Late", protocol: control.ProtocolVersion, chargers: `[]`})
	})
	for scanner := bufio.NewScanner(res.Body); scanner.Scan(); {
		if strings.Contains(scanner.Text(), `"Late"`) {
			return
		}
	}
	t.Fatal("a site that started later was never shown")
}
