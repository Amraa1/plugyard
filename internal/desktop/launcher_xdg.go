//go:build !windows && !darwin

package desktop

import (
	"os"
	"path/filepath"
)

func dataHome() (string, error) {
	if dir := os.Getenv("XDG_DATA_HOME"); filepath.IsAbs(dir) {
		return dir, nil
	}
	home, err := os.UserHomeDir()
	return filepath.Join(home, ".local", "share"), err
}

// entry is the file that names the program.
func entry() (string, error) {
	dir, err := dataHome()
	return filepath.Join(dir, "applications", "plugyard.desktop"), err
}

func ownFolders() []string { return nil }

func (l Launcher) files() (map[string]launcherFile, error) {
	dir, err := dataHome()
	if err != nil {
		return nil, err
	}
	return map[string]launcherFile{
		filepath.Join(dir, "applications", "plugyard.desktop"):                    {[]byte(desktopEntry(l.Exe, []string{"ui", "--background"}) + "Categories=Development;\n"), 0o644},
		filepath.Join(dir, "icons", "hicolor", "256x256", "apps", "plugyard.png"): {largeIcon, 0o644},
	}, nil
}
