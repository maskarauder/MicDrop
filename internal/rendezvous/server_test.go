package rendezvous

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/maskarauder/MicDrop/internal/identity"
	"github.com/maskarauder/MicDrop/internal/pairing"
)

func timeFixture() time.Time { return time.Date(2026, 10, 9, 0, 0, 0, 0, time.UTC) }
func testService(t *testing.T, c Config, edit func(*Server)) (*Server, *httptest.Server) {
	t.Helper()
	s, err := New(c)
	if err != nil {
		t.Fatal(err)
	}
	if edit != nil {
		edit(s)
	}
	h := httptest.NewUnstartedServer(s)
	h.Config.ErrorLog = log.New(io.Discard, "", 0)
	h.TLS = &tls.Config{MinVersion: tls.VersionTLS13}
	h.StartTLS()
	t.Cleanup(func() { s.Close(); h.Close() })
	return s, h
}
func rawDial(t *testing.T, h *httptest.Server, token string) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	c, _, err := websocket.Dial(ctx, h.URL+"/v1/tunnel", &websocket.DialOptions{HTTPClient: h.Client(), HTTPHeader: http.Header{"Authorization": []string{"Bearer " + token}}, Subprotocols: []string{Subprotocol}})
	if err != nil {
		t.Fatal(err)
	}
	c.SetReadLimit(MaxFrameBytes)
	t.Cleanup(func() { c.CloseNow() })
	return c
}
func ready(t *testing.T, c *websocket.Conn) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	typ, b, err := c.Read(ctx)
	if err != nil || typ != websocket.MessageText || string(b) != Ready {
		t.Fatalf("missing ready: %v", err)
	}
}
func closed(t *testing.T, c *websocket.Conn) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, _, err := c.Read(ctx); err == nil || errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("socket did not close: %v", err)
	}
}
func request(t *testing.T, h *httptest.Server, path, token string) *http.Response {
	t.Helper()
	r, _ := http.NewRequest(http.MethodGet, h.URL+path, nil)
	r.Header.Set("Authorization", "Bearer "+token)
	resp, err := h.Client().Do(r)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}
func awaitEmpty(t *testing.T, s *Server) {
	t.Helper()
	deadline := time.After(3 * time.Second)
	tick := time.NewTicker(time.Millisecond)
	defer tick.Stop()
	for {
		s.mu.Lock()
		n := 0
		for _, p := range s.principals {
			n += p.route.count[p.role]
		}
		s.mu.Unlock()
		if n == 0 {
			return
		}
		select {
		case <-deadline:
			t.Fatal("tunnel reservations leaked")
		case <-tick.C:
		}
	}
}

func TestRelayDuplexCloseAndReuse(t *testing.T) {
	c := testConfig()
	s, h := testService(t, c, nil)
	for range 3 {
		host := rawDial(t, h, c.Routes[0].HostToken)
		client := rawDial(t, h, c.Routes[0].ClientToken)
		ready(t, host)
		ready(t, client)
		for _, pair := range [][2]*websocket.Conn{{host, client}, {client, host}} {
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			payload := bytes.Repeat([]byte{0, 7, 255, 42}, 8192)
			if err := pair[0].Write(ctx, websocket.MessageBinary, payload); err != nil {
				t.Fatal(err)
			}
			typ, b, err := pair[1].Read(ctx)
			cancel()
			if err != nil || typ != websocket.MessageBinary || !bytes.Equal(payload, b) {
				t.Fatalf("relay altered bytes: %v", err)
			}
		}
		client.CloseNow()
		closed(t, host)
		awaitEmpty(t, s)
	}
}

func TestTokensCannotCrossRoutesAndWaitIsBounded(t *testing.T) {
	c := testConfig()
	other := testConfig().Routes[0]
	other.ID = "other"
	c.Routes = append(c.Routes, other)
	s, h := testService(t, c, func(s *Server) { s.waitTimeout = 500 * time.Millisecond })
	a := rawDial(t, h, c.Routes[0].HostToken)
	b := rawDial(t, h, c.Routes[1].ClientToken)
	closed(t, a)
	closed(t, b)
	awaitEmpty(t, s)
}

// A client that arrives as the host's wait expires is told Ready, so the relay
// must keep that host. The test holds the server lock across the expiry, pairs
// the host the way match does for such a client, and expects the host to be
// told Ready as well.
func TestMatchAtWaitExpiryKeepsTheTunnel(t *testing.T) {
	c := testConfig()
	s, h := testService(t, c, func(s *Server) { s.waitTimeout = 50 * time.Millisecond })
	socket := rawDial(t, h, c.Routes[0].HostToken)
	route := s.principals[sha256.Sum256([]byte(c.Routes[0].HostToken))].route
	deadline := time.After(3 * time.Second)
	for {
		s.mu.Lock()
		if len(route.waiting[0]) == 1 {
			break
		}
		s.mu.Unlock()
		select {
		case <-deadline:
			t.Fatal("host never waited")
		case <-time.After(time.Millisecond):
		}
	}
	// The lock stays held while the host's wait expires.
	time.Sleep(3 * s.waitTimeout)
	host := route.waiting[0][0]
	route.waiting[0] = nil
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	client := &endpoint{ctx: ctx, cancel: cancel, ready: make(chan struct{}), data: make(chan relayMessage), principal: s.principals[sha256.Sum256([]byte(c.Routes[0].ClientToken))]}
	host.peer, client.peer = client, host
	close(host.ready)
	close(client.ready)
	s.mu.Unlock()
	ready(t, socket)
	cancel()
	closed(t, socket)
	awaitEmpty(t, s)
}

func TestCapacityAndShutdownReleasePendingConnections(t *testing.T) {
	c := testConfig()
	s, h := testService(t, c, nil)
	var conns []*websocket.Conn
	for range MaxConnectionsPerRole {
		conns = append(conns, rawDial(t, h, c.Routes[0].HostToken))
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_, resp, err := websocket.Dial(ctx, h.URL+"/v1/tunnel", &websocket.DialOptions{HTTPClient: h.Client(), HTTPHeader: http.Header{"Authorization": []string{"Bearer " + c.Routes[0].HostToken}}, Subprotocols: []string{Subprotocol}})
	if err == nil || resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatal("capacity not enforced")
	}
	s.Close()
	for _, conn := range conns {
		closed(t, conn)
	}
	awaitEmpty(t, s)
}

func TestInvalidFramesAndIdleConnectionsCloseBothSides(t *testing.T) {
	for _, test := range []string{"text", "large", "empty", "idle"} {
		t.Run(test, func(t *testing.T) {
			c := testConfig()
			s, h := testService(t, c, func(s *Server) {
				if test == "idle" {
					s.idleTimeout = 500 * time.Millisecond
				}
			})
			a := rawDial(t, h, c.Routes[0].HostToken)
			b := rawDial(t, h, c.Routes[0].ClientToken)
			ready(t, a)
			ready(t, b)
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			switch test {
			case "text":
				_ = a.Write(ctx, websocket.MessageText, []byte("bad"))
			case "large":
				_ = a.Write(ctx, websocket.MessageBinary, make([]byte, MaxFrameBytes+1))
			case "empty":
				_ = a.Write(ctx, websocket.MessageBinary, nil)
			}
			closed(t, b)
			awaitEmpty(t, s)
		})
	}
}

func TestCredentialIssuanceExpiryAndRateLimits(t *testing.T) {
	c := testConfig()
	c.STUNURLs = []string{"stun:relay.example:3478"}
	c.TURN = &TURNConfig{URLs: []string{"turn:relay.example:3478?transport=udp"}, SharedSecret: NewToken()}
	_, h := testService(t, c, func(s *Server) { s.now = timeFixture })
	var previous string
	for range ICEBurst {
		resp := request(t, h, "/v1/ice", c.Routes[0].ClientToken)
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 || resp.Header.Get("Cache-Control") != "no-store" {
			t.Fatal("ICE response not private")
		}
		var ice ICEConfiguration
		if json.Unmarshal(b, &ice) != nil || ice.Version != 1 || len(ice.Servers) != 2 || ice.ExpiresAt != timeFixture().Add(CredentialLifetime).Unix() {
			t.Fatal("incorrect ICE response")
		}
		turn := ice.Servers[1]
		mac := hmac.New(sha1.New, []byte(c.TURN.SharedSecret))
		_, _ = mac.Write([]byte(turn.Username))
		if turn.Credential != base64.StdEncoding.EncodeToString(mac.Sum(nil)) || !strings.HasPrefix(turn.Username, strconv.FormatInt(ice.ExpiresAt, 10)+":") || turn.Username == previous {
			t.Fatal("invalid TURN REST credentials")
		}
		previous = turn.Username
		for _, secret := range []string{c.TURN.SharedSecret, c.Routes[0].HostToken, c.Routes[0].ClientToken} {
			if bytes.Contains(b, []byte(secret)) {
				t.Fatal("secret disclosed")
			}
		}
	}
	resp := request(t, h, "/v1/ice", c.Routes[0].ClientToken)
	defer resp.Body.Close()
	if resp.StatusCode != 429 {
		t.Fatal("credential issuance is unlimited")
	}
}

func TestRequestPolicyAndAuthentication(t *testing.T) {
	c := testConfig()
	s, h := testService(t, c, nil)
	for _, tc := range []struct {
		path, token string
		code        int
	}{{"/v1/ice", "wrong", 401}, {"/v1/ice?token=secret", c.Routes[0].HostToken, 400}, {"/v1/ice", c.Routes[0].HostToken, 200}, {"/v1/tunnel", c.Routes[0].HostToken, 400}} {
		resp := request(t, h, tc.path, tc.token)
		resp.Body.Close()
		if resp.StatusCode != tc.code {
			t.Fatalf("unexpected policy response: %d", resp.StatusCode)
		}
	}
	for _, header := range []string{"Origin", "Authorization"} {
		r, _ := http.NewRequest("GET", h.URL+"/v1/ice", nil)
		r.Header.Set("Authorization", "Bearer "+c.Routes[0].HostToken)
		r.Header.Add(header, "untrusted")
		resp, err := h.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode == 200 {
			t.Fatal("accepted ambiguous/browser request")
		}
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest("GET", "/v1/ice", nil))
	if w.Code != 426 {
		t.Fatal("accepted plaintext")
	}
	if _, err := Dial(context.Background(), "http://localhost", c.Routes[0].HostToken, nil); err == nil {
		t.Fatal("client accepted plaintext")
	}
}

func TestByteRateLimitAndAbsoluteLifetime(t *testing.T) {
	for _, mode := range []string{"byte rate", "lifetime"} {
		t.Run(mode, func(t *testing.T) {
			c := testConfig()
			s, h := testService(t, c, func(s *Server) {
				if mode == "lifetime" {
					s.lifetime = 500 * time.Millisecond
				} else {
					s.now = timeFixture
				}
			})
			a := rawDial(t, h, c.Routes[0].HostToken)
			b := rawDial(t, h, c.Routes[0].ClientToken)
			ready(t, a)
			ready(t, b)
			if mode == "byte rate" {
				ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
				defer cancel()
				for range 4 {
					if err := a.Write(ctx, websocket.MessageBinary, make([]byte, MaxFrameBytes)); err != nil {
						t.Fatal(err)
					}
					if _, _, err := b.Read(ctx); err != nil {
						t.Fatal(err)
					}
				}
				_ = a.Write(ctx, websocket.MessageBinary, []byte{1})
			}
			closed(t, b)
			awaitEmpty(t, s)
		})
	}
}

func TestDialRejectsRedirectAndUntrustedOuterTLS(t *testing.T) {
	var calls atomic.Int32
	target := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1) }))
	defer target.Close()
	redirect := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusTemporaryRedirect)
	}))
	defer redirect.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, err := Dial(ctx, redirect.URL, NewToken(), redirect.Client()); err == nil || calls.Load() != 0 {
		t.Fatal("followed rendezvous redirect")
	}
	c := testConfig()
	_, h := testService(t, c, nil)
	if conn, err := Dial(ctx, h.URL, c.Routes[0].HostToken, nil); err == nil {
		conn.Close()
		t.Fatal("accepted an untrusted rendezvous certificate")
	}
}

func TestPendingDialCancellationAndActiveShutdown(t *testing.T) {
	c := testConfig()
	s, h := testService(t, c, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	if conn, err := Dial(ctx, h.URL, c.Routes[0].HostToken, h.Client()); err == nil {
		conn.Close()
		t.Fatal("unpaired dial ignored cancellation")
	}
	awaitEmpty(t, s)
	a := rawDial(t, h, c.Routes[0].HostToken)
	b := rawDial(t, h, c.Routes[0].ClientToken)
	ready(t, a)
	ready(t, b)
	s.Close()
	closed(t, a)
	closed(t, b)
	awaitEmpty(t, s)
}

func cert(t *testing.T) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), DNSNames: []string{"paired.test"}, KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth}, IsCA: true, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	leaf, _ := x509.ParseCertificate(der)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}
}
func streams(t *testing.T, h *httptest.Server, c Config) (net.Conn, net.Conn) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	var a, b net.Conn
	var ea, eb error
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); a, ea = Dial(ctx, h.URL, c.Routes[0].HostToken, h.Client()) }()
	go func() { defer wg.Done(); b, eb = Dial(ctx, h.URL, c.Routes[0].ClientToken, h.Client()) }()
	wg.Wait()
	if ea != nil || eb != nil {
		t.Fatalf("tunnel dial failed: %v / %v", ea, eb)
	}
	t.Cleanup(func() { a.Close(); b.Close() })
	return a, b
}

func TestPairedTLSAcrossUntrustedRelay(t *testing.T) {
	for _, mode := range []string{"paired", "substituted host", "unapproved phone"} {
		t.Run(mode, func(t *testing.T) {
			c := testConfig()
			_, h := testService(t, c, nil)
			a, b := streams(t, h, c)
			host, phone := cert(t), cert(t)
			expectedPhone, _ := identity.PublicKeyFingerprint(phone.Leaf.PublicKey)
			roots := x509.NewCertPool()
			roots.AddCert(host.Leaf)
			if mode == "substituted host" {
				host = cert(t)
			}
			if mode == "unapproved phone" {
				phone = cert(t)
			}
			server := tls.Server(a, &tls.Config{MinVersion: tls.VersionTLS13, MaxVersion: tls.VersionTLS13, Certificates: []tls.Certificate{host}, ClientAuth: tls.RequireAnyClientCert, VerifyConnection: func(cs tls.ConnectionState) error {
				key, err := pairing.ClientKey(&cs, time.Now())
				if err != nil || key != expectedPhone {
					return errors.New("unapproved peer")
				}
				return nil
			}})
			client := tls.Client(b, &tls.Config{MinVersion: tls.VersionTLS13, RootCAs: roots, ServerName: "paired.test", Certificates: []tls.Certificate{phone}})
			deadline := time.Now().Add(2 * time.Second)
			server.SetDeadline(deadline)
			client.SetDeadline(deadline)
			done := make(chan error, 1)
			go func() {
				err := server.Handshake()
				if err == nil {
					_, err = server.Write([]byte("authenticated SDP"))
				}
				done <- err
			}()
			payload, err := io.ReadAll(io.LimitReader(client, 17))
			serverErr := <-done
			if mode == "paired" {
				if err != nil || serverErr != nil || string(payload) != "authenticated SDP" {
					t.Fatalf("paired TLS failed: %v / %v", err, serverErr)
				}
			} else if err == nil && serverErr == nil {
				t.Fatal("relay substituted an authenticated peer")
			}
		})
	}
}

func TestUnauthenticatedFloodCannotStarveAuthenticatedRoutes(t *testing.T) {
	c := testConfig()
	other := testConfig().Routes[0]
	other.ID = "other"
	c.Routes = append(c.Routes, other)
	_, h := testService(t, c, func(s *Server) { s.now = timeFixture })

	saw401, saw429 := 0, 0
	for range 200 {
		resp := request(t, h, "/v1/ice", "invalid-token")
		resp.Body.Close()
		switch resp.StatusCode {
		case http.StatusUnauthorized:
			saw401++
		case http.StatusTooManyRequests:
			saw429++
		default:
			t.Fatalf("unexpected unauthenticated status: %d", resp.StatusCode)
		}
	}
	if saw401 == 0 || saw429 == 0 {
		t.Fatalf("expected unauthenticated requests to return 401 then 429, got 401=%d 429=%d", saw401, saw429)
	}
	// Authenticated principals must still have full request budget.
	resp := request(t, h, "/v1/ice", c.Routes[0].HostToken)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("unauthenticated flood starved valid principal: status=%d", resp.StatusCode)
	}
	// Exhausting one principal's request limit must not exhaust global capacity for other routes.
	for range RequestBurst + 50 {
		r := request(t, h, "/v1/tunnel", c.Routes[0].ClientToken)
		r.Body.Close()
	}
	resp2 := request(t, h, "/v1/ice", c.Routes[1].HostToken)
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("rate-limited principal starved another route: status=%d", resp2.StatusCode)
	}
}

func TestMatchedEndpointRejectsBinaryBeforeReadyTextSent(t *testing.T) {
	c := testConfig()
	var arrived sync.WaitGroup
	arrived.Add(2)
	release := make(chan struct{})
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	defer unblock()
	gated := make(chan bool, 1)
	s, h := testService(t, c, func(s *Server) {
		s.waitTimeout = 10 * time.Second
		s.beforeReadyWrite = func() {
			arrived.Done()
			<-release
		}
		s.afterReadyGate = func(accepted bool) {
			select {
			case gated <- accepted:
			default:
			}
		}
	})

	host := rawDial(t, h, c.Routes[0].HostToken)
	client := rawDial(t, h, c.Routes[0].ClientToken)
	arrived.Wait()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	early := []byte("pre-ready-prefix")
	if err := host.Write(ctx, websocket.MessageBinary, early); err != nil {
		t.Fatal(err)
	}
	select {
	case accepted := <-gated:
		if accepted {
			t.Fatal("matched socket accepted a binary frame before micdrop-tls-v1 ready")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("server did not apply the Ready gate to the binary frame")
	}
	unblock()

	// The contract closes a socket that sends binary before Ready, and a
	// protocol violation closes both matched sockets. The peer may still
	// observe Ready if that text was already in flight, but it must not
	// receive the pre-ready prefix as inner TLS bytes.
	closed(t, host)
	for {
		typ, got, err := client.Read(ctx)
		if err != nil {
			if errors.Is(err, context.DeadlineExceeded) {
				t.Fatal("peer socket did not close after pre-ready binary")
			}
			break
		}
		if typ == websocket.MessageBinary {
			t.Fatalf("peer received pre-ready binary as inner TLS: %q", got)
		}
		if typ != websocket.MessageText || string(got) != Ready {
			t.Fatalf("unexpected peer frame: typ=%v data=%q", typ, got)
		}
	}
	awaitEmpty(t, s)
}

func TestPreReadyBinaryFrameDetachesImmediatelyWithoutPoisoningQueue(t *testing.T) {
	c := testConfig()
	s, h := testService(t, c, func(s *Server) { s.waitTimeout = 10 * time.Second })

	badHost := rawDial(t, h, c.Routes[0].HostToken)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := badHost.Write(ctx, websocket.MessageBinary, []byte("early-frame")); err != nil {
		t.Fatal(err)
	}
	// Must close and release capacity immediately rather than stalling for waitTimeout.
	closed(t, badHost)
	awaitEmpty(t, s)

	// A legitimate pair connecting immediately afterward must receive clean frames.
	host := rawDial(t, h, c.Routes[0].HostToken)
	client := rawDial(t, h, c.Routes[0].ClientToken)
	ready(t, host)
	ready(t, client)
	payload := []byte("clean-tls-record")
	if err := host.Write(ctx, websocket.MessageBinary, payload); err != nil {
		t.Fatal(err)
	}
	typ, got, err := client.Read(ctx)
	if err != nil || typ != websocket.MessageBinary || !bytes.Equal(got, payload) {
		t.Fatalf("expected clean payload, got typ=%v data=%q err=%v", typ, got, err)
	}
	client.CloseNow()
	closed(t, host)
	awaitEmpty(t, s)
}

func TestRejectedResponsesCloseKeepAliveConnections(t *testing.T) {
	c := testConfig()
	s, h := testService(t, c, func(s *Server) { s.now = timeFixture })

	// Plaintext (426) via direct handler check.
	w := httptest.NewRecorder()
	s.ServeHTTP(w, httptest.NewRequest("GET", "/v1/ice", nil))
	if w.Code != http.StatusUpgradeRequired || w.Header().Get("Connection") != "close" {
		t.Fatalf("426 response: code=%d connection=%q", w.Code, w.Header().Get("Connection"))
	}

	// Unauthenticated (401), malformed query (400), missing subprotocol (400).
	for _, tc := range []struct {
		path, token string
		code        int
	}{
		{"/v1/ice", "invalid-token", http.StatusUnauthorized},
		{"/v1/ice?extra=1", c.Routes[0].HostToken, http.StatusBadRequest},
		{"/v1/tunnel", c.Routes[0].HostToken, http.StatusBadRequest},
	} {
		resp := request(t, h, tc.path, tc.token)
		resp.Body.Close()
		if resp.StatusCode != tc.code || !resp.Close {
			t.Fatalf("%s (%d): status=%d close=%v", tc.path, tc.code, resp.StatusCode, resp.Close)
		}
	}

	// Closed server (503).
	s.Close()
	resp := request(t, h, "/v1/ice", c.Routes[0].HostToken)
	resp.Body.Close()
	if resp.StatusCode != http.StatusServiceUnavailable || !resp.Close {
		t.Fatalf("503 response: status=%d close=%v", resp.StatusCode, resp.Close)
	}
}

func TestICERateLimitClosesKeepAliveConnection(t *testing.T) {
	c := testConfig()
	_, h := testService(t, c, func(s *Server) { s.now = timeFixture })
	for range ICEBurst {
		resp := request(t, h, "/v1/ice", c.Routes[0].ClientToken)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("expected 200 before ICE burst limit, got %d", resp.StatusCode)
		}
	}
	resp := request(t, h, "/v1/ice", c.Routes[0].ClientToken)
	resp.Body.Close()
	if resp.StatusCode != http.StatusTooManyRequests || !resp.Close {
		t.Fatalf("429 /v1/ice response: status=%d close=%v", resp.StatusCode, resp.Close)
	}
}

func TestTunnelConnFirstCloseReturnsNilAndSecondReturnsErrClosed(t *testing.T) {
	c := testConfig()
	s, h := testService(t, c, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	type dialResult struct {
		conn net.Conn
		err  error
	}
	hostCh := make(chan dialResult, 1)
	go func() {
		conn, err := Dial(ctx, h.URL, c.Routes[0].HostToken, h.Client())
		hostCh <- dialResult{conn: conn, err: err}
	}()
	client, err := Dial(ctx, h.URL, c.Routes[0].ClientToken, h.Client())
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	hostRes := <-hostCh
	if hostRes.err != nil {
		t.Fatal(hostRes.err)
	}
	if err := hostRes.conn.Close(); err != nil {
		t.Fatalf("clean first Close() returned unexpected error: %v", err)
	}
	if err := hostRes.conn.Close(); !errors.Is(err, net.ErrClosed) {
		t.Fatalf("second Close() expected net.ErrClosed, got: %v", err)
	}
	_ = client.Close()
	awaitEmpty(t, s)
}

func TestWaitingQueueReleasesEndpointReferences(t *testing.T) {
	c := testConfig()
	s, h := testService(t, c, func(s *Server) { s.waitTimeout = 10 * time.Second })

	// 1. Match path releases waiting slice backing array when drained.
	host := rawDial(t, h, c.Routes[0].HostToken)
	client := rawDial(t, h, c.Routes[0].ClientToken)
	ready(t, host)
	ready(t, client)
	host.CloseNow()
	closed(t, client)
	awaitEmpty(t, s)

	s.mu.Lock()
	for _, p := range s.principals {
		if p.route.waiting[0] != nil || p.route.waiting[1] != nil {
			s.mu.Unlock()
			t.Fatalf("matched waiting slices retained backing array: %#v", p.route.waiting)
		}
	}
	s.mu.Unlock()

	// 2. Detach path clears vacated tail pointers and releases slice when empty.
	waiter1 := rawDial(t, h, c.Routes[0].HostToken)
	waiter2 := rawDial(t, h, c.Routes[0].HostToken)
	waiter1.CloseNow()
	waiter2.CloseNow()
	awaitEmpty(t, s)

	s.mu.Lock()
	for _, p := range s.principals {
		if p.route.waiting[0] != nil || p.route.waiting[1] != nil {
			s.mu.Unlock()
			t.Fatalf("detached waiting slices retained backing array: %#v", p.route.waiting)
		}
	}
	s.mu.Unlock()
}

func TestPreMatchWaitDoesNotConsumeActiveIdleTimeout(t *testing.T) {
	c := testConfig()
	s, h := testService(t, c, func(s *Server) {
		s.waitTimeout = 250 * time.Millisecond
		s.idleTimeout = 300 * time.Millisecond
	})
	host := rawDial(t, h, c.Routes[0].HostToken)
	// Wait most of waitTimeout before a peer arrives (same 5:6 ratio as 25s:30s).
	time.Sleep(200 * time.Millisecond)
	client := rawDial(t, h, c.Routes[0].ClientToken)
	ready(t, host)
	ready(t, client)

	// Half of idleTimeout after Ready (total wall time ~350ms > 300ms): tunnel must still be alive.
	time.Sleep(150 * time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := host.Write(ctx, websocket.MessageBinary, []byte("hello")); err != nil {
		t.Fatalf("matched tunnel closed early after pre-match wait: %v", err)
	}
	typ, b, err := client.Read(ctx)
	if err != nil || typ != websocket.MessageBinary || string(b) != "hello" {
		t.Fatalf("matched peer did not receive frame: typ=%v body=%q err=%v", typ, string(b), err)
	}

	// Post-match idle exceeding idleTimeout still closes both sockets.
	closed(t, host)
	closed(t, client)
	awaitEmpty(t, s)
}

func TestConfigRejectsUppercaseICESchemes(t *testing.T) {
	for _, raw := range []string{
		"STUN:relay.example.test:3478",
		"Stun:relay.example.test:3478",
	} {
		c := testConfig()
		c.STUNURLs = []string{raw}
		if err := c.Validate(); err == nil {
			t.Fatalf("config accepted non-lowercase STUN scheme %q", raw)
		}
	}
	for _, raw := range []string{
		"TURN:relay.example.test:3478?transport=udp",
		"TURNS:relay.example.test:5349?transport=tcp",
		"Turn:relay.example.test:3478?transport=udp",
	} {
		c := testConfig()
		c.TURN = &TURNConfig{URLs: []string{raw}, SharedSecret: NewToken()}
		if err := c.Validate(); err == nil {
			t.Fatalf("config accepted non-lowercase TURN scheme %q", raw)
		}
	}
}
