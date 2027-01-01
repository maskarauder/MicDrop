//go:build windows

package desktop

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf16"
	"unsafe"

	"github.com/maskarauder/MicDrop/internal/phonecontrol"
	"github.com/maskarauder/MicDrop/internal/updater"
	"golang.org/x/sys/windows"
)

func TestWindowsStructureLayouts(t *testing.T) {
	if idExit != 109 {
		t.Fatal("installer compatibility requires stable desktop Exit command 109")
	}
	// These structures cross the Win32 ABI; a layout error can corrupt memory.
	if unsafe.Sizeof(windowClass{}) != 80 || unsafe.Sizeof(windowMessage{}) != 48 || unsafe.Sizeof(iconData{}) != 976 || unsafe.Sizeof(openFileName{}) != 152 || unsafe.Sizeof(drawItem{}) != 64 {
		t.Fatalf("unexpected Win64 layouts: class=%d message=%d icon=%d picker=%d draw=%d", unsafe.Sizeof(windowClass{}), unsafe.Sizeof(windowMessage{}), unsafe.Sizeof(iconData{}), unsafe.Sizeof(openFileName{}), unsafe.Sizeof(drawItem{}))
	}
	if unsafe.Sizeof(monitorInfo{}) != 40 {
		t.Fatalf("unexpected MONITORINFO layout: %d", unsafe.Sizeof(monitorInfo{}))
	}
	if unsafe.Sizeof(themeMeasureItem{}) != 32 || unsafe.Sizeof(themeComboBoxInfo{}) != 64 || unsafe.Sizeof(themePaintStruct{}) != 72 {
		t.Fatalf("unexpected theme layouts: measure=%d combo=%d paint=%d", unsafe.Sizeof(themeMeasureItem{}), unsafe.Sizeof(themeComboBoxInfo{}), unsafe.Sizeof(themePaintStruct{}))
	}
}
func TestWindowsStartInsideWorkArea(t *testing.T) {
	for _, c := range []struct {
		name        string
		frame, work rect
		x, y        int32
	}{
		{"already inside", rect{130, 18, 1010, 722}, rect{0, 0, 1024, 728}, 130, 18},
		// 1920x1080 at 125 %: the scaled 1100x937 window fits once it moves up.
		{"lower edge behind the taskbar", rect{130, 130, 1230, 1067}, rect{0, 0, 1920, 1020}, 130, 83},
		// 1920x1080 at 150 %: a 1050 high window is taller than the 1008 work area.
		{"taller than the work area", rect{195, 195, 1515, 1245}, rect{0, 0, 1920, 1008}, 195, 0},
		{"past the right edge", rect{1000, 40, 1880, 744}, rect{0, 0, 1366, 768}, 486, 40},
		{"wider than a screen left of the main one", rect{-200, 50, 1120, 800}, rect{-1280, 0, 0, 984}, -1280, 50},
		// The work area does not have to start at the screen's top left corner.
		{"taskbar on the left", rect{0, 100, 880, 850}, rect{48, 0, 1920, 1080}, 48, 100},
		{"taskbar at the top", rect{100, 0, 980, 750}, rect{0, 48, 1920, 1080}, 100, 48},
		{"above and left of a screen left of the main one", rect{-1930, -20, -1050, 730}, rect{-1920, 0, 0, 1040}, -1920, 0},
		{"larger than the work area and above it", rect{-200, -200, 800, 600}, rect{0, 0, 720, 672}, 0, 0},
	} {
		if x, y := startInside(c.frame, c.work); x != c.x || y != c.y {
			t.Errorf("%s: start at %d,%d, want %d,%d", c.name, x, y, c.x, c.y)
		}
	}
}

func TestWindowsTaskbarFallbackAfterTrayLoss(t *testing.T) {
	u := &desktopWindow{tray: true}
	if u.needsTaskbarFallback(true) {
		t.Fatal("a restored tray icon should keep the window hidden")
	}
	u.tray = false
	if !u.needsTaskbarFallback(true) {
		t.Fatal("a failed tray restore needs a way to reopen a hidden host")
	}
	if u.needsTaskbarFallback(false) {
		t.Fatal("a failed initial tray registration should leave the window alone")
	}
	u.closing = true
	if u.needsTaskbarFallback(true) {
		t.Fatal("Exit should not bring back the window")
	}
	u.closing, u.destroyed = false, true
	if u.needsTaskbarFallback(true) {
		t.Fatal("a destroyed window should stay closed")
	}
}

func TestWindowsTrayRetriesFailedStatus(t *testing.T) {
	u := &desktopWindow{}
	var calls []uintptr
	var tip string
	accept := false
	submit := func(operation uintptr, data *iconData) bool {
		calls = append(calls, operation)
		if data.Flags&0x10 != 0 {
			t.Fatal("a status change must not send a balloon")
		}
		if accept && operation != 4 {
			tip = windows.UTF16ToString(data.Tip[:])
		}
		return accept
	}
	u.sendTrayStatus("Connected", submit)
	if u.tray {
		t.Fatal("a failed add claimed the tray icon was available")
	}
	accept = true
	u.sendTrayStatus("Connected", submit)
	if !u.tray || !strings.Contains(tip, "Connected") || !slices.Equal(calls, []uintptr{0, 0, 4}) {
		t.Fatalf("tray registration: calls %v, tip %q", calls, tip)
	}
	calls = nil
	accept = false
	u.sendTrayStatus("Stopped", submit)
	if !u.tray {
		t.Fatal("a failed status change removed the icon")
	}
	accept = true
	u.sendTrayStatus("Stopped", submit)
	u.sendTrayStatus("Stopped", submit)
	if !strings.Contains(tip, "Stopped") || !slices.Equal(calls, []uintptr{1, 1}) {
		t.Fatalf("want one failed modify and one retry, got calls %v, tip %q", calls, tip)
	}
}

func TestWindowsDesktopControls(t *testing.T) {
	class := fmt.Sprintf("MicDrop.Desktop.Test.%d.%d", os.Getpid(), time.Now().UnixNano())
	started := make(chan func(Event), 1)
	phoneEdits := make(chan Command, 4)
	deviceAudio := make(chan Command, 8)
	hostDone := make(chan struct{}, 1)
	finished := make(chan error, 1)
	backend := Backend{
		Networks: testLAN,
		Run: func(ctx context.Context, _ Settings, commands <-chan Command, emit func(Event)) error {
			emit(Event{Kind: "ready", Message: "LAN control ready (test host)"})
			started <- emit
			defer func() { hostDone <- struct{}{} }()
			for {
				select {
				case <-ctx.Done():
					return nil
				case command := <-commands:
					if command.Action == "pair" {
						emit(Event{Kind: "invitation", Link: "micdrop://pair/v1/test-fixture-not-a-credential", Expires: time.Now().Add(time.Minute)})
					} else if command.Action == "phone_settings" {
						phoneEdits <- command
					} else if command.Action == "device_audio" {
						deviceAudio <- command
					}
				}
			}
		},
		Devices: func() ([]AudioDevice, error) {
			return []AudioDevice{
				{ID: "speaker", Name: "Speakers (test fixture)", Default: true},
				{ID: "cable", Name: "CABLE Input (test fixture)"},
				{ID: "usb-b", Name: "USB Audio"},
				{ID: "usb-a", Name: "USB Audio"},
			}, nil
		},
		RemoteStatus: func() (string, error) { return "No remote configuration imported", nil },
	}
	directory := t.TempDir()
	settings := Defaults()
	settings.Interface = "Test LAN" // A selected adapter for the fake host.
	settings.Notifications = false
	settings.Remote = true // Render a checked, locked option through the fake backend.
	if err := SaveSettings(directory, settings); err != nil {
		t.Fatal(err)
	}
	go func() { finished <- runWindow(backend, directory, true, class) }()
	var emit func(Event)
	select {
	case emit = <-started:
	case err := <-finished:
		t.Fatalf("window did not start: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("window startup timed out")
	}
	classPtr := wide(class)
	hwnd, _, _ := findWindow.Call(uintptr(unsafe.Pointer(classPtr)), 0)
	runtime.KeepAlive(classPtr)
	if hwnd == 0 {
		t.Fatal("owned test window missing")
	}
	defer func() {
		postMessage.Call(hwnd, 0x111, uintptr(idExit), 0)
		select {
		case err := <-finished:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(10 * time.Second):
			t.Error("desktop Exit did not finish cleanup")
		}
	}()
	// The window starts inside the work area of its own screen, as far as its
	// size allows, and sized for that screen down to the minimum window size.
	var frame rect
	user32.NewProc("GetWindowRect").Call(hwnd, uintptr(unsafe.Pointer(&frame)))
	work, ok := windowWorkArea(hwnd)
	if !ok {
		t.Fatal("no work area for the test window")
	}
	if x, y := startInside(frame, work); x != frame.Left || y != frame.Top {
		t.Fatalf("window %+v could start further inside the work area %+v, at %d,%d", frame, work, x, y)
	}
	dpi, _, _ := getDPI.Call(hwnd)
	scaled := func(n int32) int32 { return n * int32(dpi) / 96 }
	wantWidth := max(scaled(720), min(scaled(880), work.Right-work.Left-24))
	wantHeight := max(scaled(minWindowHeight), min(scaled(750), work.Bottom-work.Top-24))
	if frame.Right-frame.Left != wantWidth || frame.Bottom-frame.Top != wantHeight {
		t.Fatalf("window %+v is not sized for its work area %+v: want %dx%d", frame, work, wantWidth, wantHeight)
	}
	child := func(id int) uintptr {
		h, _, _ := user32.NewProc("GetDlgItem").Call(hwnd, uintptr(id))
		if h == 0 {
			t.Fatalf("missing native control %d", id)
		}
		return h
	}
	wait := func(condition func() bool) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for !condition() {
			if time.Now().After(deadline) {
				t.Fatal("UI did not reach expected state")
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	wait(func() bool { return textAt(child(idStatus)) == "Ready for a paired phone" })
	wait(func() bool { return int32(send(child(idCapture), 0x146, 0, 0)) > 0 })
	if int32(send(child(idCapture), 0x147, 0, 0)) != 0 || int32(send(child(idMicrophone), 0x147, 0, 0)) != 0 {
		t.Fatal("initial audio selections are missing")
	}
	if found := int32(sendText(child(idCapture), 0x158, ^uintptr(0), "Default Windows output — Speakers (test fixture) at last refresh")); found != 0 {
		t.Error("default output does not identify the device seen at refresh")
	}
	if enabled, _, _ := user32.NewProc("IsWindowEnabled").Call(child(idCapture)); enabled != 0 {
		t.Fatal("capture selection editable while running")
	}
	portStyle, _, _ := user32.NewProc("GetWindowLongPtrW").Call(child(idPort), ^uintptr(15))
	if portStyle&0x800 == 0 {
		t.Fatal("port must stay read-only while running")
	}
	if found := int32(sendText(child(idCapture), 0x158, ^uintptr(0), "CABLE Input (test fixture)")); found != 2 {
		t.Fatal("owner drawing lost native combo strings/type-ahead", found)
	}
	for _, id := range []int{idCapture, idMicrophone} {
		if int32(sendText(child(id), 0x158, ^uintptr(0), "Device 2 — USB Audio")) != 3 ||
			int32(sendText(child(id), 0x158, ^uintptr(0), "Device 1 — USB Audio")) != 4 {
			t.Errorf("same-name devices missing or reordered in audio control %d", id)
		}
	}
	checkFirstPhoneHints(t, emit, wait, func(id int) string { return textAt(child(id)) },
		func(id int) { send(hwnd, 0x111, uintptr(id), 0) })
	checkRemovalDuringDecision(emit, wait, func(id int) string { return textAt(child(id)) },
		func(id int) bool { return themeEnabled(child(id)) }, func(id int) { send(hwnd, 0x111, uintptr(id), 0) })
	phoneKey := strings.Repeat("1", 64)
	otherKey := strings.Repeat("2", 64)
	checkFullPhoneListControls(emit, wait, func(id int) string { return textAt(child(id)) },
		func(id int) bool { return themeEnabled(child(id)) }, phoneKey)
	emit(Event{Kind: "phones", Phones: []Phone{{Name: "Pixel 8 (test)", Key: phoneKey}, {Name: "Second phone (test)", Key: otherKey}}})
	emit(Event{Kind: "session_begin", Session: 1, PhoneKey: phoneKey})
	emit(Event{Kind: "session_status", Session: 1, State: "connected"})
	wait(func() bool { return textAt(child(idStatus)) == "Phone connected" })
	// A double-click opens the editor without a snapshot, so it must say why:
	// an older phone needs an update, not another reconnect.
	waiting := DeviceConnection{Key: phoneKey, UpdatedAt: time.Now(), SettingsSupported: true}
	emit(Event{Kind: "phone_state", Session: 1, Connection: &waiting})
	send(hwnd, 0x111, uintptr(idDeviceList)|2<<16, 0) // LBN_DBLCLK
	wait(func() bool {
		return strings.Contains(textAt(child(idPhoneSettingsStatus)), "Waiting for the phone to share")
	})
	older := DeviceConnection{Key: phoneKey, UpdatedAt: time.Now()}
	emit(Event{Kind: "phone_state", Session: 1, Connection: &older})
	wait(func() bool {
		return strings.Contains(textAt(child(idPhoneSettingsStatus)), "Update MicDrop on the phone")
	})
	if themeEnabled(child(idDeviceSettings)) || themeEnabled(child(idPhoneSettingsApply)) || themeEnabled(child(idPhoneSettingsReload)) {
		t.Fatal("an older phone's settings appeared editable")
	}
	minimum, maximum := 1000, 120000
	phoneSettings := &phonecontrol.Snapshot{Version: 1, Revision: strings.Repeat("a", 64), Enabled: true, Fields: []phonecontrol.Field{
		{Key: "live.audio_enabled", Label: "Play desktop audio", Group: "Live", Kind: "bool", Value: json.RawMessage("true"), Effect: "live"},
		{Key: "audio.fast_recovery", Label: "Fast buffer recovery", Group: "Audio", Kind: "bool", Value: json.RawMessage("true"), Effect: "next_connection"},
		{Key: "audio.echo_cancellation", Label: "Echo reduction (phone & wired)", Group: "Audio", Kind: "bool", Value: json.RawMessage("false"), Effect: "next_connection"},
		{Key: "connection.recovery_ms", Label: "Recovery window (ms)", Group: "Advanced", Kind: "int", Value: json.RawMessage("90000"), Minimum: &minimum, Maximum: &maximum, Effect: "next_connection"},
	}}
	rtt, jitter, buffer, outputQueue := 8.0, 2.0, 60.0, 310.0
	phoneState := DeviceConnection{Key: phoneKey, UpdatedAt: time.Now(), MetricsAt: time.Now(), Settings: phoneSettings, SettingsSupported: true,
		Metrics: ConnectionMetrics{RTTMS: &rtt, JitterMS: &jitter, PlaybackBufferMS: &buffer, OutputQueueMS: &outputQueue}}
	emit(Event{Kind: "phone_state", Session: 1, Connection: &phoneState})
	wait(func() bool {
		return textAt(child(idDeviceCount)) == "1 device connected" && themeEnabled(child(idDeviceSettings))
	})
	// The editor left waiting loads the first snapshot itself; nothing changed, so no Reload prompt.
	wait(func() bool {
		status := textAt(child(idPhoneSettingsStatus))
		return checked(child(idPhoneFieldBool)) && themeEnabled(child(idPhoneSettingsApply)) &&
			strings.Contains(status, "phone permissions stay on the phone") && !strings.Contains(status, "Reload")
	})
	if !strings.Contains(textAt(child(idDeviceMetrics)), "RTT 8 ms") {
		t.Fatal("connection statistics did not render with their measured meaning")
	}
	checkDuplexMic(t, emit, wait, func(id int) string { return textAt(child(id)) }, phoneState, "\r\n")
	// Both labels must fit in the original header at the screen's DPI.
	checkFits := func(id int, labels ...string) {
		t.Helper()
		control := child(id)
		var area rect
		getClientRect.Call(control, uintptr(unsafe.Pointer(&area)))
		dc, _, _ := user32.NewProc("GetDC").Call(control)
		if dc == 0 || area.Right == 0 {
			t.Fatal("status area unavailable", id)
		}
		defer user32.NewProc("ReleaseDC").Call(control, dc)
		font := send(control, 0x31, 0, 0) // WM_GETFONT
		previous, _, _ := gdi32.NewProc("SelectObject").Call(dc, font)
		defer gdi32.NewProc("SelectObject").Call(dc, previous)
		for _, label := range labels {
			needed := area
			text := wide(label)
			// DT_CALCRECT | DT_WORDBREAK
			height, _, _ := user32.NewProc("DrawTextW").Call(dc, uintptr(unsafe.Pointer(text)), ^uintptr(0), uintptr(unsafe.Pointer(&needed)), 0x400|0x10)
			runtime.KeepAlive(text)
			if height == 0 || needed.Right > area.Right || needed.Bottom > area.Bottom {
				t.Errorf("label %q needs %+v, have %+v", label, needed, area)
			}
		}
	}
	checkFits(idStatus, "Restoring phone connection…", "Ready for a paired phone", "4 phones connected")
	checkFits(idDeviceMicStatus, "Selected phone mic\r\nMuted on phone", "Selected phone mic\r\nWaiting for input")
	// Assistive technology reads the active tab state from the control text while
	// owner-draw painting strips the suffix to keep the visible button label concise.
	tabs := []struct {
		id    int
		label string
	}{{idAudio, "&Audio"}, {idConnection, "&Connection"}, {idPhones, "&Phones"}, {idOptions, "&Options"}, {idGetApp, "Get phone app"}}
	for _, page := range []struct {
		id   int
		name string
	}{{idAudio, "audio"}, {idConnection, "connection"}, {idPhones, "phones"}, {idOptions, "options"}, {idGetApp, "get-phone-app"}, {idDeviceSettings, "device-settings"}} {
		send(hwnd, 0x111, uintptr(page.id), 0)
		for repeat := 0; repeat < 2; repeat++ {
			for _, tab := range tabs {
				want := tab.label
				if tab.id == page.id {
					want += windowsTabSelectedSuffix
				}
				if got := textAt(child(tab.id)); got != want {
					t.Fatalf("tab %d text=%q, want %q on page %s (click %d)", tab.id, got, want, page.name, repeat+1)
				}
				if painted := windowsTabPaintedLabel(want); painted != tab.label {
					t.Fatalf("painted tab label=%q, want %q", painted, tab.label)
				}
			}
			if page.id == idDeviceSettings {
				break
			}
			send(hwnd, 0x111, uintptr(page.id), 0)
		}
	}
	// Optional CI captures use only this fake backend and an owned test window.
	// No desktop screenshot, real device names, pairing keys or credentials.
	if target := os.Getenv("MICDROP_DESKTOP_PREVIEW_DIR"); target != "" {
		send(hwnd, wmShow, 0, 0)
		for _, page := range []struct {
			id   int
			name string
		}{{idAudio, "audio"}, {idConnection, "connection"}, {idPhones, "phones"}, {idOptions, "options"}, {idGetApp, "get-phone-app"}, {idDeviceSettings, "device-settings"}} {
			send(hwnd, 0x111, uintptr(page.id), 0)
			var client rect
			getClientRect.Call(hwnd, uintptr(unsafe.Pointer(&client)))
			for _, id := range []int{idSave, idLogs, idExit, idMessage, idExpiry, idDeviceCount, idDeviceList, idDeviceMetrics, idDeviceSettings, idDeviceMute, idDeviceDeafen, idPhoneSettingsStatus, idCheckUpdates, idCheckUpdatesNow, idUpdateStatus, idGetApp, idPlayQR, idAppleQR, idStoreGuide, idStoreNext, idPlayStore, idAppleStore} {
				var bounds rect
				user32.NewProc("GetWindowRect").Call(child(id), uintptr(unsafe.Pointer(&bounds)))
				user32.NewProc("MapWindowPoints").Call(0, hwnd, uintptr(unsafe.Pointer(&bounds)), 2)
				if bounds.Left < 0 || bounds.Top < 0 || bounds.Right > client.Right || bounds.Bottom > client.Bottom {
					t.Fatalf("control %d outside client area: %+v in %+v", id, bounds, client)
				}
			}
			if err := captureWindow(hwnd, target, page.name); err != nil {
				t.Error(err)
			}
		}
	}
	// Applying a setting targets the selected authenticated device and the exact
	// snapshot shown by the editor. A phone-side change must require Reload.
	send(hwnd, 0x111, uintptr(idDeviceSettings), 0)
	if !checked(child(idPhoneFieldBool)) || !themeEnabled(child(idPhoneSettingsApply)) {
		t.Fatal("live phone setting did not load")
	}
	checkWindowsPhoneListLabels(t, child, true)
	checkWindowsPhoneCheckbox(t, child, "Play desktop audio", true)
	// A second switch reuses the same HWND. Its label must not register
	// an unintended keyboard shortcut, even on a hidden page.
	send(child(idPhoneSettingsGroup), 0x14E, 1, 0)            // CB_SETCURSEL -> Audio
	send(hwnd, 0x111, uintptr(idPhoneSettingsGroup)|1<<16, 0) // CBN_SELCHANGE
	send(child(idPhoneSettingsList), 0x186, 1, 0)             // LB_SETCURSEL
	send(hwnd, 0x111, uintptr(idPhoneSettingsList)|1<<16, 0)  // LBN_SELCHANGE
	checkWindowsPhoneCheckbox(t, child, "Echo reduction (phone && wired)", false)
	send(child(idPhoneSettingsGroup), 0x14E, 0, 0)
	send(hwnd, 0x111, uintptr(idPhoneSettingsGroup)|1<<16, 0)
	checkWindowsPhoneCheckbox(t, child, "Play desktop audio", true)
	if status := textAt(child(idPhoneSettingsStatus)); !strings.Contains(status, "phone permissions stay on the phone") || strings.Contains(status, "Android") {
		t.Fatal("platform-specific editor guidance", status)
	}
	// Clear the header selection with an unsent edit, then select another
	// phone and return. A delayed click must not target the previous row.
	selectDevice := func(index uintptr) {
		send(child(idDeviceList), 0x186, index, 0)        // LB_SETCURSEL
		send(hwnd, 0x111, uintptr(idDeviceList)|1<<16, 0) // LBN_SELCHANGE
	}
	check(child(idPhoneFieldBool), false)
	selectDevice(^uintptr(0))
	send(hwnd, 0x113, 1, 0)
	if themeEnabled(child(idPhoneSettingsApply)) || themeEnabled(child(idPhoneSettingsReload)) ||
		textAt(child(idPhoneSettingsTitle)) != "Phone settings" || !strings.Contains(textAt(child(idPhoneSettingsStatus)), "Select a phone") {
		t.Fatal("clearing the selected phone kept its settings available")
	}
	send(hwnd, 0x111, uintptr(idPhoneSettingsApply), 0)
	selectDevice(1)
	if !strings.Contains(textAt(child(idPhoneSettingsTitle)), "Second phone") || themeEnabled(child(idPhoneSettingsApply)) {
		t.Fatal("selecting the offline phone did not show its own editor")
	}
	checkWindowsPhoneListLabels(t, child, false)
	selectDevice(0)
	checkWindowsPhoneListLabels(t, child, true)
	if !themeEnabled(child(idPhoneSettingsApply)) || !checked(child(idPhoneFieldBool)) {
		t.Fatal("reselecting the first phone retained or sent the abandoned draft")
	}
	// Applying an unchanged value or out-of-range integer must keep the validation
	// message visible after action's synchronous tick and subsequent timer polls,
	// and switching fields/groups must clear it.
	send(hwnd, 0x111, uintptr(idPhoneSettingsApply), 0)
	send(hwnd, 0x113, 1, 0)
	if got := textAt(child(idPhoneSettingsStatus)); got != "This setting already has that value." {
		t.Fatalf("unchanged-value validation message was overwritten: %q", got)
	}
	send(child(idPhoneSettingsGroup), 0x14E, 2, 0)            // CB_SETCURSEL -> Advanced
	send(hwnd, 0x111, uintptr(idPhoneSettingsGroup)|1<<16, 0) // CBN_SELCHANGE
	if got := textAt(child(idPhoneFieldLabel)); got != "Recovery window (ms)" {
		t.Fatalf("number field lost its label: %q", got)
	}
	if got := textAt(child(idPhoneSettingsStatus)); strings.Contains(got, "already has that value") {
		t.Fatalf("changing group did not clear validation message: %q", got)
	}
	setText(child(idPhoneFieldInt), "999999")
	send(hwnd, 0x111, uintptr(idPhoneSettingsApply), 0)
	send(hwnd, 0x113, 1, 0)
	if got := textAt(child(idPhoneSettingsStatus)); got != "Enter a whole number within the displayed range." {
		t.Fatalf("out-of-range validation message was overwritten: %q", got)
	}
	send(child(idPhoneSettingsGroup), 0x14E, 0, 0)            // CB_SETCURSEL -> Live
	send(hwnd, 0x111, uintptr(idPhoneSettingsGroup)|1<<16, 0) // CBN_SELCHANGE
	if got := textAt(child(idPhoneSettingsStatus)); !strings.Contains(got, "phone permissions stay on the phone") {
		t.Fatalf("returning to Live group did not clear range error: %q", got)
	}
	send(child(idPhoneFieldBool), 0xF5, 0, 0)
	send(hwnd, 0x111, uintptr(idPhoneSettingsApply), 0)
	select {
	case command := <-phoneEdits:
		if command.Value != phoneKey || command.Session != 1 || command.Settings == nil || command.Settings.BaseRevision != phoneSettings.Revision || string(command.Settings.Changes["live.audio_enabled"]) != "false" {
			t.Fatalf("wrong selected-device update: %+v", command)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("device setting did not reach the host")
	}
	emit(Event{Kind: "phone_settings_queued", PhoneKey: phoneKey, Session: 1, SettingsCommandID: strings.Repeat("c", 32)})
	// Deliver a pre-queue report, then a current poll carrying the last edit's
	// acknowledgment. Neither may end the wait or overwrite the user's choice.
	emit(Event{Kind: "phone_state", Session: 1, Connection: &phoneState})
	send(hwnd, 0x113, 1, 0) // WM_TIMER renders the pending editor.
	if themeEnabled(child(idPhoneSettingsReload)) || !strings.Contains(textAt(child(idPhoneSettingsStatus)), "Waiting for the phone") {
		t.Fatal("an older report ended the wait for confirmation")
	}
	pending := copyConnection(phoneState)
	pending.SettingsCommandID, pending.SettingsPending = strings.Repeat("c", 32), true
	pending.Settings.Ack = &phonecontrol.Ack{ID: strings.Repeat("a", 32), Status: "applied", Message: "Earlier edit."}
	emit(Event{Kind: "phone_state", Session: 1, Connection: &pending})
	send(hwnd, 0x113, 1, 0)
	if checked(child(idPhoneFieldBool)) || themeEnabled(child(idPhoneSettingsApply)) {
		t.Fatal("an unrelated acknowledgment reloaded the editor")
	}
	phoneSettings = phonecontrol.CloneSnapshot(phoneSettings)
	phoneSettings.Revision = strings.Repeat("b", 64)
	phoneSettings.Fields[0].Value = json.RawMessage("false")
	phoneSettings.Ack = &phonecontrol.Ack{ID: strings.Repeat("c", 32), Status: "applied", Message: "Setting applied on the phone."}
	phoneState.SettingsCommandID = phoneSettings.Ack.ID
	phoneState.Settings, phoneState.UpdatedAt, phoneState.SettingsMessage = phoneSettings, time.Now(), "Setting applied on the phone."
	emit(Event{Kind: "phone_state", Session: 1, Connection: &phoneState})
	wait(func() bool { return !checked(child(idPhoneFieldBool)) && themeEnabled(child(idPhoneSettingsApply)) })
	if textAt(child(idPhoneSettingsStatus)) != phoneSettings.Ack.Message {
		t.Fatal("matching acknowledgment was hidden")
	}
	phoneSettings = phonecontrol.CloneSnapshot(phoneSettings)
	phoneSettings.Revision = strings.Repeat("d", 64)
	phoneSettings.Fields[0].Value = json.RawMessage("true")
	phoneState.Settings, phoneState.UpdatedAt = phoneSettings, time.Now()
	emit(Event{Kind: "phone_state", Session: 1, Connection: &phoneState})
	wait(func() bool {
		return !themeEnabled(child(idPhoneSettingsApply)) && strings.Contains(textAt(child(idPhoneSettingsStatus)), "Reload")
	})
	send(hwnd, 0x111, uintptr(idPhoneSettingsReload), 0)
	if !checked(child(idPhoneFieldBool)) || !themeEnabled(child(idPhoneSettingsApply)) {
		t.Fatal("Reload did not recover from a concurrent phone edit")
	}
	// A heartbeat can keep the phone connected while its settings expire.
	// Hide the old values, but preserve a draft if that same revision returns.
	fieldsVisible := func(want bool) bool {
		for _, id := range []int{idPhoneSettingsGroup, idPhoneSettingsList, idPhoneFieldLabel, idPhoneFieldEffect, idPhoneFieldBool} {
			style, _, _ := user32.NewProc("GetWindowLongPtrW").Call(child(id), ^uintptr(15))
			if (style&0x10000000 != 0) != want { // WS_VISIBLE, independent of a hidden test window.
				return false
			}
		}
		return true
	}
	check(child(idPhoneFieldBool), false)
	missing := copyConnection(phoneState)
	missing.Settings, missing.UpdatedAt = nil, time.Now()
	emit(Event{Kind: "phone_state", Session: 1, Connection: &missing})
	send(hwnd, 0x113, 1, 0)
	if !fieldsVisible(false) || themeEnabled(child(idPhoneSettingsApply)) || themeEnabled(child(idPhoneSettingsReload)) {
		t.Fatal("expired phone settings remained visible or editable")
	}
	phoneState.UpdatedAt = time.Now()
	emit(Event{Kind: "phone_state", Session: 1, Connection: &phoneState})
	send(hwnd, 0x113, 1, 0)
	if !fieldsVisible(true) || checked(child(idPhoneFieldBool)) || !themeEnabled(child(idPhoneSettingsApply)) {
		t.Fatal("the same revision did not restore the unsent draft")
	}
	reopen := func() {
		for _, row := range []uintptr{1, 0} {
			send(child(idDeviceList), 0x186, row, 0)
			send(hwnd, 0x111, uintptr(idDeviceList)|1<<16, 0)
		}
	}
	// A pending edit belongs to the phone even when its row is reselected
	// before the timeout, with or without a current settings snapshot.
	for i, reselect := range []string{"stay", "with snapshot", "without snapshot", "after timeout"} {
		check(child(idPhoneFieldBool), false)
		send(hwnd, 0x111, uintptr(idPhoneSettingsApply), 0)
		select {
		case <-phoneEdits:
		case <-time.After(5 * time.Second):
			t.Fatal("edit before timeout did not reach the host")
		}
		phoneState.SettingsCommandID = fmt.Sprintf("%032x", i+1)
		emit(Event{Kind: "phone_settings_queued", PhoneKey: phoneKey, Session: 1, SettingsCommandID: phoneState.SettingsCommandID})
		expired := copyConnection(phoneState)
		expired.Settings, expired.UpdatedAt = nil, time.Now()
		expired.SettingsMessage = "The phone did not confirm the update. Reload its settings before trying again."
		if reselect != "stay" {
			send(child(idDeviceList), 0x186, 1, 0)            // LB_SETCURSEL
			send(hwnd, 0x111, uintptr(idDeviceList)|1<<16, 0) // LBN_SELCHANGE
			if !strings.Contains(textAt(child(idPhoneSettingsTitle)), "Second phone") {
				t.Fatal("failed to switch phones during an edit")
			}
			pending := copyConnection(phoneState)
			pending.SettingsPending, pending.UpdatedAt = true, time.Now()
			if reselect == "after timeout" {
				pending = expired
			} else if reselect == "without snapshot" {
				pending.Settings = nil
			}
			emit(Event{Kind: "phone_state", Session: 1, Connection: &pending})
			send(child(idDeviceList), 0x186, 0, 0)
			send(hwnd, 0x111, uintptr(idDeviceList)|1<<16, 0)
			if !strings.Contains(textAt(child(idPhoneSettingsTitle)), "Pixel") ||
				themeEnabled(child(idPhoneSettingsApply)) || themeEnabled(child(idPhoneSettingsReload)) {
				t.Fatalf("%s: did not return to the pending edit", reselect)
			}
		}
		emit(Event{Kind: "phone_state", Session: 1, Connection: &expired})
		send(hwnd, 0x113, 1, 0)
		if !fieldsVisible(false) || themeEnabled(child(idPhoneSettingsApply)) || themeEnabled(child(idPhoneSettingsReload)) ||
			!strings.Contains(textAt(child(idPhoneSettingsStatus)), "Waiting for the phone to share") {
			t.Fatalf("%s: timeout did not hide the expired settings", reselect)
		}
		// The snapshot still carries the previous edit's acknowledgment.
		phoneState.UpdatedAt, phoneState.SettingsMessage = time.Now(), expired.SettingsMessage
		emit(Event{Kind: "phone_state", Session: 1, Connection: &phoneState})
		send(hwnd, 0x113, 1, 0)
		if themeEnabled(child(idPhoneSettingsApply)) || !themeEnabled(child(idPhoneSettingsReload)) ||
			!strings.Contains(textAt(child(idPhoneSettingsStatus)), "Reload") {
			t.Errorf("%s: fresh report bypassed Reload after timeout: %q", reselect, textAt(child(idPhoneSettingsStatus)))
		}
		reopen()
		if themeEnabled(child(idPhoneSettingsApply)) || !themeEnabled(child(idPhoneSettingsReload)) ||
			!strings.Contains(textAt(child(idPhoneSettingsStatus)), "Reload") {
			t.Errorf("%s: returning after a fresh report bypassed Reload", reselect)
		}
		send(hwnd, 0x111, uintptr(idPhoneSettingsReload), 0)
		reopen()
		if !checked(child(idPhoneFieldBool)) || !themeEnabled(child(idPhoneSettingsApply)) ||
			strings.Contains(textAt(child(idPhoneSettingsStatus)), "Reload") {
			t.Fatal("Reload did not clear the timeout and restore the current phone value")
		}
	}
	// Apply a change and emit phone_settings_error: the specific error must surface instead of being masked by generic stale text.
	check(child(idPhoneFieldBool), false)
	send(hwnd, 0x111, uintptr(idPhoneSettingsApply), 0)
	select {
	case <-phoneEdits:
	case <-time.After(5 * time.Second):
		t.Fatal("device setting before the queue error did not reach the host")
	}
	emit(Event{Kind: "phone_settings_error", Session: 1, PhoneKey: phoneKey, Message: "Phone rejected that change."})
	emit(Event{Kind: "phone_state", Session: 1, Connection: &phoneState})
	wait(func() bool {
		return strings.Contains(textAt(child(idPhoneSettingsStatus)), "Phone rejected that change.") && !themeEnabled(child(idPhoneSettingsApply))
	})
	reopen()
	if themeEnabled(child(idPhoneSettingsApply)) || !themeEnabled(child(idPhoneSettingsReload)) ||
		!strings.Contains(textAt(child(idPhoneSettingsStatus)), "Phone rejected that change.") {
		t.Error("returning to this phone lost the queue error")
	}
	send(hwnd, 0x111, uintptr(idPhoneSettingsReload), 0)
	emit(Event{Kind: "phone_state", Session: 1, Connection: &phoneState})
	reopen()
	if !themeEnabled(child(idPhoneSettingsApply)) || strings.Contains(textAt(child(idPhoneSettingsStatus)), "Phone rejected that change.") {
		t.Fatal("Reload did not recover after phone_settings_error")
	}
	phoneSettings = phonecontrol.CloneSnapshot(phoneSettings)
	phoneSettings.Enabled = false
	phoneSettings.Revision = strings.Repeat("e", 64)
	phoneState.Settings, phoneState.UpdatedAt = phoneSettings, time.Now()
	emit(Event{Kind: "phone_state", Session: 1, Connection: &phoneState})
	wait(func() bool {
		return strings.Contains(textAt(child(idPhoneSettingsStatus)), "Allow computer") && !themeEnabled(child(idPhoneSettingsApply))
	})
	checkReadOnlyPhoneChange(t, emit, phoneState, func() { send(hwnd, 0x113, 1, 0) },
		func(id int) bool { return checked(child(id)) }, func(id int) bool { return themeEnabled(child(id)) })
	phoneSettings = phonecontrol.CloneSnapshot(phoneSettings)
	phoneSettings.Enabled = true
	phoneSettings.Revision = strings.Repeat("f", 64)
	phoneState.Settings, phoneState.UpdatedAt = phoneSettings, time.Now()
	emit(Event{Kind: "phone_state", Session: 1, Connection: &phoneState})
	wait(func() bool { return strings.Contains(textAt(child(idPhoneSettingsStatus)), "Reload") })
	send(hwnd, 0x111, uintptr(idPhoneSettingsReload), 0)
	emit(Event{Kind: "session_end", Session: 1, Message: "receiver_pause"})
	wait(func() bool {
		return strings.Contains(textAt(child(idDeviceCount)), "0 devices connected") && strings.Contains(textAt(child(idDeviceMetrics)), "last reported") &&
			strings.Contains(textAt(child(idPhoneSettingsStatus)), "Resume or reconnect it")
	})
	if themeEnabled(child(idDeviceSettings)) || themeEnabled(child(idPhoneSettingsApply)) {
		t.Fatal("paused phone controls remained available")
	}
	emit(Event{Kind: "session_begin", Session: 2, PhoneKey: phoneKey, Resuming: true})
	emit(Event{Kind: "session_status", Session: 2, State: "connected"})
	phoneState.clearSettingsCommand()
	phoneState.UpdatedAt = time.Now()
	emit(Event{Kind: "phone_state", Session: 2, Connection: &phoneState})
	wait(func() bool {
		return strings.Contains(textAt(child(idPhoneSettingsStatus)), "Reload") && !themeEnabled(child(idPhoneSettingsApply))
	})
	if !fieldsVisible(false) {
		t.Fatal("the previous session's fields were shown after reconnect")
	}
	send(hwnd, 0x111, uintptr(idPhoneSettingsReload), 0)
	if !fieldsVisible(true) || !themeEnabled(child(idPhoneSettingsApply)) {
		t.Fatal("explicit reload did not rebind editor after same-phone resume")
	}
	deviceRowText := func() string {
		rowLen := int(send(child(idDeviceList), 0x18A, 0, 0))
		rowBuf := make([]uint16, rowLen+1)
		send(child(idDeviceList), 0x189, 0, uintptr(unsafe.Pointer(&rowBuf[0])))
		return string(utf16.Decode(rowBuf[:rowLen]))
	}
	var lastSavedAudio DeviceAudioState
	expectAudio := func(wantMuted, wantDeafened bool) {
		t.Helper()
		var cmd Command
		select {
		case cmd = <-deviceAudio:
			if cmd.Value != phoneKey || cmd.RequestID == 0 || cmd.Audio == nil || cmd.Audio.Muted != wantMuted || cmd.Audio.Deafened != wantDeafened {
				t.Fatalf("device_audio = %+v, want muted=%v deafened=%v", cmd, wantMuted, wantDeafened)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("device_audio command did not reach the host")
		}
		if wantMuted != lastSavedAudio.Muted {
			if got := textAt(child(idDeviceMute)); got != "Updating…" {
				t.Fatalf("pending mute button = %q, want Updating…", got)
			}
		}
		if wantDeafened != lastSavedAudio.Deafened {
			if got := textAt(child(idDeviceDeafen)); got != "Updating…" {
				t.Fatalf("pending deafen button = %q, want Updating…", got)
			}
		}
		if wantMuted && !lastSavedAudio.Muted {
			rowText := deviceRowText()
			if !strings.Contains(rowText, "[Muting…]") || strings.Contains(rowText, "[Muted]") {
				t.Fatalf("pending mute row = %q, want [Muting…] without [Muted]", rowText)
			}
		}
		savedBefore, err := LoadSettings(directory)
		if err != nil {
			t.Fatal(err)
		}
		if got := savedBefore.DeviceAudio[phoneKey]; got != lastSavedAudio {
			t.Fatalf("unconfirmed DeviceAudio saved prematurely: %+v, want %+v", got, lastSavedAudio)
		}
		audio := *cmd.Audio
		emit(Event{Kind: "device_audio", PhoneKey: cmd.Value, RequestID: cmd.RequestID, Audio: &audio})
		wantMuteLabel, wantDeafenLabel := "Mute", "Deafen"
		if wantMuted {
			wantMuteLabel = "Unmute"
		}
		if wantDeafened {
			wantDeafenLabel = "Undeafen"
		}
		wait(func() bool {
			if textAt(child(idDeviceMute)) != wantMuteLabel || textAt(child(idDeviceDeafen)) != wantDeafenLabel {
				return false
			}
			saved, err := LoadSettings(directory)
			if err != nil {
				return false
			}
			got := saved.DeviceAudio[phoneKey]
			return got.Muted == wantMuted && got.Deafened == wantDeafened
		})
		lastSavedAudio = audio
	}
	if !themeEnabled(child(idDeviceMute)) || !themeEnabled(child(idDeviceDeafen)) {
		t.Fatal("host mute/deafen controls were disabled for a selected phone")
	}
	send(hwnd, 0x111, uintptr(idDeviceMute), 0)
	expectAudio(true, false)
	if textAt(child(idDeviceMute)) != "Unmute" || textAt(child(idDeviceDeafen)) != "Deafen" {
		t.Fatalf("mute toggled unexpected labels: %q / %q", textAt(child(idDeviceMute)), textAt(child(idDeviceDeafen)))
	}
	if !strings.Contains(deviceRowText(), "[Muted]") {
		t.Fatal("muted device row missed [Muted] tag")
	}
	send(hwnd, 0x111, uintptr(idDeviceDeafen), 0)
	expectAudio(true, true)
	send(hwnd, 0x111, uintptr(idDeviceMute), 0)
	expectAudio(false, true)
	send(hwnd, 0x111, uintptr(idDeviceDeafen), 0)
	expectAudio(false, false)
	// Removal finishes after the device editor reopens. The remaining
	// phone must not inherit the target of the old phone's buttons.
	send(hwnd, 0x111, uintptr(idPhoneSettingsBack), 0)
	send(hwnd, 0x111, uintptr(idDeviceSettings), 0)
	emit(Event{Kind: "phones", Phones: []Phone{{Key: otherKey, Name: "Second phone"}}})
	send(hwnd, 0x113, 1, 0)
	emit(Event{Kind: "session_begin", Session: 3, PhoneKey: otherKey})
	send(hwnd, 0x113, 1, 0)
	titleStyle, _, _ := user32.NewProc("GetWindowLongPtrW").Call(child(idPhoneSettingsTitle), ^uintptr(15))
	if titleStyle&0x10000000 != 0 || int32(send(child(idDeviceList), 0x188, 0, 0)) != -1 ||
		themeEnabled(child(idDeviceMute)) || themeEnabled(child(idDeviceDeafen)) || themeEnabled(child(idDeviceSettings)) {
		t.Fatal("removing the open phone left its editor or another phone's controls active")
	}
	send(child(idDeviceList), 0x186, 0, 0)
	send(hwnd, 0x111, uintptr(idDeviceList)|1<<16, 0)
	if !themeEnabled(child(idDeviceMute)) || !themeEnabled(child(idDeviceDeafen)) {
		t.Fatal("explicitly selecting the remaining phone did not restore its controls")
	}
	send(hwnd, 0x111, uintptr(idStop), 0)
	select {
	case <-hostDone:
	case <-time.After(5 * time.Second):
		t.Fatal("Stop did not cancel host")
	}
	wait(func() bool { return textAt(child(idStatus)) == "Stopped" })
	if enabled, _, _ := user32.NewProc("IsWindowEnabled").Call(child(idCopy)); enabled != 0 {
		t.Fatal("stopped invitation remains copyable")
	}
	if enabled, _, _ := user32.NewProc("IsWindowEnabled").Call(child(idCapture)); enabled == 0 {
		t.Fatal("settings still disabled after cleanup")
	}
	portStyle, _, _ = user32.NewProc("GetWindowLongPtrW").Call(child(idPort), ^uintptr(15))
	if portStyle&0x800 != 0 {
		t.Fatal("port remains read-only after cleanup")
	}

	// Refreshing devices while the LAN port is being edited must preserve
	// both unsaved routes without committing them to the settings file.
	send(child(idCapture), 0x14E, 1, 0)
	send(child(idMicrophone), 0x14E, 2, 0)
	setText(child(idPort), "")
	send(hwnd, 0x111, uintptr(idRefreshAudio), 0)
	wait(func() bool { return themeEnabled(child(idRefreshAudio)) })
	capture := int32(send(child(idCapture), 0x147, 0, 0))
	microphone := int32(send(child(idMicrophone), 0x147, 0, 0))
	if capture != 1 || microphone != 2 || textAt(child(idPort)) != "" {
		t.Fatalf("refresh during port edit: capture=%d microphone=%d port=%q, want 1, 2 and blank", capture, microphone, textAt(child(idPort)))
	}

	// Mute and Deafen save the phone's audio and nothing else: a port typed
	// on screen stays unsaved, also once the lists have been refreshed.
	setText(child(idPort), "9876")
	send(hwnd, 0x111, uintptr(idRefreshNetwork), 0)
	wait(func() bool { return themeEnabled(child(idRefreshNetwork)) })
	send(hwnd, 0x111, uintptr(idDeviceMute), 0)
	if muted, err := LoadSettings(directory); err != nil || muted.Port != settings.Port || !muted.DeviceAudio[otherKey].Muted || len(muted.DeviceAudio) != 1 {
		t.Fatalf("Mute after a refresh saved port %d and audio=%+v (err %v), want port %d and only the remaining phone muted", muted.Port, muted.DeviceAudio, err, settings.Port)
	} else if muted.CaptureDevice != settings.CaptureDevice || muted.MicrophoneDevice != settings.MicrophoneDevice {
		t.Fatal("Mute after a refresh saved the unsaved audio routes")
	}
	if got := textAt(child(idPort)); got != "9876" {
		t.Fatalf("Mute replaced the typed port with %q", got)
	}
	send(hwnd, 0x111, uintptr(idDeviceMute), 0)
	send(hwnd, 0x111, uintptr(idOptions), 0)
	send(child(idNotifications), 0xF5, 0, 0) // Native BM_CLICK must still toggle.
	if !checked(child(idNotifications)) {
		t.Fatal("flat checkbox lost native checked state")
	}
	send(child(idNotifications), 0xF5, 0, 0)
	if checked(child(idNotifications)) {
		t.Fatal("flat checkbox cannot be cleared")
	}
	if !checked(child(idSaveLogs)) {
		t.Fatal("logging did not default on")
	}
	if !checked(child(idCheckUpdates)) {
		t.Fatal("automatic update checks did not default on")
	}
	setText(child(idLogRetention), "3")
	send(child(idSaveLogs), 0xF5, 0, 0)
	send(child(idCheckUpdates), 0xF5, 0, 0)
	send(hwnd, 0x111, uintptr(idSave), 0)
	saved, err := LoadSettings(directory)
	if err != nil || saved.SaveLogs || saved.LogRetention != 3 || saved.CheckUpdates || saved.Port != 9876 ||
		saved.CaptureDevice != "speaker" || saved.MicrophoneDevice != "cable" {
		t.Fatal(saved, err)
	}

	// Disabling logs must not lock an invalid draft into a read-only field
	// and block the next Save or Start. Keep the last saved limit instead.
	for _, draft := range []string{"", "10001"} {
		send(child(idSaveLogs), 0xF5, 0, 0)
		setText(child(idLogRetention), draft)
		send(child(idSaveLogs), 0xF5, 0, 0)
		if got := textAt(child(idLogRetention)); got != "3" {
			t.Fatalf("turning logs off with limit %q left %q, want saved limit 3", draft, got)
		}
		send(hwnd, 0x111, uintptr(idSave), 0)
		if got, err := LoadSettings(directory); err != nil || got.SaveLogs || got.LogRetention != 3 {
			t.Fatalf("saving with logs off: logs=%t limit=%d error=%v", got.SaveLogs, got.LogRetention, err)
		}
	}

	// The remaining phone was explicitly selected before Stop. A different
	// phone can reconnect first while the new host is still loading approvals.
	send(hwnd, 0x111, uintptr(idPhones), 0)
	send(hwnd, 0x111, uintptr(idStart), 0)
	select {
	case emit = <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("host did not restart")
	}
	list := child(idDeviceList)
	selected := func() int32 { return int32(send(list, 0x188, 0, 0)) } // LB_GETCURSEL
	wait(func() bool { return send(list, 0x18B, 0, 0) == 0 })          // LB_GETCOUNT
	emit(Event{Kind: "session_begin", Session: 1, PhoneKey: phoneKey})
	emit(Event{Kind: "session_status", Session: 1, State: "connected"})
	send(hwnd, 0x113, 1, 0) // render the partial list
	if send(list, 0x18B, 0, 0) != 1 || selected() != -1 ||
		themeEnabled(child(idDeviceMute)) || themeEnabled(child(idDeviceDeafen)) {
		t.Fatal("audio controls targeted the first phone to reconnect")
	}
	emit(Event{Kind: "phones", Phones: []Phone{{Key: phoneKey, Name: "Pixel"}, {Key: otherKey, Name: "Second phone"}}})
	send(hwnd, 0x113, 1, 0)
	if selected() != 1 || !themeEnabled(child(idDeviceMute)) || !themeEnabled(child(idDeviceDeafen)) {
		t.Fatal("the selected phone did not regain its audio controls")
	}
	send(hwnd, 0x111, uintptr(idDeviceDeafen), 0)
	select {
	case cmd := <-deviceAudio:
		if cmd.Value != otherKey || cmd.Audio == nil || !cmd.Audio.Deafened || cmd.Audio.Muted {
			t.Fatalf("wrong Deafen command after restart: %+v", cmd)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("missing Deafen after restart")
	}
}

// Windows takes the accessible name of each picker from the preceding static
// control in sibling order. A hidden editor must hide its labels as well.
func checkWindowsPhoneListLabels(t *testing.T, child func(int) uintptr, visible bool) {
	t.Helper()
	for id, want := range map[int]string{idPhoneSettingsGroup: "Group", idPhoneSettingsList: "Settings"} {
		label, _, _ := user32.NewProc("GetWindow").Call(child(id), 3) // GW_HWNDPREV
		if label == 0 || textAt(label) != want {
			t.Errorf("phone control %d has no preceding %q label", id, want)
			continue
		}
		style, _, _ := user32.NewProc("GetWindowLongPtrW").Call(label, ^uintptr(15))
		if (style&0x10000000 != 0) != visible || style&0x10000 != 0 { // WS_VISIBLE, WS_TABSTOP
			t.Errorf("phone label %q should be visible=%t and skipped by Tab, got style %#x", want, visible, style)
		}
	}
}

// Windows exposes a checkbox's caption as its accessible name. The title
// labels the other field types, but cannot distinguish two checkboxes.
func checkWindowsPhoneCheckbox(t *testing.T, child func(int) uintptr, caption string, wantChecked bool) {
	t.Helper()
	box := child(idPhoneFieldBool)
	if got := textAt(box); got != caption || checked(box) != wantChecked {
		t.Errorf("phone checkbox = %q (%t), want %q (%t)", got, checked(box), caption, wantChecked)
	}
	if got := textAt(child(idPhoneFieldLabel)); got != "Selected setting" {
		t.Errorf("checkbox heading = %q", got)
	}
	style, _, _ := user32.NewProc("GetWindowLongPtrW").Call(box, ^uintptr(15))
	if style&0x2000 == 0 { // BS_MULTILINE, including native high-contrast painting.
		t.Error("phone checkbox cannot wrap a long setting name")
	}
}

func TestWindowsUpdateBannerAndCheck(t *testing.T) {
	prevDelay := updateAutoCheckDelay
	updateAutoCheckDelay = 0
	defer func() { updateAutoCheckDelay = prevDelay }()

	class := fmt.Sprintf("MicDrop.Desktop.UpdateTest.%d.%d", os.Getpid(), time.Now().UnixNano())
	started := make(chan struct{}, 1)
	var checks atomic.Int32
	finished := make(chan error, 1)
	release := &updater.Release{
		Version:     "0.9.9",
		PageURL:     updater.ReleasePageBaseURL + "0.9.9",
		AssetName:   "MicDrop-0.9.9-windows-x64-setup.exe",
		AssetURL:    updater.ReleaseDownloadBaseURL + "0.9.9/MicDrop-0.9.9-windows-x64-setup.exe",
		AssetBytes:  1024,
		AssetSHA256: strings.Repeat("a", 64),
	}
	backend := Backend{
		Run: func(ctx context.Context, _ Settings, _ <-chan Command, emit func(Event)) error {
			emit(Event{Kind: "ready", Message: "LAN control ready (test host)"})
			started <- struct{}{}
			<-ctx.Done()
			return nil
		},
		Devices: func() ([]AudioDevice, error) {
			return []AudioDevice{{ID: "speaker", Name: "Speakers (test fixture)", Default: true}}, nil
		},
		RemoteStatus: func() (string, error) { return "No remote configuration imported", nil },
		CanInstall:   true,
		CheckUpdate: func(_ context.Context, _ bool) (*updater.Release, error) {
			checks.Add(1)
			return release, nil
		},
		InstallUpdate: func(_ context.Context, _ updater.Release, _ func() bool, _ func(string)) error {
			return nil
		},
	}

	directory := t.TempDir()
	settings := Defaults()
	settings.Notifications = false
	if err := SaveSettings(directory, settings); err != nil {
		t.Fatal(err)
	}
	go func() { finished <- runWindow(backend, directory, true, class) }()

	select {
	case <-started:
	case err := <-finished:
		t.Fatalf("update test window did not start: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("update test window startup timed out")
	}
	classPtr := wide(class)
	hwnd, _, _ := findWindow.Call(uintptr(unsafe.Pointer(classPtr)), 0)
	runtime.KeepAlive(classPtr)
	if hwnd == 0 {
		t.Fatal("owned update test window missing")
	}
	send(hwnd, wmShow, 0, 0)
	defer func() {
		postMessage.Call(hwnd, 0x111, uintptr(idExit), 0)
		select {
		case err := <-finished:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(10 * time.Second):
			t.Error("update test desktop Exit did not finish cleanup")
		}
	}()

	child := func(id int) uintptr {
		h, _, _ := user32.NewProc("GetDlgItem").Call(hwnd, uintptr(id))
		if h == 0 {
			t.Fatalf("missing native control %d", id)
		}
		return h
	}
	isVisible := func(id int) bool {
		v, _, _ := user32.NewProc("IsWindowVisible").Call(child(id))
		return v != 0
	}
	boundsOf := func(id int) rect {
		var b rect
		user32.NewProc("GetWindowRect").Call(child(id), uintptr(unsafe.Pointer(&b)))
		user32.NewProc("MapWindowPoints").Call(0, hwnd, uintptr(unsafe.Pointer(&b)), 2)
		return b
	}
	wait := func(condition func() bool) {
		t.Helper()
		end := time.Now().Add(5 * time.Second)
		for !condition() {
			if time.Now().After(end) {
				t.Fatal("Windows update UI did not reach expected state")
			}
			time.Sleep(20 * time.Millisecond)
		}
	}

	wait(func() bool { return isVisible(idUpdateBannerText) })
	if !strings.Contains(textAt(child(idUpdateBannerText)), "0.9.9") {
		t.Fatalf("unexpected banner text: %q", textAt(child(idUpdateBannerText)))
	}
	if got := textAt(child(idUpdateBannerAction)); got != "Install update" {
		t.Fatalf("banner action label = %q, want Install update", got)
	}
	if !strings.Contains(textAt(child(idUpdateStatus)), "0.9.9") {
		t.Fatalf("unexpected options update status: %q", textAt(child(idUpdateStatus)))
	}

	send(hwnd, 0x111, uintptr(idOptions), 0)
	var client rect
	getClientRect.Call(hwnd, uintptr(unsafe.Pointer(&client)))
	for _, id := range []int{idUpdateBannerText, idUpdateBannerAction, idUpdateBannerDismiss, idTitle, idCheckUpdates, idCheckUpdatesNow, idUpdateStatus, idSave, idExit} {
		b := boundsOf(id)
		if b.Left < 0 || b.Top < 0 || b.Right > client.Right || b.Bottom > client.Bottom {
			t.Fatalf("control %d outside client bounds with banner visible: %+v in %+v", id, b, client)
		}
	}
	bannerBottom := boundsOf(idUpdateBannerAction).Bottom
	titleWithBanner := boundsOf(idTitle).Top
	if titleWithBanner <= bannerBottom {
		t.Fatalf("header title (%d) overlaps update banner bottom (%d)", titleWithBanner, bannerBottom)
	}
	if target := os.Getenv("MICDROP_DESKTOP_PREVIEW_DIR"); target != "" {
		if err := captureWindow(hwnd, target, "update-banner"); err != nil {
			t.Error(err)
		}
	}

	send(hwnd, 0x111, uintptr(idUpdateBannerDismiss), 0)
	wait(func() bool { return !isVisible(idUpdateBannerText) })
	titleDismissed := boundsOf(idTitle).Top
	if titleDismissed >= titleWithBanner {
		t.Fatalf("header title did not shift back up after dismiss: withBanner=%d dismissed=%d", titleWithBanner, titleDismissed)
	}

	beforeManual := checks.Load()
	send(hwnd, 0x111, uintptr(idCheckUpdatesNow), 0)
	wait(func() bool { return checks.Load() > beforeManual && isVisible(idUpdateBannerText) })

	// With or without the banner, every page stays on the content card at every
	// window height, the minimum included, and the footer stays under it. Under
	// the banner a short window gives the pairing status the invitation title's
	// row, and one shorter still gets the compact chrome.
	dpi, _, _ := getDPI.Call(hwnd)
	scaled := func(n int) int32 { return int32(n * int(dpi) / 96) }
	overlap := func(a, b rect) bool {
		return a.Top < b.Bottom && b.Top < a.Bottom && a.Left < b.Right && b.Left < a.Right
	}
	// The lowest controls of each page, the pages as the short layout leaves them.
	lowest := []int{idRefreshAudio, idCableHelp, idImport, idForget, idExpiry, idCopy, idApprove, idReject,
		idCheckUpdatesNow, idUpdateStatus, idPhoneSettingsList, idPhoneSettingsStatus, idStoreNext}
	header := []int{idTitle, idStatus, idDeviceCount, idDeviceList, idDeviceMetrics, idStart, idStop, idDeviceSettings, idDeviceMute, idDeviceDeafen}
	checkPages := func(state string, banner bool) (short, compact bool) {
		t.Helper()
		send(hwnd, 0, 0, 0) // Returns once a tick that is laying out has finished.
		getClientRect.Call(hwnd, uintptr(unsafe.Pointer(&client)))
		height := int(client.Bottom) * 96 / int(dpi)
		short, compact = banner && height < bannerFitHeight, height < compactHeight
		c := chromeFor(compact, banner)
		headerCard := rect{Top: scaled(10 + c.push + c.header), Bottom: scaled(142 + c.push + c.header)}
		card := rect{Top: scaled(192 + c.push + c.card), Bottom: client.Bottom - scaled(c.bottom)}
		if banner {
			bannerCard := rect{Top: scaled(10 + c.banner), Bottom: scaled(46 + c.banner)}
			for _, id := range []int{idUpdateBannerText, idUpdateBannerAction, idUpdateBannerDismiss} {
				if b := boundsOf(id); b.Top < bannerCard.Top || b.Bottom > bannerCard.Bottom {
					t.Errorf("%s: banner control %d at %+v is outside the banner card %+v", state, id, b, bannerCard)
				}
			}
			if bannerCard.Bottom >= headerCard.Top {
				t.Errorf("%s: the banner card %+v reaches the header card %+v", state, bannerCard, headerCard)
			}
		}
		for _, id := range header {
			if b := boundsOf(id); b.Top < headerCard.Top || b.Bottom > headerCard.Bottom {
				t.Errorf("%s: header control %d at %+v is outside the header card %+v", state, id, b, headerCard)
			}
		}
		mic, metrics := boundsOf(idDeviceMicStatus), boundsOf(idDeviceMetrics)
		if !isVisible(idDeviceMicStatus) || mic.Left < 0 || mic.Right > metrics.Left || mic.Top < boundsOf(idStatus).Bottom ||
			mic.Top != metrics.Top || mic.Bottom != metrics.Bottom {
			t.Errorf("%s: selected phone mic at %+v is outside the statistics row or overlaps another label", state, mic)
		}
		if overlap(boundsOf(idDeviceMetrics), boundsOf(idDeviceMute)) || overlap(boundsOf(idDeviceMute), boundsOf(idDeviceDeafen)) {
			t.Errorf("%s: header mute/deafen buttons overlap metrics or each other", state)
		}
		if tab := boundsOf(idGetApp); tab.Top <= headerCard.Bottom || tab.Bottom >= card.Top || tab.Right > client.Right || overlap(tab, boundsOf(idOptions)) {
			t.Errorf("%s: get phone app tab outside navigation row: %+v", state, tab)
		}
		if overlap(boundsOf(idPlayQR), boundsOf(idAppleQR)) || overlap(boundsOf(idPlayStore), boundsOf(idStoreNext)) {
			t.Errorf("%s: overlapping store controls", state)
		}
		if tab := boundsOf(idAudio); tab.Top <= headerCard.Bottom || tab.Bottom >= card.Top {
			t.Errorf("%s: the tabs at %+v are not between the header card %+v and the content card %+v", state, tab, headerCard, card)
		}
		for _, id := range []int{idPhoneSettingsTitle, idInvitationTitle, idQR} {
			if b := boundsOf(id); b.Top <= card.Top {
				t.Errorf("%s: control %d starts at %d, above the content card at %d", state, id, b.Top, card.Top)
			}
		}
		settings, group, picker := boundsOf(idPhoneSettingsListLabel), boundsOf(idPhoneSettingsGroupLabel), boundsOf(idPhoneSettingsGroup)
		if settings.Right > group.Left || group.Right > picker.Left || picker.Right > boundsOf(idPhoneFieldLabel).Left ||
			max(settings.Bottom, group.Bottom, picker.Bottom) > boundsOf(idPhoneSettingsList).Top {
			t.Errorf("%s: overlapping phone settings controls: %+v %+v %+v", state, settings, group, picker)
		}
		for _, id := range lowest {
			if b := boundsOf(id); b.Bottom > card.Bottom {
				t.Errorf("%s: control %d ends at %d, below the content card at %d", state, id, b.Bottom, card.Bottom)
			}
		}
		message, save := boundsOf(idMessage), boundsOf(idSave)
		if warning := boundsOf(idLogWarning); warning.Top < message.Bottom || warning.Bottom > client.Bottom ||
			overlap(warning, boundsOf(idLogs)) || overlap(warning, boundsOf(idExit)) {
			t.Errorf("%s: log warning does not fit in the footer: %+v", state, warning)
		}
		if message.Top < card.Bottom || save.Top < message.Bottom || save.Bottom > client.Bottom {
			t.Errorf("%s: footer message %+v and buttons %+v do not fit between the content card at %d and the window's edge at %d", state, message, save, card.Bottom, client.Bottom)
		}
		if qr := boundsOf(idQR); qr.Right-qr.Left != scaled(248) || qr.Bottom-qr.Top != scaled(248) {
			t.Errorf("%s: the QR code is %+v, want 248x248", state, qr)
		}
		status, qr, copyLink := boundsOf(idExpiry), boundsOf(idQR), boundsOf(idCopy)
		if !isVisible(idExpiry) || overlap(status, qr) || overlap(status, copyLink) {
			t.Errorf("%s: pairing status %+v is hidden or on the QR code %+v or its button %+v", state, status, qr, copyLink)
		}
		if isVisible(idInvitationTitle) == short || (short && status.Bottom > qr.Top) || (!short && status.Top < copyLink.Bottom) {
			t.Errorf("%s: short layout = %v, but the invitation title is visible = %v and the pairing status is at %+v", state, short, isVisible(idInvitationTitle), status)
		}
		if rows := (boundsOf(idPhoneList).Bottom - boundsOf(idPhoneList).Top) / scaled(24); rows != 4 {
			t.Errorf("%s: the approved phones list shows %d rows, want 4", state, rows)
		}
		return short, compact
	}
	send(hwnd, 0x111, uintptr(idPhones), 0)
	for _, size := range [][2]uintptr{{720, minWindowHeight}, {720, 698}, {720, 700}, {880, 704}, {880, 750}} {
		if ok, _, _ := setWindowPos.Call(hwnd, 0, 0, 0, size[0]*dpi/96, size[1]*dpi/96, 0x16); ok == 0 {
			t.Fatal("resize failed")
		}
		state := fmt.Sprintf("%dx%d", size[0], size[1])
		short, compact := checkPages(state+" with the banner", true)
		if size[1] <= 700 && !short {
			t.Errorf("%s: no short layout under the banner", state)
		}
		// Windows of 700 and more keep the regular chrome; the smallest is compact.
		if (size[1] >= 700 && compact) || (size[1] == minWindowHeight && !compact) {
			t.Errorf("%s: compact chrome = %v", state, compact)
		}
		if target := os.Getenv("MICDROP_DESKTOP_PREVIEW_DIR"); target != "" {
			if size[1] == minWindowHeight {
				send(hwnd, 0x111, uintptr(idGetApp), 0)
				if err := captureWindow(hwnd, target, "update-banner-stores-compact"); err != nil {
					t.Error(err)
				}
				send(hwnd, 0x111, uintptr(idPhones), 0)
			}
			name := map[uintptr]string{minWindowHeight: "update-banner-phones-compact", 700: "update-banner-phones"}[size[1]]
			if name != "" {
				if err := captureWindow(hwnd, target, name); err != nil {
					t.Error(err)
				}
			}
		}
		send(hwnd, 0x111, uintptr(idUpdateBannerDismiss), 0)
		wait(func() bool { return !isVisible(idUpdateBannerText) })
		checkPages(state+" after Later", false)
		before := checks.Load()
		send(hwnd, 0x111, uintptr(idCheckUpdatesNow), 0)
		wait(func() bool { return checks.Load() > before && isVisible(idUpdateBannerText) })
		checkPages(state+" with the banner again", true)
	}
}

func captureWindow(hwnd uintptr, directory, name string) error {
	var area rect
	user32.NewProc("GetWindowRect").Call(hwnd, uintptr(unsafe.Pointer(&area)))
	width, height := int(area.Right-area.Left), int(area.Bottom-area.Top)
	if width < 1 || height < 1 || width > 4096 || height > 4096 {
		return fmt.Errorf("invalid capture dimensions %dx%d", width, height)
	}
	dc, _, _ := gdi32.NewProc("CreateCompatibleDC").Call(0)
	if dc == 0 {
		return fmt.Errorf("cannot create capture DC")
	}
	defer gdi32.NewProc("DeleteDC").Call(dc)
	var info struct {
		Size                   uint32
		Width, Height          int32
		Planes, BitCount       uint16
		Compression, ImageSize uint32
		X, Y                   int32
		Colors, Important      uint32
	}
	info.Size = 40
	info.Width = int32(width)
	info.Height = -int32(height)
	info.Planes = 1
	info.BitCount = 32
	var pixels unsafe.Pointer
	bitmap, _, _ := gdi32.NewProc("CreateDIBSection").Call(dc, uintptr(unsafe.Pointer(&info)), 0, uintptr(unsafe.Pointer(&pixels)), 0, 0)
	if bitmap == 0 || pixels == nil {
		return fmt.Errorf("cannot create capture bitmap")
	}
	defer deleteObject.Call(bitmap)
	old, _, _ := gdi32.NewProc("SelectObject").Call(dc, bitmap)
	defer gdi32.NewProc("SelectObject").Call(dc, old)
	// Service-session PrintWindow returns an empty compositor surface. Render
	// only our native controls through WM_PRINT instead, using window coordinates
	// for children/nonclient and the client origin for our background callback.
	// This is a control render, not a capture of the user's interactive desktop.
	var origin point
	user32.NewProc("ClientToScreen").Call(hwnd, uintptr(unsafe.Pointer(&origin)))
	saved, _, _ := gdi32.NewProc("SaveDC").Call(dc)
	gdi32.NewProc("SetViewportOrgEx").Call(dc, uintptr(origin.X-area.Left), uintptr(origin.Y-area.Top), 0)
	send(hwnd, 0x14, dc, 0) // WM_ERASEBKGND in client coordinates.
	gdi32.NewProc("RestoreDC").Call(dc, saved)
	send(hwnd, 0x317, dc, 2|4|16) // WM_PRINT: nonclient, client, children.
	gdi32.NewProc("GdiFlush").Call()
	raw := unsafe.Slice((*byte)(pixels), width*height*4)
	img := image.NewNRGBA(image.Rect(0, 0, width, height))
	colors := make(map[uint32]struct{})
	for i := 0; i < len(raw); i += 4 {
		img.Pix[i] = raw[i+2]
		img.Pix[i+1] = raw[i+1]
		img.Pix[i+2] = raw[i]
		img.Pix[i+3] = 255
		if len(colors) < 16 {
			colors[uint32(raw[i])|uint32(raw[i+1])<<8|uint32(raw[i+2])<<16] = struct{}{}
		}
	}
	if len(colors) < 8 {
		return fmt.Errorf("%s native preview is blank or missing controls (%d colors)", name, len(colors))
	}
	var encoded bytes.Buffer
	if err := png.Encode(&encoded, img); err != nil {
		return err
	}
	if err := os.MkdirAll(directory, 0700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(directory, name+".png"), encoded.Bytes(), 0600); err != nil {
		return err
	}
	// Emit the small synthetic preview to test output so CI logs retain a copy
	// alongside optional artifact uploads.
	fmt.Printf("MICDROP_UI_PREVIEW %s %s\n", name, base64.StdEncoding.EncodeToString(encoded.Bytes()))
	return nil
}

//go:noinline
func growWinTestStack(depth int) byte {
	var pad [4096]byte
	pad[0] = byte(depth)
	pad[len(pad)-1] = byte(depth >> 8)
	if depth > 0 {
		pad[1] = growWinTestStack(depth - 1)
	}
	return pad[0] ^ pad[1] ^ pad[len(pad)-1]
}

func TestWindowsSendPointerAndTextPreserveGCLifetime(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	const (
		msgReadText = 0x8055
		msgWriteBuf = 0x8056
		hwndMessage = ^uintptr(2) // HWND_MESSAGE ((HWND)-3)
	)

	lstrlenW := kernel32.NewProc("lstrlenW")
	var observedText string
	var sink byte
	wndProc := windows.NewCallback(func(hwnd uintptr, message uint32, wparam, lparam uintptr) uintptr {
		switch message {
		case msgReadText:
			sink ^= growWinTestStack(48)
			for i := 0; i < 64; i++ {
				churn := make([]uint16, 128)
				for j := range churn {
					churn[j] = 0xDEAD
				}
				sink ^= byte(churn[0])
			}
			runtime.GC()
			debug.FreeOSMemory()
			runtime.GC()
			n, _, _ := lstrlenW.Call(lparam)
			units := make([]uint16, int(n)+1)
			if n > 0 {
				moveMemory.Call(uintptr(unsafe.Pointer(&units[0])), lparam, n*2)
				runtime.KeepAlive(units)
			}
			observedText = windows.UTF16ToString(units)
			return uintptr(len(observedText))
		case msgWriteBuf:
			sink ^= growWinTestStack(48)
			runtime.GC()
			debug.FreeOSMemory()
			runtime.GC()
			encoded := utf16.Encode([]rune("Returned item text after GC + stack growth\x00"))
			count := min(len(encoded), int(wparam))
			if count > 0 {
				moveMemory.Call(lparam, uintptr(unsafe.Pointer(&encoded[0])), uintptr(count)*2)
				runtime.KeepAlive(encoded)
			}
			return uintptr(len(encoded) - 1)
		}
		r, _, _ := defWindowProc.Call(hwnd, uintptr(message), wparam, lparam)
		return r
	})

	var instance windows.Handle
	if err := windows.GetModuleHandleEx(2, nil, &instance); err != nil {
		t.Fatal(err)
	}
	className := wide(fmt.Sprintf("MicDrop.GC.Test.%d.%d", os.Getpid(), time.Now().UnixNano()))
	wc := windowClass{Proc: wndProc, Instance: uintptr(instance), ClassName: className}
	wc.Size = uint32(unsafe.Sizeof(wc))
	atom, _, err := registerClass.Call(uintptr(unsafe.Pointer(&wc)))
	runtime.KeepAlive(&wc)
	if atom == 0 {
		t.Fatalf("register test class: %v", err)
	}
	defer func() {
		unregisterClass.Call(uintptr(unsafe.Pointer(className)), uintptr(instance))
		runtime.KeepAlive(className)
	}()

	hwnd, _, err := createWindow.Call(0, uintptr(unsafe.Pointer(className)), uintptr(unsafe.Pointer(className)), 0, 0, 0, 0, 0, hwndMessage, 0, uintptr(instance), 0)
	runtime.KeepAlive(className)
	if hwnd == 0 {
		t.Fatalf("create message-only window: %v", err)
	}
	defer destroyWindow.Call(hwnd)

	for i := 0; i < 40; i++ {
		want := fmt.Sprintf("Dynamic audio endpoint #%d — CABLE Input (VB-Audio Virtual Cable)", i)
		if gotLen := int(sendText(hwnd, msgReadText, 0, want)); gotLen != len(want) || observedText != want {
			t.Fatalf("iter %d: sendText corrupted string during GC: got %q (len=%d), want %q", i, observedText, gotLen, want)
		}

		buf := make([]uint16, 64)
		if n := int32(sendPointer(hwnd, msgWriteBuf, uintptr(len(buf)), &buf[0])); n <= 0 {
			t.Fatalf("iter %d: sendPointer returned %d", i, n)
		}
		if got := windows.UTF16ToString(buf); got != "Returned item text after GC + stack growth" {
			t.Fatalf("iter %d: sendPointer buffer mismatch: got %q", i, got)
		}
	}
	runtime.KeepAlive(sink)
}

func TestStartupCommandMatchesQuotedAndUnquoted(t *testing.T) {
	noSpaces := `C:\Users\alice\AppData\Local\Programs\MicDrop\MicDrop.exe`
	if !startupCommandMatches(`"`+noSpaces+`" desktop --background`, noSpaces) {
		t.Fatal("quoted installer Run value without spaces did not match startupCommandMatches")
	}
	if !startupCommandMatches(noSpaces+` desktop --background`, noSpaces) {
		t.Fatal("unquoted EscapeArg Run value without spaces did not match startupCommandMatches")
	}
	if !startupCommandMatches(`"`+strings.ToLower(noSpaces)+`" desktop --background`, noSpaces) {
		t.Fatal("case-variant Windows path did not match startupCommandMatches")
	}
	withSpaces := `C:\Users\Alice Smith\AppData\Local\Programs\MicDrop\MicDrop.exe`
	if !startupCommandMatches(`"`+withSpaces+`" desktop --background`, withSpaces) {
		t.Fatal("quoted path with spaces did not match startupCommandMatches")
	}
	if startupCommandMatches(`"C:\Other\MicDrop.exe" desktop --background`, noSpaces) {
		t.Fatal("unrelated executable path falsely matched startupCommandMatches")
	}
}

// Keep native focus and window messages on this test's own UI thread.
func newWindowsTestWindow(t *testing.T) *desktopWindow {
	t.Helper()
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)

	var instance windows.Handle
	if err := windows.GetModuleHandleEx(2, nil, &instance); err != nil {
		t.Fatal(err)
	}
	className := wide(fmt.Sprintf("MicDrop.LayoutRepaint.Test.%d.%d", os.Getpid(), time.Now().UnixNano()))
	wc := windowClass{Proc: desktopWndProc, Instance: uintptr(instance), ClassName: className}
	wc.Size = uint32(unsafe.Sizeof(wc))
	atom, _, callErr := registerClass.Call(uintptr(unsafe.Pointer(&wc)))
	runtime.KeepAlive(&wc)
	if atom == 0 {
		t.Fatalf("register test class: %v", callErr)
	}
	t.Cleanup(func() {
		unregisterClass.Call(uintptr(unsafe.Pointer(className)), uintptr(instance))
		runtime.KeepAlive(className)
	})

	u := &desktopWindow{
		instance:        uintptr(instance),
		controller:      NewController(Backend{}),
		settings:        Defaults(),
		directory:       t.TempDir(),
		controls:        make(map[int]control),
		controlByHandle: make(map[uintptr]int),
		dpi:             96,
		labelID:         1000,
	}
	prevActive := activeWindow
	activeWindow = u
	t.Cleanup(func() { activeWindow = prevActive })

	u.colors()
	t.Cleanup(u.releaseGraphics)

	windowTitle := wide("MicDrop Layout Repaint Test")
	hwnd, _, callErr := createWindow.Call(0x10000, uintptr(unsafe.Pointer(className)), uintptr(unsafe.Pointer(windowTitle)), 0xCF0000|0x02000000, 0x80000000, 0x80000000, 880, 750, 0, 0, uintptr(instance), 0)
	runtime.KeepAlive(className)
	runtime.KeepAlive(windowTitle)
	if hwnd == 0 {
		t.Fatalf("create test window: %v", callErr)
	}
	u.hwnd = hwnd
	u.updateControlTheme()
	t.Cleanup(func() {
		// This fixture has no message loop. Let DefWindowProc handle
		// WM_DESTROY so desktopProcedure never posts WM_QUIT to a thread
		// Go can reuse. The earlier cleanup restores prevActive.
		activeWindow = nil
		destroyWindow.Call(hwnd)
	})

	if dpi, _, _ := getDPI.Call(hwnd); dpi != 0 {
		u.dpi = int(dpi)
	}
	u.fonts()
	if err := u.build(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(u.removeTray)

	work, ok := windowWorkArea(hwnd)
	if !ok {
		systemParameters.Call(0x30, 0, uintptr(unsafe.Pointer(&work)), 0)
	}
	width, height := u.scale(880), u.scale(750)
	if work.Right > work.Left {
		width = max(u.scale(minWindowWidth), min(width, int(work.Right-work.Left)-24))
		height = max(u.scale(minWindowHeight), min(height, int(work.Bottom-work.Top)-24))
	}
	setWindowPos.Call(hwnd, 0, 0, 0, uintptr(width), uintptr(height), 0x16)
	u.keepInsideWorkArea()
	u.layout()
	u.selectPage(3) // Options page exercises stacked static labels, checkboxes, and edit fields.
	showWindow.Call(hwnd, 4)
	return u
}

func TestWindowsFixtureDoesNotQuitNextMessageLoop(t *testing.T) {
	// Keep this thread through the fixture's cleanup, as if the next
	// runWindow had been scheduled on the same thread.
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	const marker = 0x8078 // WM_APP + 120
	t.Cleanup(func() {
		peek := user32.NewProc("PeekMessageW")
		var msg windowMessage
		seen := false
		for i := 0; i < 64; i++ {
			ok, _, _ := peek.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0, 1) // PM_REMOVE
			if ok == 0 {
				if !seen {
					t.Error("window cleanup consumed an unrelated thread message")
				}
				return
			}
			switch msg.Message {
			case marker:
				seen = true
			case 0x12: // WM_QUIT
				t.Error("window cleanup left WM_QUIT for the next message loop")
			}
		}
		t.Fatal("test thread's message queue did not empty")
	})
	newWindowsTestWindow(t)
	// A posted message can delay Windows generating WM_QUIT even for
	// PeekMessage calls filtered to request only WM_QUIT.
	post := user32.NewProc("PostThreadMessageW")
	if ok, _, err := post.Call(uintptr(windows.GetCurrentThreadId()), marker, 0, 0); ok == 0 {
		t.Fatal(err)
	}
}

func TestWindowsLayoutRepaintsMovedChildren(t *testing.T) {
	u := newWindowsTestWindow(t)
	hwnd := u.hwnd
	isWindowVisible := user32.NewProc("IsWindowVisible")
	getUpdateRect := user32.NewProc("GetUpdateRect")
	getWindowRect := user32.NewProc("GetWindowRect")
	mapWindowPoints := user32.NewProc("MapWindowPoints")

	boundsOf := func(id int) rect {
		var b rect
		getWindowRect.Call(u.controls[id].handle, uintptr(unsafe.Pointer(&b)))
		mapWindowPoints.Call(0, hwnd, uintptr(unsafe.Pointer(&b)), 2)
		return b
	}
	drainPaint := func() {
		redrawWindow.Call(hwnd, 0, 0, 0x0100|rdwAllChildren) // RDW_UPDATENOW | RDW_ALLCHILDREN
	}
	// Windows can deliver WM_PAINT before the assertion. Observe the actual
	// dirty rectangle before BeginPaint consumes it. A WM_PAINT without a
	// dirty region (or one from a previous layout) proves nothing.
	painted := make(map[uintptr]rect)
	observe := windows.NewCallback(func(h uintptr, msg uint32, wp, lp, id, data uintptr) uintptr {
		if msg == 0xF { // WM_PAINT
			var update rect
			if dirty, _, _ := getUpdateRect.Call(h, uintptr(unsafe.Pointer(&update)), 0); dirty != 0 {
				painted[h] = update
			}
		}
		r, _, _ := themeDefSubclass.Call(h, uintptr(msg), wp, lp)
		return r
	})
	watch := func(h uintptr) {
		t.Helper()
		if ok, _, _ := themeSetSubclass.Call(h, observe, 1, 0); ok == 0 {
			t.Fatal("could not observe layout paints")
		}
	}
	defer func() {
		for _, c := range u.controls {
			themeRemoveSubclass.Call(c.handle, observe, 1)
		}
		themeRemoveSubclass.Call(hwnd, observe, 1)
		painted = nil
	}()
	watch(hwnd)
	for _, c := range u.controls {
		watch(c.handle)
	}
	assertClean := func(stage string) {
		t.Helper()
		if dirty, _, _ := getUpdateRect.Call(hwnd, 0, 0); dirty != 0 {
			t.Fatalf("%s: parent still had a pending update after paint drain", stage)
		}
		for id, c := range u.controls {
			visible, _, _ := isWindowVisible.Call(c.handle)
			if visible == 0 {
				continue
			}
			var upd rect
			if dirty, _, _ := getUpdateRect.Call(c.handle, uintptr(unsafe.Pointer(&upd)), 0); dirty != 0 {
				t.Fatalf("%s: visible control %d (%s) still had pending update rect %+v after paint drain", stage, id, c.class, upd)
			}
		}
		clear(painted)
	}
	assertVisibleChildrenInvalidated := func(stage string) {
		t.Helper()
		var parentUpd rect
		if dirty, _, _ := getUpdateRect.Call(hwnd, uintptr(unsafe.Pointer(&parentUpd)), 0); dirty == 0 && painted[hwnd] == (rect{}) {
			t.Fatalf("%s: parent window was not invalidated", stage)
		}
		visibleCount := 0
		for id, c := range u.controls {
			visible, _, _ := isWindowVisible.Call(c.handle)
			if visible == 0 {
				continue
			}
			var client, upd rect
			getClientRect.Call(c.handle, uintptr(unsafe.Pointer(&client)))
			if client.Right <= client.Left || client.Bottom <= client.Top {
				t.Fatalf("%s: visible control %d (%s) had empty client rect %+v", stage, id, c.class, client)
			}
			dirty, _, _ := getUpdateRect.Call(c.handle, uintptr(unsafe.Pointer(&upd)), 0)
			if dirty == 0 {
				upd = painted[c.handle]
			}
			if upd != client {
				t.Fatalf("%s: visible control %d (%s) was not fully invalidated: dirty=%d upd=%+v want=%+v", stage, id, c.class, dirty, upd, client)
			}
			visibleCount++
		}
		if visibleCount < 20 {
			t.Fatalf("%s: expected at least 20 visible controls on Options page, checked %d", stage, visibleCount)
		}
	}

	drainPaint()
	assertClean("initial")
	titleWithoutBanner := boundsOf(idTitle).Top

	// Show the update banner: every shifted child must be fully invalidated for
	// repaint rather than retaining BitBlted pixels from siblings it crossed.
	u.updateBannerVisible = true
	u.layout()
	u.setBannerVisibility(true)
	u.redraw()
	if got := boundsOf(idTitle).Top; got <= titleWithoutBanner {
		t.Fatalf("header title did not shift down when banner appeared: before=%d after=%d", titleWithoutBanner, got)
	}
	assertVisibleChildrenInvalidated("show update banner")

	drainPaint()
	// The same invalidation must still be observable after a synchronous paint.
	assertVisibleChildrenInvalidated("show update banner after paint")
	assertClean("after show update banner")

	// Hide the update banner and verify the upward shift also invalidates every
	// visible child completely.
	u.updateBannerVisible = false
	u.setBannerVisibility(false)
	u.layout()
	if got := boundsOf(idTitle).Top; got != titleWithoutBanner {
		t.Fatalf("header title did not return to original position after hide: got=%d want=%d", got, titleWithoutBanner)
	}
	assertVisibleChildrenInvalidated("hide update banner")

	drainPaint()
	assertClean("after hide update banner")

	// Resize into the compact layout to verify WM_SIZE -> layout() also
	// invalidates all visible children.
	setWindowPos.Call(hwnd, 0, 0, 0, uintptr(u.scale(minWindowWidth)), uintptr(u.scale(minWindowHeight)), 0x16)
	assertVisibleChildrenInvalidated("resize to compact layout")
	checkWindowsPairingFocus(t, u)
	checkWindowsAccessKeys(t, u)
	checkWindowsPhoneFocus(t, u)
}

// Use the fixture's UI thread. Focus is local to its input queue.
func checkWindowsPhoneFocus(t *testing.T, u *desktopWindow) {
	t.Helper()
	c, emit, _ := testController(t, nil)
	u.controller = c
	u.settings.Notifications = false
	row := DeviceConnection{Key: "phone", UpdatedAt: time.Now(), SettingsSupported: true, Settings: controlSnapshot()}
	row.Settings.Fields = []phonecontrol.Field{{
		Key: "audio.output", Label: "Media output", Group: "Audio", Kind: "choice", Effect: "live",
		Value: json.RawMessage(`"auto"`), Choices: []phonecontrol.Choice{{Value: "auto", Label: "Automatic"}, {Value: "speaker", Label: "Speaker"}},
	}}
	emit(Event{Kind: "phones", Phones: []Phone{{Key: row.Key, Name: "Phone"}}})
	emit(Event{Kind: "session_begin", Session: 1, PhoneKey: row.Key})
	emit(Event{Kind: "session_status", Session: 1, State: "connected"})
	report := func() {
		emit(Event{Kind: "phone_state", Session: 1, Connection: &row})
		u.renderConnections(c.Snapshot())
	}
	child := func(id int) uintptr { return u.controls[id].handle }
	wantFocus := func(stage string, id int) {
		t.Helper()
		if focus, _, _ := getFocus.Call(); focus != child(id) {
			t.Errorf("%s: focus on %d, want %d", stage, u.controlByHandle[focus], id)
		}
	}
	report()
	u.openPhoneSettings()
	send(child(idPhoneSettingsGroup), 0x14E, 1, 0) // CB_SETCURSEL: Audio
	u.phoneSettingsGroupChanged()
	send(child(idPhoneFieldChoice), 0x14E, 1, 0) // Speaker
	setFocus.Call(child(idPhoneSettingsApply))
	wantFocus("before Apply", idPhoneSettingsApply)
	u.applyPhoneSetting()
	if !u.phoneEditor.awaiting || themeEnabled(child(idPhoneSettingsApply)) {
		t.Fatal("output change was not queued")
	}
	wantFocus("waiting for phone", idPhoneSettingsList)

	row.SettingsCommandID = strings.Repeat("c", 32)
	emit(Event{Kind: "phone_settings_queued", Session: 1, PhoneKey: row.Key, SettingsCommandID: row.SettingsCommandID})
	row.Settings.Ack = &phonecontrol.Ack{ID: row.SettingsCommandID, Status: "applied"}
	row.Settings.Fields[0].Value = json.RawMessage(`"speaker"`)
	row.Settings.Revision = strings.Repeat("d", 64)
	report()
	wantFocus("after confirmation", idPhoneSettingsList)
	tab := windowMessage{Window: child(idPhoneSettingsList), Message: 0x100, WParam: 9, LParam: 1} // WM_KEYDOWN, VK_TAB
	isDialogMessage.Call(u.hwnd, uintptr(unsafe.Pointer(&tab)))
	wantFocus("editing output", idPhoneFieldChoice)
	row.Settings.Enabled = false
	row.Settings.Revision = strings.Repeat("e", 64)
	row.Settings.Fields[0].Value = json.RawMessage(`"auto"`)
	report()
	if themeEnabled(child(idPhoneFieldChoice)) || textAt(child(idPhoneFieldChoice)) != "Automatic" {
		t.Error("read-only output did not follow the phone")
	}
	wantFocus("phone disabled editing", idPhoneSettingsList)
	row.Settings = nil
	report()
	wantFocus("settings unavailable", idPhoneSettingsBack)
	setFocus.Call(child(idDeviceList))
	report()
	wantFocus("browsing other phones", idDeviceList)
}

// Use the layout fixture's UI thread and our own HWNDs. No system key events.
func checkWindowsAccessKeys(t *testing.T, u *desktopWindow) {
	t.Helper()
	u.updates = newUpdateManager(Backend{})
	defer func() {
		u.updates.Close()
		u.updates = nil
	}()
	alt := func(key rune) {
		list := u.controls[idDeviceList].handle
		setFocus.Call(list)
		msg := windowMessage{Window: list, Message: 0x106, WParam: uintptr(key), LParam: 1<<29 | 1} // WM_SYSCHAR
		isDialogMessage.Call(u.hwnd, uintptr(unsafe.Pointer(&msg)))
	}

	// Combo mnemonics must not focus an unrelated button when locked,
	// and combo labels must stay enabled so Win32 never draws embossed text.
	u.selectPage(0)
	u.busy = true
	u.tick()
	for _, id := range []int{idCaptureLabel, idMicrophoneLabel, idNetworkLabel} {
		if !themeEnabled(u.controls[id].handle) {
			t.Errorf("label %d was disabled while locked (triggers Win32 embossed text)", id)
		}
		if strings.Contains(textAt(u.controls[id].handle), "&") {
			t.Errorf("locked label %d retained mnemonic %q", id, textAt(u.controls[id].handle))
		}
	}
	alt('m')
	if focus, _, _ := user32.NewProc("GetFocus").Call(); focus == u.controls[idCableHelp].handle {
		t.Error("Alt+M focused Cable setup while the microphone list was disabled")
	}
	// Switching tabs while locked must not re-enable locked combo mnemonics.
	u.selectPage(1)
	if strings.Contains(textAt(u.controls[idNetworkLabel].handle), "&") {
		t.Errorf("locked LAN label regained mnemonic after tab switch: %q", textAt(u.controls[idNetworkLabel].handle))
	}
	u.selectPage(0)
	if strings.Contains(textAt(u.controls[idMicrophoneLabel].handle), "&") {
		t.Errorf("locked microphone label regained mnemonic after tab switch: %q", textAt(u.controls[idMicrophoneLabel].handle))
	}
	alt('m')
	if focus, _, _ := user32.NewProc("GetFocus").Call(); focus == u.controls[idCableHelp].handle {
		t.Error("Alt+M focused Cable setup after tab switch while the microphone list was disabled")
	}
	u.busy = false
	u.tick()
	if !strings.Contains(textAt(u.controls[idMicrophoneLabel].handle), "&") {
		t.Errorf("unlocked microphone label did not restore mnemonic: %q", textAt(u.controls[idMicrophoneLabel].handle))
	}
	alt('m')
	if focus, _, _ := user32.NewProc("GetFocus").Call(); focus != u.controls[idMicrophone].handle {
		t.Error("Alt+M failed to focus the available microphone list")
	}
	checkWindowsStoreTabOrder(t, u)

	u.selectPage(2)
	before := u.updates.Snapshot().StatusText
	alt('u')
	if got := u.updates.Snapshot().StatusText; got != before {
		t.Errorf("Alt+U checked for updates from the hidden Options page: %s", got)
	}
	enabled(u.controls[idApprove].handle, true)
	setText(u.controls[idPhoneSettingsTitle].handle, "Phone settings — M&A")
	alt('a')
	if u.page != 0 {
		t.Errorf("Alt+A did not open Audio with an approval available, page=%d", u.page)
	}
	u.selectPage(1)
	alt('p')
	if u.page != 2 {
		t.Errorf("Alt+P did not open Phones, page=%d", u.page)
	}
	alt('o')
	alt('u')
	if got := u.updates.Snapshot().StatusText; u.page != 3 || got == before {
		t.Errorf("visible Check for updates lost its shortcut, page=%d status=%s", u.page, got)
	}
}

func checkWindowsPairingFocus(t *testing.T, u *desktopWindow) {
	t.Helper()
	previous, notifications := u.controller, u.settings.Notifications
	seen, restart := u.deviceListSeen, u.restartDeviceKey
	defer func() {
		// A saved phone consumes the window's first automatic list selection.
		// Restore the empty layout fixture before other keyboard checks.
		u.controller, u.settings.Notifications = previous, notifications
		u.tick()
		u.deviceListSeen, u.restartDeviceKey = seen, restart
	}()
	c, emit, commands := testController(t, nil)
	u.controller, u.settings.Notifications = c, false
	u.selectPage(2)
	child := func(id int) uintptr { return u.controls[id].handle }
	wantFocus := func(stage string, id int) {
		t.Helper()
		if got, _, _ := getFocus.Call(); got != child(id) {
			t.Errorf("%s: focus on %d, want %d", stage, u.controlByHandle[got], id)
		}
	}
	tab := func(from, to int) {
		t.Helper()
		setFocus.Call(child(from))
		wantFocus("before Tab", from)
		msg := windowMessage{Window: child(from), Message: 0x100, WParam: 9, LParam: 1} // WM_KEYDOWN, VK_TAB
		isDialogMessage.Call(u.hwnd, uintptr(unsafe.Pointer(&msg)))
		wantFocus("after Tab", to)
	}
	for _, action := range []int{idApprove, idReject} {
		emit(Event{Kind: "invitation", Link: "fixture", Expires: time.Now().Add(time.Minute)})
		u.tick()
		setFocus.Call(child(idCopy)) // Don't click or use the clipboard.
		wantFocus("before request", idCopy)
		emit(Event{Kind: "pending", Pending: Pending{ID: "request123", Name: "Example", Key: strings.Repeat("a", 64)}})
		u.tick()
		wantFocus("request arrived", idPending)
		if !strings.Contains(textAt(child(idPending)), "request123") || themeEnabled(child(idCopy)) {
			t.Fatal("request did not replace the invitation")
		}
		tab(idPair, idPending)
		tab(idPending, idApprove)
		tab(idApprove, idReject)
		if action == idReject {
			contrast := u.highContrast
			u.highContrast = true
			tab(idPending, idApprove)
			u.highContrast = contrast
		}
		setFocus.Call(child(action))
		u.tick()
		wantFocus("same request", action)
		emit(Event{Kind: "pairing_closed"})
		u.tick()
		wantFocus("request closed", idPending)
	}

	// A native confirmation can leave focus on the frame even when the
	// action stays enabled. Canceling must leave this request available.
	const no = 7 // IDNO
	emit(Event{Kind: "invitation", Link: "fixture", Expires: time.Now().Add(time.Minute)})
	emit(Event{Kind: "pending", Pending: Pending{ID: "request456", Name: "Example", Key: strings.Repeat("b", 64)}})
	u.tick()
	for _, id := range []int{idPair, idApprove} {
		setFocus.Call(child(id))
		answerWindowsPairingPrompt(t, u, id, "request456", no)
		wantFocus("canceled prompt", idPending)
		if len(commands) != 0 || !strings.Contains(textAt(child(idPending)), "request456") {
			t.Fatal("canceling a prompt changed the pending request")
		}
		tab(idPending, idApprove)
	}
	answerWindowsPairingPrompt(t, u, idApprove, "request456", boxYes)
	wantFocus("approved request", idPending)
	select {
	case cmd := <-commands:
		if cmd.Action != "approve" || cmd.Value != "request456" || len(commands) != 0 {
			t.Fatal("unexpected approval command")
		}
	default:
		t.Fatal("approval missing")
	}
	emit(Event{Kind: "pairing_closed"})
	emit(Event{Kind: "phones", Phones: []Phone{{Key: "saved", Name: "Phone"}}})
	u.tick()
	send(child(idPhoneList), 0x186, 0, 0) // LB_SETCURSEL
	setFocus.Call(child(idRemove))
	answerWindowsPairingPrompt(t, u, idRemove, "Phone key: saved", no)
	wantFocus("canceled removal", idPending)
	if len(commands) != 0 {
		t.Fatal("canceling issued a removal")
	}
	setFocus.Call(child(idRemove))
	wantFocus("before removal", idRemove)
	if err := c.Command(Command{Action: "revoke", Value: "saved"}); err != nil {
		t.Fatal(err)
	}
	u.tick()
	wantFocus("removal queued", idPending)
}
