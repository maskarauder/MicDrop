// SPDX-License-Identifier: MPL-2.0
//go:build windows || (darwin && arm64) || (linux && amd64)

package desktop

import (
	"strings"
	"testing"
)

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
