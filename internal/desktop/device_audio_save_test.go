// SPDX-License-Identifier: MPL-2.0
//go:build windows || (darwin && arm64) || (linux && amd64)

package desktop

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDeviceMetricsWithoutSelection(t *testing.T) {
	var u desktopWindow
	hint := func(s Snapshot) string { return u.deviceMetrics(s, DeviceConnection{}, false) }
	stopped := Snapshot{Phase: "stopped"}
	if got := hint(stopped); !strings.Contains(got, "Connection") || !strings.Contains(got, "LAN adapter") || !strings.Contains(got, "Start host") {
		t.Errorf("missing setup path: %q", got)
	}
	u.busy = true
	if got := hint(stopped); got != "" {
		t.Errorf("shown while Start host is disabled: %q", got)
	}
	u.busy = false
	for _, s := range []Snapshot{
		{Phase: "starting"},
		{Phase: "stopping"},
		{Phase: "stopped", Failed: true},
		{Phase: "ready"}, // The list was cleared for restart.
		{Phase: "ready", PhonesLoaded: true, unlistedSession: true},
		{Phase: "ready", PhonesLoaded: true, Message: "LAN listener unavailable"},
	} {
		if got := hint(s); got != "" {
			t.Errorf("unexpected setup hint %q for %+v", got, s)
		}
	}
	s := Snapshot{Phase: "ready", PhonesLoaded: true, Link: "expired", Expires: time.Now().Add(-time.Minute), Pending: Pending{ID: "old"}}
	if got := hint(s); !strings.Contains(got, "Pair a phone") || strings.Contains(got, "Approve") {
		t.Errorf("stale request prompted approval: %q", got)
	}
	s.Connections = []DeviceConnection{{Key: "remaining"}}
	if got := hint(s); !strings.HasPrefix(got, "Select a phone") {
		t.Errorf("lost selection must not prompt pairing: %q", got)
	}
	u.audioRetry = time.Now()
	if got := hint(stopped); !strings.Contains(got, "not saved") {
		t.Errorf("missing audio save warning: %q", got)
	}
}

func TestDeviceAudioReconnectBeforeDispatch(t *testing.T) {
	a, b := strings.Repeat("a", 64), strings.Repeat("b", 64)
	s := Defaults()
	s.SetDeviceAudio(a, DeviceAudioState{Muted: true, Deafened: true})
	s.SetDeviceAudio(b, DeviceAudioState{Muted: true})
	dir := t.TempDir()
	if err := SaveSettings(dir, s); err != nil {
		t.Fatal(err)
	}
	c, emit, commands := testController(t, nil)
	emit(Event{Kind: "phones", Phones: []Phone{{Key: a}, {Key: b}}})
	c.SyncDeviceAudio(a, s.DeviceAudio[a])
	c.SyncDeviceAudio(b, s.DeviceAudio[b])
	u := desktopWindow{controller: c, settings: s.Clone(), directory: dir}
	check := func(want Settings) {
		t.Helper()
		disk, err := LoadSettings(dir)
		if err != nil || !disk.Equal(want) || !u.settings.Equal(want) {
			t.Fatalf("disk=%+v memory=%+v want=%+v err=%v", disk.DeviceAudio, u.settings.DeviceAudio, want.DeviceAudio, err)
		}
	}
	// A reconnect arrives between reading the offline row and dispatching
	// Unmute. The host must confirm it before a restart can inherit it.
	state := c.Snapshot()
	row, ok := deviceByKey(state, a)
	if !ok || row.Session != 0 || !row.HostMuted {
		t.Fatal("expected the saved offline mute")
	}
	emit(Event{Kind: "session_begin", Session: 1, PhoneKey: a})
	want := DeviceAudioState{Deafened: true}
	if err := u.changeDeviceAudio(state.Phase, row, true, false); err != nil {
		t.Fatal(err)
	}
	pending, _ := deviceByKey(c.Snapshot(), a)
	if !pending.HostAudioPending || !pending.HostMuted || pending.HostAudioDesired != want {
		t.Fatalf("expected pending Unmute, got %+v", pending)
	}
	u.saveDeviceAudio(c.Snapshot(), false)
	check(s)
	// An unrelated offline toggle must save immediately while A waits.
	other, _ := deviceByKey(c.Snapshot(), b)
	if err := u.changeDeviceAudio(state.Phase, other, false, true); err != nil {
		t.Fatal(err)
	}
	u.saveDeviceAudio(c.Snapshot(), false)
	s.SetDeviceAudio(b, DeviceAudioState{Muted: true, Deafened: true})
	check(s)
	cmd := <-commands
	if cmd.Value != a || cmd.RequestID == 0 || cmd.Audio == nil || *cmd.Audio != want {
		t.Fatalf("wrong request: %+v", cmd)
	}
	emit(Event{Kind: "device_audio", PhoneKey: a, RequestID: cmd.RequestID, Audio: cmd.Audio})
	u.saveDeviceAudio(c.Snapshot(), false)
	s.SetDeviceAudio(a, want)
	check(s)
}

func TestOfflineAudioQueueRejectionLeavesSettingsUntouched(t *testing.T) {
	key := strings.Repeat("a", 64)
	c, emit, commands := testController(t, nil)
	emit(Event{Kind: "phones", Phones: []Phone{{Key: key}}})
	for range cap(commands) {
		if err := c.Command(Command{Action: "pair"}); err != nil {
			t.Fatal(err)
		}
	}
	u := desktopWindow{controller: c, settings: Defaults(), directory: t.TempDir()}
	state := c.Snapshot()
	if err := u.changeDeviceAudio(state.Phase, state.Connections[0], true, false); err == nil {
		t.Fatal("full command queue accepted an offline toggle")
	}
	if _, err := os.Stat(filepath.Join(u.directory, "desktop-v1.json")); !errors.Is(err, os.ErrNotExist) ||
		len(u.settings.DeviceAudio) != 0 || c.Snapshot().Connections[0].HostMuted {
		t.Fatalf("rejected command touched settings or changed the phone: %v", err)
	}
}

func TestOfflineAudioSaveFailureWhileRunningAndStopped(t *testing.T) {
	key := strings.Repeat("c", 64)
	c, emit, _ := testController(t, nil)
	emit(Event{Kind: "phones", Phones: []Phone{{Key: key}}})
	dir := t.TempDir()
	if err := SaveSettings(dir, Defaults()); err != nil {
		t.Fatal(err)
	}
	// Use a file in place of the settings directory to force write failures.
	u := desktopWindow{controller: c, settings: Defaults(), directory: filepath.Join(dir, "desktop-v1.json")}
	state := c.Snapshot()
	if err := u.changeDeviceAudio(state.Phase, state.Connections[0], true, false); err != nil {
		t.Fatal(err)
	}
	u.saveDeviceAudio(c.Snapshot(), false)
	if u.audioRetry.IsZero() || !u.settings.DeviceAudio[key].Muted || !c.Snapshot().Connections[0].HostMuted {
		t.Fatal("offline mute lost before storage recovered")
	}
	u.directory = dir
	u.syncConfirmedDeviceAudio(c.Snapshot())
	if saved, err := LoadSettings(dir); err != nil || !saved.DeviceAudio[key].Muted || !u.audioRetry.IsZero() {
		t.Fatalf("retry did not save the offline mute: %v", err)
	}
	<-c.Stop()
	state = c.Snapshot()
	u.directory = filepath.Join(dir, "desktop-v1.json")
	if err := u.changeDeviceAudio(state.Phase, state.Connections[0], true, false); err == nil ||
		!u.settings.DeviceAudio[key].Muted || !c.Snapshot().Connections[0].HostMuted {
		t.Fatal("failed stopped-host save changed the mute")
	}
}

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

func TestPhoneRemovalWaitsForSavedApprovals(t *testing.T) {
	for _, outcome := range []string{"failed", "stopped", "removed", "retry"} {
		t.Run(outcome, func(t *testing.T) {
			a, b := strings.Repeat("a", 64), strings.Repeat("b", 64)
			c, emit, commands := testController(t, nil)
			emit(Event{Kind: "phones", Phones: []Phone{{Key: a}, {Key: b}}})
			c.SyncDeviceAudio(a, DeviceAudioState{Muted: true, Deafened: true})
			c.SyncDeviceAudio(b, DeviceAudioState{Muted: true})
			dir := t.TempDir()
			u := desktopWindow{controller: c, directory: dir, settings: Defaults()}
			u.syncConfirmedDeviceAudio(c.Snapshot())
			want := Defaults()
			want.SetDeviceAudio(a, DeviceAudioState{Muted: true, Deafened: true})
			want.SetDeviceAudio(b, DeviceAudioState{Muted: true})
			check := func() {
				t.Helper()
				saved, err := LoadSettings(dir)
				if err != nil || !saved.Equal(want) || !u.settings.Equal(want) {
					t.Fatalf("disk=%+v memory=%+v want=%+v err=%v", saved.DeviceAudio, u.settings.DeviceAudio, want.DeviceAudio, err)
				}
			}
			check()
			if err := u.queuePhoneRemoval(a); err != nil {
				t.Fatal(err)
			}
			// A crash here must not undo a mute for a still-approved phone.
			check()
			if cmd := <-commands; cmd.Action != "revoke" || cmd.Value != a {
				t.Fatalf("wrong removal request: %+v", cmd)
			}
			switch outcome {
			case "failed":
				emit(Event{Kind: "pairing_failed"})
				<-c.Stop()
			case "stopped":
				<-c.Stop()
			case "removed", "retry":
				emit(Event{Kind: "pairing_closed"})
				u.saveDeviceAudio(c.Snapshot(), false)
				check()
				emit(Event{Kind: "phones", Phones: []Phone{{Key: b}}})
				want.SetDeviceAudio(a, DeviceAudioState{})
				if outcome == "retry" {
					u.directory = filepath.Join(dir, "desktop-v1.json")
					u.saveDeviceAudio(c.Snapshot(), false)
					if u.audioRetry.IsZero() || !u.settings.Equal(want) {
						t.Fatal("failed cleanup did not retain the new list for retry")
					}
					u.directory = dir
				}
			}
			u.syncConfirmedDeviceAudio(c.Snapshot())
			check()
		})
	}
}
