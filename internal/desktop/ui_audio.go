// SPDX-License-Identifier: MPL-2.0
//go:build windows || (darwin && arm64) || (linux && amd64)

package desktop

import (
	"slices"
	"strconv"
	"strings"
)

const refreshCable = "If the host is running, click Stop host. This disconnects all phones. In Audio, click Refresh devices."

const (
	disabledReturn = "Disabled — desktop playback only"
	missingOutput  = "Output unavailable — reconnect it and click Refresh devices or choose another"
	missingReturn  = "Destination unavailable — Refresh devices or choose Disabled for listening"
)

// Both pickers use the same numbers. Order each group by ID so refreshing
// in another order doesn't swap the labels. Adding or removing a device
// with the same name can change the numbers, so never use them for routing.
func audioChoiceLabels(first string, devices []AudioDevice) (string, []AudioDevice) {
	key := func(name string) string { return strings.ToLower(strings.Join(strings.Fields(name), " ")) }
	rows := slices.Clone(devices)
	groups := make(map[string][]int)
	reserved := map[string]bool{
		"": true, key(first): true, key(disabledReturn): true,
		key(missingOutput): true, key(missingReturn): true,
	}
	for i, d := range devices {
		k := key(d.Name)
		groups[k] = append(groups[k], i)
	}
	// Put the number first so it's visible even if a long name is clipped.
	// Skip numbers that would duplicate a real name like "Device 1 — USB".
	number := func(indices []int) {
		slices.SortFunc(indices, func(i, j int) int { return strings.Compare(devices[i].ID, devices[j].ID) })
		n := 0
		for _, i := range indices {
			suffix := ""
			if strings.TrimSpace(devices[i].Name) != "" {
				suffix = " — " + devices[i].Name
			}
			for {
				n++
				label := "Device " + strconv.Itoa(n) + suffix
				if groups[key(label)] == nil {
					rows[i].Name = label
					break
				}
			}
		}
	}
	for name, indices := range groups {
		if len(indices) > 1 || reserved[name] {
			number(indices)
		}
	}
	preview := defaultOutputLabel(first, rows)
	// A device can even be named like the complete default preview.
	if indices := groups[key(preview)]; len(indices) == 1 && preview != first {
		number(indices)
	}
	return preview, rows
}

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
	u.captureIDs = choices(idCapture, r.shown.CaptureDevice, preview, missingOutput)
	u.microphoneIDs = choices(idMicrophone, r.shown.MicrophoneDevice, disabledReturn, missingReturn)
}
