package session

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/maskarauder/MicDrop/internal/rtc"
)

// The headers arrive first, then the body at the specified fake time.
type delayedBody struct {
	*strings.Reader
	now     *time.Time
	arrival time.Time
}

func (b delayedBody) Read(p []byte) (int, error) {
	*b.now = b.arrival
	return b.Reader.Read(p)
}

func TestDeadlinesApplyWhenRequestBodyArrives(t *testing.T) {
	for _, tc := range []struct {
		path, body, reason string
	}{
		{"answer", `{"version":3,"sdp":"answer"}`, "pairing_timeout"},
		{"status", strings.Replace(androidReport, `"version":1`, `"version":3`, 1), "receiver_timeout"},
		{"microphone", `{"version":3,"muted":false}`, "receiver_timeout"},
		{"recover-answer", restartAnswer, "audio_session_lost"},
		{"recover-offer", firstRestart, "audio_session_lost"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			for _, late := range []bool{false, true} {
				var s *Server
				var p *restartPeer
				var now *time.Time
				var token string
				if tc.path == "answer" {
					s, p, now, token = timedSession(t)
				} else {
					s, p, now, token = recoverySession(t, tc.path == "microphone")
				}
				deadline := now.Add(s.heartbeatLimit())
				message := "Session expired\n"
				switch tc.reason {
				case "pairing_timeout":
					deadline = now.Add(s.setupLimit())
				case "audio_session_lost":
					if w := call(s, "/recover-offer", token, firstRestart); w.Code != 200 {
						t.Fatal("restart offer")
					}
					deadline = now.Add(s.recoveryLimit())
					message = "Recovery expired\n"
				}
				answers, controls, last := p.answers, len(p.controls), s.lastSeen
				*now = deadline.Add(-time.Second)
				arrival := deadline.Add(-time.Millisecond)
				if late {
					arrival = deadline.Add(time.Millisecond)
				}
				body := delayedBody{strings.NewReader(tc.body), now, arrival}
				r := httptest.NewRequest("POST", "https://paired.test/"+tc.path, body)
				r.Header.Set("Authorization", "Bearer "+token)
				w := httptest.NewRecorder()
				s.ServeHTTP(w, r)
				if !late {
					if w.Code != http.StatusOK {
						t.Fatalf("timely body got %d", w.Code)
					}
					continue
				}
				if w.Code != http.StatusGone || w.Body.String() != message || s.EndReason() != tc.reason {
					t.Fatalf("late body got %d, reason %q", w.Code, s.EndReason())
				}
				if p.answers != answers || len(p.controls) != controls || !s.lastSeen.Equal(last) || s.lastReport != 0 {
					t.Fatal("late request reached native peer or updated heartbeat/report")
				}
			}
		})
	}
}

func TestMicrophoneControlHonorsMediaRecoveryDeadline(t *testing.T) {
	// The heartbeat outlives the media window. A control can arrive after the
	// window ends but before the next watchdog tick observes the lost session.
	for _, tc := range []struct {
		name   string
		offset time.Duration
	}{
		{"before", -time.Millisecond},
		{"at", 0},
		{"after", time.Millisecond},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, p, now, token := recoverySession(t, true)
			if call(s, "/recover-offer", token, firstRestart).Code != 200 ||
				call(s, "/recover-answer", token, restartAnswer).Code != 200 {
				t.Fatal("restart negotiation")
			}
			deadline := s.disconnectedAt.Add(s.recoveryLimit())
			last := s.lastSeen
			*now = deadline.Add(-time.Second)
			body := delayedBody{strings.NewReader(`{"version":3,"muted":false}`), now, deadline.Add(tc.offset)}
			r := httptest.NewRequest("POST", "https://paired.test/microphone", body)
			r.Header.Set("Authorization", "Bearer "+token)
			w := httptest.NewRecorder()
			s.ServeHTTP(w, r)
			if !s.lastSeen.Equal(last) {
				t.Fatal("microphone control renewed the heartbeat")
			}
			if tc.offset < 0 {
				if w.Code != http.StatusOK || p.status.MicrophoneMuted || s.EndReason() != "" {
					t.Fatalf("timely control got %d, reason %q", w.Code, s.EndReason())
				}
				return
			}
			if w.Code != http.StatusGone || s.EndReason() != "audio_session_lost" ||
				len(p.controls) != 1 || !p.status.MicrophoneMuted {
				t.Fatalf("expired control got %d, reason %q, mute calls %v", w.Code, s.EndReason(), p.controls)
			}
		})
	}
}

func TestDesktopUnmuteHonorsSessionDeadlines(t *testing.T) {
	for _, tc := range []struct {
		name         string
		disconnected bool
		offset       time.Duration
		reason       string
	}{
		{"recovering", true, -time.Millisecond, ""},
		{"lost", true, 0, "audio_session_lost"},
		{"heartbeat boundary", false, 0, ""},
		{"no heartbeat", false, time.Millisecond, "receiver_timeout"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, _, _ := microphoneHost(t)
			peer := &hostAudioPeer{}
			peer.status = rtc.Status{State: "connected", Direction: "duplex", MicrophoneMuted: true}
			h.EnableDuplex(func(time.Time, OfferOptions) (Resources, error) {
				return Resources{ID: 1, Peer: peer}, nil
			})
			now := time.Now()
			h.now = func() time.Time { return now }
			if err := h.SetHostAudioMute("phone", true, true); err != nil {
				t.Fatal(err)
			}
			token, current := duplexClaim(t, h)
			if microphoneCall(h, "phone", "/answer", token, `{"version":3,"sdp":"answer"}`).Code != 200 ||
				microphoneCall(h, "phone", "/microphone", token, `{"version":3,"muted":false}`).Code != 200 ||
				!peer.status.MicrophoneMuted || !peer.desktopMuted {
				t.Fatal("expected only the desktop controls to hold both audio paths closed")
			}
			s := current.server
			limit := s.heartbeatLimit()
			if tc.disconnected {
				peer.status.State = "disconnected"
				if _, err := s.Check(); err != nil {
					t.Fatal(err)
				}
				limit = s.recoveryLimit()
			}
			now = now.Add(limit + tc.offset)
			result, err := h.ApplyHostAudioMute("phone", false, false)
			if err != nil || result.Stale || result.Applied != (HostAudioState{}) || h.HostAudioMute("phone") != (HostAudioState{}) {
				t.Fatalf("lost the desktop preference: %+v, %v", result, err)
			}
			if tc.reason == "" {
				if !result.Active || peer.status.MicrophoneMuted || peer.desktopMuted {
					t.Fatal("live desktop control did not apply")
				}
				return
			}
			if result.Active || s.EndReason() != tc.reason || !peer.status.MicrophoneMuted || !peer.desktopMuted {
				t.Fatalf("expired session active=%v reason=%q mute calls=%v deafen calls=%v", result.Active, s.EndReason(), peer.controls, peer.desktopCalls)
			}
			waitSession(t, current)
		})
	}
}

func TestExpiredRecoveryCannotQueuePhoneSettings(t *testing.T) {
	h, now, _ := phoneControlHost(t, nil)
	token, current := phoneControlClaim(t, h, "phone", true)
	snapshot := settingsSnapshot()
	current.resources.Peer.(*cyclePeer).status.State = "disconnected"
	if w := microphoneCall(h, "phone", "/status", token, settingsBody(snapshot)); w.Code != 200 {
		t.Fatal(w.Code)
	}
	*now = now.Add(current.server.recoveryLimit())
	if _, err := h.QueuePhoneSettings("phone", current.resources.ID, settingsEdit(snapshot)); err == nil {
		t.Fatal("queued an undeliverable edit after media recovery expired")
	}
}

func timedOffer(handler http.Handler, token string, recovery, setup int) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "https://192.168.1.2/offer", strings.NewReader(`{"version":3}`))
	r.Header.Set("X-Test-Verified-Identity", "phone")
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	r.Header.Set(recoveryWindowHeader, strconv.Itoa(recovery))
	r.Header.Set(setupWindowHeader, strconv.Itoa(setup))
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	return w
}

func timedSession(t *testing.T) (*Server, *restartPeer, *time.Time, string) {
	t.Helper()
	now := time.Now()
	p := &restartPeer{fakePeer: fakePeer{status: rtc.Status{State: "connected"}}}
	s := New(p, reusableToken, now)
	s.version = 3
	s.now = func() time.Time { return now }
	w := timedOffer(s, reusableToken, 90000, 90000)
	var reply struct {
		Session   string
		Version   int `json:"connection_timeouts_version"`
		Recovery  int `json:"recovery_window_ms"`
		Setup     int `json:"setup_window_ms"`
		Heartbeat int `json:"heartbeat_timeout_ms"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &reply) != nil || reply.Version != 1 ||
		reply.Recovery != 90000 || reply.Setup != 90000 || reply.Heartbeat != 95000 {
		t.Fatalf("deadlines not acknowledged: %d %s", w.Code, w.Body.String())
	}
	return s, p, &now, reply.Session
}

func TestConnectionTimeoutsValidatedBeforeHostAllocatesResources(t *testing.T) {
	calls := 0
	h, err := NewPairedHost(microphoneAuthority{}, func(time.Time, OfferOptions) (Resources, error) {
		calls++
		return Resources{Peer: &restartPeer{}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close("test")
	for _, values := range [][2]int{{0, 45000}, {4999, 45000}, {300001, 45000}, {30000, 9999}, {30000, 120001}} {
		if w := timedOffer(h, "", values[0], values[1]); w.Code != 400 || calls != 0 {
			t.Fatal("invalid settings allocated a peer")
		}
	}
	for _, value := range []string{"", "1e5", "NaN", "-90000", "+90000", "90000,90000"} {
		r := httptest.NewRequest("POST", "/offer", nil)
		r.Header[http.CanonicalHeaderKey(recoveryWindowHeader)] = []string{value}
		if _, ok := readConnectionTimeouts(r, 3); ok {
			t.Fatalf("accepted %q", value)
		}
	}
	r := httptest.NewRequest("POST", "/offer", nil)
	r.Header.Add(recoveryWindowHeader, "90000")
	r.Header.Add(recoveryWindowHeader, "90000")
	if _, ok := readConnectionTimeouts(r, 3); ok {
		t.Fatal("duplicate header accepted")
	}
	if w := timedOffer(h, "", 300000, 120000); w.Code != 200 || calls != 1 {
		t.Fatal("bounded settings rejected")
	}
	if s := activeAttempt(h).server; s.recoveryLimit() != 300*time.Second || s.setupLimit() != 120*time.Second {
		t.Fatal("host discarded headers")
	}
}

func TestCustomMediaDeadlineSurvivesThirtySecondsAndCannotBeReset(t *testing.T) {
	s, p, now, token := timedSession(t)
	if call(s, "/answer", token, `{"version":3,"sdp":"answer"}`).Code != 200 {
		t.Fatal("answer")
	}
	p.status.State = "disconnected"
	if _, err := s.Check(); err != nil {
		t.Fatal(err)
	}
	failed := *now
	*now = failed.Add(40 * time.Second)
	if call(s, "/status", token, "").Code != 200 {
		t.Fatal("old 30/35-second deadline remained")
	}
	if call(s, "/recover-offer", token, firstRestart).Code != 200 {
		t.Fatal("restart")
	}
	*now = failed.Add(89 * time.Second)
	if call(s, "/status", token, "").Code != 200 {
		t.Fatal("ended before custom deadline")
	}
	*now = failed.Add(90 * time.Second)
	if call(s, "/recover-offer", token, firstRestart).Code != 410 || s.EndReason() != "audio_session_lost" {
		t.Fatal("restart reset deadline")
	}
}

func TestCustomHeartbeatExpiresOnWatchdogAndLateRequest(t *testing.T) {
	for _, watchdog := range []bool{false, true} {
		s, _, now, token := timedSession(t)
		call(s, "/answer", token, `{"version":3,"sdp":"answer"}`)
		*now = now.Add(94 * time.Second)
		if _, err := s.Check(); err != nil {
			t.Fatal("custom heartbeat ended early")
		}
		*now = now.Add(2 * time.Second)
		if watchdog {
			_, _ = s.Check()
		} else if call(s, "/status", token, "").Code != 410 {
			t.Fatal("late heartbeat revived session")
		}
		if s.EndReason() != "receiver_timeout" {
			t.Fatal("missing heartbeat did not expire")
		}
	}
}

func TestCustomSetupDeadlineAndImmediateStop(t *testing.T) {
	s, _, now, token := timedSession(t)
	*now = now.Add(60 * time.Second)
	if call(s, "/answer", token, `{"version":3,"sdp":"answer"}`).Code != 200 {
		t.Fatal("old setup limit remained")
	}
	if call(s, "/stop", token, `{}`).Code != 200 || !s.stopped {
		t.Fatal("custom timeout delayed Stop")
	}
	for _, watchdog := range []bool{false, true} {
		s, _, now, token = timedSession(t)
		*now = now.Add(91 * time.Second)
		if watchdog {
			_, _ = s.Check()
		} else if call(s, "/answer", token, `{"version":3,"sdp":"answer"}`).Code != 410 {
			t.Fatal("late answer accepted")
		}
		if s.EndReason() != "pairing_timeout" {
			t.Fatal("custom setup did not expire")
		}
	}
}

func TestBusySlotFollowsOriginalSetupWindow(t *testing.T) {
	for _, setup := range []int{45000, 120000} {
		t.Run(strconv.Itoa(setup), func(t *testing.T) {
			h, err := NewPairedHost(microphoneAuthority{}, func(time.Time, OfferOptions) (Resources, error) {
				return Resources{Peer: &restartPeer{}}, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			defer h.Close("test")
			start := time.Now()
			now := start
			h.now = func() time.Time { return now }
			if w := timedOffer(h, "", 30000, setup); w.Code != http.StatusOK {
				t.Fatalf("original offer: %d", w.Code)
			}
			original := activeAttempt(h)
			// A new attempt with a shorter window cannot shorten the original one.
			for _, elapsed := range []int{46, 119, 121} {
				now = start.Add(time.Duration(elapsed) * time.Second)
				if _, err := h.CheckAll(); err != nil {
					t.Fatal(err)
				}
				if elapsed*1000 < setup {
					if w := timedOffer(h, "", 30000, 45000); w.Code != http.StatusLocked {
						t.Fatalf("after %ds: got %d, want a busy slot", elapsed, w.Code)
					}
					continue
				}
				select {
				case <-original.done:
				case <-time.After(time.Second):
					t.Fatal("expired offer did not finish cleanup")
				}
				if w := timedOffer(h, "", 30000, 45000); w.Code != http.StatusOK {
					t.Fatalf("after cleanup at %ds: got %d", elapsed, w.Code)
				}
				return
			}
			t.Fatal("never checked slot reuse")
		})
	}
}

func TestDefaultAndOlderPeerLimitsArePreserved(t *testing.T) {
	s, _, _, _ := recoverySession(t, false)
	if s.recoveryLimit() != 30*time.Second || s.heartbeatLimit() != 35*time.Second || s.setupLimit() != 45*time.Second {
		t.Fatal("defaults changed")
	}
	s.peer = &fakePeer{}
	if s.recoveryLimit() != 10*time.Second || s.heartbeatLimit() != 15*time.Second {
		t.Fatal("old peer defaults changed")
	}
	s.timeouts.recovery = 5 * time.Second
	if s.recoveryLimit() != 5*time.Second {
		t.Fatal("shorter configured window ignored")
	}
}
