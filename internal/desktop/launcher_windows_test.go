package desktop

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows/registry"
)

func testLauncher(t *testing.T) Launcher {
	oldKey, oldMenu := uninstallKey, startMenu
	uninstallKey = `Software\PlugyardLauncherTest`
	menu := filepath.Join(t.TempDir(), "Start 'Menu' ü")
	startMenu = func() (string, error) { return menu, nil }
	t.Cleanup(func() {
		_ = registry.DeleteKey(registry.CURRENT_USER, uninstallKey)
		uninstallKey, startMenu = oldKey, oldMenu
	})
	return Launcher{Exe: filepath.Join(t.TempDir(), "It's a folder ü", "plugyard.exe"), Version: "v1.2.3"}
}

func checkLauncher(t *testing.T, l Launcher) {
	menu, _ := startMenu()
	if info, err := os.Stat(filepath.Join(menu, "Plugyard.lnk")); err != nil || info.Size() == 0 {
		t.Fatal("no shortcut", err)
	}
	key, err := registry.OpenKey(registry.CURRENT_USER, uninstallKey, registry.QUERY_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	defer key.Close()
	for name, want := range map[string]string{
		"DisplayName": "Plugyard", "DisplayVersion": "1.2.3", "DisplayIcon": l.Exe,
		"UninstallString": `"` + l.Exe + `" uninstall --pause`,
	} {
		if got, _, err := key.GetStringValue(name); got != want || err != nil {
			t.Errorf("%s = %q, %v; want %q", name, got, err, want)
		}
	}
}
