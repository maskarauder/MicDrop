// SPDX-License-Identifier: MPL-2.0
//go:build windows || (darwin && arm64) || (linux && amd64)

package desktop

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
