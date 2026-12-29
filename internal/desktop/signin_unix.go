//go:build !windows

package desktop

import (
	"errors"
	"os"
	"path/filepath"
)

// Clicked is only known on Windows. Elsewhere the launcher of the desktop
// passes the arguments that it needs.
func Clicked() bool { return false }

func (s SignIn) Registered() (bool, error) {
	path, err := registration()
	if err != nil {
		return false, err
	}
	_, err = os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

func (s SignIn) Set(on bool) error {
	path, err := registration()
	if err != nil {
		return err
	}
	if !on {
		if err := os.Remove(path); !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(s.text()), 0o644)
}
