// SPDX-License-Identifier: MPL-2.0
//go:build windows || (darwin && arm64) || (linux && amd64)

package desktop

import (
	"errors"
	"time"

	qrcode "github.com/skip2/go-qrcode"
)

const qrPlaceholder = "Click Pair a phone to generate\na private QR code."

// The host can replace an invitation between a render and a button click.
// Bind the action to the last displayed value. Unrelated status updates
// should not invalidate a click.
type pairingView struct {
	link     string
	pending  Pending
	removing bool
	idleHint string
}

// Follow the enabled buttons even when a desktop job starts or finishes
// without a host revision. Keep live invitation identities unchanged.
func (s Snapshot) pairingCard(canPair, canStart bool) pairingView {
	view := pairingView{link: s.Link, pending: s.Pending, removing: s.removing != ""}
	if view.link == "" && !view.removing && !canPair {
		switch {
		case !canStart:
			view.idleHint = "Please wait for MicDrop\nto finish."
		case s.Failed:
			view.idleHint = "Check your settings,\nthen retry Start host."
		default:
			view.idleHint = "In Connection, check\nyour LAN adapter.\nThen click Start host."
		}
	}
	return view
}

// Once a request has arrived, the invitation can no longer admit another
// phone. Remove it from the screen and stop offering it to the clipboard.
// Keep the link in the view identity so stale actions still fail closed.
func (v pairingView) offersLink() bool {
	return v.link != "" && v.pending.ID == ""
}

func (v pairingView) canCopy(state Snapshot) bool {
	return v.offersLink() && v.link == state.Link && state.Pending.ID == ""
}

func (u *desktopWindow) copyPairingLink(state Snapshot, write func(string) error) error {
	u.copiedUntil = time.Time{}
	if !u.pairing.canCopy(state) {
		return nil
	}
	if err := write(state.Link); err != nil {
		return err
	}
	if u.pairing.canCopy(state) {
		u.copiedUntil = time.Now().Add(5 * time.Second)
	}
	return nil
}

// Compare against the last rendered card before replacing it in tick. A new
// invitation or approval supersedes the confirmation, even within five seconds.
func (u *desktopWindow) pairingDetails(state Snapshot, newline string, now time.Time) string {
	if !u.copiedUntil.IsZero() {
		if now.Before(u.copiedUntil) && u.pairing.canCopy(state) {
			return "Link copied. Keep it private." + newline + "Paste in MicDrop and tap Connect."
		}
		u.copiedUntil = time.Time{}
	}
	return state.pendingText(newline)
}

func (v pairingView) canDecide(state Snapshot) bool {
	return v.link != "" && v.link == state.Link && v.pending.ID != "" && !v.pending.deciding && v.pending == state.Pending
}

func (u *desktopWindow) removePhone(state Snapshot, idx int, newline string) error {
	if state.Phase != "ready" || state.pairingBusy() || u.closing || u.destroyed {
		return nil
	}
	if idx < 0 || idx >= len(u.phoneKeys) {
		return errors.New("select a paired phone first")
	}
	// Keep the selected key across modal redraws. Even a different phone's
	// request can arrive while the confirmation is open.
	key := u.phoneKeys[idx]
	prompt := "Remove this phone and stop its active stream?" + newline + newline +
		"Any open QR code and copied pairing link will stop working. Any waiting request will be canceled." +
		newline + newline + "Phone key: " + key
	if !u.askConfirm(prompt) {
		return nil
	}
	return u.queuePhoneRemoval(key)
}

// Pair a phone replaces a live invitation, including a phone waiting for approval.
// Take a copy before opening the native dialog: its event loop can redraw u.pairing.
func (u *desktopWindow) pairPhone(state Snapshot) error {
	if state.pairingBusy() {
		return nil // A queued click can outlive the enabled button.
	}
	view := pairingView{link: state.Link, pending: state.Pending}
	if view.link != "" {
		if view != u.pairing {
			return nil // Refresh the unseen invitation or request before asking.
		}
		prompt := "Replace the pairing code? The current QR code and any copies of the link will stop working."
		if view.pending.ID != "" {
			prompt = "Replace the pairing code and cancel request " + view.pending.ID + "? The phone will need the new QR code or link."
		}
		if !u.askConfirm(prompt) || u.closing || u.destroyed {
			return nil
		}
	}
	return u.controller.pairIfCurrent(view)
}

// A request can arrive during confirmation. Check the displayed code and request
// in the same critical section as the nonblocking enqueue, never during the prompt.
func (c *Controller) pairIfCurrent(view pairingView) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.expireInvitationLocked()
	if view.link != c.state.Link || view.pending != c.state.Pending {
		return nil
	}
	return c.commandLocked(Command{Action: "pair"})
}

// qrDisplay supplies either an invitation bitmap or the text in its place.
// Only show the host-generated request ID here, never the supplied phone name.
func (v pairingView) qrDisplay() ([][]bool, string) {
	if v.removing {
		return nil, "Removing phone…"
	}
	if v.link == "" {
		if v.idleHint != "" {
			return nil, v.idleHint
		}
		return nil, qrPlaceholder
	}
	if v.pending.deciding {
		return nil, "Request ID\n" + v.pending.ID + "\n\nUpdating pairing…"
	}
	if v.pending.ID != "" {
		return nil, "Request ID\n" + v.pending.ID + "\n\nCompare with your phone.\nReject if the IDs differ."
	}
	code, err := qrcode.New(v.link, qrcode.Low)
	if err != nil {
		return nil, "Could not display the QR code.\nUse Copy pairing link."
	}
	return code.Bitmap(), ""
}
