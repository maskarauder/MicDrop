// SPDX-License-Identifier: MPL-2.0
//go:build windows || (darwin && arm64) || (linux && amd64)

package desktop

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// The phone changes its live output while desktop editing stays disabled.
// Refresh the native controls immediately so the old value can't pass.
func checkReadOnlyPhoneChange(t *testing.T, emit func(Event), phone DeviceConnection, render func(), checked, enabled func(int) bool) {
	t.Helper()
	phone = copyConnection(phone)
	phone.Settings.Revision = strings.Repeat("5", 64)
	phone.Settings.Fields[0].Value = json.RawMessage("false")
	phone.UpdatedAt = time.Now()
	emit(Event{Kind: "phone_state", Session: 1, Connection: &phone})
	render()
	if checked(idPhoneFieldBool) || enabled(idPhoneFieldBool) || enabled(idPhoneSettingsApply) || !enabled(idPhoneSettingsReload) {
		t.Fatal("read-only editor did not follow the phone's output change with editing locked")
	}
}

func TestDeviceSelectionSurvivesReorderAndStartup(t *testing.T) {
	var u desktopWindow
	state := Snapshot{PhonesLoaded: true, Connections: []DeviceConnection{{Key: "b"}, {Key: "a", State: "paused"}}}
	if got := u.deviceSelection(state, ""); got != 0 {
		t.Fatalf("initial selection = %d", got)
	}
	u.deviceKeys = []string{"a", "b"}
	u.page = 4
	editor := &phoneSettingsEditor{key: "a", awaiting: true}
	u.phoneEditor = editor
	if got := u.deviceSelection(state, "a"); got != 1 {
		t.Fatalf("reordering lost the selected phone: %d", got)
	}
	if got := u.deviceSelection(state, "b"); got != 0 {
		t.Fatalf("editor overrode explicit row change: %d", got)
	}
	u.closeRemovedPhoneEditor(state)
	u.closeRemovedPhoneEditor(Snapshot{Phase: "starting"})
	if u.phoneEditor != editor || !editor.awaiting {
		t.Fatal("pause or startup discarded a pending edit")
	}
	u.deviceKeys = nil
	if got := u.deviceSelection(state, ""); got != 1 {
		t.Fatalf("header and editor target different phones after startup: %d", got)
	}
	state.Connections = state.Connections[:1]
	if got := u.deviceSelection(state, ""); got != -1 {
		t.Fatalf("replacement inherited selection: %d", got)
	}
	u.page = 1
	u.closeRemovedPhoneEditor(state)
	if u.page != 1 || u.phoneEditor != nil {
		t.Fatal("removal must discard a hidden editor without changing pages")
	}
	u.deviceKeys = []string{"b"}
	if got := u.deviceSelection(state, ""); got != -1 {
		t.Fatalf("later refresh silently picked a phone: %d", got)
	}
}

func TestDeviceSelectionKeepsAudioTargetAcrossHostRestart(t *testing.T) {
	// Mirror the native lists. Read the old selection, then replace the rows.
	var u desktopWindow
	u.page = 2                                     // Mute and Deafen work outside the settings editor.
	u.phoneEditor = &phoneSettingsEditor{key: "a"} // Hidden editor is unrelated.
	var selected string
	render := func(want string, loaded bool, keys ...string) {
		t.Helper()
		s := Snapshot{PhonesLoaded: loaded}
		for _, key := range keys {
			s.Connections = append(s.Connections, DeviceConnection{Key: key, Name: "Phone"})
		}
		index := u.deviceSelection(s, selected)
		u.deviceKeys, selected = keys, ""
		if index >= 0 {
			selected = keys[index]
		}
		if selected != want {
			t.Fatalf("Mute and Deafen target %q, want %q (phones %v, loaded %v)", selected, want, keys, loaded)
		}
	}

	render("", true)
	render("a", true, "a", "b") // First populated list.
	selected = "b"
	render("", false)
	render("b", true, "a", "b") // Ordinary restart.

	render("", false)
	render("", false, "a") // Another phone reports before approvals.
	render("", false)      // Host starts again before it finished loading.
	render("", false)
	render("b", true, "a", "b")

	render("", false)
	render("", false, "a")
	selected = "a"
	render("a", true, "a", "b") // The user explicitly changed the target.

	selected = "b"
	render("", false)
	render("", false, "a")
	render("", true, "a")      // Same rows, but B's removal is now confirmed.
	render("", true, "a", "b") // Re-approval must not revive the target.
	render("", false)
	render("", true, "a", "b") // Restart with selection already cleared.

	selected = "a"
	render("", false)
	render("", true) // Empty approvals arrived without any visible list change.
	render("", true, "c")
	selected = "c"
	render("c", true, "c")
}
