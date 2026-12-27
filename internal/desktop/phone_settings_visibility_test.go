// SPDX-License-Identifier: MPL-2.0
//go:build windows || (darwin && arm64) || (linux && amd64)

package desktop

import "testing"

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
