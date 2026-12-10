// SPDX-License-Identifier: MPL-2.0

package desktop

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/maskarauder/MicDrop/internal/updater"
)

func TestUpdateManagerLifecycleBannerAndDeduplicatedNotice(t *testing.T) {
	rel := &updater.Release{
		Version:     "0.2.0",
		PageURL:     updater.ReleasePageBaseURL + "0.2.0",
		AssetName:   "MicDrop-0.2.0-windows-x64-setup.exe",
		AssetURL:    updater.ReleaseDownloadBaseURL + "0.2.0/MicDrop-0.2.0-windows-x64-setup.exe",
		AssetBytes:  1024,
		AssetSHA256: strings.Repeat("a", 64),
	}
	var calls atomic.Int32
	installDone := make(chan struct{})
	m := newUpdateManager(Backend{
		CanInstall: true,
		CheckUpdate: func(_ context.Context, manual bool) (*updater.Release, error) {
			calls.Add(1)
			return rel, nil
		},
		InstallUpdate: func(_ context.Context, got updater.Release, progress func(string)) error {
			if got.Version != "0.2.0" {
				return errors.New("wrong version")
			}
			progress("Verifying installer signature…")
			close(installDone)
			return nil
		},
	})
	defer m.Close()

	// Disabled auto-check must never invoke CheckUpdate.
	m.StartAutoCheck(false, 0)
	time.Sleep(30 * time.Millisecond)
	if calls.Load() != 0 {
		t.Fatalf("disabled auto-check invoked CheckUpdate %d times", calls.Load())
	}

	// Enabled auto-check discovers the update, shows banner, and emits one notice.
	m.StartAutoCheck(true, 0)
	deadline := time.Now().Add(2 * time.Second)
	for !m.Snapshot().BannerVisible {
		if time.Now().After(deadline) {
			t.Fatal("banner did not become visible after auto-check")
		}
		time.Sleep(10 * time.Millisecond)
	}
	snap := m.Snapshot()
	if snap.ActionLabel != "Install update" || !snap.CanInstall || !strings.Contains(snap.BannerText, "0.2.0") {
		t.Fatalf("unexpected update snapshot: %+v", snap)
	}
	note := m.TakeNotice()
	if note == nil || !strings.Contains(note.Title, "0.2.0") {
		t.Fatalf("expected one-time update notice, got %+v", note)
	}

	// Dismiss hides the banner; manual check brings it back without repeating the toast.
	m.Dismiss()
	if m.Snapshot().BannerVisible {
		t.Fatal("Dismiss did not hide banner")
	}
	m.CheckNow()
	deadline = time.Now().Add(2 * time.Second)
	for !m.Snapshot().BannerVisible {
		if time.Now().After(deadline) {
			t.Fatal("manual check did not re-show banner")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if dup := m.TakeNotice(); dup != nil {
		t.Fatalf("duplicate notice emitted for same version: %+v", dup)
	}

	// Install runs in background and clears installing state cleanly.
	m.StartInstall(*rel)
	select {
	case <-installDone:
	case <-time.After(2 * time.Second):
		t.Fatal("InstallUpdate was not called")
	}
	deadline = time.Now().Add(2 * time.Second)
	for m.Snapshot().Installing {
		if time.Now().After(deadline) {
			t.Fatal("Installing flag did not clear")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := m.TakeError(); err != nil {
		t.Fatalf("unexpected install error: %v", err)
	}
}

func TestUpdateManagerFallsBackToDownloadWhenCannotInstall(t *testing.T) {
	m := newUpdateManager(Backend{
		CanInstall: false,
		CheckUpdate: func(_ context.Context, _ bool) (*updater.Release, error) {
			return &updater.Release{
				Version: "0.3.0",
				PageURL: updater.ReleasePageBaseURL + "0.3.0",
			}, nil
		},
	})
	defer m.Close()

	m.CheckNow()
	deadline := time.Now().Add(2 * time.Second)
	for !m.Snapshot().BannerVisible {
		if time.Now().After(deadline) {
			t.Fatal("banner did not appear")
		}
		time.Sleep(10 * time.Millisecond)
	}
	snap := m.Snapshot()
	if snap.CanInstall || snap.ActionLabel != "Download update" {
		t.Fatalf("expected Download update fallback, got %+v", snap)
	}
}
