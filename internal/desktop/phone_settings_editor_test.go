// SPDX-License-Identifier: MPL-2.0

package desktop

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/maskarauder/MicDrop/internal/phonecontrol"
)

func TestReadOnlyPhoneSettingsFollowReportsWithoutResettingAnEdit(t *testing.T) {
	row := DeviceConnection{Key: "one", Session: 1, Settings: controlSnapshot()}
	editor := phoneSettingsEditor{key: row.Key, group: "Audio", field: row.Settings.Fields[0].Key}
	editor.load(row)
	row.Settings.Revision = strings.Repeat("b", 64)
	if editor.refreshReadOnly(row) {
		t.Fatal("a concurrent change overwrote an editable draft")
	}
	row.Settings.Enabled = false
	if !editor.refreshReadOnly(row) || editor.snapshot.Enabled {
		t.Fatal("opt-out kept the editable snapshot")
	}
	if editor.refreshReadOnly(row) {
		t.Fatal("an unchanged read-only report rebuilt the controls")
	}
	row.Settings.Fields[0].Value = json.RawMessage("false")
	row.Settings.Revision = strings.Repeat("c", 64)
	if !editor.refreshReadOnly(row) || string(editor.snapshot.Fields[0].Value) != "false" ||
		editor.group != "Audio" || editor.field != row.Settings.Fields[0].Key {
		t.Fatal("read-only report lost its new value or the selected field")
	}
	row.Settings.Fields[0].Value = json.RawMessage("true")
	row.Settings.Enabled = true
	row.Settings.Revision = strings.Repeat("d", 64)
	if editor.refreshReadOnly(row) || string(editor.snapshot.Fields[0].Value) != "false" {
		t.Fatal("opt-in replaced the snapshot without Reload")
	}
	if msg, stale := editor.statusMessage(row, true, ""); !stale || !strings.Contains(msg, "Reload") {
		t.Fatalf("opt-in unlocked the editor without Reload: %q", msg)
	}
}

func TestReadOnlyPhoneSettingsKeepPendingAndUnconfirmedChanges(t *testing.T) {
	row := DeviceConnection{Key: "one", Session: 1, Settings: controlSnapshot(), SettingsPending: true, SettingsCommandID: strings.Repeat("a", 32)}
	editor := phoneSettingsEditor{key: row.Key}
	editor.load(row)
	row.Settings.Enabled = false
	row.Settings.Revision = strings.Repeat("b", 64)
	if editor.finishEdit(row) || !editor.refreshReadOnly(row) || !editor.awaiting {
		t.Fatal("read-only values settled a pending edit")
	}
	row.SettingsPending = false
	row.SettingsMessage = "The phone did not confirm the update. Reload its settings before trying again."
	row.Settings.Revision = strings.Repeat("c", 64)
	if editor.finishEdit(row) || !editor.refreshReadOnly(row) || !editor.stale || editor.errorMessage != row.SettingsMessage {
		t.Fatal("displaying the opt-out report cleared an unconfirmed change")
	}
	row.Settings.Revision = strings.Repeat("d", 64)
	row.Session++
	if editor.refreshReadOnly(row) {
		t.Fatal("a new session refreshed the old editor")
	}
}

func TestReadOnlyPhoneSettingsReturnAfterAnExpiredEdit(t *testing.T) {
	// The user returned to this row after timeout, while its fields were
	// absent. The phone's next report has computer changes turned off.
	row := DeviceConnection{Key: "one", Session: 1, SettingsCommandID: strings.Repeat("a", 32)}
	editor := phoneSettingsEditor{key: row.Key}
	editor.load(row)
	row.Settings = controlSnapshot()
	row.Settings.Enabled = false
	other := row
	other.Key = "two"
	if editor.refreshReadOnly(other) {
		t.Fatal("another phone populated the empty editor")
	}
	if editor.canLoadFirstReport(row) || !editor.refreshReadOnly(row) || editor.snapshot == nil || editor.snapshot.Enabled {
		t.Fatal("the first read-only report after timeout left the fields hidden")
	}
	if editor.refreshReadOnly(row) {
		t.Fatal("an unchanged report rebuilt the controls")
	}
	row.Settings.Enabled = true
	row.Settings.Revision = strings.Repeat("b", 64)
	if msg, stale := editor.statusMessage(row, true, ""); !stale || !strings.Contains(msg, "Reload") {
		t.Fatalf("the read-only report cleared the timeout: %q", msg)
	}
}

func TestReadOnlyPhoneSettingsExplainReloadAfterReconnect(t *testing.T) {
	c, emit, commands := testController(t, nil)
	emit(Event{Kind: "phones", Phones: []Phone{{Key: "one"}}})
	report := DeviceConnection{Key: "one", SettingsSupported: true, UpdatedAt: time.Now(), Settings: controlSnapshot()}
	report.Settings.Enabled = false
	emit(Event{Kind: "session_begin", Session: 1, PhoneKey: "one"})
	emit(Event{Kind: "session_status", Session: 1, State: "connected"})
	emit(Event{Kind: "phone_state", Session: 1, Connection: &report})
	editor := phoneSettingsEditor{key: "one"}
	editor.load(c.Snapshot().Connections[0])

	// The editor stays open across a pause. Its fields stay hidden until
	// Reload, even if the new session reports the same settings revision.
	emit(Event{Kind: "session_end", Session: 1, Message: "receiver_pause"})
	emit(Event{Kind: "session_begin", Session: 2, PhoneKey: "one", Resuming: true})
	emit(Event{Kind: "session_status", Session: 2, State: "connected"})
	row := c.Snapshot().Connections[0]
	wait := phoneSettingsUnavailableMessage(row, true, time.Now())
	if msg, _ := editor.statusMessage(row, wait == "", wait); !strings.Contains(msg, "Waiting") {
		t.Fatalf("before the new report: %q", msg)
	}
	emit(Event{Kind: "phone_state", Session: 2, Connection: &report})
	row = c.Snapshot().Connections[0]
	if !phoneSettingsAvailable(row, time.Now()) || editor.canLoadFirstReport(row) || editor.refreshReadOnly(row) {
		t.Fatal("expected fresh settings behind the previous session's editor")
	}
	if msg, stale := editor.statusMessage(row, true, ""); !stale || !strings.Contains(msg, "Reload") || !strings.Contains(msg, "read-only") {
		t.Errorf("reconnected read-only editor: %q, stale=%v", msg, stale)
	}
	row.SettingsPending = true
	if msg, _ := editor.statusMessage(row, true, ""); strings.Contains(msg, "Reload") {
		t.Errorf("suggested Reload while disabled: %q", msg)
	}
	row, ok := c.reloadPhoneSettings("one")
	if !ok || row.Session != 2 || row.Settings.Enabled || len(commands) != 0 {
		t.Fatal("Reload should only read the current session's settings")
	}
	editor.load(row)
	if msg, stale := editor.statusMessage(row, true, ""); stale || !strings.Contains(msg, "Allow computer") {
		t.Errorf("after read-only Reload: %q, stale=%v", msg, stale)
	}
}

func TestPhoneSettingsDraftAfterOptOut(t *testing.T) {
	for _, recovery := range []bool{false, true} {
		name := "between renders"
		if recovery {
			name = "during recovery"
		}
		t.Run(name, func(t *testing.T) {
			c, emit, commands := testController(t, nil)
			emit(Event{Kind: "phones", Phones: []Phone{{Key: "one"}}})
			emit(Event{Kind: "session_begin", Session: 1, PhoneKey: "one"})
			emit(Event{Kind: "session_status", Session: 1, State: "connected"})
			on := DeviceConnection{Key: "one", Settings: controlSnapshot(), UpdatedAt: time.Now()}
			report := func(row DeviceConnection) {
				emit(Event{Kind: "phone_state", Session: 1, Connection: &row})
			}
			report(on)
			editor := phoneSettingsEditor{key: on.Key}
			editor.load(c.Snapshot().Connections[0])
			key := editor.snapshot.Fields[0].Key
			draft := json.RawMessage("false")
			if recovery {
				emit(Event{Kind: "session_status", Session: 1, State: "checking"})
			}
			off := copyConnection(on)
			off.Settings.Enabled = false
			off.Settings.Revision = strings.Repeat("b", 64)
			report(off)
			if recovery && phoneSettingsAvailable(c.Snapshot().Connections[0], time.Now()) {
				t.Fatal("editor must remain hidden while recovering")
			}
			// No other field changed. The phone can send the original revision
			// again before the next usable desktop render.
			report(on)
			if recovery {
				emit(Event{Kind: "session_status", Session: 1, State: "connected"})
			}
			current := c.Snapshot().Connections[0]
			if msg, stale := editor.statusMessage(current, true, ""); !stale || !strings.Contains(msg, "Reload") {
				t.Errorf("old draft became editable again: %q", msg)
			}
			send := func() error {
				return c.applyPhoneDraft(&editor, key, draft)
			}
			// A click can reach the controller before the next UI update.
			if err := send(); err == nil || len(commands) != 0 {
				t.Fatal("Apply queued the draft from before opt-out")
			}
			if !editor.refreshReadOnly(current) || editor.refreshReadOnly(current) {
				t.Fatal("the editor should replace the old draft exactly once")
			}
			if _, stale := editor.statusMessage(current, true, ""); !stale || send() == nil || len(commands) != 0 {
				t.Fatal("refresh enabled Apply without Reload")
			}
			row, ok := c.reloadPhoneSettings(on.Key)
			if !ok {
				t.Fatal("Reload unavailable")
			}
			editor.load(row)
			if err := send(); err != nil || len(commands) != 1 {
				t.Fatal("fresh edit after Reload", err)
			}
		})
	}
}

func TestPhoneSettingsOptOutBetweenHostChecks(t *testing.T) {
	for _, duringDispatch := range []bool{false, true} {
		name := "open draft"
		if duringDispatch {
			name = "waiting for dispatch"
		}
		t.Run(name, func(t *testing.T) {
			c, emit, commands := testController(t, nil)
			emit(Event{Kind: "phones", Phones: []Phone{{Key: "one"}}})
			emit(Event{Kind: "session_begin", Session: 1, PhoneKey: "one"})
			emit(Event{Kind: "session_status", Session: 1, State: "connected"})
			var host phonecontrol.State
			now := time.Now()
			publish := func() DeviceConnection {
				settings, _, _ := host.View(now)
				row := DeviceConnection{Key: "one", Settings: settings, UpdatedAt: now}
				emit(Event{Kind: "phone_state", Session: 1, Connection: &row})
				return c.Snapshot().Connections[0]
			}
			on := controlSnapshot()
			host.Receive(on, now)
			editor := phoneSettingsEditor{key: "one"}
			editor.load(publish())
			apply := func() error {
				return c.applyPhoneDraft(&editor, on.Fields[0].Key, json.RawMessage("false"))
			}
			if duringDispatch {
				if err := apply(); err != nil {
					t.Fatal(err)
				}
			}
			// Two phone reports, one desktop sample. Everything including
			// the revision is back to its original value.
			off := phonecontrol.CloneSnapshot(on)
			off.Enabled, off.Revision = false, strings.Repeat("b", 64)
			host.Receive(off, now)
			host.Receive(on, now)
			if duringDispatch {
				if _, err := host.Queue(*(<-commands).Settings, now); err == nil || host.Command(now) != nil {
					t.Fatal("host sent the earlier edit after computer changes were re-enabled")
				}
				return
			}
			current := publish()
			if err := apply(); err == nil || len(commands) != 0 {
				t.Fatal("Apply accepted an old draft after the host saw an opt-out")
			}
			if !editor.refreshReadOnly(current) || !editor.stale || apply() == nil {
				t.Fatal("the editor did not replace the draft and require Reload")
			}
			row, ok := c.reloadPhoneSettings("one")
			if !ok {
				t.Fatal("Reload unavailable")
			}
			editor.load(row)
			if err := apply(); err != nil {
				t.Fatal(err)
			}
			if _, err := host.Queue(*(<-commands).Settings, now); err != nil {
				t.Fatal("the reloaded draft should reach the phone", err)
			}
		})
	}
}

func TestPhoneSettingsReplyDoesNotReloadAfterOptOut(t *testing.T) {
	for _, tc := range []struct {
		name                    string
		optOut, showOff, showOn bool
	}{
		{name: "ordinary reply"},
		{name: "off and on between samples", optOut: true},
		{name: "read-only reply before queue notification", optOut: true, showOff: true},
		{name: "opt-in before queue notification", optOut: true, showOn: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, emit, commands := testController(t, nil)
			emit(Event{Kind: "phones", Phones: []Phone{{Key: "one"}}})
			emit(Event{Kind: "session_begin", Session: 1, PhoneKey: "one"})
			emit(Event{Kind: "session_status", Session: 1, State: "connected"})
			var host phonecontrol.State
			now := time.Now()
			editor := phoneSettingsEditor{key: "one"}
			render := func() DeviceConnection {
				settings, pending, message := host.View(now)
				row := DeviceConnection{Key: "one", SettingsSupported: true, Settings: settings, UpdatedAt: now,
					SettingsCommandID: host.LastCommandID(), SettingsAckID: host.LastAckID(),
					SettingsPending: pending, SettingsMessage: message}
				emit(Event{Kind: "phone_state", Session: 1, Connection: &row})
				row = c.Snapshot().Connections[0]
				// Follow updatePhoneEditor on both native frontends.
				if editor.finishEdit(row) || editor.canLoadFirstReport(row) {
					editor.load(row)
				} else {
					editor.refreshReadOnly(row)
				}
				return row
			}
			on := controlSnapshot()
			host.Receive(on, now)
			render()
			apply := func(value string) error {
				return c.applyPhoneDraft(&editor, on.Fields[0].Key, json.RawMessage(value))
			}
			if err := apply("false"); err != nil {
				t.Fatal(err)
			}
			editor.awaiting = true
			id, err := host.Queue(*(<-commands).Settings, now)
			if err != nil {
				t.Fatal(err)
			}
			queued := Event{Kind: "phone_settings_queued", Session: 1, PhoneKey: "one", SettingsCommandID: id}
			// The watchdog can publish the new fields while the command
			// worker is still reporting the queued ID to the controller.
			if !tc.showOff && !tc.showOn {
				emit(queued)
			}
			ack := phonecontrol.Ack{ID: id, Status: "applied", Message: "Saved."}
			on.Fields[0].Value, on.Revision = json.RawMessage("false"), strings.Repeat("c", 64)
			if !tc.showOff {
				on.Ack = &ack
				host.Receive(on, now)
				on.Ack = nil
			}
			if tc.optOut {
				off := phonecontrol.CloneSnapshot(on)
				off.Enabled, off.Revision = false, strings.Repeat("b", 64)
				if tc.showOff {
					off.Ack = &ack
				}
				host.Receive(off, now)
				if tc.showOff {
					render()
				}
				host.Receive(on, now)
				if tc.showOn {
					render()
				}
			}
			if tc.showOff || tc.showOn {
				if !editor.awaiting || editor.snapshot.Enabled != tc.showOn {
					t.Fatal("the phone report settled the edit before the queue notification")
				}
				emit(queued)
			}
			row := render()
			if editor.awaiting || !row.settingsAcknowledged() || row.SettingsAckID != id {
				t.Fatal("lost a timely phone reply")
			}
			if tc.optOut {
				if msg, stale := editor.statusMessage(row, true, ""); !stale || !strings.Contains(msg, "Reload") {
					t.Errorf("reply bypassed Reload after opt-out: %q", msg)
				}
				if apply("true") == nil || len(commands) != 0 {
					t.Fatal("queued the next edit without Reload")
				}
				var ok bool
				if row, ok = c.reloadPhoneSettings("one"); !ok {
					t.Fatal("Reload unavailable")
				}
				editor.load(row)
			}
			if msg, stale := editor.statusMessage(row, true, ""); stale || msg != ack.Message {
				t.Errorf("expected the original acknowledgment, got %q", msg)
			}
			if err := apply("true"); err != nil {
				t.Fatal(err)
			}
			if _, err := host.Queue(*(<-commands).Settings, now); err != nil {
				t.Fatal("fresh edit", err)
			}
		})
	}
}

func TestPhoneSettingsDraftSurvivesRecoveryWithoutOptOut(t *testing.T) {
	c, emit, commands := testController(t, nil)
	emit(Event{Kind: "phones", Phones: []Phone{{Key: "one"}, {Key: "two"}}})
	emit(Event{Kind: "session_begin", Session: 1, PhoneKey: "one"})
	emit(Event{Kind: "session_status", Session: 1, State: "connected"})
	on := DeviceConnection{Key: "one", Settings: controlSnapshot(), UpdatedAt: time.Now()}
	report := Event{Kind: "phone_state", Session: 1, Connection: &on}
	emit(report)
	row, _ := deviceByKey(c.Snapshot(), "one")
	editor := phoneSettingsEditor{key: "one"}
	editor.load(row)
	emit(Event{Kind: "session_status", Session: 1, State: "checking"})
	emit(Event{Kind: "phone_state", Session: 1, Connection: &DeviceConnection{Key: "one"}})
	off := copyConnection(on)
	off.Settings.Enabled = false
	emit(Event{Kind: "phone_state", Session: 99, Connection: &off})
	emit(Event{Kind: "session_begin", Session: 2, PhoneKey: "two"})
	off.Key = "two"
	emit(Event{Kind: "phone_state", Session: 2, Connection: &off})
	emit(report)
	emit(Event{Kind: "session_status", Session: 1, State: "connected"})
	emit(report)
	current, _ := deviceByKey(c.Snapshot(), "one")
	if _, stale := editor.statusMessage(current, true, ""); stale || editor.refreshReadOnly(current) {
		t.Fatal("a temporary gap or another phone's opt-out discarded the draft")
	}
	if err := c.applyPhoneDraft(&editor, editor.snapshot.Fields[0].Key, json.RawMessage("false")); err != nil || len(commands) != 1 {
		t.Fatal("draft after recovery", err)
	}
}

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
	// The watchdog can replace that cached row before the editor runs.
	// Its next poll has the same reply, but the host already hid the fields.
	emit(Event{Kind: "phone_state", Session: 1, Connection: &DeviceConnection{
		Key: "one", UpdatedAt: now, SettingsSupported: true, SettingsCommandID: cmdID,
		SettingsAckID: cmdID, SettingsMessage: rev2.Ack.Message,
	}})
	expired = c.Snapshot().Connections[0]
	if expired.needsSettingsReload() || editor.finishEdit(expired) {
		t.Fatal("host expiry discarded the reply or reloaded the empty fields")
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
			SettingsAckID:     cmdID, // A previous reply cannot settle this timeout.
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
