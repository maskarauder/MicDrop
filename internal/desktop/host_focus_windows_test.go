// SPDX-License-Identifier: MPL-2.0

package desktop

import (
	"context"
	"errors"
	"testing"
	"time"
	"unsafe"
)

// Dismiss only the error box owned by this fixture, without system key
// input. Stop the watcher before the UI thread tears down its window.
func checkHostErrorFocus(t *testing.T, u *desktopWindow) {
	t.Helper()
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
					postMessage.Call(box, 0x10, 0, 0) // WM_CLOSE
				}
				observed <- false
				return
			case <-ticker.C:
				if box, message := window.dialog(); box != 0 && message == "Start rejected in fixture" {
					if ok, _, _ := postMessage.Call(box, 0x111, boxDismiss, 0); ok != 0 {
						observed <- true
						return
					}
				}
			}
		}
	}()
	u.showErr(errors.New("Start rejected in fixture"))
	close(finished)
	if !<-observed {
		t.Fatal("expected a host error dialog")
	}
}

func TestWindowsHostButtonFocus(t *testing.T) {
	u := newWindowsTestWindow(t)
	u.settings.Notifications = false
	child := func(id int) uintptr { return u.controls[id].handle }
	want := func(stage string, id int) {
		t.Helper()
		if actual, _, _ := getFocus.Call(); actual != child(id) {
			t.Errorf("%s: focus on %d, want %d", stage, u.controlByHandle[actual], id)
		}
	}
	tab := func(id int) {
		t.Helper()
		want("before Tab", idDeviceList)
		msg := windowMessage{Window: child(idDeviceList), Message: 0x100, WParam: 9, LParam: 1} // WM_KEYDOWN, VK_TAB
		isDialogMessage.Call(u.hwnd, uintptr(unsafe.Pointer(&msg)))
		want("after Tab", id)
	}

	// Starting and stopping are both asynchronous. Block the fake backend
	// so that Stop cancels startup before any phone has been listed.
	release := make(chan struct{}, 1)
	u.controller = NewController(Backend{Run: func(ctx context.Context, _ Settings, _ <-chan Command, _ func(Event)) error {
		<-ctx.Done()
		<-release
		return ctx.Err()
	}})
	starting := u.controller
	t.Cleanup(func() {
		close(release)
		<-starting.Stop()
	})
	setFocus.Call(child(idStart))
	u.tick()
	want("editable", idStart)
	checkHostErrorFocus(t, u)
	want("after error", idDeviceList)
	tab(idStart)
	if err := u.controller.Start(Defaults()); err != nil {
		t.Fatal(err)
	}
	u.tick()
	want("starting", idDeviceList)
	if send(child(idDeviceList), 0x18B, 0, 0) != 0 { // LB_GETCOUNT
		t.Fatal("expected an empty device list")
	}
	tab(idStop)
	u.tick()
	want("still starting", idStop)
	send(child(idStop), 0xF5, 0, 0) // BM_CLICK
	if u.controller.Snapshot().Phase != "stopping" {
		t.Fatal("Stop did not cancel startup")
	}
	want("stopping", idDeviceList)
	release <- struct{}{}
	select {
	case <-u.controller.Stop():
	case <-time.After(time.Second):
		t.Fatal("canceled host did not stop")
	}
	u.tick()
	tab(idStart)

	// A failed startup can disable Stop without a Stop command.
	fail := make(chan error, 1)
	u.controller = NewController(Backend{Run: func(ctx context.Context, _ Settings, _ <-chan Command, _ func(Event)) error {
		select {
		case err := <-fail:
			return err
		case <-ctx.Done():
			return ctx.Err()
		}
	}})
	failing := u.controller
	t.Cleanup(func() { <-failing.Stop() })
	if err := u.controller.Start(Defaults()); err != nil {
		t.Fatal(err)
	}
	u.tick()
	tab(idStop)
	fail <- errors.New("fixture startup failed")
	select {
	case <-u.controller.done:
	case <-time.After(time.Second):
		t.Fatal("fake failure did not reach the controller")
	}
	u.tick()
	want("failure", idDeviceList)
	tab(idStart)

	// A tray command uses action without first focusing its button. Keep
	// the user's place when a host starts and stops from another control.
	setFocus.Call(child(idOptions))
	u.controller, _, _ = testController(t, nil)
	u.tick()
	want("tray start", idOptions)
	u.action(idStop)
	<-u.controller.Stop()
	u.tick()
	want("tray stop", idOptions)

	// A modal loop can allow timer ticks. Do not redirect focus behind it.
	setFocus.Call(child(idStart))
	want("before modal", idStart)
	u.modal = true
	u.busy = true
	u.tick()
	if focus, _, _ := getFocus.Call(); focus == child(idDeviceList) {
		t.Error("moved focus during a modal prompt")
	}

	// Windows can retain a child focus handle on a hidden window.
	// Tray actions must never move focus to its invisible device list.
	u.modal, u.busy = false, false
	u.tick()
	showWindow.Call(u.hwnd, 0)
	setFocus.Call(child(idStart))
	want("hidden before tray start", idStart)
	u.controller, _, _ = testController(t, nil)
	u.tick()
	if focus, _, _ := getFocus.Call(); focus == child(idDeviceList) {
		t.Error("moved focus to the hidden device list on tray start")
	}
	setFocus.Call(child(idStop))
	want("hidden before tray stop", idStop)
	u.action(idStop)
	if focus, _, _ := getFocus.Call(); focus == child(idDeviceList) {
		t.Error("moved focus to the hidden device list on tray stop")
	}
	if visible, _, _ := user32.NewProc("IsWindowVisible").Call(u.hwnd); visible != 0 {
		t.Error("tray actions opened the window")
	}
}

func TestWindowsRefreshFocus(t *testing.T) {
	u := newWindowsTestWindow(t)
	child := func(id int) uintptr { return u.controls[id].handle }
	for _, tc := range []struct{ page, refresh, tab int }{
		{0, idRefreshAudio, idAudio},
		{1, idRefreshNetwork, idConnection},
	} {
		u.selectPage(tc.page)
		setFocus.Call(child(tc.refresh))
		if focus, _, _ := getFocus.Call(); focus != child(tc.refresh) {
			t.Fatalf("could not focus Refresh on page %d", tc.page)
		}
		u.busy = true
		u.tick()
		if focus, _, _ := getFocus.Call(); focus != child(tc.tab) || u.page != tc.page {
			t.Errorf("refreshing page %d left focus on %d", tc.page, u.controlByHandle[focus])
		}
		u.busy = false
		u.tick()
		if focus, _, _ := getFocus.Call(); focus != child(tc.tab) || u.page != tc.page {
			t.Errorf("finished refresh of page %d left focus on %d", tc.page, u.controlByHandle[focus])
		}
	}
}
