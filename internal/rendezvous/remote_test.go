package rendezvous

import (
	"bufio"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"testing/iotest"
	"time"
)

func remoteFixture(c Config, url string) RemoteConfig {
	return RemoteConfig{Version: 1, URL: url, HostToken: c.Routes[0].HostToken, ClientToken: c.Routes[0].ClientToken}
}
func TestRemoteConfigurationAndInvitation(t *testing.T) {
	c := remoteFixture(testConfig(), "https://relay.example.test:8443")
	b, _ := json.Marshal(c)
	if _, err := DecodeRemote(strings.NewReader(string(b))); err != nil {
		t.Fatal(err)
	}
	for _, endpoint := range []string{
		"https://relay.example.test:8443",
		"https://relay.example.test/",
		"https://relay.example.test.",
		"https://relay.example.test:",
		"https://Relay.Example.Test",
		"https://1.2.3.4",
		"https://[::1]:8443",
		"https://[::ffff:192.0.2.1]",
		"https://123",
	} {
		good := c
		good.URL = endpoint
		if err := good.Validate(); err != nil {
			t.Fatalf("rejected %s: %v", endpoint, err)
		}
	}
	for _, endpoint := range []string{
		"http://relay.test", "https://user@relay.test", "https://relay.test/a", "https://relay.test?token=x", "https://relay.test#x", "https:///", "https://relay.test:0", "https://relay.test:65536",
		"HTTPS://relay.example.test",
		"https://relay.example.test#",
		"https://relay.example.test/#",
		"https://relay.example.test:443#",
		"https://relay.example.test?",
		"https://127.1",
		"https://example.123",
		"https://relay.123:8443",
		"https://192.168.1",
		"https://256.0.0.1",
		"https://192.168.001.1",
		"https://127.0.0.1.",
		"https://relay.example.test..",
		"https://relay_example.test",
		"https://-relay.example.test",
		"https://example.1a",
		"https://[192.0.2.1]",
		"https://[relay.example]",
		"https://[::1%25en0]",
		"https://[::ffff:010.0.0.1]",
	} {
		bad := c
		bad.URL = endpoint
		if bad.Validate() == nil {
			t.Fatalf("accepted %s", endpoint)
		}
	}
	for _, text := range []string{string(b) + " {}", strings.Repeat(" ", 4097), `{"version":1,"unknown":"secret"}`} {
		if _, err := DecodeRemote(strings.NewReader(text)); err == nil {
			t.Fatal("accepted malformed configuration")
		}
	}
	for _, endpoint := range []string{"HTTPS://relay.example.test", "https://relay.example.test#", "https://example.123", "https://192.168.001.1"} {
		if _, err := Dial(context.Background(), endpoint, c.ClientToken, nil); err == nil {
			t.Fatalf("dial accepted %s", endpoint)
		}
	}
	link := c.Invitation("micdrop://pair/v1/example")
	decoded, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(link, "micdrop://remote/v1/"))
	if err != nil || strings.Contains(string(decoded), c.HostToken) || !strings.Contains(string(decoded), c.ClientToken) {
		t.Fatal("wrong role exported")
	}
}

func TestICECacheUsesBoundedFreshCredentials(t *testing.T) {
	c := testConfig()
	c.STUNURLs = []string{"stun:relay.example.test:3478"}
	c.TURN = &TURNConfig{URLs: []string{"turn:relay.example.test:3478?transport=udp"}, SharedSecret: NewToken()}
	_, server := testService(t, c, nil)
	config := remoteFixture(c, server.URL)
	config.ForceRelay = true
	cache := NewICECache(config, server.Client())
	first, err := cache.Get(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		next, err := cache.Get(context.Background())
		if err != nil || next.Servers[1].Username != first.Servers[1].Username {
			t.Fatal("credentials not cached")
		}
	}
	first.ExpiresAt = time.Now().Add(20 * time.Second).Unix()
	if first.Validate(time.Now(), true) == nil {
		t.Fatal("accepted expiring credentials")
	}
	first.ExpiresAt = time.Now().Add(10 * time.Minute).Unix()
	first.Servers = nil
	if first.Validate(time.Now(), true) == nil {
		t.Fatal("forced relay silently allowed direct")
	}
	if first.Validate(time.Now(), false) != nil {
		t.Fatal("direct-only configuration rejected")
	}
	config.HostToken = NewToken()
	if _, err := NewICECache(config, server.Client()).Get(context.Background()); err == nil {
		t.Fatal("bad resource token accepted")
	}
	if _, err := NewICECache(remoteFixture(c, server.URL), nil).Get(context.Background()); err == nil {
		t.Fatal("untrusted outer TLS accepted")
	}
}

func TestICECacheRefreshesBeforeServerLifetimeElapses(t *testing.T) {
	// A client clock one minute behind is within the allowed skew. At
	// 9m30s the client sees 90 seconds left, but TURN sees only 30.
	now := time.Unix(1_800_000_000, 0)
	requests := 0
	client := &http.Client{Transport: roundTripperFunc(func(*http.Request) (*http.Response, error) {
		requests++
		body, _ := json.Marshal(ICEConfiguration{
			Version: 1, ExpiresAt: now.Add(CredentialLifetime + time.Minute).Unix(),
			Servers: []ICEServer{{URLs: []string{"turn:relay.example.test:3478?transport=udp"}, Username: "user", Credential: "test"}},
		})
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(string(body)))}, nil
	})}
	config := remoteFixture(testConfig(), "https://relay.example.test")
	config.ForceRelay = true
	cache := NewICECache(config, client)
	cache.now = func() time.Time { return now }
	start := now
	for _, check := range []struct {
		elapsed time.Duration
		want    int
	}{
		{0, 1}, {9*time.Minute - time.Millisecond, 1},
		{9 * time.Minute, 2}, {9*time.Minute + 30*time.Second, 2},
	} {
		now = start.Add(check.elapsed)
		if _, err := cache.Get(context.Background()); err != nil {
			t.Fatal(err)
		}
		if requests != check.want {
			t.Errorf("after %v got %d fetches, want %d", check.elapsed, requests, check.want)
		}
	}
}

func TestICECacheDoesNotRestoreAnEntryAfterAFailedRefresh(t *testing.T) {
	start := time.Unix(1_800_000_000, 0)
	now, requests := start, 0
	client := &http.Client{Transport: roundTripperFunc(func(*http.Request) (*http.Response, error) {
		requests++
		if requests == 2 {
			return nil, errors.New("interrupted refresh")
		}
		body, _ := json.Marshal(ICEConfiguration{Version: 1, ExpiresAt: now.Add(CredentialLifetime).Unix()})
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(string(body)))}, nil
	})}
	cache := NewICECache(remoteFixture(testConfig(), "https://relay.example.test"), client)
	cache.now = func() time.Time { return now }
	if _, err := cache.Get(context.Background()); err != nil {
		t.Fatal(err)
	}
	now = start.Add(9 * time.Minute)
	if _, err := cache.Get(context.Background()); err == nil || requests != 2 {
		t.Fatal("refresh should have failed")
	}
	// A time correction cannot bring back a discarded response during cooldown.
	now = now.Add(-time.Second)
	if _, err := cache.Get(context.Background()); err == nil || requests != 2 {
		t.Fatal("old entry was reused or refresh retried too early")
	}
	now = now.Add(4 * time.Second)
	if _, err := cache.Get(context.Background()); err != nil || requests != 3 {
		t.Fatal("recovery after cooldown failed")
	}
}

func TestICEExpiryOutsideTheWindowIsPutDownToTheClock(t *testing.T) {
	// The service stamps its own time plus CredentialLifetime. Shift only this side's clock.
	stamped := time.Unix(1_800_000_000, 0)
	value := ICEConfiguration{Version: 1, ExpiresAt: stamped.Add(CredentialLifetime).Unix(), Servers: []ICEServer{
		{URLs: []string{"turn:relay.example.test:3478?transport=udp"}, Username: "user", Credential: "secret"},
	}}
	for _, tc := range []struct {
		shift time.Duration
		clock bool
	}{
		{-61 * time.Second, true}, {-60 * time.Second, false}, {0, false}, {539 * time.Second, false}, {540 * time.Second, true},
	} {
		err := value.Validate(stamped.Add(tc.shift), true)
		if tc.clock != errors.Is(err, ErrICEClock) || (!tc.clock && err != nil) {
			t.Fatalf("clock shifted by %v: %v", tc.shift, err)
		}
	}
	other := value
	other.Servers = nil
	if err := other.Validate(stamped.Add(-2*time.Minute), true); err == nil || errors.Is(err, ErrICEClock) {
		t.Fatal("a response with another defect was put down to the clock")
	}
	missing := value
	missing.ExpiresAt = 0 // what a response without expires_at decodes to
	if err := missing.Validate(stamped, true); err == nil || errors.Is(err, ErrICEClock) {
		t.Fatal("a response without an expiry was put down to the clock")
	}

	c := testConfig()
	c.TURN = &TURNConfig{URLs: []string{"turn:relay.example.test:3478?transport=udp"}, SharedSecret: NewToken()}
	fresh := func() *ICECache { // a service of its own each time, so its issuance limit stays out of the way
		_, server := testService(t, c, nil)
		config := remoteFixture(c, server.URL)
		config.ForceRelay = true
		return NewICECache(config, server.Client())
	}
	for _, shift := range []time.Duration{-2 * time.Minute, 10 * time.Minute} {
		cache := fresh()
		cache.now = func() time.Time { return time.Now().Add(shift) }
		for attempt := 0; attempt < 3; attempt++ {
			if attempt == 2 {
				cache.nextAttempt = time.Time{} // the retry limit has passed: the service is asked again
			}
			// Attempt 1 is inside the retry limit and must still give the reason.
			if _, err := cache.Get(context.Background()); !errors.Is(err, ErrICEClock) {
				t.Fatalf("clock shifted by %v, attempt %d: %v", shift, attempt, err)
			}
		}
	}
	cache := fresh()
	cache.now = func() time.Time { return time.Now().Add(-2 * time.Minute) }
	if _, err := cache.Get(context.Background()); !errors.Is(err, ErrICEClock) {
		t.Fatal(err)
	}
	cache.now = time.Now
	if _, err := cache.Get(context.Background()); err != nil {
		t.Fatal("credentials refused after the clock was corrected:", err)
	}
}

func TestOutboundListenerServesRepeatedPairedHTTPAndCancelsIdleAccept(t *testing.T) {
	c := testConfig()
	service, relay := testService(t, c, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	listener, err := Listen(ctx, remoteFixture(c, relay.URL), relay.Client())
	if err != nil {
		t.Fatal(err)
	}
	host, phone := cert(t), cert(t)
	roots := x509.NewCertPool()
	roots.AddCert(host.Leaf)
	config := &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{host}, ClientAuth: tls.RequireAnyClientCert}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if len(r.TLS.PeerCertificates) != 1 || !r.TLS.PeerCertificates[0].Equal(phone.Leaf) {
			http.Error(w, "Forbidden", 403)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"ok":true}`)
	}), ReadHeaderTimeout: time.Second}
	done := make(chan error, 1)
	go func() { done <- server.Serve(tls.NewListener(listener, config)) }()
	defer server.Close()
	for i := 0; i < 3; i++ {
		raw, err := Dial(ctx, relay.URL, c.Routes[0].ClientToken, relay.Client())
		if err != nil {
			t.Fatal(err)
		}
		client := tls.Client(raw, &tls.Config{MinVersion: tls.VersionTLS13, RootCAs: roots, ServerName: "paired.test", Certificates: []tls.Certificate{phone}})
		client.SetDeadline(time.Now().Add(3 * time.Second))
		if _, err = io.WriteString(client, "GET /status HTTP/1.0\r\nHost: paired.test\r\nConnection: close\r\n\r\n"); err != nil {
			t.Fatal(err)
		}
		response, err := http.ReadResponse(bufio.NewReader(client), nil)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(response.Body)
		response.Body.Close()
		client.Close()
		if err != nil || response.StatusCode != 200 || string(body) != `{"ok":true}` {
			t.Fatal("paired response failed")
		}
	}
	listener.Close()
	select {
	case err := <-done:
		if !errors.Is(err, net.ErrClosed) && !errors.Is(err, http.ErrServerClosed) {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("idle accept stuck")
	}
	awaitEmpty(t, service)
}

func TestICECacheTransportFailureAllowsFastRetryWithinRecoveryWindow(t *testing.T) {
	c := testConfig()
	c.STUNURLs = []string{"stun:relay.example.test:3478"}
	_, server := testService(t, c, nil)
	now := time.Now()
	failTransport := true
	base := server.Client().Transport
	client := &http.Client{Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
		if failTransport {
			return nil, errors.New("network unreachable")
		}
		return base.RoundTrip(r)
	})}
	cache := NewICECache(remoteFixture(c, server.URL), client)
	cache.now = func() time.Time { return now }
	if _, err := cache.Get(context.Background()); err == nil {
		t.Fatal("expected initial transport error")
	}
	failTransport = false
	now = now.Add(2 * time.Second)
	if _, err := cache.Get(context.Background()); err == nil {
		t.Fatal("expected short cooldown to suppress immediate hammer")
	}
	now = now.Add(2 * time.Second) // 4s total (< 30s)
	if _, err := cache.Get(context.Background()); err != nil {
		t.Fatalf("transport failure locked out ICE fetch for 30s: %v", err)
	}
}

func TestOutboundListenerRedialsImmediatelyAfterNormalPollExpiration(t *testing.T) {
	c := testConfig()
	service, relay := testService(t, c, func(s *Server) {
		s.waitTimeout = 40 * time.Millisecond
		s.principals = map[[32]byte]*principal{}
		state := &routeState{}
		for role, token := range []string{c.Routes[0].HostToken, c.Routes[0].ClientToken} {
			servicePrincipal := &principal{route: state, role: role, requests: newBucket(100, 100), ice: newBucket(2, 1.0/30)}
			s.principals[sha256.Sum256([]byte(token))] = servicePrincipal
		}
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	listener, err := Listen(ctx, remoteFixture(c, relay.URL), relay.Client())
	if err != nil {
		t.Fatal(err)
	}
	listener.(*remoteListener).minPollWait = 20 * time.Millisecond

	accepted := make(chan net.Conn, 1)
	go func() {
		conn, acceptErr := listener.Accept()
		if acceptErr == nil {
			accepted <- conn
		}
	}()
	// Let multiple unmatched poll windows expire; exponential backoff would sleep >=1s+2s+4s.
	time.Sleep(180 * time.Millisecond)
	dialStarted := time.Now()
	clientConn, err := Dial(ctx, relay.URL, c.Routes[0].ClientToken, relay.Client())
	if err != nil {
		t.Fatal(err)
	}
	defer clientConn.Close()
	if time.Since(dialStarted) > 750*time.Millisecond {
		t.Fatalf("unmatched polls accumulated exponential backoff (%v)", time.Since(dialStarted))
	}
	select {
	case hostConn := <-accepted:
		hostConn.Close()
	case <-time.After(time.Second):
		t.Fatal("host did not accept matched tunnel")
	}
	listener.Close()
	awaitEmpty(t, service)
}

func TestRemoteListenerShutdownLetsInFlightResponseFlush(t *testing.T) {
	c := testConfig()
	service, relay := testService(t, c, nil)
	connCtx, cancelConns := context.WithCancel(context.Background())
	defer cancelConns()
	listener, err := Listen(connCtx, remoteFixture(c, relay.URL), relay.Client())
	if err != nil {
		t.Fatal(err)
	}
	host, phone := cert(t), cert(t)
	roots := x509.NewCertPool()
	roots.AddCert(host.Leaf)
	tlsCfg := &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{host}, ClientAuth: tls.RequireAnyClientCert}

	entered, flush := make(chan struct{}), make(chan struct{})
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Length", "11")
		_, _ = io.WriteString(w, `{"ok":true}`)
		close(entered)
		<-flush
	}), ReadHeaderTimeout: time.Second}
	serveDone := make(chan error, 1)
	go func() { serveDone <- server.Serve(tls.NewListener(listener, tlsCfg)) }()

	clientResult := make(chan string, 1)
	go func() {
		raw, err := Dial(connCtx, relay.URL, c.Routes[0].ClientToken, relay.Client())
		if err != nil {
			clientResult <- "dial:" + err.Error()
			return
		}
		client := tls.Client(raw, &tls.Config{MinVersion: tls.VersionTLS13, RootCAs: roots, ServerName: "paired.test", Certificates: []tls.Certificate{phone}})
		defer client.Close()
		client.SetDeadline(time.Now().Add(3 * time.Second))
		if _, err := io.WriteString(client, "POST /stop HTTP/1.0\r\nHost: paired.test\r\nConnection: close\r\n\r\n"); err != nil {
			clientResult <- "write:" + err.Error()
			return
		}
		resp, err := http.ReadResponse(bufio.NewReader(client), nil)
		if err != nil {
			clientResult <- "read:" + err.Error()
			return
		}
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			clientResult <- "body:" + err.Error()
			return
		}
		clientResult <- string(body)
	}()

	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		close(flush)
		t.Fatal("handler did not start")
	}

	shutdownDone := make(chan error, 1)
	go func() {
		sctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		shutdownDone <- server.Shutdown(sctx)
	}()
	// Wait for Serve() to exit (confirming listener.Close() has already been called by Shutdown).
	select {
	case <-serveDone:
	case <-time.After(2 * time.Second):
		close(flush)
		t.Fatal("server.Serve did not exit after Shutdown closed listener")
	}
	close(flush)

	select {
	case got := <-clientResult:
		if got != `{"ok":true}` {
			t.Fatalf("in-flight remote response was aborted during Shutdown: %s", got)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("remote response timed out")
	}
	if err := <-shutdownDone; err != nil {
		t.Fatalf("server.Shutdown failed: %v", err)
	}
	cancelConns()
	awaitEmpty(t, service)
}

type roundTripperFunc func(*http.Request) (*http.Response, error)

func (f roundTripperFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type delayedICEBody struct {
	io.Reader
	atEOF func()
}

func (b delayedICEBody) Read(p []byte) (int, error) {
	n, err := b.Reader.Read(p)
	if err == io.EOF {
		b.atEOF()
	}
	return n, err
}

func TestICECacheRetriesInterruptedBodiesFromTheTimeOfFailure(t *testing.T) {
	start := time.Unix(1_800_000_000, 0)
	fresh, err := json.Marshal(ICEConfiguration{
		Version:   1,
		ExpiresAt: start.Add(CredentialLifetime).Unix(),
		Servers:   []ICEServer{{URLs: []string{"turn:relay.example.test:3478?transport=udp"}, Username: "user", Credential: "secret"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		body  string
		end   error
		delay time.Duration
	}{
		{"short HTTP body despite complete JSON", string(fresh), io.ErrUnexpectedEOF, 3 * time.Second},
		{"timeout during body", "{", context.DeadlineExceeded, 3 * time.Second},
		{"clean EOF with invalid JSON", "{", io.EOF, 30 * time.Second},
		{"oversize", strings.Repeat(" ", 16385), io.EOF, 30 * time.Second},
	} {
		t.Run(tc.name, func(t *testing.T) {
			now := start
			hits := 0
			client := &http.Client{Transport: roundTripperFunc(func(*http.Request) (*http.Response, error) {
				hits++
				var body io.Reader = strings.NewReader(string(fresh))
				if hits == 1 {
					slow := delayedICEBody{Reader: strings.NewReader(tc.body), atEOF: func() { now = now.Add(4 * time.Second) }}
					body = io.MultiReader(slow, iotest.ErrReader(tc.end))
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(body)}, nil
			})}
			config := remoteFixture(testConfig(), "https://relay.example.test")
			config.ForceRelay = true
			cache := NewICECache(config, client)
			cache.now = func() time.Time { return now }
			if _, err := cache.Get(context.Background()); err == nil || errors.Is(err, ErrICEClock) {
				t.Fatalf("expected a fetch failure, got %v", err)
			}
			now = now.Add(tc.delay - time.Nanosecond)
			if _, err := cache.Get(context.Background()); err == nil || hits != 1 {
				t.Fatalf("retried before cooldown ended: %v, hits=%d", err, hits)
			}
			now = now.Add(time.Nanosecond)
			// Four phones sharing a host should need just one successful refetch.
			results := make(chan error, 4)
			for range cap(results) {
				go func() {
					_, err := cache.Get(context.Background())
					results <- err
				}()
			}
			for range cap(results) {
				if err := <-results; err != nil {
					t.Errorf("failed to recover after %v: %v", tc.delay, err)
				}
			}
			if hits != 2 {
				t.Fatalf("got %d requests, want one failure and one retry", hits)
			}
		})
	}
}

func TestICECacheMeasuresLifetimeAfterReadingTheWholeBody(t *testing.T) {
	for _, tc := range []struct {
		name     string
		seconds  int
		badClock bool
	}{
		{"too short", 60, true}, {"minimum", 61, false},
		{"maximum", 660, false}, {"too long", 661, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			now := time.Unix(1_800_000_000, 0)
			hits := 0
			client := &http.Client{Transport: roundTripperFunc(func(*http.Request) (*http.Response, error) {
				hits++
				finish := now.Add(6 * time.Second)
				body, _ := json.Marshal(ICEConfiguration{
					Version:   1,
					ExpiresAt: finish.Add(time.Duration(tc.seconds) * time.Second).Unix(),
					Servers:   []ICEServer{},
				})
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(delayedICEBody{
					Reader: strings.NewReader(string(body)),
					atEOF:  func() { now = finish },
				})}, nil
			})}
			cache := NewICECache(remoteFixture(testConfig(), "https://relay.example.test"), client)
			cache.now = func() time.Time { return now }
			result, err := cache.Get(context.Background())
			if !tc.badClock {
				if err != nil || result.ExpiresAt-now.Unix() != int64(tc.seconds) {
					t.Fatal("valid lifetime at body completion", err)
				}
				return
			}
			if !errors.Is(err, ErrICEClock) {
				t.Fatal("expected clock error at body completion", err)
			}
			now = now.Add(29 * time.Second)
			if _, err := cache.Get(context.Background()); !errors.Is(err, ErrICEClock) || hits != 1 {
				t.Fatalf("lost clock reason or retried before 30 seconds after body completion: %v, hits=%d", err, hits)
			}
			now = now.Add(time.Second)
			if _, err := cache.Get(context.Background()); !errors.Is(err, ErrICEClock) || hits != 2 {
				t.Fatalf("did not retry at 30 seconds: %v, hits=%d", err, hits)
			}
		})
	}
}

func TestICECacheUsesCompletionClockForBackoffAndValidation(t *testing.T) {
	c := testConfig()
	c.STUNURLs = []string{"stun:relay.example.test:3478"}
	now := time.Unix(1_800_000_000, 0).UTC()

	// 1. A slow transport timeout (>= 3s) must still enforce the full 3s post-failure cooldown.
	hits := 0
	client := &http.Client{Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
		hits++
		now = now.Add(4 * time.Second)
		return nil, errors.New("i/o timeout")
	})}
	cache := NewICECache(remoteFixture(c, "https://relay.example.test"), client)
	cache.now = func() time.Time { return now }
	if _, err := cache.Get(context.Background()); err == nil {
		t.Fatal("expected transport timeout error")
	}
	now = now.Add(1 * time.Second) // Only 1s after failure completed; must stay in 3s cooldown.
	if _, err := cache.Get(context.Background()); err == nil {
		t.Fatal("expected cooldown error")
	}
	if hits != 1 {
		t.Fatalf("cooldown bypassed after slow timeout: hits=%d want=1", hits)
	}
	now = now.Add(2 * time.Second) // 3s after failure completed; retry allowed.
	if _, err := cache.Get(context.Background()); err == nil {
		t.Fatal("expected second timeout error")
	}
	if hits != 2 {
		t.Fatalf("retry did not fire after 3s post-failure cooldown: hits=%d want=2", hits)
	}

	// 2. A slow valid response whose expiry is within 60s skew of completion time must not trigger ErrICEClock.
	now = time.Unix(1_800_000_000, 0).UTC()
	slowClient := &http.Client{Transport: roundTripperFunc(func(r *http.Request) (*http.Response, error) {
		now = now.Add(6 * time.Second)
		// Server clock is 55s ahead of completion time (within 60s skew), but 61s ahead of pre-request time.
		body, _ := json.Marshal(ICEConfiguration{
			Version:   1,
			ExpiresAt: now.Add(55*time.Second + CredentialLifetime).Unix(),
			Servers:   []ICEServer{{URLs: []string{"stun:relay.example.test:3478"}}},
		})
		return &http.Response{
			StatusCode: 200,
			Header:     http.Header{"Content-Type": []string{"application/json"}},
			Body:       io.NopCloser(strings.NewReader(string(body))),
		}, nil
	})}
	slowCache := NewICECache(remoteFixture(c, "https://relay.example.test"), slowClient)
	slowCache.now = func() time.Time { return now }
	if _, err := slowCache.Get(context.Background()); err != nil {
		t.Fatalf("slow response falsely failed validation against pre-request clock: %v", err)
	}
}

func TestDefaultHTTPClientEnforcesTLS13(t *testing.T) {
	client := defaultHTTPClient()
	transport, ok := client.Transport.(*http.Transport)
	if !ok || transport == nil {
		t.Fatalf("expected *http.Transport, got %T", client.Transport)
	}
	if transport.TLSClientConfig == nil || transport.TLSClientConfig.MinVersion != tls.VersionTLS13 {
		t.Fatalf("default rendezvous HTTP client must require TLS 1.3, got %+v", transport.TLSClientConfig)
	}
}
