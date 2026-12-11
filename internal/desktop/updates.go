// SPDX-License-Identifier: MPL-2.0

package desktop

import (
	"context"
	"sync"
	"time"

	"github.com/maskarauder/MicDrop/internal/updater"
	"github.com/maskarauder/MicDrop/internal/version"
)

const updateBannerHeight = 44

var updateAutoCheckDelay = 2 * time.Second

// UpdateSnapshot describes the desktop updater's UI state for the top banner
// and Options page controls.
type UpdateSnapshot struct {
	Available     *updater.Release
	Checking      bool
	Installing    bool
	BannerVisible bool
	BannerText    string
	ActionLabel   string
	StatusText    string
	CanInstall    bool
}

type updateManager struct {
	mu           sync.Mutex
	backend      Backend
	ctx          context.Context
	cancel       context.CancelFunc
	currentVer   string
	available    *updater.Release
	checking     bool
	installing   bool
	dismissed    bool
	progressText string
	statusText   string
	notifiedVer  string
	pendingNote  *Notice
	pendingErr   error
	wake         func()
}

func newUpdateManager(backend Backend) *updateManager {
	ctx, cancel := context.WithCancel(context.Background())
	cur := version.Current().Version
	return &updateManager{
		backend:    backend,
		ctx:        ctx,
		cancel:     cancel,
		currentVer: cur,
		statusText: "Current version: " + cur,
	}
}

func (m *updateManager) SetWake(fn func()) {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.wake = fn
	m.mu.Unlock()
}

func (m *updateManager) notifyWake() {
	if m == nil {
		return
	}
	m.mu.Lock()
	fn := m.wake
	m.mu.Unlock()
	if fn != nil {
		fn()
	}
}

func (m *updateManager) Close() {
	if m != nil && m.cancel != nil {
		m.cancel()
	}
}

// StartAutoCheck schedules a non-blocking startup check when enabled and wired.
func (m *updateManager) StartAutoCheck(enabled bool, delay time.Duration) {
	if m == nil || !enabled || m.backend.CheckUpdate == nil {
		return
	}
	go func() {
		if delay > 0 {
			timer := time.NewTimer(delay)
			select {
			case <-timer.C:
			case <-m.ctx.Done():
				timer.Stop()
				return
			}
		}
		m.runCheck(false)
	}()
}

// CheckNow triggers an immediate manual update check.
func (m *updateManager) CheckNow() {
	if m == nil {
		return
	}
	if m.backend.CheckUpdate == nil {
		m.mu.Lock()
		m.statusText = "Update checks are unavailable in this build."
		m.mu.Unlock()
		m.notifyWake()
		return
	}
	go m.runCheck(true)
}

func (m *updateManager) runCheck(manual bool) {
	m.mu.Lock()
	if m.checking || m.installing || m.ctx.Err() != nil {
		m.mu.Unlock()
		return
	}
	m.checking = true
	if manual {
		m.statusText = "Checking for updates…"
	}
	checkFn := m.backend.CheckUpdate
	ctx := m.ctx
	m.mu.Unlock()
	m.notifyWake()

	rel, err := checkFn(ctx, manual)

	m.mu.Lock()
	m.checking = false
	if ctx.Err() != nil {
		m.mu.Unlock()
		return
	}
	if err != nil {
		if manual {
			m.statusText = "Update check failed: " + err.Error()
		}
		m.mu.Unlock()
		m.notifyWake()
		return
	}
	if rel == nil {
		if manual {
			m.available = nil
			m.dismissed = false
			m.statusText = "MicDrop " + m.currentVer + " is up to date."
		}
		m.mu.Unlock()
		m.notifyWake()
		return
	}
	copied := *rel
	prevVer := ""
	if m.available != nil {
		prevVer = m.available.Version
	}
	m.available = &copied
	if manual || copied.Version != prevVer {
		m.dismissed = false
	}
	m.statusText = "MicDrop " + copied.Version + " is available."
	if copied.Version != m.notifiedVer {
		m.notifiedVer = copied.Version
		body := "Open MicDrop to download the update."
		if m.canInstallLocked(&copied) {
			body = "Open MicDrop to install the update."
		}
		m.pendingNote = &Notice{
			Title:   "MicDrop " + copied.Version + " is available",
			Message: body,
		}
	}
	m.mu.Unlock()
	m.notifyWake()
}

// Dismiss hides the top update banner for the remainder of this session.
func (m *updateManager) Dismiss() {
	if m == nil {
		return
	}
	m.mu.Lock()
	if !m.installing {
		m.dismissed = true
	}
	m.mu.Unlock()
	m.notifyWake()
}

// StartInstall downloads, verifies, and launches the platform installer in the background.
// If the installer does not start (a failed download, check or launch) and the manager is not
// closing, resume runs once after the error is recorded, so a caller that stopped the host for
// the install can start it again. resume may be nil.
func (m *updateManager) StartInstall(rel updater.Release, resume func()) {
	if m == nil || m.backend.InstallUpdate == nil {
		return
	}
	m.mu.Lock()
	if m.installing || m.ctx.Err() != nil {
		m.mu.Unlock()
		return
	}
	m.installing = true
	m.dismissed = false
	m.progressText = "Downloading MicDrop " + rel.Version + "…"
	m.statusText = m.progressText
	installFn := m.backend.InstallUpdate
	ctx := m.ctx
	m.mu.Unlock()
	m.notifyWake()

	go func() {
		err := installFn(ctx, rel, func(stage string) {
			m.mu.Lock()
			changed := false
			if m.installing && stage != "" {
				m.progressText = stage
				m.statusText = stage
				changed = true
			}
			m.mu.Unlock()
			if changed {
				m.notifyWake()
			}
		})
		m.mu.Lock()
		m.installing = false
		m.progressText = ""
		if ctx.Err() != nil {
			m.mu.Unlock()
			return
		}
		if err != nil {
			m.statusText = "Update failed: " + err.Error()
			m.pendingErr = err
		} else {
			m.statusText = "Installer started for MicDrop " + rel.Version + "."
		}
		m.mu.Unlock()
		m.notifyWake()
		if err != nil && resume != nil {
			resume()
		}
	}()
}

func (m *updateManager) canInstallLocked(rel *updater.Release) bool {
	return m.backend.CanInstall && m.backend.InstallUpdate != nil && rel != nil && rel.AssetURL != "" && rel.AssetSHA256 != ""
}

func (m *updateManager) Snapshot() UpdateSnapshot {
	if m == nil {
		return UpdateSnapshot{}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	snap := UpdateSnapshot{
		Checking:   m.checking,
		Installing: m.installing,
		StatusText: m.statusText,
		CanInstall: m.canInstallLocked(m.available),
	}
	if m.available != nil {
		copied := *m.available
		snap.Available = &copied
		snap.BannerVisible = !m.dismissed
		if m.installing && m.progressText != "" {
			snap.BannerText = m.progressText
		} else {
			snap.BannerText = "MicDrop " + copied.Version + " is available."
		}
		if snap.CanInstall {
			snap.ActionLabel = "Install update"
		} else {
			snap.ActionLabel = "Download update"
		}
	}
	return snap
}

func (m *updateManager) TakeNotice() *Notice {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	n := m.pendingNote
	m.pendingNote = nil
	return n
}

func (m *updateManager) TakeError() error {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	err := m.pendingErr
	m.pendingErr = nil
	return err
}
