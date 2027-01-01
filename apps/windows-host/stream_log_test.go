// SPDX-License-Identifier: MPL-2.0

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/maskarauder/MicDrop/internal/desktop"
	"github.com/maskarauder/MicDrop/internal/diagnostics"
	"github.com/maskarauder/MicDrop/internal/i18n"
)

func TestDesktopRequiredListenerFailureFooter(t *testing.T) {
	for _, active := range []bool{false, true} {
		name := "idle"
		if active {
			name = "active_with_warnings"
		}
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				stderr := &desktopErrors{}
				cleanup := make(chan struct{})
				run := func(_ context.Context, _ desktop.Settings, _ <-chan desktop.Command, emit func(desktop.Event)) error {
					ui := &desktopStream{Emit: emit}
					emit(desktop.Event{Kind: "ready"})
					if active {
						emit(desktop.Event{Kind: "phones", Phones: []desktop.Phone{{Key: "phone"}}})
						// Leave a real warning and a newer success in the UI queue.
						emit(desktop.Event{Kind: "session_begin", Session: 1, PhoneKey: "phone"})
						emit(desktop.Event{Kind: "session_end", Session: 1, Message: "receiver_failure"})
						emit(desktop.Event{Kind: "session_begin", Session: 2, PhoneKey: "phone"})
						emit(desktop.Event{Kind: "session_status", Session: 2, State: "connected"})
						fmt.Fprintln(stderr, desktop.LogRetentionWarning)
						emit(desktop.Event{Kind: "message", Message: desktop.LogRetentionWarning})
					}
					ui.requiredListenerStopped(stderr)
					<-cleanup // The peer and log can take longer to close than a UI poll.
					if active {
						// Cleanup can write more diagnostics before the stream returns.
						ui.sessionLogIncomplete(stderr)
						emit(desktop.Event{Kind: "session_end", Session: 2, Message: "listener_stopped"})
					}
					return ui.runResult(1, stderr)
				}
				c := desktop.NewController(desktop.Backend{Run: run})
				if err := c.Start(desktop.Defaults()); err != nil {
					t.Fatal(err)
				}
				synctest.Wait()
				during := c.Snapshot()
				if during.Phase != "stopping" || during.SessionState != "" || during.HasActiveSession() != active {
					t.Errorf("listener cleanup: phase=%s state=%q active=%v", during.Phase, during.SessionState, during.HasActiveSession())
				}
				if active {
					if rows := during.Connections; len(rows) != 1 || rows[0].Session != 0 || rows[0].State != "disconnected" {
						t.Errorf("connection during listener cleanup: %+v", rows)
					}
					if notes := c.Notices(); len(notes) != 1 || !notes[0].Warning {
						t.Errorf("expected only the earlier failure, got %+v", notes)
					}
					if c.Command(desktop.Command{Action: "device_audio", Value: "phone", Audio: &desktop.DeviceAudioState{Muted: true}}) == nil {
						t.Error("accepted Mute after the command loop ended")
					}
				}
				close(cleanup)
				synctest.Wait()
				s := c.Snapshot()
				if s.Phase != "stopped" || !s.Failed || s.HasActiveSession() {
					t.Fatal("listener failure did not stop the host", s.Phase, s.Failed)
				}
				if s.Message != "This computer stopped accepting connections. Choose Start host when available." {
					t.Errorf("final footer = %q", s.Message)
				}
				if active {
					if notes := c.Notices(); len(notes) != 2 || !notes[0].Warning || notes[0].Message != s.Message || !notes[1].Warning {
						t.Errorf("lost session or host failure during cleanup: %+v", notes)
					}
				}
				got := stderr.String()
				if !strings.Contains(got, "Control listener stopped") || active &&
					(!strings.Contains(got, desktop.LogRetentionWarning) || !strings.Contains(got, "Combined log incomplete")) {
					t.Errorf("lost diagnostics: %q", got)
				}
			})
		})
	}
}

func TestDesktopListenerResultPreservesOtherDiagnostics(t *testing.T) {
	stderr := &desktopErrors{}
	var cli *desktopStream
	cli.requiredListenerStopped(stderr)
	if stderr.String() != "Control listener stopped\n" {
		t.Fatal("unexpected CLI output", stderr.String())
	}
	ui := &desktopStream{}
	stderr = &desktopErrors{}
	fmt.Fprintln(stderr, "Direct LAN signaling stopped; remote rendezvous remains available.")
	if err := ui.runResult(0, stderr); err != nil {
		t.Fatal("optional listener warning changed a normal Stop", err)
	}
	stderr = &desktopErrors{}
	fmt.Fprintln(stderr, "Cannot listen on that address/port")
	want := i18n.Tf("errors.host_stopped", "err", "Cannot listen on that address/port")
	if err := ui.runResult(1, stderr); err == nil || err.Error() != want {
		t.Fatal("startup failure lost its cause", err)
	}
}

func TestDesktopListenerFailureUsesSessionTranslation(t *testing.T) {
	defer i18n.SetLocale(i18n.Locale())
	for _, locale := range i18n.Supported() {
		i18n.SetLocale(locale)
		ui, stderr := &desktopStream{Emit: func(desktop.Event) {}}, &desktopErrors{}
		ui.requiredListenerStopped(stderr)
		want := i18n.T("controller.ending.listener_stopped")
		if err := ui.runResult(1, stderr); err == nil || err.Error() != want {
			t.Errorf("%s footer = %v, want %q", locale, err, want)
		}
	}
}

func TestDesktopLogCreationFailureIsVisibleWithoutExposingPath(t *testing.T) {
	dir := t.TempDir()
	blocked := filepath.Join(dir, "private-folder-name")
	if err := os.WriteFile(blocked, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	var events []desktop.Event
	ui := &desktopStream{Emit: func(e desktop.Event) { events = append(events, e) }}
	stderr := &desktopErrors{}
	logger, path := ui.openSessionLog(dir, diagnostics.DesktopCapture, time.Now(), stderr)
	if logger == nil || path == "" || logger.Close("test") != nil || len(events) != 0 || stderr.String() != "" {
		t.Fatal("healthy log creation reported a warning")
	}
	logger, path = ui.openSessionLog(blocked, diagnostics.DesktopCapture, time.Now(), stderr)
	if logger != nil || path != "" || !strings.Contains(stderr.String(), "Could not create") {
		t.Fatal("missing CLI diagnostic or unexpected log file")
	}
	if !reflect.DeepEqual(events, []desktop.Event{{Kind: "log_incomplete"}}) {
		t.Fatal("expected one path-free warning for the desktop")
	}
	if data, err := os.ReadFile(blocked); err != nil || string(data) != "keep" {
		t.Fatal("changed an existing file", err)
	}
}

func TestIncompleteLogGuidanceForDesktopAndConsole(t *testing.T) {
	var events []desktop.Event
	ui := &desktopStream{Emit: func(e desktop.Event) { events = append(events, e) }}
	for _, stream := range []*desktopStream{nil, ui} {
		stderr := &desktopErrors{}
		stream.sessionLogIncomplete(stderr)
		if !strings.Contains(stderr.String(), "Copy last stream report") || strings.Contains(stderr.String(), "logging stopped") {
			t.Fatalf("missing fallback or incorrect claim that logging stopped: %q", stderr.String())
		}
	}
	if !reflect.DeepEqual(events, []desktop.Event{{Kind: "log_incomplete"}}) {
		t.Fatal("a log warning must not forward private details")
	}
}

func TestConsoleDistinguishesDroppedRecordsFromFinalizationFailure(t *testing.T) {
	for _, tc := range []struct {
		incomplete bool
		err        error
		want       string
	}{
		{false, nil, "finalized"},
		{true, nil, "missing records"},
		{true, errors.New("write failed"), "finalization incomplete"},
		{false, errors.New("finalization timed out"), "finalization incomplete"},
	} {
		stdout, stderr := &desktopErrors{}, &desktopErrors{}
		reportSessionLog("test.jsonl", "receiver_stop", tc.incomplete, tc.err, stdout, stderr)
		if !strings.Contains(stdout.String(), tc.want) || !strings.Contains(stdout.String(), "test.jsonl") {
			t.Fatalf("expected %q and log path, got %q", tc.want, stdout.String())
		}
		if (tc.err == nil && stderr.String() != "") || (tc.err != nil && !strings.Contains(stderr.String(), tc.err.Error())) {
			t.Fatalf("incorrect error for %v: %q", tc.err, stderr.String())
		}
	}
}

func TestConsoleRefersToFailureDetailsOnlyInCompleteLogs(t *testing.T) {
	for _, reason := range []string{"offer_failed", "microphone_bridge_failed"} {
		for _, tc := range []struct {
			path       string
			incomplete bool
			wantHint   bool
		}{
			{"", false, false},
			{"test.jsonl", true, false},
			{"test.jsonl", false, true},
		} {
			stdout, stderr := &desktopErrors{}, &desktopErrors{}
			reportSessionLog(tc.path, reason, tc.incomplete, nil, stdout, stderr)
			if strings.Contains(stderr.String(), "Check the combined log") != tc.wantHint || (tc.path == "" && stdout.String() != "") {
				t.Fatalf("%s with %+v: %q %q", reason, tc, stdout.String(), stderr.String())
			}
		}
	}
}
