// SPDX-License-Identifier: MPL-2.0
//go:build windows

package i18n

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var procGetUserPreferredUILanguages = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetUserPreferredUILanguages")

func systemPreferredLanguages() []string {
	const muiLanguageName = 0x8
	var numLangs, bufLen uint32
	r, _, _ := procGetUserPreferredUILanguages.Call(
		muiLanguageName,
		uintptr(unsafe.Pointer(&numLangs)),
		0,
		uintptr(unsafe.Pointer(&bufLen)),
	)
	if r == 0 || bufLen == 0 || bufLen > 4096 {
		return nil
	}
	buf := make([]uint16, bufLen)
	r, _, _ = procGetUserPreferredUILanguages.Call(
		muiLanguageName,
		uintptr(unsafe.Pointer(&numLangs)),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&bufLen)),
	)
	if r == 0 {
		return nil
	}
	return splitUTF16MultiSZ(buf)
}

func splitUTF16MultiSZ(buf []uint16) []string {
	var out []string
	start := 0
	for i, v := range buf {
		if v != 0 {
			continue
		}
		if i == start {
			break
		}
		out = append(out, windows.UTF16ToString(buf[start:i]))
		start = i + 1
	}
	return out
}
