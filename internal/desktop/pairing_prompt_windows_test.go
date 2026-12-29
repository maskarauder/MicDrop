// SPDX-License-Identifier: MPL-2.0

package desktop

import (
	"strings"
	"testing"
	"time"
)

// Answer only a native prompt owned by this test window and containing
// its fixture ID. Stop the watcher before the UI thread leaves this check.
func answerWindowsPairingPrompt(t *testing.T, u *desktopWindow, id int, marker string, answer uintptr) {
	t.Helper()
	button := u.controls[id].handle
	if focus, _, _ := getFocus.Call(); focus != button || !themeEnabled(button) {
		t.Fatalf("expected focus on enabled pairing action %d", id)
	}
	window := &installWindow{hwnd: u.hwnd}
	finished := make(chan struct{})
	observed := make(chan bool, 1)
	go func() {
		ticker := time.NewTicker(10 * time.Millisecond)
		defer ticker.Stop()
		deadline := time.NewTimer(5 * time.Second)
		defer deadline.Stop()
		for {
			select {
			case <-finished:
				observed <- false
				return
			case <-deadline.C:
				if box, _ := window.dialog(); box != 0 {
					postMessage.Call(box, 0x111, 7, 0) // WM_COMMAND, IDNO
				}
				observed <- false
				return
			case <-ticker.C:
				if box, message := window.dialog(); box != 0 && strings.Contains(message, marker) {
					if ok, _, _ := postMessage.Call(box, 0x111, answer, 0); ok != 0 {
						observed <- true
						return
					}
				}
			}
		}
	}()
	send(button, 0x100, 32, 1) // WM_KEYDOWN, VK_SPACE
	send(button, 0x101, 32, 0xc0000001)
	close(finished)
	if !<-observed {
		t.Fatalf("expected a confirmation for pairing action %d", id)
	}
}
