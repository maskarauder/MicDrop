// SPDX-License-Identifier: MPL-2.0
//go:build windows || (darwin && arm64) || (linux && amd64)

package desktop

import "errors"

// Start saves the draft. Catch choices that cannot work before replacing
// the saved profile. The host still resolves addresses, devices and the
// default output from a fresh inventory, which can change after Refresh.
func (s Settings) validateManualStart() error {
	if s.Interface == "" {
		return errors.New("In Connection, choose your LAN adapter. If none is listed, connect to Wi-Fi or Ethernet and click Refresh network.")
	}
	if s.feedbackLoop(s.CaptureDevice) {
		return errors.New("To avoid a feedback loop, choose different devices in Audio for Desktop audio source and Phone microphone destination. For listening only, set the destination to Disabled.")
	}
	return nil
}

func (u *desktopWindow) startHost() error {
	s, err := u.preferences()
	if err != nil {
		return err
	}
	if err := s.validateManualStart(); err != nil {
		return err
	}
	if err := u.validateRemote(s); err != nil {
		return err
	}
	if err := u.commitPreferences(s); err != nil {
		return err
	}
	return u.controller.Start(u.settings)
}
