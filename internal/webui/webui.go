// Package webui serves the bundled browser interface independently of the site API.
package webui

import (
	"bytes"
	"embed"
	"html"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Amraa1/plugyard/internal/buildinfo"
)

//go:embed static
var assets embed.FS

// pages are the addresses the interface gives its pages. Keep them in step with
// the routes in ui/src/router.tsx.
var pages = map[string]bool{"/": true, "/chargers": true, "/create": true, "/create-site": true, "/first-charge": true, "/logs": true, "/files": true, "/models": true, "/scenarios": true, "/preferences": true, "/help": true}

// isPage also accepts the address of one charger, /chargers/{site}/{ID}. Both
// may contain an escaped slash.
func isPage(u *url.URL) bool {
	if pages[u.Path] {
		return true
	}
	rest, ok := strings.CutPrefix(u.EscapedPath(), "/chargers/")
	site, id, both := strings.Cut(rest, "/")
	return ok && both && site != "" && id != "" && !strings.Contains(id, "/")
}

// Handler serves only the index, at each page's address, and its bundled
// resources.
func Handler() http.Handler {
	index, err := assets.ReadFile("static/index.html")
	if err != nil {
		panic(err)
	}
	index = bytes.ReplaceAll(index, []byte("PLUGYARD_VERSION"), []byte(html.EscapeString(buildinfo.Version())))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if r.Method != "GET" && r.Method != "HEAD" {
			w.Header().Set("Allow", "GET, HEAD")
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if isPage(r.URL) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Cache-Control", "no-store")
			w.Write(index)
			return
		}
		name := "static" + r.URL.Path
		if !strings.HasPrefix(r.URL.Path, "/assets/") && r.URL.Path != "/licenses.txt" {
			http.NotFound(w, r)
			return
		}
		data, err := assets.ReadFile(name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(data))
	})
}
