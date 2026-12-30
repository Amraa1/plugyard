// Package desktop connects Plugyard to the user's desktop: how it was opened,
// the tray icon and launching at sign-in. None of it is needed to run Plugyard.
package desktop

import (
	"os"
	"runtime"
)

// SignIn is the system's own record of whether the Web UI starts when the user
// signs in. Nothing else remembers the choice.
type SignIn struct {
	Exe string // the program to start
}

// signInArgs start the Web UI in the background. They start no site.
var signInArgs = []string{"ui", "--background", "--no-open"}

// Available reports whether there is a desktop to open a browser on.
func Available() bool {
	if os.Getenv("SSH_CONNECTION") != "" {
		return false
	}
	switch runtime.GOOS {
	case "windows", "darwin":
		return true
	default:
		return os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != ""
	}
}

// Tray is what the tray icon shows and does.
type Tray struct {
	// Counts describes the chargers in one line. It is read when needed.
	Counts func() string
	// Open shows a page of the Web UI in the browser.
	Open func(page string)
	Quit func()
}
