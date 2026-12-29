# Commit the compiled Web UI

Both `go install` and `go build .` must produce a complete Plugyard executable without requiring Node.js. Keep the Vite output under `internal/webui/static` in Git so Go can embed the interface, fonts and icons directly. This adds generated files to reviews, so CI rebuilds them from the lockfile and rejects stale output before packaging.
