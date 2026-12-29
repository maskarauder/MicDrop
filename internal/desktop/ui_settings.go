// SPDX-License-Identifier: MPL-2.0
//go:build windows || (darwin && arm64) || (linux && amd64)

package desktop

import (
	"errors"
	"fmt"
)

type uiResult struct {
	devices      []AudioDevice
	networks     []Network
	remote       string
	err          error
	refresh      bool
	forgotRemote bool
	message      string
	// shown holds the choices on screen when a refresh began, saved or not,
	// for the refreshed lists to select again.
	shown Settings
}

const forgetRemotePrompt = "Remove remote configuration and switch the saved host to LAN only? Phones stay paired. To use remote access again, import a config and enable remote connections."

func (u *desktopWindow) forgetRemote() uiResult {
	if err := u.backend.ForgetRemote(); err != nil {
		return uiResult{err: err}
	}
	return uiResult{forgotRemote: true, message: "Remote config removed. The host will use LAN only."}
}

// Finish on the UI thread. Mute and Deafen can still change while Forget
// runs. Use the latest saved settings, leaving unrelated form edits alone.
func (u *desktopWindow) disableRemote() error {
	if !u.settings.Remote {
		return nil
	}
	next := u.settings
	next.Remote = false
	if err := SaveSettings(u.directory, next); err != nil {
		return errors.New("Remote config removed. Could not save LAN-only mode. Check storage, then choose Save settings before quitting.")
	}
	u.settings = next
	return nil
}

func (u *desktopWindow) save() error {
	s, err := u.preferences()
	if err != nil {
		return err
	}
	return u.commitPreferences(s)
}

// Save accepts unfinished settings. Only two matching explicit IDs are
// guaranteed to conflict. The default output can change before Start.
func (s Settings) savedMessage() string {
	if s.feedbackLoop(s.CaptureDevice) {
		return "Settings saved. Choose different devices in Audio before starting the host."
	}
	return "Settings saved."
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
