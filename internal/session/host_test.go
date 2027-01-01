package session

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/maskarauder/MicDrop/internal/diagnostics"
	"github.com/maskarauder/MicDrop/internal/rtc"
)

const reusableToken = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

type cyclePeer struct {
	fakePeer
	failOffer, failAnswer bool
	closes                atomic.Int32
	closing               chan struct{}
	release               chan struct{}
}

func (p *cyclePeer) Offer() (string, error) {
	if p.failOffer {
		return "", errors.New("failed")
	}
	return p.fakePeer.Offer()
}
func (p *cyclePeer) Answer(s string) error {
	if p.failAnswer {
		return errors.New("failed")
	}
	return p.fakePeer.Answer(s)
}
func (p *cyclePeer) Close() {
	p.closes.Add(1)
	if p.closing != nil {
		close(p.closing)
		<-p.release
	}
}

func hostCall(h *Host, method, path, token, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "https://192.168.1.2"+path, strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}
func hostClaim(t *testing.T, h *Host) (string, *managedSession) {
	t.Helper()
	w := hostCall(h, "POST", "/offer", reusableToken, `{"version":2}`)
	var response struct {
		Version int
		Session string
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &response) != nil || response.Version != 2 || len(response.Session) != 43 {
		t.Fatalf("offer failed: %d %s", w.Code, w.Body.String())
	}
	h.mu.Lock()
	current := h.active[""]
	h.mu.Unlock()
	return response.Session, current
}
func waitSession(t *testing.T, current *managedSession) {
	t.Helper()
	select {
	case <-current.done:
	case <-time.After(3 * time.Second):
		t.Fatal("session was not released")
	}
}
func hostAnswer(t *testing.T, h *Host, token string) {
	t.Helper()
	if w := hostCall(h, "POST", "/answer", token, `{"version":2,"sdp":"answer"}`); w.Code != 200 {
		t.Fatalf("answer: %d", w.Code)
	}
}

func TestSessionWarnsOnceWhenLogFailsBeforeFirstCheck(t *testing.T) {
	log, _, err := diagnostics.CreateInDirectory(t.TempDir(), diagnostics.DesktopCapture, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close("test")
	var warnings atomic.Int32
	var closeErr error
	h := NewHost(reusableToken, time.Now().Add(time.Hour), func(time.Time, OfferOptions) (Resources, error) {
		return Resources{
			Log: log, Peer: &cyclePeer{},
			LogWarning: func() { warnings.Add(1) },
			End:        func(_ string, err error, _ *rtc.Status) { closeErr = err },
		}, nil
	})
	defer h.Close("test")
	token, cur := hostClaim(t, h)
	// Force a JSON write failure in a synthetic status without filling the disk.
	invalid := math.NaN()
	log.Host(rtc.Status{TargetBitrate: &invalid})
	if w := hostCall(h, "POST", "/stop", token, "{}"); w.Code != 200 {
		t.Fatalf("logging failure interfered with Stop: %d", w.Code)
	}
	waitSession(t, cur)
	if closeErr == nil || warnings.Load() != 1 {
		t.Fatalf("close error = %v, warnings = %d", closeErr, warnings.Load())
	}
}

func TestReusableHostIsolatesPeersCredentialsReportsAndLogs(t *testing.T) {
	directory := filepath.Join(t.TempDir(), "sessions")
	var peers []*cyclePeer
	var paths []string
	h := NewHost(reusableToken, time.Now().Add(time.Hour), func(now time.Time, _ OfferOptions) (Resources, error) {
		l, path, err := diagnostics.CreateInDirectory(directory, diagnostics.DesktopCapture, now)
		p := &cyclePeer{fakePeer: fakePeer{status: rtc.Status{State: "connected", BytesSent: 123}}}
		peers = append(peers, p)
		paths = append(paths, path)
		return Resources{Peer: p, Log: l}, err
	})
	defer h.Close("test")
	h.Check()
	if _, err := os.Stat(directory); !os.IsNotExist(err) {
		t.Fatal("idle host created a log")
	}
	previous := ""
	for i := 0; i < 3; i++ {
		token, current := hostClaim(t, h)
		if token == reusableToken || token == previous {
			t.Fatal("session credential reused")
		}
		hostAnswer(t, h, token)
		if hostCall(h, "POST", "/offer", reusableToken, `{"version":2}`).Code != 423 || len(peers) != i+1 {
			t.Fatal("busy host allocated another session")
		}
		if previous != "" {
			for _, request := range []struct{ path, body string }{{"/stop", `{}`}, {"/answer", `{"version":2,"sdp":"old"}`},
				{"/status", strings.Replace(androidReport, `"version":1`, `"version":2`, 1)}} {
				if hostCall(h, "POST", request.path, previous, request.body).Code != 401 {
					t.Fatal("stale session reached successor")
				}
			}
		}
		body := strings.Replace(androidReport, `"version":1`, `"version":2`, 1)
		for j := 0; j < 2; j++ { // duplicate retry is acknowledged but recorded once
			if w := hostCall(h, "POST", "/status", token, body); w.Code != 200 || !strings.Contains(w.Body.String(), `"report_sequence":1`) {
				t.Fatal("new report sequence failed")
			}
		}
		if hostCall(h, "POST", "/stop", token, `{}`).Code != 200 {
			t.Fatal("stop failed")
		}
		waitSession(t, current)
		if peers[i].closes.Load() != 1 {
			t.Fatal("peer not closed exactly once")
		}
		data, err := os.ReadFile(paths[i])
		if err != nil {
			t.Fatal(err)
		}
		for _, expected := range []string{`"type":"session_start"`, `"type":"session_end"`, `"type":"playback"`, `"reason":"receiver_stop"`} {
			if strings.Count(string(data), expected) != 1 {
				t.Fatalf("missing/duplicated %s", expected)
			}
		}
		for _, secret := range []string{token, reusableToken, "192.168.1.2", `"sdp"`} {
			if strings.Contains(string(data), secret) {
				t.Fatal("secret entered log")
			}
		}
		previous = token
	}
	entries, err := os.ReadDir(directory)
	if err != nil || len(entries) != 3 {
		t.Fatal("logs overwritten or extra idle logs")
	}
}

func TestHostRejectsBeforeAllocatingResources(t *testing.T) {
	calls := 0
	now := time.Now()
	h := NewHost(reusableToken, now.Add(time.Minute), func(time.Time, OfferOptions) (Resources, error) {
		calls++
		return Resources{}, errors.New("unexpected")
	})
	h.now = func() time.Time { return now }
	for _, body := range []string{`{"version":1}`, `{"version":2,"extra":true}`, `{"version":2} {}`, strings.Repeat(" ", 1024) + `{"version":2}`} {
		if hostCall(h, "POST", "/offer", reusableToken, body).Code != 400 {
			t.Fatal("invalid offer accepted")
		}
	}
	if hostCall(h, "POST", "/offer", strings.Repeat("b", 43), `{"version":2}`).Code != 401 {
		t.Fatal("unauthenticated offer")
	}
	if hostCall(h, "POST", "/offer?token=secret", reusableToken, `{"version":2}`).Code != 400 {
		t.Fatal("query accepted")
	}
	r := httptest.NewRequest("POST", "http://192.168.1.2/offer", strings.NewReader(`{"version":2}`))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 426 {
		t.Fatal("plaintext accepted")
	}
	now = now.Add(time.Minute)
	if hostCall(h, "POST", "/offer", reusableToken, `{"version":2}`).Code != 410 {
		t.Fatal("expiry ignored")
	}
	if _, err := h.Check(); err == nil || calls != 0 {
		t.Fatal("idle expiry allocated resources or stayed open")
	}
}

func TestHostReleasesFailuresAndAcceptsNextSession(t *testing.T) {
	for _, failure := range []string{"initialize", "offer", "answer", "pairing_timeout", "receiver_timeout", "media"} {
		t.Run(failure, func(t *testing.T) {
			now := time.Now()
			attempt := 0
			var failed *managedSession
			h := NewHost(reusableToken, now.Add(time.Hour), func(time.Time, OfferOptions) (Resources, error) {
				attempt++
				p := &cyclePeer{fakePeer: fakePeer{status: rtc.Status{State: "connected"}}}
				if attempt == 1 {
					p.failOffer = failure == "offer"
					p.failAnswer = failure == "answer"
					if failure == "media" {
						p.status.State = "failed"
					}
					if failure == "initialize" {
						return Resources{Peer: p}, errors.New("failed")
					}
				}
				return Resources{Peer: p}, nil
			})
			h.now = func() time.Time { return now }
			defer h.Close("test")
			// Preserve a handle even if setup fails and cleanup is very fast.
			factory := h.factory
			h.factory = func(at time.Time, _ OfferOptions) (Resources, error) {
				h.mu.Lock()
				failed = h.active[""]
				h.mu.Unlock()
				return factory(at, OfferOptions{})
			}
			w := hostCall(h, "POST", "/offer", reusableToken, `{"version":2}`)
			if failure == "initialize" || failure == "offer" {
				if w.Code != 500 {
					t.Fatal("setup failure hidden")
				}
			} else {
				var response struct{ Session string }
				json.Unmarshal(w.Body.Bytes(), &response)
				if failure != "pairing_timeout" {
					hostCall(h, "POST", "/answer", response.Session, `{"version":2,"sdp":"answer"}`)
				}
				if failure == "pairing_timeout" {
					now = now.Add(46 * time.Second)
				}
				if failure == "receiver_timeout" {
					now = now.Add(16 * time.Second)
				}
				if _, err := h.Check(); err != nil {
					t.Fatal("session failure ended listener")
				}
			}
			waitSession(t, failed)
			token, _ := hostClaim(t, h)
			hostAnswer(t, h, token)
			if attempt != 2 {
				t.Fatal("host did not recover")
			}
		})
	}
}

func TestHostBusyUntilNativeCleanupCompletes(t *testing.T) {
	p := &cyclePeer{closing: make(chan struct{}), release: make(chan struct{})}
	h := NewHost(reusableToken, time.Now().Add(time.Hour), func(time.Time, OfferOptions) (Resources, error) { return Resources{Peer: p}, nil })
	token, current := hostClaim(t, h)
	if hostCall(h, "POST", "/stop", token, `{}`).Code != 200 {
		t.Fatal("stop acknowledgment blocked")
	}
	<-p.closing
	if hostCall(h, "POST", "/offer", reusableToken, `{"version":2}`).Code != 423 {
		t.Fatal("native lifetimes overlap")
	}
	close(p.release)
	waitSession(t, current)
	h.Close("test")
}

func TestHostShutdownDuringInitialization(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	p := &cyclePeer{}
	h := NewHost(reusableToken, time.Now().Add(time.Hour), func(time.Time, OfferOptions) (Resources, error) {
		close(entered)
		<-release
		return Resources{Peer: p}, nil
	})
	response := make(chan int, 1)
	go func() { response <- hostCall(h, "POST", "/offer", reusableToken, `{"version":2}`).Code }()
	<-entered
	if hostCall(h, "POST", "/offer", reusableToken, `{"version":2}`).Code != 423 {
		t.Fatal("initializing session not busy")
	}
	closed := make(chan struct{})
	go func() { h.Close("host_stopped"); close(closed) }()
	// Synchronize with the closed state without sleeps or changing production state.
	for {
		h.mu.Lock()
		stopped := h.closed != ""
		h.mu.Unlock()
		if stopped {
			break
		}
		runtime.Gosched()
	}
	close(release)
	if <-response != 410 {
		t.Fatal("shutdown allowed offer")
	}
	<-closed
	if p.closes.Load() != 1 || p.offers != 0 {
		t.Fatal("initialization leaked native resources")
	}
}

func TestHostRequestBudgetSurvivesSessionBoundary(t *testing.T) {
	h := NewHost(reusableToken, time.Now().Add(time.Hour), func(time.Time, OfferOptions) (Resources, error) { return Resources{Peer: &cyclePeer{}}, nil })
	defer h.Close("test")
	token, current := hostClaim(t, h)
	hostCall(h, "POST", "/stop", token, `{}`)
	waitSession(t, current)
	for i := 0; i < 118; i++ {
		if hostCall(h, "GET", "/status", "", "").Code == 429 {
			t.Fatal("budget too small")
		}
	}
	if hostCall(h, "POST", "/offer", reusableToken, `{"version":2}`).Code != 429 {
		t.Fatal("new session reset listener budget")
	}
}

func TestReusableInvitationVersionIsExplicit(t *testing.T) {
	i := Invitation{Host: "192.168.1.2", Port: 9844, Token: reusableToken, Fingerprint: strings.Repeat("0", 64)}
	if !strings.HasPrefix(i.String(), "micdrop://v1/") {
		t.Fatal("legacy semantics changed")
	}
	i.ExpiresAt = time.Now().Add(time.Hour).Unix()
	link := i.String()
	if !strings.HasPrefix(link, "micdrop://v2/") {
		t.Fatal("reusable version missing")
	}
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(link, "micdrop://v2/"))
	var decoded Invitation
	if err != nil || json.Unmarshal(raw, &decoded) != nil || decoded != i {
		t.Fatal("link lost expiry or trust data")
	}
}

func TestInitializationFailureStillFinalizesItsLog(t *testing.T) {
	directory := t.TempDir()
	var path string
	ended := make(chan error, 1)
	h := NewHost(reusableToken, time.Now().Add(time.Hour), func(now time.Time, _ OfferOptions) (Resources, error) {
		l, name, err := diagnostics.CreateInDirectory(directory, diagnostics.DesktopCapture, now)
		if err != nil {
			t.Fatal(err)
		}
		path = name
		return Resources{Log: l, End: func(_ string, err error, _ *rtc.Status) { ended <- err }}, errors.New("native setup failed")
	})
	if hostCall(h, "POST", "/offer", reusableToken, `{"version":2}`).Code != 500 {
		t.Fatal("setup failure hidden")
	}
	if err := <-ended; err != nil {
		t.Fatal(err)
	}
	h.Close("test")
	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), `"reason":"session_initialization_failed"`) ||
		strings.Count(string(data), `"type":"session_start"`) != 1 || strings.Count(string(data), `"type":"session_end"`) != 1 {
		t.Fatal("failed setup log did not finalize")
	}
}

func TestHostExpiryEndsActiveSessionAndRevokesCredential(t *testing.T) {
	now := time.Now()
	p := &cyclePeer{fakePeer: fakePeer{status: rtc.Status{State: "connected"}}}
	h := NewHost(reusableToken, now.Add(time.Minute), func(time.Time, OfferOptions) (Resources, error) { return Resources{Peer: p}, nil })
	h.now = func() time.Time { return now }
	token, current := hostClaim(t, h)
	hostAnswer(t, h, token)
	now = now.Add(time.Minute)
	if _, err := h.Check(); err == nil {
		t.Fatal("host lifetime was extended by playback")
	}
	waitSession(t, current)
	if p.closes.Load() != 1 || current.server.EndReason() != "connection_link_expired" {
		t.Fatal("expiry did not release active peer")
	}
	if hostCall(h, "POST", "/offer", reusableToken, `{"version":2}`).Code != 410 {
		t.Fatal("expired credential reused")
	}
}

type budgetAuthority struct{}

func (budgetAuthority) Client(r *http.Request) (string, bool) {
	key := r.Header.Get("X-Test-Client")
	return key, key == "phone-a" || key == "phone-b"
}
func (budgetAuthority) Allowed(key string) bool { return key == "phone-a" || key == "phone-b" }
func (budgetAuthority) Enrollment(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(202)
}

func TestPairedHostIsolatesUnauthenticatedAndContendingRequestBudgets(t *testing.T) {
	h, err := NewPairedHost(budgetAuthority{}, func(time.Time, OfferOptions) (Resources, error) {
		return Resources{Peer: &cyclePeer{fakePeer: fakePeer{status: rtc.Status{State: "connected"}}}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close("test")

	call := func(method, path, client, token, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "https://192.168.1.2"+path, strings.NewReader(body))
		if client != "" {
			r.Header.Set("X-Test-Client", client)
		}
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}

	w := call("POST", "/offer", "phone-a", "", `{"version":3}`)
	var offer struct{ Session string }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &offer) != nil || len(offer.Session) != 43 {
		t.Fatalf("paired offer failed: %d %s", w.Code, w.Body.String())
	}
	if call("POST", "/answer", "phone-a", offer.Session, `{"version":3,"sdp":"answer"}`).Code != 200 {
		t.Fatal("paired answer failed")
	}

	// Exhaust the unauthenticated bucket with revoked peers and /pair.
	for i := 0; i < 65; i++ {
		_ = call("GET", "/status", "revoked-phone", "", "")
		_ = call("POST", "/pair", "", "", `{}`)
	}
	if call("GET", "/status", "revoked-phone", "", "").Code != 429 {
		t.Fatal("unauthenticated flood was not rate limited")
	}
	if call("POST", "/pair", "", "", `{}`).Code != 429 {
		t.Fatal("pairing flood was not rate limited")
	}

	// A second paired phone gets its own budget: exhausting it cannot starve phone-a.
	for i := 0; i < 121; i++ {
		_ = call("POST", "/offer", "phone-b", "", `{"version":3}`)
	}
	if call("POST", "/offer", "phone-b", "", `{"version":3}`).Code != 429 {
		t.Fatal("second paired device flood was not rate limited")
	}

	// Active paired device retains its full heartbeat and stop budget.
	body := strings.Replace(androidReport, `"version":1`, `"version":3`, 1)
	if status := call("POST", "/status", "phone-a", offer.Session, body); status.Code != 200 {
		t.Fatalf("active session starved by unauthenticated/contending traffic: %d", status.Code)
	}
	if stop := call("POST", "/stop", "phone-a", offer.Session, `{}`); stop.Code != 200 {
		t.Fatalf("active session stop starved: %d", stop.Code)
	}
}

func TestHostOfferExpiryDuringFactoryReleasesResources(t *testing.T) {
	var mu sync.Mutex
	now := time.Now()
	p := &cyclePeer{}
	ended := make(chan string, 1)
	dir := t.TempDir()
	var logPath string
	h := NewHost(reusableToken, now.Add(time.Minute), func(at time.Time, _ OfferOptions) (Resources, error) {
		l, path, err := diagnostics.CreateInDirectory(dir, diagnostics.DesktopCapture, at)
		if err != nil {
			t.Fatal(err)
		}
		logPath = path
		// Advance host clock past expiry while factory is running.
		mu.Lock()
		now = now.Add(2 * time.Minute)
		mu.Unlock()
		return Resources{Peer: p, Log: l, End: func(reason string, _ error, _ *rtc.Status) { ended <- reason }}, nil
	})
	h.now = func() time.Time { mu.Lock(); defer mu.Unlock(); return now }

	w := hostCall(h, "POST", "/offer", reusableToken, `{"version":2}`)
	if w.Code != 410 {
		t.Fatalf("expected 410 for offer expiring during factory, got %d (%s)", w.Code, w.Body.String())
	}
	select {
	case reason := <-ended:
		if reason != "invitation_expired" {
			t.Fatalf("expected invitation_expired, got %q", reason)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("expired in-flight offer leaked resources and never finished")
	}
	h.Close("test")
	if p.closes.Load() != 1 || p.offers != 0 {
		t.Fatalf("expected peer closed once without offer, closes=%d offers=%d", p.closes.Load(), p.offers)
	}
	data, err := os.ReadFile(logPath)
	if err != nil || !strings.Contains(string(data), `"reason":"invitation_expired"`) {
		t.Fatalf("expected finalized log with invitation_expired, err=%v", err)
	}
}

type failingDesktopPeer struct {
	cyclePeer
	muteCalls atomic.Int32
}

func (p *failingDesktopPeer) SetDesktopMuted(bool) error {
	p.muteCalls.Add(1)
	return errors.New("desktop audio failed")
}

func TestCancelledOfferNotPublishedToHostMuteAndRepeatClosePreservesReason(t *testing.T) {
	entered := make(chan struct{})
	release := make(chan struct{})
	ended := make(chan string, 1)
	p := &failingDesktopPeer{}
	h, err := NewPairedHost(budgetAuthority{}, func(time.Time, OfferOptions) (Resources, error) {
		close(entered)
		<-release
		return Resources{Peer: p, End: func(reason string, _ error, _ *rtc.Status) { ended <- reason }}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close("test")

	nonce := strings.Repeat("A", 43)
	offerDone := make(chan int, 1)
	go func() {
		r := httptest.NewRequest("POST", "https://192.168.1.2/offer", strings.NewReader(`{"version":3}`))
		r.Header.Set("X-Test-Client", "phone-a")
		r.Header.Set(offerAttemptHeader, nonce)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		offerDone <- w.Code
	}()
	<-entered

	// Cancel offer while factory is blocked.
	cancelReq := httptest.NewRequest("POST", "https://192.168.1.2/cancel-offer", strings.NewReader(`{"version":3}`))
	cancelReq.Header.Set("X-Test-Client", "phone-a")
	cancelReq.Header.Set(offerAttemptHeader, nonce)
	cw := httptest.NewRecorder()
	h.ServeHTTP(cw, cancelReq)
	if cw.Code != 200 {
		t.Fatalf("cancel-offer failed: %d", cw.Code)
	}

	close(release)
	if code := <-offerDone; code != 410 {
		t.Fatalf("expected 410 for cancelled offer, got %d", code)
	}
	// Concurrent SetHostAudioMute must never touch the cancelled peer or overwrite its end reason.
	_ = h.SetHostAudioMute("phone-a", false, true)
	select {
	case reason := <-ended:
		if reason != "offer_cancelled" {
			t.Fatalf("expected offer_cancelled, got %q", reason)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cancelled offer never finished")
	}
	if p.muteCalls.Load() != 0 {
		t.Fatalf("SetHostAudioMute touched a cancelled peer (%d calls)", p.muteCalls.Load())
	}

	// Repeat Host.Close must preserve the first close reason.
	endReason := make(chan string, 1)
	h2 := NewHost(reusableToken, time.Now().Add(time.Hour), func(time.Time, OfferOptions) (Resources, error) {
		return Resources{Peer: &cyclePeer{}, End: func(reason string, _ error, _ *rtc.Status) { endReason <- reason }}, nil
	})
	_, _ = hostClaim(t, h2)
	h2.Close("first_reason")
	h2.Close("second_reason")
	if got := <-endReason; got != "first_reason" {
		t.Fatalf("repeat Close overwrote reason: got %q", got)
	}
}

type blockingCheckAuthority struct {
	budgetAuthority
	blockAllowed atomic.Bool
	entered      chan struct{}
	release      chan struct{}
}

func (a *blockingCheckAuthority) Allowed(key string) bool {
	if a.blockAllowed.CompareAndSwap(true, false) {
		close(a.entered)
		<-a.release
	}
	return a.budgetAuthority.Allowed(key)
}

func TestHostCloseWaitsForInFlightCheckAll(t *testing.T) {
	auth := &blockingCheckAuthority{entered: make(chan struct{}), release: make(chan struct{})}
	h, err := NewPairedHost(auth, func(time.Time, OfferOptions) (Resources, error) {
		return Resources{Peer: &cyclePeer{fakePeer: fakePeer{status: rtc.Status{State: "connected"}}}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("POST", "https://192.168.1.2/offer", strings.NewReader(`{"version":3}`))
	r.Header.Set("X-Test-Client", "phone-a")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("offer failed: %d", w.Code)
	}

	auth.blockAllowed.Store(true)
	checkDone := make(chan struct{})
	go func() {
		defer close(checkDone)
		_, _ = h.CheckAll()
	}()
	<-auth.entered

	closeDone := make(chan struct{})
	go func() {
		defer close(closeDone)
		h.Close("shutdown")
	}()
	select {
	case <-closeDone:
		t.Fatal("Host.Close returned while CheckAll was still running")
	case <-time.After(40 * time.Millisecond):
	}
	close(auth.release)
	select {
	case <-closeDone:
	case <-time.After(2 * time.Second):
		t.Fatal("Host.Close deadlocked waiting for CheckAll")
	}
	<-checkDone
}

func TestWatchdogDeliversOnlyLivePhonesDuringCaptureFailure(t *testing.T) {
	h, _, _ := phoneControlHost(t, nil)
	_, failed := phoneControlClaim(t, h, "phone", false)
	_, live := phoneControlClaim(t, h, "other", false)

	// Native capture can fail while ICE still reports connected. Hold teardown
	// so the desktop hasn't received the session end when the watchdog runs.
	p := failed.resources.Peer.(*cyclePeer)
	p.status.CaptureFailed = true
	p.closing, p.release = make(chan struct{}), make(chan struct{})
	defer close(p.release)
	var delivered atomic.Int32
	if err := h.StartChecks(true, func(entry SessionStatus, phone *PhoneStatus) {
		delivered.Add(1)
		if entry.Client != live.client || entry.Session != live.resources.ID || entry.Status.State != "connected" ||
			phone == nil || phone.Client != live.client || phone.Session != live.resources.ID {
			t.Errorf("unexpected watchdog update for %q: state=%q capture_failed=%t", entry.Client, entry.Status.State, entry.Status.CaptureFailed)
		}
	}); err != nil {
		t.Fatal(err)
	}
	h.checks.Wait()
	if got := delivered.Load(); got != 1 {
		t.Fatalf("got %d live updates, want only the healthy phone", got)
	}
	if reason := failed.server.EndReason(); reason != "audio_session_lost" {
		t.Fatalf("capture failure ended with %q", reason)
	}
}

type watchdogPhoneHook struct {
	*recoveryAuthority
	onPhone func()
}

func (a watchdogPhoneHook) Allowed(client string) bool {
	if client == "phone" {
		a.onPhone()
	}
	return a.recoveryAuthority.Allowed(client)
}

func TestWatchdogSkipsPhoneStoppedBetweenMediaAndDesktopSnapshot(t *testing.T) {
	h, _, authority := phoneControlHost(t, nil)
	token, first := phoneControlClaim(t, h, "phone", false)
	_, other := phoneControlClaim(t, h, "other", false)
	// Hold native cleanup so session_end cannot hide a stale connected
	// update. The other phone must keep getting its own live updates.
	p := first.resources.Peer.(*cyclePeer)
	p.closing, p.release = make(chan struct{}), make(chan struct{})
	release := sync.OnceFunc(func() { close(p.release) })
	defer release()

	// The watchdog checks the phone before polling media and again when
	// collecting the desktop snapshot. Stop at the latter boundary.
	polls := 0
	h.authority = watchdogPhoneHook{authority, func() {
		polls++
		if polls == 2 {
			if w := microphoneCall(h, "phone", "/stop", token, `{"reason":"user_stop"}`); w.Code != 200 {
				t.Errorf("stop returned %d", w.Code)
			}
		}
	}}
	check := func(want ...*managedSession) {
		t.Helper()
		var mu sync.Mutex
		waiting := make(map[string]uint64)
		for _, s := range want {
			waiting[s.client] = s.resources.ID
		}
		if err := h.StartChecks(true, func(entry SessionStatus, phone *PhoneStatus) {
			mu.Lock()
			defer mu.Unlock()
			if entry.Session != waiting[entry.Client] || entry.Status.State != "connected" ||
				phone == nil || phone.Client != entry.Client || phone.Session != entry.Session {
				t.Errorf("unexpected %s update for %q session %d", entry.Status.State, entry.Client, entry.Session)
			}
			delete(waiting, entry.Client)
		}); err != nil {
			t.Fatal(err)
		}
		h.checks.Wait()
		if len(waiting) != 0 {
			t.Errorf("missing live updates: %v", waiting)
		}
	}
	check(other)
	if reason := first.server.EndReason(); reason != "receiver_stop" {
		t.Fatalf("expected Stop between reads, got %q", reason)
	}
	release()
	waitSession(t, first)
	h.authority = authority
	_, next := phoneControlClaim(t, h, "phone", false)
	check(other, next)
}

func TestWatchdogKeepsPhoneSettingsWithCurrentMedia(t *testing.T) {
	for _, tc := range []struct {
		before, after string
		restart       bool
	}{
		{"connected", "disconnected", false},
		{"disconnected", "connected", false},
		{"connected", "connected", true},
		{"connected", "connected", false},
		{"disconnected", "disconnected", false},
	} {
		name := tc.before + "_to_" + tc.after
		if tc.restart {
			name += "_new_route"
		}
		t.Run(name, func(t *testing.T) {
			h, _, authority := phoneControlHost(t, nil)
			peer := &restartPeer{fakePeer: fakePeer{status: rtc.Status{State: tc.before}}}
			factory := h.factory
			h.factory = func(now time.Time, offer OfferOptions) (Resources, error) {
				r, err := factory(now, offer)
				if offer.ClientKey == "phone" {
					r.Peer = peer
				}
				return r, err
			}
			token, first := phoneControlClaim(t, h, "phone", true)
			_, other := phoneControlClaim(t, h, "other", false)
			value := settingsSnapshot()
			// A regular phone poll can change media readiness after the
			// watchdog read the peer but before it copies the settings.
			polls := 0
			h.authority = watchdogPhoneHook{authority, func() {
				polls++
				if polls != 2 {
					return
				}
				post := func(path, body string) {
					if w := microphoneCall(h, "phone", path, token, body); w.Code != 200 {
						t.Errorf("%s returned %d", path, w.Code)
					}
				}
				if tc.restart {
					post("/recover-offer", firstRestart)
					post("/recover-answer", restartAnswer)
				}
				peer.status.State = tc.after
				post("/status", settingsBody(value))
			}}
			var restarts uint64
			if tc.restart {
				restarts = 1
			}
			check := func(requireBoth bool) {
				t.Helper()
				var gotPhone, gotOther bool
				if err := h.StartChecks(true, func(entry SessionStatus, phone *PhoneStatus) {
					if phone == nil || phone.Session != entry.Session || phone.Client != entry.Client {
						t.Error("missing or mismatched phone snapshot")
						return
					}
					if entry.Session == other.resources.ID {
						gotOther = true
						return
					}
					gotPhone = true
					if entry.Session != first.resources.ID || entry.Status.State != tc.after ||
						entry.Status.ICERestarts != restarts || phone.Control == nil {
						t.Errorf("fresh settings paired with %q media from route %d", entry.Status.State, entry.Status.ICERestarts)
					}
				}); err != nil {
					t.Fatal(err)
				}
				h.checks.Wait()
				if (requireBoth && !gotPhone) || !gotOther {
					t.Errorf("missing stable update: phone=%t other=%t", gotPhone, gotOther)
				}
			}
			// A superseded poll may be skipped. A stable poll may not.
			check(tc.before == tc.after && !tc.restart)
			h.authority = authority
			check(true)
			_, err := h.QueuePhoneSettings("phone", first.resources.ID, settingsEdit(value))
			if (err == nil) != (tc.after == "connected") {
				t.Fatalf("edit after %s: %v", tc.after, err)
			}
		})
	}
}

func TestBlockedWatchdogCallbackSkipsOverlappingDelivery(t *testing.T) {
	h := NewHost(reusableToken, time.Now().Add(time.Hour), func(time.Time, OfferOptions) (Resources, error) {
		return Resources{Peer: &cyclePeer{fakePeer: fakePeer{status: rtc.Status{State: "connected"}}}}, nil
	})
	defer h.Close("test")
	token, current := hostClaim(t, h)
	hostAnswer(t, h, token)

	entered, release := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	if err := h.StartChecks(false, func(SessionStatus, *PhoneStatus) {
		close(entered)
		<-release
	}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("first status was not delivered")
	}

	var deliveries atomic.Int32
	next := func() {
		t.Helper()
		if err := h.StartChecks(false, func(SessionStatus, *PhoneStatus) { deliveries.Add(1) }); err != nil {
			t.Fatal(err)
		}
	}
	next()
	// Wait for the second check to decide whether to deliver while the first callback is blocked.
	deadline := time.Now().Add(2 * time.Second)
	for current.checking.Load() {
		if time.Now().After(deadline) {
			t.Fatal("a blocked callback held up the next check")
		}
		runtime.Gosched()
	}
	unblock()
	h.checks.Wait()
	if got := deliveries.Load(); got != 0 {
		t.Fatalf("queued or overlapping status callbacks: %d", got)
	}
	next()
	h.checks.Wait()
	if got := deliveries.Load(); got != 1 {
		t.Fatalf("expected delivery to resume on the next tick, got %d callbacks", got)
	}
}

func TestBlockedWatchdogCallbackDoesNotStallReceiverTimeout(t *testing.T) {
	var nowMu sync.Mutex
	now := time.Now()
	readNow := func() time.Time {
		nowMu.Lock()
		defer nowMu.Unlock()
		return now
	}
	h := NewHost(reusableToken, now.Add(time.Hour), func(time.Time, OfferOptions) (Resources, error) {
		return Resources{Peer: &cyclePeer{fakePeer: fakePeer{status: rtc.Status{State: "connected"}}}}, nil
	})
	h.now = readNow
	defer h.Close("test")

	token, current := hostClaim(t, h)
	hostAnswer(t, h, token)

	entered := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	// Unblock before h.Close("test") waits for in-flight checks.
	defer unblock()

	if err := h.StartChecks(false, func(SessionStatus, *PhoneStatus) {
		close(entered)
		<-release
	}); err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("first watchdog check did not deliver a live status")
	}

	nowMu.Lock()
	now = now.Add(16 * time.Second)
	nowMu.Unlock()
	if err := h.StartChecks(false, nil); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for current.server.EndReason() != "receiver_timeout" && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if current.server.EndReason() != "receiver_timeout" {
		t.Fatalf("blocked status delivery stalled heartbeat enforcement: reason=%q", current.server.EndReason())
	}
	unblock()
	waitSession(t, current)
}
