// SPDX-License-Identifier: MPL-2.0
//go:build windows

package desktop

import "testing"

func TestWindowsLaterBeforeRedraw(t *testing.T) {
	u := newWindowsTestWindow(t)
	u.settings.Notifications = false
	// Keep the stopped fixture's ticks out of the real notification area.
	u.tray, u.trayStatus = true, u.controller.Snapshot().Status
	defer func() { u.tray = false }()
	click := func(id int) { send(u.hwnd, 0x111, uintptr(id), 0) }
	text := func(id int) string { return textAt(u.controls[id].handle) }
	visible := func(id int) bool {
		v, _, _ := user32.NewProc("IsWindowVisible").Call(u.controls[id].handle)
		return v != 0
	}
	checkLaterBeforeRedraw(t, u, click, text, visible)
}
