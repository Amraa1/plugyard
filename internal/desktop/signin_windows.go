package desktop

import (
	"errors"
	"strings"

	"github.com/inconshreveable/mousetrap"
	"golang.org/x/sys/windows/registry"
)

// Windows starts what Run names. Task Manager and Settings keep the entry when
// the user turns it off, and note that under StartupApproved.
var (
	runKey      = `Software\Microsoft\Windows\CurrentVersion\Run`
	approvedKey = `Software\Microsoft\Windows\CurrentVersion\Explorer\StartupApproved\Run`
)

const runValue = "Plugyard"

// Clicked reports whether the user opened the program from Explorer or the
// Start menu, and not from a terminal.
func Clicked() bool { return mousetrap.StartedByExplorer() }

func (s SignIn) Registered() (bool, error) {
	run, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	defer run.Close()
	if _, _, err := run.GetStringValue(runValue); err != nil {
		if errors.Is(err, registry.ErrNotExist) {
			err = nil
		}
		return false, err
	}
	approved, err := registry.OpenKey(registry.CURRENT_USER, approvedKey, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	defer approved.Close()
	state, _, err := approved.GetBinaryValue(runValue)
	if errors.Is(err, registry.ErrNotExist) {
		return true, nil
	}
	// An odd first byte means disabled.
	return err == nil && (len(state) == 0 || state[0]&1 == 0), err
}

func (s SignIn) Set(on bool) error {
	if on {
		run, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
		if err != nil {
			return err
		}
		defer run.Close()
		if err := run.SetStringValue(runValue, `"`+s.Exe+`" `+strings.Join(signInArgs, " ")); err != nil {
			return err
		}
	} else if err := deleteValue(runKey); err != nil {
		return err
	}
	return deleteValue(approvedKey)
}

func deleteValue(path string) error {
	key, err := registry.OpenKey(registry.CURRENT_USER, path, registry.SET_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer key.Close()
	if err := key.DeleteValue(runValue); !errors.Is(err, registry.ErrNotExist) {
		return err
	}
	return nil
}
