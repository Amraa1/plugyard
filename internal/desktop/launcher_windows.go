package desktop

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

var (
	uninstallKey = `Software\Microsoft\Windows\CurrentVersion\Uninstall\Plugyard`
	startMenu    = func() (string, error) { return windows.KnownFolderPath(windows.FOLDERID_Programs, 0) }
)

// Exists reports whether the launcher opens this program.
func (l Launcher) Exists() bool {
	key, err := registry.OpenKey(registry.CURRENT_USER, uninstallKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer key.Close()
	exe, _, err := key.GetStringValue("DisplayIcon")
	return err == nil && strings.EqualFold(exe, l.Exe)
}

func (l Launcher) Add() error {
	menu, err := startMenu()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(menu, 0o755); err != nil {
		return err
	}
	if err := shortcut(filepath.Join(menu, "Plugyard.lnk"), l.Exe); err != nil {
		return err
	}
	key, _, err := registry.CreateKey(registry.CURRENT_USER, uninstallKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	for name, value := range map[string]string{
		"DisplayName": "Plugyard", "DisplayVersion": strings.TrimPrefix(l.Version, "v"), "Publisher": "Plugyard",
		"DisplayIcon": l.Exe, "InstallLocation": filepath.Dir(l.Exe), "URLInfoAbout": "https://amraa1.github.io/plugyard/",
		"UninstallString": `"` + l.Exe + `" uninstall --pause`,
	} {
		if err := key.SetStringValue(name, value); err != nil {
			return err
		}
	}
	for _, name := range []string{"NoModify", "NoRepair"} {
		if err := key.SetDWordValue(name, 1); err != nil {
			return err
		}
	}
	return nil
}

// shortcut writes a .lnk file with the scripting object of Windows. The paths
// travel as environment variables, so that nothing in them is read as code.
func shortcut(path, exe string) error {
	shell := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	script := `$ErrorActionPreference = 'Stop'
$s = (New-Object -ComObject WScript.Shell).CreateShortcut($env:PLUGYARD_LNK)
$s.TargetPath = $env:PLUGYARD_EXE
$s.WorkingDirectory = [Environment]::GetFolderPath('UserProfile')
$s.Description = 'Simulate EV chargers for testing a CSMS'
$s.Save()`
	cmd := exec.Command(shell, "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.Env = append(os.Environ(), "PLUGYARD_LNK="+path, "PLUGYARD_EXE="+exe)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("cannot create the shortcut %s: %w: %s", path, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// Remove takes the launcher away if it opens this program.
func (l Launcher) Remove() error {
	if !l.Exists() {
		return nil
	}
	menu, err := startMenu()
	if err != nil {
		return err
	}
	if err := os.Remove(filepath.Join(menu, "Plugyard.lnk")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return registry.DeleteKey(registry.CURRENT_USER, uninstallKey)
}

// Forget stops launching this program at sign-in.
func (s SignIn) Forget() error {
	run, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	command, _, err := run.GetStringValue(runValue)
	run.Close()
	if err != nil || !strings.HasPrefix(strings.ToLower(command), strings.ToLower(`"`+s.Exe+`"`)) {
		return nil
	}
	return s.Set(false)
}
