// SPDX-License-Identifier: MPL-2.0
//go:build darwin || linux

package diagnostics

import (
	"errors"
	"os"
	"syscall"
)

func tryLogLock(file *os.File, how int) error {
	for {
		err := syscall.Flock(int(file.Fd()), how|syscall.LOCK_NB)
		if !errors.Is(err, syscall.EINTR) {
			return err
		}
	}
}

// Protect the writer through Close. Use an exclusive lock on the writable
// handle and a shared lock on the read-only pruning handle. Where flock is
// unsupported, logging continues and the retention worker reports the error.
func protectActiveLog(file *os.File) error {
	err := tryLogLock(file, syscall.LOCK_EX)
	if errors.Is(err, syscall.ENOSYS) || errors.Is(err, syscall.EOPNOTSUPP) || errors.Is(err, syscall.ENOTSUP) {
		return nil
	}
	return err
}

func removeInactiveLog(path string, scanned os.FileInfo) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	if err := tryLogLock(file, syscall.LOCK_SH); err != nil {
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
			return nil // Another host is still writing.
		}
		return err
	}
	opened, err := file.Stat()
	if err != nil {
		return err
	}
	current, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !current.Mode().IsRegular() || !os.SameFile(opened, scanned) || !os.SameFile(opened, current) {
		return nil
	}
	return os.Remove(path)
}
