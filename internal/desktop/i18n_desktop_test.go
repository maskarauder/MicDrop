// SPDX-License-Identifier: MPL-2.0

package desktop

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/maskarauder/MicDrop/internal/i18n"
	"github.com/maskarauder/MicDrop/internal/phonecontrol"
	"github.com/maskarauder/MicDrop/internal/updater"
)

func assertNoUnresolvedPlaceholder(t *testing.T, label, text string) {
	t.Helper()
	if strings.TrimSpace(text) == "" {
		t.Errorf("%s: got empty text", label)
		return
	}
	if strings.Contains(text, "{") || strings.Contains(text, "}") {
		t.Errorf("%s: unresolved placeholder in %q", label, text)
	}
}

func TestControllerStateMachineAcrossLocales(t *testing.T) {
	defer i18n.SetLocale("en")

	for _, loc := range i18n.Supported() {
		t.Run(loc, func(t *testing.T) {
			i18n.SetLocale(loc)
			c, emit, _ := testController(t, nil)

			// 1. ReplaceOnStop handles localized LAN control guidance.
			lanMsg := i18n.Tf("connection.lan_control", "addr", "192.168.1.50:9844")
			emit(Event{Kind: "ready", Message: lanMsg, ReplaceOnStop: true})
			if got := c.Snapshot(); got.Message != lanMsg || !got.replaceOnStop {
				t.Fatalf("ready guidance = (%q, replaceOnStop=%v), want (%q, true)", got.Message, got.replaceOnStop, lanMsg)
			}

			// 2. Invitation -> pending -> approval notice cleared by flag, not English title.
			emit(Event{Kind: "invitation", Link: "micdrop://pair/v1/test", Expires: time.Now().Add(time.Minute)})
			if got := c.Snapshot().Message; got != i18n.T("phones.invitation_prompt") {
				t.Fatalf("invitation message = %q, want %q", got, i18n.T("phones.invitation_prompt"))
			}
			emit(Event{Kind: "pending", Pending: Pending{ID: "ABCD-1234", Name: "Pixel", Key: "k1"}})
			if got := c.Snapshot(); got.Status != i18n.T("status.check_request_id") || got.Message != i18n.T("phones.approve_hint") {
				t.Fatalf("pending snapshot = (%q, %q)", got.Status, got.Message)
			}
			emit(Event{Kind: "pairing_closed", Message: i18n.T("phones.rejected")})
			if notices := c.Notices(); len(notices) != 0 {
				t.Fatalf("approval notice survived pairing_closed in %s: %+v", loc, notices)
			}

			// 3. Expired invitation replaces invitation prompt with localized expiry text.
			emit(Event{Kind: "invitation", Link: "micdrop://pair/v1/expired", Expires: time.Now().Add(-time.Second)})
			if got := c.Snapshot().Message; got != i18n.T("phones.pairing_expired") {
				t.Fatalf("expired message = %q, want %q", got, i18n.T("phones.pairing_expired"))
			}

			// 4. Default phone name filtering uses localized generic connected notice.
			emit(Event{Kind: "phones", Phones: []Phone{{Name: i18n.T("phones.paired_phone"), Key: "k2"}}})
			emit(Event{Kind: "session_begin", Session: 1, PhoneKey: "k2"})
			emit(Event{Kind: "session_status", Session: 1, State: "connected"})
			notices := c.Notices()
			if len(notices) != 1 || notices[0].Message != i18n.T("controller.notice_connected_generic") {
				t.Fatalf("default phone notice = %+v, want generic %q", notices, i18n.T("controller.notice_connected_generic"))
			}

			// 5. Log retention warning deduplicates via showingLogRetention flag.
			<-c.Stop()
			c2, emit2, _ := testController(t, nil)
			emit2(Event{Kind: "message", Message: LogRetentionWarning})
			if got := c2.Snapshot(); got.Message != i18n.T("footer.log_retention_warning") || got.logWarning() != "" {
				t.Fatalf("retention in empty footer = (%q, %q)", got.Message, got.logWarning())
			}
			<-c2.Stop()
			if got := c2.Snapshot(); got.Message != i18n.T("controller.msg_stopped_guide") || got.logWarning() != i18n.T("footer.log_prune_short") {
				t.Fatalf("retention after stop = (%q, %q)", got.Message, got.logWarning())
			}

			// 6. All session endings resolve cleanly without unresolved placeholders.
			for reason := range sessionEndings {
				msg, known := sessionEnding(Event{Kind: "session_end", Message: reason})
				if !known {
					t.Errorf("sessionEnding(%q) marked unknown", reason)
				}
				assertNoUnresolvedPlaceholder(t, loc+":ending:"+reason, msg)
			}
			capMsg, capKnown := sessionEnding(Event{Kind: "session_end", Message: "audio_session_lost", CaptureFailed: true})
			if !capKnown || capMsg != i18n.T("controller.ending.capture_failed") {
				t.Errorf("capture failure ending = (%q, %v)", capMsg, capKnown)
			}
		})
	}
}

func TestPhoneControlLocalizationPreservesWireContract(t *testing.T) {
	defer i18n.SetLocale("en")

	if phoneGroupWire != [3]string{"Live", "Audio", "Advanced"} {
		t.Fatalf("canonical wire groups altered: %v", phoneGroupWire)
	}
	for _, loc := range []string{"es", "de", "ja"} {
		t.Run(loc, func(t *testing.T) {
			i18n.SetLocale(loc)
			labels := phoneGroupLabels()
			if len(labels) != 3 || labels[0] == "" || labels[1] == "" || labels[2] == "" {
				t.Fatalf("invalid group labels: %v", labels)
			}
			field := phonecontrol.Field{
				Key:   "audio.fast_recovery",
				Group: "Audio",
				Label: "Fast buffer recovery",
				Kind:  "bool",
				Value: json.RawMessage("true"),
			}
			if got := phoneFieldLabel(field); got == "" || got == field.Label {
				t.Errorf("expected translated field label in %s, got %q", loc, got)
			}
			choice := phonecontrol.Choice{Value: "LAN_FIRST", Label: "LAN → rendezvous"}
			if got := phoneChoiceLabel(choice); got == "" {
				t.Errorf("empty choice label in %s", loc)
			}
			suffixed := phonecontrol.Choice{Value: "bt1", Label: "Pixel Buds (in use)"}
			if got := phoneChoiceLabel(suffixed); !strings.HasPrefix(got, "Pixel Buds") || strings.HasSuffix(got, " (in use)") {
				t.Errorf("expected localized suffix preserving device name in %s, got %q", loc, got)
			}
			ack := "Phone settings changed. Reload and try again."
			if got := phoneAckMessage(ack); got == "" || got == ack {
				t.Errorf("expected localized ack in %s, got %q", loc, got)
			}
		})
	}
}

func TestPhoneRowConnectionTransitionAcrossLocales(t *testing.T) {
	defer i18n.SetLocale("en")

	for _, loc := range i18n.Supported() {
		t.Run(loc, func(t *testing.T) {
			i18n.SetLocale(loc)
			c, emit, _ := testController(t, nil)
			emit(Event{Kind: "phones", Phones: []Phone{{Name: "Alpha", Key: "a"}, {Name: "Beta", Key: "b"}}})
			emit(Event{Kind: "session_begin", Session: 1, PhoneKey: "a"})
			emit(Event{Kind: "session_status", Session: 1, State: "connected"})
			emit(Event{Kind: "session_begin", Session: 2, PhoneKey: "b"})

			// The desktop refreshes the list only when a key or rendered row changes.
			rows := func(betaState string) (string, string) {
				t.Helper()
				byKey := make(map[string]DeviceConnection)
				for _, row := range c.Snapshot().Connections {
					byKey[row.Key] = row
				}
				if byKey["a"].State != "connected" || byKey["b"].State != betaState {
					t.Fatalf("unexpected states: Alpha=%q Beta=%q", byKey["a"].State, byKey["b"].State)
				}
				return deviceRowLabel(byKey["a"]), deviceRowLabel(byKey["b"])
			}
			alpha, joining := rows("connecting")
			emit(Event{Kind: "session_status", Session: 2, State: "connected"})
			stillAlpha, joined := rows("connected")
			if joined == joining {
				t.Errorf("Beta has the same connecting and connected row: %q", joined)
			}
			if stillAlpha != alpha {
				t.Errorf("Alpha changed from %q to %q while Beta connected", alpha, stillAlpha)
			}
		})
	}
}

func TestDesktopLabelsAndUpdatesAcrossLocales(t *testing.T) {
	defer i18n.SetLocale("en")

	now := time.Now()
	for _, loc := range i18n.Supported() {
		t.Run(loc, func(t *testing.T) {
			i18n.SetLocale(loc)

			paused := DeviceConnection{Key: "abcdef123456", Name: "Phone", State: "paused", HostMuted: true}
			row := deviceRowLabel(paused)
			assertNoUnresolvedPlaceholder(t, loc+":row", row)
			if strings.Contains(row, "(last reported)") {
				t.Errorf("row label leaked English suffix: %q", row)
			}

			rtt, jitter, buf, queue := 12.0, 3.0, 24.0, 18.0
			connected := DeviceConnection{
				Key:       "abcdef123456",
				Name:      "Phone",
				State:     "connected",
				Mode:      ModeDuplex,
				UpdatedAt: now,
				MetricsAt: now,
				Metrics:   ConnectionMetrics{RTTMS: &rtt, JitterMS: &jitter, PlaybackBufferMS: &buf, OutputQueueMS: &queue},
			}
			assertNoUnresolvedPlaceholder(t, loc+":metrics", connectionMetricsLabel(connected, now))
			assertNoUnresolvedPlaceholder(t, loc+":duplexMic", duplexMicLabel(DeviceConnection{
				Key:       "abcdef123456",
				State:     "connected",
				Mode:      ModeDuplexMuted,
				UpdatedAt: now,
				MetricsAt: now,
			}, now))

			rel := updater.Release{Version: "9.9.9", PageURL: updater.ReleasePageBaseURL + "9.9.9"}
			m := newUpdateManager(Backend{
				CheckUpdate: func(context.Context, bool) (*updater.Release, error) { return &rel, nil },
			})
			defer m.Close()
			m.runCheck(true)
			snap := m.Snapshot()
			assertNoUnresolvedPlaceholder(t, loc+":updateBanner", snap.BannerText)
			assertNoUnresolvedPlaceholder(t, loc+":updateAction", snap.ActionLabel)
			assertNoUnresolvedPlaceholder(t, loc+":updateStatus", snap.StatusText)
		})
	}
}
