//go:build !windows

package uilifecycle

import (
	"errors"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

func unavailable(err error) bool {
	return errors.Is(err, syscall.EADDRINUSE) || errors.Is(err, syscall.EACCES)
}
func makePrivate(path string) error { return os.MkdirAll(path, 0700) }
func private(_ string, info os.FileInfo) bool {
	return info.Mode().Perm()&0077 == 0 && info.Sys().(*syscall.Stat_t).Uid == uint32(os.Geteuid())
}

func tryLock(file *os.File) (bool, error) {
	err := unix.Flock(int(file.Fd()), unix.LOCK_EX|unix.LOCK_NB)
	if err == unix.EWOULDBLOCK {
		return false, nil
	}
	return err == nil, err
}
