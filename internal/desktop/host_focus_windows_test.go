// SPDX-License-Identifier: MPL-2.0

package desktop

import (
	"context"
	"errors"
	"testing"
	"time"
	"unsafe"
)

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
	// A rejected Start opens a modal error on the UI thread. Dismiss
	// only a dialog owned by this fixture, without sending keyboard input.
	window := &installWindow{hwnd: u.hwnd}
	done := make(chan struct{})
	defer close(done)
	go func() {
		for {
			select {
			case <-done:
				return
			case <-time.After(10 * time.Millisecond):
				if box, message := window.dialog(); box != 0 && message != "" {
					postMessage.Call(box, 0x111, boxDismiss, 0)
				}
			}
		}
	}()
	u.showErr(errors.New("Start rejected in fixture"))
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
