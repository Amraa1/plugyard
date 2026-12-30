//go:build !windows

package desktop

import (
	"os"
	"strings"
	"testing"
)

func testSignIn(t *testing.T) SignIn {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", home+"/.config")
	return SignIn{Exe: "/opt/plug & yard/plugyard"}
}

// Removing the file is how these systems turn it off.
func turnOffInSystem(t *testing.T, s SignIn) {
	path, err := registration()
	if err != nil {
		t.Fatal(err)
	}
	text, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(text), "--background") || !strings.Contains(string(text), "--no-open") {
		t.Fatalf("registration %s: %v\n%s", path, err, text)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
}
