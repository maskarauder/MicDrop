// SPDX-License-Identifier: MPL-2.0

package desktop

import (
	"github.com/maskarauder/MicDrop/internal/i18n"
	"github.com/maskarauder/MicDrop/internal/pairing"
)

// PairingListFull is the canonical English string retained for callers and tests.
const (
	PairingListFull = "List full. Select an unused phone, choose Remove phone, then Pair a phone for a new code."
	decisionWait    = "Waiting for the host to confirm your decision."
	removalWait     = "Waiting for the host to remove the phone."
)

func pairingListFullText() string { return i18n.T("phones.list_full") }
func decisionWaitText() string    { return i18n.T("phones.decision_wait") }
func removalWaitText() string     { return i18n.T("phones.removal_wait") }

func (s Snapshot) pairingBusy() bool {
	return s.Pending.deciding || s.removing != ""
}

// An existing identity can renew its approval without consuming another slot.
// Match the whole key, never a display name or the prefix shown in the list.
func (s Snapshot) needsPairingSlot() bool {
	if s.Pending.ID == "" || len(s.Phones) < pairing.MaxDevices {
		return false
	}
	for _, phone := range s.Phones {
		if phone.Key == s.Pending.Key {
			return false
		}
	}
	return true
}

func (s Snapshot) pendingText(newline string) string {
	if s.removing != "" {
		return removalWaitText()
	}
	if s.Pending.ID == "" {
		return i18n.T("phones.no_pending")
	}
	if s.Pending.deciding {
		return i18n.Tf("phones.request_id", "id", s.Pending.ID) + newline + decisionWaitText()
	}
	details := i18n.Tf("phones.request_id", "id", s.Pending.ID) + newline +
		i18n.Tf("phones.unverified_name", "name", s.Pending.Name) + newline +
		i18n.Tf("phones.phone_key", "key", s.Pending.Key)
	if s.needsPairingSlot() {
		return pairingListFullText() + newline + details
	}
	return details
}
