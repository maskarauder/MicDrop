// SPDX-License-Identifier: MPL-2.0
//go:build linux && amd64

package desktop

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"image/png"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/maskarauder/MicDrop/internal/phonecontrol"
	"github.com/maskarauder/MicDrop/internal/updater"
)

var linuxMainThread = make(chan func(), 4)

// Cold GTK startup, including session/accessibility-bus setup, can exceed ten
// seconds on headless CI before the first window is ready.
const linuxWindowStartupTimeout = 45 * time.Second

func init() {
	runtime.LockOSThread()
}

func TestMain(m *testing.M) {
	done := make(chan int, 1)
	go func() {
		done <- m.Run()
	}()
	for {
		select {
		case fn := <-linuxMainThread:
			fn()
		case code := <-done:
			os.Exit(code)
		}
	}
}

func hasLinuxDisplay() bool {
	return strings.TrimSpace(os.Getenv("DISPLAY")) != "" || strings.TrimSpace(os.Getenv("WAYLAND_DISPLAY")) != ""
}

func TestLinuxSingleInstanceLock(t *testing.T) {
	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, syscall.SIGUSR1)
	defer signal.Stop(sigCh)

	dir := t.TempDir()
	lockFile, already, err := acquireInstanceLock(dir)
	if err != nil || already || lockFile == nil {
		t.Fatalf("first lock failed: already=%v err=%v", already, err)
	}
	defer func() {
		_ = syscall.Flock(int(lockFile.Fd()), syscall.LOCK_UN)
		_ = lockFile.Close()
	}()

	secondFile, secondAlready, err := acquireInstanceLock(dir)
	if err != nil || !secondAlready || secondFile != nil {
		t.Fatalf("second lock did not detect active instance: already=%v err=%v", secondAlready, err)
	}
	select {
	case <-sigCh:
	case <-time.After(2 * time.Second):
		t.Fatal("second instance did not signal primary instance")
	}
}

func TestLinuxDesktopMissingDisplayFailsCleanly(t *testing.T) {
	t.Setenv("DISPLAY", "")
	t.Setenv("WAYLAND_DISPLAY", "")

	dir := t.TempDir()
	finished := make(chan error, 1)
	linuxMainThread <- func() {
		finished <- runWindow(Backend{}, dir, false, true)
	}
	select {
	case err := <-finished:
		if err == nil || !strings.Contains(err.Error(), "Wayland or X11 display") {
			t.Fatalf("expected clean missing-display error, got %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("missing-display check hung")
	}

	lockFile, already, err := acquireInstanceLock(dir)
	if err != nil || already || lockFile == nil {
		t.Fatalf("instance lock was not released on failed display init: already=%v err=%v", already, err)
	}
	_ = syscall.Flock(int(lockFile.Fd()), syscall.LOCK_UN)
	_ = lockFile.Close()
}

// previewSettle outlasts the CSS transitions of the GTK themes the previews use.
const previewSettle = 300 * time.Millisecond

func TestPhoneRemovalConfirmation(t *testing.T) {
	c, emit, commands := testController(t, nil)
	emit(Event{Kind: "phones", Phones: []Phone{{Key: "saved"}, {Key: "other"}}})
	u := desktopWindow{controller: c, headlessTest: true, phoneKeys: []string{"saved", "other"}}
	confirm := false
	calls := 0
	u.modalRunner = func(kind, title, message string) (bool, string) {
		calls++
		if kind != "confirm" || !strings.Contains(message, "active stream") || !strings.Contains(message, "QR code") ||
			!strings.Contains(message, "copied pairing link") || !strings.Contains(message, "waiting request") ||
			!strings.HasSuffix(message, "Phone key: saved") {
			t.Fatalf("missing consequences of phone removal: %q", message)
		}
		if confirm {
			u.phoneKeys = []string{"other", "saved"} // redraw during the prompt
		}
		return confirm, ""
	}
	if err := u.removePhone(c.Snapshot(), 0, "\n"); err != nil || len(commands) != 0 {
		t.Fatal("cancel queued a removal", err)
	}
	confirm = true
	if err := u.removePhone(c.Snapshot(), 0, "\n"); err != nil || len(commands) != 1 {
		t.Fatal("confirmed removal missing", err)
	}
	if cmd := <-commands; cmd.Action != "revoke" || cmd.Value != "saved" {
		t.Fatal("redraw changed the selected phone", cmd)
	}
	if err := u.removePhone(c.Snapshot(), 0, "\n"); err != nil || calls != 2 || len(commands) != 0 {
		t.Fatal("stale click opened another confirmation", err)
	}
}

func TestLinuxDesktopControls(t *testing.T) {
	if !hasLinuxDisplay() {
		if strings.TrimSpace(os.Getenv("MICDROP_DESKTOP_PREVIEW_DIR")) != "" {
			t.Fatal("MICDROP_DESKTOP_PREVIEW_DIR is set, but neither DISPLAY nor WAYLAND_DISPLAY is active")
		}
		t.Skip("Linux GUI test requires DISPLAY or WAYLAND_DISPLAY (run under xvfb-run on headless machines)")
	}

	xdgConfig := filepath.Join(t.TempDir(), "xdg-config")
	t.Setenv("XDG_CONFIG_HOME", xdgConfig)

	started := make(chan func(Event), 1)
	phoneEdits := make(chan Command, 4)
	deviceAudio := make(chan Command, 8)
	hostDone := make(chan struct{})
	finished := make(chan error, 1)

	var cableMissing, moved atomic.Bool
	currentLAN := Network{Interface: "Test LAN", Address: "192.168.1.4"}
	holdDevices := make(chan (<-chan struct{}), 1)
	backend := Backend{
		Networks: func() ([]Network, error) {
			if moved.Load() {
				return []Network{currentLAN}, nil
			}
			return testLAN()
		},
		Run: func(ctx context.Context, _ Settings, commands <-chan Command, emit func(Event)) error {
			emit(Event{Kind: "ready", Message: "LAN control ready (test host)"})
			started <- emit
			defer close(hostDone)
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
			select {
			case resume := <-holdDevices:
				<-resume
			default:
			}
			if cableMissing.Load() {
				return []AudioDevice{{ID: "speaker", Name: "Speakers", Default: true}}, nil
			}
			return []AudioDevice{
				{ID: "speaker", Name: "PipeWire Built-in Audio Analog Stereo (test fixture)", Default: true},
				{ID: "cable", Name: "MicDropCable Virtual Sink (test fixture)"},
				{ID: "usb-b", Name: "USB Audio"},
				{ID: "usb-a", Name: "USB Audio"},
			}, nil
		},
		RemoteStatus: func() (string, error) { return "No remote configuration imported", errors.New("private fixture") },
		ForgetRemote: func() error { return nil },
	}

	directory := t.TempDir()
	settings := Defaults()
	settings.Notifications = false
	settings.Remote = true
	if err := SaveSettings(directory, settings); err != nil {
		t.Fatal(err)
	}

	linuxMainThread <- func() {
		finished <- runWindow(backend, directory, true, true)
	}

	uiDo := func(fn func()) {
		done := make(chan struct{})
		uiTestQueue <- func() {
			fn()
			close(done)
		}
		wakeTestQueue()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("timed out dispatching onto GTK main thread")
		}
	}
	uiRead := func(id int) string {
		var out string
		uiDo(func() { out = uiTextAt(id) })
		return out
	}
	uiEnabledAt := func(id int) bool {
		var out bool
		uiDo(func() { out = uiIsEnabled(id) })
		return out
	}
	uiCheckedAt := func(id int) bool {
		var out bool
		uiDo(func() { out = uiChecked(id) })
		return out
	}
	uiReadOnlyAt := func(id int) bool {
		var out bool
		uiDo(func() { out = uiIsReadOnly(id) })
		return out
	}
	uiClick := func(id int) {
		uiDo(func() { triggerControlForTest(id, 0) })
	}

	exited := false
	defer func() {
		if exited {
			return
		}
		uiDo(func() {
			if activeWindow != nil && activeWindow.directory == directory {
				triggerControlForTest(idExit, 0)
			}
		})
		select {
		case err := <-finished:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(10 * time.Second):
			t.Error("Linux desktop Quit did not finish cleanup")
		}
	}()

	var emit func(Event)
	select {
	case emit = <-started:
	case err := <-finished:
		exited = true
		t.Fatalf("Linux desktop window did not start: %v", err)
	case <-time.After(linuxWindowStartupTimeout):
		t.Fatal("Linux desktop window startup timed out")
	}

	wait := func(condition func() bool) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for !condition() {
			if time.Now().After(deadline) {
				t.Fatal("Linux UI did not reach expected state")
			}
			time.Sleep(20 * time.Millisecond)
		}
	}

	wait(func() bool { return uiRead(idStatus) == "Ready for a paired phone" })
	if hint := uiRead(idQR); !uiEnabledAt(idPair) || hint != qrPlaceholder {
		t.Fatalf("ready pairing card = %q", hint)
	}
	wait(func() bool {
		var count int
		uiDo(func() { count = popupCountForTest(idCapture) })
		return count > 0
	})

	var capSel, micSel, cableIdx, defaultIdx int
	uiDo(func() {
		capSel = uiComboSelected(idCapture)
		micSel = uiComboSelected(idMicrophone)
		defaultIdx = popupFindExactForTest(idCapture, "Default Linux output — PipeWire Built-in Audio… at last refresh")
		cableIdx = popupFindExactForTest(idCapture, "MicDropCable Virtual Sink (test fixture)")
		for _, id := range []int{idCapture, idMicrophone} {
			if popupFindExactForTest(id, "Device 2 — USB Audio") != 3 || popupFindExactForTest(id, "Device 1 — USB Audio") != 4 {
				t.Errorf("same-name devices missing or reordered in audio control %d", id)
			}
		}
	})
	if capSel != 0 || micSel != 0 || defaultIdx != 0 {
		t.Fatalf("initial audio selections wrong: cap=%d mic=%d defaultIdx=%d", capSel, micSel, defaultIdx)
	}
	if cableIdx != 2 {
		t.Fatalf("expected virtual cable at index 2, got %d", cableIdx)
	}
	if uiEnabledAt(idCapture) {
		t.Fatal("capture selection editable while running")
	}
	if !uiReadOnlyAt(idPort) {
		t.Fatal("port must stay read-only while running")
	}

	checkFirstPhoneHints(t, emit, wait, uiRead, uiClick)
	checkRemovalDuringDecision(emit, wait, uiRead, uiEnabledAt, uiClick)

	phoneKey := strings.Repeat("1", 64)
	otherKey := strings.Repeat("2", 64)
	checkFullPhoneListControls(emit, wait, uiRead, uiEnabledAt, phoneKey)
	checkSelectedPhoneInView(t, uiDo, emit, wait, phoneKey)
	emit(Event{Kind: "phones", Phones: []Phone{{Name: "Pixel 9 Pro (test)", Key: phoneKey}, {Name: "Second phone (test)", Key: otherKey}}})
	emit(Event{Kind: "session_begin", Session: 1, PhoneKey: phoneKey})
	emit(Event{Kind: "session_status", Session: 1, State: "connected"})
	wait(func() bool { return uiRead(idStatus) == "Phone connected" })

	waiting := DeviceConnection{Key: phoneKey, UpdatedAt: time.Now(), SettingsSupported: true}
	emit(Event{Kind: "phone_state", Session: 1, Connection: &waiting})
	uiDo(func() { triggerControlForTest(idDeviceList, 2) }) // Double-click opens Phone settings.
	wait(func() bool {
		return strings.Contains(uiRead(idPhoneSettingsStatus), "Waiting for the phone to share")
	})

	older := DeviceConnection{Key: phoneKey, UpdatedAt: time.Now()}
	emit(Event{Kind: "phone_state", Session: 1, Connection: &older})
	wait(func() bool {
		return strings.Contains(uiRead(idPhoneSettingsStatus), "Update MicDrop on the phone")
	})
	if uiEnabledAt(idDeviceSettings) || uiEnabledAt(idPhoneSettingsApply) || uiEnabledAt(idPhoneSettingsReload) {
		t.Fatal("an older phone's settings appeared editable")
	}

	minimum, maximum := 1000, 120000
	phoneSettings := &phonecontrol.Snapshot{
		Version:  1,
		Revision: strings.Repeat("a", 64),
		Enabled:  true,
		Fields: []phonecontrol.Field{
			{Key: "live.audio_enabled", Label: "Play desktop audio", Group: "Live", Kind: "bool", Value: json.RawMessage("true"), Effect: "live"},
			{Key: "audio.fast_recovery", Label: "Fast buffer recovery", Group: "Audio", Kind: "bool", Value: json.RawMessage("true"), Effect: "next_connection"},
			{Key: "connection.recovery_ms", Label: "Recovery window (ms)", Group: "Advanced", Kind: "int", Value: json.RawMessage("90000"), Minimum: &minimum, Maximum: &maximum, Effect: "next_connection"},
		},
	}
	rtt, jitter, buffer, outputQueue := 8.0, 2.0, 60.0, 310.0
	phoneState := DeviceConnection{
		Key:               phoneKey,
		UpdatedAt:         time.Now(),
		MetricsAt:         time.Now(),
		Settings:          phoneSettings,
		SettingsSupported: true,
		Metrics:           ConnectionMetrics{RTTMS: &rtt, JitterMS: &jitter, PlaybackBufferMS: &buffer, OutputQueueMS: &outputQueue},
	}
	emit(Event{Kind: "phone_state", Session: 1, Connection: &phoneState})
	wait(func() bool {
		return uiRead(idDeviceCount) == "1 device connected" && uiEnabledAt(idDeviceSettings)
	})
	wait(func() bool {
		status := uiRead(idPhoneSettingsStatus)
		return uiCheckedAt(idPhoneFieldBool) && uiEnabledAt(idPhoneSettingsApply) &&
			strings.Contains(status, "phone permissions stay on the phone") && !strings.Contains(status, "Reload")
	})
	if !strings.Contains(uiRead(idDeviceMetrics), "RTT 8 ms") {
		t.Fatal("connection statistics did not render with their measured meaning")
	}
	checkDuplexMic(t, emit, wait, uiRead, phoneState, "\n")

	// Traverse GTK's real focus chain. A negative ID denotes the slot
	// around a control, which should only take focus for scrolling.
	checkTab := func(from, want int) {
		t.Helper()
		var got int
		uiDo(func() { got = tabFromForTest(from) })
		if got != want {
			t.Errorf("Tab from %d reached %d, want %d", from, got, want)
		}
	}
	uiClick(idAudio)
	checkTab(idGetApp, idCableHelp) // host running, both pickers and Refresh disabled
	uiClick(idPhones)
	checkTab(idGetApp, idPhoneList)
	checkTab(idPhoneList, idPair)
	uiClick(idGetApp)
	checkTab(idOptions, idGetApp)
	checkTab(idGetApp, idPlayStore)
	checkTab(idPlayStore, idAppleStore)
	uiDo(func() { uiSetText(idStoreGuide, "One\nTwo\nThree\nFour") })
	checkTab(idGetApp, -idStoreGuide)
	uiDo(func() { uiSetText(idStoreGuide, storeGuide) })
	checkTab(idGetApp, idPlayStore)

	// Verify all primary controls lie strictly inside root bounds and do not overlap per page.
	headerFooterIDs := []int{
		idTitle, idStatus, idDeviceMicStatus, idDeviceCount, idDeviceList, idDeviceMetrics,
		idStart, idStop, idDeviceSettings, idDeviceMute, idDeviceDeafen,
		idAudio, idConnection, idPhones, idOptions, idGetApp,
		idMessage, idSave, idLogs, idExit,
	}
	previewDir := os.Getenv("MICDROP_DESKTOP_PREVIEW_DIR")
	for _, page := range []struct {
		id       int
		name     string
		controls []int
	}{
		{idAudio, "audio", []int{idCapture, idMicrophone, idRefreshAudio, idCableHelp}},
		{idConnection, "connection", []int{idNetwork, idRefreshNetwork, idPort, idRemote, idRemoteStatus, idImport, idForget, idFirewall}},
		{idPhones, "phones", []int{idPhoneList, idRemove, idPair, idPending, idApprove, idReject, idQR, idCopy, idExpiry}},
		{idOptions, "options", []int{idStartup, idNotifications, idSaveLogs, idLogRetention, idCheckUpdates, idCheckUpdatesNow, idUpdateStatus}},
		{idGetApp, "get-phone-app", []int{idStoreGuide, idPlayQR, idPlayStore, idAppleQR, idAppleStore, idStoreNext}},
		{idDeviceSettings, "device-settings", []int{idPhoneSettingsTitle, idPhoneSettingsGroup, idPhoneSettingsBack, idPhoneSettingsList, idPhoneFieldLabel, idPhoneFieldBool, idPhoneFieldEffect, idPhoneSettingsApply, idPhoneSettingsReload, idPhoneSettingsStatus}},
	} {
		uiClick(page.id)
		// The tab of the open page is the pressed one: that is how a screen reader learns where it is.
		// The phone settings editor is reached from Phones and has no tab, so there none is pressed.
		for repeat := 0; repeat < 2; repeat++ {
			for _, tab := range []int{idAudio, idConnection, idPhones, idOptions, idGetApp} {
				if pressed := uiCheckedAt(tab); pressed != (tab == page.id) {
					t.Fatalf("tab %d pressed=%v on page %s (click %d)", tab, pressed, page.name, repeat+1)
				}
			}
			if page.id == idDeviceSettings {
				break
			}
			uiClick(page.id) // a second click on the tab of the open page must leave it pressed
		}
		type rect struct{ id, x, y, w, h int }
		var rects []rect
		allIDs := append(append([]int(nil), headerFooterIDs...), page.controls...)
		for _, id := range allIDs {
			var x, y, w, h, winW, winH int
			var ok bool
			uiDo(func() {
				ok, x, y, w, h, winW, winH = controlBoundsForTest(id)
			})
			if !ok || w <= 0 || h <= 0 || x < 0 || y < 0 || x+w > winW || y+h > winH {
				t.Fatalf("control %d outside client bounds on %s: (%d,%d,%d,%d) in %dx%d", id, page.name, x, y, w, h, winW, winH)
			}
			rects = append(rects, rect{id, x, y, w, h})
		}
		for i := 0; i < len(rects); i++ {
			for j := i + 1; j < len(rects); j++ {
				a, b := rects[i], rects[j]
				if a.x < b.x+b.w && a.x+a.w > b.x && a.y < b.y+b.h && a.y+a.h > b.y {
					t.Fatalf("controls %d (%d,%d,%d,%d) and %d (%d,%d,%d,%d) overlap on %s",
						a.id, a.x, a.y, a.w, a.h, b.id, b.x, b.y, b.w, b.h, page.name)
				}
			}
		}
		if previewDir != "" {
			if err := os.MkdirAll(previewDir, 0700); err != nil {
				t.Fatal(err)
			}
			pngPath := filepath.Join(previewDir, page.name+".png")
			// The tab click starts GTK's short CSS color transition; capture its end state.
			time.Sleep(previewSettle)
			var captured bool
			uiDo(func() { captured = capturePNGForTest(pngPath) })
			if !captured {
				t.Fatalf("failed to capture preview %s", pngPath)
			}
			f, err := os.Open(pngPath)
			if err != nil {
				t.Fatal(err)
			}
			img, err := png.Decode(f)
			_ = f.Close()
			if err != nil || img.Bounds().Dx() < 860 || img.Bounds().Dy() < 700 {
				t.Fatalf("invalid preview PNG %s: %v", pngPath, err)
			}
		}
		if page.id == idGetApp {
			// The headless sender reports the URL without opening a browser.
			for _, card := range storeCards {
				uiClick(card.button)
				if got := uiRead(idMessage); got != card.url {
					t.Fatalf("%s opened %q, want %q", card.action, got, card.url)
				}
			}
		}
	}

	uiClick(idDeviceSettings)
	if !uiCheckedAt(idPhoneFieldBool) || !uiEnabledAt(idPhoneSettingsApply) {
		t.Fatal("live phone setting did not load")
	}
	uiDo(func() { checkPhoneFieldAccessibility(t, emit, phoneState) })
	checkReselectAfterFailedEdits(t, uiDo, emit, &phoneState, phoneEdits)
	uiClick(idPhoneFieldBool)
	checkPhoneDraftDuringReportGap(t, uiDo, wait, emit, phoneState)
	uiDo(func() {
		if next := tabFromForTest(idPhoneFieldBool); next != idPhoneSettingsApply {
			t.Errorf("Tab from the active setting reached %d, want Apply", next)
		}
		triggerControlForTest(idPhoneSettingsApply, 0)
		if !focusedForTest(idPhoneSettingsList) {
			t.Error("disabling Apply lost keyboard focus on the setting")
		}
	})
	select {
	case command := <-phoneEdits:
		emit(Event{Kind: "phone_settings_queued", PhoneKey: command.Value, Session: command.Session, SettingsCommandID: strings.Repeat("c", 32)})
		if command.Value != phoneKey || command.Session != 1 || command.Settings == nil || command.Settings.BaseRevision != phoneSettings.Revision || string(command.Settings.Changes["live.audio_enabled"]) != "false" {
			t.Fatalf("wrong selected-device update: %+v", command)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("device setting did not reach the host")
	}
	reselectPendingPhone(t, uiDo)

	phoneSettings = phonecontrol.CloneSnapshot(phoneSettings)
	phoneSettings.Revision = strings.Repeat("b", 64)
	phoneSettings.Fields[0].Value = json.RawMessage("false")
	phoneSettings.Ack = &phonecontrol.Ack{ID: strings.Repeat("c", 32), Status: "applied", Message: "Setting applied on the phone."}
	phoneState.SettingsCommandID = phoneSettings.Ack.ID
	phoneState.Settings, phoneState.UpdatedAt, phoneState.SettingsMessage = phoneSettings, time.Now(), "Setting applied on the phone."
	emit(Event{Kind: "phone_state", Session: 1, Connection: &phoneState})
	wait(func() bool { return !uiCheckedAt(idPhoneFieldBool) && uiEnabledAt(idPhoneSettingsApply) })

	phoneSettings = phonecontrol.CloneSnapshot(phoneSettings)
	phoneSettings.Revision = strings.Repeat("d", 64)
	phoneSettings.Fields[0].Value = json.RawMessage("true")
	phoneState.Settings, phoneState.UpdatedAt = phoneSettings, time.Now()
	emit(Event{Kind: "phone_state", Session: 1, Connection: &phoneState})
	wait(func() bool {
		return !uiEnabledAt(idPhoneSettingsApply) && strings.Contains(uiRead(idPhoneSettingsStatus), "Reload")
	})

	uiClick(idPhoneSettingsReload)
	if !uiCheckedAt(idPhoneFieldBool) || !uiEnabledAt(idPhoneSettingsApply) {
		t.Fatal("Reload did not recover from a concurrent phone edit")
	}
	uiDo(func() {
		if next := tabFromForTest(idPhoneSettingsReload); next != idLogs {
			t.Errorf("Tab out of the editor reached %d, want Open logs", next)
		}
	})

	phoneSettings = phonecontrol.CloneSnapshot(phoneSettings)
	phoneSettings.Enabled = false
	phoneSettings.Revision = strings.Repeat("e", 64)
	phoneState.Settings, phoneState.UpdatedAt = phoneSettings, time.Now()
	emit(Event{Kind: "phone_state", Session: 1, Connection: &phoneState})
	wait(func() bool {
		return strings.Contains(uiRead(idPhoneSettingsStatus), "Allow computer") && !uiEnabledAt(idPhoneSettingsApply)
	})
	uiDo(func() {
		if !focusedForTest(idLogs) {
			t.Error("read-only update took focus from Open logs")
		}
	})
	checkReadOnlyPhoneChange(t, emit, phoneState, func() {
		uiDo(func() { activeWindow.renderConnections(activeWindow.controller.Snapshot()) })
	}, uiCheckedAt, uiEnabledAt)

	phoneSettings = phonecontrol.CloneSnapshot(phoneSettings)
	phoneSettings.Enabled = true
	phoneSettings.Revision = strings.Repeat("f", 64)
	phoneState.Settings, phoneState.UpdatedAt = phoneSettings, time.Now()
	emit(Event{Kind: "phone_state", Session: 1, Connection: &phoneState})
	wait(func() bool { return strings.Contains(uiRead(idPhoneSettingsStatus), "Reload") })
	uiClick(idPhoneSettingsReload)
	uiDo(func() {
		if next := tabFromForTest(idPhoneSettingsList); next != idPhoneFieldBool {
			t.Errorf("Tab after reloading reached %d, want the live switch", next)
		}
	})

	emit(Event{Kind: "session_end", Session: 1, Message: "receiver_pause"})
	wait(func() bool {
		return strings.Contains(uiRead(idDeviceCount), "0 devices connected") &&
			strings.Contains(uiRead(idDeviceMetrics), "last reported") &&
			strings.Contains(uiRead(idPhoneSettingsStatus), "Resume or reconnect it")
	})
	if uiEnabledAt(idDeviceSettings) || uiEnabledAt(idPhoneSettingsApply) {
		t.Fatal("paused phone controls remained available")
	}
	uiDo(func() {
		if !focusedForTest(idPhoneSettingsBack) {
			t.Error("hiding the phone settings left focus off Back")
		}
	})

	emit(Event{Kind: "session_begin", Session: 2, PhoneKey: phoneKey, Resuming: true})
	emit(Event{Kind: "session_status", Session: 2, State: "connected"})
	phoneState.clearSettingsCommand()
	phoneState.UpdatedAt = time.Now()
	emit(Event{Kind: "phone_state", Session: 2, Connection: &phoneState})
	wait(func() bool {
		return strings.Contains(uiRead(idPhoneSettingsStatus), "Reload") && !uiEnabledAt(idPhoneSettingsApply)
	})
	uiClick(idPhoneSettingsReload)
	if !uiEnabledAt(idPhoneSettingsApply) {
		t.Fatal("explicit reload did not rebind editor after same-phone resume")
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
			if got := uiRead(idDeviceMute); got != "Updating…" {
				t.Fatalf("pending mute button = %q, want Updating…", got)
			}
		}
		if wantDeafened != lastSavedAudio.Deafened {
			if got := uiRead(idDeviceDeafen); got != "Updating…" {
				t.Fatalf("pending deafen button = %q, want Updating…", got)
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
		result := Event{Kind: "device_audio", PhoneKey: cmd.Value, RequestID: cmd.RequestID, Audio: &audio}
		if wantMuted && !wantDeafened {
			// The host applied Mute, but the settings directory became unwritable.
			// Use a regular file as the directory, which also fails under root.
			var warning string
			uiDo(func() {
				activeWindow.directory = filepath.Join(directory, "desktop-v1.json")
				emit(result)
				activeWindow.tick()
				activeWindow.tick()
				warning = uiTextAt(idDeviceMetrics)
				activeWindow.directory = directory
			})
			if !strings.Contains(warning, "not saved") || uiRead(idDeviceMute) != "Unmute" {
				t.Fatalf("missing live mute or save warning: button=%q metrics=%q", uiRead(idDeviceMute), warning)
			}
		} else {
			emit(result)
		}
		wantMuteLabel, wantDeafenLabel := "Mute", "Deafen"
		if wantMuted {
			wantMuteLabel = "Unmute"
		}
		if wantDeafened {
			wantDeafenLabel = "Undeafen"
		}
		wait(func() bool {
			if uiRead(idDeviceMute) != wantMuteLabel || uiRead(idDeviceDeafen) != wantDeafenLabel || strings.Contains(uiRead(idDeviceMetrics), "not saved") {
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
	uiClick(idDeviceMute)
	expectAudio(true, false)
	if uiRead(idDeviceMute) != "Unmute" || uiRead(idDeviceDeafen) != "Deafen" {
		t.Fatalf("mute toggled unexpected labels: %q / %q", uiRead(idDeviceMute), uiRead(idDeviceDeafen))
	}
	uiClick(idDeviceDeafen)
	expectAudio(true, true)
	uiClick(idDeviceMute)
	expectAudio(false, true)
	uiClick(idDeviceDeafen)
	expectAudio(false, false)
	checkOpenPhoneRemoved(t, uiDo, emit, otherKey)
	checkLateAudioClick(t, uiDo, otherKey)

	if uiRead(idLogWarning) != "" {
		t.Fatal("unexpected log warning")
	}
	emit(Event{Kind: "log_incomplete"})
	wait(func() bool { return uiRead(idLogWarning) == "Log incomplete. Copy phone report." })
	uiClick(idStop)
	select {
	case <-hostDone:
	case <-time.After(5 * time.Second):
		t.Fatal("Stop did not cancel host")
	}
	wait(func() bool { return uiRead(idStatus) == "Stopped" })
	if hint := uiRead(idQR); uiEnabledAt(idPair) || !uiEnabledAt(idStart) || !strings.Contains(hint, "Start host") {
		t.Fatalf("stopped pairing card = %q", hint)
	}
	if uiRead(idLogWarning) == "" {
		t.Fatal("Stop hid the log warning")
	}
	if uiEnabledAt(idCopy) {
		t.Fatal("stopped invitation remains copyable")
	}
	if !uiEnabledAt(idCapture) {
		t.Fatal("settings still disabled after cleanup")
	}
	uiClick(idAudio)
	checkTab(idGetApp, idCapture)
	if uiReadOnlyAt(idPort) {
		t.Fatal("port remains read-only after cleanup")
	}

	// Refreshing devices while the LAN port is being edited must preserve
	// both unsaved routes without committing them to the settings file.
	uiDo(func() {
		uiComboItems(idCapture, []string{"Default", "Speakers", "Cable"}, 1)
		uiComboItems(idMicrophone, []string{"Disabled", "Speakers", "Cable"}, 2)
		uiSetText(idPort, "")
	})
	uiClick(idRefreshAudio)
	wait(func() bool { return uiEnabledAt(idRefreshAudio) })
	uiDo(func() {
		capSel = uiComboSelected(idCapture)
		micSel = uiComboSelected(idMicrophone)
	})
	if capSel != 1 || micSel != 2 || uiRead(idPort) != "" {
		t.Fatalf("refresh during port edit: capture=%d microphone=%d port=%q, want 1, 2 and blank", capSel, micSel, uiRead(idPort))
	}

	// Mute and Deafen save the phone's audio and nothing else: a port typed
	// on screen stays unsaved, also once the lists have been refreshed.
	uiDo(func() { uiSetText(idPort, "9876") })
	uiClick(idRefreshNetwork)
	wait(func() bool { return uiEnabledAt(idRefreshNetwork) })
	uiClick(idDeviceMute)
	if muted, err := LoadSettings(directory); err != nil || muted.Port != settings.Port || !muted.DeviceAudio[otherKey].Muted || len(muted.DeviceAudio) != 1 {
		t.Fatalf("Mute after a refresh saved port %d and audio=%+v (err %v), want port %d and only the remaining phone muted", muted.Port, muted.DeviceAudio, err, settings.Port)
	} else if muted.CaptureDevice != settings.CaptureDevice || muted.MicrophoneDevice != settings.MicrophoneDevice {
		t.Fatal("Mute after a refresh saved the unsaved audio routes")
	}
	if got := uiRead(idPort); got != "9876" {
		t.Fatalf("Mute replaced the typed port with %q", got)
	}
	uiClick(idDeviceMute)

	uiClick(idOptions)
	// A rejected startup must leave both the saved profile and the edits
	// on screen alone. The user can still correct them.
	uiDo(func() { uiSetText(idLogRetention, "7") })
	autostartFile := filepath.Join(xdgConfig, "autostart", "micdrop.desktop")
	checkUnchanged := func() {
		t.Helper()
		if uiCheckedAt(idStartup) || uiRead(idStatus) != "Stopped" {
			t.Fatal("rejected startup enabled sign-in or started the host")
		}
		if _, err := os.Stat(autostartFile); !os.IsNotExist(err) {
			t.Fatalf("failed startup created a login entry: %v", err)
		}
		if got, err := LoadSettings(directory); err != nil || !got.Equal(settings) {
			t.Fatalf("failed startup saved the draft: port=%d logs=%d capture=%q mic=%q, err=%v",
				got.Port, got.LogRetention, got.CaptureDevice, got.MicrophoneDevice, err)
		}
		if uiRead(idPort) != "9876" || uiRead(idLogRetention) != "7" {
			t.Fatal("failed startup discarded unsaved edits")
		}
	}
	rejectStartup := func(reason string) {
		t.Helper()
		uiClick(idStartup)
		wait(func() bool { return uiEnabledAt(idSave) })
		if msg := uiRead(idMessage); !strings.Contains(msg, reason) || strings.Contains(msg, "private fixture") {
			t.Fatalf("startup should reject %q and explain the problem, got %q", reason, msg)
		}
		checkUnchanged()
	}
	rejectStartup("LAN adapter")
	uiDo(func() {
		uiComboItems(idNetwork, []string{"Choose", "Test LAN"}, 1)
		uiComboItems(idMicrophone, []string{"Disabled", "Speakers", "Cable"}, 1)
	})
	rejectStartup("feedback loop")
	uiDo(func() { uiComboItems(idMicrophone, []string{"Disabled", "Speakers", "Cable"}, 2) })
	rejectStartup("remote connections")
	uiDo(func() { uiCheck(idRemote, false) })
	// The virtual cable was present at Refresh, but has since disappeared.
	cableMissing.Store(true)
	rejectStartup("Refresh devices")
	uiClick(idRefreshAudio)
	wait(func() bool { return uiEnabledAt(idSave) })
	// The adapter gets a new address and the selected cable returns
	// between Refresh and the next sign-in check.
	cableMissing.Store(false)
	moved.Store(true)
	checkInventory := func(fresh bool) {
		t.Helper()
		uiDo(func() {
			selected := func(id int, label string) bool {
				row := popupFindExactForTest(id, label)
				return row >= 0 && uiComboSelected(id) == row
			}
			if selected(idMicrophone, "MicDropCable Virtual Sink (test fixture)") != fresh ||
				selected(idNetwork, currentLAN.Label()) != fresh {
				t.Errorf("returned cable and new address should be selected only after save (saved=%v)", fresh)
			}
			if uiTextAt(idRemoteStatus) != "No remote configuration imported" {
				t.Error("device check lost remote status")
			}
		})
	}
	checkInventory(false)

	// Stop or clearing the checkbox must cancel a pending sign-in change
	// even if the check later succeeds.
	for _, cancel := range []int{idStop, idStartup} {
		resume := make(chan struct{})
		release := sync.OnceFunc(func() { close(resume) })
		defer release()
		holdDevices <- resume
		uiClick(idStartup)
		wait(func() bool { return uiRead(idStatus) == "Checking sign-in settings…" })
		if !uiCheckedAt(idStartup) || !uiEnabledAt(idStartup) || !uiEnabledAt(idStop) {
			t.Fatal("sign-in change should be cancellable while checking devices")
		}
		uiClick(cancel)
		release()
		wait(func() bool { return uiEnabledAt(idSave) })
		checkUnchanged()
		checkInventory(false)
	}

	// Retry with the cable attached. This must not launch the host now.
	// A registration failure comes after the settings file has been saved.
	if err := os.MkdirAll(autostartFile, 0700); err != nil {
		t.Fatal(err)
	}
	// A real error dialog leaves the footer alone. The default headless
	// handler writes the dialog text there, masking a stale success.
	var dialog string
	captureError := func(kind, _, message string) (bool, string) {
		if kind == "error" {
			dialog = message
		}
		return false, ""
	}
	uiDo(func() { activeWindow.modalRunner = captureError })
	uiClick(idStartup)
	wait(func() bool { return uiEnabledAt(idSave) })
	uiDo(func() { activeWindow.modalRunner = nil })
	if uiCheckedAt(idStartup) || !strings.Contains(dialog, "Settings saved, but") {
		t.Fatalf("registration failure after saving should be clear: %q", dialog)
	}
	if msg := uiRead(idMessage); !strings.Contains(msg, "Settings saved, but") {
		t.Errorf("sign-in failure missing after dismissing dialog: %q", msg)
	}
	checkInventory(true)
	if got, err := LoadSettings(directory); err != nil || got.AddressHint != currentLAN.Address {
		t.Fatalf("sign-in check saved address %q, want %q (%v)", got.AddressHint, currentLAN.Address, err)
	}
	if err := os.Remove(autostartFile); err != nil {
		t.Fatal(err)
	}

	uiClick(idStartup)
	wait(func() bool { return uiEnabledAt(idSave) })
	if !uiCheckedAt(idStartup) || uiRead(idStatus) != "Stopped" {
		t.Fatal("enabling XDG autostart should leave the host stopped")
	}
	if got, err := LoadSettings(directory); err != nil || got.Remote || got.Interface == "" || got.Port != 9876 ||
		got.LogRetention != 7 || got.CaptureDevice != "speaker" || got.MicrophoneDevice != "cable" {
		t.Fatal("startup did not save the corrected draft", err)
	}
	if _, err := os.Stat(autostartFile); err != nil {
		t.Fatalf("expected XDG autostart file %s: %v", autostartFile, err)
	}
	// Disabling sign-in remains available even during a slow device refresh.
	uiDo(func() { uiCheck(idRemote, true) })
	refresh := make(chan struct{})
	complete := sync.OnceFunc(func() { close(refresh) })
	defer complete()
	holdDevices <- refresh
	uiClick(idRefreshAudio)
	if !uiEnabledAt(idStartup) || uiEnabledAt(idSave) {
		t.Fatal("could not turn off startup while refreshing devices")
	}
	uiClick(idStartup)
	complete()
	wait(func() bool { return uiEnabledAt(idSave) })
	if uiCheckedAt(idStartup) {
		t.Fatal("XDG autostart checkbox did not disable")
	}
	if _, err := os.Stat(autostartFile); !os.IsNotExist(err) {
		t.Fatalf("expected XDG autostart file removal, got %v", err)
	}
	if got, err := LoadSettings(directory); err != nil || got.Remote {
		t.Fatalf("disabling startup changed saved remote setting: remote=%v err=%v", got.Remote, err)
	}

	// Forget must clear even an unsaved opt-in. Keep the draft port on
	// screen and save no other edits alongside the LAN-only preference.
	before, err := LoadSettings(directory)
	if err != nil {
		t.Fatal(err)
	}
	uiClick(idConnection)
	uiDo(func() {
		uiSetText(idPort, "9822")
		activeWindow.modalRunner = func(kind, _, _ string) (bool, string) { return kind == "confirm", "" }
	})
	uiClick(idForget)
	wait(func() bool { return uiEnabledAt(idForget) })
	uiDo(func() { activeWindow.modalRunner = nil })
	before.Remote = false
	if got, err := LoadSettings(directory); err != nil || !got.Equal(before) || uiCheckedAt(idRemote) || uiRead(idPort) != "9822" {
		t.Fatalf("Forget failed to isolate LAN-only preference: %+v, %v", got, err)
	}
	uiDo(func() { uiSetText(idPort, "9876") })
	uiClick(idOptions)
	uiClick(idNotifications)
	if !uiCheckedAt(idNotifications) {
		t.Fatal("checkbox did not toggle on")
	}
	uiClick(idNotifications)
	if uiCheckedAt(idNotifications) {
		t.Fatal("checkbox did not toggle off")
	}
	if !uiCheckedAt(idSaveLogs) {
		t.Fatal("logging did not default on")
	}
	if !uiCheckedAt(idCheckUpdates) {
		t.Fatal("automatic update checks did not default on")
	}
	uiDo(func() { uiSetText(idLogRetention, "3") })
	uiClick(idSaveLogs)
	uiClick(idCheckUpdates)
	uiClick(idSave)
	saved, err := LoadSettings(directory)
	if err != nil || saved.SaveLogs || saved.LogRetention != 3 || saved.CheckUpdates || saved.Port != 9876 ||
		saved.CaptureDevice != "speaker" || saved.MicrophoneDevice != "cable" {
		t.Fatalf("unexpected saved settings: %+v err=%v", saved, err)
	}

	// Disabling logs must not lock an invalid draft into a read-only field
	// and block the next Save or Start. Keep the last saved limit instead.
	for _, draft := range []string{"", "10001"} {
		uiClick(idSaveLogs)
		uiDo(func() { uiSetText(idLogRetention, draft) })
		uiClick(idSaveLogs)
		if got := uiRead(idLogRetention); got != "3" {
			t.Fatalf("turning logs off with limit %q left %q, want saved limit 3", draft, got)
		}
		uiClick(idSave)
		if got, err := LoadSettings(directory); err != nil || got.SaveLogs || got.LogRetention != 3 {
			t.Fatalf("saving with logs off: logs=%t limit=%d error=%v", got.SaveLogs, got.LogRetention, err)
		}
	}

	// Each action that saves the form can reject an invalid draft. Also
	// fail to write a valid one, with the old file still present.
	uiClick(idConnection)
	for _, tc := range []struct {
		name   string
		action int
		draft  string
	}{
		{"Save", idSave, ""},
		{"Start", idStart, ""},
		{"enable sign-in", idStartup, ""},
		{"Save", idSave, "9877"},
	} {
		uiDo(func() {
			dialog = ""
			activeWindow.modalRunner = captureError
			uiSetText(idPort, tc.draft)
			if tc.action == idStartup {
				triggerControlForTest(idOptions, 0)
			}
			if tc.draft != "" {
				activeWindow.directory = filepath.Join(directory, "desktop-v1.json") // Force a write failure.
			}
			triggerControlForTest(tc.action, 0)
			activeWindow.directory = directory
			activeWindow.modalRunner = nil
		})
		if msg := uiRead(idMessage); dialog == "" || msg != "Settings not saved." {
			t.Errorf("failed %s with port %q: dialog %q, footer %q", tc.name, tc.draft, dialog, msg)
		}
		if tc.action == idStartup {
			if uiCheckedAt(idStartup) {
				t.Error("rejected draft left sign-in enabled")
			}
			uiClick(idConnection)
		}
		if got, err := LoadSettings(directory); err != nil || !got.Equal(saved) || uiRead(idPort) != tc.draft {
			t.Fatalf("failed %s changed the profile or discarded draft %q: %v", tc.name, tc.draft, err)
		}
		uiDo(func() { uiSetText(idPort, "9876") })
		uiClick(idSave)
		if msg := uiRead(idMessage); msg != "Settings saved." {
			t.Errorf("successful retry left stale guidance: %q", msg)
		}
	}
}

// Check the native ATK objects. GTK reuses the same controls as the user
// moves through settings, even between fields of the same kind.
func checkPhoneFieldAccessibility(t *testing.T, emit func(Event), phone DeviceConnection) {
	t.Helper()
	if name, _ := accessibleTextForTest(idPhoneSettingsList); name != "Phone settings" {
		t.Errorf("settings list accessible name = %q", name)
	}
	minimum, maximum := 0, 15
	row := copyConnection(phone)
	row.Settings.Fields = append(row.Settings.Fields,
		phonecontrol.Field{Key: "live.microphone_muted", Label: "Microphone muted", Group: "Live", Kind: "bool",
			Value: json.RawMessage("false"), Effect: "live"},
		phonecontrol.Field{Key: "live.volume", Label: "Android media volume", Group: "Live", Kind: "int",
			Value: json.RawMessage("5"), Minimum: &minimum, Maximum: &maximum, Effect: "live"},
		phonecontrol.Field{Key: "audio.output", Label: "Media output", Group: "Audio", Kind: "choice",
			Value: json.RawMessage(`"speaker"`), Choices: []phonecontrol.Choice{
				{Value: "speaker", Label: "Speaker"}, {Value: "auto", Label: "Automatic"},
			},
			Effect: "next_connection"},
	)
	row.Settings.Revision = strings.Repeat("b", 64)
	emit(Event{Kind: "phone_state", Session: 1, Connection: &row})
	check := func(group, field string, id int, wantName, wantDetail string) {
		t.Helper()
		e := activeWindow.phoneEditor
		e.group, e.field = group, field
		triggerControlForTest(idPhoneSettingsReload, 0)
		if name, detail := accessibleTextForTest(idPhoneSettingsGroup); name != group || detail != "Settings group" {
			t.Errorf("group %s accessible name = %q, description = %q", group, name, detail)
		}
		name, detail := accessibleTextForTest(id)
		if !controlVisibleForTest(id) || name != wantName || !strings.Contains(detail, wantDetail) {
			t.Errorf("%s accessible name = %q, description = %q", field, name, detail)
		}
		if next := tabFromForTest(idPhoneSettingsList); next != id {
			t.Errorf("Tab from settings list reached %d, want %s editor (%d)", next, field, id)
		}
	}
	check("Live", "live.microphone_muted", idPhoneFieldBool, "Microphone muted", "current connection only")
	if _, detail := accessibleTextForTest(idPhoneFieldBool); !strings.Contains(detail, "Mute is saved") {
		t.Errorf("missing saved Mute explanation: %q", detail)
	}
	check("Live", "live.volume", idPhoneFieldInt, "Android media volume", "0–15")
	if got := uiTextAt(idPhoneFieldInt); got != "5" {
		t.Errorf("volume value = %q", got)
	}
	check("Audio", "audio.output", idPhoneFieldChoice, "Speaker", "Media output")
	if _, detail := accessibleTextForTest(idPhoneFieldChoice); !strings.Contains(detail, "next connection") {
		t.Errorf("missing deferred output explanation: %q", detail)
	}
	// Switching away from a headset mic lets the same output field switch
	// the current route. The picker still saves the choice for next time.
	row.Settings.Fields[len(row.Settings.Fields)-1].Effect = "live"
	row.Settings.Revision = strings.Repeat("c", 64)
	emit(Event{Kind: "phone_state", Session: 1, Connection: &row})
	check("Audio", "audio.output", idPhoneFieldChoice, "Speaker", "saves your output choice")
	uiComboItems(idPhoneFieldChoice, []string{"Speaker", "Automatic"}, 1)
	if name, detail := accessibleTextForTest(idPhoneFieldChoice); name != "Automatic" || !strings.Contains(detail, "Media output") {
		t.Errorf("new choice name = %q, description = %q", name, detail)
	}
	emit(Event{Kind: "phone_state", Session: 1, Connection: &phone})
	check("Live", "live.audio_enabled", idPhoneFieldBool, "Play desktop audio", "current connection")
	// Overflowing instructions keep their own scroll stop. A short hint does not.
	effect := uiTextAt(idPhoneFieldEffect)
	uiSetText(idPhoneFieldEffect, strings.Repeat("Long setting explanation. ", 32))
	if next := tabFromForTest(idPhoneFieldBool); next != -idPhoneFieldEffect {
		t.Errorf("Tab skipped the scrollable explanation, reached %d", next)
	}
	uiSetText(idPhoneFieldEffect, effect)
	if next := tabFromForTest(idPhoneFieldBool); next != idPhoneSettingsApply {
		t.Errorf("Tab after shortening the explanation reached %d, want Apply", next)
	}
}

func TestLinuxUpdateBannerAndCheck(t *testing.T) {
	if !hasLinuxDisplay() {
		t.Skip("Linux GUI test requires DISPLAY or WAYLAND_DISPLAY")
	}
	prevDelay := updateAutoCheckDelay
	updateAutoCheckDelay = 0
	defer func() { updateAutoCheckDelay = prevDelay }()

	started := make(chan struct{}, 1)
	var checks atomic.Int32
	finished := make(chan error, 1)
	release := &updater.Release{
		Version: "0.9.9",
		PageURL: updater.ReleasePageBaseURL + "0.9.9",
	}
	backend := Backend{
		Run: func(ctx context.Context, _ Settings, _ <-chan Command, emit func(Event)) error {
			emit(Event{Kind: "ready", Message: "LAN control ready (test host)"})
			started <- struct{}{}
			<-ctx.Done()
			return nil
		},
		Devices: func() ([]AudioDevice, error) {
			return []AudioDevice{{ID: "speaker", Name: "PipeWire Output (test fixture)", Default: true}}, nil
		},
		RemoteStatus: func() (string, error) { return "No remote configuration imported", nil },
		CheckUpdate: func(_ context.Context, _ bool) (*updater.Release, error) {
			checks.Add(1)
			return release, nil
		},
	}

	directory := t.TempDir()
	settings := Defaults()
	settings.Notifications = false
	if err := SaveSettings(directory, settings); err != nil {
		t.Fatal(err)
	}

	linuxMainThread <- func() {
		finished <- runWindow(backend, directory, true, true)
	}

	select {
	case <-started:
	case err := <-finished:
		t.Fatalf("Linux update test window did not start: %v", err)
	case <-time.After(linuxWindowStartupTimeout):
		t.Fatal("Linux update test window startup timed out")
	}

	uiDo := func(fn func()) {
		done := make(chan struct{})
		uiTestQueue <- func() {
			fn()
			close(done)
		}
		wakeTestQueue()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("timed out dispatching onto GTK main thread")
		}
	}
	uiRead := func(id int) string {
		var out string
		uiDo(func() { out = uiTextAt(id) })
		return out
	}
	uiClick := func(id int) {
		uiDo(func() { triggerControlForTest(id, 0) })
	}
	bannerVisible := func() bool {
		var visible bool
		uiDo(func() { visible = activeWindow != nil && activeWindow.updateBannerVisible })
		return visible
	}
	wait := func(condition func() bool) {
		t.Helper()
		end := time.Now().Add(linuxWindowStartupTimeout)
		for !condition() {
			if time.Now().After(end) {
				t.Fatal("Linux update UI did not reach expected state")
			}
			time.Sleep(20 * time.Millisecond)
		}
	}

	wait(func() bool { return bannerVisible() })
	defer func() {
		uiClick(idExit)
		select {
		case err := <-finished:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(10 * time.Second):
			t.Error("Linux update test Quit did not finish cleanup")
		}
	}()

	if !strings.Contains(uiRead(idUpdateBannerText), "0.9.9") {
		t.Fatalf("unexpected banner text: %q", uiRead(idUpdateBannerText))
	}
	if got := uiRead(idUpdateBannerAction); got != "Download update" {
		t.Fatalf("banner action label = %q, want Download update", got)
	}

	uiClick(idOptions)
	type rect struct{ id, x, y, w, h int }
	var rects []rect
	var titleYWithBanner int
	for _, id := range []int{
		idUpdateBannerText, idUpdateBannerAction, idUpdateBannerDismiss,
		idTitle, idStatus, idDeviceMicStatus, idDeviceCount, idDeviceList, idDeviceMetrics,
		idStart, idStop, idDeviceSettings, idDeviceMute, idDeviceDeafen,
		idAudio, idConnection, idPhones, idOptions, idGetApp,
		idStartup, idNotifications, idSaveLogs, idLogRetention,
		idCheckUpdates, idCheckUpdatesNow, idUpdateStatus,
		idMessage, idSave, idLogs, idExit,
	} {
		var x, y, w, h, winW, winH int
		var ok bool
		uiDo(func() { ok, x, y, w, h, winW, winH = controlBoundsForTest(id) })
		if !ok || w <= 0 || h <= 0 || x < 0 || y < 0 || x+w > winW || y+h > winH {
			t.Fatalf("control %d outside client bounds with banner: (%d,%d,%d,%d) in %dx%d", id, x, y, w, h, winW, winH)
		}
		if id == idTitle {
			titleYWithBanner = y
		}
		rects = append(rects, rect{id, x, y, w, h})
	}
	for i := 0; i < len(rects); i++ {
		for j := i + 1; j < len(rects); j++ {
			a, b := rects[i], rects[j]
			if a.x < b.x+b.w && a.x+a.w > b.x && a.y < b.y+b.h && a.y+a.h > b.y {
				t.Fatalf("controls %d (%d,%d,%d,%d) and %d (%d,%d,%d,%d) overlap with banner visible",
					a.id, a.x, a.y, a.w, a.h, b.id, b.x, b.y, b.w, b.h)
			}
		}
	}
	if previewDir := os.Getenv("MICDROP_DESKTOP_PREVIEW_DIR"); previewDir != "" {
		if err := os.MkdirAll(previewDir, 0700); err != nil {
			t.Fatal(err)
		}
		pngPath := filepath.Join(previewDir, "update-banner.png")
		var captured bool
		uiDo(func() { captured = capturePNGForTest(pngPath) })
		if !captured {
			t.Fatalf("failed to capture preview %s", pngPath)
		}
	}

	uiClick(idUpdateBannerAction)
	if got := uiRead(idMessage); got != release.PageURL {
		t.Fatalf("headless banner action message = %q, want %q", got, release.PageURL)
	}

	uiClick(idUpdateBannerDismiss)
	wait(func() bool { return !bannerVisible() })
	var titleYDismissed int
	uiDo(func() { _, _, titleYDismissed, _, _, _, _ = controlBoundsForTest(idTitle) })
	if titleYWithBanner-titleYDismissed != updateBannerHeight {
		t.Fatalf("title Y shift = %d, want %d (with=%d dismissed=%d)", titleYWithBanner-titleYDismissed, updateBannerHeight, titleYWithBanner, titleYDismissed)
	}

	beforeManual := checks.Load()
	uiClick(idCheckUpdatesNow)
	wait(func() bool { return checks.Load() > beforeManual && bannerVisible() })
	uiDo(func() {
		click := func(id int) { triggerControlForTest(id, 0) }
		checkLaterBeforeRedraw(t, activeWindow, click, uiTextAt, controlVisibleForTest)
		checkDownloadBeforeRedraw(t, activeWindow)
	})
}

func TestLinuxDesktopGracefulQuitWaitsForControllerStop(t *testing.T) {
	if !hasLinuxDisplay() {
		t.Skip("Linux GUI test requires DISPLAY or WAYLAND_DISPLAY")
	}

	started := make(chan struct{}, 1)
	stopping := make(chan struct{}, 1)
	allowStop := make(chan struct{})
	releaseStop := sync.OnceFunc(func() { close(allowStop) })
	defer releaseStop()
	finished := make(chan error, 1)
	// Hold the window's initial inventory independently of host shutdown.
	checking, allowDevices := make(chan struct{}), make(chan struct{})

	backend := Backend{
		Run: func(ctx context.Context, _ Settings, _ <-chan Command, emit func(Event)) error {
			emit(Event{Kind: "ready", Message: "LAN control ready (test host)"})
			started <- struct{}{}
			<-ctx.Done()
			stopping <- struct{}{}
			<-allowStop
			return nil
		},
		Networks: testLAN,
		Devices: func() ([]AudioDevice, error) {
			close(checking)
			<-allowDevices
			return []AudioDevice{{ID: "speaker", Name: "PipeWire Output (test fixture)", Default: true}}, nil
		},
		RemoteStatus: func() (string, error) { return "No remote configuration imported", nil },
	}

	directory := t.TempDir()
	settings := Defaults()
	settings.Notifications = false
	if err := SaveSettings(directory, settings); err != nil {
		t.Fatal(err)
	}

	linuxMainThread <- func() {
		finished <- runWindow(backend, directory, true, true)
	}

	uiDo := func(fn func()) {
		done := make(chan struct{})
		uiTestQueue <- func() {
			fn()
			close(done)
		}
		wakeTestQueue()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("timed out dispatching onto GTK main thread")
		}
	}

	// Register cleanup before waiting for startup. A failed assertion must not
	// leave the GTK thread blocked on this test's deliberate backend stop gate.
	exited := false
	defer func() {
		releaseStop()
		if exited {
			close(allowDevices)
			return
		}
		uiDo(func() {
			if activeWindow != nil && activeWindow.directory == directory {
				activeWindow.requestQuit.Store(true)
				activeWindow.tick()
			}
		})
		close(allowDevices)
		select {
		case <-finished:
		case <-time.After(10 * time.Second):
			t.Error("graceful-quit fixture did not finish cleanup")
		}
	}()

	select {
	case <-started:
	case err := <-finished:
		exited = true
		t.Fatalf("Linux desktop window did not start: %v", err)
	case <-time.After(linuxWindowStartupTimeout):
		t.Fatal("Linux desktop startup timed out")
	}
	select {
	case <-checking:
	case <-time.After(5 * time.Second):
		t.Fatal("device check never started")
	}

	uiDo(func() {
		if activeWindow != nil {
			activeWindow.requestQuit.Store(true)
			activeWindow.tick()
		}
	})

	select {
	case <-stopping:
	case <-time.After(5 * time.Second):
		t.Fatal("graceful quit did not initiate controller stop")
	}

	select {
	case err := <-finished:
		exited = true
		t.Fatalf("runWindow exited before controller finished stopping: %v", err)
	case <-time.After(150 * time.Millisecond):
	}

	releaseStop()
	select {
	case err := <-finished:
		exited = true
		if err != nil {
			t.Fatalf("unexpected error from runWindow: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Quit waited for the device list after the host stopped")
	}

	lockFile, already, err := acquireInstanceLock(directory)
	if err != nil || already || lockFile == nil {
		t.Fatalf("desktop.lock was not released after graceful quit: already=%v err=%v", already, err)
	}
	_ = syscall.Flock(int(lockFile.Fd()), syscall.LOCK_UN)
	_ = lockFile.Close()
}

func TestLinuxPairingActionsWaitForDisplayedRequest(t *testing.T) {
	for _, action := range []string{"reject", "approve"} {
		t.Run(action, func(t *testing.T) {
			c, emit, commands := testController(t, nil)
			u := &desktopWindow{controller: c, headlessTest: true, directory: t.TempDir()}
			var prompts []string
			u.modalRunner = func(kind, title, message string) (bool, string) {
				prompts = append(prompts, message)
				return true, ""
			}
			invite := func(id string) {
				emit(Event{Kind: "invitation", Link: "micdrop://pair/v1/test-" + id, Expires: time.Now().Add(time.Minute)})
				emit(Event{Kind: "pending", Pending: Pending{ID: id, Name: "Test phone", Key: "key-" + id}})
			}
			button := idReject
			if action == "approve" {
				button = idApprove
			}

			invite("first")
			u.tick()
			// The host replaces the invitation after the last render, but
			// before this click is dispatched on the desktop thread.
			invite("second")
			u.action(button)
			if len(prompts) != 0 {
				t.Errorf("opened a dialog for an unseen request: %v", prompts)
			}
			select {
			case cmd := <-commands:
				t.Fatalf("click on first request sent %s for %q", cmd.Action, cmd.Value)
			default:
			}

			// The rejected click refreshes the view. Unrelated events must
			// not invalidate a decision about the same request.
			emit(Event{Kind: "message", Message: "Unrelated update"})
			u.action(button)
			select {
			case cmd := <-commands:
				if cmd.Action != action || cmd.Value != "second" {
					t.Fatalf("wrong pairing command: %+v", cmd)
				}
			default:
				t.Fatal("fresh click did not act on the displayed request")
			}
			if action == "approve" && (len(prompts) != 1 || !strings.Contains(prompts[0], "key-second")) {
				t.Fatalf("approval dialogs: %v", prompts)
			}
			// The host can take time to save. Ignore queued native clicks
			// until the first decision returns, without a second dialog.
			shown := len(prompts)
			u.action(idApprove)
			u.action(idReject)
			u.action(idPair)
			if len(prompts) != shown || len(commands) != 0 {
				t.Fatalf("while waiting for %s: %d extra dialogs, %d extra commands", action, len(prompts)-shown, len(commands))
			}
		})
	}
}

func TestLinuxPairButtonConfirmsOnlyTheDisplayedReplacement(t *testing.T) {
	for _, tc := range []struct {
		name                      string
		initial, during           string
		confirm, wantDialog, send bool
	}{
		{"first use", "", "", false, false, true},
		{"expired code", "expired", "", false, false, true},
		{"keep current code", "code", "", false, true, false},
		{"replace current code", "code", "", true, true, true},
		{"keep current request", "request", "", false, true, false},
		{"replace current request", "request", "", true, true, true},
		{"unseen request", "unseen", "", true, false, false},
		{"request arrives during confirmation", "code", "request", true, true, false},
		{"code changes during confirmation", "request", "code", true, true, false},
		{"request closes during confirmation", "request", "closed", true, true, false},
		{"request expires before the next redraw", "request", "expired", true, true, false},
		{"approved list refresh", "request", "phones", true, true, true},
		{"unrelated update", "request", "message", true, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, emit, commands := testController(t, nil)
			u := &desktopWindow{controller: c, headlessTest: true, directory: t.TempDir()}
			const link = "private-test-link"
			request := Event{Kind: "pending", Pending: Pending{ID: "123abc456def", Name: "Test phone", Key: "phone-key"}}
			if tc.initial != "" {
				expires := time.Now().Add(time.Minute)
				if tc.initial == "expired" {
					expires = time.Now().Add(-time.Second)
				}
				emit(Event{Kind: "invitation", Link: link, Expires: expires, WindowID: 7})
			}
			if tc.initial == "request" {
				emit(request)
			}
			u.tick()
			if tc.initial == "unseen" {
				emit(request)
			}
			dialogs := 0
			u.modalRunner = func(kind, title, message string) (bool, string) {
				dialogs++
				if kind != "confirm" || !strings.Contains(message, "Replace") || strings.Contains(message, link) ||
					strings.Contains(message, request.Pending.Name) || strings.Contains(message, request.Pending.Key) {
					t.Errorf("unexpected replacement dialog")
				}
				if (tc.initial == "request") != strings.Contains(message, request.Pending.ID) {
					t.Error("replacement dialog did not identify the displayed request")
				}
				switch tc.during {
				case "request":
					emit(request)
				case "code":
					emit(Event{Kind: "invitation", Link: "second-test-link", Expires: time.Now().Add(time.Minute)})
				case "closed":
					emit(Event{Kind: "pairing_closed"})
				case "expired":
					c.mu.Lock()
					c.state.Expires = time.Now().Add(-time.Second)
					c.mu.Unlock()
					return tc.confirm, "" // No tick to retire the code before dispatch.
				case "phones":
					emit(Event{Kind: "phones", Phones: []Phone{{Name: "Existing", Key: "existing-phone"}}})
				case "message":
					emit(Event{Kind: "message", Message: "Unrelated update"})
				}
				u.tick() // The UI timer can refresh the displayed request while the dialog is open.
				return tc.confirm, ""
			}
			u.action(idPair)
			if (dialogs == 1) != tc.wantDialog || dialogs > 1 {
				t.Errorf("got %d dialogs, want confirmation: %v", dialogs, tc.wantDialog)
			}
			select {
			case cmd := <-commands:
				if !tc.send || cmd.Action != "pair" || len(commands) != 0 {
					t.Error("unexpected pairing command")
				}
				var wantWindow uint64
				if tc.initial == "request" || tc.initial == "code" {
					wantWindow = 7
				}
				if cmd.WindowID != wantWindow || cmd.Value != u.pairing.pending.ID {
					t.Error("command was not bound to the confirmed invitation and request")
				}
			default:
				if tc.send {
					t.Error("missing pairing command")
				}
			}
		})
	}
}

func TestLinuxModalShutdownStateMachine(t *testing.T) {
	for _, trigger := range []string{"signal", "exit_action"} {
		for _, dialogCase := range []struct {
			name string
			open func(u *desktopWindow)
		}{
			{
				name: "help_info",
				open: func(u *desktopWindow) { u.action(idCableHelp) },
			},
			{
				name: "confirm_forget",
				open: func(u *desktopWindow) { u.action(idForget) },
			},
			{
				name: "confirm_approve",
				open: func(u *desktopWindow) { u.action(idApprove) },
			},
			{
				name: "file_import",
				open: func(u *desktopWindow) { u.action(idImport) },
			},
			{
				name: "error_dialog",
				open: func(u *desktopWindow) { u.showErr(errors.New("simulated failure")) },
			},
		} {
			t.Run(trigger+"_"+dialogCase.name, func(t *testing.T) {
				var imported, forgot, approved atomic.Bool
				var lockReleased atomic.Bool
				var cancelled atomic.Bool

				readyCh := make(chan func(Event), 1)
				backend := Backend{
					Run: func(ctx context.Context, _ Settings, commands <-chan Command, emit func(Event)) error {
						emit(Event{Kind: "ready", Message: "LAN control ready"})
						emit(Event{Kind: "invitation", Link: "micdrop://pair/v1/test-fixture", Expires: time.Now().Add(time.Minute)})
						emit(Event{Kind: "pending", Pending: Pending{ID: "req-123", Name: "Test Phone", Key: strings.Repeat("a", 64)}})
						readyCh <- emit
						for {
							select {
							case <-ctx.Done():
								return nil
							case cmd := <-commands:
								if cmd.Action == "approve" {
									approved.Store(true)
								}
							}
						}
					},
					ImportRemote: func(string) error {
						imported.Store(true)
						return nil
					},
					ForgetRemote: func() error {
						forgot.Store(true)
						return nil
					},
				}

				u := &desktopWindow{
					backend:    backend,
					controller: NewController(backend),
					settings:   Defaults(),
					directory:  t.TempDir(),
					releaseLock: func() {
						lockReleased.Store(true)
					},
					jobs:   make(chan uiResult, 1),
					closed: make(chan struct{}),
				}

				needRunning := dialogCase.name == "confirm_approve" || dialogCase.name == "help_info" || dialogCase.name == "error_dialog"
				if needRunning {
					if err := u.controller.Start(u.settings); err != nil {
						t.Fatalf("controller start: %v", err)
					}
					select {
					case <-readyCh:
					case <-time.After(3 * time.Second):
						t.Fatal("controller did not reach ready state")
					}
					deadline := time.Now().Add(2 * time.Second)
					for u.controller.Snapshot().Pending.ID == "" && time.Now().Before(deadline) {
						time.Sleep(10 * time.Millisecond)
					}
				}
				defer func() {
					<-u.controller.Stop()
				}()

				modalDismissed := make(chan struct{})
				u.cancelModal = func() {
					if cancelled.CompareAndSwap(false, true) {
						close(modalDismissed)
					}
				}
				u.modalRunner = func(kind, title, message string) (bool, string) {
					if !u.modal {
						t.Errorf("expected u.modal == true inside %s modal", kind)
					}
					if trigger == "signal" {
						u.requestQuit.Store(true)
						u.tick()
					} else {
						u.action(idExit)
					}
					select {
					case <-modalDismissed:
					case <-time.After(2 * time.Second):
						t.Errorf("termination (%s) did not dismiss open %s modal", trigger, kind)
					}
					// Even if a dialog callback returns an affirmative response during cancellation,
					// shutdown must ignore it and never mutate state.
					return true, "/tmp/should-not-import.json"
				}

				if dialogCase.name == "confirm_approve" {
					u.tick() // Display the pending request before clicking Approve.
				}
				dialogCase.open(u)

				if !cancelled.Load() {
					t.Fatal("cancelModal was not invoked")
				}
				if u.modal {
					t.Fatal("u.modal remained true after dialog unwound")
				}
				if imported.Load() || forgot.Load() || approved.Load() {
					t.Fatalf("cancelled dialog mutated state: imported=%v forgot=%v approved=%v",
						imported.Load(), forgot.Load(), approved.Load())
				}

				deadline := time.Now().Add(3 * time.Second)
				for !u.destroyed && time.Now().Before(deadline) {
					u.tick()
					if !u.destroyed {
						time.Sleep(10 * time.Millisecond)
					}
				}
				if !u.destroyed {
					t.Fatalf("window did not complete shutdown after dismissing %s modal", dialogCase.name)
				}
				if !lockReleased.Load() {
					t.Fatal("instance lock was not released on modal shutdown")
				}
			})
		}
	}
}

func TestLinuxDesktopQuitDismissesOpenGTKDialogs(t *testing.T) {
	if !hasLinuxDisplay() {
		t.Skip("Linux GUI test requires DISPLAY or WAYLAND_DISPLAY")
	}
	setAllowModalsForTest(true)
	defer setAllowModalsForTest(false)

	uiDo := func(t *testing.T, fn func()) {
		t.Helper()
		done := make(chan struct{})
		uiTestQueue <- func() {
			fn()
			close(done)
		}
		wakeTestQueue()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("timed out dispatching onto GTK main thread")
		}
	}

	waitForModal := func(t *testing.T) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for {
			var active bool
			uiDo(t, func() { active = hasActiveModalForTest() })
			if active {
				return
			}
			if time.Now().After(deadline) {
				t.Fatal("GTK modal dialog did not become active")
			}
			time.Sleep(15 * time.Millisecond)
		}
	}

	assertLockReleased := func(t *testing.T, dir string) {
		t.Helper()
		lockFile, already, err := acquireInstanceLock(dir)
		if err != nil || already || lockFile == nil {
			t.Fatalf("desktop.lock was not released: already=%v err=%v", already, err)
		}
		_ = syscall.Flock(int(lockFile.Fd()), syscall.LOCK_UN)
		_ = lockFile.Close()
	}

	t.Run("SIGTERMDismissesHelpDialogAndReleasesLock", func(t *testing.T) {
		configureTrayForTest(false, 0, "")
		defer configureTrayForTest(false, -1, "")

		started := make(chan struct{}, 1)
		hostStopped := make(chan struct{})
		finished := make(chan error, 1)

		backend := Backend{
			Run: func(ctx context.Context, _ Settings, _ <-chan Command, emit func(Event)) error {
				emit(Event{Kind: "ready", Message: "LAN control ready"})
				started <- struct{}{}
				<-ctx.Done()
				close(hostStopped)
				return nil
			},
			Devices: func() ([]AudioDevice, error) {
				return []AudioDevice{{ID: "speaker", Name: "PipeWire Output (test)", Default: true}}, nil
			},
			RemoteStatus: func() (string, error) { return "No remote configuration imported", nil },
		}

		dir := t.TempDir()
		settings := Defaults()
		settings.Notifications = false
		if err := SaveSettings(dir, settings); err != nil {
			t.Fatal(err)
		}

		linuxMainThread <- func() {
			finished <- runWindow(backend, dir, true, false)
		}

		select {
		case <-started:
		case err := <-finished:
			t.Fatalf("runWindow failed to start: %v", err)
		case <-time.After(linuxWindowStartupTimeout):
			t.Fatal("runWindow startup timed out")
		}

		modalReturned := make(chan struct{})
		uiTestQueue <- func() {
			triggerControlForTest(idCableHelp, 0)
			close(modalReturned)
		}
		wakeTestQueue()

		waitForModal(t)

		if err := syscall.Kill(os.Getpid(), syscall.SIGTERM); err != nil {
			t.Fatalf("sending SIGTERM: %v", err)
		}

		select {
		case <-modalReturned:
		case <-time.After(5 * time.Second):
			t.Fatal("SIGTERM did not dismiss open GTK help dialog")
		}
		select {
		case <-hostStopped:
		case <-time.After(5 * time.Second):
			t.Fatal("SIGTERM did not stop running host")
		}
		select {
		case err := <-finished:
			if err != nil {
				t.Fatalf("runWindow returned error: %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("runWindow did not finish after SIGTERM dismissed dialog")
		}
		assertLockReleased(t, dir)
	})

	for _, tc := range []struct {
		name string
		open func()
	}{
		{
			name: "ConfirmDialog",
			open: func() { triggerControlForTest(idForget, 0) },
		},
		{
			name: "FileChooserNativeDialog",
			open: func() { triggerControlForTest(idImport, 0) },
		},
		{
			name: "ErrorDialog",
			open: func() {
				if activeWindow != nil {
					activeWindow.showErr(errors.New("simulated configuration failure"))
				}
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("GSETTINGS_BACKEND", "memory")
			var mutated atomic.Bool
			devicesReady := make(chan struct{}, 1)
			finished := make(chan error, 1)
			backend := Backend{
				Devices: func() ([]AudioDevice, error) {
					select {
					case devicesReady <- struct{}{}:
					default:
					}
					return []AudioDevice{{ID: "speaker", Name: "PipeWire Output (test)", Default: true}}, nil
				},
				RemoteStatus: func() (string, error) { return "No remote configuration imported", nil },
				ImportRemote: func(string) error {
					mutated.Store(true)
					return nil
				},
				ForgetRemote: func() error {
					mutated.Store(true)
					return nil
				},
			}

			dir := t.TempDir()
			settings := Defaults()
			settings.Notifications = false
			if err := SaveSettings(dir, settings); err != nil {
				t.Fatal(err)
			}

			linuxMainThread <- func() {
				finished <- runWindow(backend, dir, false, true)
			}
			exited := false
			defer func() {
				if !exited {
					uiTestQueue <- func() {
						if activeWindow != nil {
							activeWindow.requestQuit.Store(true)
							activeWindow.tick()
						}
					}
					wakeTestQueue()
					select {
					case <-finished:
					case <-time.After(5 * time.Second):
					}
				}
			}()

			select {
			case <-devicesReady:
			case err := <-finished:
				exited = true
				t.Fatalf("runWindow exited early: %v", err)
			case <-time.After(linuxWindowStartupTimeout):
				t.Fatal("runWindow did not reach initial device refresh")
			}

			// Wait until initial refresh job is processed on GTK main thread.
			deadline := time.Now().Add(5 * time.Second)
			for {
				var ready bool
				uiDo(t, func() { ready = activeWindow != nil && !activeWindow.busy })
				if ready {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("window did not finish initial refresh")
				}
				time.Sleep(15 * time.Millisecond)
			}

			modalReturned := make(chan struct{})
			uiTestQueue <- func() {
				tc.open()
				close(modalReturned)
			}
			wakeTestQueue()

			waitForModal(t)

			uiDo(t, func() {
				if activeWindow != nil {
					activeWindow.requestQuit.Store(true)
					activeWindow.tick()
				}
			})

			select {
			case <-modalReturned:
			case <-time.After(5 * time.Second):
				t.Fatalf("termination did not dismiss %s", tc.name)
			}
			select {
			case err := <-finished:
				exited = true
				if err != nil {
					t.Fatalf("runWindow returned error: %v", err)
				}
			case <-time.After(10 * time.Second):
				t.Fatalf("runWindow hung after dismissing %s", tc.name)
			}
			if mutated.Load() {
				t.Fatalf("dismissed %s unexpectedly mutated remote configuration", tc.name)
			}
			assertLockReleased(t, dir)
		})
	}
}

func startPrivateDBusDaemon(t *testing.T) string {
	t.Helper()
	dbusBin, err := exec.LookPath("dbus-daemon")
	if err != nil {
		t.Skip("dbus-daemon not installed; skipping live D-Bus StatusNotifierWatcher test")
	}
	cmd := exec.Command(dbusBin, "--session", "--nofork", "--print-address=1")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("dbus-daemon stdout pipe: %v", err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("starting dbus-daemon: %v", err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	lineCh := make(chan string, 1)
	go func() {
		sc := bufio.NewScanner(stdout)
		if sc.Scan() {
			lineCh <- strings.TrimSpace(sc.Text())
		} else {
			lineCh <- ""
		}
	}()
	select {
	case addr := <-lineCh:
		if addr == "" {
			t.Fatal("dbus-daemon returned empty session address")
		}
		return addr
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for dbus-daemon address")
		return ""
	}
}

func startMockStatusNotifierWatcher(t *testing.T, dbusAddr string, initialHostRegistered bool) (setHostRegistered func(bool)) {
	t.Helper()
	pyBin, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not installed; skipping mock StatusNotifierWatcher service")
	}
	script := `
import ctypes, os, sys

addr = sys.argv[1]
host_reg = [1 if sys.argv[2] == "1" else 0]

gio = ctypes.CDLL("libgio-2.0.so.0")
glib = ctypes.CDLL("libglib-2.0.so.0")

glib.g_variant_new_boolean.argtypes = [ctypes.c_int]
glib.g_variant_new_boolean.restype = ctypes.c_void_p
glib.g_main_context_default.argtypes = []
glib.g_main_context_default.restype = ctypes.c_void_p
glib.g_main_context_iteration.argtypes = [ctypes.c_void_p, ctypes.c_int]
glib.g_main_context_iteration.restype = ctypes.c_int

gio.g_dbus_connection_new_for_address_sync.argtypes = [ctypes.c_char_p, ctypes.c_int, ctypes.c_void_p, ctypes.c_void_p, ctypes.c_void_p]
gio.g_dbus_connection_new_for_address_sync.restype = ctypes.c_void_p
gio.g_dbus_node_info_new_for_xml.argtypes = [ctypes.c_char_p, ctypes.c_void_p]
gio.g_dbus_node_info_new_for_xml.restype = ctypes.c_void_p
gio.g_dbus_node_info_lookup_interface.argtypes = [ctypes.c_void_p, ctypes.c_char_p]
gio.g_dbus_node_info_lookup_interface.restype = ctypes.c_void_p
gio.g_dbus_connection_emit_signal.argtypes = [ctypes.c_void_p, ctypes.c_char_p, ctypes.c_char_p, ctypes.c_char_p, ctypes.c_char_p, ctypes.c_void_p, ctypes.c_void_p]
gio.g_dbus_connection_emit_signal.restype = ctypes.c_int
gio.g_dbus_connection_flush_sync.argtypes = [ctypes.c_void_p, ctypes.c_void_p, ctypes.c_void_p]
gio.g_dbus_connection_flush_sync.restype = ctypes.c_int

GET_PROP = ctypes.CFUNCTYPE(ctypes.c_void_p, ctypes.c_void_p, ctypes.c_char_p, ctypes.c_char_p, ctypes.c_char_p, ctypes.c_char_p, ctypes.c_void_p, ctypes.c_void_p)
NAME_CB = ctypes.CFUNCTYPE(None, ctypes.c_void_p, ctypes.c_char_p, ctypes.c_void_p)

class VTable(ctypes.Structure):
    _fields_ = [
        ("method_call", ctypes.c_void_p),
        ("get_property", GET_PROP),
        ("set_property", ctypes.c_void_p),
        ("padding", ctypes.c_void_p * 8),
    ]

acquired = [False]

@GET_PROP
def on_get_prop(conn, sender, path, iface, prop, err, udata):
    if prop == b"IsStatusNotifierHostRegistered":
        return glib.g_variant_new_boolean(host_reg[0])
    return None

@NAME_CB
def on_acq(conn, name, udata):
    acquired[0] = True

vt = VTable(None, on_get_prop, None)
xml = (
    b"<node><interface name='org.kde.StatusNotifierWatcher'>"
    b"<property name='IsStatusNotifierHostRegistered' type='b' access='read'/>"
    b"<signal name='StatusNotifierHostRegistered'/>"
    b"<signal name='StatusNotifierHostUnregistered'/>"
    b"</interface></node>"
)
node = gio.g_dbus_node_info_new_for_xml(xml, None)
iface = gio.g_dbus_node_info_lookup_interface(node, b"org.kde.StatusNotifierWatcher")
conn = gio.g_dbus_connection_new_for_address_sync(addr.encode(), 9, None, None, None)

gio.g_dbus_connection_register_object.argtypes = [ctypes.c_void_p, ctypes.c_char_p, ctypes.c_void_p, ctypes.POINTER(VTable), ctypes.c_void_p, ctypes.c_void_p, ctypes.c_void_p]
gio.g_dbus_connection_register_object.restype = ctypes.c_uint
gio.g_dbus_connection_register_object(conn, b"/StatusNotifierWatcher", iface, ctypes.byref(vt), None, None, None)

gio.g_bus_own_name_on_connection.argtypes = [ctypes.c_void_p, ctypes.c_char_p, ctypes.c_int, NAME_CB, ctypes.c_void_p, ctypes.c_void_p, ctypes.c_void_p]
gio.g_bus_own_name_on_connection.restype = ctypes.c_uint
gio.g_bus_own_name_on_connection(conn, b"org.kde.StatusNotifierWatcher", 0, on_acq, None, None, None)

ctx = glib.g_main_context_default()
while not acquired[0]:
    glib.g_main_context_iteration(ctx, 1)

os.set_blocking(sys.stdin.fileno(), False)
sys.stdout.write("READY\n")
sys.stdout.flush()

buf = b""
import select
while True:
    while glib.g_main_context_iteration(ctx, 0):
        pass
    r, _, _ = select.select([sys.stdin], [], [], 0.01)
    if r:
        chunk = os.read(sys.stdin.fileno(), 64)
        if not chunk:
            break
        buf += chunk
        while b"\n" in buf:
            line, buf = buf.split(b"\n", 1)
            cmd = line.strip()
            if cmd == b"0":
                host_reg[0] = 0
                gio.g_dbus_connection_emit_signal(conn, None, b"/StatusNotifierWatcher", b"org.kde.StatusNotifierWatcher", b"StatusNotifierHostUnregistered", None, None)
                gio.g_dbus_connection_flush_sync(conn, None, None)
                sys.stdout.write("ACK\n")
                sys.stdout.flush()
            elif cmd == b"1":
                host_reg[0] = 1
                gio.g_dbus_connection_emit_signal(conn, None, b"/StatusNotifierWatcher", b"org.kde.StatusNotifierWatcher", b"StatusNotifierHostRegistered", None, None)
                gio.g_dbus_connection_flush_sync(conn, None, None)
                sys.stdout.write("ACK\n")
                sys.stdout.flush()
`
	initArg := "0"
	if initialHostRegistered {
		initArg = "1"
	}
	cmd := exec.Command(pyBin, "-c", script, dbusAddr, initArg)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatalf("watcher stdin pipe: %v", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("watcher stdout pipe: %v", err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("starting watcher: %v", err)
	}
	t.Cleanup(func() {
		_ = stdin.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})

	sc := bufio.NewScanner(stdout)
	readyCh := make(chan bool, 1)
	ackCh := make(chan bool, 4)
	go func() {
		for sc.Scan() {
			txt := strings.TrimSpace(sc.Text())
			if txt == "READY" {
				readyCh <- true
			} else if txt == "ACK" {
				ackCh <- true
			}
		}
	}()
	select {
	case <-readyCh:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for mock StatusNotifierWatcher READY")
	}

	return func(registered bool) {
		val := "0\n"
		if registered {
			val = "1\n"
		}
		if _, err := io.WriteString(stdin, val); err != nil {
			t.Fatalf("sending watcher update: %v", err)
		}
		select {
		case <-ackCh:
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for mock StatusNotifierWatcher ACK")
		}
	}
}

func TestLinuxDesktopTrayHostAvailabilityFallback(t *testing.T) {
	if !hasLinuxDisplay() {
		t.Skip("Linux GUI test requires DISPLAY or WAYLAND_DISPLAY")
	}
	defer configureTrayForTest(false, -1, "")

	uiDo := func(t *testing.T, fn func()) {
		t.Helper()
		done := make(chan struct{})
		uiTestQueue <- func() {
			fn()
			close(done)
		}
		wakeTestQueue()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("timed out dispatching onto GTK main thread")
		}
	}

	newBackend := func(started chan<- struct{}) Backend {
		return Backend{
			Run: func(ctx context.Context, _ Settings, _ <-chan Command, emit func(Event)) error {
				emit(Event{Kind: "ready", Message: "LAN control ready"})
				started <- struct{}{}
				<-ctx.Done()
				return nil
			},
			Devices: func() ([]AudioDevice, error) {
				return []AudioDevice{{ID: "speaker", Name: "PipeWire Output (test)", Default: true}}, nil
			},
			RemoteStatus: func() (string, error) { return "No remote configuration imported", nil },
		}
	}

	t.Run("AllocatedIndicatorWithoutWatcherUsesMinimizedAndCleanExit", func(t *testing.T) {
		dbusAddr := startPrivateDBusDaemon(t)
		configureTrayForTest(true, -1, dbusAddr)
		defer configureTrayForTest(false, -1, "")

		started := make(chan struct{}, 1)
		finished := make(chan error, 1)
		dir := t.TempDir()
		settings := Defaults()
		settings.Notifications = false
		if err := SaveSettings(dir, settings); err != nil {
			t.Fatal(err)
		}

		linuxMainThread <- func() {
			finished <- runWindow(newBackend(started), dir, true, false)
		}
		select {
		case <-started:
		case err := <-finished:
			t.Fatalf("runWindow failed to start: %v", err)
		case <-time.After(linuxWindowStartupTimeout):
			t.Fatal("runWindow startup timed out")
		}

		var hasTray, visible bool
		uiDo(t, func() {
			hasTray = hasTrayForTest()
			visible = windowVisibleForTest()
		})
		if hasTray {
			t.Fatal("expected hasTray == false when StatusNotifierWatcher is absent")
		}
		if !visible {
			t.Fatal("window was hidden despite having no active tray host")
		}

		uiDo(t, func() { closeWindowForTest() })
		select {
		case err := <-finished:
			if err != nil {
				t.Fatalf("runWindow returned error on close fallback: %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("closing window without tray host did not exit cleanly")
		}
	})

	t.Run("WatcherWithUnregisteredHostUsesMinimizedAndCleanExit", func(t *testing.T) {
		dbusAddr := startPrivateDBusDaemon(t)
		_ = startMockStatusNotifierWatcher(t, dbusAddr, false)
		configureTrayForTest(true, -1, dbusAddr)
		defer configureTrayForTest(false, -1, "")

		started := make(chan struct{}, 1)
		finished := make(chan error, 1)
		dir := t.TempDir()
		settings := Defaults()
		settings.Notifications = false
		if err := SaveSettings(dir, settings); err != nil {
			t.Fatal(err)
		}

		linuxMainThread <- func() {
			finished <- runWindow(newBackend(started), dir, true, false)
		}
		select {
		case <-started:
		case err := <-finished:
			t.Fatalf("runWindow failed to start: %v", err)
		case <-time.After(linuxWindowStartupTimeout):
			t.Fatal("runWindow startup timed out")
		}

		var hasTray, visible bool
		uiDo(t, func() {
			hasTray = hasTrayForTest()
			visible = windowVisibleForTest()
		})
		if hasTray {
			t.Fatal("expected hasTray == false when IsStatusNotifierHostRegistered is false")
		}
		if !visible {
			t.Fatal("window was hidden despite IsStatusNotifierHostRegistered being false")
		}

		uiDo(t, func() { closeWindowForTest() })
		select {
		case err := <-finished:
			if err != nil {
				t.Fatalf("runWindow returned error: %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("closing window with unregistered tray host did not exit cleanly")
		}
	})

	t.Run("ActiveHostHidesToTrayAndSurfacesWhenHostDisappears", func(t *testing.T) {
		dbusAddr := startPrivateDBusDaemon(t)
		setHost := startMockStatusNotifierWatcher(t, dbusAddr, true)
		configureTrayForTest(true, -1, dbusAddr)
		defer configureTrayForTest(false, -1, "")

		started := make(chan struct{}, 1)
		finished := make(chan error, 1)
		dir := t.TempDir()
		settings := Defaults()
		settings.Notifications = false
		if err := SaveSettings(dir, settings); err != nil {
			t.Fatal(err)
		}

		linuxMainThread <- func() {
			finished <- runWindow(newBackend(started), dir, true, false)
		}
		select {
		case <-started:
		case err := <-finished:
			t.Fatalf("runWindow failed to start: %v", err)
		case <-time.After(linuxWindowStartupTimeout):
			t.Fatal("runWindow startup timed out")
		}

		var hasTray, visible bool
		uiDo(t, func() {
			hasTray = hasTrayForTest()
			visible = windowVisibleForTest()
		})
		if !hasTray {
			t.Fatal("expected hasTray == true when IsStatusNotifierHostRegistered is true")
		}
		if visible {
			t.Fatal("expected --background launch to hide window when tray host is active")
		}

		// Show window, then verify delete-event hides to tray without exiting.
		uiDo(t, func() { goMicDropShow() })
		uiDo(t, func() { visible = windowVisibleForTest() })
		if !visible {
			t.Fatal("expected goMicDropShow to reveal window")
		}
		uiDo(t, func() { closeWindowForTest() })
		uiDo(t, func() { visible = windowVisibleForTest() })
		if visible {
			t.Fatal("expected closing window with active tray host to hide window")
		}
		select {
		case err := <-finished:
			t.Fatalf("closing window with active tray host unexpectedly exited: %v", err)
		case <-time.After(100 * time.Millisecond):
		}

		// Unregister the StatusNotifierHost mid-session; MicDrop must detect loss and surface the hidden window.
		setHost(false)
		deadline := time.Now().Add(5 * time.Second)
		for {
			uiDo(t, func() {
				hasTray = hasTrayForTest()
				visible = windowVisibleForTest()
			})
			if !hasTray && visible {
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("window did not surface after tray host disappeared: hasTray=%v visible=%v", hasTray, visible)
			}
			time.Sleep(20 * time.Millisecond)
		}

		// Now that no tray host is registered, closing the window must exit cleanly.
		uiDo(t, func() { closeWindowForTest() })
		select {
		case err := <-finished:
			if err != nil {
				t.Fatalf("runWindow returned error: %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("closing window after tray host disappeared did not exit cleanly")
		}
	})
}

func TestLinuxDesktopDialogRepeatedOpenCloseFinalizesObjects(t *testing.T) {
	if !hasLinuxDisplay() {
		t.Skip("Linux GUI test requires DISPLAY or WAYLAND_DISPLAY")
	}
	t.Setenv("GSETTINGS_BACKEND", "memory")
	setAllowModalsForTest(true)
	defer setAllowModalsForTest(false)

	uiDo := func(fn func()) {
		done := make(chan struct{})
		uiTestQueue <- func() {
			fn()
			close(done)
		}
		wakeTestQueue()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("timed out dispatching onto GTK main thread")
		}
	}

	devicesReady := make(chan struct{}, 1)
	finished := make(chan error, 1)
	backend := Backend{
		Devices: func() ([]AudioDevice, error) {
			select {
			case devicesReady <- struct{}{}:
			default:
			}
			return []AudioDevice{{ID: "speaker", Name: "PipeWire Output (test)", Default: true}}, nil
		},
		RemoteStatus: func() (string, error) { return "No remote configuration imported", nil },
	}

	dir := t.TempDir()
	settings := Defaults()
	settings.Notifications = false
	if err := SaveSettings(dir, settings); err != nil {
		t.Fatal(err)
	}

	linuxMainThread <- func() {
		finished <- runWindow(backend, dir, false, true)
	}
	defer func() {
		uiDo(func() { triggerControlForTest(idExit, 0) })
		select {
		case err := <-finished:
			if err != nil {
				t.Errorf("runWindow returned error: %v", err)
			}
		case <-time.After(10 * time.Second):
			t.Error("runWindow did not finish cleanup")
		}
	}()

	select {
	case <-devicesReady:
	case err := <-finished:
		t.Fatalf("runWindow exited early: %v", err)
	case <-time.After(linuxWindowStartupTimeout):
		t.Fatal("runWindow did not reach initial device refresh")
	}

	deadline := time.Now().Add(5 * time.Second)
	for {
		var ready bool
		uiDo(func() { ready = activeWindow != nil && !activeWindow.busy })
		if ready {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("window did not finish initial refresh")
		}
		time.Sleep(15 * time.Millisecond)
	}

	var baseline int
	uiDo(func() { baseline = liveModalObjectsForTest() })
	if baseline != 0 {
		t.Fatalf("expected 0 live modal GObjects before test, got %d", baseline)
	}

	runDialogCycle := func(label string, minExpectedWhileOpen int, openFn func()) {
		closed := make(chan struct{})
		uiTestQueue <- func() {
			openFn()
			close(closed)
		}
		wakeTestQueue()

		waitDeadline := time.Now().Add(5 * time.Second)
		var liveWhileOpen int
		for {
			var active bool
			uiDo(func() {
				active = hasActiveModalForTest()
				liveWhileOpen = liveModalObjectsForTest()
			})
			if active {
				break
			}
			if time.Now().After(waitDeadline) {
				t.Fatalf("%s modal did not become active", label)
			}
			time.Sleep(10 * time.Millisecond)
		}
		if liveWhileOpen < minExpectedWhileOpen {
			t.Fatalf("%s: expected at least %d tracked live GObject(s) while open, got %d",
				label, minExpectedWhileOpen, liveWhileOpen)
		}

		uiDo(func() { dismissModalsForTest() })
		select {
		case <-closed:
		case <-time.After(5 * time.Second):
			t.Fatalf("%s modal did not close after dismiss", label)
		}

		var retained int
		uiDo(func() { retained = liveModalObjectsForTest() })
		if retained != 0 {
			t.Fatalf("%s leaked %d modal GObject(s) after close", label, retained)
		}
	}

	// Regression check: 25 repeated Import dialog (GtkFileChooserNative + GtkFileFilter) cycles
	// must finalize both objects on every close and retain 0 GObjects.
	for i := 0; i < 25; i++ {
		runDialogCycle("ImportDialog", 2, func() { triggerControlForTest(idImport, 0) })
	}

	// Also verify repeated GtkMessageDialog cycles (help, confirm, error) finalize cleanly.
	for i := 0; i < 5; i++ {
		runDialogCycle("HelpDialog", 1, func() { triggerControlForTest(idCableHelp, 0) })
		runDialogCycle("ConfirmDialog", 1, func() { triggerControlForTest(idForget, 0) })
		runDialogCycle("ErrorDialog", 1, func() {
			if activeWindow != nil {
				activeWindow.showErr(errors.New("simulated failure"))
			}
		})
	}
}

func TestLinuxDesktopTrayCleanupDestroysMenuBeforeIndicator(t *testing.T) {
	if !hasLinuxDisplay() {
		t.Skip("Linux GUI test requires DISPLAY or WAYLAND_DISPLAY")
	}
	defer configureTrayForTest(false, -1, "")

	uiDo := func(fn func()) {
		done := make(chan struct{})
		uiTestQueue <- func() {
			fn()
			close(done)
		}
		wakeTestQueue()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("timed out dispatching onto GTK main thread")
		}
	}

	dbusAddr := startPrivateDBusDaemon(t)
	_ = startMockStatusNotifierWatcher(t, dbusAddr, true)
	configureTrayForTest(true, -1, dbusAddr)

	for cycle := 0; cycle < 5; cycle++ {
		started := make(chan struct{}, 1)
		finished := make(chan error, 1)
		backend := Backend{
			Run: func(ctx context.Context, _ Settings, _ <-chan Command, emit func(Event)) error {
				emit(Event{Kind: "ready", Message: "LAN control ready"})
				started <- struct{}{}
				<-ctx.Done()
				return nil
			},
			Devices: func() ([]AudioDevice, error) {
				return []AudioDevice{{ID: "speaker", Name: "PipeWire Output (test)", Default: true}}, nil
			},
			RemoteStatus: func() (string, error) { return "No remote configuration imported", nil },
		}

		dir := t.TempDir()
		settings := Defaults()
		settings.Notifications = false
		if err := SaveSettings(dir, settings); err != nil {
			t.Fatal(err)
		}

		linuxMainThread <- func() {
			finished <- runWindow(backend, dir, true, false)
		}
		select {
		case <-started:
		case err := <-finished:
			t.Fatalf("cycle %d: runWindow failed to start: %v", cycle, err)
		case <-time.After(linuxWindowStartupTimeout):
			t.Fatalf("cycle %d: runWindow startup timed out", cycle)
		}

		var liveDuring, critDuring int
		uiDo(func() {
			liveDuring, _, critDuring = trayCleanupStatsForTest()
		})
		if liveDuring != 2 {
			t.Fatalf("cycle %d: expected 2 live tray GObjects (indicator + sunk GtkMenu) while running, got %d", cycle, liveDuring)
		}
		if critDuring != 0 {
			t.Fatalf("cycle %d: unexpected %d GLib/GTK CRITICAL log(s) before cleanup", cycle, critDuring)
		}

		uiDo(func() { triggerControlForTest(idExit, 0) })
		select {
		case err := <-finished:
			if err != nil {
				t.Fatalf("cycle %d: runWindow returned error: %v", cycle, err)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("cycle %d: runWindow did not finish cleanup", cycle)
		}

		var liveAfter, critAfter int
		var destroyedBeforeIndicator bool
		done := make(chan struct{})
		linuxMainThread <- func() {
			liveAfter, destroyedBeforeIndicator, critAfter = trayCleanupStatsForTest()
			close(done)
		}
		<-done

		if critAfter != 0 {
			t.Errorf("cycle %d: observed %d GLib/GTK CRITICAL assertion(s) during tray cleanup", cycle, critAfter)
		}
		if !destroyedBeforeIndicator {
			t.Errorf("cycle %d: explicit gtk_widget_destroy did not run while tray GtkMenu and indicator were still alive", cycle)
		}
		if liveAfter != 0 {
			t.Errorf("cycle %d: leaked %d tray GObject(s) after md_app_cleanup", cycle, liveAfter)
		}
		if t.Failed() {
			t.FailNow()
		}
	}
}
