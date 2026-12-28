// SPDX-License-Identifier: MPL-2.0
//go:build windows || (darwin && arm64) || (linux && amd64)

package desktop

import (
	"errors"
	"fmt"
)

func (u *desktopWindow) save() error {
	s, err := u.preferences()
	if err != nil {
		return err
	}
	return u.commitPreferences(s)
}

// Enabling startup saves the entire draft. Check it before replacing the
// previous profile or changing the user's automatic update preference.
func (u *desktopWindow) saveForStartup() error {
	s, err := u.preferences()
	if err != nil {
		return err
	}
	networks, err := Networks()
	if err != nil {
		return err
	}
	if err := u.validateStartup(s, networks); err != nil {
		return err
	}
	return u.commitPreferences(s)
}

func (u *desktopWindow) validateStartup(s Settings, networks []Network) error {
	if _, err := ResolveNetwork(s, networks); err != nil {
		return err
	}
	// Use the inventory displayed by Refresh devices. Native enumeration
	// stays off the UI thread and the host checks again at actual startup.
	if err := ValidateDevices(s, u.devices); err != nil {
		return fmt.Errorf("cannot enable startup because %w. Check Audio → Refresh devices", err)
	}
	return u.validateRemote(s)
}

// Both Start and enabling startup save the draft. Check the local import
// first, without contacting the server or exposing the underlying error.
func (u *desktopWindow) validateRemote(s Settings) error {
	if s.Remote {
		if _, err := u.backend.RemoteStatus(); err != nil {
			return errors.New("Remote config unavailable. In Connection, choose “Import remote config…” or turn off “Enable remote connections” for LAN only.")
		}
	}
	return nil
}
