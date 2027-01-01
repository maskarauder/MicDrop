// SPDX-License-Identifier: MPL-2.0

package main

import (
	"context"
	"errors"
	"testing"

	"github.com/maskarauder/MicDrop/internal/desktop"
	"github.com/maskarauder/MicDrop/internal/diagnostics"
)

func TestSessionCaptureHonorsStopDuringRejoin(t *testing.T) {
	settings := desktop.Settings{MicrophoneDevice: "cable"}
	failure := errors.New("device lookup failed")
	for _, tc := range []struct {
		name    string
		source  diagnostics.Source
		before  bool
		listErr error
	}{
		{"before devices", diagnostics.DesktopCapture, true, nil},
		{"during playback lookup", diagnostics.DesktopCapture, false, nil},
		{"during duplex lookup", diagnostics.DuplexCapture, false, nil},
		{"during cable lookup", diagnostics.PhoneMicrophone, false, nil},
		{"during failed lookup", diagnostics.DesktopCapture, false, failure},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, stop := context.WithCancel(t.Context())
			defer stop()
			if tc.before {
				stop()
			}
			calls := 0
			list := func() ([]desktop.AudioDevice, error) {
				calls++
				stop() // Stop host while the phone's per-session inventory runs.
				return []desktop.AudioDevice{{ID: "speakers", Default: true}, {ID: "cable"}}, tc.listErr
			}
			// A nil error lets the factory enter native peer setup.
			got, err := sessionCaptureDevice(ctx, tc.source, settings, &desktopStream{}, list)
			if ctx.Err() == nil || !errors.Is(err, context.Canceled) || got != "" {
				t.Errorf("after Stop got %q, %v, want no endpoint and cancellation", got, err)
			}
			if tc.before && calls != 0 || !tc.before && calls != 1 {
				t.Errorf("unexpected inventory calls after Stop: %d", calls)
			}
		})
	}
}

func TestSessionCaptureTracksDefaultPerOffer(t *testing.T) {
	for _, ui := range []*desktopStream{nil, {}} {
		current, calls := "A", 0
		list := func() ([]desktop.AudioDevice, error) {
			calls++
			return []desktop.AudioDevice{
				{ID: "A", Default: current == "A"},
				{ID: "B", Default: current == "B"},
				{ID: "cable", Default: current == "cable"},
			}, nil
		}
		settings := desktop.Settings{MicrophoneDevice: "cable"}
		check := func(source diagnostics.Source, want string) {
			t.Helper()
			before := calls
			got, err := sessionCaptureDevice(t.Context(), source, settings, ui, list)
			if calls != before+1 || got != want || (err != nil) != (want == "") {
				t.Fatalf("desktop=%t default=%q selection=%q source=%d got %q, %v in %d lookups, want %q",
					ui != nil, current, settings.CaptureDevice, source, got, err, calls-before, want)
			}
		}
		check(diagnostics.DesktopCapture, "A")
		current = "B"
		check(diagnostics.DuplexCapture, "B")
		check(diagnostics.DesktopCapture, "B")
		current = "A"
		check(diagnostics.DuplexCapture, "A")
		current = "cable"
		check(diagnostics.DuplexCapture, "")
		check(diagnostics.DesktopCapture, "")
		current = ""
		check(diagnostics.DesktopCapture, "")
		settings.CaptureDevice = "B"
		check(diagnostics.DesktopCapture, "B")
		current = "A"
		check(diagnostics.DuplexCapture, "B")
		settings.CaptureDevice = "unplugged"
		check(diagnostics.DesktopCapture, "")
	}
}

func TestSessionCaptureOnlyRequiresDefaultForLoopback(t *testing.T) {
	unavailable := errors.New("cannot enumerate outputs")
	fail := func() ([]desktop.AudioDevice, error) { return nil, unavailable }
	settings := desktop.Settings{MicrophoneDevice: "cable"}
	if _, err := sessionCaptureDevice(t.Context(), diagnostics.DesktopCapture, settings, nil, fail); !errors.Is(err, unavailable) {
		t.Fatalf("lost enumeration error: %v", err)
	}
	for _, source := range []diagnostics.Source{diagnostics.PhoneMicrophone, diagnostics.StereoProbe, diagnostics.DuplexProbe} {
		if _, err := sessionCaptureDevice(t.Context(), source, settings, nil, fail); err != nil {
			t.Fatalf("CLI source %d unexpectedly enumerated outputs: %v", source, err)
		}
		cableOnly := func() ([]desktop.AudioDevice, error) {
			return []desktop.AudioDevice{{ID: "cable"}}, nil
		}
		if _, err := sessionCaptureDevice(t.Context(), source, settings, &desktopStream{}, cableOnly); err != nil {
			t.Fatalf("source %d required a default: %v", source, err)
		}
	}
}

func TestSessionCaptureRejoinAfterDeviceRemoval(t *testing.T) {
	settings := desktop.Settings{CaptureDevice: "speakers", MicrophoneDevice: "cable"}
	speakers := desktop.AudioDevice{ID: "speakers"}
	cable := desktop.AudioDevice{ID: "cable"}
	other := desktop.AudioDevice{ID: "other", Default: true}
	inventory := []desktop.AudioDevice{speakers, cable, other}
	list := func() ([]desktop.AudioDevice, error) { return inventory, nil }
	if err := desktop.ValidateDevices(settings, inventory); err != nil {
		t.Fatal(err)
	}
	for _, removed := range []desktop.AudioDevice{speakers, cable} {
		inventory = []desktop.AudioDevice{other}
		if removed == speakers {
			inventory = append(inventory, cable)
		} else {
			inventory = append(inventory, speakers)
		}
		if desktop.ValidateDevices(settings, inventory) == nil {
			t.Fatalf("host startup accepted missing %s", removed.ID)
		}
		for _, ui := range []*desktopStream{nil, {}} {
			for _, tc := range []struct {
				source  diagnostics.Source
				wantErr bool
			}{
				{diagnostics.DesktopCapture, removed == speakers},
				{diagnostics.DuplexCapture, true},
				{diagnostics.PhoneMicrophone, ui != nil && removed == cable},
				{diagnostics.StereoProbe, false},
				{diagnostics.DuplexProbe, ui != nil && removed == cable},
			} {
				got, err := sessionCaptureDevice(t.Context(), tc.source, settings, ui, list)
				if (err != nil) != tc.wantErr || (err == nil && got != settings.CaptureDevice) {
					t.Errorf("removed %s, desktop=%t source=%d: got %q, %v, want error=%t without fallback", removed.ID, ui != nil, tc.source, got, err, tc.wantErr)
				}
			}
		}
		inventory = append(inventory, removed)
		if got, err := sessionCaptureDevice(t.Context(), diagnostics.DuplexCapture, settings, &desktopStream{}, list); err != nil || got != speakers.ID {
			t.Fatalf("reconnecting after restoring %s: got %q, %v", removed.ID, got, err)
		}
	}
}

func TestSessionCapturePreservesFeedbackGuardAcrossPhones(t *testing.T) {
	list := func() ([]desktop.AudioDevice, error) {
		return []desktop.AudioDevice{{ID: "cable", Default: true}}, nil
	}
	for _, capture := range []string{"", "cable"} {
		settings := desktop.Settings{CaptureDevice: capture, MicrophoneDevice: "cable"}
		for _, source := range []diagnostics.Source{diagnostics.DesktopCapture, diagnostics.DuplexCapture,
			diagnostics.PhoneMicrophone, diagnostics.StereoProbe, diagnostics.DuplexProbe} {
			if _, err := sessionCaptureDevice(t.Context(), source, settings, &desktopStream{}, list); err == nil {
				t.Errorf("same endpoint accepted for selection=%q source=%d", capture, source)
			}
		}
	}
}
