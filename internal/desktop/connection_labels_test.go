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
	if !phoneSettingsAvailable(device, now) || !strings.Contains(connectionMetricsLabel(device, now), "Network RTT 35 ms") {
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
