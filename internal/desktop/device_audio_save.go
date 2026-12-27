// SPDX-License-Identifier: MPL-2.0
//go:build windows || (darwin && arm64) || (linux && amd64)

package desktop

import (
	"maps"
	"time"
)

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

func (u *desktopWindow) deviceMetrics(device DeviceConnection, found bool) string {
	if !u.audioRetry.IsZero() {
		return "Mute/Deafen not saved.\r\nRetrying. Check storage."
	}
	if !found {
		return "Select a phone to view its connection."
	}
	return connectionMetricsLabel(device, time.Now())
}
