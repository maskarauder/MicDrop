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

func TestDeviceAudioToggleAfterFailedChange(t *testing.T) {
	// A reply can arrive after the window reads its row but before the
	// next button press reaches Command. A different button must never
	// resubmit the failed change, even as the phone disconnects.
	for _, tc := range []struct {
		name      string
		initial   DeviceAudioState
		offline   bool
		toggleMic bool
	}{
		{"deafen_after_failed_unmute", DeviceAudioState{Muted: true}, false, false},
		{"mute_after_failed_undeafen", DeviceAudioState{Deafened: true}, false, true},
		{"deafen_after_disconnect", DeviceAudioState{Muted: true}, true, false},
		{"mute_after_disconnect", DeviceAudioState{Deafened: true}, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			key := strings.Repeat("a", 64)
			c, emit, commands := testController(t, nil)
			emit(Event{Kind: "phones", Phones: []Phone{{Key: key}}})
			c.SyncDeviceAudio(key, tc.initial)
			emit(Event{Kind: "session_begin", Session: 1, PhoneKey: key})
			emit(Event{Kind: "session_status", Session: 1, State: "connected"})
			u := desktopWindow{controller: c, settings: Defaults(), directory: t.TempDir()}
			u.syncConfirmedDeviceAudio(c.Snapshot())
			if err := c.Command(Command{Action: "device_audio", Value: key, Audio: &DeviceAudioState{}}); err != nil {
				t.Fatal(err)
			}
			first := <-commands
			state := c.Snapshot()
			row := state.Connections[0]
			if !row.HostAudioPending || row.HostAudioDesired != (DeviceAudioState{}) {
				t.Fatal("expected an unconfirmed request to clear the saved control")
			}
			emit(Event{Kind: "device_audio", PhoneKey: key, RequestID: first.RequestID, Audio: &tc.initial, Message: "Update failed."})
			if tc.offline {
				emit(Event{Kind: "session_end", Session: 1, Message: "audio_session_lost"})
			}
			if err := u.changeDeviceAudio(state.Phase, row, tc.toggleMic, !tc.toggleMic); err != nil {
				t.Fatal(err)
			}
			second := <-commands
			want := DeviceAudioState{Muted: true, Deafened: true}
			if second.Audio == nil || *second.Audio != want || second.RequestID <= first.RequestID {
				t.Fatalf("second button retried the failed change: got %+v, want %+v", second.Audio, want)
			}
			u.syncConfirmedDeviceAudio(c.Snapshot())
			if !tc.offline {
				if got := u.settings.DeviceAudio[key]; got != tc.initial {
					t.Fatalf("saved the second change before confirmation: %+v", got)
				}
				emit(Event{Kind: "device_audio", PhoneKey: key, RequestID: second.RequestID, Audio: second.Audio})
				u.syncConfirmedDeviceAudio(c.Snapshot())
			}
			if saved, err := LoadSettings(u.directory); err != nil || saved.DeviceAudio[key] != want {
				t.Fatalf("saved controls = %+v, want %+v, err=%v", saved.DeviceAudio[key], want, err)
			}
		})
	}
}

func TestDeviceAudioOfflineConfirmationOnConnect(t *testing.T) {
	key := strings.Repeat("a", 64)
	c, emit, commands := testController(t, nil)
	emit(Event{Kind: "phones", Phones: []Phone{{Key: key}}})
	u := desktopWindow{controller: c, settings: Defaults()}
	click := func(mute bool) Command {
		t.Helper()
		if err := u.changeDeviceAudio("ready", c.Snapshot().Connections[0], mute, !mute); err != nil {
			t.Fatal(err)
		}
		return <-commands
	}
	mute := click(true)
	checkMute := func(waiting bool) {
		t.Helper()
		s := c.Snapshot()
		row := s.Connections[0]
		label, _ := deviceMuteButton(row, true)
		want := "Unmute"
		if waiting {
			want = "Updating…"
		}
		if label != want || row.HostAudioPending != waiting || row.HostAudioMutePending != waiting ||
			row.HostAudioDeafenPending || row.audioTarget() != *mute.Audio || u.confirmedDeviceAudio(s)[key] != *mute.Audio {
			t.Fatalf("mute button %q, want %q with saved preference: %+v", label, want, row)
		}
	}
	checkMute(false)
	emit(Event{Kind: "session_begin", Session: 1, PhoneKey: key})
	checkMute(true)
	emit(Event{Kind: "session_status", Session: 1, State: "connected"})
	emit(Event{Kind: "session_status", Session: 1, State: "disconnected"})
	checkMute(true) // A transport interruption still has a live session.
	emit(Event{Kind: "session_status", Session: 1, State: "connected"})
	deafen := click(false)
	if deafen.AudioOnly != DeafenOnly || !deafen.Audio.Muted || !deafen.Audio.Deafened {
		t.Fatalf("second control lost the first click: %+v", deafen)
	}
	// Only the offline preference survives a second connection before
	// either reply. The unconfirmed live Deafen stays out of saved state.
	emit(Event{Kind: "session_end", Session: 1, Message: "receiver_stop"})
	checkMute(false)
	emit(Event{Kind: "session_begin", Session: 2, PhoneKey: key})
	checkMute(true)
	emit(Event{Kind: "device_audio", PhoneKey: key, RequestID: mute.RequestID, Audio: mute.Audio})
	checkMute(false)
	emit(Event{Kind: "device_audio", PhoneKey: key, RequestID: deafen.RequestID, Audio: deafen.Audio})
	if row := c.Snapshot().Connections[0]; row.HostAudioPending || !row.HostMuted || !row.HostDeafened {
		t.Fatalf("host confirmation lost: %+v", row)
	}
}

func TestDeviceAudioOfflineReversalBeforeReconnect(t *testing.T) {
	for _, mute := range []bool{true, false} {
		key := strings.Repeat("a", 64)
		c, emit, commands := testController(t, nil)
		emit(Event{Kind: "phones", Phones: []Phone{{Key: key}}})
		u := desktopWindow{controller: c}
		click := func() Command {
			t.Helper()
			if err := u.changeDeviceAudio("ready", c.Snapshot().Connections[0], mute, !mute); err != nil {
				t.Fatal(err)
			}
			return <-commands
		}
		first := click()
		emit(Event{Kind: "session_begin", Session: 1, PhoneKey: key})
		second := click()
		emit(Event{Kind: "session_end", Session: 1, Message: "receiver_stop"})
		if row := c.Snapshot().Connections[0]; row.HostAudioPending || row.audioTarget() != *first.Audio {
			t.Fatalf("lost saved offline preference: %+v", row)
		}
		emit(Event{Kind: "session_begin", Session: 2, PhoneKey: key})
		// The worker may send both replies or coalesce them. The saved
		// preference cannot describe a live control until the newer reply.
		checkWaiting := func() {
			t.Helper()
			row := c.Snapshot().Connections[0]
			if !row.HostAudioPending || row.HostAudioMutePending != mute || row.HostAudioDeafenPending == mute ||
				!strings.HasSuffix(deviceRowLabel(row), " [Updating…]") {
				t.Errorf("reversal not yet confirmed: %q", deviceRowLabel(row))
			}
		}
		checkWaiting()
		emit(Event{Kind: "device_audio", PhoneKey: key, RequestID: first.RequestID, Audio: first.Audio})
		checkWaiting()
		emit(Event{Kind: "device_audio", PhoneKey: key, RequestID: second.RequestID, Audio: second.Audio})
		if row := c.Snapshot().Connections[0]; row.HostAudioPending || row.HostMuted || row.HostDeafened {
			t.Fatalf("reversal did not settle: %+v", row)
		}
	}
}

func TestOfflineAudioFailureAfterReconnect(t *testing.T) {
	for _, tc := range []struct {
		name          string
		first, second AudioControl
		offlineAgain  bool
	}{
		{"unmute then deafen", MuteOnly, DeafenOnly, false},
		{"undeafen then mute", DeafenOnly, MuteOnly, false},
		{"unmute then offline deafen", MuteOnly, DeafenOnly, true},
		{"undeafen then offline mute", DeafenOnly, MuteOnly, true},
		{"unmute then mute", MuteOnly, MuteOnly, false},
		{"undeafen then offline deafen", DeafenOnly, DeafenOnly, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, b := strings.Repeat("a", 64), strings.Repeat("b", 64)
			c, emit, commands := testController(t, nil)
			emit(Event{Kind: "phones", Phones: []Phone{{Key: a}, {Key: b}}})
			initial := DeviceAudioState{Muted: tc.first == MuteOnly, Deafened: tc.first == DeafenOnly}
			both := DeviceAudioState{Muted: true, Deafened: true}
			c.SyncDeviceAudio(a, initial)
			c.SyncDeviceAudio(b, both)
			emit(Event{Kind: "session_begin", Session: 1, PhoneKey: b})
			u := desktopWindow{controller: c, settings: Defaults(), directory: t.TempDir()}
			u.syncConfirmedDeviceAudio(c.Snapshot())
			row := func() DeviceConnection {
				r, _ := deviceByKey(c.Snapshot(), a)
				return r
			}
			click := func(button AudioControl) {
				t.Helper()
				if err := u.changeDeviceAudio("ready", row(), button == MuteOnly, button == DeafenOnly); err != nil {
					t.Fatal(err)
				}
			}
			click(tc.first)
			u.syncConfirmedDeviceAudio(c.Snapshot())
			saved, err := LoadSettings(u.directory)
			if r := row(); err != nil || r.HostAudioPending || r.HostMuted || r.HostDeafened || saved.DeviceAudio[a] != (DeviceAudioState{}) {
				t.Fatalf("offline click did not settle immediately: %+v, err=%v", r, err)
			}
			// The phone reconnects before the worker takes the offline click.
			emit(Event{Kind: "session_begin", Session: 2, PhoneKey: a})
			emit(Event{Kind: "session_status", Session: 2, State: "connected"})
			first := <-commands
			// Native failure may end the session before its result reaches the UI.
			end := Event{Kind: "session_end", Session: 2, Message: "audio_session_lost"}
			if tc.first == MuteOnly {
				end.Message = "microphone_bridge_failed"
			}
			if tc.offlineAgain {
				emit(end)
			}
			click(tc.second)
			second := <-commands
			const failure = "Audio change failed."
			emit(Event{Kind: "device_audio", PhoneKey: a, RequestID: first.RequestID, Audio: &initial, Message: failure})
			if tc.first == tc.second {
				if c.Snapshot().Message == failure || row().audioTarget() != initial || row().HostAudioPending == tc.offlineAgain {
					t.Fatalf("old failure displaced a newer click: %+v", row())
				}
				emit(Event{Kind: "device_audio", PhoneKey: a, RequestID: second.RequestID, Audio: second.Audio})
				return
			}
			if r := row(); c.Snapshot().Message != failure || r.audioTarget() != both || r.HostAudioPending == tc.offlineAgain {
				t.Errorf("lost the host rollback: target=%+v, pending=%v, message=%q", r.audioTarget(), r.HostAudioPending, c.Snapshot().Message)
			}
			// Stop before the second reply. Only an offline second click is saved.
			want := initial
			if tc.offlineAgain {
				want = both
			} else {
				emit(end)
			}
			<-c.Stop()
			u.syncConfirmedDeviceAudio(c.Snapshot())
			if saved, err := LoadSettings(u.directory); err != nil || saved.DeviceAudio[a] != want || saved.DeviceAudio[b] != both {
				t.Fatalf("wrong controls on restart: A=%+v, want %+v, B=%+v, err=%v", saved.DeviceAudio[a], want, saved.DeviceAudio[b], err)
			}
		})
	}
}

func TestDeviceAudioToggleKeepsPendingIntent(t *testing.T) {
	key := strings.Repeat("b", 64)
	c, emit, commands := testController(t, nil)
	emit(Event{Kind: "phones", Phones: []Phone{{Key: key}}})
	emit(Event{Kind: "session_begin", Session: 1, PhoneKey: key})
	u := desktopWindow{controller: c, settings: Defaults(), directory: t.TempDir()}
	click := func(mute bool, want DeviceAudioState) Command {
		t.Helper()
		state := c.Snapshot()
		if err := u.changeDeviceAudio(state.Phase, state.Connections[0], mute, !mute); err != nil {
			t.Fatal(err)
		}
		cmd := <-commands
		if cmd.Audio == nil || *cmd.Audio != want {
			t.Fatalf("got %+v, want %+v", cmd.Audio, want)
		}
		if (mute && cmd.AudioOnly != MuteOnly) || (!mute && cmd.AudioOnly != DeafenOnly) {
			t.Fatalf("single-button intent lost: mute=%v command=%+v", mute, cmd)
		}
		return cmd
	}
	first := click(true, DeviceAudioState{Muted: true})
	click(false, DeviceAudioState{Muted: true, Deafened: true})
	emit(Event{Kind: "device_audio", PhoneKey: key, RequestID: first.RequestID, Audio: first.Audio})
	click(true, DeviceAudioState{Deafened: true})
}

func TestDeviceAudioRowWaitsForReappliedControl(t *testing.T) {
	for _, tc := range []struct {
		name, otherTag string
		mute           bool
	}{
		{"mute", "[Deafening…]", true},
		{"deafen", "[Muting…]", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, emit, commands := testController(t, nil)
			emit(Event{Kind: "phones", Phones: []Phone{{Key: "a"}, {Key: "b"}}})
			for i, key := range []string{"a", "b"} {
				id := uint64(i + 1)
				emit(Event{Kind: "session_begin", Session: id, PhoneKey: key})
				emit(Event{Kind: "session_status", Session: id, State: "connected"})
			}
			c.SyncDeviceAudio("a", DeviceAudioState{Muted: tc.mute, Deafened: !tc.mute})
			c.SyncDeviceAudio("b", DeviceAudioState{Muted: true, Deafened: true})
			u := desktopWindow{controller: c}
			click := func(mute bool) Command {
				t.Helper()
				row, _ := deviceByKey(c.Snapshot(), "a")
				if err := u.changeDeviceAudio("ready", row, mute, !mute); err != nil {
					t.Fatal(err)
				}
				return <-commands
			}
			// Unmute (or Undeafen) has started. The next click requests
			// the old value again before the first success reaches the UI.
			first := click(tc.mute)
			click(tc.mute)
			emit(Event{Kind: "device_audio", PhoneKey: "a", RequestID: first.RequestID, Audio: first.Audio})
			row, _ := deviceByKey(c.Snapshot(), "a")
			if got := deviceRowLabel(row); !strings.HasSuffix(got, " · a [Updating…]") {
				t.Errorf("unconfirmed return to previous state: %q", got)
			}
			last := click(!tc.mute)
			row, _ = deviceByKey(c.Snapshot(), "a")
			if got := deviceRowLabel(row); !strings.HasSuffix(got, " · a "+tc.otherTag+" [Updating…]") {
				t.Errorf("both buttons pending: %q", got)
			}
			peer, _ := deviceByKey(c.Snapshot(), "b")
			if got := deviceRowLabel(peer); !strings.HasSuffix(got, " [Muted] [Deafened]") {
				t.Errorf("unrelated phone changed: %q", got)
			}
			// The worker can coalesce the two remaining clicks.
			emit(Event{Kind: "device_audio", PhoneKey: "a", RequestID: last.RequestID, Audio: last.Audio})
			row, _ = deviceByKey(c.Snapshot(), "a")
			if got := deviceRowLabel(row); !strings.HasSuffix(got, " [Muted] [Deafened]") {
				t.Errorf("confirmed row: %q", got)
			}
		})
	}
}

func TestQueuedButtonSavesTheHostResultAfterDisconnect(t *testing.T) {
	key := strings.Repeat("b", 64)
	c, emit, commands := testController(t, nil)
	emit(Event{Kind: "phones", Phones: []Phone{{Key: key}}})
	c.SyncDeviceAudio(key, DeviceAudioState{Muted: true})
	emit(Event{Kind: "session_begin", Session: 1, PhoneKey: key})
	u := desktopWindow{controller: c, settings: Defaults(), directory: t.TempDir()}
	u.syncConfirmedDeviceAudio(c.Snapshot())
	for _, mute := range []bool{true, false} {
		state := c.Snapshot()
		if err := u.changeDeviceAudio(state.Phase, state.Connections[0], mute, !mute); err != nil {
			t.Fatal(err)
		}
	}
	first, second := <-commands, <-commands
	if second.AudioOnly != DeafenOnly || second.Audio.Muted || !second.Audio.Deafened {
		t.Fatalf("expected Deafen during pending Unmute, got %+v", second)
	}
	emit(Event{Kind: "device_audio", PhoneKey: key, RequestID: first.RequestID, Audio: &DeviceAudioState{Muted: true}, Message: "Update failed."})
	emit(Event{Kind: "session_end", Session: 1, Message: "microphone_bridge_failed"})
	u.syncConfirmedDeviceAudio(c.Snapshot())
	if settings, err := LoadSettings(u.directory); err != nil || settings.DeviceAudio[key] != (DeviceAudioState{Muted: true}) {
		t.Fatalf("saved an unconfirmed change: %+v, %v", settings.DeviceAudio, err)
	}
	applied := DeviceAudioState{Muted: true, Deafened: true}
	emit(Event{Kind: "device_audio", PhoneKey: key, RequestID: second.RequestID, Audio: &applied})
	u.syncConfirmedDeviceAudio(c.Snapshot())
	if settings, err := LoadSettings(u.directory); err != nil || settings.DeviceAudio[key] != applied {
		t.Fatalf("lost confirmed controls after disconnect: %+v, %v", settings.DeviceAudio, err)
	}
}

func TestDeviceAudioKeepsFirstConfirmationWhileOtherButtonWaits(t *testing.T) {
	for _, firstMute := range []bool{true, false} {
		for _, early := range []bool{true, false} {
			name := "deafen_first"
			if firstMute {
				name = "mute_first"
			}
			if early {
				name += "_before_second_click"
			}
			t.Run(name, func(t *testing.T) {
				a, b := strings.Repeat("a", 64), strings.Repeat("b", 64)
				c, emit, commands := testController(t, nil)
				emit(Event{Kind: "phones", Phones: []Phone{{Key: a}, {Key: b}}})
				emit(Event{Kind: "session_begin", Session: 1, PhoneKey: a})
				emit(Event{Kind: "session_begin", Session: 2, PhoneKey: b})
				c.SyncDeviceAudio(b, DeviceAudioState{Muted: true, Deafened: true})
				u := desktopWindow{controller: c, settings: Defaults(), directory: t.TempDir()}
				u.syncConfirmedDeviceAudio(c.Snapshot())
				click := func(mute bool) Command {
					t.Helper()
					row, _ := deviceByKey(c.Snapshot(), a)
					if err := u.changeDeviceAudio("ready", row, mute, !mute); err != nil {
						t.Fatal(err)
					}
					return <-commands
				}
				first := click(firstMute)
				accepted := Event{Kind: "device_audio", PhoneKey: a, RequestID: first.RequestID, Audio: first.Audio}
				if early {
					emit(accepted)
				}
				// No render between the two button presses. The second host call is still blocked.
				click(!firstMute)
				if !early {
					emit(accepted)
				}
				pending := c.Snapshot()
				row, _ := deviceByKey(pending, a)
				want := DeviceAudioState{Muted: firstMute, Deafened: !firstMute}
				if !row.HostAudioPending || row.HostMuted != want.Muted || row.HostDeafened != want.Deafened ||
					row.HostAudioMutePending == firstMute || row.HostAudioDeafenPending != firstMute {
					t.Errorf("first control must settle independently: %+v", row)
				}
				check := func(state Snapshot) {
					t.Helper()
					u.syncConfirmedDeviceAudio(state)
					saved, err := LoadSettings(u.directory)
					if err != nil || saved.DeviceAudio[a] != want || !saved.DeviceAudio[b].Muted || !saved.DeviceAudio[b].Deafened {
						t.Errorf("saved A=%+v B=%+v, want A=%+v and both controls on B, err=%v",
							saved.DeviceAudio[a], saved.DeviceAudio[b], want, err)
					}
				}
				check(pending)
				<-c.Stop()
				check(c.Snapshot())
			})
		}
	}
}

func TestDeviceAudioLogoffFreezesBeforeFinalSave(t *testing.T) {
	for _, firstMute := range []bool{true, false} {
		name := "deafen_first"
		if firstMute {
			name = "mute_first"
		}
		t.Run(name, func(t *testing.T) {
			key := strings.Repeat("a", 64)
			c, emit, commands := testController(t, nil)
			emit(Event{Kind: "phones", Phones: []Phone{{Key: key}}})
			emit(Event{Kind: "session_begin", Session: 1, PhoneKey: key})
			u := desktopWindow{controller: c, settings: Defaults(), directory: t.TempDir()}
			for _, mute := range []bool{firstMute, !firstMute} {
				if err := u.changeDeviceAudio("ready", c.Snapshot().Connections[0], mute, !mute); err != nil {
					t.Fatal(err)
				}
			}
			first, second := <-commands, <-commands
			confirm := func(cmd Command) {
				emit(Event{Kind: "device_audio", PhoneKey: key, RequestID: cmd.RequestID, Audio: cmd.Audio})
			}
			confirm(first)
			// The second reply arrives during the final save. A completed
			// logoff may destroy the window before it gets another tick.
			<-c.stopForLogoff(func(s Snapshot) {
				confirm(second)
				u.syncConfirmedDeviceAudio(s)
			})
			check := func(want DeviceAudioState) {
				t.Helper()
				state := c.Snapshot()
				row, ok := deviceByKey(state, key)
				saved, err := LoadSettings(u.directory)
				if !ok || state.Phase != "stopped" || row.HostAudioPending || row.audioTarget() != want ||
					err != nil || saved.DeviceAudio[key] != want || u.settings.DeviceAudio[key] != want {
					t.Fatalf("logoff mismatch: controller=%+v memory=%+v disk=%+v want=%+v err=%v",
						row.audioTarget(), u.settings.DeviceAudio[key], saved.DeviceAudio[key], want, err)
				}
			}
			check(*first.Audio)
			// If Windows cancels logoff, offline edits must still work and
			// a second logoff while stopped must retain them.
			if err := u.changeDeviceAudio("stopped", c.Snapshot().Connections[0], !firstMute, firstMute); err != nil {
				t.Fatal(err)
			}
			<-c.stopForLogoff(u.syncConfirmedDeviceAudio)
			check(DeviceAudioState{Muted: true, Deafened: true})
		})
	}
}

func TestDeviceAudioConfirmationAfterDisconnect(t *testing.T) {
	for _, tc := range []struct {
		name      string
		firstMute bool
		reconnect bool
	}{
		{"mute", true, false},
		{"deafen", false, false},
		{"mute_after_resume", true, true},
		{"deafen_after_resume", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, b := strings.Repeat("a", 64), strings.Repeat("b", 64)
			c, emit, commands := testController(t, nil)
			emit(Event{Kind: "phones", Phones: []Phone{{Key: a}, {Key: b}}})
			emit(Event{Kind: "session_begin", Session: 1, PhoneKey: a})
			emit(Event{Kind: "session_status", Session: 1, State: "connected"})
			emit(Event{Kind: "session_begin", Session: 2, PhoneKey: b})
			c.SyncDeviceAudio(b, DeviceAudioState{Muted: true, Deafened: true})
			u := desktopWindow{controller: c, settings: Defaults(), directory: t.TempDir()}
			u.syncConfirmedDeviceAudio(c.Snapshot())
			click := func(mute bool) Command {
				t.Helper()
				row, _ := deviceByKey(c.Snapshot(), a)
				if err := u.changeDeviceAudio("ready", row, mute, !mute); err != nil {
					t.Fatal(err)
				}
				return <-commands
			}
			// The worker has begun the first request. The second is still
			// waiting when the independent session teardown reaches the UI.
			first := click(tc.firstMute)
			click(!tc.firstMute)
			emit(Event{Kind: "session_end", Session: 1, Message: "receiver_pause"})
			if tc.reconnect {
				emit(Event{Kind: "session_begin", Session: 3, PhoneKey: a, Resuming: true})
				emit(Event{Kind: "session_status", Session: 3, State: "connected"})
			}
			if row, _ := deviceByKey(c.Snapshot(), a); row.HostAudioPending || row.HostMuted || row.HostDeafened {
				t.Fatalf("disconnect kept an unconfirmed change: %+v", row)
			}
			emit(Event{Kind: "device_audio", PhoneKey: a, RequestID: first.RequestID, Audio: first.Audio})
			want := DeviceAudioState{Muted: tc.firstMute, Deafened: !tc.firstMute}
			if row, _ := deviceByKey(c.Snapshot(), a); row.HostAudioPending || row.audioTarget() != want {
				t.Errorf("lost first confirmation after disconnect: %+v, want %+v", row.audioTarget(), want)
			}
			<-c.Stop()
			u.syncConfirmedDeviceAudio(c.Snapshot())
			saved, err := LoadSettings(u.directory)
			if err != nil || saved.DeviceAudio[a] != want || !saved.DeviceAudio[b].Muted || !saved.DeviceAudio[b].Deafened {
				t.Fatalf("Stop saved A=%+v B=%+v, want A=%+v and both controls on B, err=%v",
					saved.DeviceAudio[a], saved.DeviceAudio[b], want, err)
			}
		})
	}
}

func TestDeviceAudioNewClickAfterDisconnect(t *testing.T) {
	for _, tc := range []struct {
		name            string
		reconnect, same bool
		afterFirst      DeviceAudioState
	}{
		{"offline_other", false, false, DeviceAudioState{Muted: true, Deafened: true}},
		{"offline_same", false, true, DeviceAudioState{Muted: true}},
		{"resumed_other", true, false, DeviceAudioState{Muted: true}},
		{"resumed_same", true, true, DeviceAudioState{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			key := strings.Repeat("a", 64)
			c, emit, commands := testController(t, nil)
			emit(Event{Kind: "phones", Phones: []Phone{{Key: key}}})
			emit(Event{Kind: "session_begin", Session: 1, PhoneKey: key})
			if err := c.queueAudioToggle(key, DeviceAudioState{Muted: true}, true, false); err != nil {
				t.Fatal(err)
			}
			first := <-commands
			emit(Event{Kind: "session_end", Session: 1, Message: "receiver_stop"})
			if tc.reconnect {
				emit(Event{Kind: "session_begin", Session: 2, PhoneKey: key})
			}
			next := DeviceAudioState{Muted: tc.same, Deafened: !tc.same}
			if err := c.queueAudioToggle(key, next, tc.same, !tc.same); err != nil {
				t.Fatal(err)
			}
			second := <-commands
			row := c.Snapshot().Connections[0]
			if row.HostAudioPending != tc.reconnect || row.HostAudioMutePending != (tc.reconnect && tc.same) ||
				row.HostAudioDeafenPending != (tc.reconnect && !tc.same) || row.audioTarget() != next {
				t.Fatalf("an old request reappeared on a new click: %+v", row)
			}
			reply := Event{Kind: "device_audio", PhoneKey: key, RequestID: first.RequestID, Audio: first.Audio}
			if tc.same {
				// A late failure must not reverse the newer Mute or show its error.
				reply.Audio, reply.Message = &DeviceAudioState{}, "Earlier mute failed."
			}
			emit(reply)
			s := c.Snapshot()
			row = s.Connections[0]
			if row.HostMuted != tc.afterFirst.Muted || row.HostDeafened != tc.afterFirst.Deafened ||
				row.HostAudioPending != tc.reconnect || s.Message == "Earlier mute failed." {
				t.Fatalf("older reply replaced the newer click: %+v, message=%q", row, s.Message)
			}
			want := DeviceAudioState{Muted: true, Deafened: !tc.same}
			emit(Event{Kind: "device_audio", PhoneKey: key, RequestID: second.RequestID, Audio: &want})
			if row := c.Snapshot().Connections[0]; row.HostAudioPending || row.audioTarget() != want {
				t.Fatalf("final confirmation lost: %+v", row)
			}
		})
	}
}

func TestDeviceAudioFailureWhileOtherButtonWaits(t *testing.T) {
	key := strings.Repeat("a", 64)
	c, emit, commands := testController(t, nil)
	emit(Event{Kind: "phones", Phones: []Phone{{Key: key}}})
	emit(Event{Kind: "session_begin", Session: 1, PhoneKey: key})
	c.SyncDeviceAudio(key, DeviceAudioState{Muted: true})
	u := desktopWindow{controller: c, settings: Defaults(), directory: t.TempDir()}
	for _, mute := range []bool{true, false} {
		if err := u.changeDeviceAudio("ready", c.Snapshot().Connections[0], mute, !mute); err != nil {
			t.Fatal(err)
		}
	}
	first, second := <-commands, <-commands
	failed := Event{Kind: "device_audio", PhoneKey: key, RequestID: first.RequestID,
		Audio: &DeviceAudioState{Muted: true}, Message: "Unmute failed."}
	emit(failed)
	s := c.Snapshot()
	row := s.Connections[0]
	if !row.HostMuted || !row.HostAudioPending || row.HostAudioMutePending || !row.HostAudioDeafenPending ||
		!row.HostAudioDesired.Muted || !row.HostAudioDesired.Deafened || s.Message != failed.Message {
		t.Errorf("failed Unmute still looks pending: %+v, message %q", row, s.Message)
	}
	// Another click supersedes only the outstanding Deafen. Partial results
	// include both fields, but must never roll back an unrelated change.
	if err := u.changeDeviceAudio("ready", row, false, true); err != nil {
		t.Fatal(err)
	}
	third := <-commands
	emit(Event{Kind: "device_audio", PhoneKey: key, RequestID: second.RequestID, Audio: second.Audio})
	emit(Event{Kind: "device_audio", PhoneKey: key, RequestID: first.RequestID, Audio: first.Audio})
	row = c.Snapshot().Connections[0]
	if !row.HostMuted || !row.HostAudioPending || row.HostDeafened || row.HostAudioDesired.Deafened {
		t.Fatalf("superseded replies changed controls: %+v", row)
	}
	emit(Event{Kind: "device_audio", PhoneKey: key, RequestID: third.RequestID, Audio: third.Audio})
	if row := c.Snapshot().Connections[0]; row.HostAudioPending || !row.HostMuted || row.HostDeafened {
		t.Fatal(row)
	}
}

func TestDeviceAudioReplyWhileAnotherPhoneIsWaiting(t *testing.T) {
	for _, tc := range []struct {
		name, failure, ending string
		unmute                bool
	}{
		{"unmute failed", "Unmute failed.", "microphone_bridge_failed", true},
		{"undeafen failed", "Undeafen failed.", "audio_session_lost", false},
		{"unmute succeeded", "", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, emit, commands := testController(t, nil)
			emit(Event{Kind: "phones", Phones: []Phone{{Key: "a"}}})
			emit(Event{Kind: "session_begin", Session: 1, PhoneKey: "a"})
			emit(Event{Kind: "session_status", Session: 1, State: "connected"})
			initial := DeviceAudioState{Muted: tc.unmute, Deafened: !tc.unmute}
			c.SyncDeviceAudio("a", initial)
			emit(Event{Kind: "invitation", Link: "link", Expires: time.Now().Add(time.Minute)})
			emit(Event{Kind: "pending", Pending: Pending{ID: "second", Key: "b"}})
			before := c.Snapshot()
			card := before.pairingCard(true, false)
			if !card.canDecide(before) || before.Message == "" {
				t.Fatal("second phone is not waiting for a decision")
			}
			u := desktopWindow{controller: c}
			click := func(mute bool) Command {
				t.Helper()
				if err := u.changeDeviceAudio("ready", c.Snapshot().Connections[0], mute, !mute); err != nil {
					t.Fatal(err)
				}
				return <-commands
			}
			first, second := click(tc.unmute), click(!tc.unmute)
			// The first button's result can arrive while the other is queued
			// and before asynchronous session cleanup reports the diagnosis.
			firstApplied, secondApplied, want := first.Audio, second.Audio, before.Message
			if tc.failure != "" {
				firstApplied, want = &initial, tc.failure
				secondApplied = &DeviceAudioState{Muted: true, Deafened: true}
			}
			emit(Event{Kind: "device_audio", PhoneKey: "a", RequestID: first.RequestID, Audio: firstApplied, Message: tc.failure})
			if s := c.Snapshot(); s.Message != want || !card.canDecide(s) || !s.Connections[0].HostAudioPending {
				t.Errorf("first reply: message %q, want %q with both pending actions intact", s.Message, want)
			}
			emit(Event{Kind: "device_audio", PhoneKey: "a", RequestID: second.RequestID, Audio: secondApplied})
			if s := c.Snapshot(); s.Message != want || !card.canDecide(s) || s.Connections[0].HostAudioPending {
				t.Errorf("second reply: message %q, want %q with only the second phone waiting", s.Message, want)
			}
			if tc.ending != "" {
				end := Event{Kind: "session_end", Session: 1, Message: tc.ending}
				emit(end)
				diagnosis, _ := sessionEnding(end)
				if s := c.Snapshot(); s.Message != diagnosis || !card.canDecide(s) {
					t.Fatalf("session end: message %q, want %q with second phone still waiting", s.Message, diagnosis)
				}
				c.mu.Lock()
				c.state.Expires = time.Now().Add(-time.Second)
				c.mu.Unlock()
				if s := c.Snapshot(); s.Message != diagnosis || s.Pending.ID != "" || card.canDecide(s) {
					t.Fatalf("expiry: message %q, want %q without a pending decision", s.Message, diagnosis)
				}
			}
		})
	}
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
