// SPDX-License-Identifier: MPL-2.0
//go:build windows || (darwin && arm64) || (linux && amd64)

package desktop

import (
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/maskarauder/MicDrop/internal/i18n"
)

const refreshCable = "If the host is running, click Stop host. This disconnects all phones. In Audio, click Refresh devices."

const (
	disabledReturn = "Disabled — desktop playback only"
	missingOutput  = "Output unavailable — reconnect it and click Refresh devices or choose another"
	missingReturn  = "Destination unavailable — Refresh devices or choose Disabled for listening"
	noDefault      = "unavailable"
)

func refreshCableText() string   { return i18n.T("audio.refresh_cable") }
func disabledReturnText() string { return i18n.T("audio.disabled_return") }
func missingOutputText() string  { return i18n.T("audio.missing_output") }
func missingReturnText() string  { return i18n.T("audio.missing_return") }
func noDefaultText() string      { return i18n.T("audio.no_default") }

// Use exactly the text available in the default preview when checking for
// ambiguous names. Keep full device names in both pickers.
func audioPreviewName(name string) string {
	name = strings.Join(strings.Fields(name), " ")
	const limit = 23
	if runes := []rune(name); len(runes) > limit {
		return strings.TrimSpace(string(runes[:limit])) + "…"
	}
	return name
}

// Both pickers use the same numbers. Order each group by ID so refreshing
// in another order doesn't swap the labels. Adding or removing a device
// with a similar name can change the numbers, so never use them for routing.
func audioChoiceLabels(first string, devices []AudioDevice) (string, []AudioDevice) {
	key := func(name string) string { return strings.ToLower(audioPreviewName(name)) }
	rows := slices.Clone(devices)
	groups := make(map[string][]int)
	// A real device can even be named like a complete default preview.
	// Reserve its beginning regardless of which device is default today.
	defaultPrefix := key(first + " — ")
	reserved := map[string]bool{
		"": true, key(first): true, key(disabledReturnText()): true, key(noDefaultText()): true,
		key(missingOutputText()): true, key(missingReturnText()): true,
	}
	for i, d := range devices {
		k := key(d.Name)
		groups[k] = append(groups[k], i)
	}
	// Numbering hides more of a long name. Process groups in a stable order
	// and reserve each new preview so even different groups stay distinct.
	for _, name := range slices.Sorted(maps.Keys(groups)) {
		indices := groups[name]
		if len(indices) == 1 && !reserved[name] && !strings.HasPrefix(name, defaultPrefix) {
			continue
		}
		slices.SortFunc(indices, func(i, j int) int { return strings.Compare(devices[i].ID, devices[j].ID) })
		n := 0
		for _, i := range indices {
			suffix := ""
			if strings.TrimSpace(devices[i].Name) != "" {
				suffix = " — " + devices[i].Name
			}
			for {
				n++
				label := i18n.Tf("audio.device_numbered", "number", strconv.Itoa(n)) + suffix
				short := key(label)
				if groups[short] == nil && !reserved[short] {
					rows[i].Name = label
					reserved[short] = true
					break
				}
			}
		}
	}
	return defaultOutputLabel(first, rows), rows
}

// Show what the default meant at refresh, not a promise about the next
// connection. The empty ID still follows the system default. Keep the full
// names on the individual device rows, including the one that was default.
func defaultOutputLabel(first string, devices []AudioDevice) string {
	// desktopAudioDevices returns a non-nil list even for zero outputs.
	// A nil list means unknown. A separate network error can accompany
	// a successful audio refresh, so uiResult.err alone cannot tell us.
	if devices == nil {
		return first
	}
	for _, device := range devices {
		if device.Default {
			name := audioPreviewName(device.Name)
			if name == "" {
				return first
			}
			return i18n.Tf("audio.default_at_refresh", "first", first, "name", name)
		}
	}
	return i18n.Tf("audio.default_at_refresh", "first", first, "name", noDefaultText())
}

// Refresh keeps each choice by ID, even if it is an unsaved edit or the
// device is missing. Never route microphone audio to a replacement by name.
func (u *desktopWindow) audioInventory(r uiResult, first string, setItems func(int, []string, int)) {
	u.devices = r.devices
	preview, rows := audioChoiceLabels(first, r.devices)
	choices := func(id int, selected, firstLabel, missing string) []string {
		ids := []string{""}
		labels := []string{firstLabel}
		selection := 0
		for i, device := range r.devices {
			ids = append(ids, device.ID)
			labels = append(labels, rows[i].Name)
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
	u.captureIDs = choices(idCapture, r.shown.CaptureDevice, preview, missingOutputText())
	u.microphoneIDs = choices(idMicrophone, r.shown.MicrophoneDevice, disabledReturnText(), missingReturnText())
}
