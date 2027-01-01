// SPDX-License-Identifier: MPL-2.0

package desktop

import (
	"strings"

	"github.com/maskarauder/MicDrop/internal/i18n"
	"github.com/maskarauder/MicDrop/internal/phonecontrol"
)

// phoneGroupWire preserves the canonical English wire group names required by
// internal/phonecontrol/validation.go while the UI displays localized labels.
var phoneGroupWire = [...]string{"Live", "Audio", "Advanced"}

func phoneGroupLabels() []string {
	return []string{
		i18n.T("phone_settings.group_live"),
		i18n.T("phone_settings.group_audio"),
		i18n.T("phone_settings.group_advanced"),
	}
}

var phoneFieldKeys = map[string]string{
	"audio.fast_recovery":          "phone_settings.field.audio.fast_recovery",
	"audio.adaptive_jitter_hold":   "phone_settings.field.audio.adaptive_jitter_hold",
	"audio.echo_cancellation":      "phone_settings.field.audio.echo_cancellation",
	"audio.noise_reduction":        "phone_settings.field.audio.noise_reduction",
	"audio.keep_microphone_active": "phone_settings.field.audio.keep_microphone_active",
	"audio.le_stereo":              "phone_settings.field.audio.le_stereo",
	"audio.input":                  "phone_settings.field.audio.input",
	"audio.output":                 "phone_settings.field.audio.output",
	"advanced.initial_order":       "phone_settings.field.advanced.initial_order",
	"advanced.recovery_order":      "phone_settings.field.advanced.recovery_order",
	"advanced.max_restarts":        "phone_settings.field.advanced.max_restarts",
	"advanced.recovery":            "phone_settings.field.advanced.recovery",
	"advanced.setup":               "phone_settings.field.advanced.setup",
	"advanced.busy_host":           "phone_settings.field.advanced.busy_host",
	"advanced.restart_delay":       "phone_settings.field.advanced.restart_delay",
	"advanced.restart_interval":    "phone_settings.field.advanced.restart_interval",
	"advanced.lan_probe":           "phone_settings.field.advanced.lan_probe",
	"advanced.lan_status":          "phone_settings.field.advanced.lan_status",
	"advanced.lan_request":         "phone_settings.field.advanced.lan_request",
	"advanced.remote_request":      "phone_settings.field.advanced.remote_request",
	"advanced.ice_service":         "phone_settings.field.advanced.ice_service",
	"advanced.lan_stop":            "phone_settings.field.advanced.lan_stop",
	"advanced.remote_stop":         "phone_settings.field.advanced.remote_stop",
	"advanced.initial_offer":       "phone_settings.field.advanced.initial_offer",
	"advanced.cancel_offer":        "phone_settings.field.advanced.cancel_offer",
	"advanced.initial_ice":         "phone_settings.field.advanced.initial_ice",
	"advanced.initial_sdp":         "phone_settings.field.advanced.initial_sdp",
	"advanced.recovery_ice":        "phone_settings.field.advanced.recovery_ice",
	"advanced.recovery_offer":      "phone_settings.field.advanced.recovery_offer",
	"advanced.recovery_answer":     "phone_settings.field.advanced.recovery_answer",
	"advanced.bluetooth_recovery":  "phone_settings.field.advanced.bluetooth_recovery",
	"live.output_enabled":          "phone_settings.field.live.output_enabled",
	"live.microphone_muted":        "phone_settings.field.live.microphone_muted",
}

func phoneFieldLabel(field phonecontrol.Field) string {
	if i18n.Locale() == "en" {
		return field.Label
	}
	if field.Key == "live.volume" {
		if strings.Contains(strings.ToLower(field.Label), "voice") {
			return i18n.T("phone_settings.field.live.volume.voice")
		}
		return i18n.T("phone_settings.field.live.volume.media")
	}
	if key, ok := phoneFieldKeys[field.Key]; ok {
		return i18n.T(key)
	}
	return field.Label
}

func phoneChoiceLabel(choice phonecontrol.Choice) string {
	if i18n.Locale() == "en" {
		return choice.Label
	}
	switch choice.Value {
	case "LAN_FIRST":
		return i18n.T("phone_settings.choice.lan_first")
	case "RENDEZVOUS_FIRST":
		return i18n.T("phone_settings.choice.rendezvous_first")
	}
	for _, suffix := range []struct{ raw, key string }{
		{" (saved; unavailable)", "phone_settings.choice_suffix.saved_unavailable"},
		{" (saved)", "phone_settings.choice_suffix.saved"},
		{" (in use)", "phone_settings.choice_suffix.in_use"},
		{" (after headset mic)", "phone_settings.choice_suffix.after_headset"},
	} {
		if base, ok := strings.CutSuffix(choice.Label, suffix.raw); ok {
			return base + i18n.T(suffix.key)
		}
	}
	return choice.Label
}

var phoneAckKeys = map[string]string{
	"Settings update limit reached. On the phone, tap Stop, then Reconnect. Use Connect for a new link.":         "phone_settings.ack.limit",
	"Settings update limit reached. Stop and Connect to make more changes.":                                      "phone_settings.ack.limit",
	"Unsupported settings command.":                                                                              "phone_settings.ack.unsupported",
	"Enable ‘Allow computer to change phone settings’ on the phone first.":                                       "phone_settings.ack.disabled",
	"Phone settings changed. Reload and try again.":                                                              "phone_settings.ack.stale",
	"Invalid settings changes.":                                                                                  "phone_settings.ack.invalid_changes",
	"A setting is unavailable or its value is invalid.":                                                          "phone_settings.ack.invalid_value",
	"Saved. On the phone, tap Stop, then Reconnect to apply pending settings. Use Connect for a new link.":       "phone_settings.ack.saved",
	"Saved. Next-connection settings apply after Stop and Connect.":                                              "phone_settings.ack.saved",
	"Live settings requested.":                                                                                   "phone_settings.ack.live",
	"Some settings could not be applied. Reload the phone settings.":                                             "phone_settings.ack.failed",
	"‘Allow computer to change phone settings’ was disabled on the phone. Reload before trying again.":           "phone_settings.ack.opt_out",
	"The phone did not confirm the update. Reload its settings before trying again.":                             "phone_settings.ack.timeout",
	"Waiting for the phone to confirm the settings update…":                                                      "phone_settings.ack.waiting_update",
}

func phoneAckMessage(message string) string {
	if i18n.Locale() == "en" || message == "" {
		return message
	}
	if key, ok := phoneAckKeys[message]; ok {
		return i18n.T(key)
	}
	return message
}
