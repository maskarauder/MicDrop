package session

import (
	"errors"
	"net/http"
	"time"

	"github.com/maskarauder/MicDrop/internal/rtc"
)

// A validated batch can still outlast the session while the native peer is
// changing routes. Let Accept stop at the first change we cannot start.
func (s *Server) timedICEChange(change func(rtc.ICECandidate) error) func(rtc.ICECandidate) error {
	return func(c rtc.ICECandidate) error {
		if s.nativeWorkExpired(s.now()) {
			return errors.New("session expired during ICE exchange")
		}
		return change(c)
	}
}

// Check even on error. An expired batch is terminal, not a bad update
// that the phone can correct and retry on this connection.
func (s *Server) statusExpired(w http.ResponseWriter, now time.Time) bool {
	if !s.nativeWorkExpired(now) {
		return false
	}
	http.Error(w, "Session expired", http.StatusGone)
	return true
}

// The initial exchange is deliberately retired at the first ICE restart.
// Late HTTP deliveries cannot add old candidates to renewed credentials.
func (s *Server) trickleVersion() int {
	if s.trickle != nil && s.recovery.generation == 0 {
		return 1
	}
	return 0
}

func (s *Server) continuousVersion() int {
	if s.continuous != nil {
		return 1
	}
	return 0
}
func (s *Server) initialTrickleVersion() int {
	if s.continuous != nil {
		return 1
	}
	return s.trickleVersion()
}
func (s *Server) gatheringVersion() int {
	if s.initialTrickleVersion() == 1 {
		return 3
	}
	return 2
}
