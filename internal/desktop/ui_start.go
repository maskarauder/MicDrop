// SPDX-License-Identifier: MPL-2.0
//go:build windows || (darwin && arm64) || (linux && amd64)

package desktop

import (
	"errors"
	"fmt"
)

type startAction uint8

const (
	noStart startAction = iota
	startNow
	startAtSignIn
)

// Both actions save the draft. Catch invalid choices before replacing
// the saved profile. The host still resolves addresses, devices and the
// default output from a fresh inventory, which can change after Refresh.
func (s Settings) validateStart() error {
	if s.Interface == "" {
		return errors.New("In Connection, choose your LAN adapter. If none is listed, connect to Wi-Fi or Ethernet and click Refresh network.")
	}
	if s.feedbackLoop(s.CaptureDevice) {
		return errors.New("To avoid a feedback loop, choose different devices in Audio for Desktop audio source and Phone microphone destination. For listening only, set the destination to Disabled.")
	}
	return nil
}

func (u *desktopWindow) changeStartup(enable bool) error {
	if !enable {
		// The user can uncheck a pending request without changing the OS setting.
		if u.pendingStart == startAtSignIn {
			u.cancelStart()
			return nil
		}
		// Disabling must work even if the saved profile is unusable.
		return u.applyStartup(false)
	}
	if u.busy || u.controller.Snapshot().Phase != "stopped" {
		u.setStartupChecked(false)
		return errors.New("stop the host and save its settings before enabling startup")
	}
	if err := u.checkStart(startAtSignIn); err != nil {
		u.setStartupChecked(false)
		return err
	}
	return nil
}

func (u *desktopWindow) cancelStart() {
	if u.pendingStart == startAtSignIn && !u.destroyed {
		u.setStartupChecked(false)
	}
	u.pendingStart = noStart
}

func (u *desktopWindow) showStartCheck(state *Snapshot) {
	switch u.pendingStart {
	case startNow:
		state.Phase, state.Status = "starting", "Checking devices…"
	case startAtSignIn:
		state.Phase, state.Status = "starting", "Checking sign-in settings…"
	}
}

func (u *desktopWindow) applyStartup(enable bool) error {
	if err := setStartup(enable); err != nil {
		actual, _ := startupEnabled()
		u.setStartupChecked(actual)
		return err
	}
	u.setStartupChecked(enable)
	return nil
}

func (u *desktopWindow) checkStart(action startAction) error {
	s, err := u.preferences()
	if err != nil {
		return err
	}
	if err := s.validateStart(); err != nil {
		return err
	}
	if err := u.validateRemote(s); err != nil {
		return err
	}
	// The user may have plugged in a cable, changed the system default
	// or lost the adapter since Refresh. Keep enumeration off the UI thread.
	u.pendingStart = action
	u.work(func() uiResult {
		return u.backend.checkRoutes(s)
	})
	return nil
}

func (b Backend) networks() ([]Network, error) {
	if b.Networks != nil {
		return b.Networks()
	}
	return Networks()
}

func (b Backend) checkRoutes(s Settings) uiResult {
	r := uiResult{start: true, shown: s}
	networks, err := b.networks()
	if err != nil {
		r.err = errors.New("Could not check network adapters. In Connection, click Refresh network and try again.")
		return r
	}
	network, err := ResolveNetwork(s, networks)
	if err != nil {
		r.err = err
		return r
	}
	devices, err := b.Devices()
	if err != nil {
		r.err = errors.New("Could not check audio devices. In Audio, click Refresh devices and try again.")
		return r
	}
	for _, device := range devices {
		if s.CaptureDevice == "" && device.Default && s.feedbackLoop(device.ID) {
			r.err = errors.New("The default output is also the phone microphone destination. In Audio, click Refresh devices and choose separate devices to avoid a feedback loop. For listening only, set the destination to Disabled.")
			return r
		}
	}
	if err := ValidateDevices(s, devices); err != nil {
		r.err = fmt.Errorf("In Audio, click Refresh devices and check your choices. %w", err)
		return r
	}
	// A DHCP change can leave the old address ambiguous at the next
	// start. Keep the resolved address on the selected adapter only.
	r.shown.AddressHint = network.Address
	r.networks, r.devices = networks, devices
	return r
}

func (u *desktopWindow) finishStart(r uiResult) error {
	action := u.pendingStart
	if action == noStart || u.closing || u.destroyed || u.controller.Snapshot().Phase != "stopped" {
		u.cancelStart()
		return nil
	}
	if r.err != nil {
		u.cancelStart()
		return r.err
	}
	// Offline Mute and Deafen can still change while the check runs.
	s := r.shown
	s.DeviceAudio = u.settings.Clone().DeviceAudio
	if err := u.commitPreferences(s); err != nil {
		u.cancelStart()
		return err
	}
	// A returned device may still be labelled unavailable. Show the
	// inventory we checked, keeping the selected IDs and system default.
	u.inventory(r)
	u.pendingStart = noStart
	if action == startAtSignIn {
		if err := u.applyStartup(true); err != nil {
			return fmt.Errorf("Settings saved, but MicDrop could not update the sign-in preference. %w", err)
		}
		return nil
	}
	return u.controller.Start(u.settings)
}
