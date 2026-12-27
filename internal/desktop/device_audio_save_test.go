// SPDX-License-Identifier: MPL-2.0
//go:build windows || (darwin && arm64) || (linux && amd64)

package desktop

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAudioSaveRetryKeepsOnlyConfirmedPhones(t *testing.T) {
	a, b := strings.Repeat("a", 64), strings.Repeat("b", 64)
	s := Defaults()
	s.Port = 9988
	s.SetDeviceAudio(b, DeviceAudioState{Muted: true})
	dir := t.TempDir()
	if err := SaveSettings(dir, s); err != nil {
		t.Fatal(err)
	}
	// Save to a file instead of a directory to simulate a storage failure.
	u := desktopWindow{directory: filepath.Join(dir, "desktop-v1.json"), settings: s}
	state := Snapshot{Phase: "ready", PhonesLoaded: true, Phones: []Phone{{Key: a}, {Key: b}},
		Connections: []DeviceConnection{
			{Key: a, HostDeafened: true},
			{Key: b, HostAudioPending: true, HostAudioDesired: DeviceAudioState{}},
		}}
	u.saveDeviceAudio(state, false)
	if u.audioRetry.IsZero() || !u.settings.DeviceAudio[a].Deafened || !u.settings.DeviceAudio[b].Muted {
		t.Fatalf("wrong state after failed save: %+v, retry %v", u.settings.DeviceAudio, u.audioRetry)
	}
	// Before the retry the first phone is removed and the second is deafened.
	// A retry must never bring back the removed phone's state.
	state.Phones = state.Phones[1:]
	state.Connections[1] = DeviceConnection{Key: b, HostMuted: true, HostDeafened: true}
	u.saveDeviceAudio(state, false)
	u.directory = dir
	u.audioRetry = time.Now().Add(time.Hour)
	u.saveDeviceAudio(state, false)
	if disk, err := LoadSettings(dir); err != nil || !disk.Equal(s) {
		t.Fatalf("render retried before deadline: %+v, %v", disk.DeviceAudio, err)
	}
	state.Phase = "stopping"
	u.syncConfirmedDeviceAudio(state)
	want := s.Clone()
	want.SetDeviceAudio(b, DeviceAudioState{Muted: true, Deafened: true})
	if disk, err := LoadSettings(dir); err != nil || !disk.Equal(want) || !u.audioRetry.IsZero() {
		t.Fatalf("final save: %+v, %v, retry %v", disk, err, u.audioRetry)
	}
}
