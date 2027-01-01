// SPDX-License-Identifier: MPL-2.0
//go:build windows || (darwin && arm64) || (linux && amd64)

package desktop

import (
	"context"
	"errors"
	"fmt"

	"github.com/maskarauder/MicDrop/internal/i18n"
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
		return errors.New(i18n.T("errors.validate_start_lan"))
	}
	if s.feedbackLoop(s.CaptureDevice) {
		return errors.New(i18n.T("errors.validate_start_feedback"))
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
		return errors.New(i18n.T("errors.stop_before_startup"))
	}
	if err := u.checkStart(startAtSignIn); err != nil {
		u.setStartupChecked(false)
		return err
	}
	return nil
}

func (u *desktopWindow) cancelStart() {
	if u.cancelRouteCheck != nil {
		u.cancelRouteCheck()
		u.cancelRouteCheck = nil
	}
	if u.pendingStart == startAtSignIn && !u.closing && !u.destroyed {
		u.setStartupChecked(false)
	}
	u.pendingStart = noStart
}

func (u *desktopWindow) showStartCheck(state *Snapshot) {
	switch u.pendingStart {
	case startNow:
		state.Phase, state.Status = "starting", i18n.T("status.checking_devices")
	case startAtSignIn:
		state.Phase, state.Status = "starting", i18n.T("status.checking_signin")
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
	u.beginRouteCheck(action, s)
	return nil
}

// Keep enumeration off the UI thread. The worker gets a separate cancellation
// signal since only the UI thread may read or change the pending action.
func (u *desktopWindow) beginRouteCheck(action startAction, s Settings) {
	ctx, cancel := context.WithCancel(context.Background())
	u.pendingStart, u.cancelRouteCheck = action, cancel
	backend := u.backend
	u.work(func() uiResult {
		defer cancel()
		return backend.checkRoutes(ctx, s)
	})
}

func (b Backend) networks() ([]Network, error) {
	if b.Networks != nil {
		return b.Networks()
	}
	return Networks()
}

func (b Backend) checkRoutes(ctx context.Context, s Settings) uiResult {
	r := uiResult{start: true, shown: s}
	if r.err = ctx.Err(); r.err != nil {
		return r
	}
	networks, err := b.networks()
	// A synchronous inventory may finish after Stop. Don't keep Start
	// and Save disabled for a second native call in that case.
	if r.err = ctx.Err(); r.err != nil {
		return r
	}
	if err != nil {
		r.err = errors.New(i18n.T("errors.check_networks_failed"))
		return r
	}
	network, err := ResolveNetwork(s, networks)
	if err != nil {
		r.err = err
		return r
	}
	devices, err := b.Devices()
	if err != nil {
		r.err = errors.New(i18n.T("errors.check_devices_failed"))
		return r
	}
	for _, device := range devices {
		if s.CaptureDevice == "" && device.Default && s.feedbackLoop(device.ID) {
			r.err = errors.New(i18n.T("errors.default_feedback"))
			return r
		}
	}
	if err := ValidateDevices(s, devices); err != nil {
		r.err = fmt.Errorf("%s %w", i18n.T("errors.refresh_audio_prefix"), err)
		return r
	}
	// A DHCP change can leave the old address ambiguous at the next
	// start. Keep the resolved address on the selected adapter only.
	r.shown.AddressHint = network.Address
	r.networks, r.devices = networks, devices
	return r
}

func (u *desktopWindow) finishStart(r uiResult) error {
	u.cancelRouteCheck = nil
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
			return fmt.Errorf("%s %w", i18n.T("errors.startup_save_failed"), err)
		}
		return nil
	}
	return u.controller.Start(u.settings)
}
