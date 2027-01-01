// SPDX-License-Identifier: MPL-2.0
//go:build windows || (darwin && arm64) || (linux && amd64)

package desktop

import (
	"errors"
	"time"

	"github.com/maskarauder/MicDrop/internal/i18n"
	qrcode "github.com/skip2/go-qrcode"
)

const qrPlaceholder = "Click Pair a phone to generate\na private QR code."

func qrPlaceholderText() string { return i18n.T("phones.qr_placeholder") }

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
			view.idleHint = i18n.T("phones.idle_wait")
		case s.Failed:
			view.idleHint = i18n.T("phones.idle_check_settings")
		default:
			view.idleHint = i18n.T("phones.idle_choose_lan")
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
			return i18n.Tf("phones.copied", "nl", newline)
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
		return errors.New(i18n.T("errors.select_phone_first"))
	}
	// Keep the selected key across modal redraws. Even a different phone's
	// request can arrive while the confirmation is open.
	key := u.phoneKeys[idx]
	prompt := i18n.Tf("phones.remove_confirm", "nl", newline, "key", key)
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
		prompt := i18n.T("phones.replace_confirm")
		if view.pending.ID != "" {
			prompt = i18n.Tf("phones.replace_pending_confirm", "id", view.pending.ID)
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
		return nil, i18n.T("phones.removing_phone")
	}
	if v.link == "" {
		if v.idleHint != "" {
			return nil, v.idleHint
		}
		return nil, qrPlaceholderText()
	}
	if v.pending.deciding {
		return nil, i18n.Tf("phones.qr_pending_deciding", "id", v.pending.ID)
	}
	if v.pending.ID != "" {
		return nil, i18n.Tf("phones.qr_pending_compare", "id", v.pending.ID)
	}
	code, err := qrcode.New(v.link, qrcode.Low)
	if err != nil {
		return nil, i18n.T("phones.qr_render_error")
	}
	return code.Bitmap(), ""
}
