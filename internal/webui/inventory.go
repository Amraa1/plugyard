package webui

import (
	"encoding/json"
	"net/http"

	"github.com/Amraa1/plugyard/internal/operations"
)

// Management is mounted only behind Server's browser session checks.
func Management() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /_ui/inventory", func(w http.ResponseWriter, r *http.Request) {
		sites, err := operations.ReadInventory(r.Context())
		if err != nil {
			http.Error(w, "Unable to read the local inventory.", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(sites)
	})
	return mux
}
