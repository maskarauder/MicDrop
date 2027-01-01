package session

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/maskarauder/MicDrop/internal/diagnostics"
	"github.com/maskarauder/MicDrop/internal/rtc"
)

// MaxConcurrentSessions caps simultaneous paired v3 streams on one host.
// Legacy v2 listeners (without mTLS client identity) remain single-session.
const MaxConcurrentSessions = 4

// HostAudioState stores independent, server-side mute/deafen flags for one
// paired phone. Muted blocks that phone's microphone from entering the host's
// virtual cable; Deafened sends silence instead of desktop audio to that phone.
type HostAudioState struct {
	Muted    bool
	Deafened bool
}

// HostAudioResult describes the authoritative state after a host audio update.
// Active reports whether the update targeted a live session; Applied reflects
// the state enforced on that session (or the saved offline preference when
// Active is false). Stale is true if a newer generation already superseded it.
type HostAudioResult struct {
	Applied HostAudioState
	Active  bool
	Stale   bool
}

// SessionStatus pairs one active session's identity with its latest rtc.Status.
type SessionStatus struct {
	Client  string
	Session uint64
	Status  rtc.Status
}

// Resources belong to one accepted offer, even when native setup fails. The
// factory opens its log before its peer. End runs after both have been closed.
// A bridge failure supplies the status captured before native release when available.
type Resources struct {
	ID         uint64 // Local presentation generation; never a session credential.
	Peer       rtc.Peer
	Log        *diagnostics.Log
	End        func(reason string, logError error, finalStatus *rtc.Status)
	LogWarning func() // At most once per session, including failures detected during Close.
}

// OfferOptions are authenticated before resources are allocated. The SDK's
// gathering policy must be selected at creation, before any local description.
type OfferOptions struct {
	ContinuousICE bool
	ClientKey     string // Authenticated paired identity, never supplied by the JSON body.
	Resuming      bool   // Presentation hint only; grants no media or microphone permission.
	ResumeReason  string // "", manual, automatic or focus_regain; set only while Resuming.
}
type Factory func(time.Time, OfferOptions) (Resources, error)

// ErrHostStopping signals that shutdown interrupted the factory. A reason
// already recorded by Close takes precedence. Other setup errors remain failures.
var ErrHostStopping = errors.New("host is stopping")

type managedSession struct {
	client     string  // v3: SPKI identity that owns every request for this stream.
	attempt    string  // optional client nonce, scoped to this connection attempt
	cancelled  bool    // protected by Host.mu, including while the factory runs
	revoked    bool    // protected by Host.mu, including while the factory runs
	server     *Server // published under Host.mu after factory completion
	resources  Resources
	warn       sync.Once
	finish     sync.Once
	checking   atomic.Bool
	delivering atomic.Bool
	done       chan struct{}
}

// Host accepts concurrent paired v3 streams (one per phone, up to
// MaxConcurrentSessions) or sequential legacy v2 streams. Each active stream
// has its own Server, report sequence, peer, log and fresh random session token.
type Host struct {
	authority         PairedAuthority
	mu                sync.Mutex
	active            map[string]*managedSession
	hostAudio         map[string]HostAudioState
	hostAudioGen      map[string]uint64
	nextHostAudioGen  uint64
	clientLimits      map[string]*requestLimits
	closed            string
	invitation        string
	expires           time.Time
	factory           Factory
	microphoneFactory Factory
	duplexFactory     Factory
	limits            *requestLimits
	unauthLimits      *requestLimits
	now               func() time.Time
	cancelledOffers   map[offerAttempt]time.Time
	checks            sync.WaitGroup
}

type PairedAuthority interface {
	Client(*http.Request) (string, bool)
	Allowed(string) bool
	Enrollment(http.ResponseWriter, *http.Request)
}

func NewPairedHost(authority PairedAuthority, factory Factory) (*Host, error) {
	secret, err := Secret() // Internal adapter credential; never sent to a client.
	if err != nil {
		return nil, err
	}
	h := NewHost(secret, time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC), factory)
	h.authority = authority
	return h, nil
}

func NewHost(invitation string, expires time.Time, factory Factory) *Host {
	return &Host{
		active:       make(map[string]*managedSession),
		hostAudio:    make(map[string]HostAudioState),
		hostAudioGen: make(map[string]uint64),
		clientLimits: make(map[string]*requestLimits),
		invitation:   invitation,
		expires:      expires,
		factory:      factory,
		limits:       newRequestLimits(),
		unauthLimits: newRequestLimits(),
		now:          time.Now,
	}
}

func (h *Host) limitsFor(client string) *requestLimits {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.clientLimits == nil {
		h.clientLimits = make(map[string]*requestLimits)
	}
	if l, ok := h.clientLimits[client]; ok {
		return l
	}
	if h.authority != nil && !h.authority.Allowed(client) {
		return h.unauthLimits
	}
	l := newRequestLimits()
	h.clientLimits[client] = l
	return l
}

// Configure before serving. Return streaming is available only to paired v3
// clients that explicitly request this direction on a fresh offer.
func (h *Host) EnableMicrophoneReturn(factory Factory) { h.microphoneFactory = factory }

func (h *Host) EnableDuplex(factory Factory) { h.duplexFactory = factory }

func (h *Host) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !checkRequest(w, r) {
		return
	}
	now := h.now()
	client := ""
	limits := h.limits
	if h.authority != nil {
		if r.URL.Path == "/pair" {
			if !h.unauthLimits.acquire(w, now) {
				return
			}
			defer h.unauthLimits.leave()
			h.authority.Enrollment(w, r)
			return
		}
		var allowed bool
		client, allowed = h.authority.Client(r)
		if !allowed {
			if !h.unauthLimits.acquire(w, now) {
				return
			}
			defer h.unauthLimits.leave()
			http.Error(w, "Device is not paired or was revoked", 403)
			return
		}
		limits = h.limitsFor(client)
	}
	if !limits.acquire(w, now) {
		return
	}
	defer limits.leave()
	if !now.Before(h.expires) {
		http.Error(w, "Connection link expired", 410)
		return
	}
	if r.URL.Path == "/offer" && r.Method == http.MethodPost {
		h.offer(w, r, client)
		return
	}
	if r.URL.Path == "/cancel-offer" && r.Method == http.MethodPost {
		h.cancelOffer(w, r, client)
		return
	}
	h.mu.Lock()
	closed := h.closed != ""
	current := h.active[client]
	var s *Server
	if current != nil && !current.revoked {
		s = current.server
	}
	var others []*Server
	if !closed && s == nil && h.authority != nil {
		if auth := r.Header.Get("Authorization"); len(auth) == 50 {
			for _, candidate := range h.active {
				if candidate != nil && candidate.client != client && candidate.server != nil {
					others = append(others, candidate.server)
				}
			}
		}
	}
	h.mu.Unlock()
	if closed {
		http.Error(w, "No active session", 410)
		return
	}
	if s == nil {
		if len(others) > 0 {
			auth := r.Header.Get("Authorization")
			for _, candidate := range others {
				if candidate.hasSession(auth) {
					http.Error(w, "Session belongs to another device", 403)
					return
				}
			}
		}
		http.Error(w, "No active session", 410)
		return
	}
	reply := s.prepareReply(w, r)
	if reply.endReason != "" {
		h.finish(current, reply.endReason)
	}
	reply.send()
}

func (h *Host) offer(w http.ResponseWriter, r *http.Request, client string) {
	version := 2
	if h.authority != nil {
		version = 3
	}
	if (version == 2 && !equalToken(r.Header.Get("Authorization"), h.invitation)) ||
		(version == 3 && r.Header.Get("Authorization") != "") {
		http.Error(w, "Connection link rejected", 401)
		return
	}
	var request offerRequest
	if !readJSONLimit(w, r, &request, 1024) || !request.valid(version) {
		http.Error(w, "Invalid protocol version", 400)
		return
	}
	if _, valid := readConnectionTimeouts(r, version); !valid {
		http.Error(w, "Invalid connection timeouts", 400)
		return
	}
	if _, valid := readPhoneControl(r, version); !valid {
		http.Error(w, "Invalid phone control capability", 400)
		return
	}
	attempt, ok := readOfferAttempt(r, false)
	if !ok {
		http.Error(w, "Invalid connection attempt", 400)
		return
	}
	resume, reason, ok := readSessionResume(r, version)
	if !ok {
		http.Error(w, "Invalid session resume hint", 400)
		return
	}
	factory := h.factory
	if request.Duplex == 1 {
		if h.duplexFactory == nil {
			http.Error(w, "Windows duplex is not configured", 409)
			return
		}
		factory = h.duplexFactory
	} else if request.MicrophoneReturn == 1 {
		if h.microphoneFactory == nil {
			http.Error(w, "Windows microphone return is not configured", 409)
			return
		}
		factory = h.microphoneFactory
	}
	h.mu.Lock()
	if h.closed != "" {
		h.mu.Unlock()
		http.Error(w, "Host stopped", 410)
		return
	}
	h.pruneCancelledOffers()
	if _, cancelled := h.cancelledOffers[offerAttempt{client, attempt}]; cancelled && attempt != "" {
		h.mu.Unlock()
		http.Error(w, "Connection attempt cancelled", 410)
		return
	}
	maxSessions := 1
	if h.authority != nil {
		maxSessions = MaxConcurrentSessions
	}
	if _, exists := h.active[client]; exists || len(h.active) >= maxSessions {
		h.mu.Unlock()
		http.Error(w, "A session is active or finishing; retry after it stops", 423)
		return
	}
	current := &managedSession{client: client, attempt: attempt, done: make(chan struct{})}
	h.active[client] = current // reserve before disk/native work, without holding the host mutex
	h.mu.Unlock()
	resources, err := factory(h.now(), OfferOptions{ContinuousICE: version == 3 && r.Header.Get("X-MicDrop-Trickle-ICE") == "1" && r.Header.Get(rtc.ContinuousHeader) == "1", ClientKey: client, Resuming: resume, ResumeReason: reason})
	h.mu.Lock()
	current.resources = resources
	closed := h.closed
	revoked := current.revoked
	cancelled := current.cancelled
	expired := !h.now().Before(h.expires)
	audio := h.hostAudio[client]
	if err == nil && resources.Peer != nil {
		current.server = New(resources.Peer, h.invitation, h.now(), WithDiagnostics(resources.Log))
		current.server.version = version
		current.server.expires = h.expires
		current.server.now = h.now
		current.server.microphone = request.MicrophoneReturn == 1
		current.server.duplex = request.Duplex == 1
		current.server.hostMuted = audio.Muted
		current.server.hostDeafened = audio.Deafened
		current.server.hostAudioGen = h.hostAudioGen[client]
		switch {
		case closed != "":
			current.server.stop(closed)
		case revoked:
			current.server.stop("device_revoked")
		case cancelled:
			current.server.stop("offer_cancelled")
		case expired:
			current.server.stop("invitation_expired")
		}
	}
	s := current.server
	h.mu.Unlock()
	if closed != "" {
		h.finish(current, closed)
		http.Error(w, "Host stopped", 410)
		return
	}
	if revoked {
		h.finish(current, "device_revoked")
		http.Error(w, "Device authorization ended", 403)
		return
	}
	if cancelled {
		h.finish(current, "offer_cancelled")
		http.Error(w, "Connection attempt cancelled", 410)
		return
	}
	if expired {
		h.finish(current, "invitation_expired")
		http.Error(w, "Connection link expired", 410)
		return
	}
	if errors.Is(err, ErrHostStopping) {
		h.finish(current, "host_stopped")
		http.Error(w, "Host stopped", 410)
		return
	}
	if s == nil {
		h.finish(current, "session_initialization_failed")
		http.Error(w, "Session unavailable", 500)
		return
	}
	if h.authority != nil && !h.authority.Allowed(client) {
		h.finish(current, "device_revoked")
		http.Error(w, "Device authorization ended", 403)
		return
	}
	// Apply persisted deafen before /offer and /answer so zero frames leak.
	if err := s.applyInitialDesktopMute(); err != nil {
		h.finish(current, "session_initialization_failed")
		http.Error(w, "Session unavailable", 500)
		return
	}
	// The request was bounded, parsed and authenticated before allocating any
	// resources. Core session handling still enforces its own version/expiry.
	r = r.Clone(r.Context())
	r.Body = io.NopCloser(strings.NewReader(fmt.Sprintf(`{"version":%d,"microphone_return_version":%d,"duplex_version":%d}`, version, request.MicrophoneReturn, request.Duplex)))
	if version == 3 {
		r.Header.Set("Authorization", "Bearer "+h.invitation)
	}
	reply := s.prepareReply(w, r)
	if reply.endReason != "" {
		h.finish(current, reply.endReason)
	} else if !reply.claimed {
		reason := "offer_failed"
		if !h.now().Before(h.expires) {
			reason = "invitation_expired"
		}
		h.finish(current, reason)
	}
	reply.send()
}

func (s *managedSession) warnIncompleteLog(closeErr error) {
	if warn := s.resources.LogWarning; warn != nil && (closeErr != nil || s.resources.Log.Incomplete()) {
		s.warn.Do(warn)
	}
}

// Cleanup is separate from the HTTP handler so disk finalization cannot delay
// Stop's acknowledgment. Busy remains true until native release and log close.
func (h *Host) finish(current *managedSession, reason string) {
	current.finish.Do(func() {
		// An upload can finish before the cleanup goroutine gets the lock.
		// Mark teardown without waiting for a native operation to return.
		if current.server != nil {
			current.server.retiring.Store(true)
		}
		go func() {
			if current.server != nil {
				reason = current.server.end(reason)
			}
			var finalStatus *rtc.Status
			if current.resources.Peer != nil {
				// A control/status request can end an audio path before the watchdog's
				// first tick. Preserve the native failure before releasing the peer.
				if reason == "microphone_bridge_failed" || reason == "audio_session_lost" || reason == "offer_failed" {
					if status, err := current.resources.Peer.Status(); err == nil {
						finalStatus = &status
						current.resources.Log.Host(status)
					}
				}
				current.resources.Peer.Close()
			}
			err := current.resources.Log.Close(reason)
			// A session can end before the next check or lose data while draining.
			current.warnIncompleteLog(err)
			if current.resources.End != nil {
				current.resources.End(reason, err, finalStatus)
			}
			h.mu.Lock()
			if h.active[current.client] == current {
				delete(h.active, current.client)
			}
			close(current.done)
			h.mu.Unlock()
		}()
	})
}

// SetHostAudioMute stores independent server-side mute/deafen state for client
// (applied to future connections too) and immediately enforces it on any active
// session belonging to client. It never overrides phone-side mic consent.
func (h *Host) SetHostAudioMute(client string, muted, deafened bool) error {
	_, err := h.ApplyHostAudioMute(client, muted, deafened)
	return err
}

// ApplyHostAudioMute stores independent server-side mute/deafen state for
// client, enforces it on any active session belonging to client, and returns
// the authoritative applied state (never merely the optimistically saved
// preference when an active session fails to apply one or both flags).
func (h *Host) ApplyHostAudioMute(client string, muted, deafened bool) (HostAudioResult, error) {
	return h.UpdateHostAudio(client, &muted, &deafened)
}

// UpdateHostAudio applies only the supplied controls. The desktop worker
// runs commands in order for each phone. Resolve the other control here,
// after any previous failure has rolled back that phone's preference.
func (h *Host) UpdateHostAudio(client string, muted, deafened *bool) (HostAudioResult, error) {
	if client == "" {
		return HostAudioResult{}, nil
	}
	h.mu.Lock()
	if h.closed != "" {
		applied := h.hostAudio[client]
		h.mu.Unlock()
		return HostAudioResult{Applied: applied}, errors.New("host is stopped")
	}
	if h.authority != nil && !h.authority.Allowed(client) {
		applied := h.hostAudio[client]
		h.mu.Unlock()
		return HostAudioResult{Applied: applied}, errors.New("that phone is no longer approved")
	}
	if h.hostAudio == nil {
		h.hostAudio = make(map[string]HostAudioState)
	}
	if h.hostAudioGen == nil {
		h.hostAudioGen = make(map[string]uint64)
	}
	desired := h.hostAudio[client]
	if muted != nil {
		desired.Muted = *muted
	}
	if deafened != nil {
		desired.Deafened = *deafened
	}
	if !desired.Muted && !desired.Deafened {
		delete(h.hostAudio, client)
	} else {
		h.hostAudio[client] = desired
	}
	h.nextHostAudioGen++
	gen := h.nextHostAudioGen
	h.hostAudioGen[client] = gen
	current := h.active[client]
	var s *Server
	if current != nil && !current.revoked && !current.cancelled {
		s = current.server
	}
	h.mu.Unlock()
	if s == nil {
		return HostAudioResult{Applied: desired, Active: false}, nil
	}
	applied, stopped, stale, err := s.applyHostAudioMute(gen, desired.Muted, desired.Deafened)
	if stale {
		h.mu.Lock()
		revokedOrClosed := h.closed != "" || current.revoked || current.cancelled || h.active[client] != current || (h.authority != nil && !h.authority.Allowed(client))
		currentAudio := h.hostAudio[client]
		h.mu.Unlock()
		if revokedOrClosed {
			return HostAudioResult{Applied: currentAudio, Active: false, Stale: true}, nil
		}
		return HostAudioResult{Applied: applied, Active: !stopped, Stale: true}, nil
	}
	if stopped {
		// A desktop control can be the first observer of expiry.
		h.finish(current, s.EndReason())
		h.mu.Lock()
		superseded := h.closed != "" || current.revoked || h.hostAudioGen[client] != gen || (h.authority != nil && !h.authority.Allowed(client))
		currentAudio := h.hostAudio[client]
		h.mu.Unlock()
		if superseded {
			return HostAudioResult{Applied: currentAudio, Active: false, Stale: true}, nil
		}
		return HostAudioResult{Applied: desired, Active: false}, nil
	}
	if err != nil {
		h.mu.Lock()
		superseded := h.closed != "" || current.revoked || h.hostAudioGen[client] != gen || (h.authority != nil && !h.authority.Allowed(client))
		currentAudio := h.hostAudio[client]
		if !superseded {
			if !applied.Muted && !applied.Deafened {
				delete(h.hostAudio, client)
			} else {
				h.hostAudio[client] = applied
			}
		}
		h.mu.Unlock()
		if reason := s.EndReason(); reason != "" {
			h.finish(current, reason)
		}
		if superseded {
			return HostAudioResult{Applied: currentAudio, Active: false, Stale: true}, nil
		}
		return HostAudioResult{Applied: applied, Active: true}, err
	}
	h.mu.Lock()
	superseded := h.closed != "" || current.revoked || h.hostAudioGen[client] != gen || (h.authority != nil && !h.authority.Allowed(client))
	currentAudio := h.hostAudio[client]
	h.mu.Unlock()
	if superseded {
		return HostAudioResult{Applied: currentAudio, Active: false, Stale: true}, nil
	}
	return HostAudioResult{Applied: applied, Active: true}, nil
}

// HostAudioMute returns the stored server-side mute/deafen state for client.
func (h *Host) HostAudioMute(client string) HostAudioState {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.hostAudio[client]
}

func (h *Host) snapshotReadyLocked() []*managedSession {
	if len(h.active) == 0 {
		return nil
	}
	list := make([]*managedSession, 0, len(h.active))
	for _, current := range h.active {
		if current != nil && current.server != nil && !current.revoked {
			list = append(list, current)
		}
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].client != list[j].client {
			return list[i].client < list[j].client
		}
		return list[i].resources.ID < list[j].resources.ID
	})
	return list
}

// Check runs on the host watchdog and returns the first active session's status
// for single-session callers. Use CheckAll to inspect every active session.
func (h *Host) Check() (*rtc.Status, error) {
	statuses, err := h.CheckAll()
	if err != nil {
		return nil, err
	}
	if len(statuses) == 0 {
		return nil, nil
	}
	status := statuses[0].Status
	return &status, nil
}

func (h *Host) checkOne(cur *managedSession) (*SessionStatus, error) {
	if h.authority != nil && !h.authority.Allowed(cur.client) {
		h.finish(cur, "device_revoked")
		return nil, nil
	}
	status, err := cur.server.Check()
	if status != nil {
		cur.resources.Log.Host(*status)
	}
	if err != nil {
		h.finish(cur, cur.server.EndReason())
	} else {
		cur.warnIncompleteLog(nil)
	}
	if status == nil {
		return nil, err
	}
	return &SessionStatus{Client: cur.client, Session: cur.resources.ID, Status: *status}, err
}

// StartChecks runs at most one watchdog check and one status callback per
// session at a time. While a callback is busy, later checks still enforce
// deadlines but skip delivery for that phone. Close waits for both to exit.
func (h *Host) StartChecks(includePhone bool, onResult func(SessionStatus, *PhoneStatus)) error {
	if !h.now().Before(h.expires) {
		h.Close("connection_link_expired")
		return errors.New("connection link expired; restart the host for a new link")
	}
	h.mu.Lock()
	if h.closed != "" {
		h.mu.Unlock()
		return nil
	}
	sessions := h.snapshotReadyLocked()
	var toCheck []*managedSession
	for _, current := range sessions {
		if current.checking.CompareAndSwap(false, true) {
			toCheck = append(toCheck, current)
		}
	}
	if len(toCheck) == 0 {
		h.mu.Unlock()
		return nil
	}
	h.checks.Add(len(toCheck))
	h.mu.Unlock()
	for _, current := range toCheck {
		go func(cur *managedSession) {
			defer h.checks.Done()
			entry, err := h.checkOne(cur)
			// A terminal snapshot can still report ICE connected. Keep it for
			// diagnostics and CheckAll, but never send it as a live update.
			live := err == nil && entry != nil
			var phone *PhoneStatus
			if live && includePhone {
				phone = h.phoneStatusFor(cur)
			}
			// Reserve delivery before allowing another check. A slow consumer
			// must not accumulate goroutines or receive samples out of order.
			deliver := live && onResult != nil && cur.delivering.CompareAndSwap(false, true)
			cur.checking.Store(false)
			if deliver {
				defer cur.delivering.Store(false)
				onResult(*entry, phone)
			}
		}(current)
	}
	return nil
}

// CheckAll runs on the host watchdog across every ready session not already
// being checked. Failure releases only the failing session; only credential
// expiry ends the listener.
func (h *Host) CheckAll() ([]SessionStatus, error) {
	if !h.now().Before(h.expires) {
		h.Close("connection_link_expired")
		return nil, errors.New("connection link expired; restart the host for a new link")
	}
	h.mu.Lock()
	if h.closed != "" {
		h.mu.Unlock()
		return nil, nil
	}
	sessions := h.snapshotReadyLocked()
	var toCheck []*managedSession
	for _, current := range sessions {
		if current.checking.CompareAndSwap(false, true) {
			toCheck = append(toCheck, current)
		}
	}
	if len(toCheck) == 0 {
		h.mu.Unlock()
		return nil, nil
	}
	h.checks.Add(1)
	h.mu.Unlock()
	defer h.checks.Done()
	slots := make([]*SessionStatus, len(toCheck))
	var wg sync.WaitGroup
	for i, current := range toCheck {
		wg.Add(1)
		go func(idx int, cur *managedSession) {
			defer wg.Done()
			defer cur.checking.Store(false)
			entry, _ := h.checkOne(cur)
			slots[idx] = entry
		}(i, current)
	}
	wg.Wait()
	results := make([]SessionStatus, 0, len(slots))
	for _, entry := range slots {
		if entry != nil {
			results = append(results, *entry)
		}
	}
	return results, nil
}

// Revocation also interrupts an active stream and clears stored host audio state
// and per-client request budgets. A factory still in progress rechecks
// authorization before returning an offer; CheckAll is a second guard.
func (h *Host) Revoke(client string) {
	h.mu.Lock()
	delete(h.clientLimits, client)
	delete(h.hostAudio, client)
	delete(h.hostAudioGen, client)
	for key := range h.cancelledOffers {
		if key.client == client {
			delete(h.cancelledOffers, key)
		}
	}
	current := h.active[client]
	if current != nil {
		current.revoked = true
	}
	ready := current != nil && current.server != nil
	h.mu.Unlock()
	if ready {
		h.finish(current, "device_revoked")
	}
}

// Closing reports whether Close has begun, including while it is waiting
// for a factory to finish. A factory may use it between blocking setup steps.
func (h *Host) Closing() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.closed != ""
}

func (h *Host) Close(reason string) {
	h.mu.Lock()
	if h.closed == "" {
		h.closed = reason
	}
	closedReason := h.closed
	pending := make([]*managedSession, 0, len(h.active))
	var ready []*managedSession
	for _, current := range h.active {
		if current == nil {
			continue
		}
		pending = append(pending, current)
		if current.server != nil {
			ready = append(ready, current)
		}
	}
	h.mu.Unlock()
	for _, current := range ready {
		h.finish(current, closedReason)
	}
	// An in-progress factory observes closed and performs cleanup itself.
	for _, current := range pending {
		<-current.done
	}
	h.checks.Wait()
}
