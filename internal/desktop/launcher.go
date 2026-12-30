package desktop

// Launcher is how the desktop offers Plugyard: a Start menu shortcut and an
// entry under Installed apps on Windows, an application on macOS and a menu
// entry on Linux. It belongs to one program and names its path.
type Launcher struct {
	Exe, Version string
}
