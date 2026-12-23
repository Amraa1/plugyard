package cli

import (
	"bytes"
	"net"
	"strings"
	"testing"
)

func TestUIOccupiedPort(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:7455")
	if err != nil {
		t.Skipf("cannot reserve UI port: %v", err)
	}
	defer listener.Close()
	var out bytes.Buffer
	if code := Run([]string{"ui"}, &out, &out); code != ExitFailure || !strings.Contains(out.String(), "7455") {
		t.Fatalf("expected runtime failure naming the occupied port, got %d: %s", code, &out)
	}
}
