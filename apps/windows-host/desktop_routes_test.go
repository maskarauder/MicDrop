// SPDX-License-Identifier: MPL-2.0

package main

import (
	"context"
	"errors"
	"testing"

	"github.com/maskarauder/MicDrop/internal/desktop"
)

func TestDesktopRoutesHonorStopDuringStartup(t *testing.T) {
	settings := desktop.Defaults()
	settings.Interface, settings.AddressHint = "LAN", "192.168.1.2"
	settings.CaptureDevice = "speakers"
	current := desktop.Network{Interface: "LAN", Address: "192.168.1.3"}
	failure := errors.New("inventory failed")
	for _, tc := range []struct {
		name, stop, fail, calls string
		want                    error
	}{
		{"already stopped", "before", "", "", context.Canceled},
		{"stop during adapters", "net", "", "net", context.Canceled},
		{"stop during adapter error", "net", "net", "net", context.Canceled},
		{"stop during devices", "audio", "", "net audio", context.Canceled},
		{"stop during device error", "audio", "audio", "net audio", context.Canceled},
		{"adapter error", "", "net", "net", failure},
		{"device error", "", "audio", "net audio", failure},
		{"current address", "", "", "net audio", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, stop := context.WithCancel(context.Background())
			defer stop()
			var calls string
			finish := func(stage string) error {
				if tc.stop == stage {
					stop()
				}
				if tc.fail == stage {
					return failure
				}
				return nil
			}
			if tc.stop == "before" {
				stop()
			}
			networks := func() ([]desktop.Network, error) {
				calls += "net"
				return []desktop.Network{current}, finish("net")
			}
			devices := func() ([]desktop.AudioDevice, error) {
				calls += " audio"
				return []desktop.AudioDevice{{ID: "speakers"}}, finish("audio")
			}
			got, err := checkDesktopRoutes(ctx, settings, networks, devices)
			if !errors.Is(err, tc.want) || calls != tc.calls {
				t.Fatalf("calls %q, error %v, want %q, %v", calls, err, tc.calls, tc.want)
			}
			if err == nil && got != current {
				t.Fatalf("got %+v, want current adapter %+v", got, current)
			}
		})
	}
}

func TestDesktopRoutesRequireTheSelectedDevices(t *testing.T) {
	settings := desktop.Defaults()
	settings.Interface, settings.CaptureDevice = "LAN", "speakers"
	adapter := desktop.Network{Interface: "Other", Address: "192.168.1.2"}
	networks := func() ([]desktop.Network, error) { return []desktop.Network{adapter}, nil }
	checkedAudio := false
	devices := func() ([]desktop.AudioDevice, error) {
		checkedAudio = true
		return []desktop.AudioDevice{{ID: "other", Default: true}}, nil
	}
	if _, err := checkDesktopRoutes(t.Context(), settings, networks, devices); err == nil || checkedAudio {
		t.Fatal("missing adapter must stop the check before audio enumeration")
	}
	adapter.Interface = settings.Interface
	if _, err := checkDesktopRoutes(t.Context(), settings, networks, devices); err == nil || !checkedAudio {
		t.Fatal("missing speakers must not fall back to the default")
	}
}
