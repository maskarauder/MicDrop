// SPDX-License-Identifier: MPL-2.0
//go:build windows || (darwin && arm64) || (linux && amd64)

package desktop

// The host can replace an invitation between a render and a button click.
// Bind the action to the last displayed value. Unrelated status updates
// should not invalidate a click.
type pairingView struct {
	link    string
	pending Pending
}

func (v pairingView) canCopy(state Snapshot) bool {
	return v.link != "" && v.link == state.Link
}

func (v pairingView) canDecide(state Snapshot) bool {
	return v.canCopy(state) && v.pending.ID != "" && v.pending == state.Pending
}
