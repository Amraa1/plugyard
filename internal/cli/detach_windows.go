package cli

// checkFileLimit has nothing to check on Windows, which does not cap the
// number of sockets a process may open in the way Unix systems do.
func checkFileLimit(int) error { return nil }
