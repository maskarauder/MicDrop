package desktop

import (
	"context"
	"errors"
	"testing"
	"time"
)

func testController(t *testing.T, cleanup <-chan struct{}) (*Controller, func(Event), <-chan Command) {
	t.Helper()
	emissions := make(chan func(Event), 1)
	commands := make(chan (<-chan Command), 1)
	c := NewController(Backend{Run: func(ctx context.Context, _ Settings, input <-chan Command, emit func(Event)) error {
		emit(Event{Kind: "ready"})
		emissions <- emit
		commands <- input
		<-ctx.Done()
		if cleanup != nil {
			<-cleanup
		}
		return ctx.Err()
	}})
	if err := c.Start(Defaults()); err != nil {
		t.Fatal(err)
	}
	emit := <-emissions
	input := <-commands
	t.Cleanup(func() {
		select {
		case <-c.Stop():
		case <-time.After(time.Second):
			t.Error("host did not stop")
		}
	})
	return c, emit, input
}

// A phone that reaches setup first must keep the host. If the update wins,
// the new callback cannot revive a stopping host.
func TestUpdateStopRacesPhoneSetup(t *testing.T) {
	cleanup := make(chan struct{})
	c, emit, _ := testController(t, cleanup)
	defer close(cleanup)
	start := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		<-start
		emit(Event{Kind: "session_begin", Session: 1, PhoneKey: "phone"})
	}()
	close(start)
	stopped, err := c.stopForUpdate()
	<-done
	got := c.Snapshot()
	if stopped {
		if err != nil || got.Phase != "stopping" || got.HasActiveSession() {
			t.Fatalf("setup after update stop: phase=%s session=%t err=%v", got.Phase, got.HasActiveSession(), err)
		}
	} else if !errors.Is(err, errActivePhone) || got.Phase != "ready" || got.Session != 1 {
		t.Fatalf("update after setup: phase=%s session=%d err=%v", got.Phase, got.Session, err)
	}
}

func TestStopOwnsCleanupAndRejectsLateEvents(t *testing.T) {
	cleanup := make(chan struct{})
	c, emit, _ := testController(t, cleanup)
	emit(Event{Kind: "invitation", Link: "private-link", Expires: time.Now().Add(time.Minute)})
	prompt := c.Snapshot().Message
	stopped := c.Stop()
	emit(Event{Kind: "ready"})
	emit(Event{Kind: "pending", Pending: Pending{ID: "late"}})
	if err := c.Start(Defaults()); err == nil {
		t.Fatal("new host started before native cleanup")
	}
	if got := c.Snapshot(); got.Phase != "stopping" || got.Link != "" || got.Pending.ID != "" {
		t.Fatal(got)
	}
	if got := c.Snapshot().Message; got == "" || got == prompt {
		t.Errorf("stopping left the invitation prompt on screen: %q", got)
	}
	if err := c.Command(Command{Action: "pair"}); err == nil {
		t.Fatal("command authorized after Stop")
	}
	close(cleanup)
	<-stopped
	if len(c.Notices()) != 0 {
		t.Fatal("intentional Stop emitted a failure notice")
	}
	if c.Snapshot().Failed {
		t.Fatal("intentional Stop is not a host failure")
	}
	if err := c.Start(Defaults()); err != nil {
		t.Fatal(err)
	}
	emit(Event{Kind: "pending", Pending: Pending{ID: "previous-run"}})
	if c.Snapshot().Pending.ID != "" {
		t.Fatal("old host modified successor")
	}
}

func TestLogWarningSurvivesPhoneChangesWithoutReplacingErrors(t *testing.T) {
	c, emit, _ := testController(t, nil)
	emit(Event{Kind: "phones", Phones: []Phone{{Name: "Alpha", Key: "a"}, {Name: "Beta", Key: "b"}}})
	emit(Event{Kind: "session_begin", Session: 1, PhoneKey: "a"})
	emit(Event{Kind: "log_incomplete"})
	emit(Event{Kind: "session_status", Session: 1, State: "connected"})
	emit(Event{Kind: "session_begin", Session: 2, PhoneKey: "b"})
	emit(Event{Kind: "session_status", Session: 2, State: "connected"})
	if notices := c.Notices(); len(notices) != 2 || notices[0].Warning || notices[1].Warning {
		t.Fatal("unexpected notification", notices)
	}
	emit(Event{Kind: "session_end", Session: 1, Message: "receiver_pause"})
	emit(Event{Kind: "message", Message: "Another operation failed."})
	before := c.Snapshot()
	emit(Event{Kind: "log_incomplete"})
	got := c.Snapshot()
	if got.logWarning() == "" || got.Failed || got.Session != 2 || got.SessionState != "connected" ||
		got.Message != "Another operation failed." || got.Revision != before.Revision {
		t.Fatal("log warning was lost, repeated or interfered with the host", got)
	}
	if notices := c.Notices(); len(notices) != 0 {
		t.Fatal("pause or repeated log warning raised a notice", notices)
	}
}

func TestLogWarningDuringStopBelongsToOneRun(t *testing.T) {
	cleanup := make(chan struct{})
	c, emit, _ := testController(t, cleanup)
	stopped := c.Stop()
	emit(Event{Kind: "log_incomplete"})
	close(cleanup)
	<-stopped
	if got := c.Snapshot(); got.logWarning() == "" || got.Failed || len(c.Notices()) != 0 {
		t.Fatal("finalization warning missing or treated as a host failure")
	}
	if err := c.Start(Defaults()); err != nil {
		t.Fatal(err)
	}
	emit(Event{Kind: "log_incomplete"})
	if c.Snapshot().logWarning() != "" {
		t.Fatal("previous log failure carried into a new host run")
	}
}

func TestLogRetentionOnEmptyFooterExpiresOnStop(t *testing.T) {
	c, emit, _ := testController(t, nil)
	emit(Event{Kind: "message", Message: LogRetentionWarning})
	if got := c.Snapshot(); got.Message != LogRetentionWarning || got.logWarning() != "" {
		t.Fatalf("expected one cleanup warning, got %q and %q", got.Message, got.logWarning())
	}
	<-c.Stop()
	if got := c.Snapshot(); got.Message != "Start the host to pair or reconnect a phone." || got.logWarning() != "Could not remove some old logs." {
		t.Fatalf("after Stop got %q and %q", got.Message, got.logWarning())
	}
}

func TestLogRetentionPreservesPhonePauseGuidance(t *testing.T) {
	c, emit, _ := testController(t, nil)
	emit(Event{Kind: "phones", Phones: []Phone{{Key: "a"}}})
	emit(Event{Kind: "session_begin", Session: 1, PhoneKey: "a"})
	emit(Event{Kind: "session_status", Session: 1, State: "connected"})
	emit(Event{Kind: "session_end", Session: 1, Message: "receiver_pause"})
	emit(Event{Kind: "message", Message: LogRetentionWarning})
	if got := c.Snapshot(); got.Message != "Paused on the phone. Resume playback there." || got.logWarning() != "Could not remove some old logs." {
		t.Fatalf("after pause got %q and %q", got.Message, got.logWarning())
	}
}

func TestLogRetentionAfterReadyPreservesAudioRecovery(t *testing.T) {
	s := Defaults()
	s.CaptureDevice = "unplugged"
	_, err := ResolveSessionCapture(s, []AudioDevice{{ID: "speaker", Default: true}}, true, false)
	if err == nil {
		t.Fatal("expected the selected output to be unavailable")
	}
	cause := SessionSetupMessage(err)
	const hint = "Could not remove some old logs."
	for _, order := range []string{"cleanup first", "cleanup last"} {
		t.Run(order, func(t *testing.T) {
			c, emit, _ := testController(t, nil)
			emit(Event{Kind: "phones", Phones: []Phone{{Key: "a"}}})
			emit(Event{Kind: "session_begin", Session: 1, PhoneKey: "a"})
			// Session end requests background log cleanup. Its warning can
			// reach the window on either side of the audio setup failure.
			warning := Event{Kind: "message", Message: LogRetentionWarning}
			if order == "cleanup first" {
				emit(warning)
				if got := c.Snapshot(); got.Message != "Connecting to the phone…" || got.logWarning() != hint {
					t.Errorf("while connecting got %q and %q", got.Message, got.logWarning())
				}
			}
			emit(Event{Kind: "session_end", Session: 1, Message: "session_initialization_failed"})
			emit(Event{Kind: "message", Message: cause})
			if order == "cleanup last" {
				emit(warning)
			}
			if got := c.Snapshot(); got.Message != cause || got.logWarning() != hint {
				t.Errorf("after setup got %q and %q, want %q and %q", got.Message, got.logWarning(), cause, hint)
			}
			<-c.Stop()
			if got := c.Snapshot(); got.Message != cause || got.logWarning() != hint {
				t.Errorf("after Stop got %q and %q, want %q and %q", got.Message, got.logWarning(), cause, hint)
			}
			if err := c.Start(Defaults()); err != nil {
				t.Fatal(err)
			}
			emit(warning) // Late callback from the previous host.
			if got := c.Snapshot(); got.logWarning() != "" || got.Message == LogRetentionWarning {
				t.Errorf("cleanup warning carried into a new host run: %q and %q", got.Message, got.logWarning())
			}
		})
	}
}

func TestLogIncompleteTakesPriorityOverCleanupWarning(t *testing.T) {
	c, emit, _ := testController(t, nil)
	emit(Event{Kind: "log_incomplete"})
	emit(Event{Kind: "message", Message: LogRetentionWarning})
	emit(Event{Kind: "message", Message: "Mute failed."})
	if got := c.Snapshot(); got.Message != "Mute failed." || got.logWarning() != "Log incomplete. Copy phone report." {
		t.Fatalf("lost action error or incomplete log warning: %q and %q", got.Message, got.logWarning())
	}
}

func TestReadyAfterEarlyPhoneOffers(t *testing.T) {
	const address = "LAN control: 192.168.1.99:9844"
	const warning = "LAN listener unavailable; remote configured. Stop and check the adapter/port."
	retention := Event{Kind: "message", Message: "Some old connection logs could not be removed; audio can continue."}
	_, err := ResolveSessionCapture(Defaults(), nil, true, false)
	if err == nil {
		t.Fatal("expected a setup error without a default output")
	}
	cause := SessionSetupMessage(err)
	for _, tc := range []struct {
		name              string
		connecting, fails bool
		ready, want       string
	}{
		{"connecting", true, false, address, address},
		{"log retention warning", false, false, address, address},
		{"setup failure", false, true, address, cause},
		{"another phone failed", true, true, address, cause},
		{"listener failed", true, true, warning, warning},
	} {
		t.Run(tc.name, func(t *testing.T) {
			events := make(chan func(Event), 1)
			c := NewController(Backend{Run: func(ctx context.Context, _ Settings, _ <-chan Command, emit func(Event)) error {
				events <- emit
				<-ctx.Done()
				return ctx.Err()
			}})
			start := func() func(Event) {
				t.Helper()
				if err := c.Start(Defaults()); err != nil {
					t.Fatal(err)
				}
				return <-events
			}
			defer func() { <-c.Stop() }()
			emit := start()
			// The listener serves saved phones while discovery is still starting.
			if !tc.connecting {
				emit(retention)
				if c.Snapshot().Message != retention.Message {
					t.Error("lost the initial retention warning")
				}
			}
			if tc.connecting {
				emit(Event{Kind: "session_begin", Session: 1, PhoneKey: "a"})
			}
			if tc.fails {
				emit(Event{Kind: "session_begin", Session: 2, PhoneKey: "b"})
				emit(Event{Kind: "session_end", Session: 2, Message: "session_initialization_failed"})
				emit(Event{Kind: "message", Message: cause})
				if tc.connecting {
					emit(retention)
				}
			}
			emit(Event{Kind: "ready", Message: tc.ready})
			emit(Event{Kind: "phones", Phones: []Phone{{Key: "a"}, {Key: "b"}}})
			s := c.Snapshot()
			if s.Phase != "ready" || !s.PhonesLoaded || s.Message != tc.want {
				t.Errorf("after ready: phase=%q loaded=%v message=%q, want %q", s.Phase, s.PhonesLoaded, s.Message, tc.want)
			}
			if (!tc.connecting || tc.fails) && s.logWarning() == "" {
				t.Error("the cleanup warning disappeared behind the startup message")
			}
			if tc.connecting && (s.Status != "Phone connecting…" || s.SessionState != "connecting" || s.PhoneKey != "a") {
				t.Errorf("lost connecting phone: status=%q state=%q key=%q", s.Status, s.SessionState, s.PhoneKey)
			}
			<-c.Stop()
			emit = start()
			emit(Event{Kind: "ready", Message: address})
			if s := c.Snapshot(); s.Status != "Ready for a paired phone" || s.Message != address || s.logWarning() != "" {
				t.Errorf("stale guidance after restart: %q / %q / %q", s.Status, s.Message, s.logWarning())
			}
			emit(retention)
			if got := c.Snapshot(); got.Message != address || got.logWarning() != "Could not remove some old logs." {
				t.Errorf("after ready got %q and %q, want address and cleanup warning", got.Message, got.logWarning())
			}
		})
	}
}

func TestReadyRefreshesPreviousHostMessage(t *testing.T) {
	c, emit, _ := testController(t, nil)
	emit(Event{Kind: "ready", Message: "LAN control ready (test host)"})
	// The native first-phone checks refresh the host message before the list.
	const address = "LAN control: 192.168.1.41:9844"
	emit(Event{Kind: "ready", Message: address})
	emit(Event{Kind: "phones"})
	if s := c.Snapshot(); s.Message != address || !s.replaceOnStop || !s.PhonesLoaded {
		t.Fatalf("ready refresh kept %q instead of %q", s.Message, address)
	}
}

func TestOptionalLANListenerStopsAfterReady(t *testing.T) {
	const address = "LAN control: 192.168.1.41:9844 · Remote configured (reachability checked when connecting)"
	const warning = "LAN listener unavailable; remote configured. Stop and check the adapter/port."
	for _, tc := range []struct {
		name   string
		active bool
		last   Event
		want   string
	}{
		{"idle", false, Event{}, warning},
		{"connected", true, Event{}, warning},
		{"action error", true, Event{Kind: "message", Message: "Mute failed."}, "Mute failed."},
		{"scan prompt", false, Event{Kind: "invitation", Link: "link", Expires: time.Now().Add(time.Minute)}, invitationPrompt},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, emit, _ := testController(t, nil)
			emit(Event{Kind: "ready", Message: address, ReplaceOnStop: true})
			emit(Event{Kind: "phones", Phones: []Phone{{Key: "phone"}}})
			if tc.active {
				emit(Event{Kind: "session_begin", Session: 1, PhoneKey: "phone"})
				emit(Event{Kind: "session_status", Session: 1, State: "connected"})
			}
			if tc.last.Kind != "" {
				emit(tc.last)
			}
			before := c.Snapshot()
			emit(Event{Kind: "lan_listener_stopped"})
			s := c.Snapshot()
			if s.Message != tc.want {
				t.Errorf("footer = %q, want %q", s.Message, tc.want)
			}
			if s.Phase != "ready" || s.Failed || s.Link != before.Link || s.Status != before.Status ||
				s.HasActiveSession() != tc.active || s.Connections[0].State != before.Connections[0].State {
				t.Errorf("LAN loss changed the running host: %+v", s)
			}
			<-c.Stop()
			stopped := c.Snapshot()
			emit(Event{Kind: "lan_listener_stopped"})
			if s := c.Snapshot(); s.Phase != "stopped" || s.Failed || s.Revision != stopped.Revision || s.Message != stopped.Message {
				t.Error("late optional listener exit changed the stopped host")
			}
		})
	}
}

func TestStopReplacesHostGuidanceButKeepsErrors(t *testing.T) {
	const idle = "Start the host to pair or reconnect a phone."
	for _, tc := range []struct {
		name string
		last Event
		want string
	}{
		{"LAN address", Event{Kind: "ready", Message: "LAN control: 192.168.1.99:9123"}, idle},
		{"LAN warning", Event{Kind: "ready", Message: "LAN listener unavailable; check the adapter."}, "LAN listener unavailable; check the adapter."},
		{"invitation", Event{Kind: "invitation", Link: "link", Expires: time.Now().Add(time.Minute)}, idle},
		{"connected", Event{Kind: "session_status", Session: 1, State: "connected"}, idle},
		{"paused", Event{Kind: "session_end", Session: 1, Message: "receiver_pause"}, idle},
		{"save error", Event{Kind: "message", Message: "Could not save."}, "Could not save."},
		{"mute error", Event{Kind: "device_audio", PhoneKey: "phone", Message: "Mute failed."}, "Mute failed."},
		{"connection failure", Event{Kind: "session_end", Session: 1, Message: "receiver_timeout"}, sessionEndings["receiver_timeout"]},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, emit, _ := testController(t, nil)
			if tc.last.Kind != "ready" {
				emit(Event{Kind: "session_begin", Session: 1, PhoneKey: "phone"})
			}
			emit(tc.last)
			<-c.Stop()
			if got := c.Snapshot().Message; got != tc.want {
				t.Errorf("after Stop got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestStopClearsPhoneIndicatorsBeforeCleanupFinishes(t *testing.T) {
	for _, state := range []string{"connecting", "connected", "reconnecting", "paused", "interrupted"} {
		t.Run(state, func(t *testing.T) {
			cleanup := make(chan struct{})
			c, emit, _ := testController(t, cleanup)
			defer close(cleanup)
			emit(Event{Kind: "session_begin", Session: 1, PhoneKey: "phone"})
			if state != "connecting" {
				emit(Event{Kind: "session_status", Session: 1, State: "connected"})
			}
			switch state {
			case "reconnecting":
				emit(Event{Kind: "session_status", Session: 1, State: "checking"})
			case "paused":
				emit(Event{Kind: "session_end", Session: 1, Message: "receiver_pause"})
			case "interrupted":
				emit(Event{Kind: "session_end", Session: 1, Message: "receiver_focus_lost"})
			}
			before := c.Snapshot()
			if before.SessionState != state {
				t.Fatal("unexpected starting state", before.SessionState)
			}
			c.Stop()
			got := c.Snapshot()
			if got.Phase != "stopping" || len(got.Connections) != 1 || got.Connections[0].State != "disconnected" {
				t.Fatal("expected an offline row during cleanup", got)
			}
			if got.SessionState != "" || hostStatusTone(got) != statusToneNeutral {
				t.Errorf("offline row still has phone indicator %q, tone %d", got.SessionState, hostStatusTone(got))
			}
			if got.HasActiveSession() != before.HasActiveSession() {
				t.Error("changed the update guard before cleanup finished")
			}
		})
	}
}

func TestListenerCleanupRetiresPendingAudioTargets(t *testing.T) {
	c, emit, commands := testController(t, nil)
	emit(Event{Kind: "phones", Phones: []Phone{{Key: "a", Name: "Alpha"}, {Key: "b", Name: "Beta"}}})
	c.SyncDeviceAudio("b", DeviceAudioState{Deafened: true})
	for i, key := range []string{"a", "b"} {
		id := uint64(i + 1)
		emit(Event{Kind: "session_begin", Session: id, PhoneKey: key})
		emit(Event{Kind: "session_status", Session: id, State: "connected"})
	}
	// Mute reached the worker. The listener stops before the command
	// loop can dispatch Deafen, and peer cleanup outlasts a UI tick.
	if err := c.Command(Command{Action: "device_audio", Value: "a", AudioOnly: MuteOnly, Audio: &DeviceAudioState{Muted: true}}); err != nil {
		t.Fatal(err)
	}
	mute := <-commands
	if err := c.Command(Command{Action: "device_audio", Value: "a", AudioOnly: DeafenOnly, Audio: &DeviceAudioState{Muted: true, Deafened: true}}); err != nil {
		t.Fatal(err)
	}
	emit(Event{Kind: "listener_stopped"})
	check := func(muted bool) {
		t.Helper()
		s := c.Snapshot()
		if s.Phase != "stopping" || !s.HasActiveSession() || len(s.Connections) != 2 {
			t.Fatalf("lost cleanup guard or phone list: %+v", s)
		}
		a, b := s.Connections[0], s.Connections[1]
		if a.Session != 0 || a.State != "disconnected" || a.HostMuted != muted || a.HostDeafened ||
			a.HostAudioPending || a.HostAudioMutePending || a.HostAudioDeafenPending || a.HostAudioDesired != (DeviceAudioState{}) {
			t.Errorf("offline row %q, want only confirmed controls (muted=%v)", deviceRowLabel(a), muted)
		}
		if b.Session != 0 || b.State != "disconnected" || b.HostMuted || !b.HostDeafened {
			t.Errorf("other phone changed: %q", deviceRowLabel(b))
		}
	}
	check(false)
	// The snapshot must not discard tracking for an in-flight confirmation.
	emit(Event{Kind: "device_audio", PhoneKey: "a", RequestID: mute.RequestID, Audio: mute.Audio})
	check(true)
}

func TestConnectionNotificationsDescribeTransitionsNotPolling(t *testing.T) {
	c, emit, _ := testController(t, nil)
	emit(Event{Kind: "session_begin", Session: 1})
	if len(c.Notices()) != 0 {
		t.Fatal("connecting is not connected")
	}
	for range 10 {
		emit(Event{Kind: "session_status", Session: 1, State: "connected"})
	}
	notices := c.Notices()
	if len(notices) != 1 || notices[0].Title != "Phone connected" {
		t.Fatal(notices)
	}
	emit(Event{Kind: "session_status", Session: 1, State: "disconnected"})
	emit(Event{Kind: "session_status", Session: 1, State: "failed"})
	if len(c.Notices()) != 0 {
		t.Fatal("transient recovery spam")
	}
	for range 3 {
		emit(Event{Kind: "session_status", Session: 1, State: "connected"})
	}
	notices = c.Notices()
	if len(notices) != 1 || notices[0].Title != "Connection restored" {
		t.Fatal(notices)
	}
	emit(Event{Kind: "session_end", Session: 1, Message: "receiver_stop"})
	emit(Event{Kind: "session_status", Session: 1, State: "connected"})
	if len(c.Notices()) != 0 || c.Snapshot().Session != 0 {
		t.Fatal("late Check resurrected stopped media")
	}
	emit(Event{Kind: "session_begin", Session: 2})
	emit(Event{Kind: "session_status", Session: 1, State: "connected"})
	emit(Event{Kind: "session_end", Session: 1, Message: "receiver_failure"})
	if c.Snapshot().Session != 2 || len(c.Notices()) != 0 {
		t.Fatal("old session altered new session")
	}
	emit(Event{Kind: "session_status", Session: 2, State: "connected"})
	c.Notices()
	emit(Event{Kind: "session_end", Session: 2, Message: "receiver_timeout"})
	notices = c.Notices()
	if len(notices) != 1 || !notices[0].Warning {
		t.Fatal(notices)
	}
	emit(Event{Kind: "session_begin", Session: 3})
	emit(Event{Kind: "session_end", Session: 3, Message: "offer_cancelled"})
	if len(c.Notices()) != 0 {
		t.Fatal("cancelling setup emitted a disconnect warning")
	}
}
func TestPairingApprovalIsBoundToCurrentUnexpiredRequest(t *testing.T) {
	c, emit, commands := testController(t, nil)
	emit(Event{Kind: "invitation", Link: "secret", Expires: time.Now().Add(time.Minute)})
	emit(Event{Kind: "pending", Pending: Pending{ID: "first", Key: "key"}})
	emit(Event{Kind: "pending", Pending: Pending{ID: "first", Key: "key"}})
	notices := c.Notices()
	if len(notices) != 1 || notices[0].Message == "secret" {
		t.Fatal(notices)
	}
	emit(Event{Kind: "invitation", Link: "replacement", Expires: time.Now().Add(time.Minute)})
	emit(Event{Kind: "pending", Pending: Pending{ID: "second", Key: "key"}})
	if err := c.Command(Command{Action: "approve", Value: "first"}); err == nil {
		t.Fatal("stale dialog authorized")
	}
	if err := c.Command(Command{Action: "approve", Value: "second"}); err != nil {
		t.Fatal(err)
	}
	if got := <-commands; got.Value != "second" {
		t.Fatal(got)
	}
	c.Notices()
	emit(Event{Kind: "invitation", Link: "expired", Expires: time.Now().Add(-time.Second)})
	emit(Event{Kind: "pending", Pending: Pending{ID: "expired"}})
	if err := c.Command(Command{Action: "approve", Value: "expired"}); err == nil {
		t.Fatal("expired request authorized")
	}
	if c.Snapshot().Link != "" || c.Snapshot().Pending.ID != "" {
		t.Fatal("expired invitation is displayed")
	}
	if notices := c.Notices(); len(notices) != 0 {
		t.Fatal("expired request raised an approval alert", notices)
	}
}

func TestInvitationExpiresOnceAndKeepsNewerMessages(t *testing.T) {
	for _, tc := range []struct {
		name string
		last Event
		want string
	}{
		{"scan prompt", Event{}, "Pairing expired. Choose Pair a phone to get a new code."},
		{"action error", Event{Kind: "message", Message: "Could not save."}, "Could not save."},
		{"connection", Event{Kind: "session_status", Session: 1, State: "connected"}, "Phone connected."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, emit, _ := testController(t, nil)
			emit(Event{Kind: "session_begin", Session: 1, PhoneKey: "phone"})
			emit(Event{Kind: "invitation", Link: "link", Expires: time.Now().Add(time.Minute)})
			emit(Event{Kind: "pending", Pending: Pending{ID: "old"}})
			if tc.last.Kind != "" {
				emit(tc.last)
			}
			before := c.Snapshot()
			if before.Pending.ID != "old" || before.Link == "" {
				t.Fatal("expected an open invitation")
			}
			// Cross the deadline without sleeping or publishing another event.
			c.mu.Lock()
			c.state.Expires = time.Now().Add(-time.Second)
			c.mu.Unlock()
			after := c.Snapshot()
			if after.Link != "" || after.Pending.ID != "" || after.Message != tc.want || after.Revision != before.Revision+1 {
				t.Errorf("after expiry got revision %d, link %q, request %q, message %q", after.Revision, after.Link, after.Pending.ID, after.Message)
			}
			emit(Event{Kind: "pending", Pending: Pending{ID: "late"}})
			if got := c.Snapshot(); got.Revision != after.Revision || got.Pending.ID != "" {
				t.Errorf("late callback or repeated poll changed revision to %d, request to %q", got.Revision, got.Pending.ID)
			}
			notices := c.Notices()
			if tc.last.Kind == "session_status" {
				if len(notices) != 1 || notices[0].Title != "Phone connected" {
					t.Error("expected only the connection notice", notices)
				}
			} else if len(notices) != 0 {
				t.Error("stale approval notice", notices)
			}
		})
	}
}

func TestUndeliveredSuccessBelongsToOneSession(t *testing.T) {
	for _, change := range []string{"receiver_stop", "receiver_pause", "receiver_focus_lost", "removed", "replaced", "checking"} {
		t.Run(change, func(t *testing.T) {
			c, emit, _ := testController(t, nil)
			other := Phone{Name: "Phone", Key: "b"}
			emit(Event{Kind: "phones", Phones: []Phone{{Name: "Phone", Key: "a"}, other}})
			// Both phones have the same label. A's recovery and B's first
			// connection are waiting when A changes state before the next tick.
			emit(Event{Kind: "session_begin", Session: 1, PhoneKey: "a"})
			emit(Event{Kind: "session_status", Session: 1, State: "connected"})
			c.Notices()
			emit(Event{Kind: "session_status", Session: 1, State: "checking"})
			emit(Event{Kind: "session_status", Session: 1, State: "connected"})
			emit(Event{Kind: "session_begin", Session: 2, PhoneKey: "b"})
			emit(Event{Kind: "session_status", Session: 2, State: "connected"})
			switch change {
			case "removed":
				emit(Event{Kind: "phones", Phones: []Phone{other}})
			case "replaced":
				emit(Event{Kind: "session_begin", Session: 3, PhoneKey: "a"})
				emit(Event{Kind: "session_end", Session: 1, Message: "receiver_stop"})
			case "checking":
				emit(Event{Kind: "session_status", Session: 1, State: "checking"})
			default:
				emit(Event{Kind: "session_end", Session: 1, Message: change})
			}
			if notes := c.Notices(); len(notes) != 1 || notes[0].Title != "Phone connected" {
				t.Errorf("expected only the other phone's notification: %+v", notes)
			}
			switch change {
			case "checking":
				emit(Event{Kind: "session_status", Session: 1, State: "connected"})
				if notes := c.Notices(); len(notes) != 1 || notes[0].Title != "Connection restored" {
					t.Fatal("lost the next recovery", notes)
				}
			case "replaced":
				emit(Event{Kind: "session_status", Session: 3, State: "connected"})
				if notes := c.Notices(); len(notes) != 1 || notes[0].Title != "Phone connected" {
					t.Fatal("lost the replacement connection", notes)
				}
			}
		})
	}
}

func TestConnectionFlapsKeepEarlierWarningAndLatestSuccess(t *testing.T) {
	c, emit, _ := testController(t, nil)
	emit(Event{Kind: "session_begin", Session: 1, PhoneKey: "a"})
	emit(Event{Kind: "session_status", Session: 1, State: "connected"})
	emit(Event{Kind: "session_end", Session: 1, Message: "receiver_failure"})
	emit(Event{Kind: "session_begin", Session: 2, PhoneKey: "a"})
	emit(Event{Kind: "session_status", Session: 2, State: "connected"})
	// More recoveries than fit in the queue, without a UI poll.
	for range 10 {
		emit(Event{Kind: "session_status", Session: 2, State: "disconnected"})
		emit(Event{Kind: "session_status", Session: 2, State: "connected"})
	}
	notes := c.Notices()
	if len(notes) != 2 || notes[0].Title != "Phone connection ended" || !notes[0].Warning ||
		notes[1].Title != "Connection restored" || notes[1].Warning {
		t.Fatalf("wrong undelivered transitions: %+v", notes)
	}
}

func TestHostFailureRetiresUndeliveredConnectionNotices(t *testing.T) {
	for _, restored := range []bool{false, true} {
		name := "connected"
		if restored {
			name = "restored"
		}
		t.Run(name, func(t *testing.T) {
			callbacks := make(chan func(Event), 1)
			crash := make(chan struct{}, 1)
			c := NewController(Backend{Run: func(ctx context.Context, _ Settings, _ <-chan Command, emit func(Event)) error {
				emit(Event{Kind: "ready"})
				callbacks <- emit
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-crash:
					// The listener closes its sessions before Run returns.
					emit(Event{Kind: "session_end", Session: 1, Message: "listener_stopped"})
					return errors.New("control listener stopped")
				}
			}})
			defer func() { <-c.Stop() }()
			start := func() func(Event) {
				t.Helper()
				if err := c.Start(Defaults()); err != nil {
					t.Fatal(err)
				}
				return <-callbacks
			}
			emit := start()
			emit(Event{Kind: "phones", Phones: []Phone{{Name: "Studio", Key: "a"}}})
			emit(Event{Kind: "session_begin", Session: 1, PhoneKey: "a"})
			emit(Event{Kind: "session_status", Session: 1, State: "connected"})
			if restored {
				if notes := c.Notices(); len(notes) != 1 || notes[0].Title != "Phone connected" {
					t.Fatal(notes)
				}
				emit(Event{Kind: "session_status", Session: 1, State: "checking"})
				emit(Event{Kind: "session_status", Session: 1, State: "connected"})
			}
			// The UI next checks notices after the host has already exited.
			crash <- struct{}{}
			<-c.done
			if s := c.Snapshot(); s.Phase != "stopped" || !s.Failed || s.HasActiveSession() {
				t.Fatalf("unexpected final host status: %+v", s)
			}
			if notes := c.Notices(); len(notes) != 2 || !notes[0].Warning || !notes[1].Warning ||
				notes[0].Title != "Phone connection ended" || notes[0].Message != "Studio: "+sessionEndings["listener_stopped"] ||
				notes[1].Title != "MicDrop could not start or continue" {
				t.Errorf("unexpected notifications after host failure: %+v", notes)
			}
			next := start()
			emit(Event{Kind: "session_status", Session: 1, State: "connected"})
			next(Event{Kind: "session_begin", Session: 2, PhoneKey: "a"})
			next(Event{Kind: "session_status", Session: 2, State: "connected"})
			if notes := c.Notices(); len(notes) != 1 || notes[0].Title != "Phone connected" {
				t.Fatal("next connection notification missing or duplicated", notes)
			}
		})
	}
}

func TestBackendFailureIsVisibleAndDoesNotAutoRestart(t *testing.T) {
	finished := make(chan struct{})
	c := NewController(Backend{Run: func(context.Context, Settings, <-chan Command, func(Event)) error {
		defer close(finished)
		return errors.New("selected adapter unavailable")
	}})
	if err := c.Start(Defaults()); err != nil {
		t.Fatal(err)
	}
	<-finished
	deadline := time.Now().Add(time.Second)
	for c.Snapshot().Phase != "stopped" && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	s := c.Snapshot()
	if s.Phase != "stopped" || !s.Failed || s.Message != "selected adapter unavailable" {
		t.Fatal(s)
	}
	if notices := c.Notices(); len(notices) != 1 || !notices[0].Warning {
		t.Fatal(notices)
	}
}

// The host forwards only its fixed resume labels; an absent or unknown reason is
// the generic resume, as for phones that predate the reason header.
var resumeReasons = []struct{ reason, message string }{
	{"", "Resuming the phone connection…"},
	{"manual", "Resuming the phone connection…"},
	{"automatic", "The phone is reconnecting to apply a change…"},
	{"focus_regain", "The phone's audio interruption ended. Resuming…"},
	{"future_reason", "Resuming the phone connection…"},
}

// The phone can resume from its own button or from the system's media controls,
// and the button is not called Play. The desktop names neither.
func TestPausedGuidanceNamesNoPhoneControl(t *testing.T) {
	c, emit, _ := testController(t, nil)
	emit(Event{Kind: "session_begin", Session: 1, PhoneKey: "phone"})
	emit(Event{Kind: "session_status", Session: 1, State: "connected"})
	emit(Event{Kind: "session_end", Session: 1, Message: "receiver_pause"})
	if got := c.Snapshot().Message; got != "Paused on the phone. Resume playback there." {
		t.Fatalf("message = %q", got)
	}
}

func TestPhonePauseAndFocusInterruptionDoNotWarnAndCanResume(t *testing.T) {
	for _, reason := range []string{"receiver_pause", "receiver_focus_lost", "receiver_focus_lost_transient", "receiver_focus_lost_permanent"} {
		for _, resume := range resumeReasons {
			t.Run(reason+"/"+resume.reason, func(t *testing.T) {
				c, emit, _ := testController(t, nil)
				emit(Event{Kind: "session_begin", Session: 1, PhoneKey: "phone"})
				emit(Event{Kind: "session_status", Session: 1, State: "connected"})
				c.Notices()
				emit(Event{Kind: "session_status", Session: 1, State: "disconnected"})
				emit(Event{Kind: "session_end", Session: 1, Message: reason})
				if len(c.Notices()) != 0 || c.Snapshot().Phase != "ready" {
					t.Fatal("normal pause/interrupt was reported as failure", c.Snapshot())
				}
				if s := c.Snapshot(); s.PhoneKey != "phone" || (s.SessionState != "paused" && s.SessionState != "interrupted") {
					t.Fatal("paused phone identity/state was lost", s)
				}
				emit(Event{Kind: "session_begin", Session: 2, PhoneKey: "phone", Resuming: true, ResumeReason: resume.reason})
				if got := c.Snapshot().Message; got != resume.message {
					t.Fatal("resume retained stale pause guidance or ignored its reason", got)
				}
				emit(Event{Kind: "session_status", Session: 2, State: "connected"})
				if got := c.Snapshot().Message; got != "Phone connected." {
					t.Fatal("resumed connection retained stale guidance", got)
				}
				if notices := c.Notices(); len(notices) != 0 {
					t.Fatal("resuming the paused phone emitted another connection notice", notices)
				}
				emit(Event{Kind: "session_end", Session: 2, Message: "receiver_failure"})
				if notices := c.Notices(); len(notices) != 1 || !notices[0].Warning {
					t.Fatal("actual failure no longer warns", notices)
				}
			})
		}
	}
}

func TestLifecycleMessagesReplaceOldGuidanceWithoutErasingActionErrorsOnPolls(t *testing.T) {
	c, emit, _ := testController(t, nil)
	emit(Event{Kind: "invitation", Link: "pairing-link", Expires: time.Now().Add(time.Minute)})
	emit(Event{Kind: "session_begin", Session: 1, PhoneKey: "phone"})
	if got := c.Snapshot().Message; got != "Connecting to the phone…" {
		t.Fatal("session setup retained pairing instructions", got)
	}
	emit(Event{Kind: "session_status", Session: 1, State: "connected"})
	if got := c.Snapshot().Message; got != "Phone connected." {
		t.Fatal("connected session retained setup guidance", got)
	}
	emit(Event{Kind: "message", Message: "The selected setting could not be saved."})
	for range 3 {
		emit(Event{Kind: "session_status", Session: 1, State: "connected"})
	}
	if got := c.Snapshot().Message; got != "The selected setting could not be saved." {
		t.Fatal("steady connected polls erased an action error", got)
	}
	emit(Event{Kind: "session_status", Session: 1, State: "disconnected"})
	if got := c.Snapshot().Message; got != "Connection interrupted. Trying to reconnect…" {
		t.Fatal("recovery retained connected guidance", got)
	}
	emit(Event{Kind: "message", Message: "Pairing could not be opened."})
	for _, state := range []string{"checking", "failed", "disconnected"} {
		emit(Event{Kind: "session_status", Session: 1, State: state})
	}
	if got := c.Snapshot().Message; got != "Pairing could not be opened." {
		t.Fatal("ongoing recovery polls erased an action error", got)
	}
	emit(Event{Kind: "session_status", Session: 1, State: "connected"})
	if got := c.Snapshot().Message; got != "Phone connection restored." {
		t.Fatal("restored connection retained interruption guidance", got)
	}
}

func TestPauseResumeHintDoesNotHideFreshOrDifferentPhoneConnections(t *testing.T) {
	for _, tc := range []struct {
		name, firstPhone, nextPhone, ended string
		connected, resuming                bool
	}{
		{"explicit Connect after Stop while paused", "phone", "phone", "receiver_pause", true, false},
		{"different phone", "phone", "other", "receiver_pause", true, true},
		{"unidentified phone", "", "", "receiver_pause", true, true},
		{"first connection after pausing setup", "phone", "phone", "receiver_pause", false, true},
		{"ordinary Stop", "phone", "phone", "receiver_stop", true, true},
		{"genuine failure", "phone", "phone", "receiver_failure", true, true},
	} {
		for _, resume := range resumeReasons {
			t.Run(tc.name+"/"+resume.reason, func(t *testing.T) {
				c, emit, _ := testController(t, nil)
				emit(Event{Kind: "session_begin", Session: 1, PhoneKey: tc.firstPhone})
				if tc.connected {
					emit(Event{Kind: "session_status", Session: 1, State: "connected"})
				}
				emit(Event{Kind: "session_end", Session: 1, Message: tc.ended})
				c.Notices()
				emit(Event{Kind: "session_begin", Session: 2, PhoneKey: tc.nextPhone, Resuming: tc.resuming, ResumeReason: resume.reason})
				if got := c.Snapshot().Message; got != "Connecting to the phone…" {
					t.Fatal("a resume reason worded a fresh connection", got)
				}
				emit(Event{Kind: "session_status", Session: 2, State: "connected"})
				if notices := c.Notices(); len(notices) != 1 || notices[0].Title != "Phone connected" {
					t.Fatal("fresh connection notification was hidden", notices)
				}
			})
		}
	}
}

func TestPauseAgainBeforeFirstResumeStatusStaysQuiet(t *testing.T) {
	for _, reason := range []string{"receiver_pause", "receiver_focus_lost", "receiver_focus_lost_transient", "receiver_focus_lost_permanent"} {
		t.Run(reason, func(t *testing.T) {
			c, emit, _ := testController(t, nil)
			emit(Event{Kind: "session_begin", Session: 1, PhoneKey: "a"})
			emit(Event{Kind: "session_status", Session: 1, State: "connected"})
			emit(Event{Kind: "session_begin", Session: 2, PhoneKey: "b"})
			emit(Event{Kind: "session_status", Session: 2, State: "connected"})
			c.Notices()
			emit(Event{Kind: "session_end", Session: 1, Message: "receiver_pause"})
			emit(Event{Kind: "session_begin", Session: 3, PhoneKey: "a", Resuming: true})
			// A pauses again before the next host poll. B never stopped playing.
			emit(Event{Kind: "session_end", Session: 3, Message: reason})
			emit(Event{Kind: "session_begin", Session: 4, PhoneKey: "a", Resuming: true})
			emit(Event{Kind: "session_status", Session: 4, State: "connected"})
			if notices := c.Notices(); len(notices) != 0 {
				t.Errorf("a resumed interaction was announced again: %+v", notices)
			}
			emit(Event{Kind: "session_end", Session: 4, Message: "receiver_stop"})
			emit(Event{Kind: "session_begin", Session: 5, PhoneKey: "a"})
			emit(Event{Kind: "session_status", Session: 5, State: "connected"})
			if notices := c.Notices(); len(notices) != 1 || notices[0].Title != "Phone connected" {
				t.Fatalf("fresh connection notice missing: %+v", notices)
			}
		})
	}
}

func TestResumeIsQuietOnlyOnceAndHostRestartClearsPause(t *testing.T) {
	for _, resume := range resumeReasons {
		t.Run(resume.reason, func(t *testing.T) {
			c, emit, _ := testController(t, nil)
			emit(Event{Kind: "session_begin", Session: 1, PhoneKey: "phone"})
			emit(Event{Kind: "session_status", Session: 1, State: "connected"})
			emit(Event{Kind: "session_end", Session: 1, Message: "receiver_pause"})
			c.Notices()
			emit(Event{Kind: "session_begin", Session: 2, PhoneKey: "phone", Resuming: true, ResumeReason: resume.reason})
			emit(Event{Kind: "session_status", Session: 2, State: "connected"})
			if notices := c.Notices(); len(notices) != 0 {
				t.Fatal(notices)
			}
			emit(Event{Kind: "session_status", Session: 2, State: "disconnected"})
			emit(Event{Kind: "session_status", Session: 2, State: "connected"})
			if notices := c.Notices(); len(notices) != 1 || notices[0].Title != "Connection restored" {
				t.Fatal("later network recovery was silenced", notices)
			}
			emit(Event{Kind: "session_end", Session: 2, Message: "receiver_pause"})
			<-c.Stop()
			if err := c.Start(Defaults()); err != nil {
				t.Fatal(err)
			}
			// Use this run's generation; late callbacks from the previous host must
			// remain rejected, independently of the remembered phone identity.
			c.mu.Lock()
			generation := c.generation
			c.mu.Unlock()
			c.publish(generation, Event{Kind: "session_begin", Session: 1, PhoneKey: "phone", Resuming: true, ResumeReason: resume.reason})
			c.publish(generation, Event{Kind: "session_status", Session: 1, State: "connected"})
			if notices := c.Notices(); len(notices) != 1 || notices[0].Title != "Phone connected" {
				t.Fatal("host restart inherited a pause notification exemption", notices)
			}
		})
	}
}

func TestPairingSaveFailureStopsTheHostAndSurvivesCleanup(t *testing.T) {
	cleanup := make(chan struct{})
	c, emit, _ := testController(t, cleanup)
	defer close(cleanup)
	emit(Event{Kind: "phones", Phones: []Phone{{Key: "existing"}}})
	emit(Event{Kind: "session_begin", Session: 1, PhoneKey: "existing"})
	emit(Event{Kind: "invitation", Link: "test", Expires: time.Now().Add(time.Minute)})
	emit(Event{Kind: "pending", Pending: Pending{ID: "test"}})
	emit(Event{Kind: "pairing_failed"})
	emit(Event{Kind: "session_end", Session: 1, Message: "device_revoked"})
	emit(Event{Kind: "pending", Pending: Pending{ID: "late"}})
	if got := c.Snapshot(); got.Phase != "stopping" || got.Link != "" || got.Pending.ID != "" || !got.Failed {
		t.Fatal("failed storage left the desktop accepting pairing actions")
	}
	if c.Command(Command{Action: "pair"}) == nil {
		t.Fatal("accepted a fresh QR on a failed pairing store")
	}
	if len(c.Notices()) != 0 {
		t.Fatal("obsolete approval notice survived shutdown")
	}
}

func TestPairingSaveFailureDoesNotClaimTheSavedListIsUnchanged(t *testing.T) {
	for _, stoppedFirst := range []bool{true, false} {
		cleanup := make(chan struct{})
		c, emit, _ := testController(t, cleanup)
		emit(Event{Kind: "session_begin", Session: 1, PhoneKey: "phone"})
		if stoppedFirst {
			c.Stop()
		}
		emit(Event{Kind: "pairing_failed"})
		close(cleanup)
		<-c.Stop()
		s := c.Snapshot()
		if s.Phase != "stopped" || !s.Failed || s.Message != pairingSaveFailure || s.HasActiveSession() {
			t.Fatal("pairing failure lost on cleanup", s)
		}
		if notices := c.Notices(); len(notices) != 1 || !notices[0].Warning || notices[0].Message != s.Message {
			t.Fatal("missing or inconsistent pairing warning", notices)
		}
	}
}
