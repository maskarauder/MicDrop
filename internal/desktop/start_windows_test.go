// SPDX-License-Identifier: MPL-2.0

package desktop

import (
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// The default preview was valid when the window opened. Selecting the same
// device as the phone mic destination would feed the audio back into itself.
func TestWindowsStartChecksCurrentDefaultBeforeSaving(t *testing.T) {
	var changed atomic.Bool
	w := installWindowWithDevices(t, func() ([]AudioDevice, error) {
		afterRefresh := changed.Load()
		return []AudioDevice{
			{ID: "cable", Name: "Cable", Default: afterRefresh},
			{ID: "speaker", Name: "Speakers", Default: !afterRefresh},
		}, nil
	})
	send(w.hwnd, 0x111, uintptr(idStop), 0)
	w.status("Stopped")
	w.wait("editable host settings", func() bool { return themeEnabled(w.child(idStart)) })
	changed.Store(true)
	setText(w.child(idPort), "9876")
	send(w.child(idCheckUpdates), 0xF5, 0, 0)
	send(w.child(idCapture), 0x14E, 0, 0)
	send(w.child(idMicrophone), 0x14E, 1, 0)
	postMessage.Call(w.hwnd, 0x111, uintptr(idStart), 0)
	w.wait("a conflicting default to be rejected", func() bool {
		select {
		case <-w.runs:
			saved, err := LoadSettings(w.directory)
			t.Fatalf("Start used the conflicting draft, saved port=%d, update checks=%v, err=%v", saved.Port, saved.CheckUpdates, err)
		default:
		}
		d, msg := w.dialog()
		// The dialog can appear before Windows creates its Static labels.
		if d == 0 || !strings.Contains(msg, "default") || !strings.Contains(msg, "Disabled") {
			return false
		}
		w.press(d, boxDismiss)
		return true
	})
	w.wait("editable controls after conflict", func() bool { return themeEnabled(w.child(idStart)) })
	if got, err := LoadSettings(w.directory); err != nil || !got.Equal(w.first) {
		t.Fatalf("conflict saved the draft: %+v, %v", got, err)
	}
	if textAt(w.child(idPort)) != "9876" || checked(w.child(idCheckUpdates)) || send(w.child(idMicrophone), 0x147, 0, 0) != 1 {
		t.Fatal("rejected Start lost the draft")
	}
	send(w.child(idMicrophone), 0x14E, 0, 0)
	send(w.hwnd, 0x111, uintptr(idStart), 0)
	if next := w.nextRun(); next.Port != 9876 || next.CheckUpdates || next.MicrophoneDevice != "" {
		t.Fatal("corrected Start lost the draft", next)
	}
}

func TestWindowsStartCanStopDuringDeviceCheck(t *testing.T) {
	testWindowsCancelDeviceCheck(t, false)
}

func TestWindowsStartCanceledOnSessionEndRequest(t *testing.T) {
	testWindowsCancelDeviceCheck(t, true)
}

func testWindowsCancelDeviceCheck(t *testing.T, logoff bool) {
	t.Helper()
	var checking atomic.Bool
	unblock := make(chan struct{})
	w := installWindowWithDevices(t, func() ([]AudioDevice, error) {
		if checking.Load() {
			<-unblock
		}
		return []AudioDevice{{ID: "speaker", Name: "Speakers", Default: true}}, nil
	})
	t.Cleanup(func() {
		if checking.Load() {
			close(unblock)
		}
	})
	send(w.hwnd, 0x111, uintptr(idStop), 0)
	w.status("Stopped")
	w.wait("editable host settings", func() bool { return themeEnabled(w.child(idStart)) })
	setText(w.child(idPort), "9876")
	checking.Store(true)
	postMessage.Call(w.hwnd, 0x111, uintptr(idStart), 0)
	w.status("Checking devices…")
	if !themeEnabled(w.child(idStop)) || themeEnabled(w.child(idStart)) || themeEnabled(w.child(idSave)) {
		t.Fatal("Start must be cancellable without allowing a second edit")
	}
	if logoff {
		// WM_QUERYENDSESSION may be followed by a canceled logoff.
		send(w.hwnd, 0x11, 0, 0)
		send(w.hwnd, 0x16, 0, 0)
	} else {
		send(w.hwnd, 0x111, uintptr(idStop), 0)
	}
	checking.Store(false)
	close(unblock)
	w.wait("editable controls after Stop", func() bool { return themeEnabled(w.child(idStart)) })
	w.noRun("Stop canceled a pending device check")
	if got, err := LoadSettings(w.directory); err != nil || !got.Equal(w.first) || textAt(w.child(idPort)) != "9876" {
		t.Fatalf("canceled Start changed settings or lost draft: %+v, %v", got, err)
	}
}

// Setup uses the same Exit command as the tray. Once the host has stopped,
// neither should wait for an audio driver to finish listing its devices.
func TestWindowsExitDuringInventory(t *testing.T) {
	for _, tc := range []struct {
		name   string
		action int
		stop   bool
	}{
		{"start", idStart, false},
		{"canceled start", idStart, true},
		{"refresh", idRefreshAudio, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var hold atomic.Bool
			entered, release := make(chan struct{}), make(chan struct{})
			w := installWindowWithDevices(t, func() ([]AudioDevice, error) {
				if hold.Load() {
					close(entered)
					<-release
				}
				return []AudioDevice{{ID: "speaker", Name: "Speakers", Default: true}}, nil
			})
			defer close(release)
			send(w.hwnd, 0x111, uintptr(idStop), 0)
			w.wait("editable host settings", func() bool { return themeEnabled(w.child(idStart)) })
			setText(w.child(idPort), "9876")
			hold.Store(true)
			send(w.hwnd, 0x111, uintptr(tc.action), 0)
			select {
			case <-entered:
			case <-time.After(5 * time.Second):
				t.Fatal("device check never started")
			}
			if tc.stop {
				send(w.hwnd, 0x111, uintptr(idStop), 0)
			}
			postMessage.Call(w.hwnd, 0x111, uintptr(idExit), 0)
			select {
			case err := <-w.finished:
				w.finished <- err // The fixture's cleanup also waits for Exit.
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("Exit waited for a read-only device check")
			}
			if len(w.runs) != 0 {
				t.Fatal("Exit started a host")
			}
			if got, err := LoadSettings(w.directory); err != nil || !got.Equal(w.first) {
				t.Fatalf("Exit saved the draft: %+v, %v", got, err)
			}
		})
	}
}

// Forget still has a UI-thread save to make after its worker returns.
func TestWindowsExitDrainsPreferenceChanges(t *testing.T) {
	u := newWindowsTestWindow(t)
	u.jobs = make(chan uiResult, 1)
	u.settings.Remote = true
	u.backend.RemoteStatus = func() (string, error) { return "No remote configuration imported", nil }
	if err := SaveSettings(u.directory, u.settings); err != nil {
		t.Fatal(err)
	}
	release := make(chan struct{})
	u.backend.ForgetRemote = func() error { <-release; return nil }
	u.work(u.forgetRemote)
	u.action(idExit)
	close(release)
	if u.destroyed || !u.closing {
		t.Fatal("Exit skipped a pending settings change")
	}
	u.modal = true
	select {
	case result := <-u.jobs:
		u.jobs <- result
	case <-time.After(5 * time.Second):
		t.Fatal("Forget never finished")
	}
	u.tick()
	if u.destroyed || u.busy {
		t.Fatal("Exit must finish the change and wait for the open dialog")
	}
	if got, err := LoadSettings(u.directory); err != nil || got.Remote {
		t.Fatalf("Exit lost the LAN-only preference: %+v, %v", got, err)
	}
}

func TestWindowsStartPreservesSavedProfile(t *testing.T) {
	w := newInstallWindow(t)
	send(w.hwnd, 0x111, uintptr(idStop), 0)
	w.status("Stopped")
	w.wait("editable host settings", func() bool { return themeEnabled(w.child(idStart)) })
	adapter := send(w.child(idNetwork), 0x147, 0, 0)
	if adapter == 0 || int32(adapter) < 0 {
		t.Fatal("missing saved adapter")
	}
	setText(w.child(idPort), "9876")
	send(w.child(idCheckUpdates), 0xF5, 0, 0) // BM_CLICK
	reject := func(message string) {
		t.Helper()
		postMessage.Call(w.hwnd, 0x111, uintptr(idStart), 0)
		w.press(w.box(message), boxDismiss)
		if got, err := LoadSettings(w.directory); err != nil || !got.Equal(w.first) {
			t.Fatalf("Start replaced working settings: %+v, %v", got, err)
		}
		if textAt(w.child(idPort)) != "9876" || checked(w.child(idCheckUpdates)) || textAt(w.child(idStatus)) != "Stopped" {
			t.Fatal("rejected Start should leave the draft editable")
		}
	}
	send(w.child(idNetwork), 0x14E, 0, 0)
	reject("LAN adapter")
	send(w.child(idNetwork), 0x14E, adapter, 0)
	send(w.hwnd, 0x111, uintptr(idConnection), 0)
	send(w.child(idRemote), 0xF5, 0, 0) // BM_CLICK
	reject("Import remote config")
	if !checked(w.child(idRemote)) {
		t.Fatal("rejected Start silently switched to LAN")
	}
	send(w.child(idRemote), 0xF5, 0, 0)
	send(w.child(idCapture), 0x14E, 1, 0)
	send(w.child(idMicrophone), 0x14E, 1, 0)
	reject("feedback loop")

	// Explicit Save still accepts unfinished settings.
	send(w.hwnd, 0x111, uintptr(idSave), 0)
	if got, err := LoadSettings(w.directory); err != nil || got.Port != 9876 || got.CheckUpdates || got.MicrophoneDevice != "speaker" {
		t.Fatalf("Save settings failed: %+v, %v", got, err)
	}
	if got := textAt(w.child(idMessage)); got != "Settings saved. Choose different devices in Audio before starting the host." {
		t.Fatalf("Save did not explain the conflicting devices: %q", got)
	}
	setText(w.child(idPort), "")
	postMessage.Call(w.hwnd, 0x111, uintptr(idSave), 0)
	w.press(w.box("enter a LAN port"), boxDismiss)
	if got := textAt(w.child(idMessage)); got != "Settings not saved." {
		t.Errorf("failed Save left stale guidance after dismissing the error: %q", got)
	}
	if got, err := LoadSettings(w.directory); err != nil || got.Port != 9876 || textAt(w.child(idPort)) != "" {
		t.Fatalf("failed Save changed the profile or discarded the draft: port=%d, err=%v", got.Port, err)
	}
	setText(w.child(idPort), "9876")
	send(w.child(idMicrophone), 0x14E, 0, 0)
	send(w.child(idNetwork), 0x14E, 0, 0)
	send(w.hwnd, 0x111, uintptr(idSave), 0)
	if got := textAt(w.child(idMessage)); got != "Settings saved." {
		t.Fatalf("correcting the devices left stale guidance: %q", got)
	}
	if got, err := LoadSettings(w.directory); err != nil || got.Interface != "" || got.CaptureDevice != "speaker" || got.MicrophoneDevice != "" {
		t.Fatalf("Save with no LAN adapter lost the corrected route: %+v, %v", got, err)
	}
	send(w.child(idNetwork), 0x14E, adapter, 0)
	postMessage.Call(w.hwnd, 0x111, uintptr(idStart), 0)
	got := w.nextRun()
	if got.Port != 9876 || got.CaptureDevice != "speaker" || got.MicrophoneDevice != "" {
		t.Fatalf("Start lost the corrected draft: %+v", got)
	}
	if saved, err := LoadSettings(w.directory); err != nil || !saved.Equal(got) {
		t.Fatalf("Start did not save the corrected draft: %+v, %v", saved, err)
	}
}
