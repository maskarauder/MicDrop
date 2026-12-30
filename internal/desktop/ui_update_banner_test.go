// SPDX-License-Identifier: MPL-2.0
//go:build windows || (darwin && arm64) || (linux && amd64)

package desktop

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/maskarauder/MicDrop/internal/updater"
)

// Run on the UI thread. Complete a check between rendering the old banner
// and pressing its Later button, without allowing a timer to refresh it.
func checkLaterBeforeRedraw(t *testing.T, u *desktopWindow, click func(int), text func(int) string, visible func(int) bool) {
	t.Helper()
	first := updater.Release{Version: "0.9.9"}
	next := updater.Release{Version: "0.10.0"}
	answer := make(chan struct{})
	m := newUpdateManager(Backend{
		CheckUpdate: func(ctx context.Context, manual bool) (*updater.Release, error) {
			if !manual {
				return &first, nil
			}
			select {
			case <-answer:
				return &next, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		},
	})
	previous := u.updates
	u.updates = m
	defer func() {
		m.Close()
		u.updates = previous
	}()
	m.SetAutoCheck(true)
	m.runCheck(false)
	u.syncUpdate()

	// Signal completion instead of scheduling a redraw on the UI thread.
	updated := make(chan struct{})
	m.SetWake(func() {
		if !m.Snapshot().Checking {
			close(updated)
		}
	})
	click(idCheckUpdatesNow)
	if got := text(idUpdateStatus); got != "Checking for updates…" {
		t.Errorf("status while awaiting the reply = %q", got)
	}
	close(answer)
	select {
	case <-updated:
	case <-time.After(2 * time.Second):
		t.Error("fake update check did not complete")
		return
	}
	m.SetWake(nil)
	if !visible(idUpdateBannerDismiss) || !strings.Contains(text(idUpdateBannerText), first.Version) {
		t.Error("expected the original banner before the next redraw")
		return
	}
	click(idUpdateBannerDismiss)
	if !visible(idUpdateBannerDismiss) || !strings.Contains(text(idUpdateBannerText), next.Version) {
		t.Errorf("Later on %s hid the replacement %s", first.Version, next.Version)
		return
	}
	click(idUpdateBannerDismiss)
	if visible(idUpdateBannerDismiss) {
		t.Error("Later did not hide the displayed replacement")
	}
}
