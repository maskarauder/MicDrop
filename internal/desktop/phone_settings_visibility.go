// SPDX-License-Identifier: MPL-2.0
//go:build windows || (darwin && arm64) || (linux && amd64)

package desktop

func deviceByKey(state Snapshot, key string) (DeviceConnection, bool) {
	for _, device := range state.Connections {
		if device.Key == key {
			return device, true
		}
	}
	return DeviceConnection{}, false
}

// Keep the header bound to the selected phone when rows move. Only a new
// list gets a default selection. Losing a row must not redirect Mute or
// Deafen to the next phone, even when its label changes on a later tick.
func (u *desktopWindow) deviceSelection(state Snapshot, selected string) int {
	if selected == "" && u.page == 4 && u.phoneEditor != nil {
		// During host startup the rows can disappear before approvals load.
		selected = u.phoneEditor.key
	}
	if selected == "" && len(u.deviceKeys) == 0 && len(state.Connections) != 0 {
		return 0
	}
	for i, row := range state.Connections {
		if row.Key == selected {
			return i
		}
	}
	return -1
}

// Once approvals load, every paired phone has a row, including paused and
// offline phones. Discard only a removed phone's editor, even if hidden.
func (u *desktopWindow) closeRemovedPhoneEditor(state Snapshot) {
	if u.phoneEditor == nil || !state.PhonesLoaded {
		return
	}
	if _, found := deviceByKey(state, u.phoneEditor.key); found {
		return
	}
	u.phoneEditor = nil
	u.phoneFieldsVisible = false
	if u.page == 4 {
		u.selectPage(2)
	}
}

func (u *desktopWindow) openPhoneSettings() {
	key := u.selectedDeviceKey()
	if key == "" {
		return
	}
	device, found := deviceByKey(u.controller.Snapshot(), key)
	if !found {
		return
	}
	if u.phoneEditor == nil || u.phoneEditor.key != key {
		u.phoneEditor = &phoneSettingsEditor{key: key, group: "Live"}
	}
	if !u.phoneEditor.awaiting {
		u.loadPhoneSettings(device)
	}
	u.selectPage(4)
}

func (u *desktopWindow) reloadPhoneSettings() {
	if u.phoneEditor == nil || u.phoneEditor.awaiting {
		return
	}
	if device, ok := u.controller.reloadPhoneSettings(u.phoneEditor.key); ok {
		u.loadPhoneSettings(device)
	}
}

// Keep a draft during a gap in reports. Hiding the native controls avoids
// displaying expired values or reloading over the user's input every tick.
func (u *desktopWindow) updatePhoneFieldVisibility(visible bool) {
	if u.phoneFieldsVisible != visible {
		u.phoneFieldsVisible = visible
		u.phoneEditorVisibility()
	}
}

func (u *desktopWindow) phoneEditorVisibility() {
	show := u.page == 4 && u.phoneFieldsVisible
	for _, id := range []int{idPhoneSettingsGroup, idPhoneSettingsList, idPhoneFieldLabel, idPhoneFieldEffect} {
		u.showPhoneControl(id, show)
	}
	field := u.selectedPhoneField()
	u.showPhoneControl(idPhoneFieldBool, show && field != nil && field.Kind == "bool")
	u.showPhoneControl(idPhoneFieldInt, show && field != nil && field.Kind == "int")
	u.showPhoneControl(idPhoneFieldChoice, show && field != nil && field.Kind == "choice")
}
