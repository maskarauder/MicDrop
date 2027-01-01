package desktop

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/maskarauder/MicDrop/internal/i18n"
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
		return i18n.T("state.connected")
	case "paused":
		return i18n.T("state.paused_reported")
	case "interrupted":
		return i18n.T("state.interrupted_reported")
	case "connecting", "new":
		return i18n.T("state.connecting")
	case "reconnecting", "checking", "disconnected", "failed":
		if state != "disconnected" {
			return i18n.T("state.reconnecting")
		}
	}
	return i18n.T("state.offline")
}

func connectionStateShortLabel(state string) string {
	switch state {
	case "paused":
		return i18n.T("state.paused")
	case "interrupted":
		return i18n.T("state.interrupted")
	default:
		return connectionStateLabel(state)
	}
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
		return i18n.T("phone_settings.unavailable_offline")
	case !device.SettingsSupported:
		return i18n.T("phone_settings.unavailable_older")
	}
	return i18n.T("phone_settings.unavailable_waiting")
}

func deviceRowLabel(device DeviceConnection) string {
	tags := ""
	muteChanging := device.HostAudioPending && device.HostAudioDesired.Muted != device.HostMuted
	deafenChanging := device.HostAudioPending && device.HostAudioDesired.Deafened != device.HostDeafened
	// A second click can request the last confirmed value again while the
	// first click is taking effect. Wait for confirmation before showing it.
	updating := device.HostAudioPending && !muteChanging && !deafenChanging
	switch {
	case muteChanging && device.HostAudioDesired.Muted:
		tags += i18n.T("tags.muting")
	case muteChanging:
		tags += i18n.T("tags.unmuting")
	case device.HostAudioPending && device.HostAudioMutePending:
		updating = true
	case device.HostMuted:
		tags += i18n.T("tags.muted")
	}
	switch {
	case deafenChanging && device.HostAudioDesired.Deafened:
		tags += i18n.T("tags.deafening")
	case deafenChanging:
		tags += i18n.T("tags.undeafening")
	case device.HostAudioPending && device.HostAudioDeafenPending:
		updating = true
	case device.HostDeafened:
		tags += i18n.T("tags.deafened")
	}
	if updating {
		tags += i18n.T("tags.updating")
	}
	maxName := 22
	if tags != "" {
		maxName = 16
	}
	name := []rune(device.Name)
	if len(name) > maxName {
		name = append(name[:maxName-1], '…')
	}
	stateLabel := connectionStateShortLabel(device.State)
	return string(name) + " · " + stateLabel + " · " + device.Key[:min(8, len(device.Key))] + tags
}

// DeviceRowLabel formats a phone row's status and server-side audio tags for
// desktop presentation.
func DeviceRowLabel(device DeviceConnection) string {
	return deviceRowLabel(device)
}

func deviceMuteButton(device DeviceConnection, found bool) (label string, active bool) {
	if !found {
		return i18n.T("header.mute"), false
	}
	if device.HostAudioPending && (device.HostAudioMutePending || device.HostAudioDesired.Muted != device.HostMuted) {
		return i18n.T("header.updating"), device.HostMuted
	}
	if device.HostMuted {
		return i18n.T("header.unmute"), true
	}
	return i18n.T("header.mute"), false
}

func deviceDeafenButton(device DeviceConnection, found bool) (label string, active bool) {
	if !found {
		return i18n.T("header.deafen"), false
	}
	if device.HostAudioPending && (device.HostAudioDeafenPending || device.HostAudioDesired.Deafened != device.HostDeafened) {
		return i18n.T("header.updating"), device.HostDeafened
	}
	if device.HostDeafened {
		return i18n.T("header.undeafen"), true
	}
	return i18n.T("header.deafen"), false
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
		return strings.ReplaceAll(i18n.T("metrics.duplex_mic_muted"), "\n", "\r\n")
	case ModeDuplexWaiting:
		return strings.ReplaceAll(i18n.T("metrics.duplex_mic_waiting"), "\n", "\r\n")
	}
	return ""
}

func connectionMetricsLabel(device DeviceConnection, now time.Time) string {
	if device.State != "connected" {
		return i18n.Tf("metrics.unavailable", "state", connectionStateLabel(device.State))
	}
	if !freshPhoneTime(device.MetricsAt, now) {
		return i18n.T("metrics.waiting")
	}
	number := func(value *float64) string {
		if value == nil || math.IsNaN(*value) || math.IsInf(*value, 0) || *value < 0 {
			return "—"
		}
		return i18n.Tf("metrics.ms", "value", fmt.Sprintf("%.0f", *value))
	}
	network := i18n.Tf("metrics.network", "rtt", number(device.Metrics.RTTMS), "jitter", number(device.Metrics.JitterMS)) + "\r\n"
	// Mic-only sessions have no desktop playback buffer or output queue.
	switch device.Mode {
	case ModeMicOnlyMuted:
		return network + i18n.T("metrics.mic_only_muted")
	case ModeMicOnlyWaiting:
		return network + i18n.T("metrics.mic_only_waiting")
	case ModeMicOnly:
		return network + i18n.T("metrics.mic_only_off")
	}
	return network + i18n.Tf("metrics.playback", "buffer", number(device.Metrics.PlaybackBufferMS), "queue", number(device.Metrics.OutputQueueMS))
}

// A live edit can also change the phone's saved preference. Use the
// reported effect first: a headset mic can defer a media output change.
func phoneFieldEffect(field phonecontrol.Field) string {
	if field.Effect != "live" {
		return i18n.T("phone_settings.effect_next")
	}
	switch field.Key {
	case "live.microphone_muted":
		return i18n.T("phone_settings.effect_mic_mute")
	case "audio.output":
		return i18n.T("phone_settings.effect_output")
	case "live.output_enabled":
		return i18n.T("phone_settings.effect_output_enabled")
	}
	return i18n.T("phone_settings.effect_live")
}

func phoneFieldValue(field phonecontrol.Field) string {
	switch field.Kind {
	case "bool":
		var value bool
		if json.Unmarshal(field.Value, &value) == nil && value {
			return i18n.T("phone_settings.val_on")
		}
		return i18n.T("phone_settings.val_off")
	case "choice":
		var value string
		_ = json.Unmarshal(field.Value, &value)
		for _, choice := range field.Choices {
			if value == choice.Value {
				return phoneChoiceLabel(choice)
			}
		}
		return i18n.T("phone_settings.val_unavailable")
	default:
		return strings.TrimSpace(string(field.Value))
	}
}
