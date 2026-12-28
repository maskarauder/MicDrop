package session

import (
	"crypto/tls"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/maskarauder/MicDrop/internal/rtc"
)

const trickleDescription = "v=0\r\nm=audio 9 UDP/TLS/RTP/SAVPF 111\r\na=mid:0\r\na=ice-ufrag:host\r\n"
const phoneDescription = "v=0\r\nm=audio 9 UDP/TLS/RTP/SAVPF 111\r\na=mid:0\r\na=ice-ufrag:phone\r\n"

type tricklePeer struct {
	restartPeer
	trickleOffers, added int
	local                string
}

func (p *tricklePeer) TrickleOffer() (string, error) {
	p.trickleOffers++
	return trickleDescription, nil
}
func (p *tricklePeer) LocalICE() (string, bool, error) { return p.local, true, nil }
func (p *tricklePeer) AddICE(rtc.ICECandidate) error   { p.added++; return nil }
func trickleCall(h http.Handler, client, path, token, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "https://192.0.2.1"+path, strings.NewReader(body))
	r.TLS = &tls.ConnectionState{}
	r.Header.Set("X-Test-Verified-Identity", client)
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	if path == "/offer" {
		r.Header.Set("X-MicDrop-Trickle-ICE", "1")
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}
func newTrickleSession(t *testing.T) (*Server, *tricklePeer, string) {
	t.Helper()
	p := &tricklePeer{local: trickleDescription + "a=candidate:h 1 udp 123 192.0.2.1 5000 typ host\r\n"}
	p.status.State = "connected"
	s := New(p, strings.Repeat("a", 43), time.Now())
	s.version = 3
	w := trickleCall(s, "", "/offer", s.invitation, `{"version":3}`)
	var offer struct {
		Session string
		Trickle int `json:"trickle_ice_version"`
	}
	if json.Unmarshal(w.Body.Bytes(), &offer) != nil || w.Code != 200 || offer.Trickle != 1 || p.trickleOffers != 1 || p.offers != 0 {
		t.Fatal("negotiation", w.Code)
	}
	answer, _ := json.Marshal(map[string]any{"version": 3, "sdp": phoneDescription})
	if call(s, "/answer", offer.Session, string(answer)).Code != 200 {
		t.Fatal("answer")
	}
	return s, p, offer.Session
}
func iceStatus() string {
	return `{"version":3,"ice":{"version":1,"generation":0,"ack":0,"offset":0,"complete":true,"candidates":[{"mid":"0","index":0,"ufrag":"phone","candidate":"candidate:p 1 udp 123 192.0.2.2 5001 typ host"}]}}`
}

func TestTrickleAnswerCandidatesAreRetainedBeforeStatusUpdates(t *testing.T) {
	p := &tricklePeer{local: trickleDescription}
	p.status.State = "connected"
	s := New(p, strings.Repeat("a", 43), time.Now())
	s.version = 3
	w := trickleCall(s, "", "/offer", s.invitation, `{"version":3}`)
	var offer struct {
		Session string
		Trickle int `json:"trickle_ice_version"`
	}
	if json.Unmarshal(w.Body.Bytes(), &offer) != nil || w.Code != 200 || offer.Trickle != 1 {
		t.Fatal("negotiation", w.Code, w.Body.String())
	}
	answerSDP := phoneDescription + "a=candidate:p 1 udp 123 192.0.2.2 5001 typ host\r\n"
	answer, _ := json.Marshal(map[string]any{"version": 3, "sdp": answerSDP})
	if call(s, "/answer", offer.Session, string(answer)).Code != 200 {
		t.Fatal("answer")
	}
	if s.trickle == nil || len(s.trickle.Remote) != 1 {
		t.Fatal("trickle answer candidates were not retained")
	}
	// The first status may include a new entry before the one from the answer.
	var request struct {
		Version int          `json:"version"`
		ICE     rtc.ICEDelta `json:"ice"`
	}
	if err := json.Unmarshal([]byte(iceStatus()), &request); err != nil {
		t.Fatal(err)
	}
	next := request.ICE.Candidates[0]
	next.Candidate = "candidate:q 1 udp 123 192.0.2.2 5002 typ host"
	request.ICE.Candidates = append([]rtc.ICECandidate{next}, request.ICE.Candidates...)
	body, err := json.Marshal(request)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		w := trickleCall(s, "", "/status", offer.Session, string(body))
		var reply struct {
			ICE     rtc.ICEDelta       `json:"ice"`
			Trickle *rtc.TrickleStatus `json:"trickle_ice"`
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &reply) != nil || p.added != 1 ||
			reply.ICE.Ack != 2 || reply.Trickle == nil || reply.Trickle.Received != 2 {
			t.Fatalf("status %d: code=%d added=%d ack=%d", i, w.Code, p.added, reply.ICE.Ack)
		}
	}
}

func TestTrickleHeartbeatRetainsCandidateUntilAcknowledged(t *testing.T) {
	s, p, token := newTrickleSession(t)
	for i := 0; i < 2; i++ {
		w := trickleCall(s, "", "/status", token, iceStatus())
		var reply struct {
			ICE     rtc.ICEDelta       `json:"ice"`
			Trickle *rtc.TrickleStatus `json:"trickle_ice"`
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &reply) != nil || len(reply.ICE.Candidates) != 1 || reply.ICE.Ack != 1 || p.added != 1 || reply.Trickle == nil {
			t.Fatal("retry", w.Code, w.Body.String())
		}
	}
	if trickleCall(s, "", "/status", strings.Repeat("x", 43), iceStatus()).Code != 401 || p.added != 1 {
		t.Fatal("unauthorized")
	}
	if len(p.controls) != 0 {
		t.Fatal("ICE changed microphone gate")
	}
}
func TestTrickleCannotSurviveStopRestartOrExpiredRecovery(t *testing.T) {
	for _, action := range []string{"stop", "restart", "expiry"} {
		s, p, token := newTrickleSession(t)
		switch action {
		case "stop":
			call(s, "/stop", token, `{"reason":"user_stop"}`)
		case "restart":
			if call(s, "/recover-offer", token, firstRestart).Code != 200 {
				t.Fatal("restart")
			}
		case "expiry":
			s.disconnectedAt = s.now().Add(-31 * time.Second)
		}
		if trickleCall(s, "", "/status", token, iceStatus()).Code == 200 || p.added != 0 {
			t.Fatal("late candidate after", action)
		}
	}
}
func TestTrickleIsOptInAndMalformedStatusDoesNotReachNative(t *testing.T) {
	p := &tricklePeer{}
	s := New(p, strings.Repeat("a", 43), time.Now())
	s.version = 3
	if call(s, "/offer", s.invitation, `{"version":3}`).Code != 200 || p.trickleOffers != 0 || p.offers != 1 {
		t.Fatal("legacy changed")
	}
	for _, bad := range []string{strings.Replace(iceStatus(), `"ufrag":"phone"`, `"ufrag":"old"`, 1),
		strings.Replace(iceStatus(), `"generation":0`, `"generation":1`, 1),
		strings.Replace(iceStatus(), `"ice":`, `"android":{},"ice":`, 1)} {
		s, p, token := newTrickleSession(t)
		if trickleCall(s, "", "/status", token, bad).Code != 400 || p.added != 0 {
			t.Fatal("invalid reached native")
		}
	}
}

func TestTrickleIsBoundToPairedPhoneAndRevocation(t *testing.T) {
	p := &tricklePeer{local: trickleDescription}
	p.status.State = "connected"
	authority := &recoveryAuthority{}
	h, err := NewPairedHost(authority, func(time.Time, OfferOptions) (Resources, error) { return Resources{Peer: p}, nil })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { h.Close("test") })
	w := trickleCall(h, "phone", "/offer", "", `{"version":3}`)
	var offer struct{ Session string }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &offer) != nil {
		t.Fatal("paired offer", w.Code)
	}
	answer, _ := json.Marshal(map[string]any{"version": 3, "sdp": phoneDescription})
	if trickleCall(h, "phone", "/answer", offer.Session, string(answer)).Code != 200 {
		t.Fatal("answer")
	}
	if trickleCall(h, "other", "/status", offer.Session, iceStatus()).Code != 403 || p.added != 0 {
		t.Fatal("other phone")
	}
	authority.revoked.Store(true)
	h.Revoke("phone")
	if trickleCall(h, "phone", "/status", offer.Session, iceStatus()).Code != 403 || p.added != 0 {
		t.Fatal("revocation")
	}
}

type relayTricklePeer struct {
	continuousPeer
	forceRelay bool
}

func (p *relayTricklePeer) ForceRelay() bool { return p.forceRelay }

func TestForceRelayEnforcedOnTrickleFallbackAndAnswerCandidates(t *testing.T) {
	relayCand := "candidate:p 1 udp 123 192.0.2.2 5001 typ relay"
	hostCand := "candidate:p 1 udp 123 192.0.2.2 5001 typ host"
	p := &relayOfferPeer{restartSDP: trickleDescription + "a=candidate:h 1 udp 123 192.0.2.1 5000 typ relay\r\n"}
	p.forceRelay = true
	p.enabled = true
	p.local = trickleDescription + "a=candidate:h 1 udp 123 192.0.2.1 5000 typ relay\r\n"
	p.status.State = "connected"
	s := New(p, strings.Repeat("a", 43), time.Now())
	s.version = 3
	// Client requests Trickle ICE without Continuous ICE: must still inherit ForceRelay.
	w := trickleCall(s, "", "/offer", s.invitation, `{"version":3}`)
	var offer struct {
		Session string
		Trickle int `json:"trickle_ice_version"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &offer) != nil || offer.Trickle != 1 || s.trickle == nil || !s.trickle.RelayOnly {
		t.Fatalf("expected relay-only trickle fallback, code=%d trickle=%+v", w.Code, s.trickle)
	}
	// Embedded host candidate in /answer must be rejected before reaching native Answer().
	hostAnswer, _ := json.Marshal(map[string]any{"version": 3, "sdp": phoneDescription + "a=" + hostCand + "\r\n"})
	if w := call(s, "/answer", offer.Session, string(hostAnswer)); w.Code != 400 || p.answers != 0 {
		t.Fatalf("direct answer candidate bypassed ForceRelay: code=%d answers=%d", w.Code, p.answers)
	}
	relayAnswer, _ := json.Marshal(map[string]any{"version": 3, "sdp": phoneDescription + "a=" + relayCand + "\r\n"})
	if w := call(s, "/answer", offer.Session, string(relayAnswer)); w.Code != 200 || p.answers != 1 {
		t.Fatalf("relay answer failed: code=%d answers=%d", w.Code, p.answers)
	}
	// Trickle status host candidate must be rejected; relay candidate must be accepted.
	if w := trickleCall(s, "", "/status", offer.Session, iceStatus()); w.Code != 400 || p.added != 0 {
		t.Fatalf("direct trickle candidate bypassed ForceRelay: code=%d added=%d", w.Code, p.added)
	}
	relayStatus := strings.ReplaceAll(iceStatus(), "typ host", "typ relay")
	if w := trickleCall(s, "", "/status", offer.Session, relayStatus); w.Code != 200 || p.added != 0 || len(s.trickle.Remote) != 1 {
		t.Fatalf("relay answer candidate was not retained for replay: code=%d added=%d", w.Code, p.added)
	}
	// Non-continuous recovery answer must also reject direct candidates under ForceRelay.
	if w := call(s, "/recover-offer", offer.Session, firstRestart); w.Code != 200 {
		t.Fatalf("recover-offer failed: code=%d", w.Code)
	}
	hostRecover, _ := json.Marshal(map[string]any{"version": 3, "generation": 1, "sdp": phoneDescription + "a=" + hostCand + "\r\n"})
	if w := call(s, "/recover-answer", offer.Session, string(hostRecover)); w.Code != 400 || p.answers != 1 {
		t.Fatalf("direct recovery answer bypassed ForceRelay: code=%d answers=%d", w.Code, p.answers)
	}
	relayRecover, _ := json.Marshal(map[string]any{"version": 3, "generation": 1, "sdp": phoneDescription + "a=" + relayCand + "\r\n"})
	if w := call(s, "/recover-answer", offer.Session, string(relayRecover)); w.Code != 200 || p.answers != 2 {
		t.Fatalf("relay recovery answer failed: code=%d answers=%d", w.Code, p.answers)
	}
}

func TestForceRelayEnforcedOnNonTrickleAnswerAndContinuousRestart(t *testing.T) {
	hostCand := "candidate:p 1 udp 123 192.0.2.2 5001 typ host"
	relayCand := "candidate:p 1 udp 123 192.0.2.2 5001 typ relay"
	// Non-trickle offer/answer under ForceRelay.
	p := &relayOfferPeer{offerSDP: trickleDescription + "a=candidate:h 1 udp 123 192.0.2.1 5000 typ relay\r\n"}
	p.forceRelay = true
	p.status.State = "connected"
	s := New(p, strings.Repeat("a", 43), time.Now())
	s.version = 3
	w := call(s, "/offer", s.invitation, `{"version":3}`)
	var offer struct{ Session string }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &offer) != nil {
		t.Fatalf("non-trickle offer failed: code=%d", w.Code)
	}
	hostAnswer, _ := json.Marshal(map[string]any{"version": 3, "sdp": phoneDescription + "a=" + hostCand + "\r\n"})
	if w := call(s, "/answer", offer.Session, string(hostAnswer)); w.Code != 400 || p.answers != 0 {
		t.Fatalf("non-trickle direct answer bypassed ForceRelay: code=%d answers=%d", w.Code, p.answers)
	}
	relayAnswer, _ := json.Marshal(map[string]any{"version": 3, "sdp": phoneDescription + "a=" + relayCand + "\r\n"})
	if w := call(s, "/answer", offer.Session, string(relayAnswer)); w.Code != 200 || p.answers != 1 {
		t.Fatalf("non-trickle relay answer failed: code=%d answers=%d", w.Code, p.answers)
	}

	// Continuous ICE picking up refreshed ForceRelay on ICE restart.
	cp := &relayTricklePeer{forceRelay: false}
	cp.enabled = true
	cp.local = trickleDescription
	cp.status.State = "connected"
	cs := New(cp, strings.Repeat("a", 43), time.Now())
	cs.version = 3
	cw := continuousOffer(cs, cs.invitation, true)
	var cOffer struct{ Session string }
	if cw.Code != 200 || json.Unmarshal(cw.Body.Bytes(), &cOffer) != nil {
		t.Fatalf("continuous offer failed: code=%d", cw.Code)
	}
	ans, _ := json.Marshal(map[string]any{"version": 3, "sdp": phoneDescription})
	if call(cs, "/answer", cOffer.Session, string(ans)).Code != 200 {
		t.Fatal("continuous initial answer")
	}
	cp.forceRelay = true
	if w := call(cs, "/recover-offer", cOffer.Session, firstRestart); w.Code != 200 || !cs.continuous.RelayOnly {
		t.Fatalf("continuous restart did not refresh ForceRelay: code=%d relayOnly=%v", w.Code, cs.continuous.RelayOnly)
	}
}

type relayOfferPeer struct {
	relayTricklePeer
	offerSDP, restartSDP string
}

func (p *relayOfferPeer) Offer() (string, error) {
	p.offers++
	return p.offerSDP, nil
}
func (p *relayOfferPeer) RestartOffer() (string, error) {
	if p.restartSDP == "" {
		return p.restartPeer.RestartOffer()
	}
	p.restarts++
	return p.restartSDP, nil
}

func TestForceRelayRejectsDirectCandidatesInCompleteOfferSDP(t *testing.T) {
	hostSDP := trickleDescription + "a=candidate:h 1 udp 123 192.0.2.1 5000 typ host\r\n"
	srflxSDP := trickleDescription + "a=candidate:h 1 udp 123 192.0.2.1 5000 typ srflx\r\n"
	relaySDP := trickleDescription + "a=candidate:h 1 udp 123 192.0.2.1 5000 typ relay\r\n"

	for _, sdp := range []string{hostSDP, srflxSDP} {
		p := &relayOfferPeer{offerSDP: sdp}
		p.forceRelay = true
		s := New(p, strings.Repeat("a", 43), time.Now())
		s.version = 3
		w := call(s, "/offer", s.invitation, `{"version":3}`)
		if w.Code == 200 || strings.Contains(w.Body.String(), "192.0.2.1") {
			t.Fatalf("non-trickle ForceRelay offer leaked a direct candidate: code=%d body=%s", w.Code, w.Body.String())
		}
	}

	p := &relayOfferPeer{offerSDP: relaySDP, restartSDP: hostSDP}
	p.forceRelay = true
	p.status.State = "connected"
	s := New(p, strings.Repeat("a", 43), time.Now())
	s.version = 3
	w := call(s, "/offer", s.invitation, `{"version":3}`)
	var offer struct{ Session string }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &offer) != nil || !strings.Contains(w.Body.String(), "typ relay") {
		t.Fatalf("relay-only non-trickle offer failed: code=%d body=%s", w.Code, w.Body.String())
	}
	answer, _ := json.Marshal(map[string]any{"version": 3, "sdp": phoneDescription + "a=candidate:p 1 udp 123 192.0.2.2 5001 typ relay\r\n"})
	if call(s, "/answer", offer.Session, string(answer)).Code != 200 {
		t.Fatal("relay answer")
	}
	recover := call(s, "/recover-offer", offer.Session, firstRestart)
	if recover.Code == 200 || strings.Contains(recover.Body.String(), "192.0.2.1") {
		t.Fatalf("non-continuous ForceRelay recover-offer leaked a direct candidate: code=%d body=%s", recover.Code, recover.Body.String())
	}

	open := &relayOfferPeer{offerSDP: hostSDP}
	open.status.State = "connected"
	allowed := New(open, strings.Repeat("a", 43), time.Now())
	allowed.version = 3
	if w := call(allowed, "/offer", allowed.invitation, `{"version":3}`); w.Code != 200 || !strings.Contains(w.Body.String(), "typ host") {
		t.Fatalf("direct candidate offer without ForceRelay failed: code=%d", w.Code)
	}
}
