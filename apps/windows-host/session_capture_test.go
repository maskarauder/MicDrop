// SPDX-License-Identifier: MPL-2.0

package main

import (
	"errors"
	"testing"

	"github.com/maskarauder/MicDrop/internal/desktop"
	"github.com/maskarauder/MicDrop/internal/diagnostics"
)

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
			got, err := sessionCaptureDevice(source, settings, ui, list)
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
	if _, err := sessionCaptureDevice(diagnostics.DesktopCapture, settings, nil, fail); !errors.Is(err, unavailable) {
		t.Fatalf("lost enumeration error: %v", err)
	}
	for _, source := range []diagnostics.Source{diagnostics.PhoneMicrophone, diagnostics.StereoProbe, diagnostics.DuplexProbe} {
		if _, err := sessionCaptureDevice(source, settings, nil, fail); err != nil {
			t.Fatalf("CLI source %d unexpectedly enumerated outputs: %v", source, err)
		}
		cableOnly := func() ([]desktop.AudioDevice, error) {
			return []desktop.AudioDevice{{ID: "cable"}}, nil
		}
		if _, err := sessionCaptureDevice(source, settings, &desktopStream{}, cableOnly); err != nil {
			t.Fatalf("source %d required a default: %v", source, err)
		}
	}
}
