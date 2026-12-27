// SPDX-License-Identifier: MPL-2.0
//go:build darwin || linux

package identity

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"
)

func openUnixNoFollow(path string, flags int, mode uint32) (int, error) {
	for {
		fd, err := syscall.Open(path, flags|syscall.O_CLOEXEC|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, mode)
		if !errors.Is(err, syscall.EINTR) {
			return fd, err
		}
	}
}

func verifyIdentityDir(dir string) error {
	info, err := os.Lstat(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return os.ErrNotExist
		}
		return ErrUnavailable
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0o077 != 0 || !ok || int(st.Uid) != os.Geteuid() {
		return ErrInvalid
	}
	return nil
}

// readIdentityFile opens a current-user identity-state file without following
// symlinks or blocking on FIFOs and rejects group/other permissions, matching
// the Unix master-key reader.
func readIdentityFile(path string, max int64) ([]byte, error) {
	if err := verifyIdentityDir(filepath.Dir(path)); err != nil {
		return nil, err
	}
	fd, err := openUnixNoFollow(path, syscall.O_RDONLY, 0)
	if err != nil {
		if errors.Is(err, syscall.ENOENT) {
			return nil, os.ErrNotExist
		}
		if errors.Is(err, syscall.ELOOP) {
			return nil, ErrInvalid
		}
		return nil, ErrUnavailable
	}
	file := os.NewFile(uintptr(fd), path)
	defer file.Close()
	var st syscall.Stat_t
	if err := syscall.Fstat(fd, &st); err != nil {
		return nil, ErrUnavailable
	}
	if (st.Mode&syscall.S_IFMT) != syscall.S_IFREG || (st.Mode&0o077) != 0 || int(st.Uid) != os.Geteuid() || st.Size > max {
		return nil, ErrInvalid
	}
	data, err := io.ReadAll(io.LimitReader(file, max+1))
	if err != nil {
		return nil, ErrUnavailable
	}
	if int64(len(data)) > max {
		return nil, ErrInvalid
	}
	return data, nil
}
