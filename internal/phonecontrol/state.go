package phonecontrol

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"time"
)

const CommandTimeout = 15 * time.Second

// State belongs to one authenticated media session. Its owner serializes access.
// It must never be copied into a successor session.
type State struct {
	snapshot *Snapshot
	received time.Time
	pending  *Update
	deadline time.Time
	lastID   string
	lastAck  *Ack
	message  string
	optOuts  uint64
}

func (s *State) Receive(snapshot *Snapshot, now time.Time) {
	s.Expire(now)
	// More than one report can arrive between desktop checks. Remember
	// the transition even if the read-only fields themselves expire.
	if !snapshot.Enabled && (s.snapshot == nil || s.snapshot.Enabled) {
		s.optOuts++
	}
	s.snapshot = CloneSnapshot(snapshot)
	s.snapshot.OptOutCount = s.optOuts
	s.received = now
	// Only the pending edit can settle. A replay, timeout or opt-out must
	// never let a later reply replace an already settled outcome.
	if s.pending != nil && snapshot.Ack != nil && snapshot.Ack.ID == s.pending.ID {
		s.lastAck = s.snapshot.Ack
		s.pending = nil
		s.message = s.lastAck.Message
	} else if s.pending != nil && !snapshot.Enabled {
		s.pending = nil
		s.message = "‘Allow computer to change phone settings’ was disabled on the phone. Reload before trying again."
	}
	// The desktop needs the newest fields and the result of its own last
	// edit, even if this report omits the reply or repeats an older one.
	s.snapshot.Ack = s.lastAck
}

func (s *State) Queue(edit Edit, now time.Time) (string, error) {
	s.Expire(now)
	if s.snapshot == nil {
		return "", errors.New("waiting for current phone settings; reconnect or try again shortly")
	}
	if s.pending != nil {
		return "", errors.New("a phone settings update is awaiting confirmation")
	}
	if err := s.snapshot.ValidateEdit(edit); err != nil {
		return "", err
	}
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return "", errors.New("could not create a phone settings request")
	}
	id := hex.EncodeToString(random[:])
	s.pending = &Update{ID: id, BaseRevision: edit.BaseRevision, Changes: CloneChanges(edit.Changes)}
	s.lastID, s.deadline = id, now.Add(CommandTimeout)
	s.lastAck, s.snapshot.Ack = nil, nil
	s.message = "Waiting for the phone to confirm the settings update…"
	return id, nil
}

func (s *State) Expire(now time.Time) {
	// Heartbeats keep the connection alive without necessarily sending
	// settings. Hide expired fields from both View and Queue, but keep
	// delivering a newer edit until its own deadline.
	if s.snapshot != nil && now.Sub(s.received) >= CommandTimeout {
		s.snapshot = nil
	}
	if s.pending != nil && !now.Before(s.deadline) {
		s.pending = nil
		s.snapshot = nil // Even a recent report predates this timeout.
		s.message = "The phone did not confirm the update. Reload its settings before trying again."
	}
}

func (s *State) Command(now time.Time) *Update {
	s.Expire(now)
	if s.pending == nil {
		return nil
	}
	result := *s.pending
	result.Changes = CloneChanges(result.Changes)
	return &result
}

// View returns the local editor's settings and command result. Its Ack
// belongs to LastCommandID, independent of the latest report on the wire.
func (s *State) View(now time.Time) (*Snapshot, bool, string) {
	s.Expire(now)
	return CloneSnapshot(s.snapshot), s.pending != nil, s.message
}

// SnapshotDeadline lets a cached View hide the fields between host polls.
// A pending edit can time out before its latest unconfirmed report expires.
func (s *State) SnapshotDeadline() time.Time {
	if s.snapshot == nil {
		return time.Time{}
	}
	expires := s.received.Add(CommandTimeout)
	if s.pending != nil && s.deadline.Before(expires) {
		return s.deadline
	}
	return expires
}

// LastCommandID identifies the update described by View, including after a
// timeout or opt-out when the phone may still report an older acknowledgment.
func (s *State) LastCommandID() string { return s.lastID }

// LastAckID distinguishes a timely reply whose fields expired from a timeout.
// Queue clears the result before the next command can be delivered.
func (s *State) LastAckID() string {
	if s.lastAck == nil {
		return ""
	}
	return s.lastAck.ID
}
