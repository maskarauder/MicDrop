// SPDX-License-Identifier: MPL-2.0
//go:build windows || (darwin && arm64) || (linux && amd64)

package desktop

import (
	"fmt"
	"testing"
	"time"
)

// Change the measured RTT on each report so an empty label can only pass
// after the native window has rendered that report. Restore the original
// measurements for the rest of the fixture and its screenshots.
func checkDuplexMic(t *testing.T, emit func(Event), wait func(func() bool), read func(int) string, phone DeviceConnection, newline string) {
	t.Helper()
	for _, tc := range []struct {
		mode, want string
		rtt        float64
	}{
		{"Duplex · microphone muted", "Selected phone mic" + newline + "Muted on phone", 15},
		{"Duplex · microphone waiting", "Selected phone mic" + newline + "Waiting for input", 16},
		{"Duplex", "", 8},
	} {
		phone.Mode = tc.mode
		phone.MetricsAt = time.Now()
		phone.UpdatedAt = phone.MetricsAt
		phone.Metrics.RTTMS = &tc.rtt
		emit(Event{Kind: "phone_state", Session: 1, Connection: &phone})
		metrics := fmt.Sprintf("RTT %.0f ms · Jitter 2 ms%sBuffer 60 ms · Queue ~310 ms", tc.rtt, newline)
		wait(func() bool { return read(idDeviceMetrics) == metrics })
		if got := read(idDeviceMicStatus); got != tc.want {
			t.Fatalf("%s: selected phone mic shows %q, want %q", tc.mode, got, tc.want)
		}
	}
}
