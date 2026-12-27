// SPDX-License-Identifier: MPL-2.0
//go:build windows || (darwin && arm64) || (linux && amd64)

package desktop

func (u *desktopWindow) save() error {
	s, err := u.preferences()
	if err != nil {
		return err
	}
	return u.commitPreferences(s)
}

// Check the adapter in the draft before replacing the saved profile.
// A missing or ambiguous adapter prevents enabling startup.
func (u *desktopWindow) saveForStartup() error {
	s, err := u.preferences()
	if err != nil {
		return err
	}
	networks, err := Networks()
	if err != nil {
		return err
	}
	if _, err := ResolveNetwork(s, networks); err != nil {
		return err
	}
	return u.commitPreferences(s)
}
