// SPDX-License-Identifier: MPL-2.0
//go:build windows || (darwin && arm64) || (linux && amd64)

package desktop

import "strings"

const refreshCable = "If the host is running, click Stop host. This disconnects all phones. In Audio, click Refresh devices."

// Show what the default meant at refresh, not a promise about the next
// connection. The empty ID still follows the system default. Keep the full
// names on the individual device rows, including the one that was default.
func defaultOutputLabel(first string, devices []AudioDevice) string {
	for _, device := range devices {
		if device.Default {
			name := strings.Join(strings.Fields(device.Name), " ")
			if name == "" {
				break
			}
			// Leave room for the snapshot qualifier in the narrow layout.
			const limit = 23
			if runes := []rune(name); len(runes) > limit {
				name = strings.TrimSpace(string(runes[:limit])) + "…"
			}
			return first + " — " + name + " at last refresh"
		}
	}
	return first
}

// Refresh keeps each choice by ID, even if it is an unsaved edit or the
// device is missing. Never route microphone audio to a replacement by name.
func (u *desktopWindow) audioInventory(r uiResult, first string, setItems func(int, []string, int)) {
	u.devices = r.devices
	choices := func(id int, selected, firstLabel, missing string) []string {
		ids := []string{""}
		labels := []string{firstLabel}
		selection := 0
		for _, device := range r.devices {
			ids = append(ids, device.ID)
			labels = append(labels, device.Name)
			if device.ID == selected {
				selection = len(ids) - 1
			}
		}
		if selection == 0 && selected != "" {
			ids = append(ids, selected)
			labels = append(labels, missing)
			selection = len(ids) - 1
		}
		setItems(id, labels, selection)
		return ids
	}
	u.captureIDs = choices(idCapture, r.shown.CaptureDevice, defaultOutputLabel(first, r.devices),
		"Output unavailable — reconnect it and click Refresh devices or choose another")
	u.microphoneIDs = choices(idMicrophone, r.shown.MicrophoneDevice, "Disabled — desktop playback only",
		"Destination unavailable — Refresh devices or choose Disabled for listening")
}
