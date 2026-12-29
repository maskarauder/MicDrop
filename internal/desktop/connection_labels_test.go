package desktop

import (
	"strings"
	"testing"
	"time"

	"github.com/maskarauder/MicDrop/internal/phonecontrol"
)

func TestConnectionDetailsDoNotPresentOldMeasurementsAsLive(t *testing.T) {
	now := time.Now()
	rtt := 35.0
	device := DeviceConnection{State: "connected", UpdatedAt: now, MetricsAt: now, Settings: &phonecontrol.Snapshot{}, Metrics: ConnectionMetrics{RTTMS: &rtt}}
	if !phoneSettingsAvailable(device, now) || !strings.Contains(connectionMetricsLabel(device, now), "RTT 35 ms") {
		t.Fatal("fresh connected measurements were unavailable")
	}
	device.MetricsAt = now.Add(-11 * time.Second)
	if !phoneSettingsAvailable(device, now) || strings.Contains(connectionMetricsLabel(device, now), "35 ms") {
		t.Fatal("fresh settings made old audio statistics appear live")
	}
	device.State = "paused"
	if phoneSettingsAvailable(device, now) || !strings.Contains(connectionMetricsLabel(device, now), "last reported") {
		t.Fatal("paused state incorrectly implied live control or presence")
	}
	device.State = "connected"
	device.UpdatedAt = now.Add(-11 * time.Second)
	if phoneSettingsAvailable(device, now) {
		t.Fatal("stale phone allowed settings changes")
	}
}

func TestMicrophoneOnlyDetailsDistinguishPhoneMuteFromHostMute(t *testing.T) {
	now := time.Now()
	rtt, jitter := 24.0, 3.0
	row := DeviceConnection{State: "connected", MetricsAt: now, Metrics: ConnectionMetrics{RTTMS: &rtt, JitterMS: &jitter}}
	for _, tc := range []struct{ mode, detail string }{
		{ModeMicOnly, "Desktop playback off"},
		{ModeMicOnlyMuted, "Muted on phone"},
		{ModeMicOnlyWaiting, "Waiting for input"},
	} {
		row.Mode = tc.mode
		for _, hostMuted := range []bool{false, true} {
			row.HostMuted = hostMuted
			got := connectionMetricsLabel(row, now)
			if got != "RTT 24 ms · Jitter 3 ms\r\nMic only · "+tc.detail {
				t.Errorf("%s, host mute %v: %q", tc.mode, hostMuted, got)
			}
			if strings.Contains(deviceRowLabel(row), "[Muted]") != hostMuted {
				t.Error("phone status changed the host mute tag")
			}
		}
		if stale := connectionMetricsLabel(row, now.Add(11*time.Second)); strings.Contains(stale, "Mic only") {
			t.Errorf("stale report still visible: %q", stale)
		}
		row.State = "reconnecting"
		if got := connectionMetricsLabel(row, now); strings.Contains(got, "Mic only") {
			t.Errorf("old report during reconnect: %q", got)
		}
		row.State = "connected"
	}
	buffer, queue := 60.0, 80.0
	row.Metrics.PlaybackBufferMS, row.Metrics.OutputQueueMS = &buffer, &queue
	for _, mode := range []string{"Desktop playback", "Duplex", "Duplex · microphone muted", ""} {
		row.Mode = mode
		if got := connectionMetricsLabel(row, now); !strings.Contains(got, "Buffer 60 ms · Queue ~80 ms") {
			t.Errorf("%q lost playback measurements: %q", row.Mode, got)
		}
	}
}

func TestDuplexPhoneMicKeepsPlaybackMetricsAndHostControls(t *testing.T) {
	now := time.Now()
	rtt, jitter, buffer, queue := 15.0, 2.0, 60.0, 300.0
	row := DeviceConnection{
		Name: "Phone", Key: "12345678", State: "connected", MetricsAt: now,
		Metrics: ConnectionMetrics{RTTMS: &rtt, JitterMS: &jitter, PlaybackBufferMS: &buffer, OutputQueueMS: &queue},
	}
	for _, host := range []bool{false, true} {
		row.HostMuted, row.HostDeafened = host, host
		row.Mode = "Duplex"
		list := deviceRowLabel(row)
		for _, tc := range []struct{ mode, want string }{
			{"Duplex", ""},
			{"Duplex · microphone muted", "Selected phone mic\r\nMuted on phone"},
			{"Duplex · microphone waiting", "Selected phone mic\r\nWaiting for input"},
		} {
			row.Mode = tc.mode
			if got := duplexMicLabel(row, now); got != tc.want {
				t.Errorf("%s, host mute %v: got %q, want %q", tc.mode, host, got, tc.want)
			}
			if got := connectionMetricsLabel(row, now); got != "RTT 15 ms · Jitter 2 ms\r\nBuffer 60 ms · Queue ~300 ms" {
				t.Errorf("lost playback measurements: %q", got)
			}
			_, muted := deviceMuteButton(row, true)
			_, deafened := deviceDeafenButton(row, true)
			if deviceRowLabel(row) != list || muted != host || deafened != host {
				t.Errorf("%q changed the list or host controls", tc.mode)
			}
		}
	}
}

func TestDuplexPhoneMicRequiresFreshConnectedReport(t *testing.T) {
	now := time.Now()
	row := DeviceConnection{State: "connected", Mode: "Duplex · microphone muted", UpdatedAt: now}
	for _, at := range []time.Time{{}, now.Add(-11 * time.Second), now.Add(time.Second)} {
		row.MetricsAt = at
		if got := duplexMicLabel(row, now); got != "" {
			t.Errorf("heartbeat made report from %v appear current: %q", at, got)
		}
	}
	row.MetricsAt = now
	for _, state := range []string{"paused", "interrupted", "reconnecting", "disconnected"} {
		row.State = state
		if got := duplexMicLabel(row, now); got != "" {
			t.Errorf("phone %s still shows %q", state, got)
		}
	}
	row.State = "connected"
	for _, mode := range []string{"", "Desktop playback", ModeMicOnlyMuted, ModeMicOnlyWaiting} {
		row.Mode = mode
		if got := duplexMicLabel(row, now); got != "" {
			t.Errorf("unexpected extra mic status in %q: %q", mode, got)
		}
	}
}

func TestUnavailablePhoneSettingsExplainTheCause(t *testing.T) {
	const (
		offline = "Available only while connected. Resume or reconnect it to make changes."
		older   = "Update MicDrop on the phone and reconnect to edit settings from this computer."
		waiting = "Waiting for the phone to share its settings…"
	)
	now := time.Now()
	settings, stale := &phonecontrol.Snapshot{}, now.Add(-11*time.Second)
	for _, tc := range []struct {
		name   string
		device DeviceConnection
		found  bool
		want   string
	}{
		{"editable", DeviceConnection{State: "connected", UpdatedAt: now, Settings: settings, SettingsSupported: true}, true, ""},
		// The host accepts a snapshot only from a phone that negotiated it.
		{"snapshot without the flag", DeviceConnection{State: "connected", UpdatedAt: now, Settings: settings}, true, ""},
		{"row removed", DeviceConnection{State: "connected", UpdatedAt: now, Settings: settings, SettingsSupported: true}, false, offline},
		{"paused", DeviceConnection{State: "paused", UpdatedAt: now, Settings: settings, SettingsSupported: true}, true, offline},
		{"interrupted", DeviceConnection{State: "interrupted", UpdatedAt: now, Settings: settings, SettingsSupported: true}, true, offline},
		{"reconnecting", DeviceConnection{State: "reconnecting", UpdatedAt: now, SettingsSupported: true}, true, offline},
		{"older phone offline", DeviceConnection{State: "disconnected"}, true, offline},
		{"older phone", DeviceConnection{State: "connected", UpdatedAt: now}, true, older},
		{"older phone, stale heartbeat", DeviceConnection{State: "connected", UpdatedAt: stale}, true, older},
		{"first snapshot pending", DeviceConnection{State: "connected", UpdatedAt: now, SettingsSupported: true}, true, waiting},
		{"no heartbeat yet", DeviceConnection{State: "connected", SettingsSupported: true}, true, waiting},
		{"stale snapshot", DeviceConnection{State: "connected", UpdatedAt: stale, Settings: settings, SettingsSupported: true}, true, waiting},
	} {
		got := phoneSettingsUnavailableMessage(tc.device, tc.found, now)
		if got != tc.want || (got == "") != (tc.found && phoneSettingsAvailable(tc.device, now)) || strings.Contains(got, "Android") {
			t.Fatalf("%s: %q", tc.name, got)
		}
	}
}

func TestDeviceRowLabelShowsHostAudioTags(t *testing.T) {
	key := strings.Repeat("a", 64)
	base := DeviceConnection{Key: key, Name: "Pixel 8", State: "connected"}
	if got := deviceRowLabel(base); got != "Pixel 8 · Connected · aaaaaaaa" {
		t.Fatalf("plain row = %q", got)
	}
	base.HostMuted = true
	if got := deviceRowLabel(base); !strings.HasSuffix(got, " [Muted]") || strings.Contains(got, "[Deafened]") {
		t.Fatalf("muted row = %q", got)
	}
	base.HostDeafened = true
	if got := deviceRowLabel(base); !strings.HasSuffix(got, " [Muted] [Deafened]") {
		t.Fatalf("muted+deafened row = %q", got)
	}
	base.HostMuted = false
	if got := deviceRowLabel(base); !strings.HasSuffix(got, " [Deafened]") || strings.Contains(got, "[Muted]") {
		t.Fatalf("deafened row = %q", got)
	}
}

func TestDeviceRowLabelAndButtonsShowPendingAudioStates(t *testing.T) {
	key := strings.Repeat("a", 64)
	row := DeviceConnection{
		Key:                  key,
		Name:                 "Beta",
		State:                "connected",
		HostAudioPending:     true,
		HostAudioDesired:     DeviceAudioState{Muted: true},
		HostAudioMutePending: true,
	}
	if got := deviceRowLabel(row); !strings.HasSuffix(got, " [Muting…]") || strings.Contains(got, "[Muted]") {
		t.Fatalf("pending mute row = %q", got)
	}
	if label, active := deviceMuteButton(row, true); label != "Updating…" || active {
		t.Fatalf("pending mute button = (%q, %v), want (Updating…, false)", label, active)
	}
	if label, active := deviceDeafenButton(row, true); label != "Deafen" || active {
		t.Fatalf("non-pending deafen button = (%q, %v), want (Deafen, false)", label, active)
	}

	// Rapid Mute -> Unmute while still waiting for backend confirmation.
	row.HostAudioDesired = DeviceAudioState{}
	if got := deviceRowLabel(row); !strings.HasSuffix(got, " [Updating…]") || strings.Contains(got, "[Muted]") {
		t.Fatalf("rapid toggle row = %q", got)
	}
	if label, active := deviceMuteButton(row, true); label != "Updating…" || active {
		t.Fatalf("rapid toggle mute button = (%q, %v), want (Updating…, false)", label, active)
	}

	// Already muted; now deafening while keeping applied [Muted].
	row = DeviceConnection{
		Key:                    key,
		Name:                   "Beta",
		State:                  "connected",
		HostMuted:              true,
		HostAudioPending:       true,
		HostAudioDesired:       DeviceAudioState{Muted: true, Deafened: true},
		HostAudioDeafenPending: true,
	}
	if got := deviceRowLabel(row); !strings.HasSuffix(got, " [Muted] [Deafening…]") || strings.Contains(got, "[Deafened]") {
		t.Fatalf("muted+deafening row = %q", got)
	}
	if label, active := deviceMuteButton(row, true); label != "Unmute" || !active {
		t.Fatalf("applied mute button = (%q, %v), want (Unmute, true)", label, active)
	}
	if label, active := deviceDeafenButton(row, true); label != "Updating…" || active {
		t.Fatalf("pending deafen button = (%q, %v), want (Updating…, false)", label, active)
	}

	// Unmuting and undeafening keep applied destructive state truthful until confirmed.
	row = DeviceConnection{
		Key:                    key,
		Name:                   "Beta",
		State:                  "connected",
		HostMuted:              true,
		HostDeafened:           true,
		HostAudioPending:       true,
		HostAudioDesired:       DeviceAudioState{},
		HostAudioMutePending:   true,
		HostAudioDeafenPending: true,
	}
	if got := deviceRowLabel(row); !strings.HasSuffix(got, " [Unmuting…] [Undeafening…]") {
		t.Fatalf("unmuting+undeafening row = %q", got)
	}
	if label, active := deviceMuteButton(row, true); label != "Updating…" || !active {
		t.Fatalf("unmuting button = (%q, %v), want (Updating…, true)", label, active)
	}
	if label, active := deviceDeafenButton(row, true); label != "Updating…" || !active {
		t.Fatalf("undeafening button = (%q, %v), want (Updating…, true)", label, active)
	}
}

func TestHostStatusToneReflectsLifecycleState(t *testing.T) {
	for _, tc := range []struct {
		name  string
		state Snapshot
		want  int
	}{
		{"stopped", Snapshot{Phase: "stopped"}, statusToneNeutral},
		{"stopping", Snapshot{Phase: "stopping"}, statusToneNeutral},
		{"starting", Snapshot{Phase: "starting"}, statusToneReady},
		{"ready", Snapshot{Phase: "ready"}, statusToneReady},
		{"connecting", Snapshot{Phase: "ready", SessionState: "connecting"}, statusToneReady},
		{"connected", Snapshot{Phase: "ready", SessionState: "connected"}, statusToneConnected},
		{"paused", Snapshot{Phase: "ready", SessionState: "paused"}, statusToneAttention},
		{"interrupted", Snapshot{Phase: "ready", SessionState: "interrupted"}, statusToneAttention},
		{"reconnecting", Snapshot{Phase: "ready", SessionState: "reconnecting"}, statusToneAttention},
		{"pending approval", Snapshot{Phase: "ready", Pending: Pending{ID: "req-1"}}, statusToneAttention},
		{"failed", Snapshot{Phase: "stopped", Failed: true}, statusToneAttention},
	} {
		if got := hostStatusTone(tc.state); got != tc.want {
			t.Fatalf("%s: got tone %d, want %d", tc.name, got, tc.want)
		}
	}
}
