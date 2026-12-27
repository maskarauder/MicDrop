package rendezvous

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
)

const (
	Subprotocol           = "micdrop-tls-v1"
	Ready                 = "micdrop-tls-v1 ready"
	MaxFrameBytes         = 64 * 1024
	MaxBytesPerDirection  = 64 * 1024 * 1024
	MaxConnectionsPerRole = 8
	RequestBurst          = 24
	RequestRatePerSecond  = 12
	ICEBurst              = 8
	ICERatePerSecond      = 4.0 / 30
)

type bucket struct {
	available, capacity, perSecond float64
	last                           time.Time
}

func newBucket(capacity, rate float64) bucket {
	return bucket{available: capacity, capacity: capacity, perSecond: rate}
}
func (b *bucket) allow(now time.Time, amount float64) bool {
	if !b.last.IsZero() && now.After(b.last) {
		b.available = min(b.capacity, b.available+now.Sub(b.last).Seconds()*b.perSecond)
	}
	b.last = now
	if b.available < amount {
		return false
	}
	b.available -= amount
	return true
}

type principal struct {
	route         *routeState
	role          int
	requests, ice bucket
}
type routeState struct {
	count   [2]int
	waiting [2][]*endpoint
}
type endpoint struct {
	conn            *websocket.Conn
	ctx             context.Context
	cancel          context.CancelFunc
	firstReadCtx    context.Context
	firstReadCancel context.CancelFunc
	ready           chan struct{}
	readySent       atomic.Bool
	data            chan relayMessage
	readDone        chan struct{}
	peer            *endpoint // guarded by Server.mu until ready is closed
	principal       *principal
}

type relayMessage struct {
	bytes     []byte
	forwarded chan struct{}
}

type Server struct {
	mu                                               sync.Mutex
	config                                           Config
	principals                                       map[[32]byte]*principal
	global, unauth                                   bucket
	ctx                                              context.Context
	cancel                                           context.CancelFunc
	closed                                           bool
	workers                                          sync.WaitGroup
	now                                              func() time.Time
	waitTimeout, idleTimeout, writeTimeout, lifetime time.Duration
	// beforeReadyWrite, if set, runs after a match and before this socket is told Ready.
	beforeReadyWrite func()
	// afterReadyGate, if set, runs after a binary frame is accepted or rejected
	// against the Ready gate (and after cancellation on rejection).
	afterReadyGate func(accepted bool)
}

func New(config Config) (*Server, error) {
	if err := config.Validate(); err != nil {
		return nil, err
	}
	config.Routes = append([]Route(nil), config.Routes...)
	config.STUNURLs = append([]string(nil), config.STUNURLs...)
	if config.TURN != nil {
		t := *config.TURN
		t.URLs = append([]string(nil), t.URLs...)
		config.TURN = &t
	}
	ctx, cancel := context.WithCancel(context.Background())
	routes := max(1, len(config.Routes))
	s := &Server{config: config, principals: map[[32]byte]*principal{},
		global: newBucket(float64(120*routes), float64(60*routes)),
		unauth: newBucket(float64(60*routes), float64(30*routes)),
		ctx:    ctx, cancel: cancel, now: time.Now,
		waitTimeout: 25 * time.Second, idleTimeout: 30 * time.Second, writeTimeout: 5 * time.Second, lifetime: time.Hour}
	for _, r := range config.Routes {
		state := &routeState{}
		for role, token := range []string{r.HostToken, r.ClientToken} {
			s.principals[sha256.Sum256([]byte(token))] = &principal{route: state, role: role, requests: newBucket(RequestBurst, RequestRatePerSecond), ice: newBucket(ICEBurst, ICERatePerSecond)}
		}
	}
	return s, nil
}

// Close cancels and drains hijacked sockets, which http.Server.Shutdown does not.
func (s *Server) Close() {
	s.mu.Lock()
	s.closed = true
	s.cancel()
	s.mu.Unlock()
	s.workers.Wait()
}

func rejectHTTP(w http.ResponseWriter, message string, code int) {
	w.Header().Set("Connection", "close")
	http.Error(w, message, code)
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.TLS == nil || r.TLS.Version < tls.VersionTLS13 {
		rejectHTTP(w, "TLS 1.3 required", http.StatusUpgradeRequired)
		return
	}
	if r.Method != http.MethodGet || r.URL.RawQuery != "" || r.URL.ForceQuery || r.URL.RawPath != "" || (r.URL.Path != "/v1/tunnel" && r.URL.Path != "/v1/ice") {
		rejectHTTP(w, "Unsupported request", http.StatusBadRequest)
		return
	}
	if len(r.Header.Values("Origin")) != 0 || r.ContentLength != 0 || len(r.TransferEncoding) != 0 {
		rejectHTTP(w, "Unsupported request", http.StatusBadRequest)
		return
	}
	headers := r.Header.Values("Authorization")
	var tokenHash [32]byte
	hasToken := len(headers) == 1 && len(headers[0]) == 50 && strings.HasPrefix(headers[0], "Bearer ")
	if hasToken {
		tokenHash = sha256.Sum256([]byte(headers[0][7:]))
	}
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		rejectHTTP(w, "Unavailable", http.StatusServiceUnavailable)
		return
	}
	now := s.now()
	var p *principal
	if hasToken {
		p = s.principals[tokenHash]
	}
	if p == nil {
		allowed := s.unauth.allow(now, 1)
		s.mu.Unlock()
		if !allowed {
			rejectHTTP(w, "Try later", http.StatusTooManyRequests)
			return
		}
		rejectHTTP(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	if !p.requests.allow(now, 1) || !s.global.allow(now, 1) {
		s.mu.Unlock()
		rejectHTTP(w, "Try later", http.StatusTooManyRequests)
		return
	}
	// Register every accepted handler before Close may start waiting.
	s.workers.Add(1)
	s.mu.Unlock()
	defer s.workers.Done()
	if r.URL.Path == "/v1/ice" {
		s.ice(w, p)
		return
	}
	if r.Header.Get("Sec-WebSocket-Protocol") != Subprotocol {
		rejectHTTP(w, "Unsupported tunnel protocol", http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	if s.closed || p.route.count[p.role] >= MaxConnectionsPerRole {
		s.mu.Unlock()
		rejectHTTP(w, "Tunnel capacity unavailable", http.StatusServiceUnavailable)
		return
	}
	p.route.count[p.role]++
	s.mu.Unlock()
	defer func() { s.mu.Lock(); p.route.count[p.role]--; s.mu.Unlock() }()
	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{Subprotocol}, CompressionMode: websocket.CompressionDisabled})
	if err != nil {
		return
	}
	defer c.CloseNow()
	c.SetReadLimit(MaxFrameBytes)
	ctx, cancel := context.WithTimeout(s.ctx, s.lifetime)
	firstReadCtx, firstReadCancel := context.WithCancel(ctx)
	e := &endpoint{conn: c, ctx: ctx, cancel: cancel, firstReadCtx: firstReadCtx, firstReadCancel: firstReadCancel, ready: make(chan struct{}), data: make(chan relayMessage, 1), readDone: make(chan struct{}), principal: p}
	go s.read(e)
	defer func() { s.detach(e); c.CloseNow(); <-e.readDone }()
	s.match(e)
	wait := time.NewTimer(s.waitTimeout)
	defer wait.Stop()
	select {
	case <-e.ready:
	case <-ctx.Done():
		return
	case <-wait.C:
		// A peer can match this endpoint at the instant its wait expires, and
		// that peer is then told Ready. A matched endpoint must carry on.
		if s.expire(e) {
			return
		}
	}
	if s.beforeReadyWrite != nil {
		s.beforeReadyWrite()
	}
	if e.ctx.Err() != nil {
		return
	}
	// Open the binary gate before the Ready write so a peer that pipelines the
	// first TLS record after reading Ready cannot race a late flag. Binary that
	// arrives before this point is still rejected.
	e.readySent.Store(true)
	if !s.write(e, websocket.MessageText, []byte(Ready)) {
		return
	}
	// Pre-match waiting must not consume the active socket idle timeout.
	idle := time.AfterFunc(s.idleTimeout, e.firstReadCancel)
	defer idle.Stop()
	// Each handler writes only its own socket, so Ready always precedes TLS data.
	for {
		select {
		case <-ctx.Done():
			return
		case <-e.peer.ctx.Done():
			return
		case b := <-e.peer.data:
			written := s.write(e, websocket.MessageBinary, b.bytes)
			close(b.forwarded)
			if !written {
				return
			}
		}
	}
}

func (s *Server) match(e *endpoint) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e.ctx.Err() != nil {
		return
	}
	r := e.principal.route
	opposite := 1 - e.principal.role
	for len(r.waiting[opposite]) > 0 {
		peer := r.waiting[opposite][0]
		r.waiting[opposite][0] = nil
		r.waiting[opposite] = r.waiting[opposite][1:]
		if len(r.waiting[opposite]) == 0 {
			r.waiting[opposite] = nil
		}
		if peer.ctx.Err() != nil {
			continue
		}
		peer.peer = e
		e.peer = peer
		close(peer.ready)
		close(e.ready)
		return
	}
	if e.ctx.Err() == nil {
		r.waiting[e.principal.role] = append(r.waiting[e.principal.role], e)
	}
}

// expire withdraws e when its wait ends unmatched and reports whether it did.
// Cancelling under the lock keeps match from pairing an endpoint that is leaving.
func (s *Server) expire(e *endpoint) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e.peer != nil {
		return false
	}
	e.cancel()
	return true
}

func (s *Server) detach(e *endpoint) {
	e.cancel()
	s.mu.Lock()
	r, role := e.principal.route, e.principal.role
	for i, pending := range r.waiting[role] {
		if pending == e {
			last := len(r.waiting[role]) - 1
			copy(r.waiting[role][i:], r.waiting[role][i+1:])
			r.waiting[role][last] = nil
			r.waiting[role] = r.waiting[role][:last]
			if len(r.waiting[role]) == 0 {
				r.waiting[role] = nil
			}
			break
		}
	}
	peer := e.peer
	s.mu.Unlock()
	if peer != nil {
		peer.cancel()
	}
}

func (s *Server) read(e *endpoint) {
	defer close(e.readDone)
	defer e.cancel()
	bytes, frames := newBucket(256*1024, 64*1024), newBucket(128, 64)
	var total int64
	first := true
	for {
		var (
			typ websocket.MessageType
			b   []byte
			err error
		)
		if first {
			first = false
			typ, b, err = e.conn.Read(e.firstReadCtx)
			e.firstReadCancel()
		} else {
			ctx, cancel := context.WithTimeout(e.ctx, s.idleTimeout)
			typ, b, err = e.conn.Read(ctx)
			cancel()
		}
		if err != nil || typ != websocket.MessageBinary || len(b) == 0 {
			return
		}
		// Reject binary frames arriving before this socket is told Ready.
		// e.ready closes at match, which is earlier than the Ready text frame.
		// Accepting binary in that window would queue attacker-controlled bytes
		// as the first inner TLS records, and blocking on message.forwarded
		// would also prevent EOF detection while waiting.
		accepted := e.readySent.Load()
		if !accepted {
			e.cancel()
		}
		if s.afterReadyGate != nil {
			s.afterReadyGate(accepted)
		}
		if !accepted {
			return
		}
		total += int64(len(b))
		if total > MaxBytesPerDirection || !bytes.allow(s.now(), float64(len(b))) || !frames.allow(s.now(), 1) {
			return
		}
		message := relayMessage{bytes: b, forwarded: make(chan struct{})}
		select {
		case e.data <- message:
		case <-e.ctx.Done():
			return
		}
		// Finish forwarding before observing the sender's next frame/EOF. An
		// HTTP server may close immediately after its last TLS record; cancelling
		// the peer while that record is still queued can truncate a valid reply.
		select {
		case <-message.forwarded:
		case <-e.ctx.Done():
			return
		}
	}
}

func (s *Server) write(e *endpoint, typ websocket.MessageType, b []byte) bool {
	ctx, cancel := context.WithTimeout(e.ctx, s.writeTimeout)
	defer cancel()
	return e.conn.Write(ctx, typ, b) == nil
}
