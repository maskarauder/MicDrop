// SPDX-License-Identifier: MPL-2.0
//go:build windows || (darwin && arm64) || (linux && amd64)

package desktop

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestPairingCopyFeedbackTracksDisplayedLink(t *testing.T) {
	state := Snapshot{Link: "private-fixture"}
	u := desktopWindow{pairing: pairingView{link: state.Link}}
	var written string
	write := func(link string) error { written = link; return nil }
	if err := u.copyPairingLink(state, write); err != nil || written != state.Link || u.copiedUntil.IsZero() {
		t.Fatal("copy did not confirm a successful write")
	}
	state.Revision++
	for _, nl := range []string{"\n", "\r\n"} {
		got := u.pairingDetails(state, nl, u.copiedUntil.Add(-time.Second))
		if !strings.Contains(got, "Link copied. Keep it private."+nl+"Paste") ||
			!strings.Contains(got, "Connect") || strings.Contains(got, state.Link) {
			t.Fatal("expected private paste guidance for the current link")
		}
	}
	if u.pairingDetails(state, "\n", u.copiedUntil) != state.pendingText("\n") || !u.copiedUntil.IsZero() {
		t.Error("confirmation survived its deadline")
	}
}

func TestPairingCopyNeverHidesNextRequestOrFailure(t *testing.T) {
	state := Snapshot{Link: "first"}
	u := desktopWindow{pairing: pairingView{link: state.Link}}
	write := func(string) error { return nil }
	for _, next := range []Snapshot{
		{}, {Link: "replacement"}, {Link: state.Link, Pending: Pending{ID: "compare-me"}}, {removing: "phone"},
	} {
		if err := u.copyPairingLink(state, write); err != nil {
			t.Fatal(err)
		}
		if u.pairingDetails(next, "\n", time.Now()) != next.pendingText("\n") || !u.copiedUntil.IsZero() {
			t.Error("old confirmation obscured a change to pairing")
		}
		if err := u.copyPairingLink(next, func(string) error { return errors.New("stale write") }); err != nil || !u.copiedUntil.IsZero() {
			t.Error("stale click wrote or confirmed a link")
		}
	}
	if err := u.copyPairingLink(state, write); err != nil {
		t.Fatal(err)
	}
	busy := errors.New("clipboard busy")
	if err := u.copyPairingLink(state, func(string) error { return busy }); err != busy || !u.copiedUntil.IsZero() {
		t.Error("failed copy lost its error or kept a previous confirmation")
	}
	if err := u.copyPairingLink(state, func(string) error {
		u.pairing = pairingView{link: "new-card"}
		return nil
	}); err != nil || !u.copiedUntil.IsZero() {
		t.Error("copy confirmed a different card displayed during the write")
	}
}

func TestPairingViewActionsTrackWhatWasShown(t *testing.T) {
	first := Pending{ID: "first", Name: "First phone", Key: "key-a"}
	shown := pairingView{link: "first-link", pending: first}
	for _, tc := range []struct {
		name             string
		state            Snapshot
		copyOK, decideOK bool
	}{
		{"same invitation", Snapshot{Link: "first-link", Pending: first, Revision: 42}, false, true},
		{"closed or expired", Snapshot{}, false, false},
		{"new invitation", Snapshot{Link: "second-link", Pending: first}, false, false},
		{"request cleared", Snapshot{Link: "first-link"}, false, false},
		{"different phone", Snapshot{Link: "first-link", Pending: Pending{ID: "first", Name: "First phone", Key: "key-b"}}, false, false},
		{"changed name", Snapshot{Link: "first-link", Pending: Pending{ID: "first", Name: "Other phone", Key: "key-a"}}, false, false},
		{"new request", Snapshot{Link: "first-link", Pending: Pending{ID: "second", Name: "First phone", Key: "key-a"}}, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if shown.canCopy(tc.state) != tc.copyOK || shown.canDecide(tc.state) != tc.decideOK {
				t.Fatalf("copy=%v, decide=%v", shown.canCopy(tc.state), shown.canDecide(tc.state))
			}
		})
	}
	empty := pairingView{}
	if empty.canCopy(Snapshot{}) || empty.canDecide(Snapshot{}) {
		t.Fatal("empty view allowed a pairing action")
	}
	if (pairingView{link: "first-link"}).canDecide(Snapshot{Link: "first-link"}) {
		t.Fatal("a QR code alone allowed a pairing decision")
	}
}

func TestInvitationCopyStopsBeforePendingRender(t *testing.T) {
	shown := pairingView{link: "first-link"}
	if !shown.canCopy(Snapshot{Link: shown.link, Revision: 23}) {
		t.Fatal("live manual pairing was unavailable")
	}
	for _, changed := range []Snapshot{
		{},
		{Link: "second-link"},
		{Link: shown.link, Pending: Pending{ID: "request"}},
	} {
		if shown.canCopy(changed) || shown.canDecide(changed) {
			t.Fatal("a stale invitation allowed a copy or decision")
		}
	}
}

func TestPairingCardReplacesQRWithRequestID(t *testing.T) {
	view := pairingView{link: "test-invitation"}
	if qr, text := view.qrDisplay(); len(qr) == 0 || text != "" {
		t.Fatal("fresh invitation is missing its QR")
	}
	view.pending = Pending{ID: "10ab23cd45ef", Name: "Test Phone", Key: "test-key"}
	qr, text := view.qrDisplay()
	if qr != nil || !strings.Contains(text, view.pending.ID) || !strings.Contains(text, "Reject") {
		t.Fatal("the request ID and mismatch action must replace the QR")
	}
	for _, private := range []string{view.link, view.pending.Name, view.pending.Key} {
		if strings.Contains(text, private) {
			t.Fatal("invitation or phone details in the comparison prompt")
		}
	}
	if qr, text := (pairingView{}).qrDisplay(); qr != nil || text != qrPlaceholder {
		t.Fatal("closed pairing retained the QR or prompt")
	}
	long := pairingView{link: strings.Repeat("x", 5000)}
	if qr, text := long.qrDisplay(); qr != nil || !strings.Contains(text, "Copy pairing link") || !long.offersLink() {
		t.Fatal("unencodable invitation lost its manual fallback")
	}
}

func TestPairingCardFollowsAvailableActions(t *testing.T) {
	stopped := Snapshot{Phase: "stopped"}
	for _, tc := range []struct {
		name              string
		state             Snapshot
		canPair, canStart bool
		want              string
	}{
		{"refresh", stopped, false, false, "wait"},
		{"refresh complete", stopped, false, true, "Connection"},
		{"failed", Snapshot{Phase: "stopped", Failed: true, Message: pairingSaveFailure}, false, true, "retry"},
		{"checking settings", Snapshot{Phase: "starting"}, false, false, "wait"},
		{"stopping", Snapshot{Phase: "stopping"}, false, false, "wait"},
		{"closing", Snapshot{Phase: "ready"}, false, false, "wait"},
		{"removing", Snapshot{Phase: "ready", removing: "key"}, false, false, "Removing phone"},
		{"expired", Snapshot{Phase: "ready"}, true, false, qrPlaceholder},
		{"remote ready", Snapshot{Phase: "ready", Message: "LAN listener unavailable"}, true, false, qrPlaceholder},
	} {
		t.Run(tc.name, func(t *testing.T) {
			qr, hint := tc.state.pairingCard(tc.canPair, tc.canStart).qrDisplay()
			if qr != nil || !strings.Contains(hint, tc.want) || strings.Contains(hint, "Pair a phone") != tc.canPair ||
				strings.Contains(hint, "Start host") != tc.canStart {
				t.Fatalf("pairing card = %q", hint)
			}
		})
	}
	for _, request := range []Pending{{}, {ID: "a12"}, {ID: "a12", deciding: true}} {
		state := Snapshot{Phase: "ready", Link: "test-link", Pending: request}
		if view := state.pairingCard(!state.pairingBusy(), false); view != (pairingView{link: state.Link, pending: request}) {
			t.Fatal("idle guidance changed a live invitation's identity")
		}
	}
}

func TestPairingCardAfterSaveFollowingFailure(t *testing.T) {
	// Save replaces the footer with "Settings saved." but leaves the host
	// snapshot unchanged. The card must work without the old error in view.
	state := Snapshot{Phase: "stopped", Failed: true, Message: "Cannot listen on that port"}
	_, hint := state.pairingCard(false, true).qrDisplay()
	if !strings.Contains(hint, "settings") || !strings.Contains(hint, "Start host") || strings.Contains(hint, "error") {
		t.Fatalf("after Save, pairing card = %q", hint)
	}
}
