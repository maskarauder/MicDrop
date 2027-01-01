package session

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/maskarauder/MicDrop/internal/rtc"
)

type signalingPeer struct {
	restartPeer
	routes []bool
}

func (p *signalingPeer) SetLocalSignaling(local bool) { p.routes = append(p.routes, local) }

func routeCall(handler http.Handler, client, path, token, nonce, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "https://paired.test"+path, strings.NewReader(body))
	r.Header.Set("X-Test-Verified-Identity", client)
	r.Header.Set("X-MicDrop-Local-Signaling", "1") // Untrusted headers cannot select local ICE.
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	if nonce != "" {
		r.Header.Set(offerAttemptHeader, nonce)
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	return w
}

func TestListenersShareSessionOwnershipAndChooseICEOnlyForNewOffers(t *testing.T) {
	p := &signalingPeer{restartPeer: restartPeer{fakePeer: fakePeer{status: rtc.Status{State: "connected"}}}}
	created := 0
	h, err := NewPairedHost(microphoneAuthority{}, func(time.Time, OfferOptions) (Resources, error) {
		created++
		return Resources{Peer: p}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close("test")
	lan := LocalSignaling(h)
	if routeCall(lan, "unknown", "/offer", "", "", `{"version":3}`).Code != 403 || created != 0 {
		t.Fatal("LAN bypassed pairing")
	}
	offer := routeCall(h, "phone", "/offer", "", "", `{"version":3}`)
	var reply struct{ Session string }
	if offer.Code != 200 || json.Unmarshal(offer.Body.Bytes(), &reply) != nil {
		t.Fatal("remote offer")
	}
	if !reflect.DeepEqual(p.routes, []bool{false}) {
		t.Fatal("header spoofed local ICE")
	}
	if routeCall(lan, "phone", "/offer", "", "", `{"version":3}`).Code != 423 || created != 1 {
		t.Fatal("second listener allocated another session")
	}
	if routeCall(lan, "other", "/answer", reply.Session, "", `{"version":3,"sdp":"answer"}`).Code != 403 ||
		routeCall(lan, "phone", "/answer", reply.Session, "", `{"version":3,"sdp":"answer"}`).Code != 200 {
		t.Fatal("cross-listener owner binding")
	}
	if routeCall(lan, "phone", "/recover-offer", "wrong", "", firstRestart).Code != 401 || len(p.routes) != 1 {
		t.Fatal("unauthenticated request changed ICE policy")
	}
	if routeCall(lan, "phone", "/recover-offer", reply.Session, "", firstRestart).Code != 200 ||
		routeCall(lan, "phone", "/recover-offer", reply.Session, "", firstRestart).Code != 200 ||
		!reflect.DeepEqual(p.routes, []bool{false, true}) || p.restarts != 1 {
		t.Fatal("same-listener generation replay changed routes or recreated offer")
	}
	if routeCall(h, "phone", "/recover-offer", reply.Session, "", firstRestart).Code != 200 ||
		!reflect.DeepEqual(p.routes, []bool{false, true, false}) || p.restarts != 2 {
		t.Fatal("cross-listener recovery retry kept the previous ICE route")
	}
	current := activeAttempt(h)
	if routeCall(h, "phone", "/recover-answer", reply.Session, "", restartAnswer).Code != 200 ||
		routeCall(lan, "phone", "/stop", reply.Session, "", `{"reason":"user_stop"}`).Code != 200 {
		t.Fatal("cross-listener recovery/stop failed")
	}
	waitSession(t, current)
	if activeAttempt(h) != nil {
		t.Fatal("session slot retained after cleanup")
	}
}

func TestLostLANOfferMustBeCancelledBeforeFreshRendezvousOffer(t *testing.T) {
	created := 0
	h, err := NewPairedHost(microphoneAuthority{}, func(time.Time, OfferOptions) (Resources, error) {
		created++
		return Resources{Peer: &cyclePeer{}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close("test")
	lan := LocalSignaling(h)
	old, next := attemptNonce(1), attemptNonce(2)
	if routeCall(lan, "phone", "/offer", "", old, `{"version":3}`).Code != 200 {
		t.Fatal("offer")
	}
	if routeCall(h, "phone", "/offer", "", next, `{"version":3}`).Code != 423 || created != 1 {
		t.Fatal("ambiguous offer duplicated")
	}
	if routeCall(h, "other", "/cancel-offer", "", old, `{"version":3}`).Code != 200 || activeAttempt(h) == nil {
		t.Fatal("another paired phone cancelled the owner")
	}
	previous := activeAttempt(h)
	if routeCall(h, "phone", "/cancel-offer", "", old, `{"version":3}`).Code != 200 {
		t.Fatal("cancel")
	}
	waitSession(t, previous)
	if routeCall(h, "phone", "/offer", "", next, `{"version":3}`).Code != 200 || created != 2 {
		t.Fatal("fresh rendezvous offer")
	}
	if routeCall(lan, "phone", "/offer", "", old, `{"version":3}`).Code != 410 || created != 2 {
		t.Fatal("delayed old offer survived")
	}
	current := activeAttempt(h)
	if routeCall(lan, "phone", "/cancel-offer", "", old, `{"version":3}`).Code != 200 || activeAttempt(h) != current {
		t.Fatal("stale cancellation stopped successor")
	}
}

type routeRestartPeer struct {
	signalingPeer
}

func (p *routeRestartPeer) RestartOffer() (string, error) {
	p.restarts++
	if len(p.routes) > 0 && p.routes[len(p.routes)-1] {
		return "lan-restart-offer", nil
	}
	return "remote-restart-offer", nil
}

func recoverOfferSDP(t *testing.T, handler http.Handler, client, token, body string) string {
	t.Helper()
	w := routeCall(handler, client, "/recover-offer", token, "", body)
	var reply struct {
		SDP string `json:"sdp"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &reply) != nil || reply.SDP == "" {
		t.Fatalf("recover-offer: %d %s", w.Code, w.Body.String())
	}
	return reply.SDP
}

func pairedRecoveryHost(t *testing.T, peer *routeRestartPeer) (*Host, http.Handler, string) {
	t.Helper()
	h, err := NewPairedHost(microphoneAuthority{}, func(time.Time, OfferOptions) (Resources, error) {
		return Resources{Peer: peer}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { h.Close("test") })
	lan := LocalSignaling(h)
	offer := routeCall(lan, "phone", "/offer", "", "", `{"version":3}`)
	var reply struct{ Session string }
	if offer.Code != 200 || json.Unmarshal(offer.Body.Bytes(), &reply) != nil {
		t.Fatal("offer", offer.Code, offer.Body.String())
	}
	if routeCall(lan, "phone", "/answer", reply.Session, "", `{"version":3,"sdp":"answer"}`).Code != 200 {
		t.Fatal("answer")
	}
	return h, lan, reply.Session
}

func TestLostLANRecoverOfferRetryOnRendezvousRebuildsRemoteICE(t *testing.T) {
	p := &routeRestartPeer{}
	p.status = rtc.Status{State: "connected"}
	h, lan, token := pairedRecoveryHost(t, p)
	if sdp := recoverOfferSDP(t, lan, "phone", token, firstRestart); sdp != "lan-restart-offer" {
		t.Fatal("LAN recovery omitted the local ICE route", sdp)
	}
	if sdp := recoverOfferSDP(t, lan, "phone", token, firstRestart); sdp != "lan-restart-offer" || p.restarts != 1 {
		t.Fatal("same-listener retry rebuilt the recovery offer", sdp, p.restarts)
	}
	if sdp := recoverOfferSDP(t, h, "phone", token, firstRestart); sdp != "remote-restart-offer" || p.restarts != 2 {
		t.Fatal("lost LAN recover-offer retry reused LAN-only ICE on rendezvous", sdp, p.restarts, p.routes)
	}
	if sdp := recoverOfferSDP(t, h, "phone", token, firstRestart); sdp != "remote-restart-offer" || p.restarts != 2 {
		t.Fatal("rendezvous retry recreated an already rebuilt offer", sdp, p.restarts)
	}
	if routeCall(h, "phone", "/recover-answer", token, "", restartAnswer).Code != 200 {
		t.Fatal("recovery answer")
	}
	if sdp := recoverOfferSDP(t, lan, "phone", token, firstRestart); sdp != "remote-restart-offer" || p.restarts != 2 {
		t.Fatal("completed recovery rebuilt ICE after a late cross-listener retry", sdp, p.restarts)
	}
}

func TestLostRendezvousRecoverOfferRetryOnLANRebuildsLocalICE(t *testing.T) {
	p := &routeRestartPeer{}
	p.status = rtc.Status{State: "connected"}
	h, lan, token := pairedRecoveryHost(t, p)
	if sdp := recoverOfferSDP(t, h, "phone", token, firstRestart); sdp != "remote-restart-offer" {
		t.Fatal("rendezvous recovery omitted remote ICE", sdp)
	}
	if sdp := recoverOfferSDP(t, lan, "phone", token, firstRestart); sdp != "lan-restart-offer" || p.restarts != 2 {
		t.Fatal("lost rendezvous recover-offer retry kept remote ICE on LAN fallback", sdp, p.restarts, p.routes)
	}
}

type continuousRoutePeer struct {
	continuousPeer
	routes []bool
}

func (p *continuousRoutePeer) SetLocalSignaling(local bool) { p.routes = append(p.routes, local) }
func (p *continuousRoutePeer) RestartOffer() (string, error) {
	p.restarts++
	user := "remote-new"
	if len(p.routes) > 0 && p.routes[len(p.routes)-1] {
		user = "lan-new"
	}
	p.local = strings.ReplaceAll(trickleDescription, "host", user)
	return p.local, nil
}

func TestContinuousRecoverOfferRebuildsWhenRetryChangesListener(t *testing.T) {
	p := &continuousRoutePeer{continuousPeer: continuousPeer{enabled: true}}
	p.local = trickleDescription
	p.status.State = "connected"
	h, err := NewPairedHost(microphoneAuthority{}, func(time.Time, OfferOptions) (Resources, error) {
		return Resources{Peer: p}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { h.Close("test") })
	lan := LocalSignaling(h)
	offerReq := func(handler http.Handler) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "https://paired.test/offer", strings.NewReader(`{"version":3}`))
		r.Header.Set("X-Test-Verified-Identity", "phone")
		r.Header.Set("X-MicDrop-Trickle-ICE", "1")
		r.Header.Set(rtc.ContinuousHeader, "1")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		return w
	}
	offer := offerReq(lan)
	var reply struct {
		Session    string
		Continuous int `json:"continuous_ice_version"`
	}
	if offer.Code != 200 || json.Unmarshal(offer.Body.Bytes(), &reply) != nil || reply.Continuous != 1 {
		t.Fatal("continuous offer", offer.Code, offer.Body.String())
	}
	answer, _ := json.Marshal(map[string]any{"version": 3, "sdp": phoneDescription})
	if routeCall(lan, "phone", "/answer", reply.Session, "", string(answer)).Code != 200 {
		t.Fatal("answer")
	}
	first := recoverOfferSDP(t, lan, "phone", reply.Session, firstRestart)
	if !strings.Contains(first, "lan-new") || p.restarts != 1 {
		t.Fatal("LAN continuous restart", first, p.restarts)
	}
	rebuilt := recoverOfferSDP(t, h, "phone", reply.Session, firstRestart)
	if !strings.Contains(rebuilt, "remote-new") || p.restarts != 2 {
		t.Fatal("continuous recover-offer retry kept LAN ICE on rendezvous", rebuilt, p.restarts, p.routes)
	}
	current := activeAttempt(h)
	if current == nil || current.server == nil || current.server.continuous == nil || current.server.continuous.Generation != 1 {
		t.Fatal("continuous exchange was not reset for the rebuilt offer")
	}
	recoverAnswer, _ := json.Marshal(map[string]any{"version": 3, "generation": 1, "sdp": strings.ReplaceAll(phoneDescription, "phone", "phone-new")})
	if routeCall(h, "phone", "/recover-answer", reply.Session, "", string(recoverAnswer)).Code != 200 {
		t.Fatal("rebuilt recovery answer")
	}
}
