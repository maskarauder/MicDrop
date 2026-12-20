// SPDX-License-Identifier: MPL-2.0

package desktop

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/maskarauder/MicDrop/internal/phonecontrol"
)

func TestSettingsDeviceAudioPersistenceAndValidation(t *testing.T) {
	dir := t.TempDir()
	k1 := strings.Repeat("a", 64)
	k2 := strings.Repeat("1", 64)

	s := Defaults()
	s.SetDeviceAudio(k1, DeviceAudioState{Muted: true})
	s.SetDeviceAudio(k2, DeviceAudioState{Deafened: true})
	if err := SaveSettings(dir, s); err != nil {
		t.Fatal(err)
	}
	got, err := LoadSettings(dir)
	if err != nil || !got.Equal(s) {
		t.Fatalf("got=%+v err=%v want=%+v", got, err, s)
	}

	// Clearing both flags omits the entry and keeps Equal/Clone consistent.
	s.SetDeviceAudio(k1, DeviceAudioState{})
	s.SetDeviceAudio(k2, DeviceAudioState{})
	if s.DeviceAudio != nil || !s.Equal(Defaults()) {
		t.Fatalf("expected cleared DeviceAudio, got %+v", s.DeviceAudio)
	}
	if err := SaveSettings(dir, s); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "desktop-v1.json"))
	if strings.Contains(string(raw), "device_audio") {
		t.Fatalf("empty device_audio was serialized: %s", raw)
	}

	// Invalid keys are rejected without overwriting the file.
	for _, bad := range []string{"", "short", strings.Repeat("A", 64), strings.Repeat("g", 64)} {
		invalid := Defaults()
		invalid.DeviceAudio = map[string]DeviceAudioState{bad: {Muted: true}}
		if invalid.Validate() == nil {
			t.Fatalf("accepted invalid device audio key %q", bad)
		}
	}

	// Clone isolates DeviceAudio maps.
	orig := Defaults()
	orig.SetDeviceAudio(k1, DeviceAudioState{Muted: true})
	cloned := orig.Clone()
	cloned.SetDeviceAudio(k1, DeviceAudioState{Deafened: true})
	if !orig.DeviceAudio[k1].Muted || orig.DeviceAudio[k1].Deafened {
		t.Fatalf("Clone aliased DeviceAudio: %+v", orig.DeviceAudio)
	}
}

func TestControllerTracksMultipleConcurrentPhonesAndDeviceAudio(t *testing.T) {
	k1 := strings.Repeat("a", 64)
	k2 := strings.Repeat("b", 64)

	var emit func(Event)
	commands := make(chan Command, 16)
	var receivedSettings Settings
	ready := make(chan struct{})
	c := NewController(Backend{
		Run: func(ctx context.Context, settings Settings, in <-chan Command, send func(Event)) error {
			receivedSettings = settings.Clone()
			emit = send
			send(Event{Kind: "ready", Message: "ready"})
			close(ready)
			for {
				select {
				case cmd := <-in:
					commands <- cmd
				case <-ctx.Done():
					return nil
				}
			}
		},
	})
	startSettings := Defaults()
	startSettings.SetDeviceAudio(k1, DeviceAudioState{Muted: true})
	if err := c.Start(startSettings); err != nil {
		t.Fatal(err)
	}
	defer func() { <-c.Stop() }()
	<-ready

	if !receivedSettings.DeviceAudio[k1].Muted {
		t.Fatalf("backend did not receive initial device audio: %+v", receivedSettings.DeviceAudio)
	}

	emit(Event{Kind: "phones", Phones: []Phone{{Name: "Alpha", Key: k1}, {Name: "Beta", Key: k2}}})
	emit(Event{Kind: "session_begin", Session: 1, PhoneKey: k1})
	emit(Event{Kind: "session_status", Session: 1, State: "connected"})
	emit(Event{Kind: "session_begin", Session: 2, PhoneKey: k2})
	emit(Event{Kind: "session_status", Session: 2, State: "connected"})
	c.Notices()

	snap := c.Snapshot()
	if snap.Status != "2 phones connected" || !snap.HasActiveSession() {
		t.Fatalf("status=%q active=%v", snap.Status, snap.HasActiveSession())
	}
	byKey := map[string]DeviceConnection{}
	for _, row := range snap.Connections {
		byKey[row.Key] = row
	}
	if byKey[k1].State != "connected" || byKey[k1].Session != 1 || !byKey[k1].HostMuted || byKey[k1].HostDeafened {
		t.Fatalf("k1=%+v", byKey[k1])
	}
	if byKey[k2].State != "connected" || byKey[k2].Session != 2 || byKey[k2].HostMuted || byKey[k2].HostDeafened {
		t.Fatalf("k2=%+v", byKey[k2])
	}

	// Phone settings commands target each phone's own session independently.
	now := time.Now()
	emit(Event{Kind: "phone_state", Session: 1, Connection: &DeviceConnection{Key: k1, UpdatedAt: now, Settings: controlSnapshot()}})
	emit(Event{Kind: "phone_state", Session: 2, Connection: &DeviceConnection{Key: k2, UpdatedAt: now, Settings: controlSnapshot()}})
	edit := phonecontrol.Edit{BaseRevision: strings.Repeat("a", 64), Changes: map[string]json.RawMessage{"audio.fast_recovery": json.RawMessage("false")}}
	if err := c.Command(Command{Action: "phone_settings", Value: k1, Session: 1, Settings: &edit}); err != nil {
		t.Fatalf("k1 settings failed: %v", err)
	}
	if err := c.Command(Command{Action: "phone_settings", Value: k2, Session: 2, Settings: &edit}); err != nil {
		t.Fatalf("k2 settings failed: %v", err)
	}
	c1, c2 := <-commands, <-commands
	if c1.Value != k1 || c1.Session != 1 || c2.Value != k2 || c2.Session != 2 {
		t.Fatalf("unexpected settings commands: %+v %+v", c1, c2)
	}

	// Toggle deafen on k2 independently of k1: active phone stays pending until
	// the backend confirms, and stale phone_state never clears pending or confirmed state.
	if err := c.Command(Command{Action: "device_audio", Value: k2, Audio: &DeviceAudioState{Deafened: true}}); err != nil {
		t.Fatalf("device_audio failed: %v", err)
	}
	acmd := <-commands
	if acmd.Action != "device_audio" || acmd.Value != k2 || acmd.RequestID == 0 || acmd.Audio.Muted || !acmd.Audio.Deafened {
		t.Fatalf("unexpected device_audio command: %+v", acmd)
	}
	emit(Event{Kind: "phone_state", Session: 2, Connection: &DeviceConnection{Key: k2, UpdatedAt: now, HostDeafened: false}})
	snap = c.Snapshot()
	for _, row := range snap.Connections {
		if row.Key == k2 {
			if row.HostDeafened || !row.HostAudioPending || !row.HostAudioDesired.Deafened {
				t.Fatalf("active phone should stay pending before confirmation: %+v", row)
			}
			if label := deviceRowLabel(row); !strings.Contains(label, "[Deafening…]") || strings.Contains(label, "[Deafened]") {
				t.Fatalf("unexpected pending label: %q", label)
			}
		}
	}
	emit(Event{Kind: "device_audio", PhoneKey: k2, RequestID: acmd.RequestID, Audio: acmd.Audio})
	emit(Event{Kind: "phone_state", Session: 2, Connection: &DeviceConnection{Key: k2, UpdatedAt: now, HostDeafened: false}})
	snap = c.Snapshot()
	for _, row := range snap.Connections {
		if row.Key == k2 && (!row.HostDeafened || row.HostAudioPending) {
			t.Fatalf("confirmed HostDeafened was not preserved: %+v", row)
		}
	}

	// Pausing k1 while k2 stays connected keeps Status at "Phone connected",
	// and k1's later resume stays quiet without a second "Phone connected" notice.
	emit(Event{Kind: "session_end", Session: 1, Message: "receiver_pause"})
	snap = c.Snapshot()
	if snap.Status != "Phone connected" || !snap.HasActiveSession() {
		t.Fatalf("after k1 pause: status=%q active=%v", snap.Status, snap.HasActiveSession())
	}
	c.Notices()
	emit(Event{Kind: "session_begin", Session: 3, PhoneKey: k1, Resuming: true, ResumeReason: "manual"})
	emit(Event{Kind: "session_status", Session: 3, State: "connected"})
	if notices := c.Notices(); len(notices) != 0 {
		t.Fatalf("expected quiet resume for k1, got %+v", notices)
	}

	// Stopping both clears HasActiveSession.
	emit(Event{Kind: "session_end", Session: 2, Message: "receiver_stop"})
	emit(Event{Kind: "session_end", Session: 3, Message: "receiver_stop"})
	snap = c.Snapshot()
	if snap.HasActiveSession() || snap.Status != "Ready for a paired phone" {
		t.Fatalf("after both stopped: status=%q active=%v", snap.Status, snap.HasActiveSession())
	}
}

func TestControllerDeviceAudioPendingCorrelationFailureAndLifecycle(t *testing.T) {
	kBeta := strings.Repeat("a", 64)
	kOffline := strings.Repeat("b", 64)

	var emit func(Event)
	ready := make(chan struct{})
	releaseBackend := make(chan struct{})
	commands := make(chan Command, 16)
	c := NewController(Backend{
		Run: func(ctx context.Context, _ Settings, in <-chan Command, send func(Event)) error {
			emit = send
			send(Event{Kind: "ready", Message: "ready"})
			close(ready)
			select {
			case <-releaseBackend:
			case <-ctx.Done():
				return nil
			}
			for {
				select {
				case cmd := <-in:
					commands <- cmd
				case <-ctx.Done():
					return nil
				}
			}
		},
	})
	if err := c.Start(Defaults()); err != nil {
		t.Fatal(err)
	}
	defer func() { <-c.Stop() }()
	<-ready

	emit(Event{Kind: "phones", Phones: []Phone{{Name: "Beta", Key: kBeta}, {Name: "Gamma", Key: kOffline}}})
	emit(Event{Kind: "session_begin", Session: 1, PhoneKey: kBeta})
	emit(Event{Kind: "session_status", Session: 1, State: "connected"})

	rowByKey := func(key string) DeviceConnection {
		t.Helper()
		for _, row := range c.Snapshot().Connections {
			if row.Key == key {
				return row
			}
		}
		t.Fatalf("missing row %s", key)
		return DeviceConnection{}
	}

	// Backend is still blocked before reading its command channel. Active phone
	// must show pending rather than [Muted] / Unmute, while an offline phone
	// updates its saved preference immediately and separately.
	if err := c.Command(Command{Action: "device_audio", Value: kBeta, Audio: &DeviceAudioState{Muted: true}}); err != nil {
		t.Fatal(err)
	}
	beta := rowByKey(kBeta)
	if beta.HostMuted || !beta.HostAudioPending || !beta.HostAudioDesired.Muted {
		t.Fatalf("active phone showed optimistic mute before backend read: %+v", beta)
	}
	if label := deviceRowLabel(beta); label != "Beta · Connected · aaaaaaaa [Muting…]" {
		t.Fatalf("pending active row = %q", label)
	}
	if label, active := deviceMuteButton(beta, true); label != "Updating…" || active {
		t.Fatalf("pending active mute button = (%q, %v)", label, active)
	}

	if err := c.Command(Command{Action: "device_audio", Value: kOffline, Audio: &DeviceAudioState{Deafened: true}}); err != nil {
		t.Fatal(err)
	}
	gamma := rowByKey(kOffline)
	if !gamma.HostDeafened || gamma.HostAudioPending {
		t.Fatalf("offline preference should apply immediately without pending: %+v", gamma)
	}
	if label := deviceRowLabel(gamma); !strings.HasSuffix(label, " [Deafened]") {
		t.Fatalf("offline row = %q", label)
	}

	close(releaseBackend)
	req1 := <-commands
	reqOffline := <-commands
	if req1.Value != kBeta || req1.RequestID == 0 || reqOffline.Value != kOffline {
		t.Fatalf("unexpected commands: %+v %+v", req1, reqOffline)
	}

	// Rapid Mute -> Unmute before req1 returns: a delayed req1 reply (or an
	// unsolicited RequestID=0 event) must never clear pending or flip to [Muted].
	if err := c.Command(Command{Action: "device_audio", Value: kBeta, Audio: &DeviceAudioState{Muted: false}}); err != nil {
		t.Fatal(err)
	}
	req2 := <-commands
	if req2.RequestID <= req1.RequestID {
		t.Fatalf("expected strictly increasing RequestID: req1=%d req2=%d", req1.RequestID, req2.RequestID)
	}
	beta = rowByKey(kBeta)
	if beta.HostMuted || !beta.HostAudioPending || beta.HostAudioDesired.Muted {
		t.Fatalf("rapid toggle state = %+v", beta)
	}
	if label := deviceRowLabel(beta); !strings.HasSuffix(label, " [Updating…]") || strings.Contains(label, "[Muted]") {
		t.Fatalf("rapid toggle label = %q", label)
	}

	emit(Event{Kind: "device_audio", PhoneKey: kBeta, RequestID: req1.RequestID, Audio: &DeviceAudioState{Muted: true}})
	emit(Event{Kind: "device_audio", PhoneKey: kBeta, Audio: &DeviceAudioState{Muted: true}})
	beta = rowByKey(kBeta)
	if beta.HostMuted || !beta.HostAudioPending {
		t.Fatalf("stale/uncorrelated reply corrupted pending state: %+v", beta)
	}

	emit(Event{Kind: "device_audio", PhoneKey: kBeta, RequestID: req2.RequestID, Audio: &DeviceAudioState{Muted: false}})
	beta = rowByKey(kBeta)
	if beta.HostMuted || beta.HostAudioPending {
		t.Fatalf("req2 confirmation did not settle state: %+v", beta)
	}
	// A delayed req1 arriving even after req2 completed must still be ignored.
	emit(Event{Kind: "device_audio", PhoneKey: kBeta, RequestID: req1.RequestID, Audio: &DeviceAudioState{Muted: true}})
	beta = rowByKey(kBeta)
	if beta.HostMuted || beta.HostAudioPending {
		t.Fatalf("late req1 reversed req2: %+v", beta)
	}

	// Failure reply clears pending, reports truthful applied state, and surfaces error.
	if err := c.Command(Command{Action: "device_audio", Value: kBeta, Audio: &DeviceAudioState{Muted: true, Deafened: true}}); err != nil {
		t.Fatal(err)
	}
	req3 := <-commands
	emit(Event{
		Kind:      "device_audio",
		PhoneKey:  kBeta,
		RequestID: req3.RequestID,
		Audio:     &DeviceAudioState{Muted: true, Deafened: false},
		Message:   "desktop playback failed",
	})
	snap := c.Snapshot()
	beta = rowByKey(kBeta)
	if beta.HostAudioPending || !beta.HostMuted || beta.HostDeafened || snap.Message != "desktop playback failed" {
		t.Fatalf("failure reply state: beta=%+v message=%q", beta, snap.Message)
	}

	// Disconnect and reconnect with an outstanding command clears stuck pending
	// and restores the confirmed saved state without disturbing the other phone.
	if err := c.Command(Command{Action: "device_audio", Value: kBeta, Audio: &DeviceAudioState{Muted: true, Deafened: true}}); err != nil {
		t.Fatal(err)
	}
	<-commands
	if beta = rowByKey(kBeta); !beta.HostAudioPending {
		t.Fatalf("expected pending before disconnect: %+v", beta)
	}
	emit(Event{Kind: "session_end", Session: 1, Message: "receiver_stop"})
	beta = rowByKey(kBeta)
	if beta.HostAudioPending || !beta.HostMuted || beta.HostDeafened {
		t.Fatalf("session_end left stuck pending or wrong saved state: %+v", beta)
	}
	emit(Event{Kind: "session_begin", Session: 2, PhoneKey: kBeta})
	emit(Event{Kind: "session_status", Session: 2, State: "connected"})
	beta = rowByKey(kBeta)
	gamma = rowByKey(kOffline)
	if beta.HostAudioPending || !beta.HostMuted || beta.HostDeafened {
		t.Fatalf("reconnected beta had unexpected audio state: %+v", beta)
	}
	if !gamma.HostDeafened || gamma.HostAudioPending {
		t.Fatalf("offline gamma lost its separate saved preference: %+v", gamma)
	}
}

func TestRevokeAndRepairDropsPreRevokeDeviceAudioEvent(t *testing.T) {
	kPhone := strings.Repeat("a", 64)
	commands := make(chan Command, 8)
	var emit func(Event)
	ready := make(chan struct{})
	c := NewController(Backend{Run: func(ctx context.Context, _ Settings, cmds <-chan Command, send func(Event)) error {
		emit = send
		send(Event{Kind: "ready"})
		send(Event{Kind: "phones", Phones: []Phone{{Key: kPhone, Name: "Phone"}}})
		send(Event{Kind: "session_begin", Session: 1, PhoneKey: kPhone})
		send(Event{Kind: "session_status", Session: 1, State: "connected"})
		close(ready)
		for {
			select {
			case cmd := <-cmds:
				commands <- cmd
			case <-ctx.Done():
				return nil
			}
		}
	}})
	if err := c.Start(Defaults()); err != nil {
		t.Fatal(err)
	}
	defer func() { <-c.Stop() }()
	<-ready

	row := func() DeviceConnection {
		t.Helper()
		for _, r := range c.Snapshot().Connections {
			if r.Key == kPhone {
				return r
			}
		}
		t.Fatalf("phone %s missing from snapshot", kPhone)
		return DeviceConnection{}
	}

	// Issue a mute command while connected, then revoke and re-pair the same key before any reply arrives.
	if err := c.Command(Command{Action: "device_audio", Value: kPhone, Audio: &DeviceAudioState{Muted: true}}); err != nil {
		t.Fatal(err)
	}
	req1 := <-commands
	emit(Event{Kind: "phones", Phones: nil})
	emit(Event{Kind: "phones", Phones: []Phone{{Key: kPhone, Name: "Phone"}}})

	// Late pre-revoke completion and error events carrying req1 must both be dropped.
	emit(Event{Kind: "device_audio", PhoneKey: kPhone, RequestID: req1.RequestID, Audio: &DeviceAudioState{Muted: true}})
	emit(Event{Kind: "device_audio", PhoneKey: kPhone, RequestID: req1.RequestID, Audio: &DeviceAudioState{}, Message: "that phone is no longer approved"})

	snap := c.Snapshot()
	got := row()
	if got.HostMuted || got.HostDeafened || got.HostAudioPending {
		t.Fatalf("stale pre-revoke event corrupted re-paired phone: %+v", got)
	}
	if strings.Contains(snap.Message, "no longer approved") {
		t.Fatalf("stale pre-revoke error surfaced on re-paired phone: %q", snap.Message)
	}

	// A fresh command after re-pairing gets a higher RequestID and applies normally.
	if err := c.Command(Command{Action: "device_audio", Value: kPhone, Audio: &DeviceAudioState{Deafened: true}}); err != nil {
		t.Fatal(err)
	}
	req2 := <-commands
	if req2.RequestID <= req1.RequestID {
		t.Fatalf("post-repair RequestID = %d, want > %d", req2.RequestID, req1.RequestID)
	}
	got = row()
	if !got.HostDeafened || got.HostMuted || got.HostAudioPending {
		t.Fatalf("post-repair offline toggle did not apply cleanly: %+v", got)
	}
}
