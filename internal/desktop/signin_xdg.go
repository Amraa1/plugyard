//go:build !windows && !darwin

package desktop

import (
	"os"
	"path/filepath"
	"strings"
)

// registration is an entry of the XDG autostart folder.
func registration() (string, error) {
	config, err := os.UserConfigDir()
	return filepath.Join(config, "autostart", "plugyard.desktop"), err
}

func (s SignIn) text() string { return desktopEntry(s.Exe, signInArgs) }

func desktopEntry(exe string, args []string) string {
	// The quoting rules of the Exec key, then those of a string value.
	exe = strings.NewReplacer(`\`, `\\\\`, `"`, `\\"`, "`", "\\\\`", `$`, `\\$`, `%`, `%%`).Replace(exe)
	return "[Desktop Entry]\nType=Application\nName=Plugyard\nComment=Simulate EV chargers for testing a CSMS\n" +
		`Exec="` + exe + `" ` + strings.Join(args, " ") + "\nIcon=plugyard\nTerminal=false\n"
}
