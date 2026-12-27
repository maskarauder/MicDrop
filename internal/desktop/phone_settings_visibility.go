// SPDX-License-Identifier: MPL-2.0
//go:build windows || (darwin && arm64) || (linux && amd64)

package desktop

func (u *desktopWindow) openPhoneSettings() {
	key := u.selectedDeviceKey()
	if key == "" {
		return
	}
	if u.phoneEditor == nil || u.phoneEditor.key != key {
		u.phoneEditor = &phoneSettingsEditor{key: key, group: "Live"}
	}
	if !u.phoneEditor.awaiting {
		if device, found := deviceByKey(u.controller.Snapshot(), key); found {
			u.loadPhoneSettings(device)
		}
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
