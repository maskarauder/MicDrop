// SPDX-License-Identifier: MPL-2.0

package session

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/maskarauder/MicDrop/internal/phonecontrol"
	"github.com/maskarauder/MicDrop/internal/rtc"
)

type multiAuthority struct {
	mu      sync.Mutex
	allowed map[string]bool
}

func (a *multiAuthority) Client(r *http.Request) (string, bool) {
	key := r.Header.Get("X-Test-Client")
	a.mu.Lock()
	defer a.mu.Unlock()
	return key, a.allowed[key]
}

func (a *multiAuthority) Allowed(key string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.allowed[key]
}

func (a *multiAuthority) Enrollment(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(202)
}

type hostAudioPeer struct {
	microphonePeer
	mu           sync.Mutex
	desktopMuted bool
	desktopCalls []bool
	answeredAt   bool
	deafenPreAns bool
	failDesktop  bool
}

func (p *hostAudioPeer) Answer(sdp string) error {
	p.mu.Lock()
	p.answeredAt = true
	p.deafenPreAns = p.desktopMuted
	p.mu.Unlock()
	return p.microphonePeer.Answer(sdp)
}

func (p *hostAudioPeer) SetDesktopMuted(muted bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.failDesktop {
		return errors.New("desktop playback failed")
	}
	p.desktopMuted = muted
	p.status.DesktopMuted = muted
	p.desktopCalls = append(p.desktopCalls, muted)
	return nil
}

func TestPairedHostSupportsUpToMaxConcurrentSessions(t *testing.T) {
	auth := &multiAuthority{allowed: map[string]bool{
		"p1": true, "p2": true, "p3": true, "p4": true, "p5": true,
	}}
	var nextID atomic.Uint64
	var mu sync.Mutex
	peers := map[string]*hostAudioPeer{}
	h, err := NewPairedHost(auth, func(_ time.Time, opts OfferOptions) (Resources, error) {
		p := &hostAudioPeer{microphonePeer: microphonePeer{cyclePeer: cyclePeer{fakePeer: fakePeer{
			status: rtc.Status{State: "connected", Direction: "desktop_playback"},
		}}}}
		mu.Lock()
		peers[opts.ClientKey] = p
		mu.Unlock()
		return Resources{ID: nextID.Add(1), Peer: p}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close("test")

	do := func(client, path, token, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "https://192.168.1.2"+path, strings.NewReader(body))
		r.Header.Set("X-Test-Client", client)
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}

	tokens := map[string]string{}
	for _, client := range []string{"p1", "p2", "p3", "p4"} {
		w := do(client, "/offer", "", `{"version":3}`)
		var reply struct{ Session string }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &reply) != nil || len(reply.Session) != 43 {
			t.Fatalf("%s offer: %d %s", client, w.Code, w.Body.String())
		}
		if a := do(client, "/answer", reply.Session, `{"version":3,"sdp":"answer"}`); a.Code != 200 {
			t.Fatalf("%s answer: %d %s", client, a.Code, a.Body.String())
		}
		tokens[client] = reply.Session
	}

	// Same phone and 5th phone both get 423 (never 409).
	if w := do("p1", "/offer", "", `{"version":3}`); w.Code != 423 {
		t.Fatalf("duplicate client offer = %d, want 423", w.Code)
	}
	if w := do("p5", "/offer", "", `{"version":3}`); w.Code != 423 {
		t.Fatalf("5th concurrent client offer = %d, want 423", w.Code)
	}
	// p5 cannot hijack p1's bearer token.
	if w := do("p5", "/stop", tokens["p1"], `{}`); w.Code != 403 {
		t.Fatalf("cross-client stop = %d, want 403", w.Code)
	}
	// p2 cannot stop p1's session using p1's bearer token.
	if w := do("p2", "/stop", tokens["p1"], `{}`); w.Code != 401 {
		t.Fatalf("active cross-client stop = %d, want 401", w.Code)
	}

	statuses, err := h.CheckAll()
	if err != nil || len(statuses) != MaxConcurrentSessions {
		t.Fatalf("CheckAll = %d (%v), want %d", len(statuses), err, MaxConcurrentSessions)
	}

	// QueuePhoneSettings targets only the specified (client, sessionID).
	if _, err := h.QueuePhoneSettings("p1", statuses[1].Session, phonecontrol.Edit{}); err == nil {
		t.Fatal("QueuePhoneSettings accepted another phone's session ID")
	}

	// Revoking p2 disconnects only p2 and frees a slot for p5.
	h.mu.Lock()
	p2Session := h.active["p2"]
	h.mu.Unlock()
	auth.mu.Lock()
	auth.allowed["p2"] = false
	auth.mu.Unlock()
	h.Revoke("p2")
	waitSession(t, p2Session)

	if statuses, err = h.CheckAll(); err != nil || len(statuses) != 3 {
		t.Fatalf("CheckAll after revoke = %d (%v), want 3", len(statuses), err)
	}
	if w := do("p5", "/offer", "", `{"version":3}`); w.Code != 200 {
		t.Fatalf("p5 offer after p2 revoke = %d, want 200", w.Code)
	}
	// Close stops all remaining sessions cleanly.
	h.Close("host_stopped")
	if statuses, err = h.CheckAll(); err != nil || len(statuses) != 0 {
		t.Fatalf("CheckAll after close = %d (%v)", len(statuses), err)
	}
}

func TestHostAudioMuteAndDeafenAreIndependentAndPreservePhoneConsent(t *testing.T) {
	auth := &multiAuthority{allowed: map[string]bool{"p1": true}}
	peer := &hostAudioPeer{microphonePeer: microphonePeer{cyclePeer: cyclePeer{fakePeer: fakePeer{
		status: rtc.Status{State: "connected", Direction: "duplex", MicrophoneMuted: true},
	}}}}
	h, err := NewPairedHost(auth, func(time.Time, OfferOptions) (Resources, error) {
		return Resources{ID: 1, Peer: peer}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	h.EnableDuplex(func(time.Time, OfferOptions) (Resources, error) {
		return Resources{ID: 1, Peer: peer}, nil
	})
	defer h.Close("test")

	// Seed persisted host mute + deafen before p1 connects.
	if err := h.SetHostAudioMute("p1", true, true); err != nil {
		t.Fatal(err)
	}

	do := func(path, token, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "https://192.168.1.2"+path, strings.NewReader(body))
		r.Header.Set("X-Test-Client", "p1")
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}

	w := do("/offer", "", duplexOffer)
	var offer struct{ Session string }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &offer) != nil {
		t.Fatalf("offer: %d %s", w.Code, w.Body.String())
	}
	if a := do("/answer", offer.Session, `{"version":3,"sdp":"answer"}`); a.Code != 200 {
		t.Fatalf("answer: %d %s", a.Code, a.Body.String())
	}
	peer.mu.Lock()
	deafenPreAns := peer.deafenPreAns
	peer.mu.Unlock()
	if !deafenPreAns {
		t.Fatal("persisted deafen was not applied before Answer")
	}

	// Phone unmutes itself: reply must echo muted=false for Android compatibility,
	// while native cable stays muted because hostMuted=true.
	mw := do("/microphone", offer.Session, `{"version":3,"muted":false}`)
	var ack struct {
		OK    bool `json:"ok"`
		Muted bool `json:"muted"`
	}
	if mw.Code != 200 || json.Unmarshal(mw.Body.Bytes(), &ack) != nil || !ack.OK || ack.Muted {
		t.Fatalf("microphone ack = %d %s, want muted=false", mw.Code, mw.Body.String())
	}
	if !peer.status.MicrophoneMuted {
		t.Fatal("phone unmute bypassed host mute")
	}

	// Host undeafens only: desktop unmutes, mic stays muted.
	if err := h.SetHostAudioMute("p1", true, false); err != nil {
		t.Fatal(err)
	}
	if peer.status.DesktopMuted || !peer.status.MicrophoneMuted {
		t.Fatalf("expected desktop unmuted and mic muted, got %+v", peer.status)
	}

	// Host unmutes: since phone already sent muted=false, native cable unmutes.
	if err := h.SetHostAudioMute("p1", false, false); err != nil {
		t.Fatal(err)
	}
	if peer.status.MicrophoneMuted {
		t.Fatal("host unmute did not unmute when phone had unmuted")
	}

	// Phone mutes itself; host toggling mute on and off must never bypass phone mute.
	if mw = do("/microphone", offer.Session, `{"version":3,"muted":true}`); mw.Code != 200 {
		t.Fatalf("phone mute = %d", mw.Code)
	}
	if err := h.SetHostAudioMute("p1", true, false); err != nil {
		t.Fatal(err)
	}
	if err := h.SetHostAudioMute("p1", false, false); err != nil {
		t.Fatal(err)
	}
	if !peer.status.MicrophoneMuted {
		t.Fatal("host unmute bypassed phone-side mute consent")
	}

	// Verify PhoneStatuses exposes authoritative HostMuted / HostDeafened.
	if err := h.SetHostAudioMute("p1", false, true); err != nil {
		t.Fatal(err)
	}
	list := h.PhoneStatuses()
	if len(list) != 1 || list[0].HostMuted || !list[0].HostDeafened {
		t.Fatalf("PhoneStatuses = %+v", list)
	}

	// Verify GET /status includes host_muted / host_deafened (omitted when false).
	getStatus := func() string {
		r := httptest.NewRequest("GET", "https://192.168.1.2/status", nil)
		r.Header.Set("X-Test-Client", "p1")
		r.Header.Set("Authorization", "Bearer "+offer.Session)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		if rec.Code != 200 {
			t.Fatalf("GET /status = %d %s", rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}
	if body := getStatus(); !strings.Contains(body, `"host_deafened":true`) || strings.Contains(body, `"host_muted"`) {
		t.Fatalf("unexpected /status when deafened only: %s", body)
	}
	if err := h.SetHostAudioMute("p1", true, false); err != nil {
		t.Fatal(err)
	}
	if body := getStatus(); !strings.Contains(body, `"host_muted":true`) || strings.Contains(body, `"host_deafened"`) {
		t.Fatalf("unexpected /status when muted only: %s", body)
	}
	if err := h.SetHostAudioMute("p1", false, false); err != nil {
		t.Fatal(err)
	}
	if body := getStatus(); strings.Contains(body, `"host_muted"`) || strings.Contains(body, `"host_deafened"`) {
		t.Fatalf("expected host audio flags omitted when false: %s", body)
	}

	// Desktop playback that cannot change must not keep Mute from closing the
	// phone's microphone. The error is still reported.
	if mw = do("/microphone", offer.Session, `{"version":3,"muted":false}`); mw.Code != 200 || peer.status.MicrophoneMuted {
		t.Fatalf("phone unmute = %d, microphone muted=%v", mw.Code, peer.status.MicrophoneMuted)
	}
	peer.mu.Lock()
	peer.failDesktop = true
	peer.mu.Unlock()
	if err := h.SetHostAudioMute("p1", true, false); err == nil {
		t.Fatal("the desktop playback error was not reported")
	}
	if !peer.status.MicrophoneMuted {
		t.Fatal("Mute left the microphone open because desktop playback failed")
	}
}

func TestCancelledOffersEnforcePerClientCapAndRevokePrunes(t *testing.T) {
	auth := &multiAuthority{allowed: map[string]bool{"p1": true, "p2": true}}
	h, err := NewPairedHost(auth, func(time.Time, OfferOptions) (Resources, error) {
		return Resources{Peer: &fakePeer{}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close("test")

	cancel := func(client string) int {
		nonce, err := Secret()
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("POST", "https://192.168.1.2/cancel-offer", strings.NewReader(`{"version":3}`))
		r.Header.Set("X-Test-Client", client)
		r.Header.Set(offerAttemptHeader, nonce)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	for i := 0; i < maxCancelledOffersPerClient; i++ {
		if code := cancel("p1"); code != 200 {
			t.Fatalf("p1 cancel %d = %d, want 200", i, code)
		}
	}
	if code := cancel("p1"); code != 429 {
		t.Fatalf("p1 cancel over per-client cap = %d, want 429", code)
	}
	// p2 must still be allowed to cancel its own offers.
	if code := cancel("p2"); code != 200 {
		t.Fatalf("p2 cancel blocked by p1 = %d, want 200", code)
	}
	auth.allowed["p1"] = false
	h.Revoke("p1")
	h.mu.Lock()
	remaining := len(h.cancelledOffers)
	h.mu.Unlock()
	if remaining != 1 {
		t.Fatalf("expected only p2 tombstone after revoking p1, got %d", remaining)
	}
}

func TestApplyInitialDesktopMuteFailsClosedWithoutDesktopPeer(t *testing.T) {
	auth := &multiAuthority{allowed: map[string]bool{"p1": true}}
	h, err := NewPairedHost(auth, func(time.Time, OfferOptions) (Resources, error) {
		return Resources{ID: 1, Peer: &fakePeer{}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close("test")

	if err := h.SetHostAudioMute("p1", false, true); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "https://192.168.1.2/offer", strings.NewReader(`{"version":3}`))
	r.Header.Set("X-Test-Client", "p1")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 500 {
		t.Fatalf("expected 500 when peer lacks DesktopPeer while deafened, got %d", w.Code)
	}
}

type blockingDuplexPeer struct {
	mu           sync.Mutex
	desktopMuted bool
	micMuted     bool
	desktopCalls []bool
	micCalls     []bool
	failDesktop  bool
	failMic      bool
	statusCalls  atomic.Int32

	offerEntered  chan struct{}
	offerRelease  chan struct{}
	offerOnce     sync.Once
	statusEntered chan struct{}
	statusRelease chan struct{}
	statusOnce    sync.Once

	closeOnce sync.Once
	closedCh  chan struct{}
}

func newBlockingDuplexPeer() *blockingDuplexPeer {
	return &blockingDuplexPeer{
		micMuted: true,
		closedCh: make(chan struct{}),
	}
}

func (p *blockingDuplexPeer) Offer() (string, error) {
	p.mu.Lock()
	entered, release := p.offerEntered, p.offerRelease
	p.mu.Unlock()
	if entered != nil {
		p.offerOnce.Do(func() { close(entered) })
	}
	if release != nil {
		select {
		case <-release:
		case <-p.closedCh:
			return "", errors.New("peer closed")
		}
	}
	return "test offer", nil
}

func (p *blockingDuplexPeer) Answer(string) error { return nil }

func (p *blockingDuplexPeer) Status() (rtc.Status, error) {
	p.statusCalls.Add(1)
	p.mu.Lock()
	entered, release := p.statusEntered, p.statusRelease
	p.mu.Unlock()
	if entered != nil {
		p.statusOnce.Do(func() { close(entered) })
	}
	if release != nil {
		select {
		case <-release:
		case <-p.closedCh:
			return rtc.Status{}, errors.New("peer closed")
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return rtc.Status{
		State:           "connected",
		Direction:       "duplex",
		DesktopMuted:    p.desktopMuted,
		MicrophoneMuted: p.micMuted,
	}, nil
}

func (p *blockingDuplexPeer) Close() {
	p.closeOnce.Do(func() { close(p.closedCh) })
}

func (p *blockingDuplexPeer) SetDesktopMuted(muted bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.desktopCalls = append(p.desktopCalls, muted)
	if p.failDesktop {
		return errors.New("desktop playback failed")
	}
	p.desktopMuted = muted
	return nil
}

func (p *blockingDuplexPeer) SetMicrophoneMuted(muted bool) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.micCalls = append(p.micCalls, muted)
	if p.failMic {
		return errors.New("microphone bridge failed")
	}
	p.micMuted = muted
	return nil
}

func (p *blockingDuplexPeer) state() (desktopMuted, micMuted bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.desktopMuted, p.micMuted
}

func TestApplyHostAudioMuteReportsTruthfulStateAndReverseFailure(t *testing.T) {
	connectDuplex := func(t *testing.T) (*Host, *multiAuthority, *blockingDuplexPeer, string) {
		t.Helper()
		auth := &multiAuthority{allowed: map[string]bool{"p1": true}}
		peer := newBlockingDuplexPeer()
		h, err := NewPairedHost(auth, func(time.Time, OfferOptions) (Resources, error) {
			return Resources{ID: 1, Peer: peer}, nil
		})
		if err != nil {
			t.Fatal(err)
		}
		h.EnableDuplex(func(time.Time, OfferOptions) (Resources, error) {
			return Resources{ID: 1, Peer: peer}, nil
		})
		do := func(path, token, body string) *httptest.ResponseRecorder {
			r := httptest.NewRequest("POST", "https://192.168.1.2"+path, strings.NewReader(body))
			r.Header.Set("X-Test-Client", "p1")
			if token != "" {
				r.Header.Set("Authorization", "Bearer "+token)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			return w
		}
		w := do("/offer", "", duplexOffer)
		var reply struct{ Session string }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &reply) != nil {
			t.Fatalf("offer: %d %s", w.Code, w.Body.String())
		}
		if a := do("/answer", reply.Session, `{"version":3,"sdp":"answer"}`); a.Code != 200 {
			t.Fatalf("answer: %d %s", a.Code, a.Body.String())
		}
		if m := do("/microphone", reply.Session, `{"version":3,"muted":false}`); m.Code != 200 {
			t.Fatalf("microphone unmute: %d %s", m.Code, m.Body.String())
		}
		return h, auth, peer, reply.Session
	}

	t.Run("desktop_failure_rolls_back_deafen_and_enforces_mute", func(t *testing.T) {
		h, _, peer, _ := connectDuplex(t)
		defer h.Close("test")
		peer.mu.Lock()
		peer.failDesktop = true
		peer.mu.Unlock()

		res, err := h.ApplyHostAudioMute("p1", true, true)
		if err == nil {
			t.Fatal("expected desktop playback error")
		}
		if !res.Active || !res.Applied.Muted || res.Applied.Deafened {
			t.Fatalf("unexpected ApplyHostAudioMute result: %+v", res)
		}
		if got := h.HostAudioMute("p1"); !got.Muted || got.Deafened {
			t.Fatalf("HostAudioMute did not roll back failed deafen: %+v", got)
		}
		desktopMuted, micMuted := peer.state()
		if desktopMuted || !micMuted {
			t.Fatalf("peer gates = (desktop=%v, mic=%v), want (false, true)", desktopMuted, micMuted)
		}
	})

	t.Run("microphone_failure_rolls_back_mute_and_keeps_applied_deafen", func(t *testing.T) {
		h, _, peer, _ := connectDuplex(t)
		defer h.Close("test")
		peer.mu.Lock()
		peer.failMic = true
		peer.mu.Unlock()

		// Deafen only succeeds without touching the failing microphone bridge.
		res, err := h.ApplyHostAudioMute("p1", false, true)
		if err != nil {
			t.Fatalf("deafen-only failed unexpectedly: %v", err)
		}
		if !res.Active || res.Applied.Muted || !res.Applied.Deafened {
			t.Fatalf("unexpected deafen-only result: %+v", res)
		}

		// Now request Mute=true while microphone bridge fails: mute rolls back,
		// applied deafen stays truthful, and session stops.
		res, err = h.ApplyHostAudioMute("p1", true, true)
		if err == nil {
			t.Fatal("expected microphone bridge error")
		}
		if !res.Active || res.Applied.Muted || !res.Applied.Deafened {
			t.Fatalf("unexpected mic-failure result: %+v", res)
		}
		if got := h.HostAudioMute("p1"); got.Muted || !got.Deafened {
			t.Fatalf("HostAudioMute did not roll back failed mute: %+v", got)
		}
		desktopMuted, micMuted := peer.state()
		if !desktopMuted || micMuted {
			t.Fatalf("peer gates = (desktop=%v, mic=%v), want (true, false)", desktopMuted, micMuted)
		}
	})

	t.Run("revoked_and_closed_rejected", func(t *testing.T) {
		h, auth, _, _ := connectDuplex(t)
		if res, err := h.ApplyHostAudioMute("p1", true, false); err != nil || !res.Applied.Muted || res.Applied.Deafened {
			t.Fatalf("initial mute failed: res=%+v err=%v", res, err)
		}
		deafen := true
		auth.mu.Lock()
		auth.allowed["p1"] = false
		auth.mu.Unlock()
		res, err := h.UpdateHostAudio("p1", nil, &deafen)
		if err == nil {
			t.Fatal("expected disallowed phone error")
		}
		if res.Active || !res.Applied.Muted || res.Applied.Deafened {
			t.Fatalf("disallowed phone error must preserve saved audio state, got %+v", res)
		}
		auth.mu.Lock()
		auth.allowed["p1"] = true
		auth.mu.Unlock()
		h.Close("host_stopped")
		res, err = h.UpdateHostAudio("p1", nil, &deafen)
		if err == nil {
			t.Fatal("expected closed host error")
		}
		if res.Active || !res.Applied.Muted || res.Applied.Deafened {
			t.Fatalf("closed host error must preserve saved audio state, got %+v", res)
		}
	})
}

func TestSlowPhoneInOfferOrStatusDoesNotBlockOtherPhoneChecksAndControl(t *testing.T) {
	// Wait for p2 alone to be eligible for the next check and delivery while p1 stays blocked.
	waitForP2Check := func(t *testing.T, h *Host) {
		t.Helper()
		h.mu.Lock()
		p2 := h.active["p2"]
		h.mu.Unlock()
		if p2 == nil {
			t.Fatal("p2 disappeared after its check")
		}
		deadline := time.Now().Add(2 * time.Second)
		for p2.checking.Load() || p2.delivering.Load() {
			if time.Now().After(deadline) {
				t.Fatal("p2 check did not finish while p1 was blocked")
			}
			runtime.Gosched()
		}
	}

	doReq := func(h *Host, client, path, token, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "https://192.168.1.2"+path, strings.NewReader(body))
		r.Header.Set("X-Test-Client", client)
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}

	t.Run("blocked_in_offer", func(t *testing.T) {
		auth := &multiAuthority{allowed: map[string]bool{"p1": true, "p2": true}}
		offerEntered := make(chan struct{})
		offerRelease := make(chan struct{})
		peerA := newBlockingDuplexPeer()
		peerA.offerEntered = offerEntered
		peerA.offerRelease = offerRelease
		peerB := newBlockingDuplexPeer()
		var nextID atomic.Uint64
		factory := func(_ time.Time, opts OfferOptions) (Resources, error) {
			if opts.ClientKey == "p1" {
				return Resources{ID: nextID.Add(1), Peer: peerA}, nil
			}
			return Resources{ID: nextID.Add(1), Peer: peerB}, nil
		}
		h, err := NewPairedHost(auth, factory)
		if err != nil {
			t.Fatal(err)
		}
		h.EnableDuplex(factory)
		defer h.Close("test")

		// Connect p2 and unmute its mic.
		w := doReq(h, "p2", "/offer", "", duplexOffer)
		var replyB struct{ Session string }
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &replyB) != nil {
			t.Fatalf("p2 offer: %d %s", w.Code, w.Body.String())
		}
		if a := doReq(h, "p2", "/answer", replyB.Session, `{"version":3,"sdp":"answer"}`); a.Code != 200 {
			t.Fatalf("p2 answer: %d", a.Code)
		}
		if m := doReq(h, "p2", "/microphone", replyB.Session, `{"version":3,"muted":false}`); m.Code != 200 {
			t.Fatalf("p2 mic unmute: %d", m.Code)
		}

		// Hold p1 in Offer.
		releaseOffer := sync.OnceFunc(func() { close(offerRelease) })
		defer releaseOffer() // Unblock the peer before h.Close even on t.Fatal.
		offerDone := make(chan int, 1)
		go func() {
			offerDone <- doReq(h, "p1", "/offer", "", duplexOffer).Code
		}()
		select {
		case <-offerEntered:
		case <-time.After(3 * time.Second):
			t.Fatal("p1 did not enter Offer")
		}

		// Before p1 is released, p2 can be checked (twice), muted, deafened, and stopped.
		checkedB := make(chan *PhoneStatus, 4)
		for pass := 0; pass < 2; pass++ {
			if err := h.StartChecks(true, func(entry SessionStatus, phone *PhoneStatus) {
				if entry.Client == "p2" {
					checkedB <- phone
				}
			}); err != nil {
				t.Fatalf("StartChecks %d: %v", pass, err)
			}
			select {
			case ps := <-checkedB:
				if ps == nil || ps.Client != "p2" {
					t.Fatalf("pass %d: expected p2 PhoneStatus, got %+v", pass, ps)
				}
			case <-time.After(2 * time.Second):
				t.Fatalf("pass %d: p2 check blocked while p1 held in Offer", pass)
			}
			waitForP2Check(t, h)
		}

		res, err := h.ApplyHostAudioMute("p2", true, true)
		if err != nil || !res.Active || !res.Applied.Muted || !res.Applied.Deafened {
			t.Fatalf("p2 ApplyHostAudioMute during p1 Offer hold: res=%+v err=%v", res, err)
		}
		if d, m := peerB.state(); !d || !m {
			t.Fatalf("peerB gates = (%v, %v), want (true, true)", d, m)
		}
		if sw := doReq(h, "p2", "/stop", replyB.Session, `{}`); sw.Code != 200 {
			t.Fatalf("p2 /stop during p1 Offer hold = %d", sw.Code)
		}

		releaseOffer()
		if code := <-offerDone; code != 200 {
			t.Fatalf("p1 offer after release = %d", code)
		}
	})

	t.Run("blocked_in_status", func(t *testing.T) {
		auth := &multiAuthority{allowed: map[string]bool{"p1": true, "p2": true}}
		peerA := newBlockingDuplexPeer()
		peerB := newBlockingDuplexPeer()
		var nextID atomic.Uint64
		factory := func(_ time.Time, opts OfferOptions) (Resources, error) {
			if opts.ClientKey == "p1" {
				return Resources{ID: nextID.Add(1), Peer: peerA}, nil
			}
			return Resources{ID: nextID.Add(1), Peer: peerB}, nil
		}
		h, err := NewPairedHost(auth, factory)
		if err != nil {
			t.Fatal(err)
		}
		h.EnableDuplex(factory)
		defer h.Close("test")

		connect := func(client string) string {
			w := doReq(h, client, "/offer", "", duplexOffer)
			var reply struct{ Session string }
			if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &reply) != nil {
				t.Fatalf("%s offer: %d %s", client, w.Code, w.Body.String())
			}
			if a := doReq(h, client, "/answer", reply.Session, `{"version":3,"sdp":"answer"}`); a.Code != 200 {
				t.Fatalf("%s answer: %d", client, a.Code)
			}
			if m := doReq(h, client, "/microphone", reply.Session, `{"version":3,"muted":false}`); m.Code != 200 {
				t.Fatalf("%s mic unmute: %d", client, m.Code)
			}
			return reply.Session
		}
		_ = connect("p1")
		tokB := connect("p2")

		// Arm status hold on p1.
		statusEntered := make(chan struct{})
		statusRelease := make(chan struct{})
		defer close(statusRelease) // Release before h.Close on every exit path.
		peerA.mu.Lock()
		peerA.statusEntered = statusEntered
		peerA.statusRelease = statusRelease
		peerA.mu.Unlock()

		checkedB := make(chan SessionStatus, 4)
		if err := h.StartChecks(true, func(entry SessionStatus, phone *PhoneStatus) {
			if entry.Client == "p2" && phone != nil {
				checkedB <- entry
			}
		}); err != nil {
			t.Fatalf("StartChecks 1: %v", err)
		}
		select {
		case <-statusEntered:
		case <-time.After(2 * time.Second):
			t.Fatal("p1 did not enter Status")
		}
		select {
		case <-checkedB:
		case <-time.After(2 * time.Second):
			t.Fatal("p2 StartChecks 1 blocked by p1 Status")
		}
		waitForP2Check(t, h)

		// Second StartChecks AND direct CheckAll must still check p2 immediately
		// while p1 remains held in Status (and never spawn a second p1 Status call).
		if err := h.StartChecks(true, func(entry SessionStatus, phone *PhoneStatus) {
			if entry.Client == "p2" && phone != nil {
				checkedB <- entry
			}
		}); err != nil {
			t.Fatalf("StartChecks 2: %v", err)
		}
		select {
		case <-checkedB:
		case <-time.After(2 * time.Second):
			t.Fatal("p2 StartChecks 2 blocked by p1 Status")
		}
		waitForP2Check(t, h)
		statuses, err := h.CheckAll()
		if err != nil || len(statuses) != 1 || statuses[0].Client != "p2" {
			t.Fatalf("CheckAll while p1 held in Status = %+v (err %v), want only p2", statuses, err)
		}
		if got := peerA.statusCalls.Load(); got != 1 {
			t.Fatalf("p1 received %d concurrent Status calls, want 1", got)
		}

		// p2 can also be muted, deafened, and stopped while p1 is still held in Status.
		if res, err := h.ApplyHostAudioMute("p2", true, true); err != nil || !res.Applied.Muted || !res.Applied.Deafened {
			t.Fatalf("p2 mute/deafen during p1 Status hold: %+v %v", res, err)
		}
		if d, m := peerB.state(); !d || !m {
			t.Fatalf("peerB gates = (%v, %v), want (true, true)", d, m)
		}
		if sw := doReq(h, "p2", "/stop", tokB, `{}`); sw.Code != 200 {
			t.Fatalf("p2 /stop during p1 Status hold = %d", sw.Code)
		}
	})
}

func TestApplyHostAudioMuteStaleOnRevokeRepairAndOfflineSupersede(t *testing.T) {
	const duplexOffer = `{"version":3,"microphone_return_version":1,"duplex_version":1}`
	doReq := func(h *Host, client, path, token, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "https://192.168.1.2"+path, strings.NewReader(body))
		r.Header.Set("X-Test-Client", client)
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}

	for _, tc := range []struct {
		name           string
		applyOffline   bool
		wantFinalAudio HostAudioState
	}{
		{name: "revoked_and_repaired_without_new_command", applyOffline: false, wantFinalAudio: HostAudioState{}},
		{name: "revoked_repaired_and_superseded_offline_no_gen_aba", applyOffline: true, wantFinalAudio: HostAudioState{Deafened: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			auth := &multiAuthority{allowed: map[string]bool{"p1": true}}
			peer := newBlockingDuplexPeer()
			var nextID atomic.Uint64
			factory := func(_ time.Time, _ OfferOptions) (Resources, error) {
				return Resources{ID: nextID.Add(1), Peer: peer}, nil
			}
			h, err := NewPairedHost(auth, factory)
			if err != nil {
				t.Fatal(err)
			}
			h.EnableDuplex(factory)
			defer h.Close("test")

			w := doReq(h, "p1", "/offer", "", duplexOffer)
			var reply struct{ Session string }
			if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &reply) != nil {
				t.Fatalf("offer: %d %s", w.Code, w.Body.String())
			}
			if a := doReq(h, "p1", "/answer", reply.Session, `{"version":3,"sdp":"answer"}`); a.Code != 200 {
				t.Fatalf("answer: %d", a.Code)
			}
			if m := doReq(h, "p1", "/microphone", reply.Session, `{"version":3,"muted":false}`); m.Code != 200 {
				t.Fatalf("mic unmute: %d", m.Code)
			}

			// Hold p1's session mutex inside Status() so ApplyHostAudioMute blocks after releasing Host.mu.
			statusEntered := make(chan struct{})
			statusRelease := make(chan struct{})
			peer.mu.Lock()
			peer.statusEntered = statusEntered
			peer.statusRelease = statusRelease
			peer.mu.Unlock()
			if err := h.StartChecks(false, nil); err != nil {
				t.Fatal(err)
			}
			select {
			case <-statusEntered:
			case <-time.After(2 * time.Second):
				t.Fatal("p1 did not enter Status")
			}

			type applyOutcome struct {
				res HostAudioResult
				err error
			}
			call1Done := make(chan applyOutcome, 1)
			go func() {
				res, applyErr := h.ApplyHostAudioMute("p1", true, false)
				call1Done <- applyOutcome{res: res, err: applyErr}
			}()

			// Wait until call 1 has acquired and released Host.mu (publishing Muted=true).
			deadline := time.Now().Add(2 * time.Second)
			for !h.HostAudioMute("p1").Muted {
				if time.Now().After(deadline) {
					close(statusRelease)
					t.Fatal("call 1 did not publish desired state under Host.mu")
				}
				time.Sleep(5 * time.Millisecond)
			}

			// Revoke p1 while s.mu is still held, then re-approve p1.
			auth.mu.Lock()
			auth.allowed["p1"] = false
			auth.mu.Unlock()
			revokeDone := make(chan struct{})
			go func() {
				h.Revoke("p1")
				close(revokeDone)
			}()
			deadline = time.Now().Add(2 * time.Second)
			for {
				h.mu.Lock()
				cleared := !h.hostAudio["p1"].Muted && h.hostAudioGen["p1"] == 0
				h.mu.Unlock()
				if cleared {
					break
				}
				if time.Now().After(deadline) {
					close(statusRelease)
					t.Fatal("Revoke did not clear p1 host audio and generation")
				}
				time.Sleep(5 * time.Millisecond)
			}

			auth.mu.Lock()
			auth.allowed["p1"] = true
			auth.mu.Unlock()

			if tc.applyOffline {
				call2Done := make(chan applyOutcome, 1)
				go func() {
					res2, err2 := h.ApplyHostAudioMute("p1", false, true)
					call2Done <- applyOutcome{res: res2, err: err2}
				}()
				// Post-repair ApplyHostAudioMute must ignore the dying revoked session
				// and return offline immediately without blocking on or mutating it.
				select {
				case out2 := <-call2Done:
					if out2.err != nil || out2.res.Stale || out2.res.Active || out2.res.Applied != tc.wantFinalAudio {
						close(statusRelease)
						t.Fatalf("post-repair call 2 = (%+v, %v), want Stale=false Active=false Applied=%+v", out2.res, out2.err, tc.wantFinalAudio)
					}
				case <-time.After(2 * time.Second):
					close(statusRelease)
					t.Fatal("post-repair call 2 blocked on dying revoked session")
				}
				if desktopMuted, _ := peer.state(); desktopMuted {
					close(statusRelease)
					t.Fatal("post-repair call 2 mutated dying revoked peer")
				}
			}

			close(statusRelease)
			<-revokeDone
			select {
			case out := <-call1Done:
				if out.err != nil {
					t.Fatalf("stale pre-revoke call 1 returned error: %v", out.err)
				}
				if !out.res.Stale || out.res.Active {
					t.Fatalf("stale pre-revoke call 1 = %+v, want Stale=true Active=false", out.res)
				}
				if out.res.Applied != tc.wantFinalAudio {
					t.Fatalf("stale pre-revoke call 1 Applied = %+v, want %+v", out.res.Applied, tc.wantFinalAudio)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("call 1 did not finish after statusRelease")
			}

			if got := h.HostAudioMute("p1"); got != tc.wantFinalAudio {
				t.Fatalf("final HostAudioMute(p1) = %+v, want %+v", got, tc.wantFinalAudio)
			}
		})
	}
}
