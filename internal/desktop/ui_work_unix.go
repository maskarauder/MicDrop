// SPDX-License-Identifier: MPL-2.0
//go:build (darwin && arm64) || (linux && amd64)

package desktop

func (u *desktopWindow) setSaveMessage(message string) {
	uiSetText(idMessage, message)
}

func (u *desktopWindow) saveSettings(s Settings) error {
	if err := SaveSettings(u.directory, s); err != nil {
		return err
	}
	u.settings = s
	u.updates.SetAutoCheck(s.CheckUpdates)
	return nil
}

func (u *desktopWindow) work(fn func() uiResult) {
	// Start and sign-in only check routes in the worker. Their settings
	// are committed by finishStart on this thread, unless we're closing.
	u.runWork(u.pendingStart != noStart, fn)
}

func (u *desktopWindow) runWork(checkingInventory bool, fn func() uiResult) {
	if u.busy || u.closing {
		return
	}
	// Remember the job even if Stop clears pendingStart before Quit.
	u.busy, u.checkingInventory = true, checkingInventory
	u.tick()
	if u.destroyed {
		return
	}
	go func() {
		result := fn()
		select {
		case u.jobs <- result:
			// Device checks may outlive the window. Leave their results to
			// the regular UI tick rather than calling GTK or AppKit late.
			if !checkingInventory {
				wakeAfterWork()
			}
		case <-u.closed:
		}
	}()
}

func (u *desktopWindow) refresh() {
	if u.busy {
		return
	}
	// Keep the user's choices on screen while refreshing device inventories,
	// but not as settings: u.settings stays what was saved, because Mute and
	// Deafen save it along with the phone's audio.
	shown := u.inventorySettings()
	u.runWork(true, func() uiResult {
		devices, err := u.backend.Devices()
		select {
		case <-u.closed:
			return uiResult{}
		default:
		}
		networks, netErr := u.backend.networks()
		if err == nil {
			err = netErr
		}
		remote, _ := u.backend.RemoteStatus()
		return uiResult{devices: devices, networks: networks, remote: remote, err: err, refresh: true, shown: shown}
	})
}

// Check the real host before showing a pending Start as "starting".
// Quit must still wait for host shutdown and any Import or Forget.
func (u *desktopWindow) readyToQuit(state Snapshot) bool {
	return u.closing && state.Phase == "stopped" && (!u.busy || u.checkingInventory)
}
