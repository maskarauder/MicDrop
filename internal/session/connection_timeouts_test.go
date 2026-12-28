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

type delayedAudioPeer struct {
	hostAudioPeer
	finish func(string)
}

func (p *delayedAudioPeer) SetDesktopMuted(muted bool) error {
	err := p.hostAudioPeer.SetDesktopMuted(muted)
	p.finish("desktop")
	return err
}

func (p *delayedAudioPeer) SetMicrophoneMuted(muted bool) error {
	err := p.hostAudioPeer.SetMicrophoneMuted(muted)
	p.finish("mic")
	return err
}

func TestDeadlinesAfterAudioControls(t *testing.T) {
	for _, tc := range []struct {
		name, gate string
		phone      bool
	}{
		{"host playback", "desktop", false},
		{"host microphone", "mic", false},
		{"phone microphone", "mic", true},
	} {
		for _, reason := range []string{"receiver_timeout", "audio_session_lost"} {
			t.Run(tc.name+"/"+reason, func(t *testing.T) {
				for _, late := range []bool{false, true} {
					h, _, _ := microphoneHost(t)
					p := &delayedAudioPeer{finish: func(string) {}}
					p.status = rtc.Status{State: "connected", Direction: "duplex", MicrophoneMuted: true}
					h.EnableDuplex(func(time.Time, OfferOptions) (Resources, error) {
						return Resources{ID: 1, Peer: p}, nil
					})
					now := time.Now()
					h.now = func() time.Time { return now }
					if !tc.phone {
						if err := h.SetHostAudioMute("phone", true, true); err != nil {
							t.Fatal(err)
						}
					}
					token, current := duplexClaim(t, h)
					s := current.server
					if microphoneCall(h, "phone", "/answer", token, `{"version":3,"sdp":"answer"}`).Code != 200 {
						t.Fatal("answer")
					}
					unmute := func() int {
						return microphoneCall(h, "phone", "/microphone", token, `{"version":3,"muted":false}`).Code
					}
					if !tc.phone && unmute() != 200 {
						t.Fatal("phone consent")
					}
					last := s.lastSeen
					finish := last.Add(s.heartbeatLimit())
					if reason == "audio_session_lost" {
						p.status.State = "disconnected"
						if _, err := s.Check(); err != nil {
							t.Fatal(err)
						}
						finish = now.Add(s.recoveryLimit() - time.Nanosecond)
					}
					if late {
						finish = finish.Add(time.Nanosecond)
					}
					now = finish.Add(-time.Second)
					p.controls = nil
					p.finish = func(gate string) {
						if gate == tc.gate {
							now = finish
						}
					}
					if tc.phone {
						code := unmute()
						if (!late && code != http.StatusOK) || (late && code != http.StatusGone) {
							t.Fatalf("late=%v, microphone got %d", late, code)
						}
					} else {
						result, err := h.ApplyHostAudioMute("phone", false, false)
						if err != nil || result.Stale || result.Active == late || result.Applied != (HostAudioState{}) ||
							h.HostAudioMute("phone") != (HostAudioState{}) {
							t.Fatalf("late=%v, desktop result=%+v, err=%v, microphone calls=%v", late, result, err, p.controls)
						}
					}
					if !now.Equal(finish) || !s.lastSeen.Equal(last) {
						t.Fatal("missed delayed gate or renewed heartbeat")
					}
					if !late {
						if s.stopped || p.status.MicrophoneMuted || p.desktopMuted {
							t.Fatal("timely control did not open the audio paths")
						}
						continue
					}
					waitSession(t, current)
					if s.EndReason() != reason || p.closes.Load() != 1 || !p.status.MicrophoneMuted || !p.desktopMuted {
						t.Fatalf("expired audio, reason=%q, mic=%v, desktop=%v", s.EndReason(), p.controls, p.desktopCalls)
					}
					if (tc.gate == "desktop" && len(p.controls) != 0) || (tc.phone && !s.phoneMuted) {
						t.Fatal("expired session applied a new microphone command")
					}
				}
			})
		}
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

// A request can arrive in time but hold the session lock inside the native
// peer until the watchdog deadline has passed. Advance a fake clock there.
type deadlinePeer struct {
	*restartPeer
	finish func(string)
}

func (p *deadlinePeer) Offer() (string, error) {
	p.finish("offer")
	return p.restartPeer.Offer()
}

func (p *deadlinePeer) Status() (rtc.Status, error) {
	p.finish("status")
	return p.restartPeer.Status()
}

func (p *deadlinePeer) Answer(sdp string) error {
	p.finish("answer")
	return p.restartPeer.Answer(sdp)
}

func (p *deadlinePeer) RestartOffer() (string, error) {
	p.finish("restart")
	return p.restartPeer.RestartOffer()
}

func (p *deadlinePeer) SetMicrophoneMuted(muted bool) error {
	p.finish("mute")
	return p.restartPeer.SetMicrophoneMuted(muted)
}

func TestRecoveryRechecksTimeAfterCableMute(t *testing.T) {
	for _, reason := range []string{"receiver_timeout", "audio_session_lost"} {
		t.Run(reason, func(t *testing.T) {
			s, p, now, token := recoverySession(t, true)
			p.status.State = "disconnected"
			finish := now.Add(s.recoveryLimit())
			if reason == "receiver_timeout" {
				finish = now.Add(s.heartbeatLimit() + time.Nanosecond)
				*now = now.Add(10 * time.Second)
			}
			if _, err := s.Check(); err != nil {
				t.Fatal(err)
			}
			*now = finish.Add(-time.Second)
			s.peer = &deadlinePeer{p, func(op string) {
				if op == "mute" {
					*now = finish
				}
			}}
			w := call(s, "/recover-offer", token, firstRestart)
			if w.Code != http.StatusGone || s.EndReason() != reason || !p.status.MicrophoneMuted || p.restarts != 0 {
				t.Fatalf("expired mute got %d, reason=%q, restarts=%d", w.Code, s.EndReason(), p.restarts)
			}
		})
	}
}

func TestDeadlinesAfterNativeWork(t *testing.T) {
	t.Run("offer", func(t *testing.T) {
		for _, late := range []bool{false, true} {
			now := time.Now()
			p := &deadlinePeer{&restartPeer{}, func(string) {
				now = now.Add(90 * time.Second)
				if late {
					now = now.Add(time.Millisecond)
				}
			}}
			s := New(p, reusableToken, now)
			s.version = 3
			s.now = func() time.Time { return now }
			w := timedOffer(s, reusableToken, 90000, 90000)
			if late {
				if w.Code != http.StatusGone || s.EndReason() != "pairing_timeout" || s.activeSession.Load() != nil {
					t.Fatalf("late offer got %d, reason %q", w.Code, s.EndReason())
				}
			} else if w.Code != http.StatusOK || s.stopped {
				t.Fatalf("timely offer got %d, reason %q", w.Code, s.EndReason())
			}
		}
	})
	for _, tc := range []struct {
		path, operation, reason string
	}{
		{"answer", "answer", "pairing_timeout"},
		{"status", "status", "receiver_timeout"},
		{"report", "status", "receiver_timeout"},
		{"watchdog", "status", "receiver_timeout"},
		{"recover-offer", "status", "receiver_timeout"},
		{"recover-offer", "restart", "receiver_timeout"},
		{"recover-offer", "restart", "audio_session_lost"},
		{"recover-answer", "answer", "audio_session_lost"},
		{"recover-answer", "answer", "receiver_timeout"},
	} {
		t.Run(tc.path+"/"+tc.operation+"/"+tc.reason, func(t *testing.T) {
			for _, late := range []bool{false, true} {
				s, p, now, token := timedSession(t)
				body := `{"version":3,"sdp":"answer"}`
				deadline := now.Add(s.setupLimit())
				if tc.path != "answer" {
					if call(s, "/answer", token, body).Code != http.StatusOK {
						t.Fatal("initial answer")
					}
					deadline = now.Add(s.heartbeatLimit())
					body = ""
				}
				if strings.HasPrefix(tc.path, "recover-") {
					// A later interruption puts the independent heartbeat first.
					if tc.reason == "receiver_timeout" {
						*now = now.Add(10 * time.Second)
					} else {
						deadline = now.Add(s.recoveryLimit())
					}
					s.disconnectedAt = *now
					p.status.State = "disconnected"
					body = firstRestart
					if tc.path == "recover-answer" {
						if call(s, "/recover-offer", token, firstRestart).Code != http.StatusOK {
							t.Fatal("restart offer")
						}
						body = restartAnswer
					}
				}
				// Heartbeat and setup include the boundary. Recovery ends at it.
				finish := deadline
				if tc.reason == "audio_session_lost" {
					finish = finish.Add(-time.Millisecond)
				}
				if late {
					finish = finish.Add(time.Millisecond)
				}
				*now = deadline.Add(-time.Second)
				s.peer = &deadlinePeer{p, func(operation string) {
					if operation == tc.operation {
						*now = finish
					}
				}}
				last, recovery := s.lastSeen, s.recovery
				code := http.StatusOK
				switch tc.path {
				case "watchdog":
					_, err := s.Check()
					if (err != nil) != late {
						t.Fatalf("late=%v, watchdog error=%v", late, err)
					}
				case "report":
					code = postReport(s, token, strings.Replace(androidReport, `"version":1`, `"version":3`, 1)).Code
				default:
					code = call(s, "/"+tc.path, token, body).Code
				}
				if !now.Equal(finish) {
					t.Fatal("did not reach the delayed peer operation")
				}
				if !late {
					if code != http.StatusOK || s.stopped {
						t.Fatalf("timely operation got %d, reason %q", code, s.EndReason())
					}
					switch tc.path {
					case "answer", "status", "report", "recover-answer":
						if !s.lastSeen.Equal(finish) {
							t.Fatal("timely completion did not renew the heartbeat")
						}
					}
					continue
				}
				if (tc.path != "watchdog" && code != http.StatusGone) || s.EndReason() != tc.reason {
					t.Fatalf("late operation got %d, reason %q", code, s.EndReason())
				}
				if !s.lastSeen.Equal(last) || s.lastReport != 0 || s.recovery != recovery || (tc.path == "answer" && s.answered) {
					t.Fatal("late completion committed session state")
				}
			}
		})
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
