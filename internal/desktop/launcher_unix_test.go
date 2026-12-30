//go:build !windows

package desktop

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func testLauncher(t *testing.T) Launcher {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", "")
	return Launcher{Exe: filepath.Join(home, "It's a $folder", "plugyard"), Version: "v1.2.3"}
}

func checkLauncher(t *testing.T, l Launcher) {
	files, err := l.files()
	if err != nil {
		t.Fatal(err)
	}
	for path, f := range files {
		got, err := os.ReadFile(path)
		if err != nil || string(got) != string(f.data) || len(got) == 0 {
			t.Errorf("%s: %v", path, err)
		}
		switch {
		case strings.HasSuffix(path, ".plist"):
			if plutil, err := exec.LookPath("plutil"); err == nil {
				if out, err := exec.Command(plutil, "-lint", path).CombinedOutput(); err != nil {
					t.Errorf("%s", out)
				}
			}
		case strings.HasSuffix(path, ".desktop"):
			if check, err := exec.LookPath("desktop-file-validate"); err == nil {
				if out, err := exec.Command(check, path).CombinedOutput(); err != nil {
					t.Errorf("%s", out)
				}
			}
		case strings.HasSuffix(path, "MacOS/Plugyard"):
			if out, err := exec.Command("sh", "-n", path).CombinedOutput(); err != nil {
				t.Errorf("%s", out)
			}
		}
	}
}
