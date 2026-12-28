// SPDX-License-Identifier: MPL-2.0
//go:build windows || (darwin && arm64) || (linux && amd64)

package desktop

import (
	"maps"
	"time"
)

func (u *desktopWindow) toggleDeviceAudio(toggleMute, toggleDeafen bool) {
	state := u.controller.Snapshot()
	if u.closing || (state.Phase != "ready" && state.Phase != "stopped") {
		return
	}
	key := u.selectedDeviceKey()
	if key == "" {
		return
	}
	device, found := deviceByKey(state, key)
	if !found {
		return
	}
	if err := u.changeDeviceAudio(state.Phase, device, toggleMute, toggleDeafen); err != nil {
		u.showErr(err)
		return
	}
	u.renderConnections(u.controller.Snapshot())
}

func (u *desktopWindow) changeDeviceAudio(phase string, device DeviceConnection, toggleMute, toggleDeafen bool) error {
	updated := DeviceAudioState{Muted: device.HostMuted, Deafened: device.HostDeafened}
	if device.HostAudioPending {
		updated = device.HostAudioDesired
	}
	if toggleMute {
		updated.Muted = !updated.Muted
	}
	if toggleDeafen {
		updated.Deafened = !updated.Deafened
	}
	if phase == "ready" {
		// A phone can reconnect after the UI reads its row. Command checks
		// the session while queueing. The ensuing render saves offline
		// preferences immediately and keeps active changes pending.
		return u.controller.Command(Command{Action: "device_audio", Value: device.Key, Audio: &updated})
	}
	// With the host stopped there is no command or confirmation to wait for.
	next := u.settings.Clone()
	next.SetDeviceAudio(device.Key, updated)
	if err := SaveSettings(u.directory, next); err != nil {
		return err
	}
	u.settings = next
	u.controller.SyncDeviceAudio(device.Key, updated)
	return nil
}

// Actions such as Stop and Exit get a final save attempt even if a recent
// render failed. A regular tick retries more slowly than the UI refreshes.
func (u *desktopWindow) syncConfirmedDeviceAudio(state Snapshot) {
	u.saveDeviceAudio(state, true)
}

func (u *desktopWindow) saveDeviceAudio(state Snapshot, force bool) {
	audio := u.confirmedDeviceAudio(state)
	retry := !u.audioRetry.IsZero() && (force || !time.Now().Before(u.audioRetry))
	if !retry && maps.Equal(audio, u.settings.DeviceAudio) {
		return
	}
	// Keep the latest confirmed controls for an in-process restart, even if
	// storage fails. Never include uncommitted form edits.
	u.settings.DeviceAudio = audio
	if err := SaveSettings(u.directory, u.settings); err != nil {
		u.audioRetry = time.Now().Add(2 * time.Second)
		return
	}
	u.audioRetry = time.Time{}
}

func (u *desktopWindow) confirmedDeviceAudio(state Snapshot) map[string]DeviceAudioState {
	if state.Phase == "starting" || !state.PhonesLoaded {
		return u.settings.DeviceAudio
	}
	// Keep prior confirmations for pending commands and drop removed phones.
	var next Settings
	allowed := make(map[string]bool, len(state.Phones))
	for _, phone := range state.Phones {
		allowed[phone.Key] = true
		next.SetDeviceAudio(phone.Key, u.settings.DeviceAudio[phone.Key])
	}
	for _, device := range state.Connections {
		if allowed[device.Key] && !device.HostAudioPending {
			next.SetDeviceAudio(device.Key, DeviceAudioState{Muted: device.HostMuted, Deafened: device.HostDeafened})
		}
	}
	return next.DeviceAudio
}

func (u *desktopWindow) deviceMetrics(state Snapshot, device DeviceConnection, found bool) string {
	if !u.audioRetry.IsZero() {
		return "Mute/Deafen not saved.\r\nRetrying. Check storage."
	}
	if found {
		return connectionMetricsLabel(device, time.Now())
	}
	if len(state.Connections) != 0 {
		return "Select a phone to view its connection."
	}
	// The footer retains action errors and LAN warnings when the host
	// stops. Avoid competing instructions while those messages are up.
	if u.closing || u.busy || u.modal || state.Failed || state.HasActiveSession() ||
		(state.Message != "" && !state.replaceOnStop) {
		return ""
	}
	switch state.Phase {
	case "stopped":
		return "Choose a LAN adapter in Connection.\r\nThen select Start host."
	case "ready":
		// The host can be ready before the saved phones arrive on restart.
		if !state.PhonesLoaded || len(state.Phones) != 0 {
			return ""
		}
		if state.Link == "" || !time.Now().Before(state.Expires) {
			return "Phones → Pair a phone\r\nIn the app, turn on Play desktop audio."
		}
		if state.Pending.ID != "" {
			return "Approve only if request IDs match.\r\nOtherwise choose Reject in Phones."
		}
		return "Scan the QR or paste the link.\r\nTap Connect on your phone."
	}
	return ""
}

// The user has confirmed removal, but the host can still fail to save it.
// Leave Mute and Deafen intact until confirmedDeviceAudio sees the updated
// approval list. That path also retries failed settings writes.
func (u *desktopWindow) queuePhoneRemoval(key string) error {
	if u.closing || u.destroyed {
		return nil
	}
	return u.controller.Command(Command{Action: "revoke", Value: key})
}
