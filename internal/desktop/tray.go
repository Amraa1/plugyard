//go:build windows || linux

package desktop

import (
	"context"
	"time"

	"fyne.io/systray"
)

// Run shows the tray icon until ctx ends. It must be called from the main
// goroutine. Without a desktop, or a tray on it, it only waits.
func (t Tray) Run(ctx context.Context) {
	if !Available() {
		<-ctx.Done()
		return
	}
	stop := context.AfterFunc(ctx, systray.Quit)
	defer stop()
	systray.Run(func() { t.show(ctx) }, nil)
	<-ctx.Done()
}

func (t Tray) show(ctx context.Context) {
	systray.SetIcon(icon)
	systray.SetTitle("Plugyard")
	systray.SetTooltip("Plugyard")
	systray.SetOnTapped(func() { go t.Open("") })
	open := systray.AddMenuItem("Open Plugyard", "")
	counts := systray.AddMenuItem(t.Counts(), "")
	counts.Disable()
	systray.AddSeparator()
	preferences := systray.AddMenuItem("Preferences", "")
	quit := systray.AddMenuItem("Quit the Web UI (chargers keep running)", "")
	go func() {
		tick := time.NewTicker(10 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-open.ClickedCh:
				t.Open("")
			case <-preferences.ClickedCh:
				t.Open("preferences")
			case <-quit.ClickedCh:
				t.Quit()
			case <-systray.TrayOpenedCh:
				counts.SetTitle(t.Counts())
			case <-tick.C:
				counts.SetTitle(t.Counts())
			}
		}
	}()
}
