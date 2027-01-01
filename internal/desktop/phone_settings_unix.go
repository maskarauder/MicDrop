// SPDX-License-Identifier: MPL-2.0
//go:build (darwin && arm64) || (linux && amd64)

package desktop

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/maskarauder/MicDrop/internal/i18n"
	"github.com/maskarauder/MicDrop/internal/phonecontrol"
)

func (u *desktopWindow) selectedDeviceKey() string {
	index := uiListSelected(idDeviceList)
	if index >= 0 && index < len(u.deviceKeys) {
		return u.deviceKeys[index]
	}
	return ""
}

func (u *desktopWindow) renderConnections(state Snapshot) {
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
	count := i18n.Plural("header.devices_connected", connected, "count", strconv.Itoa(connected))
	if paused != 0 {
		count += i18n.Tf("header.devices_paused_suffix", "count", strconv.Itoa(paused))
	}
	if uiTextAt(idDeviceCount) != count {
		uiSetText(idDeviceCount, count)
	}
	if display.String() != u.deviceDisplay {
		u.deviceDisplay = display.String()
		u.deviceKeys = nil
		var labels []string
		for _, device := range state.Connections {
			u.deviceKeys = append(u.deviceKeys, device.Key)
			labels = append(labels, deviceRowLabel(device))
		}
		uiListItems(idDeviceList, labels, selection)
	}
	u.closeRemovedPhoneEditor(state)
	device, found := deviceByKey(state, u.selectedDeviceKey())
	u.shownAudio = audioButtons{device.Key, device.audioTarget()}
	metrics := strings.ReplaceAll(u.deviceMetrics(state, device, found), "\r\n", "\n")
	mic := strings.ReplaceAll(duplexMicLabel(device, time.Now()), "\r\n", "\n")
	if uiTextAt(idDeviceMicStatus) != mic {
		uiSetText(idDeviceMicStatus, mic)
	}
	if uiTextAt(idDeviceMetrics) != metrics {
		uiSetText(idDeviceMetrics, metrics)
	}
	if step := state.storeStep(u.busy); uiTextAt(idStoreNext) != step {
		uiSetText(idStoreNext, step)
	}
	uiEnabled(idDeviceSettings, found && phoneSettingsAvailable(device, time.Now()) && !u.closing)
	canToggleAudio := found && !u.closing && (state.Phase == "ready" || state.Phase == "stopped")
	muteLabel, muteActive := deviceMuteButton(device, found)
	if uiTextAt(idDeviceMute) != muteLabel {
		uiSetText(idDeviceMute, muteLabel)
	}
	uiSetButtonDestructive(idDeviceMute, muteActive)
	uiEnabled(idDeviceMute, canToggleAudio)
	deafenLabel, deafenActive := deviceDeafenButton(device, found)
	if uiTextAt(idDeviceDeafen) != deafenLabel {
		uiSetText(idDeviceDeafen, deafenLabel)
	}
	uiSetButtonDestructive(idDeviceDeafen, deafenActive)
	uiEnabled(idDeviceDeafen, canToggleAudio)
	u.updatePhoneEditor(state)
}

func (u *desktopWindow) loadPhoneSettings(device DeviceConnection) {
	e := u.phoneEditor
	e.load(device)
	uiSetText(idPhoneSettingsTitle, i18n.Tf("phone_settings.title_for", "name", device.Name, "key", device.Key[:min(12, len(device.Key))]))
	selection := 0
	for i, group := range phoneGroupWire {
		if e.group == group {
			selection = i
		}
	}
	uiComboItems(idPhoneSettingsGroup, phoneGroupLabels(), selection)
	u.phoneSettingsGroupChanged()
	u.updatePhoneEditor(u.controller.Snapshot())
}

func (u *desktopWindow) phoneSettingsGroupChanged() {
	e := u.phoneEditor
	if e == nil {
		return
	}
	group := uiComboSelected(idPhoneSettingsGroup)
	if group < 0 || group >= len(phoneGroupWire) {
		return
	}
	e.group = phoneGroupWire[group]
	e.indices = nil
	var labels []string
	selection := -1
	if e.snapshot != nil {
		for i, field := range e.snapshot.Fields {
			if field.Group != e.group {
				continue
			}
			if selection < 0 {
				selection = 0
			}
			e.indices = append(e.indices, i)
			labels = append(labels, phoneFieldLabel(field)+": "+phoneFieldValue(field))
			if field.Key == e.field {
				selection = len(e.indices) - 1
			}
		}
	}
	uiListItems(idPhoneSettingsList, labels, selection)
	u.phoneSettingSelected()
}

func (u *desktopWindow) selectedPhoneField() *phonecontrol.Field {
	e := u.phoneEditor
	if e == nil || e.snapshot == nil {
		return nil
	}
	selected := uiListSelected(idPhoneSettingsList)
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
		uiSetText(idPhoneFieldLabel, i18n.T("phone_settings.no_settings"))
		uiSetText(idPhoneFieldEffect, "")
	} else {
		u.phoneEditor.field = field.Key
		uiSetText(idPhoneFieldLabel, phoneFieldLabel(*field))
		effect := phoneFieldEffect(*field)
		if strings.Contains(strings.ToLower(field.Key), "volume") {
			effect += i18n.T("phone_settings.volume_android")
		}
		switch field.Kind {
		case "bool":
			var value bool
			_ = json.Unmarshal(field.Value, &value)
			uiCheck(idPhoneFieldBool, value)
		case "int":
			uiSetText(idPhoneFieldInt, string(field.Value))
			uiSetMaxLength(idPhoneFieldInt, 12)
			if field.Minimum != nil && field.Maximum != nil {
				effect += "\n" + i18n.Tf("phone_settings.allowed_range", "min", strconv.Itoa(*field.Minimum), "max", strconv.Itoa(*field.Maximum))
			}
		case "choice":
			var value string
			_ = json.Unmarshal(field.Value, &value)
			labels := make([]string, 0, len(field.Choices))
			selection := -1
			for i, choice := range field.Choices {
				labels = append(labels, phoneChoiceLabel(choice))
				if choice.Value == value {
					selection = i
				}
			}
			uiComboItems(idPhoneFieldChoice, labels, selection)
		}
		uiSetText(idPhoneFieldEffect, effect)
	}
	u.phoneEditorVisibility()
	u.updatePhoneEditor(u.controller.Snapshot())
}

func (u *desktopWindow) showPhoneControl(id int, visible bool) {
	uiSetVisible(id, visible)
}

func (u *desktopWindow) showNoPhoneSelected() {
	uiSetText(idPhoneSettingsTitle, i18n.T("phone_settings.title"))
	uiSetText(idPhoneSettingsStatus, selectPhoneForSettingsText())
	uiEnabled(idPhoneSettingsApply, false)
	uiEnabled(idPhoneSettingsReload, false)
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
		u.loadPhoneSettings(device)
		return
	}
	if available && e.refreshReadOnly(device) {
		u.phoneSettingsGroupChanged()
		return
	}
	message, stale := e.statusMessage(device, available, unavailable)
	uiSetText(idPhoneSettingsStatus, message)
	editable := available && device.Settings.Enabled && !stale && !e.awaiting && !device.SettingsPending && !u.closing
	uiEnabled(idPhoneFieldBool, editable)
	uiEnabled(idPhoneFieldChoice, editable)
	uiReadOnly(idPhoneFieldInt, !editable)
	uiEnabled(idPhoneSettingsApply, editable && u.selectedPhoneField() != nil)
	uiEnabled(idPhoneSettingsReload, available && !e.awaiting && !device.SettingsPending)
}

func (u *desktopWindow) applyPhoneSetting() {
	e := u.phoneEditor
	field := u.selectedPhoneField()
	if !u.editingSelectedPhone() || e.snapshot == nil || field == nil || !uiIsEnabled(idPhoneSettingsApply) {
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
		value, _ = json.Marshal(uiChecked(idPhoneFieldBool))
	case "int":
		number, err := strconv.Atoi(strings.TrimSpace(uiTextAt(idPhoneFieldInt)))
		if err != nil || field.Minimum == nil || field.Maximum == nil || number < *field.Minimum || number > *field.Maximum {
			e.validationMessage = i18n.T("phone_settings.err_int_range")
			u.updatePhoneEditor(state)
			return
		}
		value, _ = json.Marshal(number)
	case "choice":
		index := uiComboSelected(idPhoneFieldChoice)
		if index < 0 || index >= len(field.Choices) {
			return
		}
		value, _ = json.Marshal(field.Choices[index].Value)
	default:
		return
	}
	if bytes.Equal(bytes.TrimSpace(field.Value), value) {
		e.validationMessage = i18n.T("phone_settings.err_unchanged")
		u.updatePhoneEditor(state)
		return
	}
	if err := u.controller.applyPhoneDraft(e, field.Key, value); err != nil {
		e.validationMessage = err.Error()
		u.updatePhoneEditor(u.controller.Snapshot())
		return
	}
	e.awaiting = true
	e.errorMessage = ""
	e.validationMessage = ""
	u.updatePhoneEditor(u.controller.Snapshot())
}
