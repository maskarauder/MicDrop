// SPDX-License-Identifier: MPL-2.0
//go:build windows || (darwin && arm64) || (linux && amd64)

package desktop

import (
	"errors"
	"strings"
	"testing"
)

func TestSavedMessageOnlyWarnsForIdenticalExplicitDevices(t *testing.T) {
	for _, tc := range []struct {
		capture, mic string
		warn         bool
	}{
		{"", "", false},
		{"", "cable", false},
		{"speaker", "", false},
		{"speaker", "cable", false},
		{"cable", "cable", true},
	} {
		s := Defaults()
		s.CaptureDevice, s.MicrophoneDevice = tc.capture, tc.mic
		want := "Settings saved."
		if tc.warn {
			want += " Choose different devices in Audio before starting the host."
		}
		if got := s.savedMessage(); got != want {
			t.Errorf("capture %q, microphone %q: got %q, want %q", tc.capture, tc.mic, got, want)
		}
	}
}

func TestStartupValidatesOnlySelectedRoutes(t *testing.T) {
	nets := []Network{{Interface: "LAN", Address: "192.168.1.2"}}
	outputs := []AudioDevice{{ID: "speakers", Default: true}, {ID: "cable"}}
	for _, tc := range []struct {
		name, capture, mic string
		devices            []AudioDevice
		want               string
	}{
		{"system default before discovery", "", "", nil, ""},
		{"mic only without default", "", "cable", outputs[1:], ""},
		{"explicit playback", "speakers", "", outputs, ""},
		{"different routes", "speakers", "cable", outputs, ""},
		{"missing output", "unplugged", "", outputs, "desktop audio output"},
		{"missing cable", "", "cable", outputs[:1], "microphone return"},
		{"same output", "cable", "cable", outputs, "feedback loop"},
		{"default is the cable", "", "speakers", outputs, "feedback loop"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := Backend{
				Networks: func() ([]Network, error) { return nets, nil },
				Devices:  func() ([]AudioDevice, error) { return tc.devices, nil },
			}
			s := Defaults()
			s.Interface, s.AddressHint = nets[0].Interface, nets[0].Address
			s.CaptureDevice, s.MicrophoneDevice = tc.capture, tc.mic
			err := b.checkRoutes(t.Context(), s).err
			if tc.want == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "Refresh devices") {
				t.Fatalf("want an actionable %q error, got %v", tc.want, err)
			}
		})
	}
}

func TestStartupChecksRemoteOnlyWhenEnabled(t *testing.T) {
	nets := []Network{{Interface: "LAN", Address: "192.168.1.2"}}
	s := Defaults()
	s.Interface, s.AddressHint = nets[0].Interface, nets[0].Address
	var u desktopWindow
	if err := u.validateRemote(s); err != nil {
		t.Fatalf("LAN-only startup depended on remote status: %v", err)
	}
	s.Remote = true
	u.backend.RemoteStatus = func() (string, error) { return "", errors.New("private fixture") }
	err := u.validateRemote(s)
	if err == nil || !strings.Contains(err.Error(), "Import remote config") || !strings.Contains(err.Error(), "Enable remote connections") ||
		!strings.Contains(err.Error(), "turn off") || strings.Contains(err.Error(), "private fixture") {
		t.Fatalf("missing remote config needs a safe recovery message, got %v", err)
	}
	u.backend.RemoteStatus = func() (string, error) { return "https://example.invalid", nil }
	if err := u.validateRemote(s); err != nil {
		t.Fatalf("remote startup after import: %v", err)
	}
}
