// SPDX-License-Identifier: MPL-2.0
//go:build (linux && amd64) || (darwin && arm64)

package desktop

import (
	"context"
	"strings"
	"testing"

	"github.com/maskarauder/MicDrop/internal/updater"
)

// Run on the UI thread so the second check completes before any timer can
// redraw the first banner. Headless windows write the URL instead of opening it.
func checkDownloadBeforeRedraw(t *testing.T, u *desktopWindow) {
	t.Helper()
	if !u.headlessTest {
		t.Error("download check requires a headless window")
		return
	}
	first := updater.Release{Version: "0.9.9", PageURL: updater.ReleasePageBaseURL + "0.9.9"}
	next := updater.Release{Version: "0.10.0", PageURL: updater.ReleasePageBaseURL + "0.10.0"}
	latest := &first
	m := newUpdateManager(Backend{CheckUpdate: func(context.Context, bool) (*updater.Release, error) {
		return latest, nil
	}})
	previous := u.updates
	u.updates = m
	defer func() {
		m.Close()
		u.updates = previous
	}()
	m.runCheck(true)
	u.syncUpdate()
	latest = &next
	m.runCheck(true)
	if !strings.Contains(uiTextAt(idUpdateBannerText), first.Version) {
		t.Error("expected the original offer before Download")
		return
	}
	uiSetText(idMessage, "No page opened")
	triggerControlForTest(idUpdateBannerAction, 0)
	if got := uiTextAt(idMessage); got != "No page opened" {
		t.Errorf("Download on the old banner opened %q", got)
	}
	if !strings.Contains(uiTextAt(idUpdateBannerText), next.Version) {
		t.Error("Download did not refresh the changed offer")
		return
	}
	triggerControlForTest(idUpdateBannerAction, 0)
	if got := uiTextAt(idMessage); got != next.PageURL {
		t.Errorf("Download on the new banner opened %q, want %q", got, next.PageURL)
	}
}
