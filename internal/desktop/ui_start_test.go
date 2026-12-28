// SPDX-License-Identifier: MPL-2.0
//go:build windows || (darwin && arm64) || (linux && amd64)

package desktop

import (
	"strings"
	"testing"
)

func TestManualStartChecksExplicitChoices(t *testing.T) {
	s := Defaults()
	if err := s.validateManualStart(); err == nil || !strings.Contains(err.Error(), "Connection") || !strings.Contains(err.Error(), "Refresh network") {
		t.Fatalf("missing adapter needs setup guidance: %v", err)
	}
	s.Interface, s.AddressHint = "Wi-Fi", "192.168.1.2"
	s.CaptureDevice, s.MicrophoneDevice = "cable", "cable"
	if err := s.validateManualStart(); err == nil || !strings.Contains(err.Error(), "Audio") || !strings.Contains(err.Error(), "Disabled") {
		t.Fatalf("identical devices need listening-only guidance: %v", err)
	}
	for _, route := range []struct{ capture, mic string }{
		{"", ""}, {"speakers", ""}, {"speakers", "cable"}, {"", "cable"},
	} {
		s.CaptureDevice, s.MicrophoneDevice = route.capture, route.mic
		if err := s.validateManualStart(); err != nil {
			t.Errorf("route %+v blocked before refreshing devices: %v", route, err)
		}
	}
}

func TestManualStartAllowsDynamicRoutes(t *testing.T) {
	s := Defaults()
	s.Interface, s.AddressHint, s.MicrophoneDevice = "Wi-Fi", "192.168.1.2", "cable"
	if err := s.validateManualStart(); err != nil {
		t.Fatal(err)
	}
	current := Network{Interface: "Wi-Fi", Address: "192.168.1.3"}
	if n, err := ResolveNetwork(s, []Network{current}); err != nil || n != current {
		t.Fatalf("reassigned address: %+v, %v", n, err)
	}
	devices := []AudioDevice{{ID: "cable"}}
	if _, err := ResolveSessionCapture(s, devices, false, true); err != nil {
		t.Fatalf("mic only without a default output: %v", err)
	}
	devices[0].Default = true
	if err := ValidateDevices(s, devices); err == nil || !strings.Contains(err.Error(), "feedback loop") {
		t.Fatalf("host must check the current default: %v", err)
	}
}
