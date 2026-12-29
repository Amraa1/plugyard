//go:build !windows

package desktop

import (
	"bytes"
	_ "embed"
	"errors"
	"os"
	"path/filepath"
)

//go:embed icon-256.png
var largeIcon []byte

type launcherFile struct {
	data []byte
	mode os.FileMode
}

// Exists reports whether the launcher opens this program.
func (l Launcher) Exists() bool {
	path, err := entry()
	if err != nil {
		return false
	}
	files, err := l.files()
	if err != nil {
		return false
	}
	got, err := os.ReadFile(path)
	return err == nil && bytes.Equal(got, files[path].data)
}

func (l Launcher) Add() error {
	files, err := l.files()
	if err != nil {
		return err
	}
	for path, f := range files {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, f.data, f.mode); err != nil {
			return err
		}
	}
	return nil
}

// Remove takes the launcher away if it opens this program.
func (l Launcher) Remove() error {
	if !l.Exists() {
		return nil
	}
	files, err := l.files()
	if err != nil {
		return err
	}
	for path := range files {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	for _, dir := range ownFolders() {
		_ = os.Remove(dir) // Only when nothing else is in it.
	}
	return nil
}

// Forget stops launching this program at sign-in.
func (s SignIn) Forget() error {
	path, err := registration()
	if err != nil {
		return err
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != s.text() {
		return nil
	}
	return s.Set(false)
}
