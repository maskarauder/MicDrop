// SPDX-License-Identifier: MPL-2.0
//go:build (linux && amd64) || (darwin && arm64)

package desktop

import (
	"strings"
	"testing"
)

func TestSyncConfirmedDeviceAudioPersistsOnStopExitAndCrash(t *testing.T) {
	phoneKey := strings.Repeat("d4", 32)
	dir := t.TempDir()
	u := &desktopWindow{
		settings:  Defaults(),
		directory: dir,
	}

	// Never persist while starting or while host confirmation is still pending.
	u.syncConfirmedDeviceAudio(Snapshot{
		Phase:        "starting",
		PhonesLoaded: true,
		Phones:       []Phone{{Key: phoneKey, Name: "Phone"}},
		Connections:  []DeviceConnection{{Key: phoneKey, HostMuted: true}},
	})
	u.syncConfirmedDeviceAudio(Snapshot{
		Phase:        "ready",
		PhonesLoaded: true,
		Phones:       []Phone{{Key: phoneKey, Name: "Phone"}},
		Connections:  []DeviceConnection{{Key: phoneKey, HostMuted: true, HostAudioPending: true}},
	})
	if got := u.settings.DeviceAudio[phoneKey]; got != (DeviceAudioState{}) {
		t.Fatalf("starting/pending state persisted unexpectedly: %+v", got)
	}

	// Persist confirmed state even when Stop/Quit already transitioned out of "ready"
	// or set u.closing = true before the 250 ms tick ran.
	for _, tc := range []struct {
		name    string
		phase   string
		closing bool
		want    DeviceAudioState
	}{
		{name: "stopping", phase: "stopping", closing: false, want: DeviceAudioState{Muted: true}},
		{name: "stopped_after_crash", phase: "stopped", closing: false, want: DeviceAudioState{Deafened: true}},
		{name: "closing_on_quit", phase: "stopping", closing: true, want: DeviceAudioState{Muted: true, Deafened: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			u.closing = tc.closing
			u.syncConfirmedDeviceAudio(Snapshot{
				Phase:        tc.phase,
				PhonesLoaded: true,
				Phones:       []Phone{{Key: phoneKey, Name: "Phone"}},
				Connections: []DeviceConnection{{
					Key:          phoneKey,
					HostMuted:    tc.want.Muted,
					HostDeafened: tc.want.Deafened,
				}},
			})
			saved, err := LoadSettings(dir)
			if err != nil {
				t.Fatal(err)
			}
			if saved.DeviceAudio[phoneKey] != tc.want || u.settings.DeviceAudio[phoneKey] != tc.want {
				t.Fatalf("disk=%+v mem=%+v, want %+v", saved.DeviceAudio[phoneKey], u.settings.DeviceAudio[phoneKey], tc.want)
			}
		})
	}
}
