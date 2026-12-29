// SPDX-License-Identifier: MPL-2.0
//go:build windows || (darwin && arm64) || (linux && amd64)

package desktop

// Row zero leaves the adapter unset. Keep a draft's original adapter and
// address on a separate row if Refresh cannot resolve them unambiguously.
func (u *desktopWindow) networkChoices(shown Settings, networks []Network) ([]string, int) {
	u.networks = append([]Network{{}}, networks...)
	labels := []string{"Choose your home LAN adapter"}
	if len(networks) == 0 {
		labels[0] = "No LAN address found — connect and click Refresh network"
	}
	selection := 0
	resolved, err := ResolveNetwork(shown, networks)
	adapterPresent := false
	for i, n := range networks {
		labels = append(labels, n.Label())
		if n.Interface == shown.Interface {
			adapterPresent = true
		}
		if err == nil && n == resolved {
			selection = i + 1
		}
	}
	if shown.Interface != "" && err != nil {
		prompt := "Adapter unavailable. Click Refresh network — " + shown.Interface
		if adapterPresent {
			prompt = "Choose a LAN address for " + shown.Interface
		}
		u.networks = append(u.networks, Network{shown.Interface, shown.AddressHint})
		selection = len(labels)
		labels = append(labels, prompt)
	}
	return labels, selection
}
