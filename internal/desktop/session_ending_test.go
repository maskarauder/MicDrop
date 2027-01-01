// SPDX-License-Identifier: MPL-2.0

package desktop

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Reasons with their own handling in the controller: a pause or an interruption is a state, not an ending.
var sessionStates = map[string]bool{
	"receiver_pause": true, "receiver_focus_lost": true,
	"receiver_focus_lost_transient": true, "receiver_focus_lost_permanent": true,
}

// Every reason the host can end a session with, read from the code that produces them.
func sessionEndReasons(t *testing.T) map[string]bool {
	t.Helper()
	produced := regexp.MustCompile(`(?:\bstop\(|\bfinish\(current, |\bendReason = |\breason :?= )"([a-z_]+)"|:\s+"(receiver_[a-z_]+)"`)
	reasons := map[string]bool{}
	for _, pattern := range []string{"../session/*.go", "../../apps/windows-host/stream.go"} {
		files, err := filepath.Glob(pattern)
		if err != nil || len(files) == 0 {
			t.Fatal(pattern, files, err)
		}
		for _, file := range files {
			if strings.HasSuffix(file, "_test.go") {
				continue
			}
			source, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			for _, match := range produced.FindAllStringSubmatch(string(source), -1) {
				reasons[match[1]+match[2]] = true
			}
		}
	}
	return reasons
}

func TestEverySessionEndReasonHasPlainWording(t *testing.T) {
	reasons := sessionEndReasons(t)
	// The scan has to keep finding the reasons, or the test below proves nothing.
	for _, known := range []string{"receiver_timeout", "pairing_timeout", "audio_session_lost", "microphone_bridge_failed",
		"offer_cancelled", "device_revoked", "host_stopped", "receiver_stop", "receiver_pause", "receiver_focus_lost",
		"receiver_output_lost", "listener_stopped", "connection_link_expired"} {
		if !reasons[known] {
			t.Fatalf("the scan no longer finds %q", known)
		}
	}
	for reason := range reasons {
		if sessionStates[reason] {
			continue
		}
		// Only the legacy CLI listener expires. The desktop always uses
		// --paired, where expiring a QR code leaves the listener running.
		if reason == "connection_link_expired" {
			continue
		}
		text, ok := sessionEndings[reason]
		if !ok {
			t.Errorf("%q would be shown as a code: give it a sentence in sessionEndings", reason)
			continue
		}
		if got, known := sessionEnding(Event{Kind: "session_end", Message: reason}); !known || got != text {
			t.Errorf("English message for %q = %q, want %q", reason, got, text)
		}
		// The message area is one line high on every desktop.
		if strings.Contains(text, "_") || !strings.HasSuffix(text, ".") || len(text) > 80 {
			t.Errorf("%q: %q is not one short, plain line", reason, text)
		}
	}
	for reason := range sessionEndings {
		if !reasons[reason] {
			t.Errorf("%q has wording, and nothing ends a session with it", reason)
		}
	}
}

func TestSessionEndShowsTheSentence(t *testing.T) {
	c, emit, _ := testController(t, nil)
	emit(Event{Kind: "session_begin", Session: 1})
	emit(Event{Kind: "session_status", Session: 1, State: "connected"})
	emit(Event{Kind: "session_end", Session: 1, Message: "receiver_timeout"})
	if got := c.Snapshot().Message; got != sessionEndings["receiver_timeout"] || strings.Contains(got, "receiver_timeout") {
		t.Fatalf("message = %q", got)
	}
	// A host newer than this window may know reasons it does not.
	emit(Event{Kind: "session_begin", Session: 2})
	emit(Event{Kind: "session_end", Session: 2, Message: "reason_from_a_newer_host"})
	if got := c.Snapshot().Message; got != "Last session: reason_from_a_newer_host" {
		t.Fatalf("message = %q", got)
	}
	// Pausing keeps its own guidance.
	emit(Event{Kind: "session_begin", Session: 3})
	emit(Event{Kind: "session_end", Session: 3, Message: "receiver_pause"})
	if got := c.Snapshot().Message; !strings.HasPrefix(got, "Paused on the phone.") {
		t.Fatalf("message = %q", got)
	}
}

// The notification for an ended session gives the same sentence. A reason
// without one keeps the general advice, and an ending the user chose sends none.
func TestSessionEndNotificationSaysWhy(t *testing.T) {
	c, emit, _ := testController(t, nil)
	for i, tc := range []struct {
		reason, body  string
		captureFailed bool
	}{
		{"receiver_timeout", sessionEndings["receiver_timeout"], false},
		{"audio_session_lost", sessionEndings["audio_session_lost"], false},
		{"audio_session_lost", captureFailureMessage, true},
		{"microphone_bridge_failed", sessionEndings["microphone_bridge_failed"], false},
		{"microphone_bridge_failed", sessionEndings["microphone_bridge_failed"], true},
		{"reason_from_a_newer_host", "The connection could not continue. Open MicDrop or the phone report for details.", false},
		{"receiver_stop", "", false},
		{"receiver_stop", "", true},
	} {
		c.Notices()
		emit(Event{Kind: "session_begin", Session: uint64(i + 1)})
		emit(Event{Kind: "session_end", Session: uint64(i + 1), Message: tc.reason, CaptureFailed: tc.captureFailed})
		if message := c.Snapshot().Message; tc.reason == "audio_session_lost" && message != tc.body {
			t.Errorf("capture failure %t: message = %q, want %q", tc.captureFailed, message, tc.body)
		}
		notices := c.Notices()
		if tc.body == "" {
			if len(notices) != 0 {
				t.Errorf("%s: notified %+v", tc.reason, notices)
			}
			continue
		}
		if len(notices) != 1 || notices[0].Title != "Phone connection ended" || notices[0].Message != tc.body || !notices[0].Warning {
			t.Errorf("%s: notices = %+v, want one warning saying %q", tc.reason, notices, tc.body)
		}
	}
}

// With more than one phone, the notification has to say which one ended.
func TestSessionEndNotificationNamesThePhone(t *testing.T) {
	c, emit, _ := testController(t, nil)
	named, unnamed := strings.Repeat("c3", 32), strings.Repeat("d4", 32)
	emit(Event{Kind: "phones", Phones: []Phone{{Name: "Alpha", Key: named}, {Name: "Paired phone", Key: unnamed}}})
	for session, key := range map[uint64]string{1: named, 2: unnamed} {
		emit(Event{Kind: "session_begin", Session: session, PhoneKey: key})
		emit(Event{Kind: "session_status", Session: session, State: "connected"})
	}
	for session, want := range map[uint64]string{1: "Alpha: " + sessionEndings["receiver_timeout"], 2: sessionEndings["receiver_timeout"]} {
		c.Notices()
		emit(Event{Kind: "session_end", Session: session, Message: "receiver_timeout"})
		if notices := c.Notices(); len(notices) != 1 || notices[0].Message != want {
			t.Errorf("session %d: notices = %+v, want %q", session, notices, want)
		}
	}
}
