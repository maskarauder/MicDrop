// SPDX-License-Identifier: MPL-2.0
//go:build !darwin && !linux

package identity

import (
	"errors"
	"io"
	"os"
)

func readIdentityFile(path string, max int64) ([]byte, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, os.ErrNotExist
	}
	if err != nil {
		return nil, ErrUnavailable
	}
	if !info.Mode().IsRegular() || info.Size() > max {
		return nil, ErrInvalid
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, ErrUnavailable
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, max+1))
	if err != nil {
		return nil, ErrUnavailable
	}
	if int64(len(data)) > max {
		return nil, ErrInvalid
	}
	return data, nil
}
