package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/maskarauder/MicDrop/internal/desktop"
	"github.com/maskarauder/MicDrop/internal/diagnostics"
	"github.com/maskarauder/MicDrop/internal/phonecontrol"
	"github.com/maskarauder/MicDrop/internal/rtc"
	"github.com/maskarauder/MicDrop/internal/session"
)

func TestDesktopMetricsUsePhoneObservationsNotConfiguredBufferLatency(t *testing.T) {
	rtt, buffer, queue := 15.0, 60.0, 300.0
	now := time.Now()
	phone := &session.PhoneStatus{Client: "phone", UpdatedAt: now, ReportAt: now.Add(-time.Second), Report: &diagnostics.AndroidReport{
		Metrics: map[string]*float64{"rtt_ms": &rtt, "buffer_ms": &buffer}, Output: &diagnostics.Output{EstimatedQueueMS: &queue},
		Microphone: &diagnostics.Microphone{State: "muted"},
	}}
	view := desktopPhoneState(phone, &rtc.Status{Direction: "duplex", BridgeBufferFrames: 1056, BridgeMixRate: 48000})
	if view.Mode != "Duplex · microphone muted" || *view.Metrics.RTTMS != 15 || *view.Metrics.PlaybackBufferMS != 60 || *view.Metrics.OutputQueueMS != 300 || view.Metrics.JitterMS != nil || !view.MetricsAt.Equal(phone.ReportAt) {
		t.Fatal(view)
	}
	phone.Report = nil
	view = desktopPhoneState(phone, &rtc.Status{Direction: "phone_microphone", BridgeBufferFrames: 1056, BridgeMixRate: 48000})
	if view.Mode != "Phone microphone" || !view.MetricsAt.IsZero() || view.Metrics != (desktop.ConnectionMetrics{}) {
		t.Fatal("missing telemetry must stay unavailable", view)
	}
}

func mutedDuplexReport(t *testing.T, now time.Time) *diagnostics.AndroidReport {
	t.Helper()
	rtt, jitter, buffer, queue := 54.0, 6.0, 21.0, 13.0
	report := &diagnostics.AndroidReport{
		Sequence: 7, CapturedAt: now.Add(-time.Second), UptimeMS: 5000,
		State: "Connected", Direction: "duplex", MediaOutput: "running", Codec: "Opus", Path: "direct",
		LANRecovery: &diagnostics.LANRecovery{Phase: "settled", SignalingRoute: "wifi"},
		Metrics:     map[string]*float64{"rtt_ms": &rtt, "jitter_ms": &jitter, "buffer_ms": &buffer},
		Output: &diagnostics.Output{Backend: "webrtc_audiotrack", TrackGeneration: 1, SampleRateHz: 48000,
			Channels: 2, PerformanceMode: "none", TimestampAgeMS: &jitter, EstimatedQueueMS: &queue},
		Microphone: &diagnostics.Microphone{State: "muted", Route: "unavailable"},
	}
	if !report.Valid() {
		t.Fatal("expected a valid delayed phone report")
	}
	return report
}

func TestDesktopWaitsForPhoneMetricsFromTheRecoveredRoute(t *testing.T) {
	now := time.Now()
	report := mutedDuplexReport(t, now)
	phone := &session.PhoneStatus{
		Client: "phone", Session: 42, Report: report, ReportAt: now, UpdatedAt: now,
		ControlNegotiated: true, Control: &phonecontrol.Snapshot{}, Pending: true, HostDeafened: true,
	}
	status := &rtc.Status{State: "connected", Direction: "duplex", ICERestarts: 1, ICEGenerationCurrent: true}
	// A phone can send its pending report with the first poll after recovery.
	// Neither a recent arrival time nor a live settings update dates its media.
	row := desktopPhoneState(phone, status)
	if !row.MetricsAt.IsZero() || row.Metrics != (desktop.ConnectionMetrics{}) || row.Mode != desktop.ModeDuplex {
		t.Errorf("showed old route measurements or microphone state: %q, report time %v", row.Mode, row.MetricsAt)
	}
	if row.Key != phone.Client || row.Session != phone.Session || row.UpdatedAt != now || row.Settings != phone.Control ||
		!row.SettingsSupported || !row.SettingsPending || !row.HostDeafened {
		t.Error("a stale report hid current controls")
	}
	for _, tagged := range []bool{true, false} {
		if tagged {
			report.LANRecovery.Restarts = status.ICERestarts
		} else {
			report.LANRecovery = nil // Older phones need not include the restart count.
		}
		row = desktopPhoneState(phone, status)
		m := row.Metrics
		if row.MetricsAt != now || row.Mode != desktop.ModeDuplexMuted || m.RTTMS == nil || *m.RTTMS != 54 ||
			m.JitterMS == nil || *m.JitterMS != 6 || m.PlaybackBufferMS == nil || *m.PlaybackBufferMS != 21 ||
			m.OutputQueueMS == nil || *m.OutputQueueMS != 13 {
			t.Errorf("lost an available phone report, tagged=%v: %+v", tagged, row)
		}
	}
}

func TestDesktopWatchdogPublishesOneConsistentRoute(t *testing.T) {
	for _, pending := range []bool{false, true} {
		name := "phone_disabled_edits"
		if pending {
			name = "command_queued_after_sample"
		}
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				h := newDispatcherHarness(t, newDispatcherTestPeer(), nil)
				defer h.stop()
				settings, poll, _ := connectWithPhoneSettings(t, h)
				phone := h.host.PhoneStatus()
				phone.ReportAt, phone.Report = time.Now(), mutedDuplexReport(t, time.Now())
				entry := session.SessionStatus{Client: phone.Client, Session: phone.Session,
					Status: rtc.Status{State: "connected", Direction: "duplex", ICEGenerationCurrent: true}}
				h.ui.publishWatchdog(entry, phone)
				if row, _ := h.row(h.keyA); row.Mode != desktop.ModeDuplexMuted || row.Metrics.RTTMS == nil || row.Settings == nil || !row.Settings.Enabled {
					t.Fatal("missing initial report")
				}
				if !pending {
					entry.Status.State = "disconnected"
					h.ui.publishWatchdog(entry, phone)
					settings.Enabled = false
					poll()
				}
				// The new route is ready but the last telemetry still describes the old one.
				entry.Status.State, entry.Status.ICERestarts = "connected", 1
				sample := h.host.PhoneStatus()
				sample.ReportAt, sample.Report = phone.ReportAt, phone.Report
				var id string
				if pending {
					// The watchdog can miss the disconnect. The worker accepts an
					// edit after sampling but before the stream loop delivers it.
					err := h.controller.Command(desktop.Command{Action: "phone_settings", Value: h.keyA, Session: phone.Session,
						Settings: &phonecontrol.Edit{BaseRevision: settings.Revision, Changes: map[string]json.RawMessage{"audio.fast_recovery": json.RawMessage("false")}}})
					if err != nil {
						t.Fatal(err)
					}
					synctest.Wait()
					row, _ := h.row(h.keyA)
					id = row.SettingsCommandID
					if id == "" || !row.SettingsPending {
						t.Fatal("expected the new command to be in flight")
					}
				}
				// The UI can draw after any callback returns.
				view := &desktopStream{Emit: func(e desktop.Event) {
					h.ui.emit(e)
					row, _ := h.row(h.keyA)
					if row.State == "connected" && (row.Mode != desktop.ModeDuplex || !row.MetricsAt.IsZero() || row.Metrics.RTTMS != nil) {
						t.Errorf("new route showed previous media: %q, RTT present=%t", row.Mode, row.Metrics.RTTMS != nil)
					}
					if row.State == "connected" && !pending && (row.Settings == nil || row.Settings.Enabled) {
						t.Error("restored editing after the phone disabled changes")
					}
				}}
				view.publishWatchdog(entry, sample)
				row, _ := h.row(h.keyA)
				if row.State != "connected" || row.SettingsPending != pending || row.SettingsCommandID != id {
					t.Fatal("lost connection or command state")
				}
				if pending {
					update := poll()
					if update == nil || update.ID != id {
						t.Fatal("command did not reach the phone")
					}
					settings.Ack = &phonecontrol.Ack{ID: id, Status: "applied", Message: "Saved."}
					settings.Revision = strings.Repeat("b", 64)
					settings.Fields[0].Value = json.RawMessage("false")
					poll()
					current := h.host.PhoneStatus()
					current.ReportAt, current.Report = time.Now(), mutedDuplexReport(t, time.Now())
					current.Report.LANRecovery.Restarts = 1
					h.ui.publishWatchdog(entry, current)
					h.ui.publishWatchdog(entry, sample)
					row, _ := h.row(h.keyA)
					if row.SettingsPending || row.SettingsAckID != id || row.Settings == nil || row.Settings.Revision != settings.Revision || row.MetricsAt.IsZero() {
						t.Fatal("delayed report replaced the current confirmation or media")
					}
				}
			})
		})
	}
}

func TestDesktopPhoneMicrophoneStateComesFromReport(t *testing.T) {
	now := time.Now()
	mic := &diagnostics.Microphone{}
	phone := &session.PhoneStatus{ReportAt: now, Report: &diagnostics.AndroidReport{Microphone: mic}}
	for _, tc := range []struct{ direction, state, mode string }{
		{"phone_microphone", "muted", "Phone microphone · microphone muted"},
		{"phone_microphone", "waiting", "Phone microphone · microphone waiting"},
		{"phone_microphone", "running", "Phone microphone"},
		{"duplex", "muted", "Duplex · microphone muted"},
		{"duplex", "waiting", "Duplex · microphone waiting"},
		{"duplex", "running", "Duplex"},
		{"desktop_playback", "muted", "Desktop playback"},
	} {
		mic.State = tc.state
		for _, muted := range []bool{false, true} {
			phone.HostMuted = muted
			view := desktopPhoneState(phone, &rtc.Status{Direction: tc.direction, MicrophoneMuted: muted})
			if view.Mode != tc.mode || view.HostMuted != muted || !view.MetricsAt.Equal(now) {
				t.Errorf("%s, phone %s, host mute %v: %+v", tc.direction, tc.state, muted, view)
			}
		}
	}
}

func TestDesktopRowCarriesTheOffersSettingsCapability(t *testing.T) {
	key := strings.Repeat("b", 64)
	manager := resetTestManager(t, &resetTestStore{data: resetTestState(strings.Repeat("a", 64), key)})
	for _, negotiated := range []bool{false, true} {
		host, err := session.NewPairedHost(resetTestAuthority{manager}, func(time.Time, session.OfferOptions) (session.Resources, error) {
			return session.Resources{ID: 7, Peer: &resetTestPeer{}}, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("POST", "https://192.168.1.2/offer", strings.NewReader(`{"version":3}`))
		r.Header.Set("X-Test-Key", key)
		if negotiated {
			r.Header.Set(phonecontrol.Header, "1")
		}
		w := httptest.NewRecorder()
		host.ServeHTTP(w, r)
		phone := host.PhoneStatus()
		host.Close("test_complete")
		if w.Code != 200 || phone == nil {
			t.Fatal(negotiated, w.Code, w.Body.String())
		}
		// Before any snapshot, only the flag tells an older phone apart.
		if row := desktopPhoneState(phone, nil); row.Key != key || row.Settings != nil || row.SettingsSupported != negotiated {
			t.Fatal(negotiated, row)
		}
	}
	snapshot := &phonecontrol.Snapshot{Version: phonecontrol.Version, Revision: strings.Repeat("a", 64)}
	row := desktopPhoneState(&session.PhoneStatus{Client: "phone", Control: snapshot, ControlNegotiated: true, Pending: true, Message: "Setting applied on the phone."}, nil)
	if row.Settings != snapshot || !row.SettingsSupported || !row.SettingsPending || row.SettingsMessage != "Setting applied on the phone." {
		t.Fatal(row)
	}
}

func TestDesktopWaitsForTheCurrentMediaRouteBeforeRestoring(t *testing.T) {
	h := newDispatcherHarness(t, newDispatcherTestPeer(), nil)
	defer h.stop()
	settings, _, _ := connectWithPhoneSettings(t, h)
	phone := h.host.PhoneStatus()
	row := desktopPhoneState(phone, nil)
	h.ui.emit(desktop.Event{Kind: "phone_state", Session: phone.Session, PhoneKey: phone.Client, Connection: &row})
	show := func(status rtc.Status, wantState, notice string) {
		t.Helper()
		h.ui.emit(desktopSessionStatus(session.SessionStatus{Client: phone.Client, Session: phone.Session, Status: status}))
		got, _ := h.row(phone.Client)
		notices := h.controller.Notices()
		if got.State != wantState || (notice == "" && len(notices) != 0) ||
			(notice != "" && (len(notices) != 1 || notices[0].Title != notice)) {
			t.Fatalf("got state %q, notices %v, want %q, %q", got.State, notices, wantState, notice)
		}
	}
	status := rtc.Status{State: "connected", ContinuousICE: &rtc.ContinuousStatus{}}
	show(status, "connected", "Phone connected")
	show(rtc.Status{State: "disconnected"}, "reconnecting", "")
	status.ICERestarts, status.RecoveryPending = 1, true
	show(status, "reconnecting", "")
	status.RecoveryPending = false // The old selected pair still looks connected.
	show(status, "reconnecting", "")
	edit := desktop.Command{Action: "phone_settings", Session: phone.Session, Value: phone.Client,
		Settings: &phonecontrol.Edit{BaseRevision: settings.Revision, Changes: map[string]json.RawMessage{"audio.fast_recovery": json.RawMessage("false")}}}
	if h.controller.Command(edit) == nil {
		t.Fatal("settings became editable before the new route was ready")
	}
	status.ICEGenerationCurrent = true
	show(status, "connected", "Connection restored")
	show(status, "connected", "")
	if err := h.controller.Command(edit); err != nil {
		t.Fatalf("settings stayed unavailable after recovery: %v", err)
	}
}

func TestDesktopRestartWithoutContinuousICEWaitsOnlyForAnswer(t *testing.T) {
	entry := session.SessionStatus{Status: rtc.Status{State: "connected", ICERestarts: 1, RecoveryPending: true}}
	if got := desktopSessionStatus(entry).State; got != "checking" {
		t.Fatalf("pending restart shown as %q", got)
	}
	entry.Status.RecoveryPending = false
	if got := desktopSessionStatus(entry).State; got != "connected" {
		t.Fatalf("legacy restart required an unavailable generation flag: %q", got)
	}
}

// The editor can stay open across Stop and Start. The same phone can send
// the same settings revision to both listeners, so only the session ID
// distinguishes a draft left over from the earlier connection.
func TestDesktopSettingsDoNotCrossHostRestarts(t *testing.T) {
	first := newDispatcherHarness(t, newDispatcherTestPeer(), nil)
	t.Cleanup(first.stop)
	settings, _, _ := connectWithPhoneSettings(t, first)
	old := first.host.PhoneStatus().Session
	first.stop()

	second := newDispatcherHarness(t, newDispatcherTestPeer(), nil)
	defer second.stop()
	_, poll, _ := connectWithPhoneSettings(t, second)
	second.triggerCheck(nil)
	current := second.waitRow(second.keyA, func(row desktop.DeviceConnection) bool { return row.Settings != nil }).Session
	command := desktop.Command{Action: "phone_settings", Value: second.keyA, Session: old, Settings: &phonecontrol.Edit{
		BaseRevision: settings.Revision, Changes: map[string]json.RawMessage{"audio.fast_recovery": json.RawMessage("false")},
	}}
	if err := second.controller.Command(command); err == nil {
		t.Fatalf("accepted a previous host's edit: old session %d, current session %d", old, current)
	}
	if _, err := second.host.QueuePhoneSettings(second.keyA, old, *command.Settings); err == nil {
		t.Fatal("host queued a draft from its predecessor")
	}
	command.Session = current
	if err := second.controller.Command(command); err != nil {
		t.Fatalf("freshly reloaded edit rejected: %v", err)
	}
	queued := second.waitRow(second.keyA, func(row desktop.DeviceConnection) bool { return row.SettingsCommandID != "" })
	if update := poll(); update == nil || update.ID != queued.SettingsCommandID {
		t.Fatal("freshly reloaded edit did not reach the new session")
	}
}

func connectWithPhoneSettings(t *testing.T, h *dispatcherHarness) (*phonecontrol.Snapshot, func() *phonecontrol.Update, string) {
	t.Helper()
	r := httptest.NewRequest("POST", "https://paired.test/offer", strings.NewReader(testDuplexOfferBody))
	r.Header.Set("X-Test-Key", h.keyA)
	r.Header.Set(phonecontrol.Header, "1")
	w := httptest.NewRecorder()
	h.host.ServeHTTP(w, r)
	var offer struct{ Session string }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &offer) != nil {
		t.Fatal("offer", w.Code)
	}
	if result := h.do(h.keyA, "/answer", offer.Session, `{"version":3,"sdp":"answer"}`); result.Code != 200 {
		t.Fatal("answer", result.Code)
	}
	settings := &phonecontrol.Snapshot{Version: 1, Enabled: true, Revision: strings.Repeat("a", 64),
		Fields: []phonecontrol.Field{{Key: "audio.fast_recovery", Label: "Fast recovery", Group: "Audio", Kind: "bool", Value: json.RawMessage("true"), Effect: "next_connection"}}}
	poll := func() *phonecontrol.Update {
		t.Helper()
		body, err := json.Marshal(map[string]any{"version": 3, "phone_control": settings})
		if err != nil {
			t.Fatal(err)
		}
		result := h.do(h.keyA, "/status", offer.Session, string(body))
		var reply struct {
			Update *phonecontrol.Update `json:"phone_control_command"`
		}
		if result.Code != 200 || json.Unmarshal(result.Body.Bytes(), &reply) != nil {
			t.Fatal("status", result.Code)
		}
		return reply.Update
	}
	poll()
	return settings, poll, offer.Session
}

func TestDesktopExpiresCachedSettingsBetweenHostChecks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := newDispatcherHarness(t, newDispatcherTestPeer(), nil)
		defer h.stop()
		settings, poll, token := connectWithPhoneSettings(t, h)
		// A heartbeat without phone_control keeps the session alive.
		time.Sleep(phonecontrol.CommandTimeout - time.Second)
		r := httptest.NewRequest("GET", "https://paired.test/status", nil)
		r.Header.Set("X-Test-Key", h.keyA)
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		h.host.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatal("heartbeat", w.Code)
		}
		publish := func() {
			h.triggerCheck(nil)
			synctest.Wait()
		}
		publish()
		row, ok := h.row(h.keyA)
		if !ok || row.State != "connected" || row.Settings == nil || !row.UpdatedAt.Equal(time.Now()) {
			t.Fatal("expected fresh heartbeat with the original settings", row)
		}
		command := desktop.Command{Action: "phone_settings", Session: row.Session, Value: h.keyA,
			Settings: &phonecontrol.Edit{BaseRevision: settings.Revision, Changes: map[string]json.RawMessage{"audio.fast_recovery": json.RawMessage("false")}}}

		time.Sleep(time.Second) // No further watchdog event at the deadline.
		if row, _ := h.row(h.keyA); row.Settings != nil || row.State != "connected" {
			t.Error("expired fields remained visible on a healthy connection")
		}
		if err := h.controller.Command(command); err == nil {
			t.Fatal("desktop sent an edit based on expired settings")
		}
		poll() // A new snapshot at the same revision restores editing.
		publish()
		if err := h.controller.Command(command); err != nil {
			t.Fatal("fresh fields rejected", err)
		}
		synctest.Wait()
		update := poll()
		if update == nil || update.BaseRevision != settings.Revision {
			t.Fatal("fresh edit did not reach the phone")
		}

		// The next watchdog poll can miss every copy of the timely reply
		// before the host drops the fields. Only the result should survive.
		settings.Ack = &phonecontrol.Ack{ID: update.ID, Status: "applied", Message: "Saved."}
		settings.Revision = strings.Repeat("b", 64)
		settings.Fields[0].Value = json.RawMessage("false")
		poll()
		time.Sleep(phonecontrol.CommandTimeout)
		publish()
		expired, ok := h.row(h.keyA)
		if !ok || expired.Settings != nil || expired.SettingsPending || expired.SettingsCommandID != update.ID ||
			expired.SettingsAckID != update.ID || expired.SettingsMessage != settings.Ack.Message {
			t.Fatal("host poll lost the reply or exposed expired fields", expired)
		}
		settings.Ack = nil
		poll()
		publish()
		fresh, _ := h.row(h.keyA)
		if fresh.Settings == nil || fresh.Settings.Ack == nil || fresh.Settings.Ack.ID != update.ID || fresh.Settings.Revision != settings.Revision {
			t.Fatal("current settings lost the earlier reply", fresh)
		}
		command.Settings.BaseRevision = settings.Revision
		command.Settings.Changes["audio.fast_recovery"] = json.RawMessage("true")
		if err := h.controller.Command(command); err != nil {
			t.Fatal("the previous result blocked the next change", err)
		}
		synctest.Wait()
		publish()
		if next, _ := h.row(h.keyA); !next.SettingsPending || next.SettingsAckID != "" || next.SettingsCommandID == update.ID {
			t.Fatal("the next edit inherited the previous reply", next)
		}
	})
}

func TestDesktopSettingsKeepTheHostCommandIDAcrossDelayedStatus(t *testing.T) {
	h := newDispatcherHarness(t, newDispatcherTestPeer(), nil)
	defer h.stop()
	settings, poll, _ := connectWithPhoneSettings(t, h)
	old := desktopPhoneState(h.host.PhoneStatus(), nil)
	h.ui.emit(desktop.Event{Kind: "session_status", Session: old.Session, State: "connected"})
	delayed := desktop.Event{Kind: "phone_state", Session: old.Session, Connection: &old}
	h.ui.emit(delayed)
	err := h.controller.Command(desktop.Command{Action: "phone_settings", Value: h.keyA, Session: old.Session, Settings: &phonecontrol.Edit{
		BaseRevision: settings.Revision, Changes: map[string]json.RawMessage{"audio.fast_recovery": json.RawMessage("false")},
	}})
	if err != nil {
		t.Fatal(err)
	}
	queued := h.waitRow(h.keyA, func(row desktop.DeviceConnection) bool { return row.SettingsCommandID != "" })
	h.ui.emit(delayed)
	if row, _ := h.row(h.keyA); !row.SettingsPending {
		t.Fatal("status captured before queue acceptance cleared the edit")
	}
	update := poll()
	if update == nil || update.ID != queued.SettingsCommandID {
		t.Fatal("the desktop and phone received different command IDs")
	}
	settings.Ack = &phonecontrol.Ack{ID: update.ID, Status: "applied", Message: "Saved for the next connection."}
	settings.Revision = strings.Repeat("b", 64)
	settings.Fields[0].Value = json.RawMessage("false")
	if poll() != nil {
		t.Fatal("confirmed command was sent again")
	}
	h.triggerCheck(nil)
	row := h.waitRow(h.keyA, func(row desktop.DeviceConnection) bool { return !row.SettingsPending })
	if row.SettingsCommandID != update.ID || row.SettingsMessage != settings.Ack.Message || row.Settings.Revision != settings.Revision {
		t.Fatal("the matching response did not reach the editor")
	}

	// Only the next report needs to carry the acknowledgment. A subsequent
	// settings refresh must not make the confirmed edit look like a timeout.
	settings.Ack = nil
	settings.Revision = strings.Repeat("c", 64)
	poll()
	fresh := desktopPhoneState(h.host.PhoneStatus(), nil)
	h.ui.emit(desktop.Event{Kind: "phone_state", Session: old.Session, Connection: &fresh})
	err = h.controller.Command(desktop.Command{Action: "phone_settings", Value: h.keyA, Session: old.Session, Settings: &phonecontrol.Edit{
		BaseRevision: settings.Revision, Changes: map[string]json.RawMessage{"audio.fast_recovery": json.RawMessage("true")},
	}})
	if err != nil {
		t.Fatalf("confirmed edit blocked the next change: %v", err)
	}
	next := h.waitRow(h.keyA, func(row desktop.DeviceConnection) bool {
		return row.SettingsCommandID != "" && row.SettingsCommandID != update.ID
	})
	if cmd := poll(); cmd == nil || cmd.ID != next.SettingsCommandID || cmd.BaseRevision != settings.Revision {
		t.Fatal("the next change did not reach the phone with the refreshed revision")
	}
}

func TestSessionBeginForwardsOnlyTheHostsResumeLabel(t *testing.T) {
	key := strings.Repeat("b", 64)
	manager := resetTestManager(t, &resetTestStore{data: resetTestState(strings.Repeat("a", 64), key)})
	for _, tc := range []struct{ resume, reason, want string }{
		{"", "", ""}, {"1", "", ""}, {"1", "manual", "manual"}, {"1", "automatic", "automatic"},
		{"1", "focus_regain", "focus_regain"}, {"1", "accessory", ""},
	} {
		var begun desktop.Event
		host, err := session.NewPairedHost(resetTestAuthority{manager}, func(_ time.Time, offer session.OfferOptions) (session.Resources, error) {
			begun = desktopSessionBegin(offer)
			return session.Resources{Peer: &resetTestPeer{}}, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("POST", "https://192.168.1.2/offer", strings.NewReader(`{"version":3}`))
		r.Header.Set("X-Test-Key", key)
		if tc.resume != "" {
			r.Header.Set("X-MicDrop-Session-Resume", tc.resume)
		}
		if tc.reason != "" {
			r.Header.Set("X-MicDrop-Session-Resume-Reason", tc.reason)
		}
		w := httptest.NewRecorder()
		host.ServeHTTP(w, r)
		host.Close("test_complete")
		if w.Code != 200 || begun.Kind != "session_begin" || begun.Session == 0 || begun.PhoneKey != key ||
			begun.Resuming != (tc.resume == "1") || begun.ResumeReason != tc.want {
			t.Fatal(tc, w.Code, w.Body.String(), begun)
		}
	}
}

// The phone only learns "HTTP 500" and sends its owner to the desktop app, so
// the desktop has to show the cause the host already knows.
func TestDesktopSaysWhyASessionCouldNotStart(t *testing.T) {
	key := strings.Repeat("b", 64)
	manager := resetTestManager(t, &resetTestStore{data: resetTestState(strings.Repeat("a", 64), key)})
	cause := desktop.ValidateDevices(desktop.Settings{CaptureDevice: "unplugged"}, []desktop.AudioDevice{{ID: "speakers", Default: true}})
	if cause == nil {
		t.Fatal("a missing endpoint passed validation")
	}
	ended, answered := make(chan struct{}), make(chan int, 1)
	controller := desktop.NewController(desktop.Backend{Run: func(ctx context.Context, _ desktop.Settings, _ <-chan desktop.Command, emit func(desktop.Event)) error {
		host, err := session.NewPairedHost(resetTestAuthority{manager}, func(_ time.Time, offer session.OfferOptions) (session.Resources, error) {
			begun := desktopSessionBegin(offer)
			emit(begun)
			return session.Resources{ID: begun.Session, End: func(reason string, _ error, finalStatus *rtc.Status) {
				for _, event := range desktopSessionEnd(begun.Session, reason, cause, finalStatus) {
					emit(event)
				}
				close(ended)
			}}, cause
		})
		if err != nil {
			return err
		}
		emit(desktop.Event{Kind: "ready"})
		answered <- resetTestOffer(host, key).Code
		<-ctx.Done()
		host.Close("host_stopped")
		return nil
	}})
	if err := controller.Start(desktop.Defaults()); err != nil {
		t.Fatal(err)
	}
	defer func() { <-controller.Stop() }()
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("the failed session never ended")
	}
	state := controller.Snapshot()
	if code := <-answered; code != 500 || state.Phase != "ready" || state.Status != "Ready for a paired phone" ||
		!strings.Contains(state.Message, "Desktop audio source") || !strings.Contains(state.Message, "Stop host") ||
		!strings.Contains(state.Message, "Audio") || !strings.Contains(state.Message, "Refresh devices") {
		t.Fatal(code, state.Phase, state.Status, state.Message)
	}
}

// A computer output can fail mid-stream while the transport is still connected.
// The watchdog only sends the failed phone's last status through the end callback.
func TestDesktopIdentifiesCaptureFailureDuringPlayback(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		peer := newDispatcherTestPeer()
		h := newDispatcherHarness(t, peer, nil)
		defer h.stop()
		h.ui.emit(desktop.Event{Kind: "phones", Phones: []desktop.Phone{
			{Name: "Alpha", Key: h.keyA}, {Name: "Beta", Key: h.keyB},
		}})
		h.connectDuplex(h.keyA)
		h.connectDuplex(h.keyB)
		h.triggerCheck(nil)
		synctest.Wait()
		h.controller.Notices()

		peer.mu.Lock()
		peer.failCapture = true
		peer.mu.Unlock()
		h.triggerCheck(nil)
		synctest.Wait()
		state := h.controller.Snapshot()
		if state.SessionState != "connected" || state.PhoneKey != h.keyB {
			t.Fatalf("the other phone should still be connected: %q %q", state.SessionState, state.PhoneKey)
		}
		if !strings.Contains(state.Message, "computer's output") || !strings.Contains(state.Message, "reconnect") {
			t.Errorf("missing desktop audio recovery instructions: %q", state.Message)
		}
		if notices := h.controller.Notices(); len(notices) != 1 || !notices[0].Warning || notices[0].Message != "Alpha: "+state.Message {
			t.Errorf("wrong capture failure warning: %+v", notices)
		}
	})
}

func TestDesktopAudioRecoveryMatchesTheFailedRoute(t *testing.T) {
	for _, tc := range []struct {
		name, capture, mic string
		device             desktop.AudioDevice
		want               []string
	}{
		{"no default", "", "", desktop.AudioDevice{ID: "speaker"}, []string{"default output was found", "computer", "reconnect"}},
		{"missing output", "unplugged", "", desktop.AudioDevice{ID: "speaker"}, []string{"Desktop audio source was missing", "Restore it", "Stop host", "if running", "Refresh devices"}},
		{"missing cable", "", "cable", desktop.AudioDevice{ID: "speaker", Default: true}, []string{"microphone destination was missing", "Restore it", "Stop host", "if running", "Audio", "Refresh devices"}},
		{"default became cable", "", "cable", desktop.AudioDevice{ID: "cable", Default: true}, []string{"feedback", "default output", "reconnect"}},
		{"same explicit device", "cable", "cable", desktop.AudioDevice{ID: "cable"}, []string{"feedback", "Stop host", "if running", "Audio"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := desktop.Settings{CaptureDevice: tc.capture, MicrophoneDevice: tc.mic}
			_, err := desktop.ResolveSessionCapture(s, []desktop.AudioDevice{tc.device}, true, tc.mic != "")
			if err == nil || strings.Contains(err.Error(), "Stop host") {
				t.Fatalf("expected a device error without desktop commands for the CLI, got %v", err)
			}
			events := desktopSessionEnd(8, "session_initialization_failed", err, nil)
			if len(events) != 2 || events[1].Kind != "message" {
				t.Fatal(events)
			}
			for _, part := range tc.want {
				if !strings.Contains(events[1].Message, part) {
					t.Errorf("missing %q in desktop recovery %q", part, events[1].Message)
				}
			}
		})
	}
}

func TestOnlyAFailedSetupAddsItsCauseToTheSessionEnd(t *testing.T) {
	cause := errors.New("setup failed")
	for _, tc := range []struct {
		ended string
		cause error
		extra bool
	}{
		{"session_initialization_failed", cause, true},
		{"session_initialization_failed", nil, false},
		{"audio_session_lost", nil, false},
		// The host stopped, or the phone cancelled, before a failed setup was reported.
		{"host_stopped", cause, false},
		{"offer_cancelled", cause, false},
		{"receiver_stop", nil, false},
	} {
		events := desktopSessionEnd(7, tc.ended, tc.cause, nil)
		if end := events[0]; end.Kind != "session_end" || end.Session != 7 || end.Message != tc.ended || end.CaptureFailed {
			t.Fatal(tc, events)
		}
		if tc.extra {
			if len(events) != 2 || events[1].Kind != "message" || events[1].Message != cause.Error() {
				t.Fatal(tc, events)
			}
		} else if len(events) != 1 {
			t.Fatal(tc, events)
		}
	}
}
