package cli

import (
	"net/http"

	"github.com/Amraa1/plugyard/internal/uilifecycle"
	"github.com/Amraa1/plugyard/internal/webui"
)

// The static preview has no management operations or login.
type preview struct {
	http.Handler
	url string
}

func newBrowser(addr string) uilifecycle.Browser {
	return preview{webui.Handler(), "http://" + addr + "/"}
}

func (p preview) URL() string                 { return p.url }
func (p preview) LaunchFile() (string, error) { return p.url, nil }
func (p preview) Close()                      {}
