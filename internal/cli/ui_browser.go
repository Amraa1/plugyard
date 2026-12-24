package cli

import (
	"github.com/Amraa1/plugyard/internal/uilifecycle"
	"github.com/Amraa1/plugyard/internal/webui"
)

func newBrowser(addr string) uilifecycle.Browser {
	return webui.NewServer(addr, webui.Management())
}
