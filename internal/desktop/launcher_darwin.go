package desktop

import (
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"os"
	"path/filepath"
	"strings"
)

func bundle() (string, error) {
	home, err := os.UserHomeDir()
	return filepath.Join(home, "Applications", "Plugyard.app", "Contents"), err
}

// entry is the file that names the program.
func entry() (string, error) {
	dir, err := bundle()
	return filepath.Join(dir, "MacOS", "Plugyard"), err
}

func ownFolders() []string {
	dir, _ := bundle()
	return []string{filepath.Join(dir, "MacOS"), filepath.Join(dir, "Resources"), dir, filepath.Dir(dir)}
}

// files make up an application that starts the program where it is installed.
// Plugyard writes it on the user's own Mac, because macOS refuses to open a
// downloaded application that is not notarized.
func (l Launcher) files() (map[string]launcherFile, error) {
	dir, err := bundle()
	if err != nil {
		return nil, err
	}
	var version bytes.Buffer
	_ = xml.EscapeText(&version, []byte(strings.TrimPrefix(l.Version, "v")))
	plist := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleName</key>
  <string>Plugyard</string>
  <key>CFBundleIdentifier</key>
  <string>` + agent + `</string>
  <key>CFBundleExecutable</key>
  <string>Plugyard</string>
  <key>CFBundleIconFile</key>
  <string>Plugyard</string>
  <key>CFBundlePackageType</key>
  <string>APPL</string>
  <key>CFBundleShortVersionString</key>
  <string>` + version.String() + `</string>
  <key>LSUIElement</key>
  <true/>
</dict>
</plist>
`
	exe := "'" + strings.ReplaceAll(l.Exe, "'", `'\''`) + "'"
	script := `#!/bin/sh
# Opens the Plugyard Web UI, and shows what is wrong if it cannot.
problem="$(` + exe + ` ui --background 2>&1 >/dev/null)" && exit
osascript -e 'on run argv' -e 'display alert "Plugyard could not open" message (item 1 of argv)' -e 'end run' "$problem"
`
	// An .icns file is a list of images, each with its kind and size.
	icns := binary.BigEndian.AppendUint32([]byte("icns"), uint32(16+len(largeIcon)))
	icns = binary.BigEndian.AppendUint32(append(icns, "ic08"...), uint32(8+len(largeIcon)))
	icns = append(icns, largeIcon...)
	return map[string]launcherFile{
		filepath.Join(dir, "Info.plist"):                 {[]byte(plist), 0o644},
		filepath.Join(dir, "MacOS", "Plugyard"):          {[]byte(script), 0o755},
		filepath.Join(dir, "Resources", "Plugyard.icns"): {icns, 0o644},
	}, nil
}
