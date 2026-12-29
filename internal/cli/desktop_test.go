package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Amraa1/plugyard/internal/charger/ocpp16/csmstest"
	"github.com/Amraa1/plugyard/internal/operations"
)

type fakeLauncher struct {
	exe   string
	there *string
}

func (f fakeLauncher) Exists() bool { return *f.there == f.exe }
func (f fakeLauncher) Add() error   { *f.there = f.exe; return nil }
func (f fakeLauncher) Remove() error {
	if f.Exists() {
		*f.there = ""
	}
	return nil
}

// fakeDesktop stands in for the desktop and the PATH of the user. It returns
// the program that the launcher opens.
func fakeDesktop(t *testing.T) *string {
	isolatePath(t)
	there := new(string)
	old := newLauncher
	newLauncher = func(exe string) launcher { return fakeLauncher{exe, there} }
	t.Cleanup(func() { newLauncher = old })
	return there
}

func TestDesktopLauncherComesAndGoes(t *testing.T) {
	useTempDataDir(t)
	exe := fakeProgram(t, "plugyard")
	there := fakeDesktop(t)
	mustRun(t, "desktop", "add")
	if *there != exe {
		t.Fatalf("launcher opens %q, want %q", *there, exe)
	}
	mustRun(t, "desktop", "remove")
	if out := mustRun(t, "desktop", "remove"); *there != "" || !strings.Contains(out, "There is no launcher") || !exists(exe) {
		t.Fatalf("launcher %q, program there %v: %s", *there, exists(exe), out)
	}

	mustRun(t, "desktop", "add")
	if out := mustRun(t, "uninstall", "--yes"); !strings.Contains(out, "  the desktop launcher") || *there != "" {
		t.Fatalf("launcher %q after the uninstall:\n%s", *there, out)
	}
}

func TestDesktopInstallKeepsWhatIsRunning(t *testing.T) {
	dataDir := useTempDataDir(t)
	csms := csmstest.Start(t)
	upDetached(t, csms)
	mustRun(t, "stop", "LOBBY-1")
	mustRun(t, "ui", "--background", "--no-open")
	t.Cleanup(func() { run("ui", "stop") })
	there := fakeDesktop(t)
	fakeProgram(t, "carried")
	parent, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(parent, "It's a folder")
	installed := filepath.Join(folder, "plugyard.exe")
	oldExecutable := operations.Executable
	t.Cleanup(func() { operations.Executable = oldExecutable })

	if out := mustRun(t, "desktop", "install", folder, "--check"); !strings.HasPrefix(out, "Running now: site depot (4 chargers) and the Web UI at ") || exists(folder) {
		t.Fatalf("--check printed %q", out)
	}
	code, _, stderr := run("desktop", "install", folder)
	if code != ExitFailure || !strings.Contains(stderr, "Nothing was changed") || exists(folder) || !strings.Contains(psRow(t, "FAST-01"), "online") {
		t.Fatalf("exit %d: %s", code, stderr)
	}

	// The program carried here cannot run, so nothing comes back on it. That
	// is told, and the installation stands.
	code, out, stderr := run("desktop", "install", folder, "--restart")
	if code != ExitFailure || !strings.Contains(out, "Site depot is stopped\n") || !strings.Contains(stderr, "site depot did not start again") ||
		!strings.Contains(out, "Installed plugyard ") || !exists(installed) || *there != installed {
		t.Fatalf("exit %d, launcher %q\n%s%s", code, *there, out, stderr)
	}

	// Over an earlier version, and with a program that runs.
	if err := os.WriteFile(installed, []byte("the old program"), 0o755); err != nil {
		t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	executablePath = func() (string, error) { return self, nil } // fakeProgram puts it back.
	operations.Executable = oldExecutable
	mustRun(t, "site", "start", "-s", "depot")
	mustRun(t, "stop", "LOBBY-1")
	installed = filepath.Join(folder, "plugyard"+filepath.Ext(self))
	out = mustRun(t, "desktop", "install", folder, "--restart")
	if !strings.Contains(out, "Site depot is running again, in the background, with 4 chargers\n") || *there != installed {
		t.Fatalf("launcher %q\n%s", *there, out)
	}
	mustRun(t, "wait", "FAST-*", "online", "--timeout", "10s")
	if info, err := os.Stat(installed); err != nil || info.Size() < 1000 {
		t.Fatal("the program was not replaced", err)
	}
	if len(dataFiles(dataDir)) == 0 {
		t.Fatal("the saved chargers are gone")
	}
}

// An uninstall knows the program by the full name of its folder. The installer
// can be given another name, such as C:\Users\RUNNER~1.
func TestUninstallFindsWhatWasInstalledUnderAnotherNameOfTheFolder(t *testing.T) {
	useTempDataDir(t)
	there := fakeDesktop(t)
	fakeProgram(t, "the program")
	oldExecutable := operations.Executable
	t.Cleanup(func() { operations.Executable = oldExecutable })
	folder := filepath.Join(t.TempDir(), "a long folder name")
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	mustRun(t, "desktop", "install", filepath.Join(otherName(t, folder), "plugyard"))
	installed, err := filepath.EvalSymlinks(filepath.Join(folder, "plugyard", "plugyard.exe"))
	if err != nil {
		t.Fatal(err)
	}
	if *there != installed {
		t.Errorf("the launcher opens %s, want %s", *there, installed)
	}
	executablePath = func() (string, error) { return installed, nil } // fakeProgram puts it back.
	if out := mustRun(t, "uninstall", "--yes"); !strings.Contains(out, "  the desktop launcher") || *there != "" {
		t.Errorf("launcher %q after the uninstall:\n%s", *there, out)
	}
	if onUserPath(filepath.Dir(installed)) {
		t.Error("the folder is still on the PATH")
	}
}
