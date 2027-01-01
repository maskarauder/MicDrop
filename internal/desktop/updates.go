// SPDX-License-Identifier: MPL-2.0

package desktop

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/maskarauder/MicDrop/internal/i18n"
	"github.com/maskarauder/MicDrop/internal/updater"
	"github.com/maskarauder/MicDrop/internal/version"
)

const updateBannerHeight = 44

var updateAutoCheckDelay = 2 * time.Second

// updateRecheckInterval is how often a running host asks whether an automatic
// check is due. The updater spaces the checks themselves 24 hours apart, so
// asking is cheap, and a check that came due while the computer slept runs
// soon after it wakes.
const updateRecheckInterval = time.Hour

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

// A check can replace even a same-version installer between a redraw and
// a click. Keep only the release and action, independent of check progress.
type updateOffer struct {
	release    updater.Release
	canInstall bool
}

func (s UpdateSnapshot) offer() updateOffer {
	if !s.BannerVisible || s.Available == nil {
		return updateOffer{}
	}
	return updateOffer{release: *s.Available, canInstall: s.CanInstall}
}

func (shown updateOffer) matches(s UpdateSnapshot) bool {
	return shown.release.Version != "" && !s.Installing && shown == s.offer()
}

type updateManager struct {
	mu            sync.Mutex
	backend       Backend
	ctx           context.Context
	cancel        context.CancelFunc
	currentVer    string
	available     *updater.Release
	checking      bool
	manualWanted  bool // A manual click joined the current automatic check.
	reopenOffer   bool // Check for updates was pressed more recently than Later.
	installing    bool
	installs      uint64 // Installs begun so far.
	checkStart    uint64 // Value of installs when the in-flight check began.
	dismissed     bool
	progressText  string
	statusText    string
	notifiedVer   string
	pendingNote   *Notice
	pendingErr    error
	wake          func()
	autoCheck     bool
	autoCancel    context.CancelFunc // Only the current automatic check, never an install or a manual check.
	abandonedAuto bool               // A cancelled automatic answer was discarded before it could be shown.
	autoRunning   bool
	autoKick      chan struct{}
	recheck       time.Duration
}

func newUpdateManager(backend Backend) *updateManager {
	ctx, cancel := context.WithCancel(context.Background())
	cur := version.Current().Version
	return &updateManager{
		backend:    backend,
		ctx:        ctx,
		cancel:     cancel,
		currentVer: cur,
		statusText: i18n.Tf("update.current_version", "version", cur),
		autoKick:   make(chan struct{}, 1),
		recheck:    updateRecheckInterval,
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

// StartAutoCheck schedules non-blocking automatic checks when wired: one after
// delay, then again whenever one is due while the host keeps running. enabled
// is the saved preference; SetAutoCheck applies a later change.
func (m *updateManager) StartAutoCheck(enabled bool, delay time.Duration) {
	if m == nil || m.backend.CheckUpdate == nil {
		return
	}
	m.mu.Lock()
	if m.autoRunning {
		m.mu.Unlock()
		m.SetAutoCheck(enabled)
		return
	}
	m.autoRunning = true
	m.autoCheck = enabled
	every := m.recheck
	m.mu.Unlock()
	go func() {
		wait := delay
		for {
			timer := time.NewTimer(wait)
			select {
			case <-timer.C:
			case <-m.autoKick:
				timer.Stop()
			case <-m.ctx.Done():
				timer.Stop()
				return
			}
			m.runCheck(false)
			wait = every
		}
	}()
}

// SetAutoCheck applies the saved "Check for updates automatically" preference
// to a running host. Turning it off cancels an automatic check in progress.
// Turning it on checks right away if a check is due.
func (m *updateManager) SetAutoCheck(enabled bool) {
	if m == nil {
		return
	}
	m.mu.Lock()
	kick := enabled && !m.autoCheck && m.autoRunning
	retry := kick && m.abandonedAuto
	m.autoCheck = enabled
	if !enabled && m.autoCancel != nil {
		m.autoCancel()
	}
	var check func()
	if retry && !m.checking && !m.installing && m.ctx.Err() == nil {
		m.abandonedAuto = false
		check = m.prepareAutoRetryLocked()
	}
	m.mu.Unlock()
	if check != nil {
		go check()
		return
	}
	if kick {
		select {
		case m.autoKick <- struct{}{}:
		default:
		}
	}
}

// CheckNow triggers an immediate manual update check.
func (m *updateManager) CheckNow() {
	if m == nil {
		return
	}
	if m.backend.CheckUpdate == nil {
		m.mu.Lock()
		m.statusText = i18n.T("update.unavailable")
		m.mu.Unlock()
		m.notifyWake()
		return
	}
	// Register the click before returning to the window. Later can be
	// pressed before the worker starts, and its newer choice should win.
	if check := m.beginCheck(true); check != nil {
		go check()
	}
}

func (m *updateManager) runCheck(manual bool) {
	if check := m.beginCheck(manual); check != nil {
		check()
	}
}

func (m *updateManager) beginCheck(manual bool) func() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.installing || m.ctx.Err() != nil || (!manual && !m.autoCheck) {
		return nil
	}
	// Setup may have already finished while an older check drains.
	// That check cannot answer a click or replace the install status.
	if m.checking && m.checkStart != m.installs {
		return nil
	}
	if manual {
		m.reopenOffer = true
		m.statusText = i18n.T("update.checking")
	}
	if m.checking {
		// Check for updates can still be enabled until the next redraw.
		if manual && m.autoCancel != nil {
			m.manualWanted = true
		}
		return nil
	}
	return m.prepareCheckLocked(manual)
}

// Reserve the check under mu. Run the returned worker after releasing it.
func (m *updateManager) prepareCheckLocked(manual bool) func() {
	return m.prepareCheckKindLocked(manual, manual)
}

// The discarded automatic answer may already have recorded the 24-hour
// throttle. Ask again as a bypass, but keep automatic cancellation and quiet
// error handling so another opt-out still wins.
func (m *updateManager) prepareAutoRetryLocked() func() {
	return m.prepareCheckKindLocked(false, true)
}

func (m *updateManager) prepareCheckKindLocked(manual, bypassThrottle bool) func() {
	m.checking = true
	m.checkStart = m.installs
	ctx := m.ctx
	if !manual {
		ctx, cancel := context.WithCancel(ctx)
		m.autoCancel = cancel
		return func() {
			defer cancel()
			m.check(ctx, false, bypassThrottle)
		}
	}
	return func() { m.check(ctx, true, true) }
}

func (m *updateManager) check(ctx context.Context, manual, bypassThrottle bool) {
	m.notifyWake()
	rel, err := m.backend.CheckUpdate(ctx, bypassThrottle)

	m.mu.Lock()
	m.checking = false
	m.autoCancel = nil
	joined := m.manualWanted
	m.manualWanted = false
	if m.ctx.Err() != nil {
		m.mu.Unlock()
		return
	}
	if m.installs != m.checkStart {
		// Only a check started after a confirmed install can replace
		// the banner and status showing its progress or outcome.
		m.mu.Unlock()
		m.notifyWake()
		return
	}
	if ctx.Err() != nil {
		// A complete answer can race with opt-out. Never announce a
		// new offer from it, but retire one it shows is no longer valid.
		if err == nil && m.available != nil && (rel == nil || *rel != *m.available) {
			m.available = nil
			m.pendingNote = nil
			m.dismissed = false
			if !joined {
				m.statusText = i18n.Tf("update.current_version", "version", m.currentVer)
			}
		}
	}
	// Share an actual response. A skipped or canceled automatic check
	// cannot answer the click, so run just one independent manual check.
	if joined && (ctx.Err() != nil || errors.Is(err, updater.ErrCheckSkipped)) {
		m.abandonedAuto = false
		check := m.prepareCheckLocked(true)
		m.mu.Unlock()
		check()
		return
	}
	if ctx.Err() != nil {
		if !manual {
			m.abandonedAuto = true
			if m.autoCheck && m.autoRunning && !m.installing && m.ctx.Err() == nil {
				m.abandonedAuto = false
				check := m.prepareAutoRetryLocked()
				m.mu.Unlock()
				check()
				return
			}
		}
		m.mu.Unlock()
		m.notifyWake()
		return
	}
	if !errors.Is(err, updater.ErrCheckSkipped) {
		m.abandonedAuto = false
	}
	manual = manual || joined
	if err != nil {
		if manual {
			m.statusText = i18n.Tf("update.check_failed", "err", err.Error())
		}
		m.mu.Unlock()
		m.notifyWake()
		return
	}
	if rel == nil {
		// The manifest names no newer release. That answer ends an earlier
		// offer whichever kind of check brought it; an automatic check with
		// nothing to take back stays as quiet as before.
		if manual || m.available != nil {
			m.available = nil
			m.pendingNote = nil
			m.dismissed = false
			m.statusText = i18n.Tf("update.up_to_date", "version", m.currentVer)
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
	if (manual && m.reopenOffer) || copied.Version != prevVer {
		m.dismissed = false
	}
	m.statusText = i18n.Tf("update.available", "version", copied.Version)
	if copied.Version != m.notifiedVer {
		m.notifiedVer = copied.Version
		body := i18n.T("update.notice_download")
		if m.canInstallLocked(&copied) {
			body = i18n.T("update.notice_install")
		}
		m.pendingNote = &Notice{
			Title:   i18n.Tf("update.notice_title", "version", copied.Version),
			Message: body,
		}
	}
	m.mu.Unlock()
	m.notifyWake()
}

// Dismiss hides only the version shown when Later was pressed. A check
// can replace the offer before the window redraws.
func (m *updateManager) Dismiss(shownVersion string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	if !m.installing && m.available != nil && m.available.Version == shownVersion {
		m.dismissed = true
		m.reopenOffer = false
	}
	m.mu.Unlock()
	m.notifyWake()
}

// StartInstall downloads, verifies, and launches the platform installer in the background.
// It reports whether an install was started. rel must still be the release on offer: a check
// can end while the user is being asked, and what they confirmed may have been withdrawn or
// replaced by then. If the installer then does not start (a failed download, check or launch)
// and the manager is not closing, TakeError returns the reason once Installing has cleared.
// The installer asks resumeHost from this install's goroutine, just before it starts, whether
// it should offer to start the host again at its end; nil means no.
func (m *updateManager) StartInstall(rel updater.Release, resumeHost func() bool) bool {
	return m.startInstall(rel, resumeHost, nil) == nil
}

var errUpdateChanged error = localizedError("update.changed")

// The offer must still match when the host stops. The guard runs under the
// manager lock, before any download, and must not call back into the manager.
func (m *updateManager) startInstall(rel updater.Release, resumeHost func() bool, guard func() error) error {
	if m == nil || m.backend.InstallUpdate == nil {
		return errUpdateChanged
	}
	if resumeHost == nil {
		resumeHost = func() bool { return false }
	}
	m.mu.Lock()
	if m.installing || m.ctx.Err() != nil || m.available == nil || *m.available != rel {
		m.mu.Unlock()
		return errUpdateChanged
	}
	if guard != nil {
		if err := guard(); err != nil {
			m.mu.Unlock()
			return err
		}
	}
	m.installing = true
	m.installs++
	m.dismissed = false
	m.pendingErr = nil // An earlier install's failure is out of date now.
	m.progressText = i18n.Tf("update.downloading", "version", rel.Version)
	m.statusText = m.progressText
	installFn := m.backend.InstallUpdate
	ctx := m.ctx
	m.mu.Unlock()
	m.notifyWake()

	go func() {
		err := installFn(ctx, rel, resumeHost, func(stage string) {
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
			m.statusText = i18n.Tf("update.failed", "err", err.Error())
			m.pendingErr = err
		} else {
			m.statusText = i18n.Tf("update.installer_started", "version", rel.Version)
		}
		m.mu.Unlock()
		m.notifyWake()
	}()
	return nil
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
			snap.BannerText = i18n.Tf("update.available", "version", copied.Version)
		}
		if snap.CanInstall {
			snap.ActionLabel = i18n.T("update.action_install")
		} else {
			snap.ActionLabel = i18n.T("update.action_download")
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
