package desktop

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/maskarauder/MicDrop/internal/phonecontrol"
)

func controlSnapshot() *phonecontrol.Snapshot {
	return &phonecontrol.Snapshot{Version: 1, Revision: strings.Repeat("a", 64), Enabled: true,
		Fields: []phonecontrol.Field{{Key: "audio.fast_recovery", Label: "Fast recovery", Group: "Audio", Kind: "bool", Value: json.RawMessage("true"), Effect: "next_connection"}}}
}

func TestPersistentConnectionsFollowIdentityAndPreservePausedRow(t *testing.T) {
	c, emit, _ := testController(t, nil)
	emit(Event{Kind: "phones", Phones: []Phone{{Name: "Pixel", Key: "pixel"}, {Name: "Other phone", Key: "other"}}})
	emit(Event{Kind: "session_begin", Session: 1, PhoneKey: "pixel"})
	emit(Event{Kind: "session_status", Session: 1, State: "connected"})
	rtt := 12.0
	row := DeviceConnection{Key: "pixel", UpdatedAt: time.Now(), MetricsAt: time.Now(), Metrics: ConnectionMetrics{RTTMS: &rtt}, Settings: controlSnapshot()}
	emit(Event{Kind: "phone_state", Session: 1, Connection: &row})
	c.Notices()
	snapshot := c.Snapshot()
	if len(snapshot.Connections) != 2 || snapshot.Connections[0].Key != "pixel" || snapshot.Connections[0].State != "connected" || snapshot.Connections[0].Name != "Pixel" {
		t.Fatal(snapshot.Connections)
	}
	// Incoming events and returned snapshots must not share mutable UI data.
	row.Settings.Fields[0].Value[0] = 'f'
	*snapshot.Connections[0].Metrics.RTTMS = 999
	snapshot.Connections[0].Settings.Fields[0].Value[0] = 'f'
	if got := c.Snapshot().Connections[0]; *got.Metrics.RTTMS != 12 || string(got.Settings.Fields[0].Value) != "true" {
		t.Fatal(got)
	}
	emit(Event{Kind: "session_end", Session: 1, Message: "receiver_pause"})
	if got := c.Snapshot().Connections[0]; got.Key != "pixel" || got.State != "paused" || got.SettingsPending {
		t.Fatal(got)
	}
	emit(Event{Kind: "phone_state", Session: 1, Connection: &row})
	if c.Snapshot().Connections[0].State != "paused" {
		t.Fatal("late report revived ended stream")
	}
	emit(Event{Kind: "phones", Phones: []Phone{{Name: "Other phone", Key: "other"}}})
	if got := c.Snapshot().Connections; len(got) != 1 || got[0].Key != "other" {
		t.Fatal("revoked phone retained", got)
	}
}

func TestRemovedPhoneDoesNotReturnWhileItsSessionEnds(t *testing.T) {
	for _, phonesFirst := range []bool{true, false} {
		t.Run(map[bool]string{true: "list first", false: "end first"}[phonesFirst], func(t *testing.T) {
			c, emit, _ := testController(t, nil)
			emit(Event{Kind: "phones", Phones: []Phone{{Name: "Alpha", Key: "alpha"}, {Name: "Beta", Key: "beta"}}})
			for i, key := range []string{"alpha", "beta"} {
				emit(Event{Kind: "session_begin", Session: uint64(i + 1), PhoneKey: key})
				emit(Event{Kind: "session_status", Session: uint64(i + 1), State: "connected"})
			}
			// Removing Alpha updates the list at once. Its session ends once its
			// media has closed, and can report once more before that.
			list := Event{Kind: "phones", Phones: []Phone{{Name: "Beta", Key: "beta"}}}
			end := Event{Kind: "session_end", Session: 1, Message: "device_revoked"}
			if phonesFirst {
				row := DeviceConnection{Key: "alpha", UpdatedAt: time.Now()}
				emit(list)
				emit(Event{Kind: "session_status", Session: 1, State: "connected"})
				emit(Event{Kind: "phone_state", Session: 1, Connection: &row})
				emit(Event{Kind: "phone_settings_error", Session: 1, PhoneKey: "alpha", Message: "late"})
				emit(end)
			} else {
				emit(end)
				emit(list)
			}
			snapshot := c.Snapshot()
			if len(snapshot.Connections) != 1 || snapshot.Connections[0].Key != "beta" || snapshot.Connections[0].State != "connected" {
				t.Fatalf("rows %+v, want Beta alone", snapshot.Connections)
			}
			if snapshot.Status != "Phone connected" || snapshot.PhoneKey != "beta" {
				t.Fatalf("status %q for %q, want Beta connected", snapshot.Status, snapshot.PhoneKey)
			}
			if err := c.Command(Command{Action: "device_audio", Value: "alpha", Audio: &DeviceAudioState{Muted: true}}); err == nil {
				t.Fatal("Mute was accepted for the removed phone")
			}
		})
	}
}

func TestRemovalBeforeSessionBegin(t *testing.T) {
	c, emit, _ := testController(t, nil)
	alpha := Phone{Key: "alpha", Name: "Alpha"}
	beta := Phone{Key: "beta", Name: "Beta"}
	both := Event{Kind: "phones", Phones: []Phone{alpha, beta}}
	emit(both)
	emit(Event{Kind: "session_begin", Session: 1, PhoneKey: beta.Key})
	emit(Event{Kind: "session_status", Session: 1, State: "connected"})
	c.Notices()
	emit(Event{Kind: "phones", Phones: []Phone{beta}})
	emit(Event{Kind: "message", Message: "Phone removed."})
	check := func() {
		t.Helper()
		s := c.Snapshot()
		if len(s.Connections) != 1 || s.Connections[0].Key != beta.Key || s.Session != 1 ||
			s.Status != "Phone connected" || s.Message != "Phone removed." || len(c.Notices()) != 0 {
			t.Fatalf("late session changed the desktop: %+v", s)
		}
		if err := c.Command(Command{Action: "device_audio", Value: alpha.Key, Audio: &DeviceAudioState{Muted: true}}); err == nil {
			t.Fatal("a removed phone still accepts audio commands")
		}
	}
	// The host reserved Alpha before removal, but its factory was delayed.
	emit(Event{Kind: "session_begin", Session: 2, PhoneKey: alpha.Key})
	check()
	emit(Event{Kind: "session_status", Session: 2, State: "connected"})
	emit(Event{Kind: "phone_state", Session: 2, Connection: &DeviceConnection{Key: alpha.Key}})
	check()
	emit(Event{Kind: "session_end", Session: 2, Message: "device_revoked"})
	check()
	emit(both)
	emit(Event{Kind: "session_begin", Session: 3, PhoneKey: alpha.Key})
	emit(Event{Kind: "session_status", Session: 3, State: "connected"})
	if s := c.Snapshot(); len(s.Connections) != 2 || s.Status != "2 phones connected" {
		t.Fatalf("new session after re-pair was dropped: %+v", s)
	}
}

func TestSessionBeforePhoneList(t *testing.T) {
	for _, loaded := range []bool{false, true} {
		c, emit, _ := testController(t, nil)
		if loaded {
			emit(Event{Kind: "phones"})
		}
		emit(Event{Kind: "session_begin", Session: 7, PhoneKey: "alpha"})
		if s := c.Snapshot(); !s.HasActiveSession() || (loaded && len(s.Connections) != 0) {
			t.Fatalf("loaded=%v: lost setup tracking or exposed an unlisted phone: %+v", loaded, s)
		}
		// A freshly approved phone can race the list update after approval.
		emit(Event{Kind: "phones", Phones: []Phone{{Key: "alpha", Name: "Alpha"}}})
		emit(Event{Kind: "session_status", Session: 7, State: "connected"})
		if s := c.Snapshot(); len(s.Connections) != 1 || s.Connections[0].Session != 7 ||
			s.Connections[0].State != "connected" || s.Connections[0].Name != "Alpha" {
			t.Fatalf("loaded=%v: missing approved connection: %+v", loaded, s)
		}
		emit(Event{Kind: "phones"})
		if s := c.Snapshot(); !s.HasActiveSession() || len(s.Connections) != 0 || s.PhoneKey != "" {
			t.Fatalf("lost cleanup tracking or retained removed phone: %+v", s)
		}
		emit(Event{Kind: "phones", Phones: []Phone{{Key: "alpha", Name: "Alpha again"}}})
		emit(Event{Kind: "session_status", Session: 7, State: "connected"})
		if s := c.Snapshot(); len(s.Connections) != 1 || s.Connections[0].Session != 0 || s.Connections[0].State != "disconnected" {
			t.Fatalf("re-pair brought a retiring session back: %+v", s)
		}
		emit(Event{Kind: "session_end", Session: 7, Message: "device_revoked"})
		if c.Snapshot().HasActiveSession() {
			t.Fatal("end did not clear cleanup tracking")
		}
	}
}

func TestStopKeepsUnlistedSessionGuardUntilCleanup(t *testing.T) {
	for _, scenario := range []string{"removed", "setup before list", "already ended"} {
		t.Run(scenario, func(t *testing.T) {
			cleanup := make(chan struct{})
			c, emit, _ := testController(t, cleanup)
			other := Phone{Key: "b", Name: "Beta"}
			if scenario == "setup before list" {
				emit(Event{Kind: "phones", Phones: []Phone{other}})
				emit(Event{Kind: "session_begin", Session: 1, PhoneKey: "a"})
			} else {
				emit(Event{Kind: "phones", Phones: []Phone{{Key: "a", Name: "Alpha"}, other}})
				emit(Event{Kind: "session_begin", Session: 1, PhoneKey: "a"})
				emit(Event{Kind: "session_status", Session: 1, State: "connected"})
				emit(Event{Kind: "phones", Phones: []Phone{other}})
				if scenario == "already ended" {
					emit(Event{Kind: "session_end", Session: 1, Message: "device_revoked"})
				}
			}
			before := c.Snapshot()
			done := c.Stop()
			during := c.Snapshot()
			close(cleanup)
			<-done
			want := scenario != "already ended"
			if before.Session != 0 || before.HasActiveSession() != want || during.Phase != "stopping" {
				t.Fatal("unexpected session setup or cleanup phase")
			}
			if during.HasActiveSession() != want {
				t.Errorf("update guard during Stop = %t, want %t", during.HasActiveSession(), want)
			}
			if len(during.Connections) != 1 || during.Connections[0].Key != other.Key || during.Connections[0].Session != 0 {
				t.Error("unlisted session appeared on a phone row")
			}
			if c.Snapshot().HasActiveSession() {
				t.Error("update guard survived backend cleanup")
			}
		})
	}
}

func TestRemovingAPausedPhoneClearsItsStatus(t *testing.T) {
	c, emit, _ := testController(t, nil)
	emit(Event{Kind: "phones", Phones: []Phone{{Name: "Alpha", Key: "alpha"}}})
	emit(Event{Kind: "session_begin", Session: 1, PhoneKey: "alpha"})
	emit(Event{Kind: "session_status", Session: 1, State: "connected"})
	emit(Event{Kind: "session_end", Session: 1, Message: "receiver_pause"})
	if s := c.Snapshot(); s.Status != "Phone paused" || s.PhoneKey != "alpha" {
		t.Fatalf("status %q for %q, want Alpha paused", s.Status, s.PhoneKey)
	}
	emit(Event{Kind: "phones"})
	if s := c.Snapshot(); len(s.Connections) != 0 || s.Status != "Ready for a paired phone" || s.PhoneKey != "" || s.SessionState != "" {
		t.Fatalf("after removing the paused phone: status %q for %q, %d rows", s.Status, s.PhoneKey, len(s.Connections))
	}
}

func TestNativeConnectingStateSuspendsOnlyThatPhonesEditor(t *testing.T) {
	for _, state := range []string{"new", "connecting"} {
		t.Run(state, func(t *testing.T) {
			c, emit, _ := testController(t, nil)
			emit(Event{Kind: "phones", Phones: []Phone{{Name: "Alpha", Key: "a"}, {Name: "Beta", Key: "b"}}})
			for i, key := range []string{"a", "b"} {
				id := uint64(i + 1)
				emit(Event{Kind: "session_begin", Session: id, PhoneKey: key})
				emit(Event{Kind: "session_status", Session: id, State: state})
				if s := c.Snapshot(); s.Connections[i].State != "connecting" || len(c.Notices()) != 0 {
					t.Fatal("initial setup looked like recovery")
				}
				emit(Event{Kind: "session_status", Session: id, State: "connected"})
				emit(Event{Kind: "phone_state", Session: id, Connection: &DeviceConnection{
					Key: key, UpdatedAt: time.Now(), Settings: controlSnapshot(),
				}})
				c.Notices()
			}
			// A poll can miss the disconnected state between connected and connecting.
			for range 2 {
				emit(Event{Kind: "session_status", Session: 1, State: state})
			}
			s := c.Snapshot()
			if s.Connections[0].State != "reconnecting" || s.Connections[1].State != "connected" ||
				s.SessionState != "connected" || s.PhoneKey != "b" || len(c.Notices()) != 0 {
				t.Errorf("wrong recovery state: %s, %s, active %q", s.Connections[0].State, s.Connections[1].State, s.PhoneKey)
			}
			edit := &phonecontrol.Edit{BaseRevision: controlSnapshot().Revision,
				Changes: map[string]json.RawMessage{"audio.fast_recovery": json.RawMessage("false")}}
			if c.Command(Command{Action: "phone_settings", Session: 1, Value: "a", Settings: edit}) == nil {
				t.Error("queued a new change during route setup")
			}
			if err := c.Command(Command{Action: "phone_settings", Session: 2, Value: "b", Settings: edit}); err != nil {
				t.Fatal("other phone was blocked", err)
			}
			for range 2 {
				emit(Event{Kind: "session_status", Session: 1, State: "connected"})
			}
			if notices := c.Notices(); len(notices) != 1 || notices[0].Title != "Connection restored" {
				t.Fatalf("restoration notices: %v", notices)
			}
			if err := c.Command(Command{Action: "phone_settings", Session: 1, Value: "a", Settings: edit}); err != nil {
				t.Fatal("edit after recovery", err)
			}
		})
	}
}

func TestSettingsDeadlineIsIndependentOfHeartbeatAndOtherPhones(t *testing.T) {
	c, emit, _ := testController(t, nil)
	emit(Event{Kind: "phones", Phones: []Phone{{Name: "A", Key: "a"}, {Name: "B", Key: "b"}}})
	now := time.Now()
	rtt := 12.0
	row := DeviceConnection{Key: "a", State: "connected", UpdatedAt: now.Add(-time.Second), SettingsSupported: true,
		Settings: controlSnapshot(), SettingsExpiresAt: now, MetricsAt: now, Metrics: ConnectionMetrics{RTTMS: &rtt}}
	if !phoneSettingsAvailable(row, now.Add(-time.Nanosecond)) || phoneSettingsAvailable(row, now) ||
		!strings.Contains(phoneSettingsUnavailableMessage(row, true, now), "Waiting for the phone to share") {
		t.Fatal("cached editor did not switch to waiting at the deadline")
	}
	for i, key := range []string{"a", "b"} {
		id := uint64(i + 1)
		emit(Event{Kind: "session_begin", Session: id, PhoneKey: key})
		emit(Event{Kind: "session_status", Session: id, State: "connected"})
		report := row
		report.Key = key
		if key == "b" {
			report.SettingsExpiresAt = now.Add(phonecontrol.CommandTimeout)
		}
		emit(Event{Kind: "phone_state", Session: id, Connection: &report})
	}
	if _, ok := c.reloadPhoneSettings("a"); ok {
		t.Fatal("reloaded expired settings")
	}
	if _, ok := c.reloadPhoneSettings("b"); !ok {
		t.Fatal("one expired phone prevented another from reloading")
	}
	row.SettingsCommandID, row.SettingsPending = strings.Repeat("a", 32), true
	emit(Event{Kind: "phone_state", Session: 1, Connection: &row})
	got := c.Snapshot().Connections[0]
	if got.Settings != nil || !got.SettingsPending || got.SettingsCommandID != row.SettingsCommandID || got.Metrics.RTTMS == nil {
		t.Fatal("expiry should hide only the fields and preserve the pending edit and metrics")
	}
}

func TestPhoneSettingsCommandRequiresFreshSelectedSessionAndCopiesPatch(t *testing.T) {
	c, emit, input := testController(t, nil)
	emit(Event{Kind: "phones", Phones: []Phone{{Name: "Pixel", Key: "pixel"}}})
	emit(Event{Kind: "session_begin", Session: 9, PhoneKey: "pixel"})
	emit(Event{Kind: "session_status", Session: 9, State: "connected"})
	row := DeviceConnection{Key: "pixel", UpdatedAt: time.Now(), Settings: controlSnapshot()}
	emit(Event{Kind: "phone_state", Session: 9, Connection: &row})
	edit := phonecontrol.Edit{BaseRevision: row.Settings.Revision, Changes: map[string]json.RawMessage{"audio.fast_recovery": json.RawMessage("false")}}
	if err := c.Command(Command{Action: "phone_settings", Value: "other", Settings: &edit}); err == nil {
		t.Fatal("wrong phone accepted")
	}
	if err := c.Command(Command{Action: "phone_settings", Value: "pixel", Session: 8, Settings: &edit}); err == nil {
		t.Fatal("editor from prior session accepted")
	}
	stale := edit
	stale.BaseRevision = strings.Repeat("b", 64)
	if err := c.Command(Command{Action: "phone_settings", Value: "pixel", Settings: &stale}); err == nil {
		t.Fatal("stale edit accepted")
	}
	if err := c.Command(Command{Action: "phone_settings", Value: "pixel", Settings: &edit}); err != nil {
		t.Fatal(err)
	}
	edit.Changes["audio.fast_recovery"][0] = 't'
	queued := <-input
	if queued.Session != 9 || string(queued.Settings.Changes["audio.fast_recovery"]) != "false" {
		t.Fatal(queued)
	}
	if !c.Snapshot().Connections[0].SettingsPending {
		t.Fatal("missing pending state")
	}
	// A watchdog snapshot taken before the host consumes the command must not
	// make the editor claim that an in-flight request has already failed.
	emit(Event{Kind: "phone_state", Session: 9, Connection: &row})
	if !c.Snapshot().Connections[0].SettingsPending {
		t.Fatal("old watchdog snapshot cleared queued command")
	}
	emit(Event{Kind: "phone_settings_queued", Session: 8, PhoneKey: "pixel"})
	emit(Event{Kind: "phone_state", Session: 9, Connection: &row})
	if !c.Snapshot().Connections[0].SettingsPending {
		t.Fatal("old queue acceptance cleared current command")
	}
	emit(Event{Kind: "phone_settings_queued", Session: 9, PhoneKey: "pixel"})
	if err := c.Command(Command{Action: "phone_settings", Value: "pixel", Settings: queued.Settings}); err == nil {
		t.Fatal("overlapping edit accepted")
	}
	emit(Event{Kind: "phone_settings_error", Session: 8, PhoneKey: "pixel", Message: "old error"})
	if !c.Snapshot().Connections[0].SettingsPending {
		t.Fatal("old session cleared pending change")
	}
	emit(Event{Kind: "phone_settings_error", Session: 9, PhoneKey: "pixel", Message: "Phone declined"})
	if got := c.Snapshot().Connections[0]; got.SettingsPending || got.SettingsMessage != "Phone declined" {
		t.Fatal(got)
	}
	if _, ok := c.reloadPhoneSettings("pixel"); !ok {
		t.Fatal("could not reload before checking stale presence and opt-out")
	}
	row.UpdatedAt = time.Now().Add(-11 * time.Second)
	emit(Event{Kind: "phone_state", Session: 9, Connection: &row})
	if err := c.Command(Command{Action: "phone_settings", Value: "pixel", Settings: queued.Settings}); err == nil {
		t.Fatal("stale phone presence accepted")
	}
	row.UpdatedAt = time.Now()
	row.Settings.Enabled = false
	emit(Event{Kind: "phone_state", Session: 9, Connection: &row})
	if err := c.Command(Command{Action: "phone_settings", Value: "pixel", Settings: queued.Settings}); err == nil {
		t.Fatal("phone opt-out ignored")
	}
	emit(Event{Kind: "session_end", Session: 9, Message: "receiver_pause"})
	if err := c.Command(Command{Action: "phone_settings", Value: "pixel", Settings: queued.Settings}); err == nil {
		t.Fatal("paused edit queued")
	}
	<-c.Stop()
	if got := c.Snapshot().Connections[0]; got.State != "disconnected" || got.SettingsPending {
		t.Fatal(got)
	}
}

func TestQueuedSettingsSurviveDelayedReportsAndReconnect(t *testing.T) {
	c, emit, input := testController(t, nil)
	emit(Event{Kind: "phones", Phones: []Phone{{Key: "one"}}})
	emit(Event{Kind: "session_begin", Session: 9, PhoneKey: "one"})
	emit(Event{Kind: "session_status", Session: 9, State: "connected"})
	old := DeviceConnection{Key: "one", UpdatedAt: time.Now(), Settings: controlSnapshot(),
		SettingsCommandID: strings.Repeat("a", 32), SettingsMessage: "Previous change applied."}
	old.Settings.Ack = &phonecontrol.Ack{ID: old.SettingsCommandID, Status: "applied", Message: old.SettingsMessage}
	emit(Event{Kind: "phone_state", Session: 9, Connection: &old})
	edit := Command{Action: "phone_settings", Value: "one", Settings: &phonecontrol.Edit{
		BaseRevision: old.Settings.Revision, Changes: map[string]json.RawMessage{"audio.fast_recovery": json.RawMessage("false")},
	}}
	submit := func() {
		t.Helper()
		if err := c.Command(edit); err != nil {
			t.Fatal(err)
		}
		<-input
	}
	checkWaiting := func() {
		t.Helper()
		if row := c.Snapshot().Connections[0]; !row.SettingsPending || row.SettingsMessage == old.SettingsMessage {
			t.Fatalf("unconfirmed command lost its pending state: %+v", row)
		}
		if err := c.Command(edit); err == nil {
			t.Fatal("accepted an overlapping edit")
		}
	}
	submit()
	emit(Event{Kind: "session_status", Session: 9, State: "checking"})
	emit(Event{Kind: "session_status", Session: 9, State: "connected"})
	checkWaiting()
	// The watchdog captured old before the host worker accepted the request,
	// but its buffered result reaches the controller after queue acceptance.
	id := strings.Repeat("b", 32)
	emit(Event{Kind: "phone_settings_queued", Session: 9, PhoneKey: "one", SettingsCommandID: id})
	emit(Event{Kind: "phone_state", Session: 9, Connection: &old})
	checkWaiting()

	current := old
	current.SettingsCommandID = id
	current.Settings = controlSnapshot()
	current.Settings.Ack = &phonecontrol.Ack{ID: id, Status: "rejected", Message: "Phone declined."}
	current.SettingsMessage = current.Settings.Ack.Message
	emit(Event{Kind: "phone_state", Session: 9, Connection: &current})
	emit(Event{Kind: "phone_state", Session: 9, Connection: &old})
	if row := c.Snapshot().Connections[0]; row.SettingsPending || row.SettingsMessage != current.SettingsMessage {
		t.Fatalf("lost the current reply: %+v", row)
	}

	// A failed submission has no new ID. A status poll can arrive before the UI draws the error.
	submit()
	emit(Event{Kind: "phone_settings_error", Session: 9, PhoneKey: "one", Message: "Reload first."})
	emit(Event{Kind: "phone_state", Session: 9, Connection: &current})
	if row := c.Snapshot().Connections[0]; row.SettingsPending || row.SettingsMessage != "Reload first." {
		t.Fatalf("lost the queue error: %+v", row)
	}
	if _, ok := c.reloadPhoneSettings("one"); !ok {
		t.Fatal("could not reload after the queue error")
	}
	submit()
	checkWaiting()
	emit(Event{Kind: "session_end", Session: 9, Message: "receiver_pause"})
	emit(Event{Kind: "session_begin", Session: 10, PhoneKey: "one", Resuming: true})
	emit(Event{Kind: "phone_settings_queued", Session: 9, PhoneKey: "one", SettingsCommandID: id})
	if row := c.Snapshot().Connections[0]; row.SettingsPending || row.SettingsCommandID != "" || row.SettingsMessage != "" {
		t.Fatalf("new session inherited the old edit: %+v", row)
	}
}

func twoPhonesWithPreviousReply(emit func(Event)) (DeviceConnection, Command) {
	emit(Event{Kind: "phones", Phones: []Phone{{Key: "one"}, {Key: "two"}}})
	row := DeviceConnection{Key: "one", UpdatedAt: time.Now(), Settings: controlSnapshot(),
		SettingsCommandID: strings.Repeat("a", 32), SettingsMessage: "Earlier change applied."}
	row.Settings.Ack = &phonecontrol.Ack{ID: row.SettingsCommandID, Status: "applied", Message: row.SettingsMessage}
	for i, key := range []string{"one", "two"} {
		session := uint64(i + 1)
		emit(Event{Kind: "session_begin", Session: session, PhoneKey: key})
		emit(Event{Kind: "session_status", Session: session, State: "connected"})
		report := row
		report.Key = key
		emit(Event{Kind: "phone_state", Session: session, Connection: &report})
	}
	edit := Command{Action: "phone_settings", Value: "one", Session: 1, Settings: &phonecontrol.Edit{
		BaseRevision: row.Settings.Revision, Changes: map[string]json.RawMessage{"audio.fast_recovery": json.RawMessage("false")},
	}}
	return row, edit
}

func TestPhoneEditorRetainsUnsentChangeUntilReload(t *testing.T) {
	c, emit, input := testController(t, nil)
	row, edit := twoPhonesWithPreviousReply(emit)
	const reason = "wait for the phone to reconnect before changing its settings"
	for attempt := range 2 {
		if err := c.Command(edit); err != nil {
			t.Fatal(err)
		}
		<-input
		// A failed submission has no ID. A later report can still carry
		// confirmation of the previous successful edit.
		emit(Event{Kind: "phone_settings_error", Session: 1, PhoneKey: "one", Message: reason})
		emit(Event{Kind: "phone_state", Session: 1, Connection: &row})
		if other, ok := c.reloadPhoneSettings("two"); !ok || other.queueErrorNeedsReload() {
			t.Fatal("queue failure affected a different phone")
		}
		reopen := func() (string, bool) {
			t.Helper()
			current := c.Snapshot().Connections[0]
			editor := phoneSettingsEditor{key: current.Key}
			editor.load(current)
			return editor.statusMessage(current, true, "")
		}
		if message, stale := reopen(); !stale || !strings.Contains(message, reason) || !strings.Contains(message, "Reload") {
			t.Errorf("attempt %d: reselecting the first phone hid the failure: %q stale=%t", attempt, message, stale)
		}
		if attempt == 0 {
			gap := row
			gap.Settings = nil
			emit(Event{Kind: "phone_state", Session: 1, Connection: &gap})
			if _, ok := c.reloadPhoneSettings("one"); ok {
				t.Fatal("missing report cleared the queue error")
			}
			emit(Event{Kind: "phone_state", Session: 1, Connection: &row})
			if message, stale := reopen(); !stale || !strings.Contains(message, reason) {
				t.Fatal("the error disappeared during a report gap", message)
			}
		}
		if err := c.Command(edit); err == nil || !strings.Contains(err.Error(), "reload") {
			t.Fatal("retry bypassed Reload after a host queue error", err)
		}
		if _, ok := c.reloadPhoneSettings("one"); !ok {
			t.Fatal("first phone could not reload")
		}
		emit(Event{Kind: "phone_state", Session: 1, Connection: &row})
		if message, stale := reopen(); stale || strings.Contains(message, reason) || message == row.SettingsMessage {
			t.Fatalf("Reload retained the failure or restored the earlier reply: %q stale=%t", message, stale)
		}
	}
}

func TestFullDesktopQueueKeepsUnsentEditOnItsPhoneUntilReload(t *testing.T) {
	c, emit, input := testController(t, nil)
	row, edit := twoPhonesWithPreviousReply(emit)
	for range cap(input) {
		if err := c.Command(Command{Action: "pair"}); err != nil {
			t.Fatal(err)
		}
	}
	before := c.Snapshot()
	if err := c.Command(edit); err == nil {
		t.Fatal("full queue accepted a settings edit")
	}
	for range cap(input) {
		if cmd := <-input; cmd.Action != "pair" {
			t.Fatal("unsent edit reached the host")
		}
	}
	after := c.Snapshot()
	if after.Revision == before.Revision || !after.Connections[0].queueErrorNeedsReload() {
		t.Error("the editor was not notified of the unsent change")
	}
	emit(Event{Kind: "phone_state", Session: 1, Connection: &row})
	first := c.Snapshot().Connections[0]
	editor := phoneSettingsEditor{key: first.Key}
	editor.load(first)
	message, stale := editor.statusMessage(first, true, "")
	if !stale || first.SettingsPending || first.settingsAcknowledged() || !strings.Contains(message, "Change not sent") {
		t.Errorf("reopening after a previous confirmation showed %q, stale=%t", message, stale)
	}
	other := edit
	other.Value, other.Session = "two", 2
	if err := c.Command(other); err != nil {
		t.Fatal("blocked an unrelated phone", err)
	}
	if sent := <-input; sent.Value != other.Value {
		t.Fatal("unexpected command target", sent.Value)
	}
	if err := c.Command(edit); err == nil || !strings.Contains(err.Error(), "reload") {
		t.Fatal("draining the command queue counted as Reload", err)
	}
	if _, ok := c.reloadPhoneSettings("one"); !ok {
		t.Fatal("could not reload the affected phone")
	}
	if err := c.Command(edit); err != nil {
		t.Fatal("explicit retry after Reload failed", err)
	}
	if sent := <-input; sent.Value != edit.Value || sent.Session != edit.Session || len(input) != 0 {
		t.Fatal("expected exactly one retry for the original session")
	}
}

func TestPhoneEditorDropsOldErrorWhenSessionChanges(t *testing.T) {
	editor := phoneSettingsEditor{session: 1, snapshot: controlSnapshot(), awaiting: true}
	row := DeviceConnection{Session: 1, Settings: controlSnapshot(), settingsQueueFailed: true, SettingsMessage: "Old session error."}
	editor.finishEdit(row)
	row = DeviceConnection{Session: 2, Settings: controlSnapshot()}
	if message, stale := editor.statusMessage(row, true, ""); !stale || !strings.Contains(message, "Reload") || strings.Contains(message, "Old session") {
		t.Fatalf("old error hid the new session: %q stale=%t", message, stale)
	}
}

func TestExplicitReloadBelongsToOnePhoneAndOneEdit(t *testing.T) {
	c, emit, input := testController(t, nil)
	emit(Event{Kind: "phones", Phones: []Phone{{Key: "one"}, {Key: "two"}}})
	row := DeviceConnection{Key: "one", UpdatedAt: time.Now(), Settings: controlSnapshot(),
		SettingsCommandID: strings.Repeat("b", 32)}
	row.Settings.Ack = &phonecontrol.Ack{ID: strings.Repeat("a", 32), Status: "applied", Message: "Old reply."}
	for i, key := range []string{"one", "two"} {
		session := uint64(i + 1)
		emit(Event{Kind: "session_begin", Session: session, PhoneKey: key})
		emit(Event{Kind: "session_status", Session: session, State: "connected"})
		report := row
		report.Key = key
		emit(Event{Kind: "phone_state", Session: session, Connection: &report})
	}
	edit := Command{Action: "phone_settings", Value: "one", Settings: &phonecontrol.Edit{
		BaseRevision: row.Settings.Revision, Changes: map[string]json.RawMessage{"audio.fast_recovery": json.RawMessage("false")},
	}}
	if _, ok := c.reloadPhoneSettings("two"); !ok {
		t.Fatal("second phone could not reload")
	}
	if err := c.Command(edit); err == nil || !strings.Contains(err.Error(), "reload") {
		t.Fatal("reloading another phone allowed an unconfirmed edit", err)
	}
	expired := row
	expired.Settings = nil
	emit(Event{Kind: "phone_state", Session: 1, Connection: &expired})
	if _, ok := c.reloadPhoneSettings("one"); ok {
		t.Fatal("a missing report counted as a reload")
	}
	emit(Event{Kind: "phone_state", Session: 1, Connection: &row})
	reloaded, ok := c.reloadPhoneSettings("one")
	if !ok || reloaded.needsSettingsReload() || reloaded.settingsAcknowledged() {
		t.Fatal("Reload must permit editing without acknowledging the old reply")
	}
	emit(Event{Kind: "phone_state", Session: 1, Connection: &row})
	if err := c.Command(edit); err != nil {
		t.Fatal("a subsequent report forgot Reload", err)
	}
	<-input
	if _, ok := c.reloadPhoneSettings("one"); ok {
		t.Fatal("reloaded while the next edit was pending")
	}
	row.SettingsCommandID = strings.Repeat("c", 32)
	emit(Event{Kind: "phone_settings_queued", Session: 1, PhoneKey: "one", SettingsCommandID: row.SettingsCommandID})
	emit(Event{Kind: "phone_state", Session: 1, Connection: &row})
	if err := c.Command(edit); err == nil || !strings.Contains(err.Error(), "reload") {
		t.Fatal("the next timeout inherited the previous Reload", err)
	}
}

func TestPhoneEditorRequiresReloadWhenTheFirstReplyArrivesAtTimeout(t *testing.T) {
	now := time.Now()
	snapshot := controlSnapshot()
	var state phonecontrol.State
	state.Receive(snapshot, now)
	edit := phonecontrol.Edit{BaseRevision: snapshot.Revision, Changes: map[string]json.RawMessage{
		"audio.fast_recovery": json.RawMessage("false"),
	}}
	id, err := state.Queue(edit, now)
	if err != nil {
		t.Fatal(err)
	}
	editor := phoneSettingsEditor{session: 9, snapshot: phonecontrol.CloneSnapshot(snapshot), awaiting: true}

	// No UI tick sees the timeout until the same report brings fresh fields and a late reply.
	at := now.Add(phonecontrol.CommandTimeout)
	snapshot.Ack = &phonecontrol.Ack{ID: id, Status: "applied", Message: "Saved."}
	state.Receive(snapshot, at)
	view, pending, message := state.View(at)
	row := DeviceConnection{Session: 9, Settings: view, SettingsPending: pending,
		SettingsCommandID: state.LastCommandID(), SettingsMessage: message}
	if view == nil || editor.finishEdit(row) || editor.awaiting || !editor.stale || !strings.Contains(editor.errorMessage, "Reload") {
		t.Fatal("late acknowledgment bypassed Reload or hid fresh settings")
	}
}

func TestPhoneEditorRequiresTheMatchingAcknowledgment(t *testing.T) {
	editor := phoneSettingsEditor{session: 9, awaiting: true}
	row := DeviceConnection{Session: 9, Settings: controlSnapshot(), SettingsPending: true, SettingsCommandID: strings.Repeat("b", 32)}
	row.Settings.Ack = &phonecontrol.Ack{ID: strings.Repeat("a", 32), Status: "applied", Message: "Earlier edit."}
	if editor.finishEdit(row) || !editor.awaiting || editor.stale {
		t.Fatal("an unrelated acknowledgment reloaded the pending editor")
	}
	row.SettingsPending = false
	row.SettingsMessage = "Confirmation timed out."
	if editor.finishEdit(row) || editor.awaiting || !editor.stale || editor.errorMessage != row.SettingsMessage {
		t.Fatal("a timeout with an older acknowledgment must require Reload")
	}
	row.Settings.Ack.ID = row.SettingsCommandID
	for _, status := range []string{"applied", "rejected"} {
		editor = phoneSettingsEditor{session: 9, awaiting: true}
		row.Settings.Ack.Status = status
		if !editor.finishEdit(row) || editor.awaiting || editor.stale {
			t.Fatalf("did not load the matching %s response", status)
		}
	}
}

func TestPhoneEditorStatusMessagePreservesValidationUntilStaleOrCleared(t *testing.T) {
	snap := controlSnapshot()
	editor := phoneSettingsEditor{
		session:           9,
		snapshot:          phonecontrol.CloneSnapshot(snap),
		validationMessage: "Enter a whole number within the displayed range.",
	}
	row := DeviceConnection{
		Session:           9,
		Settings:          snap,
		SettingsCommandID: strings.Repeat("a", 32),
		SettingsMessage:   "Earlier confirmation.",
	}
	row.Settings.Ack = &phonecontrol.Ack{ID: row.SettingsCommandID, Status: "applied", Message: row.SettingsMessage}

	msg, stale := editor.statusMessage(row, true, "")
	if stale || msg != editor.validationMessage {
		t.Fatalf("validation message lost on fresh snapshot: msg=%q stale=%v", msg, stale)
	}

	// Staleness from a concurrent phone edit must supersede local validation text
	// so the user knows why Apply is disabled and Reload is required.
	newer := phonecontrol.CloneSnapshot(snap)
	newer.Revision = strings.Repeat("b", 64)
	row.Settings = newer
	msg, stale = editor.statusMessage(row, true, "")
	if !stale || !strings.Contains(msg, "Reload") {
		t.Fatalf("stale snapshot did not override validation message: msg=%q stale=%v", msg, stale)
	}

	// Disabling computer control or losing availability also supersedes local validation.
	row.Settings = snap
	row.Settings.Enabled = false
	msg, _ = editor.statusMessage(row, true, "")
	if !strings.Contains(msg, "Allow computer to change phone settings") {
		t.Fatalf("opt-out did not override validation message: %q", msg)
	}
	msg, _ = editor.statusMessage(row, false, "Phone disconnected.")
	if msg != "Phone disconnected." {
		t.Fatalf("unavailability did not override validation message: %q", msg)
	}

	// Clearing validationMessage restores the acknowledged reply.
	row.Settings.Enabled = true
	editor.validationMessage = ""
	msg, stale = editor.statusMessage(row, true, "")
	if stale || msg != row.SettingsMessage {
		t.Fatalf("clearing validation message did not restore status: msg=%q stale=%v", msg, stale)
	}
}

func TestNewSessionWaitsForItsOwnPhoneReport(t *testing.T) {
	c, emit, _ := testController(t, nil)
	row := func(key string) DeviceConnection {
		t.Helper()
		for _, row := range c.Snapshot().Connections {
			if row.Key == key {
				return row
			}
		}
		t.Fatalf("no row for %s", key)
		return DeviceConnection{}
	}
	rtt := 12.0
	report := func(key string) *DeviceConnection {
		return &DeviceConnection{Key: key, UpdatedAt: time.Now(), MetricsAt: time.Now(), Metrics: ConnectionMetrics{RTTMS: &rtt},
			Settings: controlSnapshot(), SettingsExpiresAt: time.Now().Add(phonecontrol.CommandTimeout), SettingsSupported: true}
	}
	emit(Event{Kind: "phones", Phones: []Phone{{Name: "Pixel", Key: "pixel"}, {Name: "Other phone", Key: "other"}}})
	for i, key := range []string{"pixel", "other"} {
		emit(Event{Kind: "session_begin", Session: uint64(i + 1), PhoneKey: key})
		emit(Event{Kind: "session_status", Session: uint64(i + 1), State: "connected"})
		emit(Event{Kind: "phone_state", Session: uint64(i + 1), Connection: report(key)})
	}
	emit(Event{Kind: "device_audio", PhoneKey: "pixel", Audio: &DeviceAudioState{Muted: true}})
	// Pixel pauses and resumes at once. Its new session is connected before
	// its first report, and a late report from the old session follows.
	emit(Event{Kind: "session_end", Session: 1, Message: "receiver_pause"})
	emit(Event{Kind: "session_begin", Session: 3, PhoneKey: "pixel", Resuming: true})
	emit(Event{Kind: "session_status", Session: 3, State: "connected"})
	emit(Event{Kind: "phone_state", Session: 1, Connection: report("pixel")})
	pixel := row("pixel")
	if pixel.Session != 3 || pixel.Name != "Pixel" || !pixel.HostMuted || !pixel.SettingsSupported {
		t.Fatalf("the new session lost the phone's name, mute or settings support: %+v", pixel)
	}
	if pixel.Settings != nil || !pixel.SettingsExpiresAt.IsZero() || !pixel.UpdatedAt.IsZero() || !pixel.MetricsAt.IsZero() || pixel.Metrics.RTTMS != nil || phoneSettingsAvailable(pixel, time.Now()) {
		t.Fatalf("the new session shows the last one's report: %+v", pixel)
	}
	edit := phonecontrol.Edit{BaseRevision: controlSnapshot().Revision, Changes: map[string]json.RawMessage{"audio.fast_recovery": json.RawMessage("false")}}
	if err := c.Command(Command{Action: "phone_settings", Session: 3, Value: "pixel", Settings: &edit}); err == nil {
		t.Fatal("an edit was queued from the last session's settings")
	}
	if other := row("other"); other.Session != 2 || other.Settings == nil || other.Metrics.RTTMS == nil {
		t.Fatalf("the other phone lost its report: %+v", other)
	}
	emit(Event{Kind: "phone_state", Session: 3, Connection: report("pixel")})
	if err := c.Command(Command{Action: "phone_settings", Session: 3, Value: "pixel", Settings: &edit}); err != nil {
		t.Fatal(err)
	}
}
