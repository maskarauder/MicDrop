// SPDX-License-Identifier: MPL-2.0
//go:build windows || (darwin && arm64) || (linux && amd64)

package desktop

import (
	"strings"
	"testing"
)

func TestNetworkChoicesRecoverWithoutChangingDraft(t *testing.T) {
	old := Network{"Wi-Fi", "192.168.1.8"}
	ethernet := Network{"Ethernet", old.Address}
	first := Network{"Wi-Fi", "192.168.1.9"}
	second := Network{"Wi-Fi", "192.168.1.10"}
	shown := Defaults()
	u := desktopWindow{settings: Defaults()}
	check := func(want Network, prompt string, current ...Network) {
		t.Helper()
		labels, index := u.networkChoices(shown, current)
		if len(u.networks) != len(labels) || index < 0 || index >= len(labels) ||
			u.networks[index] != want || !strings.Contains(labels[index], prompt) ||
			strings.Contains(labels[index], "Saved") || !u.settings.Equal(Defaults()) {
			t.Fatalf("refresh selected %d from %v (%v), want %+v with %q", index, u.networks, labels, want, prompt)
		}
		for i, n := range current {
			if u.networks[i+1] != n || labels[i+1] != n.Label() {
				t.Fatalf("lost choice %v on refresh", n)
			}
		}
	}
	check(Network{}, "Refresh network")
	check(Network{}, "Choose your home LAN adapter", first)
	shown.Interface, shown.AddressHint = old.Interface, old.Address
	check(old, "Refresh network — Wi-Fi", ethernet)
	check(old, "Choose a LAN address for Wi-Fi", ethernet, first, second)
	check(first, first.Label(), ethernet, first)
	check(old, old.Label(), first, old, second)
}
