//go:build !windows && !linux

package desktop

import "context"

// Run waits for ctx to end. The menu bar of macOS needs Cocoa, which the
// releases are built without.
func (t Tray) Run(ctx context.Context) { <-ctx.Done() }
