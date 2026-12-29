package desktop

import (
	"encoding/xml"
	"os"
	"path/filepath"
	"strings"
)

const agent = "io.github.amraa1.plugyard"

// registration is a launch agent, which macOS reads at the next sign-in.
func registration() (string, error) {
	home, err := os.UserHomeDir()
	return filepath.Join(home, "Library", "LaunchAgents", agent+".plist"), err
}

func (s SignIn) text() string {
	var args strings.Builder
	for _, arg := range append([]string{s.Exe}, signInArgs...) {
		args.WriteString("    <string>")
		_ = xml.EscapeText(&args, []byte(arg))
		args.WriteString("</string>\n")
	}
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key>
  <string>` + agent + `</string>
  <key>ProgramArguments</key>
  <array>
` + args.String() + `  </array>
  <key>RunAtLoad</key>
  <true/>
  <key>AbandonProcessGroup</key>
  <true/>
</dict>
</plist>
`
}
