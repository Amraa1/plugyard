package store

import (
	"path/filepath"

	"golang.org/x/sys/windows"
)

// Deny sharing and let Windows remove the lock when the handle closes.
func tryLockDefinitions(dir string) (func(), error) {
	path, err := windows.UTF16PtrFromString(filepath.Join(dir, "definitions.lock"))
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(path, windows.GENERIC_WRITE|windows.DELETE, 0, nil, windows.OPEN_ALWAYS, windows.FILE_FLAG_DELETE_ON_CLOSE, 0)
	if err == windows.ERROR_SHARING_VIOLATION {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return func() { windows.CloseHandle(h) }, nil
}
