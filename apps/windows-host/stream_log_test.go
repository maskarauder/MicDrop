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

func TestDesktopLogWarningForWriteAndFinalizationFailures(t *testing.T) {
	var events []desktop.Event
	ui := &desktopStream{Emit: func(e desktop.Event) { events = append(events, e) }}
	stderr := &desktopErrors{}
	ui.sessionLogClosed("disabled", nil, stderr)
	ui.sessionLogClosed("closed", nil, stderr)
	if len(events) != 0 || stderr.String() != "" {
		t.Fatal("logging off or successful close reported a failure")
	}
	ui.sessionLogStopped(stderr)
	ui.sessionLogClosed("full", nil, stderr)
	err := errors.New("private filesystem detail")
	ui.sessionLogClosed("unavailable", err, stderr)
	ui.sessionLogClosed("closed", errors.New("finalization timed out"), stderr)
	if len(events) != 4 || !strings.Contains(stderr.String(), err.Error()) || !strings.Contains(stderr.String(), "logging stopped") {
		t.Fatal("log failure missed by desktop or CLI")
	}
	for _, event := range events {
		if !reflect.DeepEqual(event, desktop.Event{Kind: "log_incomplete"}) {
			t.Fatal("a log warning must not forward private details")
		}
	}
	// The same paths also run in the CLI without a desktop stream.
	var cli *desktopStream
	cli.sessionLogStopped(stderr)
	cli.sessionLogClosed("unavailable", err, stderr)
}
