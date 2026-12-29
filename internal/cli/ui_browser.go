package cli

import (
	"github.com/Amraa1/plugyard/internal/uilifecycle"
	"github.com/Amraa1/plugyard/internal/webui"
)

func newBrowser(host uilifecycle.Host) uilifecycle.Browser {
	return webui.NewServer(host.Addr, webui.Management(&webui.Preferences{
		Store: host.Preferences, Port: host.Port, PreferredPort: host.PreferredPort,
	}))
}
