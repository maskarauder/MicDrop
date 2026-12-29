// SPDX-License-Identifier: MPL-2.0

package desktop

import (
	"testing"
	"unsafe"
)

// Use the layout fixture's native controls. No browser, system keys or
// Save/Exit commands. Verify both the first-run path and the way back.
func checkWindowsStoreTabOrder(t *testing.T, u *desktopWindow) {
	t.Helper()
	child := func(id int) uintptr { return u.controls[id].handle }
	focus := user32.NewProc("GetFocus")
	previous := user32.NewProc("GetNextDlgTabItem")
	checkFocus := func(id int) {
		t.Helper()
		if h, _, _ := focus.Call(); h != child(id) {
			t.Fatalf("page %d: focus on %d, want %d", u.page, u.controlByHandle[h], id)
		}
	}
	tab := func(from, to int) {
		t.Helper()
		checkFocus(from)
		msg := windowMessage{Window: child(from), Message: 0x100, WParam: 9, LParam: 1} // WM_KEYDOWN, VK_TAB
		isDialogMessage.Call(u.hwnd, uintptr(unsafe.Pointer(&msg)))
		checkFocus(to)
		if back, _, _ := previous.Call(u.hwnd, child(to), 1); back != child(from) {
			t.Errorf("reverse tab order from %d led to %d, want %d", to, u.controlByHandle[back], from)
		}
	}
	alt := func(key rune) {
		f, _, _ := focus.Call()
		msg := windowMessage{Window: f, Message: 0x106, WParam: uintptr(key), LParam: 1<<29 | 1} // WM_SYSCHAR
		isDialogMessage.Call(u.hwnd, uintptr(unsafe.Pointer(&msg)))
	}

	// Leave the port unfinished. Opening the store should neither try to
	// save the draft nor send focus to a footer button ahead of the stores.
	port := textAt(child(idPort))
	defer setText(child(idPort), port)
	u.selectPage(1)
	setText(child(idPort), "")
	setFocus.Call(child(idPort))
	alt('o')
	tab(idOptions, idGetApp)
	send(child(idGetApp), 0x100, 32, 1) // WM_KEYDOWN, VK_SPACE
	send(child(idGetApp), 0x101, 32, 0xc0000001)
	if u.page != storePage {
		t.Fatal("Space did not open Get phone app")
	}
	tab(idGetApp, idPlayStore)
	tab(idPlayStore, idAppleStore)
	tab(idAppleStore, idSave)
	tab(idSave, idLogs)
	tab(idLogs, idExit)
	alt('c')
	if u.page != 1 || textAt(child(idPort)) != "" {
		t.Fatal("returning to Connection lost the unfinished port")
	}
	for _, tc := range []struct{ page, first int }{
		{0, idCapture}, {1, idNetwork}, {3, idStartup},
	} {
		u.selectPage(tc.page)
		setFocus.Call(child(idGetApp))
		tab(idGetApp, tc.first)
	}

	u.busy = true
	u.tick()
	u.selectPage(storePage)
	setFocus.Call(child(idAppleStore))
	tab(idAppleStore, idLogs) // Save is currently disabled.
	u.busy = false
	u.tick()
}
