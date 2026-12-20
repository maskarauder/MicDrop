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

// finishEdit returns true when the editor can load the phone's response.
// A snapshot may still carry an older acknowledgment while a new edit is
// pending, after a timeout, or after the phone disables editing.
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
	if device.SettingsCommandID != "" && device.Settings != nil && device.Settings.Ack != nil &&
		device.Settings.Ack.ID == device.SettingsCommandID {
		return true
	}
	e.stale = true
	e.errorMessage = device.SettingsMessage
	return false
}
