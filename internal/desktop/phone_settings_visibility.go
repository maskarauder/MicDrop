// SPDX-License-Identifier: MPL-2.0
//go:build windows || (darwin && arm64) || (linux && amd64)

package desktop

import "github.com/maskarauder/MicDrop/internal/i18n"

func deviceByKey(state Snapshot, key string) (DeviceConnection, bool) {
	for _, device := range state.Connections {
		if device.Key == key {
			return device, true
		}
	}
	return DeviceConnection{}, false
}

// Only the first populated list in this window gets a default selection.
// Run on every render: approvals can arrive without changing any labels.
func (u *desktopWindow) deviceSelection(state Snapshot, selected string) int {
	if selected == "" && u.page == 4 && u.phoneEditor != nil {
		selected = u.phoneEditor.key
	}
	if selected == "" {
		selected = u.restartDeviceKey
	}
	u.restartDeviceKey = ""
	if !u.deviceListSeen && len(state.Connections) != 0 {
		u.deviceListSeen = true
		if selected == "" {
			return 0
		}
	}
	for i, row := range state.Connections {
		if row.Key == selected {
			return i
		}
	}
	// During a restart, rows disappear and another phone may reconnect
	// first. Only a complete approval list confirms removal.
	if !state.PhonesLoaded {
		u.restartDeviceKey = selected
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

const selectPhoneForSettings = "Select a phone to view its settings."

func selectPhoneForSettingsText() string { return i18n.T("phone_settings.select_phone") }

// A user can explicitly clear the selection. Drop the old target before
// rendering so restart recovery cannot restore it during a list refresh.
func (u *desktopWindow) deviceSelectionChanged() {
	key := u.selectedDeviceKey()
	u.restartDeviceKey = ""
	if u.page == 4 && u.phoneEditor != nil && u.phoneEditor.key != key {
		u.phoneEditor = nil
		u.updatePhoneFieldVisibility(false)
	}
	u.renderConnections(u.controller.Snapshot())
	if u.page == 4 {
		u.openPhoneSettings()
		if u.phoneEditor == nil {
			u.showNoPhoneSelected()
		}
	}
}

func (u *desktopWindow) openPhoneSettings() {
	key := u.selectedDeviceKey()
	if key == "" {
		return
	}
	state := u.controller.Snapshot()
	device, found := deviceByKey(state, key)
	if !found {
		return
	}
	if u.phoneEditor == nil || u.phoneEditor.key != key {
		u.phoneEditor = &phoneSettingsEditor{key: key, group: "Live"}
	} else if u.page == 4 {
		// Activating the same row only refreshes the open editor. Keep
		// drafts across report gaps and require Reload after a reconnect.
		u.updatePhoneEditor(state)
		return
	}
	if !u.phoneEditor.awaiting {
		u.loadPhoneSettings(device)
	}
	u.selectPage(4)
}

// A queued action can arrive after the list changes but before its notification.
func (u *desktopWindow) editingSelectedPhone() bool {
	return u.page == 4 && u.phoneEditor != nil && u.phoneEditor.key == u.selectedDeviceKey()
}

func (u *desktopWindow) reloadPhoneSettings() {
	if !u.editingSelectedPhone() || u.phoneEditor.awaiting {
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
