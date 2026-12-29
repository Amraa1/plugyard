package cli

import (
	"context"
	"testing"

	"github.com/Amraa1/plugyard/internal/uilifecycle"
)

// A Web UI that stops right after it started has released its port by the time
// it reports the end, so that the next one can have the same port.
func TestUIStoppedAtOnceReleasesItsPort(t *testing.T) {
	dir := useTempDataDir(t)
	port := portRun(t, 1)
	for i := range 300 {
		ctx, cancel := context.WithCancel(t.Context())
		launch, err := uilifecycle.Open(ctx, dir, port, newBrowser)
		if err != nil {
			t.Fatalf("launch %d: %v", i+1, err)
		}
		cancel()
		if err := <-launch.Done; err != nil {
			t.Fatal(err)
		}
	}
}
