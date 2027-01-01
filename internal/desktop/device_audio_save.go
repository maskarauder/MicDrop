// SPDX-License-Identifier: MPL-2.0
//go:build windows || (darwin && arm64) || (linux && amd64)

package desktop

import (
	"maps"
	"strings"
	"time"

	"github.com/maskarauder/MicDrop/internal/i18n"
)

type audioButtons struct {
	key    string
	target DeviceAudioState
}

func (u *desktopWindow) toggleDeviceAudio(toggleMute, toggleDeafen bool) {
	state := u.controller.Snapshot()
	if u.closing || (state.Phase != "ready" && state.Phase != "stopped") {
		return
	}
	key := u.selectedDeviceKey()
	if key == "" || key != u.shownAudio.key {
		return
	}
	device, found := deviceByKey(state, key)
	if !found {
		return
	}
	// A reply after disconnect can complete the button's action before
	// the next render. Never turn a visible Mute into Unmute (or vice
	// versa). Changes to the other button do not invalidate this click.
	current := device.audioTarget()
	if (toggleMute && current.Muted != u.shownAudio.target.Muted) ||
		(toggleDeafen && current.Deafened != u.shownAudio.target.Deafened) {
		return
	}
	if err := u.changeDeviceAudio(state.Phase, device, toggleMute, toggleDeafen); err != nil {
		u.showErr(err)
		return
	}
	u.renderConnections(u.controller.Snapshot())
}

func (device DeviceConnection) audioTarget() DeviceAudioState {
	if device.HostAudioPending {
		return device.HostAudioDesired
	}
	return DeviceAudioState{Muted: device.HostMuted, Deafened: device.HostDeafened}
}

func (u *desktopWindow) changeDeviceAudio(phase string, device DeviceConnection, toggleMute, toggleDeafen bool) error {
	updated := device.audioTarget()
	if toggleMute {
		updated.Muted = !updated.Muted
	}
	if toggleDeafen {
		updated.Deafened = !updated.Deafened
	}
	if phase == "ready" {
		return u.controller.queueAudioToggle(device.Key, updated, toggleMute, toggleDeafen)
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

func (c *Controller) queueAudioToggle(key string, updated DeviceAudioState, toggleMute, toggleDeafen bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	// Keep the requested value of the button the user pressed. A failure or
	// disconnect since the UI read the row may have rolled back the other
	// control. Read it under the same lock as dispatch so it isn't retried.
	current := c.connection(key).audioTarget()
	if !toggleMute {
		updated.Muted = current.Muted
	}
	if !toggleDeafen {
		updated.Deafened = current.Deafened
	}
	// A previous command can also fail after dispatch. Keep which button
	// was pressed so the worker can use the settled value of the other one.
	button := BothControls
	if toggleMute && !toggleDeafen {
		button = MuteOnly
	} else if toggleDeafen && !toggleMute {
		button = DeafenOnly
	}
	return c.commandLocked(Command{Action: "device_audio", Value: key, Audio: &updated, AudioOnly: button})
}

// Windows can destroy the window without another tick after logoff.
// Stop accepting replies before taking the final snapshot, then save
// outside the controller lock while the host finishes cleanup.
func (c *Controller) stopForLogoff(save func(Snapshot)) <-chan struct{} {
	done := c.Stop()
	save(c.Snapshot())
	return done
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
		if !allowed[device.Key] {
			continue
		}
		if !device.HostAudioPending {
			next.SetDeviceAudio(device.Key, DeviceAudioState{Muted: device.HostMuted, Deafened: device.HostDeafened})
		} else if confirmed, ok := state.confirmedAudio[device.Key]; ok {
			// The previous button may have settled since the last render.
			next.SetDeviceAudio(device.Key, confirmed)
		}
	}
	return next.DeviceAudio
}

func (u *desktopWindow) deviceMetrics(state Snapshot, device DeviceConnection, found bool) string {
	if !u.audioRetry.IsZero() {
		return strings.ReplaceAll(i18n.T("metrics.audio_retry"), "\n", "\r\n")
	}
	if found {
		return connectionMetricsLabel(device, time.Now())
	}
	if len(state.Connections) != 0 {
		return i18n.T("header.select_phone_metrics")
	}
	// The footer retains action errors and LAN warnings when the host
	// stops. Avoid competing instructions while those messages are up.
	if u.closing || u.busy || u.modal || state.Failed || state.HasActiveSession() ||
		(state.Message != "" && !state.replaceOnStop) {
		return ""
	}
	switch state.Phase {
	case "stopped":
		return strings.ReplaceAll(i18n.T("metrics.guide_stopped"), "\n", "\r\n")
	case "ready":
		// The host can be ready before the saved phones arrive on restart.
		if !state.PhonesLoaded || len(state.Phones) != 0 {
			return ""
		}
		if state.Link == "" || !time.Now().Before(state.Expires) {
			return strings.ReplaceAll(i18n.T("metrics.guide_pair"), "\n", "\r\n")
		}
		if state.Pending.deciding {
			return i18n.T("status.updating_pairing")
		}
		if state.Pending.ID != "" {
			return strings.ReplaceAll(i18n.T("metrics.guide_approve"), "\n", "\r\n")
		}
		return strings.ReplaceAll(i18n.T("metrics.guide_scan"), "\n", "\r\n")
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
