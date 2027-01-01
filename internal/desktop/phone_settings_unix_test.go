// SPDX-License-Identifier: MPL-2.0
//go:build (linux && amd64) || (darwin && arm64)

package desktop

import (
	"strings"
	"testing"
	"time"
)

// Clear and switch rows while the first phone's edit is pending.
// Its matching reply should still load without asking for Reload.
func reselectPendingPhone(t *testing.T, uiDo func(func())) {
	t.Helper()
	var waiting bool
	uiDo(func() {
		labels := []string{"First phone", "Second phone"}
		uiListItems(idDeviceList, labels, -1)
		triggerControlForTest(idDeviceList, 1)
		if uiIsEnabled(idPhoneSettingsApply) || uiIsEnabled(idPhoneSettingsReload) ||
			controlVisibleForTest(idPhoneFieldBool) || !strings.Contains(uiTextAt(idPhoneSettingsStatus), "Select a phone") {
			t.Error("clearing a pending phone left the editor bound to it")
		}
		uiListItems(idDeviceList, labels, 1)
		triggerControlForTest(idDeviceList, 1) // MD_EVENT_CHANGE
		switched := strings.Contains(uiTextAt(idPhoneSettingsTitle), "Second phone")
		uiListItems(idDeviceList, labels, 0)
		triggerControlForTest(idDeviceList, 1)
		waiting = switched && !uiIsEnabled(idPhoneSettingsReload) &&
			strings.Contains(uiTextAt(idPhoneSettingsStatus), "Waiting for the phone to confirm")
	})
	if !waiting {
		t.Fatal("did not return to the first phone's pending edit")
	}
}

// Fail the first phone's edit both after submission and before it gets
// a command ID. Returning to the first row must not count as a Reload.
func checkReselectAfterFailedEdits(t *testing.T, uiDo func(func()), emit func(Event), phone *DeviceConnection,
	phoneEdits <-chan Command,
) {
	t.Helper()
	selectPhone := func(index int) {
		uiDo(func() {
			uiListItems(idDeviceList, []string{"First phone", "Second phone"}, index)
			triggerControlForTest(idDeviceList, 1)
		})
	}
	// The user clears the header selection with an unsent edit.
	uiDo(func() { uiCheck(idPhoneFieldBool, false) })
	selectPhone(-1)
	uiDo(func() {
		u := activeWindow
		u.renderConnections(u.controller.Snapshot())
		if u.selectedDeviceKey() != "" || u.page != 4 || uiIsEnabled(idPhoneSettingsApply) ||
			uiIsEnabled(idPhoneSettingsReload) || controlVisibleForTest(idPhoneFieldBool) ||
			uiTextAt(idPhoneSettingsTitle) != "Phone settings" || !strings.Contains(uiTextAt(idPhoneSettingsStatus), "Select a phone") {
			t.Error("clearing the selected phone kept its settings available")
		}
	})
	selectPhone(1)
	uiDo(func() {
		if !strings.Contains(uiTextAt(idPhoneSettingsTitle), "Second phone") || uiIsEnabled(idPhoneSettingsApply) {
			t.Error("selecting the offline phone did not show its own editor")
		}
	})
	selectPhone(0)
	uiDo(func() {
		if !uiIsEnabled(idPhoneSettingsApply) || !uiChecked(idPhoneFieldBool) {
			t.Error("reselecting the first phone retained the abandoned draft")
		}
	})
	selectPhone(1)
	phone.SettingsCommandID = strings.Repeat("a", 32)
	phone.SettingsMessage = "The phone did not confirm the update. Reload its settings before trying again."
	expired := copyConnection(*phone)
	expired.Settings = nil
	emit(Event{Kind: "phone_state", Session: 1, Connection: &expired})
	phone.UpdatedAt = time.Now()
	emit(Event{Kind: "phone_state", Session: 1, Connection: phone})
	selectPhone(0)
	var blocked, editable bool
	uiDo(func() {
		blocked = !uiIsEnabled(idPhoneSettingsApply) && uiIsEnabled(idPhoneSettingsReload) &&
			strings.Contains(uiTextAt(idPhoneSettingsStatus), "Reload")
		triggerControlForTest(idPhoneSettingsReload, 0)
	})
	if !blocked {
		t.Error("returning after a fresh report bypassed Reload")
	}
	selectPhone(1)
	selectPhone(0)
	uiDo(func() {
		editable = uiIsEnabled(idPhoneSettingsApply) && uiChecked(idPhoneFieldBool)
	})
	if !editable {
		t.Fatal("the same timeout required a second Reload")
	}

	// The host can fail to submit an edit without assigning a command ID.
	// Keep that failure on the originating phone while viewing another row.
	uiDo(func() {
		triggerControlForTest(idPhoneFieldBool, 0)
		triggerControlForTest(idPhoneSettingsApply, 0)
	})
	select {
	case command := <-phoneEdits:
		if command.Value != phone.Key || command.Session != 1 {
			t.Fatal("unexpected edit target", command.Value, command.Session)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("setting did not reach the host before submission failed")
	}
	selectPhone(1)
	const reason = "wait for the phone to reconnect before changing its settings"
	emit(Event{Kind: "phone_settings_error", Session: 1, PhoneKey: phone.Key, Message: reason})
	emit(Event{Kind: "phone_state", Session: 1, Connection: phone})
	selectPhone(0)
	uiDo(func() {
		blocked = !uiIsEnabled(idPhoneSettingsApply) && uiIsEnabled(idPhoneSettingsReload) &&
			strings.Contains(uiTextAt(idPhoneSettingsStatus), reason)
		triggerControlForTest(idPhoneSettingsReload, 0)
	})
	if !blocked {
		t.Error("returning to the first phone lost the queue error")
	}
	selectPhone(1)
	emit(Event{Kind: "phone_state", Session: 1, Connection: phone})
	selectPhone(0)
	uiDo(func() {
		editable = uiIsEnabled(idPhoneSettingsApply) && !strings.Contains(uiTextAt(idPhoneSettingsStatus), reason)
	})
	if !editable {
		t.Fatal("a later report restored the queue error after Reload")
	}

	// The desktop can reject Apply before the host gets a command. Capture
	// the immediate state before a periodic refresh can repair the display.
	uiDo(func() {
		c := activeWindow.controller
		// Keep the test host running on its original channel so it cannot
		// drain the full queue before the click.
		full := make(chan Command, 1)
		full <- Command{Action: "pair"}
		c.mu.Lock()
		commands := c.commands
		c.commands = full
		c.mu.Unlock()
		defer func() {
			c.mu.Lock()
			c.commands = commands
			c.mu.Unlock()
		}()
		triggerControlForTest(idPhoneFieldBool, 0)
		triggerControlForTest(idPhoneSettingsApply, 0)
		blocked = !uiIsEnabled(idPhoneSettingsApply) && uiIsEnabled(idPhoneSettingsReload) &&
			strings.Contains(uiTextAt(idPhoneSettingsStatus), "Change not sent")
	})
	if !blocked {
		t.Error("full desktop queue left Apply enabled or hid the failure")
	}
	selectPhone(1)
	selectPhone(0)
	uiDo(func() {
		blocked = !uiIsEnabled(idPhoneSettingsApply) && strings.Contains(uiTextAt(idPhoneSettingsStatus), "Reload")
		triggerControlForTest(idPhoneSettingsReload, 0)
	})
	if !blocked {
		t.Error("switching rows hid the full queue failure")
	}
}

// Both native desktops run this after unchecking the live setting, before Apply.
func checkPhoneDraftDuringReportGap(t *testing.T, uiDo func(func()), wait func(func() bool),
	emit func(Event), phone DeviceConnection,
) {
	t.Helper()
	checkFields := func(visible bool) {
		t.Helper()
		var wrong []int
		uiDo(func() {
			for _, id := range []int{
				idPhoneSettingsGroup, idPhoneSettingsList, idPhoneFieldLabel, idPhoneFieldEffect,
				idPhoneFieldBool, idPhoneFieldInt, idPhoneFieldChoice,
			} {
				want := visible && id != idPhoneFieldInt && id != idPhoneFieldChoice
				if controlVisibleForTest(id) != want {
					wrong = append(wrong, id)
				}
			}
		})
		if len(wrong) != 0 {
			t.Fatalf("incorrect phone field visibility (settings available=%t): %v", visible, wrong)
		}
	}
	checkFields(true)
	// The desktop can receive an already expired report before the host
	// publishes a row with no fields. Both paths must preserve the draft.
	for _, cached := range []bool{true, false} {
		missing := copyConnection(phone)
		missing.UpdatedAt = time.Now()
		if cached {
			missing.SettingsExpiresAt = missing.UpdatedAt
		} else {
			missing.Settings = nil
		}
		emit(Event{Kind: "phone_state", Session: 1, Connection: &missing})
		wait(func() bool {
			var waiting bool
			uiDo(func() {
				waiting = strings.Contains(uiTextAt(idPhoneSettingsStatus), "Waiting for the phone to share") &&
					!uiIsEnabled(idPhoneSettingsApply) && !uiIsEnabled(idPhoneSettingsReload)
			})
			return waiting
		})
		checkFields(false)
		// The header row can still be activated while Device settings is
		// disabled. Returning to the same editor must not act as Reload.
		if !cached {
			uiDo(func() { triggerControlForTest(idDeviceList, 2) }) // MD_EVENT_DBLCLK
		}
		phone.UpdatedAt = time.Now()
		emit(Event{Kind: "phone_state", Session: 1, Connection: &phone})
		wait(func() bool {
			var editable bool
			uiDo(func() { editable = uiIsEnabled(idPhoneSettingsApply) })
			return editable
		})
		checkFields(true)
		var checked bool
		uiDo(func() { checked = uiChecked(idPhoneFieldBool) })
		if checked {
			t.Fatalf("the same revision lost the unsent draft (cached=%t)", cached)
		}
	}
	// The following Apply must still send the unsaved "false" value.
}

// The header fits only two rows. Start three other phones so the selected
// offline phone moves to the bottom, then stop them to move it back.
func checkSelectedPhoneInView(t *testing.T, uiDo func(func()), emit func(Event), wait func(func() bool), key string) {
	t.Helper()
	phones := []Phone{
		{Name: "Alpha", Key: key},
		{Name: "Bravo", Key: strings.Repeat("3", 64)},
		{Name: "Charlie", Key: strings.Repeat("4", 64)},
		{Name: "Delta", Key: strings.Repeat("5", 64)},
	}
	emit(Event{Kind: "phones", Phones: phones})
	check := func(index int) {
		t.Helper()
		wait(func() bool {
			var visible bool
			uiDo(func() {
				u := activeWindow
				u.renderConnections(u.controller.Snapshot())
				visible = u.selectedDeviceKey() == key && uiListSelected(idDeviceList) == index &&
					selectedRowVisibleForTest(idDeviceList) && uiIsEnabled(idDeviceMute) && uiIsEnabled(idDeviceDeafen)
			})
			return visible
		})
	}
	check(0)
	for i, p := range phones[1:] {
		emit(Event{Kind: "session_begin", Session: uint64(10 + i), PhoneKey: p.Key})
	}
	check(3)
	for i := range phones[1:] {
		emit(Event{Kind: "session_end", Session: uint64(10 + i), Message: "receiver_stop"})
	}
	check(0)
}

// A removal can finish after the user has returned to the device editor.
func checkOpenPhoneRemoved(t *testing.T, uiDo func(func()), emit func(Event), otherKey string) {
	t.Helper()
	var closed, unselected, reselected bool
	uiDo(func() {
		u := activeWindow
		triggerControlForTest(idPhoneSettingsBack, 0)
		triggerControlForTest(idDeviceSettings, 0)
		if u.page != 4 || u.phoneEditor == nil || u.phoneEditor.key == otherKey {
			return
		}
		emit(Event{Kind: "phones", Phones: []Phone{{Key: otherKey, Name: "Second phone"}}})
		u.tick()
		closed = u.page == 2 && u.phoneEditor == nil && !controlVisibleForTest(idPhoneSettingsTitle)
		// A later label change must not silently select the remaining phone either.
		emit(Event{Kind: "session_begin", Session: 3, PhoneKey: otherKey})
		u.tick()
		unselected = u.selectedDeviceKey() == "" && !uiIsEnabled(idDeviceMute) &&
			!uiIsEnabled(idDeviceDeafen) && !uiIsEnabled(idDeviceSettings)
		uiListItems(idDeviceList, []string{"Second phone"}, 0)
		triggerControlForTest(idDeviceList, 1)
		reselected = u.selectedDeviceKey() == otherKey && uiIsEnabled(idDeviceMute) && uiIsEnabled(idDeviceDeafen)
	})
	if !closed || !unselected || !reselected {
		t.Fatalf("phone removal: editor closed=%t controls cleared=%t explicit selection restored=%t", closed, unselected, reselected)
	}
}

// The worker can confirm a change after disconnect has restored the
// previous button label. Click that label before the next UI refresh.
func checkLateAudioClick(t *testing.T, uiDo func(func()), key string) {
	t.Helper()
	for _, test := range []struct {
		button int
		label  string
		before DeviceAudioState
		want   DeviceAudioState
	}{
		{idDeviceMute, "Mute", DeviceAudioState{}, DeviceAudioState{Muted: true}},
		{idDeviceDeafen, "Deafen", DeviceAudioState{}, DeviceAudioState{Deafened: true}},
		{idDeviceMute, "Unmute", DeviceAudioState{Muted: true}, DeviceAudioState{}},
		{idDeviceDeafen, "Undeafen", DeviceAudioState{Deafened: true}, DeviceAudioState{}},
	} {
		c, emit, commands := testController(t, nil)
		emit(Event{Kind: "phones", Phones: []Phone{{Key: key}}})
		c.SyncDeviceAudio(key, test.before)
		emit(Event{Kind: "session_begin", Session: 1, PhoneKey: key})
		emit(Event{Kind: "session_status", Session: 1, State: "connected"})
		uiDo(func() {
			u := activeWindow
			original := u.controller
			u.controller = c
			defer func() {
				u.controller = original
				u.tick()
			}()
			u.tick()
			triggerControlForTest(test.button, 0)
			select {
			case first := <-commands:
				if first.Value != key || first.Audio == nil || *first.Audio != test.want {
					t.Errorf("wrong first %s request: %+v", test.label, first)
					return
				}
				emit(Event{Kind: "session_end", Session: 1, Message: "receiver_pause"})
				u.tick()
				if got := uiTextAt(test.button); got != test.label {
					t.Errorf("button after disconnect = %q, want %q", got, test.label)
				}
				emit(Event{Kind: "device_audio", PhoneKey: key, RequestID: first.RequestID, Audio: first.Audio})
			default:
				t.Errorf("missing first %s request", test.label)
				return
			}
			triggerControlForTest(test.button, 0)
			saved, err := LoadSettings(u.directory)
			if err != nil || saved.DeviceAudio[key] != test.want || len(commands) != 0 {
				t.Errorf("clicking visible %s reversed the late confirmation: saved %+v, queued %d, err=%v", test.label, saved.DeviceAudio[key], len(commands), err)
			}
		})
	}
}

func TestSyncConfirmedDeviceAudioPersistsOnStopExitAndCrash(t *testing.T) {
	phoneKey := strings.Repeat("d4", 32)
	dir := t.TempDir()
	u := &desktopWindow{
		settings:  Defaults(),
		directory: dir,
	}

	// Never persist while starting or while host confirmation is still pending.
	u.syncConfirmedDeviceAudio(Snapshot{
		Phase:        "starting",
		PhonesLoaded: true,
		Phones:       []Phone{{Key: phoneKey, Name: "Phone"}},
		Connections:  []DeviceConnection{{Key: phoneKey, HostMuted: true}},
	})
	u.syncConfirmedDeviceAudio(Snapshot{
		Phase:        "ready",
		PhonesLoaded: true,
		Phones:       []Phone{{Key: phoneKey, Name: "Phone"}},
		Connections:  []DeviceConnection{{Key: phoneKey, HostMuted: true, HostAudioPending: true}},
	})
	if got := u.settings.DeviceAudio[phoneKey]; got != (DeviceAudioState{}) {
		t.Fatalf("starting/pending state persisted unexpectedly: %+v", got)
	}

	// Persist confirmed state even when Stop/Quit already transitioned out of "ready"
	// or set u.closing = true before the 250 ms tick ran.
	for _, tc := range []struct {
		name    string
		phase   string
		closing bool
		want    DeviceAudioState
	}{
		{name: "stopping", phase: "stopping", closing: false, want: DeviceAudioState{Muted: true}},
		{name: "stopped_after_crash", phase: "stopped", closing: false, want: DeviceAudioState{Deafened: true}},
		{name: "closing_on_quit", phase: "stopping", closing: true, want: DeviceAudioState{Muted: true, Deafened: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			u.closing = tc.closing
			u.syncConfirmedDeviceAudio(Snapshot{
				Phase:        tc.phase,
				PhonesLoaded: true,
				Phones:       []Phone{{Key: phoneKey, Name: "Phone"}},
				Connections: []DeviceConnection{{
					Key:          phoneKey,
					HostMuted:    tc.want.Muted,
					HostDeafened: tc.want.Deafened,
				}},
			})
			saved, err := LoadSettings(dir)
			if err != nil {
				t.Fatal(err)
			}
			if saved.DeviceAudio[phoneKey] != tc.want || u.settings.DeviceAudio[phoneKey] != tc.want {
				t.Fatalf("disk=%+v mem=%+v, want %+v", saved.DeviceAudio[phoneKey], u.settings.DeviceAudio[phoneKey], tc.want)
			}
		})
	}
}
