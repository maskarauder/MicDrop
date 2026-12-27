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

// An entry can change after Lstat. Never follow a replacement symlink
// or wait for a writer if a FIFO appears in place of a log.
func openLogForRetention(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
}

func removeInactiveLog(path string, scanned os.FileInfo) error {
	file, err := openLogForRetention(path)
	if errors.Is(err, syscall.ELOOP) {
		return nil // The final component is now a symlink.
	}
	if err != nil {
		return err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil {
		return err
	}
	if !opened.Mode().IsRegular() || !os.SameFile(opened, scanned) {
		return nil
	}
	if err := tryLogLock(file, syscall.LOCK_SH); err != nil {
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
			return nil // Another host is still writing.
		}
		return err
	}
	// A writer may have finished between the scan and our shared lock.
	opened, err = file.Stat()
	if err != nil {
		return err
	}
	if !unchangedLog(scanned, opened) {
		return nil
	}
	current, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !unchangedLog(opened, current) {
		return nil
	}
	return os.Remove(path)
}
