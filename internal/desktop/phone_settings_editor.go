// SPDX-License-Identifier: MPL-2.0

package desktop

import (
	"encoding/json"
	"errors"

	"github.com/maskarauder/MicDrop/internal/i18n"
	"github.com/maskarauder/MicDrop/internal/phonecontrol"
)

type phoneSettingsEditor struct {
	key, group, field, errorMessage, validationMessage string
	session, settingsOptOut                            uint64
	snapshot                                           *phonecontrol.Snapshot
	indices                                            []int
	awaiting, stale                                    bool
}

// A fresh snapshot can still carry an older acknowledgment. Only the
// current command's reply should remain visible after an explicit Reload.
func (device DeviceConnection) settingsAcknowledged() bool {
	if device.SettingsCommandID == "" {
		return false
	}
	if device.Settings == nil {
		return device.SettingsAckID == device.SettingsCommandID
	}
	return device.Settings.Ack != nil && device.Settings.Ack.ID == device.SettingsCommandID
}

func (device DeviceConnection) needsSettingsReload() bool {
	return !device.SettingsPending && !device.settingsReloaded &&
		device.SettingsCommandID != "" && !device.settingsAcknowledged()
}

// An unsent edit has no command ID to match. Keep the error in the
// editor until Reload, even if the user selected a different row first.
func (device DeviceConnection) queueErrorNeedsReload() bool {
	return device.settingsQueueFailed && !device.settingsReloaded
}

func (e *phoneSettingsEditor) load(device DeviceConnection) {
	// Selecting a row can happen before, during or after the timeout.
	e.awaiting = device.SettingsPending
	e.snapshot = phonecontrol.CloneSnapshot(device.Settings)
	e.session = device.Session
	e.settingsOptOut = device.settingsOptOut
	e.stale = e.snapshot != nil && device.needsSettingsReload()
	e.errorMessage = ""
	e.validationMessage = ""
}

// A phone selected while its settings are unavailable can have an edit
// that timed out before we opened the editor. In that case a fresh report
// with no matching reply must wait for Reload, even at the same revision.
func (e *phoneSettingsEditor) canLoadFirstReport(device DeviceConnection) bool {
	return e.snapshot == nil && !e.awaiting && !e.stale &&
		!device.SettingsPending && !device.needsSettingsReload()
}

// The opt-in hint replaces the stale warning, so read-only controls must
// show the phone's latest values, even when an unsent draft was on screen.
// A row reopened during a timeout can have no cached fields at all.
// Refreshing the fields keeps pending edits and any required Reload intact.
func (e *phoneSettingsEditor) refreshReadOnly(device DeviceConnection) bool {
	if device.Settings == nil ||
		device.Session == 0 || e.session != device.Session || e.key != device.Key {
		return false
	}
	if device.Settings.Enabled {
		if e.snapshot == nil || !e.snapshot.Enabled || e.settingsOptOut == device.settingsOptOut {
			return false
		}
		// The editor missed the read-only report. Replace its unsent draft
		// with the latest values but require Reload before editing again.
		e.stale = true
	} else if e.snapshot != nil && !e.snapshot.Enabled && e.snapshot.Revision == device.Settings.Revision {
		return false
	}
	e.snapshot = phonecontrol.CloneSnapshot(device.Settings)
	e.settingsOptOut = device.settingsOptOut
	return true
}

// An opt-out can arrive after Apply reads the controls. Compare against the
// live row under the same lock as command validation and enqueueing.
func (c *Controller) applyPhoneDraft(e *phoneSettingsEditor, key string, value json.RawMessage) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if e.stale || e.snapshot == nil || e.settingsOptOut != c.connections[e.key].settingsOptOut {
		return errors.New(i18n.T("errors.reload_before_change"))
	}
	return c.commandLocked(Command{
		Action:  "phone_settings",
		Value:   e.key,
		Session: e.session,
		Settings: &phonecontrol.Edit{
			BaseRevision: e.snapshot.Revision,
			OptOutCount:  e.snapshot.OptOutCount,
			Changes:      map[string]json.RawMessage{key: value},
		},
	})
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
	// Cached phone fields can expire after the phone already acknowledged the
	// command. Keep awaiting until a fresh report arrives instead of marking
	// the edit failed with the phone's success message.
	acknowledged := device.settingsAcknowledged()
	if device.Settings == nil && acknowledged {
		return false
	}
	e.awaiting = false
	if acknowledged {
		// The reply settles the edit, but cannot stand in for Reload after
		// opt-out. A read-only refresh may already have advanced the counter
		// or marked the editor stale while the command ID was on its way.
		if e.settingsOptOut != device.settingsOptOut || (e.snapshot != nil && !e.snapshot.Enabled) {
			e.stale = true
		}
		return !e.stale
	}
	e.stale = true
	e.errorMessage = device.SettingsMessage
	return false
}

// statusMessage returns the editor status text and whether the shown snapshot
// is stale. Local validation messages survive periodic refreshes while the
// snapshot stays fresh, but availability, opt-in, pending, command errors, and
// staleness always take priority.
func (e *phoneSettingsEditor) statusMessage(device DeviceConnection, available bool, unavailable string) (message string, stale bool) {
	stale = e.stale || device.needsSettingsReload() || device.Session == 0 || e.session != device.Session ||
		e.settingsOptOut != device.settingsOptOut ||
		e.snapshot == nil || device.Settings == nil || device.Settings.Revision != e.snapshot.Revision
	message = i18n.T("phone_settings.status_default")
	switch {
	case !available:
		message = unavailable
	case !device.Settings.Enabled && e.session != device.Session && !e.awaiting && !device.SettingsPending:
		// A new session hides the old fields. Viewing the new ones needs
		// only a Reload, even if the phone has never allowed edits.
		message = i18n.T("phone_settings.status_reconnected")
	case !device.Settings.Enabled:
		message = i18n.T("phone_settings.status_opt_in")
	case e.awaiting || device.SettingsPending:
		message = i18n.T("phone_settings.status_waiting")
	case device.queueErrorNeedsReload() && device.Session == e.session:
		stale = true
		message = i18n.T("phone_settings.status_unsent")
		if device.SettingsMessage != "" {
			message += " " + phoneAckMessage(device.SettingsMessage)
		}
	case e.errorMessage != "" && device.Session == e.session:
		message = phoneAckMessage(e.errorMessage)
	case stale:
		message = i18n.T("phone_settings.status_stale")
	case e.validationMessage != "":
		message = e.validationMessage
	case device.SettingsMessage != "" && device.settingsAcknowledged():
		message = phoneAckMessage(device.SettingsMessage)
	}
	return message, stale
}
