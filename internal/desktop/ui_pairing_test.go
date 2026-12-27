// SPDX-License-Identifier: MPL-2.0
//go:build windows || (darwin && arm64) || (linux && amd64)

package desktop

import "testing"

func TestPairingViewActionsTrackWhatWasShown(t *testing.T) {
	first := Pending{ID: "first", Name: "First phone", Key: "key-a"}
	shown := pairingView{link: "first-link", pending: first}
	for _, tc := range []struct {
		name             string
		state            Snapshot
		copyOK, decideOK bool
	}{
		{"same invitation", Snapshot{Link: "first-link", Pending: first, Revision: 42}, true, true},
		{"closed or expired", Snapshot{}, false, false},
		{"new invitation", Snapshot{Link: "second-link", Pending: first}, false, false},
		{"request cleared", Snapshot{Link: "first-link"}, true, false},
		{"different phone", Snapshot{Link: "first-link", Pending: Pending{ID: "first", Name: "First phone", Key: "key-b"}}, true, false},
		{"changed name", Snapshot{Link: "first-link", Pending: Pending{ID: "first", Name: "Other phone", Key: "key-a"}}, true, false},
		{"new request", Snapshot{Link: "first-link", Pending: Pending{ID: "second", Name: "First phone", Key: "key-a"}}, true, false},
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
