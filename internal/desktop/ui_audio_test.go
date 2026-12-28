// SPDX-License-Identifier: MPL-2.0
//go:build windows || (darwin && arm64) || (linux && amd64)

package desktop

import (
	"slices"
	"strings"
	"testing"
)

func TestAudioInventoryKeepsRoutesAcrossCableChanges(t *testing.T) {
	const first = "Default Windows output"
	speakers := AudioDevice{ID: "speakers", Name: "Speakers"}
	cable := AudioDevice{ID: "cable", Name: "CABLE Input", Default: true}
	r := uiResult{devices: []AudioDevice{speakers, cable}, shown: Defaults()}
	r.shown.MicrophoneDevice = cable.ID
	w := desktopWindow{settings: Defaults()}
	labels := map[int][]string{}
	selected := map[int]int{}
	refresh := func() {
		w.audioInventory(r, first, func(id int, names []string, index int) {
			labels[id], selected[id] = names, index
		})
		if w.captureIDs[selected[idCapture]] != r.shown.CaptureDevice ||
			w.microphoneIDs[selected[idMicrophone]] != r.shown.MicrophoneDevice || !w.settings.Equal(Defaults()) {
			t.Fatal("refresh changed a draft route or saved a selection")
		}
	}
	refresh()
	if !slices.Equal(labels[idCapture], []string{first + " — CABLE Input at last refresh", speakers.Name, cable.Name}) ||
		selected[idCapture] != 0 || selected[idMicrophone] != 2 || ValidateDevices(r.shown, w.devices) == nil {
		t.Fatal("default should identify the same cable that would cause feedback", labels, selected)
	}
	speakers.Default, cable.Default = true, false
	r.devices = []AudioDevice{cable, speakers}
	refresh()
	if labels[idCapture][0] != first+" — Speakers at last refresh" || selected[idMicrophone] != 1 ||
		ValidateDevices(r.shown, w.devices) != nil {
		t.Fatal("default did not follow the new device", labels, selected)
	}

	r.shown.CaptureDevice = speakers.ID
	r.devices = []AudioDevice{{ID: "replacement", Name: cable.Name}}
	refresh()
	if labels[idCapture][0] != first || !strings.Contains(labels[idCapture][2], "Refresh devices") ||
		!strings.Contains(labels[idMicrophone][2], "Disabled") || labels[idMicrophone][0] != "Disabled — desktop playback only" {
		t.Fatal("missing devices need explicit recovery without guessing by name", labels)
	}
	r.devices = []AudioDevice{speakers, cable}
	refresh()
	if selected[idCapture] != 1 || selected[idMicrophone] != 2 ||
		len(labels[idCapture]) != 3 || len(labels[idMicrophone]) != 3 {
		t.Fatal("stale missing entries after devices returned", labels, selected)
	}
}

func TestDefaultOutputLabelBoundsOnlyThePreview(t *testing.T) {
	first := "Default output"
	name := "  CABLE\tInput\n" + strings.Repeat("音", 40)
	r := uiResult{devices: []AudioDevice{{ID: "private-id", Name: name, Default: true}}}
	var w desktopWindow
	w.audioInventory(r, first, func(id int, names []string, index int) {
		if index != 0 || names[1] != name {
			t.Fatal("refresh pinned or shortened the explicit device", names)
		}
		if id == idCapture && names[0] != first+" — CABLE Input "+strings.Repeat("音", 11)+"… at last refresh" {
			t.Fatal("missing, multiline or clipped default preview", names[0])
		}
	})
}
