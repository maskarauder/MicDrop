// SPDX-License-Identifier: MPL-2.0
//go:build windows || (darwin && arm64) || (linux && amd64)

package desktop

import "errors"

type uiResult struct {
	devices      []AudioDevice
	networks     []Network
	remote       string
	err          error
	refresh      bool
	start        startAction
	forgotRemote bool
	message      string
	// Keep the draft the user saw when Refresh or Start began.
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
