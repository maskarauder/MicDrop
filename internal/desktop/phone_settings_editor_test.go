// SPDX-License-Identifier: MPL-2.0

package desktop

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/maskarauder/MicDrop/internal/phonecontrol"
)

func TestExpiredAcknowledgedSettingsDoNotLockPhoneSettingsEditor(t *testing.T) {
	c, emit, input := testController(t, nil)
	emit(Event{Kind: "phones", Phones: []Phone{{Key: "one", Name: "Phone 1"}}})
	emit(Event{Kind: "session_begin", Session: 1, PhoneKey: "one"})
	emit(Event{Kind: "session_status", Session: 1, State: "connected"})

	rev1 := controlSnapshot()
	rev2 := phonecontrol.CloneSnapshot(rev1)
	rev2.Revision = "rev-2"
	cmdID := strings.Repeat("a", 32)
	rev2.Ack = &phonecontrol.Ack{
		ID:      cmdID,
		Status:  "applied",
		Message: "Live settings requested.",
	}

	now := time.Now()
	emit(Event{
		Kind:    "phone_state",
		Session: 1,
		Connection: &DeviceConnection{
			Key:               "one",
			UpdatedAt:         now,
			Settings:          rev1,
			SettingsExpiresAt: now.Add(time.Minute),
			SettingsSupported: true,
		},
	})

	editor := phoneSettingsEditor{key: "one"}
	editor.load(c.Snapshot().Connections[0])
	if editor.snapshot == nil || editor.stale || editor.awaiting {
		t.Fatalf("unexpected initial editor state: %+v", editor)
	}

	// Queue cmdID through the real Controller command path.
	edit1 := Command{
		Action: "phone_settings",
		Value:  "one",
		Settings: &phonecontrol.Edit{
			BaseRevision: rev1.Revision,
			Changes:      map[string]json.RawMessage{"audio.fast_recovery": json.RawMessage("false")},
		},
	}
	if err := c.Command(edit1); err != nil {
		t.Fatalf("queue edit1: %v", err)
	}
	<-input
	editor.awaiting = true
	emit(Event{
		Kind:              "phone_settings_queued",
		Session:           1,
		PhoneKey:          "one",
		SettingsCommandID: cmdID,
	})

	// Phone acknowledges cmdID, but cached fields expire before the UI ticks.
	emit(Event{
		Kind:    "phone_state",
		Session: 1,
		Connection: &DeviceConnection{
			Key:               "one",
			UpdatedAt:         now,
			Settings:          rev2,
			SettingsExpiresAt: now.Add(-time.Second),
			SettingsSupported: true,
			SettingsCommandID: cmdID,
			SettingsPending:   false,
			SettingsMessage:   "Live settings requested.",
		},
	})

	expired := c.Snapshot().Connections[0]
	if expired.Settings != nil {
		t.Fatalf("expected expired snapshot fields to be stripped, got %+v", expired.Settings)
	}
	if expired.needsSettingsReload() {
		t.Fatal("expired acknowledged snapshot must not require Reload")
	}
	if editor.finishEdit(expired) {
		t.Fatal("finishEdit must wait for fresh snapshot fields before reloading")
	}
	if !editor.awaiting || editor.stale || editor.errorMessage != "" {
		t.Fatalf("expired acknowledged snapshot corrupted editor state: awaiting=%v stale=%v err=%q",
			editor.awaiting, editor.stale, editor.errorMessage)
	}

	// Next fresh snapshot completes the pending edit cleanly.
	emit(Event{
		Kind:    "phone_state",
		Session: 1,
		Connection: &DeviceConnection{
			Key:               "one",
			UpdatedAt:         now,
			Settings:          rev2,
			SettingsExpiresAt: now.Add(time.Minute),
			SettingsSupported: true,
			SettingsCommandID: cmdID,
			SettingsPending:   false,
			SettingsMessage:   "Live settings requested.",
		},
	})
	fresh := c.Snapshot().Connections[0]
	if !editor.finishEdit(fresh) {
		t.Fatal("expected finishEdit to reload once fresh acknowledged snapshot arrived")
	}
	editor.load(fresh)
	if editor.awaiting || editor.stale || editor.snapshot == nil || editor.snapshot.Revision != "rev-2" {
		t.Fatalf("unexpected post-reload editor state: %+v", editor)
	}

	// Contrast: a host-side timeout (no Ack on the phone snapshot) still requires Reload.
	edit2 := Command{
		Action: "phone_settings",
		Value:  "one",
		Settings: &phonecontrol.Edit{
			BaseRevision: rev2.Revision,
			Changes:      map[string]json.RawMessage{"audio.fast_recovery": json.RawMessage("true")},
		},
	}
	if err := c.Command(edit2); err != nil {
		t.Fatalf("queue edit2: %v", err)
	}
	<-input
	cmd2 := strings.Repeat("b", 32)
	editor.awaiting = true
	emit(Event{
		Kind:              "phone_settings_queued",
		Session:           1,
		PhoneKey:          "one",
		SettingsCommandID: cmd2,
	})
	emit(Event{
		Kind:    "phone_state",
		Session: 1,
		Connection: &DeviceConnection{
			Key:               "one",
			UpdatedAt:         now,
			Settings:          nil,
			SettingsSupported: true,
			SettingsCommandID: cmd2,
			SettingsPending:   false,
			SettingsMessage:   "The phone did not confirm the settings change.",
		},
	})
	timedOut := c.Snapshot().Connections[0]
	if !timedOut.needsSettingsReload() {
		t.Fatal("timed-out settings command must require Reload")
	}
	if editor.finishEdit(timedOut) {
		t.Fatal("timed-out settings command must not reload automatically")
	}
	if editor.awaiting || !editor.stale || editor.errorMessage != "The phone did not confirm the settings change." {
		t.Fatalf("unexpected timeout editor state: awaiting=%v stale=%v err=%q",
			editor.awaiting, editor.stale, editor.errorMessage)
	}
}
