// SPDX-License-Identifier: MPL-2.0
//go:build windows || (darwin && arm64) || (linux && amd64)

package desktop

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func testLAN() ([]Network, error) {
	return []Network{{Interface: "Test LAN", Address: "192.168.1.3"}}, nil
}

func TestCanceledStartSkipsInventory(t *testing.T) {
	ctx, stop := context.WithCancel(t.Context())
	stop()
	b := Backend{
		Networks: func() ([]Network, error) {
			t.Fatal("checked adapters after Stop")
			return nil, nil
		},
	}
	if r := b.checkRoutes(ctx, Defaults()); !r.start || !errors.Is(r.err, context.Canceled) {
		t.Fatalf("missing canceled Start result: %+v", r)
	}
}

func TestManualStartChecksFreshInventory(t *testing.T) {
	for _, tc := range []struct {
		name               string
		available          []AudioDevice
		capture, mic, want string
	}{
		{"missing output", nil, "speaker", "", "Refresh devices"},
		{"missing cable", []AudioDevice{{ID: "speaker"}}, "", "cable", "Refresh devices"},
		{"no default for mic only", []AudioDevice{{ID: "cable"}}, "", "cable", ""},
		{"changed default", []AudioDevice{{ID: "cable", Default: true}}, "", "cable", "default output"},
		{"new default", []AudioDevice{{ID: "cable"}, {ID: "speaker", Default: true}}, "", "cable", ""},
		{"explicit source", []AudioDevice{{ID: "cable", Default: true}, {ID: "speaker"}}, "speaker", "cable", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := Defaults()
			s.Interface, s.AddressHint = "Test LAN", "192.168.1.2"
			s.CaptureDevice, s.MicrophoneDevice = tc.capture, tc.mic
			b := Backend{Networks: testLAN, Devices: func() ([]AudioDevice, error) { return tc.available, nil }}
			result := b.checkRoutes(t.Context(), s)
			err := result.err
			if (tc.want == "") != (err == nil) || err != nil && !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want %q, got %v", tc.want, err)
			}
			if err == nil {
				s.AddressHint = "192.168.1.3"
				if !result.shown.Equal(s) {
					t.Fatalf("validated routes changed the draft beyond its address: %+v", result.shown)
				}
			}
		})
	}
}

func TestManualStartKeepsLastResolvedAddress(t *testing.T) {
	s := Defaults()
	s.Interface, s.AddressHint = "Test LAN", "192.168.1.2"
	b := Backend{Networks: testLAN, Devices: func() ([]AudioDevice, error) { return nil, nil }}
	first := b.checkRoutes(t.Context(), s)
	if first.err != nil {
		t.Fatal(first.err)
	}
	// Both the original address and the one just used are available now.
	b.Networks = func() ([]Network, error) {
		return []Network{{"Test LAN", "192.168.1.2"}, {"Test LAN", "192.168.1.3"}}, nil
	}
	next := b.checkRoutes(t.Context(), first.shown)
	if next.err != nil || next.shown.AddressHint != "192.168.1.3" {
		t.Fatalf("restart returned to the old address: %q (%v)", next.shown.AddressHint, next.err)
	}
}

func TestManualStartCannotResolveAdapter(t *testing.T) {
	s := Defaults()
	s.Interface, s.AddressHint = "Test LAN", "192.168.1.2"
	devices := func() ([]AudioDevice, error) { return nil, errors.New("raw error") }
	for _, nets := range [][]Network{
		nil,
		{{Interface: "different", Address: s.AddressHint}},
		{{Interface: s.Interface, Address: "192.168.1.3"}, {Interface: s.Interface, Address: "192.168.1.4"}},
	} {
		b := Backend{Networks: func() ([]Network, error) { return nets, nil }, Devices: devices}
		if err := b.checkRoutes(t.Context(), s).err; err == nil || !strings.Contains(err.Error(), "adapter") {
			t.Fatalf("missing or ambiguous route: %v", err)
		}
	}
	b := Backend{Networks: testLAN, Devices: devices}
	if err := b.checkRoutes(t.Context(), s).err; err == nil || !strings.Contains(err.Error(), "Refresh devices") || strings.Contains(err.Error(), "raw error") {
		t.Fatalf("device enumeration failure: %v", err)
	}
	b.Networks = func() ([]Network, error) { return nil, errors.New("raw error") }
	if err := b.checkRoutes(t.Context(), s).err; err == nil || !strings.Contains(err.Error(), "Refresh network") || strings.Contains(err.Error(), "raw error") {
		t.Fatalf("adapter enumeration failure: %v", err)
	}
}

func TestManualStartChecksExplicitChoices(t *testing.T) {
	s := Defaults()
	if err := s.validateStart(); err == nil || !strings.Contains(err.Error(), "Connection") || !strings.Contains(err.Error(), "Refresh network") {
		t.Fatalf("missing adapter needs setup guidance: %v", err)
	}
	s.Interface, s.AddressHint = "Wi-Fi", "192.168.1.2"
	s.CaptureDevice, s.MicrophoneDevice = "cable", "cable"
	if err := s.validateStart(); err == nil || !strings.Contains(err.Error(), "Audio") || !strings.Contains(err.Error(), "Disabled") {
		t.Fatalf("identical devices need listening-only guidance: %v", err)
	}
	for _, route := range []struct{ capture, mic string }{
		{"", ""}, {"speakers", ""}, {"speakers", "cable"}, {"", "cable"},
	} {
		s.CaptureDevice, s.MicrophoneDevice = route.capture, route.mic
		if err := s.validateStart(); err != nil {
			t.Errorf("route %+v blocked before refreshing devices: %v", route, err)
		}
	}
}

func TestManualStartAllowsDynamicRoutes(t *testing.T) {
	s := Defaults()
	s.Interface, s.AddressHint, s.MicrophoneDevice = "Wi-Fi", "192.168.1.2", "cable"
	if err := s.validateStart(); err != nil {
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
