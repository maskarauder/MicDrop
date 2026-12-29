// SPDX-License-Identifier: MPL-2.0
//go:build windows || (darwin && arm64) || (linux && amd64)

package desktop

import (
	"errors"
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
	if labels[idCapture][0] != first+" — unavailable at last refresh" || !strings.Contains(labels[idCapture][2], "Refresh devices") ||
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

func TestAudioInventoryShowsMissingDefaultUntilItReturns(t *testing.T) {
	const first = "Default Windows output"
	const unavailable = first + " — unavailable at last refresh"
	r := uiResult{shown: Defaults()}
	var u desktopWindow
	refresh := func(want string) {
		t.Helper()
		microphone := -1
		u.audioInventory(r, first, func(id int, labels []string, selected int) {
			t.Helper()
			if id == idCapture && (selected != 0 || labels[0] != want) {
				t.Fatalf("default picker row %q, selected %d, want %q at 0", labels[0], selected, want)
			}
			if id == idMicrophone {
				microphone = selected
			}
		})
		if u.captureIDs[0] != "" || u.microphoneIDs[microphone] != r.shown.MicrophoneDevice || !slices.Equal(u.devices, r.devices) {
			t.Fatal("preview changed routing")
		}
	}
	r.devices = []AudioDevice{}
	refresh(unavailable)
	if err := ValidateDevices(r.shown, u.devices); err != nil {
		t.Fatal("host should still accept a dynamic default", err)
	}
	if _, err := ResolveSessionCapture(r.shown, u.devices, true, false); err == nil {
		t.Fatal("playback needs an output")
	}
	r.devices, r.err = nil, errors.New("audio enumeration failed")
	refresh(first)
	r.devices, r.err = []AudioDevice{{ID: "cable", Name: "Cable"}}, errors.New("network enumeration failed")
	r.shown.MicrophoneDevice = "cable"
	refresh(unavailable)
	if _, err := ResolveSessionCapture(r.shown, u.devices, false, true); err != nil {
		t.Fatal("microphone alone should still work", err)
	}
	r.devices, r.err = append(r.devices, AudioDevice{ID: "usb", Name: "USB", Default: true}), nil
	refresh(first + " — USB at last refresh")
	if id, err := ResolveSessionCapture(r.shown, u.devices, true, true); err != nil || id != "usb" {
		t.Fatal("did not follow the restored output", id, err)
	}
	r.devices[1].Name = "Unavailable"
	refresh(first + " — Device 1 — Unavailable at last refresh")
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

func TestDuplicateAudioNamesFollowIDsAcrossRefresh(t *testing.T) {
	const first = "Default Windows output"
	a := AudioDevice{ID: "private-a", Name: "Headset", Default: true}
	b := AudioDevice{ID: "private-b", Name: "Headset"}
	taken := AudioDevice{ID: "private-c", Name: "Device 1 — Headset"}
	numbered := AudioDevice{ID: "private-d", Name: "Headset (2)"}
	r := uiResult{devices: []AudioDevice{b, a, taken, numbered}, shown: Defaults()}
	r.shown.MicrophoneDevice = b.ID
	var w desktopWindow
	check := func(preview string, want ...string) {
		t.Helper()
		w.audioInventory(r, first, func(id int, labels []string, index int) {
			t.Helper()
			if !slices.Equal(labels[1:], want) {
				t.Fatalf("control %d: device labels %q, want %q", id, labels[1:], want)
			}
			if id == idCapture && (labels[0] != first+" — "+preview+" at last refresh" || index != 0) {
				t.Fatal("default preview changed or pinned the route", labels, index)
			}
			if id == idMicrophone && (index == 0 || r.devices[index-1].ID != b.ID) {
				t.Fatal("lost explicit microphone destination", labels, index)
			}
		})
		for i, d := range r.devices {
			if w.captureIDs[i+1] != d.ID || w.microphoneIDs[i+1] != d.ID {
				t.Fatal("display order no longer matches device IDs")
			}
		}
	}
	const two, three = "Device 2 — Headset", "Device 3 — Headset"
	check(two, three, two, taken.Name, numbered.Name)
	if !slices.Equal(w.devices, []AudioDevice{b, a, taken, numbered}) {
		t.Fatal("display labels changed the device inventory")
	}
	a.Default, b.Default = false, true
	r.devices = []AudioDevice{a, numbered, b, taken}
	check(three, two, numbered.Name, three, taken.Name)
	r.devices = []AudioDevice{b}
	check(b.Name, b.Name)
	r.devices = []AudioDevice{b, a}
	check(two, two, "Device 1 — Headset")
	r.devices = []AudioDevice{b, {ID: "private-0", Name: "headset"}, a}
	check(three, three, "Device 1 — headset", two)
}

func TestAudioLabelsKeepLongTwinsAndBuiltInChoicesDistinct(t *testing.T) {
	const first = "Default output"
	long := strings.Repeat("音", 40)
	preview := first + " — Device 1 — " + strings.Repeat("音", 12) + "… at last refresh"
	r := uiResult{devices: []AudioDevice{
		{ID: "a", Name: long, Default: true}, {ID: "b", Name: long},
		{ID: "c", Name: "Disabled — desktop playback only"}, {ID: "d", Name: preview},
		{ID: "e", Name: "Destination unavailable — Refresh devices or choose Disabled for listening"},
		{ID: "f", Name: " "}, {ID: "g", Name: "Device 1"},
	}}
	r.shown.MicrophoneDevice = "gone"
	var w desktopWindow
	w.audioInventory(r, first, func(id int, labels []string, index int) {
		if labels[1] != "Device 1 — "+long || labels[2] != "Device 2 — "+long {
			t.Fatal("duplicate label must keep the full name and a visible leading number", labels)
		}
		if id == idCapture && labels[0] != preview {
			t.Fatalf("default label %q, want %q", labels[0], preview)
		}
		if id == idMicrophone && index != len(labels)-1 {
			t.Fatal("lost missing microphone destination", labels, index)
		}
		seen := map[string]bool{}
		for _, label := range labels {
			if strings.TrimSpace(label) == "" || seen[label] {
				t.Fatalf("control %d has ambiguous label %q", id, label)
			}
			seen[label] = true
		}
	})
}

func TestAudioPreviewDistinguishesSimilarDevicesWhenDefaultChanges(t *testing.T) {
	const first = "Default Windows output"
	const stem = "Speakers (Realtek(R) Audio"
	devices := []AudioDevice{
		{ID: "a", Name: stem + ")"},
		{ID: "b", Name: stem + " 2)"},
		{ID: "c", Name: "CABLE Input (VB-Audio Virtual Cable A)"},
		{ID: "d", Name: "CABLE Input (VB-Audio Virtual Cable B)"},
		// Numbering the long names above must not create another ambiguous preview.
		{ID: "e", Name: "Device 1 — " + stem + " 3)"},
		{ID: "f", Name: stem + " 2)"},
		{ID: "g", Name: strings.Repeat("🎧", 23) + " 左"},
		{ID: "h", Name: strings.Repeat("🎧", 23) + " 右"},
		{ID: "i", Name: "Speakers (Realtek Digital)"},
		{ID: "j", Name: "Speakers (Realtek Digital)"},
	}
	shown := Defaults()
	shown.MicrophoneDevice = "b"
	labels := map[string]string{}
	previous := map[string]string{}
	for i := range devices {
		devices[i].Default = true
		if err := ValidateDevices(shown, devices); (err != nil) != (devices[i].ID == "b") {
			t.Fatal("unexpected feedback check", err)
		}
		var u desktopWindow
		u.audioInventory(uiResult{devices: devices, shown: shown}, first, func(id int, rows []string, index int) {
			for j, d := range devices {
				label := rows[j+1]
				if !strings.HasSuffix(label, d.Name) || (labels[d.ID] != "" && labels[d.ID] != label) {
					t.Fatalf("full label changed in control %d: %q, previous %q", id, label, labels[d.ID])
				}
				labels[d.ID] = label
			}
			if id == idMicrophone && (index == 0 || devices[index-1].ID != shown.MicrophoneDevice) {
				t.Fatal("the default changed the explicit return destination")
			}
			if id == idCapture {
				number, _, ok := strings.Cut(rows[i+1], " — ")
				if index != 0 || !ok || !strings.HasPrefix(rows[0], first+" — "+number+" — ") {
					t.Errorf("default preview %q must identify %q", rows[0], rows[i+1])
				}
				if other := previous[rows[0]]; other != "" {
					t.Errorf("default preview %q identifies both %q and %q", rows[0], other, devices[i].Name)
				}
				previous[rows[0]] = devices[i].Name
			}
		})
		devices[i].Default = false
	}
}
