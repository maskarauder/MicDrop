// SPDX-License-Identifier: MPL-2.0
//go:build darwin && arm64

package desktop

import (
	"context"
	"encoding/json"
	"image/png"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/maskarauder/MicDrop/internal/phonecontrol"
	"github.com/maskarauder/MicDrop/internal/updater"
)

var darwinMainThread = make(chan func(), 4)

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
		case fn := <-darwinMainThread:
			fn()
		case code := <-done:
			os.Exit(code)
		}
	}
}

func TestDarwinSingleInstanceLock(t *testing.T) {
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

func TestDarwinDesktopControls(t *testing.T) {
	started := make(chan func(Event), 1)
	phoneEdits := make(chan Command, 4)
	deviceAudio := make(chan Command, 8)
	hostDone := make(chan struct{})
	finished := make(chan error, 1)

	backend := Backend{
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
			return []AudioDevice{
				{ID: "speaker", Name: "MacBook Pro Speakers (test fixture)", Default: true},
				{ID: "cable", Name: "BlackHole 2ch (test fixture)"},
				{ID: "usb-b", Name: "USB Audio"},
				{ID: "usb-a", Name: "USB Audio"},
			}, nil
		},
		RemoteStatus: func() (string, error) { return "No remote configuration imported", nil },
	}

	directory := t.TempDir()
	settings := Defaults()
	settings.Notifications = false
	settings.Remote = true
	if err := SaveSettings(directory, settings); err != nil {
		t.Fatal(err)
	}

	darwinMainThread <- func() {
		finished <- runWindow(backend, directory, true, true)
	}

	var emit func(Event)
	select {
	case emit = <-started:
	case err := <-finished:
		t.Fatalf("macOS desktop window did not start: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("macOS desktop window startup timed out")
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
			t.Fatal("timed out dispatching onto AppKit main thread")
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

	defer func() {
		uiDo(func() { triggerControlForTest(idExit, 0) })
		select {
		case err := <-finished:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(10 * time.Second):
			t.Error("macOS desktop Quit did not finish cleanup")
		}
	}()

	wait := func(condition func() bool) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for !condition() {
			if time.Now().After(deadline) {
				t.Fatal("macOS UI did not reach expected state")
			}
			time.Sleep(20 * time.Millisecond)
		}
	}

	wait(func() bool { return uiRead(idStatus) == "Ready for a paired phone" })
	wait(func() bool {
		var count int
		uiDo(func() { count = popupCountForTest(idCapture) })
		return count > 0
	})

	var capSel, micSel, cableIdx, defaultIdx int
	uiDo(func() {
		capSel = uiComboSelected(idCapture)
		micSel = uiComboSelected(idMicrophone)
		defaultIdx = popupFindExactForTest(idCapture, "Default macOS output — MacBook Pro Speakers (t… at last refresh")
		cableIdx = popupFindExactForTest(idCapture, "BlackHole 2ch (test fixture)")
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
	emit(Event{Kind: "phones", Phones: []Phone{{Name: "iPhone 16 (test)", Key: phoneKey}, {Name: "Second phone (test)", Key: otherKey}}})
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
	uiDo(func() {
		ok, x, y, w, h, _, _ := controlBoundsForTest(idDeviceMicStatus)
		_, _, statusY, _, statusH, _, _ := controlBoundsForTest(idStatus)
		_, metricsX, metricsY, _, metricsH, _, _ := controlBoundsForTest(idDeviceMetrics)
		if !ok || !controlVisibleForTest(idDeviceMicStatus) || x < 0 || w <= 0 || x+w > metricsX ||
			y < statusY+statusH || y != metricsY || h != metricsH {
			t.Errorf("selected phone mic is missing, overlaps the host status or is outside the statistics row: %d,%d %dx%d", x, y, w, h)
		}
	})

	// Verify all primary controls lie strictly inside contentView bounds across every page.
	previewDir := os.Getenv("MICDROP_DESKTOP_PREVIEW_DIR")
	for _, page := range []struct {
		id   int
		name string
	}{
		{idAudio, "audio"},
		{idConnection, "connection"},
		{idPhones, "phones"},
		{idOptions, "options"},
		{idGetApp, "get-phone-app"},
		{idDeviceSettings, "device-settings"},
	} {
		uiClick(page.id)
		// VoiceOver learns which page is open from each tab's tab-button role and selected state.
		// The phone settings editor has no tab, so none is selected there.
		for repeat := 0; repeat < 2; repeat++ {
			for _, tab := range []int{idAudio, idConnection, idPhones, idOptions, idGetApp} {
				wantSelected := tab == page.id
				if pressed := uiCheckedAt(tab); pressed != wantSelected {
					t.Fatalf("tab %d pressed=%v on page %s (click %d)", tab, pressed, page.name, repeat+1)
				}
				var ok, isTabRole, selected bool
				var value int
				uiDo(func() { ok, isTabRole, selected, value = tabAccessibilityForTest(tab) })
				wantValue := 0
				if wantSelected {
					wantValue = 1
				}
				if !ok || !isTabRole || selected != wantSelected || value != wantValue {
					t.Fatalf("tab %d accessibility=(ok=%v role=%v selected=%v value=%d), want selected=%v value=%d on %s (click %d)",
						tab, ok, isTabRole, selected, value, wantSelected, wantValue, page.name, repeat+1)
				}
			}
			if page.id == idDeviceSettings {
				break
			}
			uiClick(page.id) // clicking the active tab again must keep it selected
		}
		for _, id := range []int{idSave, idLogs, idExit, idMessage, idExpiry, idDeviceCount, idDeviceList, idDeviceMetrics, idDeviceSettings, idDeviceMute, idDeviceDeafen, idPhoneSettingsStatus, idCheckUpdates, idCheckUpdatesNow, idUpdateStatus, idGetApp, idPlayQR, idAppleQR, idStoreGuide, idStoreNext, idPlayStore, idAppleStore} {
			var x, y, w, h, winW, winH int
			var ok bool
			uiDo(func() {
				ok, x, y, w, h, winW, winH = controlBoundsForTest(id)
			})
			if !ok || x < 0 || y < 0 || x+w > winW || y+h > winH {
				t.Fatalf("control %d outside client bounds on %s: (%d,%d,%d,%d) in %dx%d", id, page.name, x, y, w, h, winW, winH)
			}
		}
		if previewDir != "" {
			if err := os.MkdirAll(previewDir, 0700); err != nil {
				t.Fatal(err)
			}
			pngPath := filepath.Join(previewDir, page.name+".png")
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
	checkReselectAfterFailedEdits(t, uiDo, emit, &phoneState, phoneEdits)
	uiClick(idPhoneFieldBool)
	checkPhoneDraftDuringReportGap(t, uiDo, wait, emit, phoneState)
	uiClick(idPhoneSettingsApply)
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

	phoneSettings = phonecontrol.CloneSnapshot(phoneSettings)
	phoneSettings.Enabled = false
	phoneSettings.Revision = strings.Repeat("e", 64)
	phoneState.Settings, phoneState.UpdatedAt = phoneSettings, time.Now()
	emit(Event{Kind: "phone_state", Session: 1, Connection: &phoneState})
	wait(func() bool {
		return strings.Contains(uiRead(idPhoneSettingsStatus), "Allow computer") && !uiEnabledAt(idPhoneSettingsApply)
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

	emit(Event{Kind: "session_end", Session: 1, Message: "receiver_pause"})
	wait(func() bool {
		return strings.Contains(uiRead(idDeviceCount), "0 devices connected") &&
			strings.Contains(uiRead(idDeviceMetrics), "last reported") &&
			strings.Contains(uiRead(idPhoneSettingsStatus), "Resume or reconnect it")
	})
	if uiEnabledAt(idDeviceSettings) || uiEnabledAt(idPhoneSettingsApply) {
		t.Fatal("paused phone controls remained available")
	}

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
		emit(Event{Kind: "device_audio", PhoneKey: cmd.Value, RequestID: cmd.RequestID, Audio: &audio})
		wantMuteLabel, wantDeafenLabel := "Mute", "Deafen"
		if wantMuted {
			wantMuteLabel = "Unmute"
		}
		if wantDeafened {
			wantDeafenLabel = "Undeafen"
		}
		wait(func() bool {
			if uiRead(idDeviceMute) != wantMuteLabel || uiRead(idDeviceDeafen) != wantDeafenLabel {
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

	uiClick(idStop)
	select {
	case <-hostDone:
	case <-time.After(5 * time.Second):
		t.Fatal("Stop did not cancel host")
	}
	wait(func() bool { return uiRead(idStatus) == "Stopped" })
	if uiEnabledAt(idCopy) {
		t.Fatal("stopped invitation remains copyable")
	}
	if !uiEnabledAt(idCapture) {
		t.Fatal("settings still disabled after cleanup")
	}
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
}

func TestDarwinUpdateBannerAndCheck(t *testing.T) {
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
			return []AudioDevice{{ID: "speaker", Name: "MacBook Pro Speakers (test fixture)", Default: true}}, nil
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

	darwinMainThread <- func() {
		finished <- runWindow(backend, directory, true, true)
	}

	select {
	case <-started:
	case err := <-finished:
		t.Fatalf("macOS update test window did not start: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("macOS update test window startup timed out")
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
			t.Fatal("timed out dispatching onto AppKit main thread")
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
		end := time.Now().Add(5 * time.Second)
		for !condition() {
			if time.Now().After(end) {
				t.Fatal("macOS update UI did not reach expected state")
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
			t.Error("macOS update test Quit did not finish cleanup")
		}
	}()

	if !strings.Contains(uiRead(idUpdateBannerText), "0.9.9") {
		t.Fatalf("unexpected banner text: %q", uiRead(idUpdateBannerText))
	}
	if got := uiRead(idUpdateBannerAction); got != "Download update" {
		t.Fatalf("banner action label = %q, want Download update", got)
	}

	uiClick(idOptions)
	var titleYWithBanner int
	for _, id := range []int{idUpdateBannerText, idUpdateBannerAction, idUpdateBannerDismiss, idTitle, idCheckUpdates, idCheckUpdatesNow, idUpdateStatus, idSave, idExit} {
		var x, y, w, h, winW, winH int
		var ok bool
		uiDo(func() { ok, x, y, w, h, winW, winH = controlBoundsForTest(id) })
		if !ok || x < 0 || y < 0 || x+w > winW || y+h > winH {
			t.Fatalf("control %d outside client bounds with banner: (%d,%d,%d,%d) in %dx%d", id, x, y, w, h, winW, winH)
		}
		if id == idTitle {
			titleYWithBanner = y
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

func TestDarwinApplicationShouldTerminateDefersUntilStopped(t *testing.T) {
	const nsTerminateLater = 2 // NSTerminateCancel == 0, NSTerminateNow == 1, NSTerminateLater == 2.

	started := make(chan struct{}, 1)
	stopping := make(chan struct{}, 1)
	allowStop := make(chan struct{})
	finished := make(chan error, 1)
	// Hold the window's initial inventory independently of host shutdown.
	checking, allowDevices := make(chan struct{}), make(chan struct{})
	defer close(allowDevices)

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
			return []AudioDevice{{ID: "speaker", Name: "MacBook Pro Speakers (test fixture)", Default: true}}, nil
		},
		RemoteStatus: func() (string, error) { return "No remote configuration imported", nil },
	}

	directory := t.TempDir()
	settings := Defaults()
	settings.Notifications = false
	if err := SaveSettings(directory, settings); err != nil {
		t.Fatal(err)
	}

	darwinMainThread <- func() {
		finished <- runWindow(backend, directory, true, true)
	}

	select {
	case <-started:
	case err := <-finished:
		t.Fatalf("macOS desktop window did not start: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("macOS desktop window startup timed out")
	}
	select {
	case <-checking:
	case <-time.After(5 * time.Second):
		// Still request termination below so this failure cannot strand the AppKit loop.
		t.Error("device check never started")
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
			t.Fatal("timed out dispatching onto AppKit main thread")
		}
	}

	var reply int
	uiDo(func() { reply = requestTerminateForTest() })
	if reply != nsTerminateLater {
		close(allowStop)
		t.Fatalf("applicationShouldTerminate returned %d, want NSTerminateLater (%d)", reply, nsTerminateLater)
	}

	select {
	case <-stopping:
	case <-time.After(5 * time.Second):
		close(allowStop)
		t.Fatal("applicationShouldTerminate did not start stopping the host")
	}

	time.Sleep(50 * time.Millisecond)
	var approvedWhileStopping int
	uiDo(func() { approvedWhileStopping = terminateApprovedCountForTest() })
	if approvedWhileStopping != 0 {
		close(allowStop)
		t.Fatalf("termination approved before host cleanup finished (count=%d)", approvedWhileStopping)
	}

	close(allowStop)
	select {
	case err := <-finished:
		if err != nil {
			t.Fatalf("runWindow returned error on system terminate: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("system termination waited for the device list after host cleanup")
	}
	if got := terminateApprovedCountForTest(); got != 1 {
		t.Fatalf("terminateApprovedCount = %d, want 1", got)
	}
}

func TestDarwinApplicationShouldTerminateWithModalDismissesAndStops(t *testing.T) {
	const (
		nsTerminateLater     = 2
		nsModalResponseAbort = -1001
	)

	started := make(chan struct{}, 1)
	stopping := make(chan struct{}, 1)
	allowStop := make(chan struct{})
	finished := make(chan error, 1)

	backend := Backend{
		Run: func(ctx context.Context, _ Settings, _ <-chan Command, emit func(Event)) error {
			emit(Event{Kind: "ready", Message: "LAN control ready (test host)"})
			started <- struct{}{}
			<-ctx.Done()
			stopping <- struct{}{}
			<-allowStop
			return nil
		},
		Devices: func() ([]AudioDevice, error) {
			return []AudioDevice{{ID: "speaker", Name: "MacBook Pro Speakers (test fixture)", Default: true}}, nil
		},
		RemoteStatus: func() (string, error) { return "No remote configuration imported", nil },
	}

	directory := t.TempDir()
	settings := Defaults()
	settings.Notifications = false
	if err := SaveSettings(directory, settings); err != nil {
		t.Fatal(err)
	}

	darwinMainThread <- func() {
		finished <- runWindow(backend, directory, true, true)
	}

	select {
	case <-started:
	case err := <-finished:
		t.Fatalf("macOS desktop window did not start: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("macOS desktop window startup timed out")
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
			t.Fatal("timed out dispatching onto AppKit main thread")
		}
	}

	var reply, modalResult int
	uiDo(func() { reply, modalResult = runModalTerminateForTest() })
	if reply != nsTerminateLater {
		close(allowStop)
		t.Fatalf("applicationShouldTerminate during modal returned %d, want NSTerminateLater (%d)", reply, nsTerminateLater)
	}
	if modalResult != nsModalResponseAbort {
		close(allowStop)
		t.Fatalf("modal returned %d, want NSModalResponseAbort (%d)", modalResult, nsModalResponseAbort)
	}

	select {
	case <-stopping:
	case <-time.After(5 * time.Second):
		close(allowStop)
		t.Fatal("applicationShouldTerminate during modal did not start stopping the host")
	}

	time.Sleep(50 * time.Millisecond)
	var approvedWhileStopping int
	uiDo(func() { approvedWhileStopping = terminateApprovedCountForTest() })
	if approvedWhileStopping != 0 {
		close(allowStop)
		t.Fatalf("termination approved before host cleanup finished (count=%d)", approvedWhileStopping)
	}

	close(allowStop)
	select {
	case err := <-finished:
		if err != nil {
			t.Fatalf("runWindow returned error on modal system terminate: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("modal system termination did not finish after host cleanup")
	}
	if got := terminateApprovedCountForTest(); got != 1 {
		t.Fatalf("terminateApprovedCount = %d, want 1", got)
	}
}

func TestDarwinHandleQuitWithModalDismissesAndStops(t *testing.T) {
	const nsModalResponseAbort = -1001

	started := make(chan struct{}, 1)
	stopping := make(chan struct{}, 1)
	allowStop := make(chan struct{})
	finished := make(chan error, 1)

	backend := Backend{
		Run: func(ctx context.Context, _ Settings, _ <-chan Command, emit func(Event)) error {
			emit(Event{Kind: "ready", Message: "LAN control ready (test host)"})
			started <- struct{}{}
			<-ctx.Done()
			stopping <- struct{}{}
			<-allowStop
			return nil
		},
		Devices: func() ([]AudioDevice, error) {
			return []AudioDevice{{ID: "speaker", Name: "MacBook Pro Speakers (test fixture)", Default: true}}, nil
		},
		RemoteStatus: func() (string, error) { return "No remote configuration imported", nil },
	}

	directory := t.TempDir()
	settings := Defaults()
	settings.Notifications = false
	if err := SaveSettings(directory, settings); err != nil {
		t.Fatal(err)
	}

	darwinMainThread <- func() {
		finished <- runWindow(backend, directory, true, true)
	}

	select {
	case <-started:
	case err := <-finished:
		t.Fatalf("macOS desktop window did not start: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("macOS desktop window startup timed out")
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
			t.Fatal("timed out dispatching onto AppKit main thread")
		}
	}

	var returned bool
	var modalResult int
	uiDo(func() { returned, modalResult = runModalQuitForTest() })
	if !returned {
		close(allowStop)
		t.Fatal("handleQuit during modal unwound via exception before invoking exit")
	}
	if modalResult != nsModalResponseAbort {
		close(allowStop)
		t.Fatalf("modal returned %d, want NSModalResponseAbort (%d)", modalResult, nsModalResponseAbort)
	}

	select {
	case <-stopping:
	case <-time.After(5 * time.Second):
		close(allowStop)
		t.Fatal("handleQuit during modal did not start stopping the host")
	}

	close(allowStop)
	select {
	case err := <-finished:
		if err != nil {
			t.Fatalf("runWindow returned error on modal quit: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("modal quit did not finish after host cleanup")
	}
}

func TestDarwinApplicationShouldTerminateWhileModalRemainsOnStack(t *testing.T) {
	const nsTerminateLater = 2

	started := make(chan struct{}, 1)
	stopping := make(chan struct{}, 1)
	allowStop := make(chan struct{})
	finished := make(chan error, 1)

	backend := Backend{
		Run: func(ctx context.Context, _ Settings, _ <-chan Command, emit func(Event)) error {
			emit(Event{Kind: "ready", Message: "LAN control ready (test host)"})
			started <- struct{}{}
			<-ctx.Done()
			stopping <- struct{}{}
			<-allowStop
			return nil
		},
		Devices: func() ([]AudioDevice, error) {
			return []AudioDevice{{ID: "speaker", Name: "MacBook Pro Speakers (test fixture)", Default: true}}, nil
		},
		RemoteStatus: func() (string, error) { return "No remote configuration imported", nil },
	}

	directory := t.TempDir()
	settings := Defaults()
	settings.Notifications = false
	if err := SaveSettings(directory, settings); err != nil {
		t.Fatal(err)
	}

	darwinMainThread <- func() {
		finished <- runWindow(backend, directory, true, true)
	}

	select {
	case <-started:
	case err := <-finished:
		t.Fatalf("macOS desktop window did not start: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("macOS desktop window startup timed out")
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
			t.Fatal("timed out dispatching onto AppKit main thread")
		}
	}

	// Simulate real AppKit where -[NSApplication terminate:] runs above an
	// open modal and blocks in NSTerminateLater until replyToApplicationShouldTerminate:
	// is invoked, so u.modal stays true on the call stack.
	var reply int
	uiDo(func() {
		setModalForTest(true)
		reply = requestTerminateForTest()
	})
	if reply != nsTerminateLater {
		close(allowStop)
		t.Fatalf("applicationShouldTerminate returned %d, want NSTerminateLater (%d)", reply, nsTerminateLater)
	}

	select {
	case <-stopping:
	case <-time.After(5 * time.Second):
		close(allowStop)
		t.Fatal("applicationShouldTerminate with active modal did not start stopping the host")
	}

	time.Sleep(50 * time.Millisecond)
	var approvedWhileStopping int
	uiDo(func() { approvedWhileStopping = terminateApprovedCountForTest() })
	if approvedWhileStopping != 0 {
		close(allowStop)
		t.Fatalf("termination approved before host cleanup finished (count=%d)", approvedWhileStopping)
	}

	close(allowStop)
	select {
	case err := <-finished:
		if err != nil {
			t.Fatalf("runWindow returned error while modal stayed on stack: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("system termination deadlocked while u.modal remained true")
	}
	if got := terminateApprovedCountForTest(); got != 1 {
		t.Fatalf("terminateApprovedCount = %d, want 1", got)
	}
}

func TestDarwinSignalQuitStopsHost(t *testing.T) {
	started := make(chan struct{}, 1)
	stopping := make(chan struct{}, 1)
	allowStop := make(chan struct{})
	finished := make(chan error, 1)

	backend := Backend{
		Run: func(ctx context.Context, _ Settings, _ <-chan Command, emit func(Event)) error {
			emit(Event{Kind: "ready", Message: "LAN control ready (test host)"})
			started <- struct{}{}
			<-ctx.Done()
			stopping <- struct{}{}
			<-allowStop
			return nil
		},
		Devices: func() ([]AudioDevice, error) {
			return []AudioDevice{{ID: "speaker", Name: "MacBook Pro Speakers (test fixture)", Default: true}}, nil
		},
		RemoteStatus: func() (string, error) { return "No remote configuration imported", nil },
	}

	directory := t.TempDir()
	settings := Defaults()
	settings.Notifications = false
	if err := SaveSettings(directory, settings); err != nil {
		t.Fatal(err)
	}

	darwinMainThread <- func() {
		finished <- runWindow(backend, directory, true, true)
	}

	select {
	case <-started:
	case err := <-finished:
		t.Fatalf("macOS desktop window did not start: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("macOS desktop window startup timed out")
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
			t.Fatal("timed out dispatching onto AppKit main thread")
		}
	}

	uiDo(requestSignalQuitForTest)

	select {
	case <-stopping:
	case <-time.After(5 * time.Second):
		close(allowStop)
		t.Fatal("signal quit request did not start stopping the host")
	}

	close(allowStop)
	select {
	case err := <-finished:
		if err != nil {
			t.Fatalf("runWindow returned error on signal quit: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("signal quit did not finish after host cleanup")
	}
}
