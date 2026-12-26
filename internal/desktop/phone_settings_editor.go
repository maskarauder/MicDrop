// SPDX-License-Identifier: MPL-2.0

package desktop

import "github.com/maskarauder/MicDrop/internal/phonecontrol"

type phoneSettingsEditor struct {
	key, group, field, errorMessage string
	session                         uint64
	snapshot                        *phonecontrol.Snapshot
	indices                         []int
	awaiting, stale                 bool
}

// A fresh snapshot can still carry an older acknowledgment. Only the
// current command's reply should remain visible after an explicit Reload.
func (device DeviceConnection) settingsAcknowledged() bool {
	return device.SettingsCommandID != "" && device.Settings != nil && device.Settings.Ack != nil &&
		device.Settings.Ack.ID == device.SettingsCommandID
}

// A phone selected while its settings are unavailable can have an edit
// that timed out before we opened the editor. In that case a fresh report
// with no matching reply must wait for Reload, even at the same revision.
func (e *phoneSettingsEditor) canLoadFirstReport(device DeviceConnection) bool {
	return e.snapshot == nil && !e.awaiting && !e.stale &&
		(device.SettingsCommandID == "" || device.settingsAcknowledged())
}

// finishEdit returns true when the editor can load the phone's response.
func (e *phoneSettingsEditor) finishEdit(device DeviceConnection) bool {
	if !e.awaiting {
		return false
	}
	if device.Session == 0 || device.Session != e.session {
		e.awaiting = false
		e.stale = true
		return false
	}
	if device.SettingsPending {
		return false
	}
	e.awaiting = false
	if device.settingsAcknowledged() {
		return true
	}
	e.stale = true
	e.errorMessage = device.SettingsMessage
	return false
}
