// SPDX-License-Identifier: MPL-2.0

package main

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/maskarauder/MicDrop/internal/desktop"
	"github.com/maskarauder/MicDrop/internal/diagnostics"
)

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
