//go:build windows

package desktop

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/maskarauder/MicDrop/internal/phonecontrol"
)

func (u *desktopWindow) selectedDeviceKey() string {
	index := int(int32(send(u.controls[idDeviceList].handle, 0x188, 0, 0)))
	if index >= 0 && index < len(u.deviceKeys) {
		return u.deviceKeys[index]
	}
	return ""
}

func (u *desktopWindow) renderConnections(state Snapshot) {
	if u.controls[idDeviceList].handle == 0 {
		return
	}
	u.saveDeviceAudio(state, u.closing)
	selection := u.deviceSelection(state, u.selectedDeviceKey())
	var display strings.Builder
	connected, paused := 0, 0
	for _, device := range state.Connections {
		fmt.Fprintf(&display, "%s\x00%s\n", device.Key, deviceRowLabel(device))
		if device.State == "connected" {
			connected++
		} else if device.State == "paused" || device.State == "interrupted" {
			paused++
		}
	}
	count := fmt.Sprintf("%d devices connected", connected)
	if connected == 1 {
		count = "1 device connected"
	}
	if paused != 0 {
		count += fmt.Sprintf(" · %d paused", paused)
	}
	if textAt(u.controls[idDeviceCount].handle) != count {
		setText(u.controls[idDeviceCount].handle, count)
	}
	if display.String() != u.deviceDisplay {
		u.deviceDisplay = display.String()
		u.deviceKeys = nil
		send(u.controls[idDeviceList].handle, 0x184, 0, 0)
		for _, device := range state.Connections {
			u.deviceKeys = append(u.deviceKeys, device.Key)
			sendText(u.controls[idDeviceList].handle, 0x180, 0, deviceRowLabel(device))
		}
		if selection >= 0 {
			send(u.controls[idDeviceList].handle, 0x186, uintptr(selection), 0)
		}
	}
	u.closeRemovedPhoneEditor(state)
	device, found := deviceByKey(state, u.selectedDeviceKey())
	u.shownAudio = audioButtons{device.Key, device.audioTarget()}
	metrics := u.deviceMetrics(state, device, found)
	if mic := duplexMicLabel(device, time.Now()); textAt(u.controls[idDeviceMicStatus].handle) != mic {
		setText(u.controls[idDeviceMicStatus].handle, mic)
	}
	if textAt(u.controls[idDeviceMetrics].handle) != metrics {
		setText(u.controls[idDeviceMetrics].handle, metrics)
	}
	if step := state.storeStep(u.busy); textAt(u.controls[idStoreNext].handle) != step {
		setText(u.controls[idStoreNext].handle, step)
	}
	enabled(u.controls[idDeviceSettings].handle, found && phoneSettingsAvailable(device, time.Now()) && !u.closing)
	canToggleAudio := found && !u.closing && (state.Phase == "ready" || state.Phase == "stopped")
	muteLabel, muteActive := deviceMuteButton(device, found)
	muteRole := buttonRoleDefault
	if muteActive {
		muteRole = buttonRoleDestructive
	}
	if textAt(u.controls[idDeviceMute].handle) != muteLabel {
		setText(u.controls[idDeviceMute].handle, muteLabel)
	}
	u.setButtonRole(idDeviceMute, muteRole)
	enabled(u.controls[idDeviceMute].handle, canToggleAudio)
	deafenLabel, deafenActive := deviceDeafenButton(device, found)
	deafenRole := buttonRoleDefault
	if deafenActive {
		deafenRole = buttonRoleDestructive
	}
	if textAt(u.controls[idDeviceDeafen].handle) != deafenLabel {
		setText(u.controls[idDeviceDeafen].handle, deafenLabel)
	}
	u.setButtonRole(idDeviceDeafen, deafenRole)
	enabled(u.controls[idDeviceDeafen].handle, canToggleAudio)
	u.updatePhoneEditor(state)
}

func (u *desktopWindow) loadPhoneSettings(device DeviceConnection) {
	e := u.phoneEditor
	e.load(device)
	setText(u.controls[idPhoneSettingsTitle].handle, "Phone settings — "+device.Name+" · "+device.Key[:min(12, len(device.Key))])
	groups := []string{"Live", "Audio", "Advanced"}
	selection := 0
	for i, group := range groups {
		if e.group == group {
			selection = i
		}
	}
	comboItems(u.controls[idPhoneSettingsGroup].handle, groups, selection)
	u.phoneSettingsGroupChanged()
	u.updatePhoneEditor(u.controller.Snapshot())
}

func (u *desktopWindow) phoneSettingsGroupChanged() {
	e := u.phoneEditor
	if e == nil {
		return
	}
	group := int(int32(send(u.controls[idPhoneSettingsGroup].handle, 0x147, 0, 0)))
	if group < 0 || group >= 3 {
		return
	}
	e.group = []string{"Live", "Audio", "Advanced"}[group]
	e.indices = nil
	send(u.controls[idPhoneSettingsList].handle, 0x184, 0, 0)
	selection := 0
	if e.snapshot != nil {
		for i, field := range e.snapshot.Fields {
			if field.Group != e.group {
				continue
			}
			e.indices = append(e.indices, i)
			label := field.Label + ": " + phoneFieldValue(field)
			sendText(u.controls[idPhoneSettingsList].handle, 0x180, 0, label)
			if field.Key == e.field {
				selection = len(e.indices) - 1
			}
		}
	}
	if len(e.indices) != 0 {
		send(u.controls[idPhoneSettingsList].handle, 0x186, uintptr(selection), 0)
	}
	u.phoneSettingSelected()
}

func (u *desktopWindow) selectedPhoneField() *phonecontrol.Field {
	e := u.phoneEditor
	if e == nil || e.snapshot == nil {
		return nil
	}
	selected := int(int32(send(u.controls[idPhoneSettingsList].handle, 0x188, 0, 0)))
	if selected < 0 || selected >= len(e.indices) {
		return nil
	}
	return &e.snapshot.Fields[e.indices[selected]]
}

func (u *desktopWindow) phoneSettingSelected() {
	if u.phoneEditor != nil {
		u.phoneEditor.validationMessage = ""
	}
	field := u.selectedPhoneField()
	if field == nil {
		setText(u.controls[idPhoneFieldLabel].handle, "No settings in this group.")
		setText(u.controls[idPhoneFieldEffect].handle, "")
	} else {
		u.phoneEditor.field = field.Key
		// Windows names edit boxes and pickers from the preceding label,
		// but reads a checkbox's own caption. Keep ampersands literal.
		heading := field.Label
		if field.Kind == "bool" {
			heading = "Selected setting"
			box := u.controls[idPhoneFieldBool].handle
			if caption := strings.ReplaceAll(field.Label, "&", "&&"); textAt(box) != caption {
				setText(box, caption)
			}
		}
		if label := u.controls[idPhoneFieldLabel].handle; textAt(label) != heading {
			setText(label, heading)
		}
		effect := "Saved for the next connection."
		if field.Effect == "live" {
			effect = "Applies to the current connection."
		}
		if strings.Contains(strings.ToLower(field.Key), "volume") {
			effect += " Changes Android system volume."
		}
		switch field.Kind {
		case "bool":
			var value bool
			_ = json.Unmarshal(field.Value, &value)
			check(u.controls[idPhoneFieldBool].handle, value)
		case "int":
			setText(u.controls[idPhoneFieldInt].handle, string(field.Value))
			send(u.controls[idPhoneFieldInt].handle, 0xC5, 12, 0) // EM_LIMITTEXT
			if field.Minimum != nil && field.Maximum != nil {
				effect += fmt.Sprintf("\r\nAllowed: %d–%d.", *field.Minimum, *field.Maximum)
			}
		case "choice":
			var value string
			_ = json.Unmarshal(field.Value, &value)
			labels := make([]string, 0, len(field.Choices))
			selection := -1
			for i, choice := range field.Choices {
				labels = append(labels, choice.Label)
				if choice.Value == value {
					selection = i
				}
			}
			comboItems(u.controls[idPhoneFieldChoice].handle, labels, selection)
		}
		setText(u.controls[idPhoneFieldEffect].handle, effect)
	}
	u.phoneEditorVisibility()
	u.updatePhoneEditor(u.controller.Snapshot())
}

// Disabling the focused Apply button or picker leaves Windows without a
// keyboard target. Move focus before it is lost, only within this editor.
func (u *desktopWindow) movePhoneFocusFrom(hwnd uintptr) {
	if hwnd == 0 || u.page != 4 || u.closing {
		return
	}
	if focus, _, _ := getFocus.Call(); focus != hwnd {
		return
	}
	target := idPhoneSettingsBack
	if u.phoneFieldsVisible {
		target = idPhoneSettingsList
	}
	setFocus.Call(u.controls[target].handle)
}

func (u *desktopWindow) enablePhoneControl(id int, yes bool) {
	hwnd := u.controls[id].handle
	if !yes {
		u.movePhoneFocusFrom(hwnd)
	}
	enabled(hwnd, yes)
}

func (u *desktopWindow) showPhoneControl(id int, visible bool) {
	mode := uintptr(0)
	if visible {
		mode = 5
	}
	if hwnd := u.controls[id].handle; hwnd != 0 {
		if !visible {
			u.movePhoneFocusFrom(hwnd)
		}
		showWindow.Call(hwnd, mode)
	}
	switch id {
	case idPhoneSettingsGroup:
		showWindow.Call(u.controls[idPhoneSettingsGroupLabel].handle, mode)
	case idPhoneSettingsList:
		showWindow.Call(u.controls[idPhoneSettingsListLabel].handle, mode)
	}
}

func (u *desktopWindow) showNoPhoneSelected() {
	setText(u.controls[idPhoneSettingsTitle].handle, "Phone settings")
	setText(u.controls[idPhoneSettingsStatus].handle, selectPhoneForSettings)
	u.enablePhoneControl(idPhoneSettingsApply, false)
	u.enablePhoneControl(idPhoneSettingsReload, false)
}

func (u *desktopWindow) updatePhoneEditor(state Snapshot) {
	e := u.phoneEditor
	if e == nil {
		return
	}
	device, found := deviceByKey(state, e.key)
	unavailable := phoneSettingsUnavailableMessage(device, found, time.Now())
	available := unavailable == ""
	u.updatePhoneFieldVisibility(available && e.session == device.Session && e.snapshot != nil)
	if e.finishEdit(device) {
		u.loadPhoneSettings(device)
		return
	}
	if available && e.canLoadFirstReport(device) {
		u.loadPhoneSettings(device) // The first snapshot after the waiting message; no fields were shown.
		return
	}
	if available && e.refreshReadOnly(device) {
		u.phoneSettingsGroupChanged()
		return
	}
	message, stale := e.statusMessage(device, available, unavailable)
	setText(u.controls[idPhoneSettingsStatus].handle, message)
	editable := available && device.Settings.Enabled && !stale && !e.awaiting && !device.SettingsPending && !u.closing
	u.enablePhoneControl(idPhoneFieldBool, editable)
	u.enablePhoneControl(idPhoneFieldChoice, editable)
	readOnly(u.controls[idPhoneFieldInt].handle, !editable)
	u.enablePhoneControl(idPhoneSettingsApply, editable && u.selectedPhoneField() != nil)
	u.enablePhoneControl(idPhoneSettingsReload, available && !e.awaiting && !device.SettingsPending)
}

func (u *desktopWindow) applyPhoneSetting() {
	e := u.phoneEditor
	field := u.selectedPhoneField()
	if !u.editingSelectedPhone() || e.snapshot == nil || field == nil || !themeEnabled(u.controls[idPhoneSettingsApply].handle) {
		return
	}
	state := u.controller.Snapshot()
	device, found := deviceByKey(state, e.key)
	if !found || device.Session == 0 || e.session != device.Session {
		e.stale = true
		u.updatePhoneEditor(state)
		return
	}
	var value json.RawMessage
	switch field.Kind {
	case "bool":
		value, _ = json.Marshal(checked(u.controls[idPhoneFieldBool].handle))
	case "int":
		number, err := strconv.Atoi(strings.TrimSpace(textAt(u.controls[idPhoneFieldInt].handle)))
		if err != nil || field.Minimum == nil || field.Maximum == nil || number < *field.Minimum || number > *field.Maximum {
			e.validationMessage = "Enter a whole number within the displayed range."
			u.updatePhoneEditor(state)
			return
		}
		value, _ = json.Marshal(number)
	case "choice":
		index := int(int32(send(u.controls[idPhoneFieldChoice].handle, 0x147, 0, 0)))
		if index < 0 || index >= len(field.Choices) {
			return
		}
		value, _ = json.Marshal(field.Choices[index].Value)
	default:
		return
	}
	if bytes.Equal(bytes.TrimSpace(field.Value), value) {
		e.validationMessage = "This setting already has that value."
		u.updatePhoneEditor(state)
		return
	}
	command := Command{Action: "phone_settings", Value: e.key, Session: e.session, Settings: &phonecontrol.Edit{BaseRevision: e.snapshot.Revision, Changes: map[string]json.RawMessage{field.Key: value}}}
	if err := u.controller.Command(command); err != nil {
		e.validationMessage = err.Error()
		u.updatePhoneEditor(u.controller.Snapshot())
		return
	}
	e.awaiting = true
	e.errorMessage = ""
	e.validationMessage = ""
	u.updatePhoneEditor(u.controller.Snapshot())
}
