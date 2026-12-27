// SPDX-License-Identifier: MPL-2.0
//go:build (linux && amd64) || (darwin && arm64)

package desktop

import (
	"strings"
	"testing"
	"time"
)

// Change the selected row twice while the first phone's edit is pending.
// Its matching reply should still load without asking for Reload.
func reselectPendingPhone(t *testing.T, uiDo func(func())) {
	t.Helper()
	var waiting bool
	uiDo(func() {
		labels := []string{"First phone", "Second phone"}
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

// The first phone times out and reports fresh fields while the other row
// is selected. Returning to the first row must not count as a Reload.
func checkReselectAfterTimeout(t *testing.T, uiDo func(func()), emit func(Event), phone *DeviceConnection) {
	t.Helper()
	selectPhone := func(index int) {
		uiDo(func() {
			uiListItems(idDeviceList, []string{"First phone", "Second phone"}, index)
			triggerControlForTest(idDeviceList, 1)
		})
	}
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
	missing := copyConnection(phone)
	missing.Settings, missing.UpdatedAt = nil, time.Now()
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
	phone.UpdatedAt = time.Now()
	emit(Event{Kind: "phone_state", Session: 1, Connection: &phone})
	wait(func() bool {
		var editable bool
		uiDo(func() { editable = uiIsEnabled(idPhoneSettingsApply) })
		return editable
	})
	checkFields(true)
	// The following Apply must still send the unsaved "false" value.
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
