// SPDX-License-Identifier: MPL-2.0
//go:build windows || (darwin && arm64) || (linux && amd64)

package desktop

import (
	"errors"

	"github.com/maskarauder/MicDrop/internal/i18n"
)

type uiResult struct {
	devices      []AudioDevice
	networks     []Network
	remote       string
	err          error
	refresh      bool
	start        bool
	forgotRemote bool
	message      string
	// Keep the draft the user saw when Refresh or Start began.
	shown Settings
}

const forgetRemotePrompt = "Remove remote configuration and switch the saved host to LAN only? Phones stay paired. To use remote access again, import a config and enable remote connections."

func forgetRemotePromptText() string { return i18n.T("connection.forget_prompt") }

func (u *desktopWindow) forgetRemote() uiResult {
	if err := u.backend.ForgetRemote(); err != nil {
		return uiResult{err: err}
	}
	return uiResult{forgotRemote: true, message: i18n.T("connection.remote_removed")}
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
		return errors.New(i18n.T("connection.remote_save_failed"))
	}
	u.settings = next
	return nil
}

// Windows also reads the draft to decide whether to resume the host after
// an update. Only an action that saves the draft should change the footer.
func (u *desktopWindow) preferencesForSave() (Settings, error) {
	s, err := u.preferences()
	if err != nil {
		u.setSaveMessage(i18n.T("errors.not_saved"))
	}
	return s, err
}

func (u *desktopWindow) save() error {
	s, err := u.preferencesForSave()
	if err != nil {
		return err
	}
	return u.commitPreferences(s)
}

// The dialog gives the details. Keep the outcome of the latest save in
// the footer after it closes, including saves during Start and sign-in.
func (u *desktopWindow) commitPreferences(s Settings) error {
	if err := u.saveSettings(s); err != nil {
		u.setSaveMessage(i18n.T("errors.not_saved"))
		return err
	}
	u.setSaveMessage(s.savedMessage())
	return nil
}

// Save accepts unfinished settings. Only two matching explicit IDs are
// guaranteed to conflict. The default output can change before Start.
func (s Settings) savedMessage() string {
	if s.feedbackLoop(s.CaptureDevice) {
		return i18n.T("errors.saved_feedback")
	}
	return i18n.T("errors.saved")
}

// Both Start and enabling startup save the draft. Check the local import
// first, without contacting the server or exposing the underlying error.
func (u *desktopWindow) validateRemote(s Settings) error {
	if s.Remote {
		if _, err := u.backend.RemoteStatus(); err != nil {
			return errors.New(i18n.T("connection.remote_unavailable"))
		}
	}
	return nil
}
