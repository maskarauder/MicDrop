// Package session implements bounded LAN session control.
// TLS authenticates the host, invitation possession authenticates one receiver,
// and WebRTC owns DTLS-SRTP media transport. No audio goes through HTTP or Go.
package session

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/maskarauder/MicDrop/internal/diagnostics"
	"github.com/maskarauder/MicDrop/internal/phonecontrol"
	"github.com/maskarauder/MicDrop/internal/rtc"
)

const MaxBody = 96 * 1024 // Bounded JSON escaping overhead for <=64 KiB SDP.

type offerRequest struct {
	Version          int `json:"version"`
	MicrophoneReturn int `json:"microphone_return_version,omitempty"`
	Duplex           int `json:"duplex_version,omitempty"`
}

func (r offerRequest) valid(version int) bool {
	return r.Version == version && (r.MicrophoneReturn == 0 || (r.MicrophoneReturn == 1 && version == 3)) &&
		(r.Duplex == 0 || (r.Duplex == 1 && r.MicrophoneReturn == 1 && version == 3))
}

type Server struct {
	// Keep phone requests ordered while a /status upload releases mu.
	// Stop takes only mu so it can end the session during that upload.
	requests sync.Mutex

	mu                           sync.Mutex
	activeSession                atomic.Pointer[string]
	retiring                     atomic.Bool // Set once by Host.finish, independent of offer publication.
	peer                         rtc.Peer
	invitation, session          string
	expires, claimedAt, lastSeen time.Time
	claimed, answered, stopped   bool
	limits                       *requestLimits
	version                      int
	now                          func() time.Time
	recorder                     *diagnostics.Log
	lastReport                   uint64
	lastReportDigest             [32]byte
	lastReportHasPhone           bool
	lastReportPhoneDigest        [32]byte
	lastReportLog                string
	disconnectedAt               time.Time
	endReason                    string
	microphone                   bool
	duplex                       bool
	phoneMuted                   bool
	hostMuted                    bool
	hostDeafened                 bool
	hostAudioGen                 uint64
	appliedMicMuted              bool
	connectionDiagnostics        bool
	recovery                     iceRecovery
	timeouts                     connectionTimeouts
	trickle                      *rtc.ICEExchange
	continuous                   *rtc.ContinuousICE
	phoneControl                 bool
	phoneSettings                phonecontrol.State
	phoneReport                  *diagnostics.AndroidReport
	phoneReportAt                time.Time
}

type Option func(*Server)

func WithDiagnostics(recorder *diagnostics.Log) Option {
	return func(s *Server) { s.recorder = recorder }
}

func New(peer rtc.Peer, invitation string, now time.Time, options ...Option) *Server {
	s := &Server{peer: peer, invitation: invitation, expires: now.Add(5 * time.Minute), limits: newRequestLimits(), version: 1, now: time.Now, phoneMuted: true, appliedMicMuted: true}
	for _, option := range options {
		option(s)
	}
	return s
}

func equalToken(header, token string) bool {
	return len(token) == 43 && len(header) == 50 && subtle.ConstantTimeCompare([]byte(header), []byte("Bearer "+token)) == 1
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !s.limits.enter(w, r, s.now()) {
		return
	}
	defer s.limits.leave()
	s.prepareReply(w, r).send()
}

// Encode one bounded control response while the session is locked. A slow
// reply must not block Mute, Stop or watchdog checks on the same session.
type sessionReply struct {
	bytes.Buffer
	dest      http.ResponseWriter
	status    int
	endReason string
	claimed   bool
}

func (reply *sessionReply) Header() http.Header  { return reply.dest.Header() }
func (reply *sessionReply) WriteHeader(code int) { reply.status = code }

func (reply *sessionReply) send() {
	if reply.status != 0 {
		reply.dest.WriteHeader(reply.status)
	}
	_, _ = reply.WriteTo(reply.dest)
}

func (s *Server) prepareReply(w http.ResponseWriter, r *http.Request) *sessionReply {
	reply := &sessionReply{dest: w}
	if r.Method != http.MethodPost || r.URL.Path != "/stop" {
		s.requests.Lock()
		defer s.requests.Unlock()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.serveLocked(reply, r)
	reply.endReason, reply.claimed = s.endReason, s.claimed
	return reply
}

// Recheck the deadline after body reads and native operations before
// committing a new heartbeat.
func (s *Server) sessionExpired(w http.ResponseWriter, now time.Time) bool {
	if s.stopped || s.retiring.Load() {
		http.Error(w, "Session ended", http.StatusGone)
		return true
	}
	switch {
	case s.heartbeatExpired(now):
		s.stop("receiver_timeout")
	case s.claimed && !s.answered && now.Sub(s.claimedAt) > s.setupLimit():
		s.stop("pairing_timeout")
	default:
		return false
	}
	http.Error(w, "Session expired", http.StatusGone)
	return true
}

// serveLocked runs after the listener's transport and rate checks.
func (s *Server) serveLocked(w http.ResponseWriter, r *http.Request) {
	if s.stopped || s.retiring.Load() {
		http.Error(w, "Session ended", 410)
		return
	}
	if s.sessionExpired(w, s.now()) {
		return
	}
	if r.URL.Path == "/offer" && r.Method == http.MethodPost {
		if s.claimed || !s.now().Before(s.expires) || !equalToken(r.Header.Get("Authorization"), s.invitation) {
			http.Error(w, "Invitation unavailable", 401)
			return
		}
		var request offerRequest
		if !readJSON(w, r, &request) || !request.valid(s.version) || (request.MicrophoneReturn == 1) != s.microphone || (request.Duplex == 1) != s.duplex {
			http.Error(w, "Invalid protocol version", 400)
			return
		}
		timeouts, valid := readConnectionTimeouts(r, s.version)
		if !valid {
			http.Error(w, "Invalid connection timeouts", 400)
			return
		}
		s.timeouts = timeouts
		phoneControl, valid := readPhoneControl(r, s.version)
		if !valid {
			http.Error(w, "Invalid phone control capability", 400)
			return
		}
		s.phoneControl = phoneControl
		if s.microphone {
			if _, ok := s.peer.(rtc.MicrophonePeer); !ok {
				s.stop("microphone_return_unavailable")
				http.Error(w, "Microphone return unavailable", 409)
				return
			}
		}
		s.claimed = true
		s.claimedAt = s.now()
		secret, err := Secret()
		if err != nil {
			s.stop("session_creation_failed")
			http.Error(w, "Session unavailable", 500)
			return
		}
		s.session = secret
		tok := secret
		s.activeSession.Store(&tok)
		selectSignalingRoute(s.peer, r)
		var offer string
		if p, ok := s.peer.(rtc.TricklePeer); ok && s.version == 3 && r.Header.Get("X-MicDrop-Trickle-ICE") == "1" {
			offer, err = p.TrickleOffer()
			if err == nil {
				relayOnly := s.forceRelay()
				if cp, ok := p.(rtc.ContinuousPeer); ok && cp.ContinuousICE() && r.Header.Get(rtc.ContinuousHeader) == "1" {
					s.continuous = &rtc.ContinuousICE{RelayOnly: relayOnly}
					err = s.continuous.Observe(offer)
				} else {
					s.trickle = &rtc.ICEExchange{RelayOnly: relayOnly}
					err = s.trickle.Observe(offer, false)
				}
			}
		} else {
			offer, err = s.peer.Offer()
		}
		if err == nil {
			err = s.enforceRelaySDP(offer)
		}
		if err != nil {
			s.recorder.OfferFailure(err)
			s.stop("offer_failed")
			http.Error(w, "Offer failed", 500)
			return
		}
		if s.sessionExpired(w, s.now()) {
			return
		}
		diagnosticsVersion := 0
		if s.phoneControl || (s.recorder != nil && s.recorder.State() == "active") {
			diagnosticsVersion = 1
		}
		s.connectionDiagnostics = diagnosticsVersion == 1
		direction, microphoneVersion := "desktop_playback", 0
		if s.microphone {
			direction, microphoneVersion = "phone_microphone", 1
		}
		duplexVersion := 0
		if s.duplex {
			direction, duplexVersion = "duplex", 1
		}
		timeoutsVersion := 0
		if s.version == 3 {
			timeoutsVersion = 1
		}
		phoneControlVersion := 0
		if s.phoneControl {
			phoneControlVersion = phonecontrol.Version
		}
		respond(w, map[string]any{"version": s.version, "session": secret, "sdp": offer, "diagnostics_version": diagnosticsVersion,
			"output_diagnostics_version": diagnosticsVersion, "connection_diagnostics_version": diagnosticsVersion, "session_lifecycle_version": 2,
			"output_control_diagnostics_version":  diagnosticsVersion,
			"ice_gathering_diagnostics_version":   s.gatheringVersion() * diagnosticsVersion,
			"trickle_ice_version":                 s.initialTrickleVersion(),
			"continuous_ice_version":              s.continuousVersion(),
			"media_transport_diagnostics_version": diagnosticsVersion,
			"route_selection_diagnostics_version": diagnosticsVersion,
			"tls_certificate_diagnostics_version": diagnosticsVersion,
			"audio_direction":                     direction, "microphone_return_version": microphoneVersion, "duplex_version": duplexVersion,
			"ice_restart_version": s.recoveryVersion(), "microphone_processing_version": 1,
			"connection_timeouts_version": timeoutsVersion, "recovery_window_ms": s.recoveryLimit().Milliseconds(),
			"phone_control_version": phoneControlVersion,
			"setup_window_ms":       s.setupLimit().Milliseconds(), "heartbeat_timeout_ms": s.heartbeatLimit().Milliseconds()})
		return
	}
	if !s.claimed || !equalToken(r.Header.Get("Authorization"), s.session) {
		http.Error(w, "Unauthorized", 401)
		return
	}
	switch {
	case r.URL.Path == "/recover-offer" && r.Method == http.MethodPost:
		s.recoverOffer(w, r)
	case r.URL.Path == "/recover-answer" && r.Method == http.MethodPost:
		s.recoverAnswer(w, r)
	case r.URL.Path == "/microphone" && r.Method == http.MethodPost:
		if !s.microphone || !s.answered || s.version != 3 {
			http.Error(w, "Microphone direction was not negotiated", 409)
			return
		}
		var request struct {
			Version int   `json:"version"`
			Muted   *bool `json:"muted"`
		}
		if !readJSONLimit(w, r, &request, 1024) || request.Version != 3 || request.Muted == nil {
			http.Error(w, "Invalid microphone control", 400)
			return
		}
		// The heartbeat has five extra seconds of grace. A command received
		// in that interval must not reopen the cable after media recovery ended.
		if s.sessionExpired(w, s.now()) || s.recoveryExpired(w) {
			return
		}
		if !*request.Muted && (s.recovery.pending ||
			(s.continuous != nil && s.recovery.generation > 0 && !s.recovery.mediaReady)) {
			http.Error(w, "Connectivity recovery keeps the cable muted", 409)
			return
		}
		if !s.setPhoneMute(w, *request.Muted, "Windows microphone bridge unavailable") {
			return
		}
		// Acknowledge the phone's requested mute state (Android strictly asserts
		// acknowledgment.muted == requested) while keeping hostMuted enforced.
		// Control does not replace the heartbeat or revive a stalled session.
		respond(w, map[string]bool{"ok": true, "muted": *request.Muted})
	case r.URL.Path == "/answer" && r.Method == http.MethodPost:
		if s.answered {
			http.Error(w, "Answer unavailable", 409)
			return
		}
		var request struct {
			Version int    `json:"version"`
			SDP     string `json:"sdp"`
		}
		if !readJSON(w, r, &request) || request.Version != s.version || len(request.SDP) == 0 || len(request.SDP) > 65536 || strings.ContainsRune(request.SDP, 0) {
			http.Error(w, "Invalid answer", 400)
			return
		}
		if s.sessionExpired(w, s.now()) {
			return
		}
		if s.trickle != nil {
			if err := s.trickle.SetRemote(request.SDP); err != nil {
				http.Error(w, "Invalid ICE answer", 400)
				return
			}
		} else if s.continuous != nil {
			if err := s.continuous.SetRemote(request.SDP); err != nil {
				http.Error(w, "Invalid ICE answer", 400)
				return
			}
		} else if s.forceRelay() {
			if err := (&rtc.ICEExchange{RelayOnly: true}).SetRemote(request.SDP); err != nil {
				http.Error(w, "Invalid ICE answer", 400)
				return
			}
		}
		if err := s.peer.Answer(request.SDP); err != nil {
			s.stop("answer_rejected")
			http.Error(w, "Answer rejected", 400)
			return
		}
		now := s.now()
		if s.sessionExpired(w, now) {
			return
		}
		s.answered = true
		s.lastSeen = now
		respond(w, map[string]bool{"ok": true})
	case r.URL.Path == "/status" && (r.Method == http.MethodGet || r.Method == http.MethodPost):
		if !s.answered {
			http.Error(w, "Answer required", 409)
			return
		}
		var report *diagnostics.AndroidReport
		var digest [32]byte
		duplicate := false
		var incomingICE *rtc.ICEDelta
		var incomingContinuous *rtc.ICESnapshot
		var incomingPhone *phonecontrol.Snapshot
		if r.Method == http.MethodPost {
			var request struct {
				Version    int                        `json:"version"`
				Android    *diagnostics.AndroidReport `json:"android"`
				ICE        *rtc.ICEDelta              `json:"ice,omitempty"`
				Continuous *rtc.ICESnapshot           `json:"continuous_ice,omitempty"`
				Phone      *phonecontrol.Snapshot     `json:"phone_control,omitempty"`
			}
			limit := int64(diagnostics.MaxReportBody)
			if s.trickle != nil || s.continuous != nil {
				limit = MaxBody
			}
			if s.phoneControl {
				limit += phonecontrol.MaxBody
			}
			valid := s.readStatusLocked(w, r, &request, limit)
			if s.stopped || s.retiring.Load() {
				http.Error(w, "Session ended", http.StatusGone)
				return
			}
			if !valid || request.Version != s.version ||
				(request.Android == nil && request.ICE == nil && request.Continuous == nil && request.Phone == nil) ||
				(request.Phone != nil && (!s.phoneControl || request.Phone.Validate() != nil)) ||
				(request.ICE != nil && s.trickleVersion() != 1) ||
				(request.Continuous != nil && (s.continuous == nil || s.recovery.pending || request.ICE != nil)) {
				http.Error(w, "Invalid status update", 400)
				return
			}
			if s.statusExpired(w, s.now()) {
				return
			}
			incomingICE = request.ICE
			incomingContinuous = request.Continuous
			incomingPhone = request.Phone
			if request.Android != nil {
				if !request.Android.Valid() ||
					(request.Android.Connection != nil && !s.connectionDiagnostics) ||
					(request.Android.ICEGathering != nil && !s.connectionDiagnostics) ||
					(request.Android.MediaTransport != nil && !s.connectionDiagnostics) ||
					(request.Android.RouteSelection != nil && !s.connectionDiagnostics) ||
					(request.Android.TLSVerification != nil && !s.connectionDiagnostics) ||
					(request.Android.LANRecovery != nil && s.recoveryVersion() != 1) ||
					(request.Android.Microphone != nil) != s.microphone ||
					(s.duplex && request.Android.Direction != "duplex") || (!s.duplex && request.Android.Direction == "duplex") {
					http.Error(w, "Invalid diagnostics", 400)
					return
				}
				canonical, _ := json.Marshal(request.Android) // Valid() excludes nonfinite numbers.
				digest = sha256.Sum256(canonical)
				duplicate = request.Android.Sequence == s.lastReport && digest == s.lastReportDigest
				if request.Android.Sequence < s.lastReport || (request.Android.Sequence == s.lastReport && !duplicate) {
					http.Error(w, "Stale diagnostics", 409)
					return
				}
				report = request.Android
			}
		}
		var outgoingICE *rtc.ICEDelta
		if incomingICE != nil {
			p := s.peer.(rtc.TricklePeer)
			err := s.trickle.Accept(*incomingICE, s.timedICEChange(p.AddICE))
			if s.statusExpired(w, s.now()) {
				return
			}
			if err != nil {
				http.Error(w, "Invalid ICE update", 400)
				return
			}
			sdp, complete, err := p.LocalICE()
			if s.statusExpired(w, s.now()) {
				return
			}
			if err == nil {
				err = s.trickle.Observe(sdp, complete)
			}
			if err != nil {
				s.stop("ice_exchange_failed")
				http.Error(w, "ICE update unavailable", 500)
				return
			}
			delta := s.trickle.Delta()
			outgoingICE = &delta
		}
		var outgoingContinuous *rtc.ICESnapshot
		if incomingContinuous != nil {
			p := s.peer.(rtc.ContinuousPeer)
			err := s.continuous.Accept(*incomingContinuous, s.timedICEChange(p.AddICE), s.timedICEChange(p.RemoveICE))
			if s.statusExpired(w, s.now()) {
				return
			}
			if err != nil {
				http.Error(w, "Invalid ICE snapshot", 400)
				return
			}
			sdp, _, err := p.LocalICE()
			if s.statusExpired(w, s.now()) {
				return
			}
			if err == nil {
				err = s.continuous.Observe(sdp)
			}
			if err != nil {
				s.stop("ice_exchange_failed")
				http.Error(w, "ICE snapshot unavailable", 500)
				return
			}
			snapshot := s.continuous.Snapshot()
			outgoingContinuous = &snapshot
		}
		if s.statusExpired(w, s.now()) {
			return
		}
		status, err := s.peer.Status()
		now := s.now()
		if s.statusExpired(w, now) {
			return
		}
		if err != nil {
			s.stop("statistics_unavailable")
			http.Error(w, "Statistics unavailable", 500)
			return
		}
		if err := s.checkMedia(status, now); err != nil {
			http.Error(w, "Audio session ended", 410)
			return
		}
		status = s.recoveryStatus(status)
		var phoneDigest [32]byte
		if incomingPhone != nil {
			canonicalPhone, _ := json.Marshal(incomingPhone)
			phoneDigest = sha256.Sum256(canonicalPhone)
		}
		// An exact retry can recover a lost acknowledgment, but cannot keep an
		// abandoned session alive, resurrect expired phone settings, or write
		// the same snapshot twice.
		duplicatePhone := duplicate && incomingPhone != nil && s.lastReportHasPhone && phoneDigest == s.lastReportPhoneDigest
		if incomingPhone != nil && !duplicatePhone {
			s.phoneSettings.Receive(incomingPhone, now)
		}
		if !duplicate {
			s.lastSeen = now
		}
		logState := s.recorder.State()
		var sequence uint64
		if report != nil {
			sequence = report.Sequence
			if duplicate {
				logState = s.lastReportLog
			} else {
				s.lastReport = report.Sequence
				s.lastReportDigest = digest
				s.lastReportHasPhone = incomingPhone != nil
				s.lastReportPhoneDigest = phoneDigest
				s.phoneReport = clonePhoneReport(report)
				s.phoneReportAt = now
				logState = s.recorder.Playback(status, report)
				if s.phoneControl && logState != "accepted" && logState != "busy" {
					// Acknowledge live telemetry without claiming it was saved. New
					// clients keep reporting even when logging is disabled or fails.
					logState = "not_recorded"
				}
				s.lastReportLog = logState
			}
		}
		respond(w, struct {
			rtc.Status
			ReportLog      string               `json:"report_log"`
			ReportSequence uint64               `json:"report_sequence,omitempty"`
			ICE            *rtc.ICEDelta        `json:"ice,omitempty"`
			Continuous     *rtc.ICESnapshot     `json:"continuous_ice,omitempty"`
			PhoneCommand   *phonecontrol.Update `json:"phone_control_command,omitempty"`
			HostMuted      bool                 `json:"host_muted,omitempty"`
			HostDeafened   bool                 `json:"host_deafened,omitempty"`
		}{status, logState, sequence, outgoingICE, outgoingContinuous, s.phoneSettings.Command(s.now()), s.hostMuted, s.hostDeafened})
	case r.URL.Path == "/stop" && r.Method == http.MethodPost:
		var request struct {
			Reason      string                   `json:"reason"`
			Diagnostics *diagnostics.ReceiverEnd `json:"diagnostics,omitempty"`
		}
		limit := int64(1024)
		if s.connectionDiagnostics {
			limit = diagnostics.MaxTerminalBody
		}
		if !readJSONLimit(w, r, &request, limit) {
			http.Error(w, "Invalid stop", 400)
			return
		}
		reason, ok := map[string]string{"": "receiver_stop", "user_stop": "receiver_stop",
			"user_pause": "receiver_pause", "focus_loss_transient": "receiver_focus_lost_transient",
			"focus_loss_permanent": "receiver_focus_lost_permanent",
			"focus_loss":           "receiver_focus_lost", "output_lost": "receiver_output_lost",
			"service_stopped": "receiver_service_stopped", "connection_failed": "receiver_failure"}[request.Reason]
		if !ok || (request.Diagnostics != nil && (!s.connectionDiagnostics || !request.Diagnostics.Valid(request.Reason))) {
			http.Error(w, "Invalid stop reason", 400)
			return
		}
		logState := "disabled"
		if request.Diagnostics != nil {
			status, err := s.peer.Status()
			if err == nil {
				logState = s.recorder.ReceiverEnd(&status, request.Diagnostics)
			} else {
				logState = s.recorder.ReceiverEnd(nil, request.Diagnostics)
			}
		}
		s.stop(reason)
		respond(w, map[string]any{"ok": true, "receiver_diagnostics": logState})
	default:
		http.Error(w, "Unsupported request", 404)
	}
}

// A phone can change networks in the middle of a large status upload.
// Leave desktop Mute and the watchdog free to run. Only the request-local
// value is decoded here. The caller rechecks teardown before using the peer.
func (s *Server) readStatusLocked(w http.ResponseWriter, r *http.Request, value any, limit int64) bool {
	s.mu.Unlock()
	defer s.mu.Lock()
	return readJSONLimit(w, r, value, limit)
}

func readJSON(w http.ResponseWriter, r *http.Request, value any) bool {
	return readJSONLimit(w, r, value, MaxBody)
}
func readJSONLimit(w http.ResponseWriter, r *http.Request, value any, limit int64) bool {
	// MaxBytesReader needs the original net/http writer to mark an
	// oversized request's connection for closure.
	if reply, ok := w.(*sessionReply); ok {
		w = reply.dest
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if decoder.Decode(value) != nil {
		return false
	}
	return decoder.Decode(new(any)) == io.EOF
}

func (s *Server) stop(reason string) {
	s.stopped = true
	s.endReason = reason
	s.activeSession.Store(nil)
}

func (s *Server) EndReason() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.endReason
}

func (s *Server) hasSession(auth string) bool {
	tok := s.activeSession.Load()
	return tok != nil && !s.retiring.Load() && equalToken(auth, *tok)
}

func (s *Server) applyInitialDesktopMute() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped || s.retiring.Load() || !s.hostDeafened || (s.microphone && !s.duplex) {
		return nil
	}
	if dp, ok := s.peer.(rtc.DesktopPeer); ok {
		return dp.SetDesktopMuted(true)
	}
	return errors.New("desktop audio mute unavailable")
}

// Native audio and ICE calls hold s.mu, keeping the watchdog out. Check
// between operations as well as before acknowledging success.
func (s *Server) nativeWorkExpired(now time.Time) bool {
	if s.stopped {
		return true
	}
	if !s.retiring.Load() {
		if !s.answered {
			return false
		}
		switch {
		case s.heartbeatExpired(now):
			s.stop("receiver_timeout")
		case s.recoveryElapsed(now):
			s.stop("audio_session_lost")
		default:
			return false
		}
	}
	// A gate may already have opened inside a call we couldn't cancel.
	// Silence open paths before asynchronous teardown. Even if a mute
	// fails, the session stays stopped or retiring and Host.finish closes the peer.
	if s.microphone && !s.appliedMicMuted {
		_ = s.applyMicrophoneMute(true)
	}
	if (!s.microphone || s.duplex) && !s.hostDeafened {
		if dp, ok := s.peer.(rtc.DesktopPeer); ok {
			_ = dp.SetDesktopMuted(true)
		}
	}
	return true
}

func (s *Server) applyMicrophoneMute(muted bool) error {
	mp, ok := s.peer.(rtc.MicrophonePeer)
	if !ok {
		return errors.New("microphone mute unavailable")
	}
	if err := mp.SetMicrophoneMuted(muted); err != nil {
		return err
	}
	s.appliedMicMuted = muted
	return nil
}

// Both /microphone and ICE restart must wait for the cable mute to finish.
func (s *Server) setPhoneMute(w http.ResponseWriter, muted bool, failure string) bool {
	if err := s.applyMicrophoneMute(muted || s.hostMuted); err != nil {
		s.stop("microphone_bridge_failed")
		http.Error(w, failure, http.StatusInternalServerError)
		return false
	}
	if s.nativeWorkExpired(s.now()) {
		http.Error(w, "Session expired", http.StatusGone)
		return false
	}
	s.phoneMuted = muted
	return true
}

func (s *Server) applyHostAudioMute(gen uint64, muted, deafened bool) (applied HostAudioState, stopped bool, stale bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if gen != 0 && gen < s.hostAudioGen {
		return HostAudioState{Muted: s.hostMuted, Deafened: s.hostDeafened}, s.stopped || s.retiring.Load(), true, nil
	}
	s.hostAudioGen = gen
	// The UI can race the watchdog. Keep offline preferences, but never
	// reopen either native audio path on a session past its deadline.
	if s.nativeWorkExpired(s.now()) {
		return HostAudioState{Muted: s.hostMuted, Deafened: s.hostDeafened}, true, false, nil
	}
	// A desktop playback error is returned only after the microphone gate
	// below, so that it cannot leave a muted phone's microphone open.
	var desktopErr error
	if !s.microphone || s.duplex {
		if dp, ok := s.peer.(rtc.DesktopPeer); ok {
			if desktopErr = dp.SetDesktopMuted(deafened); desktopErr == nil {
				s.hostDeafened = deafened
				if s.nativeWorkExpired(s.now()) {
					return HostAudioState{Muted: s.hostMuted, Deafened: s.hostDeafened}, true, false, nil
				}
			}
		} else if deafened {
			desktopErr = errors.New("desktop audio mute unavailable")
		} else {
			s.hostDeafened = false
		}
	} else {
		s.hostDeafened = deafened
	}
	if desktopErr == nil || muted {
		effective := s.phoneMuted || muted
		if s.microphone && s.answered && effective != s.appliedMicMuted {
			if micErr := s.applyMicrophoneMute(effective); micErr != nil {
				s.stop("microphone_bridge_failed")
				return HostAudioState{Muted: s.hostMuted, Deafened: s.hostDeafened}, false, false, micErr
			}
			if desktopErr == nil && s.nativeWorkExpired(s.now()) {
				return HostAudioState{Muted: s.hostMuted, Deafened: s.hostDeafened}, true, false, nil
			}
		}
		s.hostMuted = muted
	}
	if desktopErr != nil {
		s.stop("audio_session_lost")
	}
	return HostAudioState{Muted: s.hostMuted, Deafened: s.hostDeafened}, false, false, desktopErr
}

func respond(w http.ResponseWriter, value any) {
	// Large trickle/status replies exceed net/http's automatic length buffer.
	// Remote HTTP/1.0 must finish at a known byte count: aborting the server's
	// background read can close the WSS tunnel before TLS close_notify arrives.
	// Keep Android's strict rejection of unframed transport EOF intact.
	body, err := json.Marshal(value)
	if err != nil {
		http.Error(w, "Response unavailable", http.StatusInternalServerError)
		return
	}
	body = append(body, '\n')
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	_, _ = w.Write(body)
}

// Check is called by the host watchdog. Only successful authenticated status
// polls extend an accepted session; a vanished Android app cannot leave capture on.
func (s *Server) Check() (*rtc.Status, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped || s.retiring.Load() {
		return nil, errors.New("session ended")
	}
	if !s.claimed && !s.now().Before(s.expires) {
		s.stop("invitation_expired")
		return nil, errors.New("invitation expired")
	}
	if s.claimed && !s.answered && s.now().Sub(s.claimedAt) > s.setupLimit() {
		s.stop("pairing_timeout")
		return nil, errors.New("pairing timed out")
	}
	if !s.answered {
		return nil, nil
	}
	if s.heartbeatExpired(s.now()) {
		s.stop("receiver_timeout")
		return nil, errors.New("receiver stopped responding")
	}
	status, err := s.peer.Status()
	if s.stopped || s.retiring.Load() {
		return nil, errors.New("session ended")
	}
	if err != nil {
		s.stop("statistics_unavailable")
		return nil, err
	}
	err = s.checkMedia(status, s.now())
	status = s.recoveryStatus(status)
	return &status, err
}

// The same deadline applies to watchdog ticks and status requests. A transient
// ICE disconnect may recover using existing candidates. Restart-capable paired
// peers may renegotiate within their original bounded window; neither path
// bypasses the independent heartbeat deadline.
func (s *Server) checkMedia(status rtc.Status, now time.Time) error {
	if s.heartbeatExpired(now) {
		s.stop("receiver_timeout")
		return errors.New("receiver stopped responding")
	}
	if status.BridgeFailed {
		s.stop("microphone_bridge_failed")
		return errors.New("microphone bridge failed")
	}
	if status.CaptureFailed || status.State == "closed" ||
		(status.State == "failed" && s.recoveryVersion() == 0) ||
		s.recoveryElapsed(now) {
		s.stop("audio_session_lost")
		return errors.New("audio session lost")
	}
	s.recovery.mediaReady = s.mediaReady(&status)
	if s.recovery.mediaReady {
		s.disconnectedAt = time.Time{}
	} else if s.disconnectedAt.IsZero() {
		// A peer can stay new or connecting while control polls succeed.
		// Start one media window even if no poll caught a disconnect.
		s.disconnectedAt = now
	}
	return nil
}

// An early restart answer may leave the previous selected pair visible.
// Continuous recovery needs both new ufrags on the SDK's selected pair before
// clearing the original deadline or reopening the cable gate.
func (s *Server) mediaReady(status *rtc.Status) bool {
	current := s.continuous == nil || s.recovery.generation == 0 || status.ICEGenerationCurrent
	return status.State == "connected" && !s.recovery.pending && current
}

func (s *Server) forceRelay() bool {
	if p, ok := s.peer.(interface{ ForceRelay() bool }); ok {
		return p.ForceRelay()
	}
	return false
}

// Complete-SDP /offer and /recover-offer skip trickle/continuous Observe, so
// ForceRelay must still reject embedded host/srflx/prflx candidates here.
func (s *Server) enforceRelaySDP(sdp string) error {
	if !s.forceRelay() {
		return nil
	}
	return (&rtc.ICEExchange{RelayOnly: true}).SetRemote(sdp)
}

// end preserves a receiver/watchdog reason already recorded before host shutdown.
func (s *Server) end(reason string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.stopped {
		s.stop(reason)
	}
	return s.endReason
}
