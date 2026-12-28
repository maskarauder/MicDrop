package session

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/maskarauder/MicDrop/internal/rtc"
)

// Advance the clock inside a single native call, while the session watchdog
// cannot run. Track any later work separately from the final protective mute.
type delayedICEPeer struct {
	*continuousPeer
	calls    []string
	finish   func(string) error
	silenced bool
}

func (p *delayedICEPeer) step(op string) error {
	p.calls = append(p.calls, op)
	return p.finish(op)
}

func (p *delayedICEPeer) AddICE(rtc.ICECandidate) error    { return p.step("add") }
func (p *delayedICEPeer) RemoveICE(rtc.ICECandidate) error { return p.step("remove") }
func (p *delayedICEPeer) LocalICE() (string, bool, error) {
	return p.local, true, p.step("local")
}
func (p *delayedICEPeer) Status() (rtc.Status, error) {
	return p.status, p.step("status")
}
func (p *delayedICEPeer) SetDesktopMuted(muted bool) error {
	p.silenced = muted
	return nil
}

func TestDeadlinesDuringICEExchange(t *testing.T) {
	for _, tc := range []struct {
		name, delay, timely, expired string
		continuous, fail             bool
	}{
		{"trickle batch", "add", "add add local status", "add", false, false},
		{"trickle read", "local", "add add local status", "add add local", false, false},
		{"replacement", "remove", "remove add local status", "remove", true, false},
		{"last addition", "add", "remove add local status", "remove add", true, false},
		{"snapshot read", "local", "remove add local status", "remove add local", true, false},
		{"failed removal", "remove", "remove", "remove", true, true},
		{"failed addition", "add", "add", "add", false, true},
		{"statistics", "status", "remove add local status", "remove add local status", true, false},
	} {
		for _, reason := range []string{"receiver_timeout", "audio_session_lost"} {
			t.Run(tc.name+"/"+reason, func(t *testing.T) {
				for _, late := range []bool{false, true} {
					var s *Server
					var peer *continuousPeer
					var token string
					candidates := []rtc.ICECandidate{
						{MID: "0", Ufrag: "phone", Candidate: "candidate:a 1 udp 123 192.0.2.3 5002 typ host"},
						{MID: "0", Ufrag: "phone", Candidate: "candidate:b 1 udp 123 192.0.2.4 5003 typ host"},
					}
					request := map[string]any{"version": 3}
					if tc.continuous {
						s, peer, token = newContinuousSession(t)
						if w := trickleCall(s, "", "/status", token, continuousBody(0, "phone", 1)); w.Code != http.StatusOK {
							t.Fatal("initial snapshot", w.Code)
						}
						candidates = candidates[:1]
						request["continuous_ice"] = rtc.ICESnapshot{Version: 1, Revision: 2, Candidates: &candidates}
					} else {
						var tp *tricklePeer
						s, tp, token = newTrickleSession(t)
						peer = &continuousPeer{tricklePeer: *tp}
						request["ice"] = rtc.ICEDelta{Version: 1, Candidates: candidates}
					}
					body, err := json.Marshal(request)
					if err != nil {
						t.Fatal(err)
					}
					last := s.lastSeen
					finish := last.Add(s.heartbeatLimit())
					if reason == "audio_session_lost" {
						s.disconnectedAt = last
						finish = last.Add(s.recoveryLimit() - time.Nanosecond)
					}
					if late {
						finish = finish.Add(time.Nanosecond)
					}
					now := finish.Add(-time.Second)
					s.now = func() time.Time { return now }
					p := &delayedICEPeer{continuousPeer: peer, finish: func(op string) error {
						if op == tc.delay {
							now = finish
							if tc.fail {
								return errors.New("simulated ICE failure")
							}
						}
						return nil
					}}
					s.peer = p
					w := trickleCall(s, "", "/status", token, string(body))
					code, calls, end, seen := http.StatusOK, tc.timely, "", finish
					if late {
						code, calls, end, seen = http.StatusGone, tc.expired, reason, last
					} else if tc.fail {
						code, seen = http.StatusBadRequest, last
					}
					if w.Code != code || strings.Join(p.calls, " ") != calls || s.EndReason() != end ||
						p.silenced != late || !s.lastSeen.Equal(seen) {
						t.Fatalf("late=%v: status=%d, calls=%v, reason=%q, silenced=%v, renewed=%v",
							late, w.Code, p.calls, s.EndReason(), p.silenced, !s.lastSeen.Equal(last))
					}
				}
			})
		}
	}
}
