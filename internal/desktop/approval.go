// SPDX-License-Identifier: MPL-2.0

package desktop

import "github.com/maskarauder/MicDrop/internal/pairing"

// PairingListFull is shared by the pending request and the host's final capacity check.
const PairingListFull = "List full. Select an unused phone, choose Remove phone, then Pair a phone for a new code."

const decisionWait = "Waiting for the host to confirm your decision."
const removalWait = "Waiting for the host to remove the phone."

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
		return removalWait
	}
	if s.Pending.ID == "" {
		return "No pending approval."
	}
	if s.Pending.deciding {
		return "Request ID: " + s.Pending.ID + newline + decisionWait
	}
	details := "Request ID: " + s.Pending.ID + newline + "Unverified name: " + s.Pending.Name + newline + "Phone key: " + s.Pending.Key
	if s.needsPairingSlot() {
		return PairingListFull + newline + details
	}
	return details
}
