package desktop

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/maskarauder/MicDrop/internal/phonecontrol"
)

const (
	statusToneNeutral   = 0
	statusToneReady     = 1
	statusToneConnected = 2
	statusToneAttention = 3
)

func hostStatusTone(state Snapshot) int {
	switch {
	case state.SessionState == "connected":
		return statusToneConnected
	case state.Failed || state.Pending.ID != "" ||
		state.SessionState == "paused" || state.SessionState == "interrupted" || state.SessionState == "reconnecting":
		return statusToneAttention
	case state.Phase == "ready" || state.Phase == "starting" || state.SessionState == "connecting":
		return statusToneReady
	default:
		return statusToneNeutral
	}
}

func connectionStateLabel(state string) string {
	switch state {
	case "connected":
		return "Connected"
	case "paused":
		return "Paused (last reported)"
	case "interrupted":
		return "Interrupted (last reported)"
	case "connecting", "new":
		return "Connecting"
	case "reconnecting", "checking", "disconnected", "failed":
		if state != "disconnected" {
			return "Reconnecting"
		}
	}
	return "Offline"
}

func freshPhoneTime(value, now time.Time) bool {
	return !value.IsZero() && now.Sub(value) >= 0 && now.Sub(value) <= 10*time.Second
}

func phoneSettingsAvailable(device DeviceConnection, now time.Time) bool {
	return device.State == "connected" && device.settingsAt(now) != nil && freshPhoneTime(device.UpdatedAt, now)
}

// phoneSettingsUnavailableMessage is "" while settings can be edited. Only the
// host's negotiation flag separates an older phone from a current one that has
// not yet sent its first snapshot.
func phoneSettingsUnavailableMessage(device DeviceConnection, found bool, now time.Time) string {
	switch {
	case found && phoneSettingsAvailable(device, now):
		return ""
	case !found || device.State != "connected":
		return "Available only while connected. Resume or reconnect it to make changes."
	case !device.SettingsSupported:
		return "Update MicDrop on the phone and reconnect to edit settings from this computer."
	}
	return "Waiting for the phone to share its settings…"
}

func deviceRowLabel(device DeviceConnection) string {
	tags := ""
	muteChanging := device.HostAudioPending && device.HostAudioDesired.Muted != device.HostMuted
	deafenChanging := device.HostAudioPending && device.HostAudioDesired.Deafened != device.HostDeafened
	switch {
	case muteChanging && device.HostAudioDesired.Muted:
		tags += " [Muting…]"
	case muteChanging:
		tags += " [Unmuting…]"
	case device.HostMuted:
		tags += " [Muted]"
	}
	switch {
	case deafenChanging && device.HostAudioDesired.Deafened:
		tags += " [Deafening…]"
	case deafenChanging:
		tags += " [Undeafening…]"
	case device.HostDeafened:
		tags += " [Deafened]"
	}
	if device.HostAudioPending && !muteChanging && !deafenChanging {
		tags += " [Updating…]"
	}
	maxName := 22
	if tags != "" {
		maxName = 16
	}
	name := []rune(device.Name)
	if len(name) > maxName {
		name = append(name[:maxName-1], '…')
	}
	stateLabel := strings.TrimSuffix(connectionStateLabel(device.State), " (last reported)")
	return string(name) + " · " + stateLabel + " · " + device.Key[:min(8, len(device.Key))] + tags
}

// DeviceRowLabel formats a phone row's status and server-side audio tags for
// desktop presentation.
func DeviceRowLabel(device DeviceConnection) string {
	return deviceRowLabel(device)
}

func deviceMuteButton(device DeviceConnection, found bool) (label string, active bool) {
	if !found {
		return "Mute", false
	}
	if device.HostAudioPending && (device.HostAudioMutePending || device.HostAudioDesired.Muted != device.HostMuted) {
		return "Updating…", device.HostMuted
	}
	if device.HostMuted {
		return "Unmute", true
	}
	return "Mute", false
}

func deviceDeafenButton(device DeviceConnection, found bool) (label string, active bool) {
	if !found {
		return "Deafen", false
	}
	if device.HostAudioPending && (device.HostAudioDeafenPending || device.HostAudioDesired.Deafened != device.HostDeafened) {
		return "Updating…", device.HostDeafened
	}
	if device.HostDeafened {
		return "Undeafen", true
	}
	return "Deafen", false
}

// A phone's reported mic state is independent of the host's Mute button.
// A running input alone cannot establish that the cable is receiving sound.
const (
	ModeMicOnly        = "Phone microphone"
	ModeMicOnlyMuted   = ModeMicOnly + " · microphone muted"
	ModeMicOnlyWaiting = ModeMicOnly + " · microphone waiting"
	ModeDuplex         = "Duplex"
	ModeDuplexMuted    = ModeDuplex + " · microphone muted"
	ModeDuplexWaiting  = ModeDuplex + " · microphone waiting"
)

// Duplex uses both statistics lines for playback. Keep the selected phone's
// report separate so a mute change doesn't rebuild the list or move focus.
func duplexMicLabel(device DeviceConnection, now time.Time) string {
	if device.State != "connected" || !freshPhoneTime(device.MetricsAt, now) {
		return ""
	}
	switch device.Mode {
	case ModeDuplexMuted:
		return "Selected phone mic\r\nMuted on phone"
	case ModeDuplexWaiting:
		return "Selected phone mic\r\nWaiting for input"
	}
	return ""
}

func connectionMetricsLabel(device DeviceConnection, now time.Time) string {
	if device.State != "connected" {
		return connectionStateLabel(device.State) + " · Live statistics unavailable."
	}
	if !freshPhoneTime(device.MetricsAt, now) {
		return "Waiting for live phone statistics…"
	}
	number := func(value *float64) string {
		if value == nil || math.IsNaN(*value) || math.IsInf(*value, 0) || *value < 0 {
			return "—"
		}
		return fmt.Sprintf("%.0f ms", *value)
	}
	network := "RTT " + number(device.Metrics.RTTMS) + " · Jitter " + number(device.Metrics.JitterMS) + "\r\n"
	// Mic-only sessions have no desktop playback buffer or output queue.
	switch device.Mode {
	case ModeMicOnlyMuted:
		return network + "Mic only · Muted on phone"
	case ModeMicOnlyWaiting:
		return network + "Mic only · Waiting for input"
	case ModeMicOnly:
		return network + "Mic only · Desktop playback off"
	}
	return network + "Buffer " + number(device.Metrics.PlaybackBufferMS) + " · Queue ~" + number(device.Metrics.OutputQueueMS)
}

// A live edit can also change the phone's saved preference. Use the
// reported effect first: a headset mic can defer a media output change.
func phoneFieldEffect(field phonecontrol.Field) string {
	if field.Effect != "live" {
		return "Saved for the next connection."
	}
	switch field.Key {
	case "live.microphone_muted":
		return "Mute is saved. Unmute lasts for the current connection only."
	case "audio.output":
		return "Switches now and saves your output choice."
	case "live.output_enabled":
		return "Applies to the current connection only."
	}
	return "Applies to the current connection."
}

func phoneFieldValue(field phonecontrol.Field) string {
	switch field.Kind {
	case "bool":
		var value bool
		if json.Unmarshal(field.Value, &value) == nil && value {
			return "On"
		}
		return "Off"
	case "choice":
		var value string
		_ = json.Unmarshal(field.Value, &value)
		for _, choice := range field.Choices {
			if value == choice.Value {
				return choice.Label
			}
		}
		return "Unavailable"
	default:
		return strings.TrimSpace(string(field.Value))
	}
}
