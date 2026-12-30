package cli

import (
	"os"

	"github.com/Amraa1/plugyard/internal/datadir"
	"github.com/Amraa1/plugyard/internal/desktop"
	"github.com/Amraa1/plugyard/internal/uilifecycle"
	"github.com/Amraa1/plugyard/internal/webui"
)

func newBrowser(host uilifecycle.Host) uilifecycle.Browser {
	prefs := &webui.Preferences{
		Store: host.Preferences, Port: host.Port, PreferredPort: host.PreferredPort, Quit: host.Quit,
	}
	// The system starts the Web UI without this variable, so it would open
	// another environment.
	if os.Getenv(datadir.Env) == "" {
		if exe, err := executablePath(); err == nil {
			prefs.SignIn = desktop.SignIn{Exe: exe}
		}
	}
	return webui.NewServer(host.Addr, webui.Management(prefs))
}
