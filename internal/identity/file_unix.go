// SPDX-License-Identifier: MPL-2.0
//go:build darwin || linux

package identity

import (
	"errors"
	"io"
	"os"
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

// readIdentityFile opens a current-user identity-state file without following
// symlinks or blocking on FIFOs and rejects group/other permissions, matching
// the Unix master-key reader.
func readIdentityFile(path string, max int64) ([]byte, error) {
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
