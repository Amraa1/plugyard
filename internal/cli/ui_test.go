package cli

import (
	"bytes"
	"context"
	"net"
	"strings"
	"testing"
	"time"
)

func TestUIOccupiedPort(t *testing.T) {
	listener, err := net.Listen("tcp4", uiAddress)
	if err != nil {
		t.Skipf("cannot reserve UI port: %v", err)
	}
	defer listener.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	var out bytes.Buffer
	if code := RunContext(ctx, []string{"ui"}, &out, &out); code != ExitFailure || !strings.Contains(out.String(), "7455") {
		t.Fatalf("expected runtime failure naming the occupied port, got %d: %s", code, &out)
	}
}
