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
	var resumed atomic.Bool
	m.StartInstall(*rel, func() { resumed.Store(true) })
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
	if resumed.Load() {
		t.Fatal("resume ran although the installer started")
	}
}

func testUpdateRelease() updater.Release {
	return updater.Release{
		Version:     "0.2.0",
		PageURL:     updater.ReleasePageBaseURL + "0.2.0",
		AssetName:   "MicDrop-0.2.0-windows-x64-setup.exe",
		AssetURL:    updater.ReleaseDownloadBaseURL + "0.2.0/MicDrop-0.2.0-windows-x64-setup.exe",
		AssetBytes:  1024,
		AssetSHA256: strings.Repeat("a", 64),
	}
}

// A host stopped for Install update must not stay stopped when the installer never starts.
func TestUpdateManagerResumesAfterFailedInstall(t *testing.T) {
	failure := errors.New("installer signature did not match")
	m := newUpdateManager(Backend{
		CanInstall: true,
		InstallUpdate: func(context.Context, updater.Release, func(string)) error {
			return failure
		},
	})
	defer m.Close()

	recorded := make(chan error, 1)
	m.StartInstall(testUpdateRelease(), func() { recorded <- m.TakeError() })
	select {
	case err := <-recorded:
		if !errors.Is(err, failure) {
			t.Fatalf("resume ran before the failure was recorded: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("resume did not run after a failed install")
	}
	if m.Snapshot().Installing {
		t.Fatal("Installing still set after the failed install")
	}
}

func TestUpdateManagerDoesNotResumeAfterClose(t *testing.T) {
	release := make(chan struct{})
	m := newUpdateManager(Backend{
		CanInstall: true,
		InstallUpdate: func(context.Context, updater.Release, func(string)) error {
			<-release
			return errors.New("download interrupted")
		},
	})
	var resumed atomic.Bool
	m.StartInstall(testUpdateRelease(), func() { resumed.Store(true) })
	m.Close()
	close(release)
	deadline := time.Now().Add(2 * time.Second)
	for m.Snapshot().Installing {
		if time.Now().After(deadline) {
			t.Fatal("Installing flag did not clear")
		}
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)
	if resumed.Load() {
		t.Fatal("resume ran after the window closed")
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

func TestUpdateManagerKeepsCheckingWhileRunning(t *testing.T) {
	var auto, manual atomic.Int32
	m := newUpdateManager(Backend{
		CheckUpdate: func(_ context.Context, isManual bool) (*updater.Release, error) {
			if isManual {
				manual.Add(1)
			} else {
				auto.Add(1)
			}
			return nil, nil
		},
	})
	defer m.Close()
	m.recheck = 5 * time.Millisecond

	waitForChecks := func(want int32, when string) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for auto.Load() < want {
			if time.Now().After(deadline) {
				t.Fatalf("%s: %d automatic checks, want at least %d", when, auto.Load(), want)
			}
			time.Sleep(time.Millisecond)
		}
	}
	// settled returns the number of automatic checks once none is in flight.
	settled := func() int32 {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for m.Snapshot().Checking {
			if time.Now().After(deadline) {
				t.Fatal("automatic check did not finish")
			}
			time.Sleep(time.Millisecond)
		}
		return auto.Load()
	}

	m.StartAutoCheck(true, 0)
	waitForChecks(3, "running host")

	m.SetAutoCheck(false)
	stopped := settled()
	time.Sleep(50 * time.Millisecond)
	if got := auto.Load(); got != stopped {
		t.Fatalf("automatic checks went on after opting out: %d, then %d", stopped, got)
	}

	m.SetAutoCheck(true)
	waitForChecks(stopped+1, "after opting back in")

	m.Close()
	closed := settled()
	time.Sleep(50 * time.Millisecond)
	if got := auto.Load(); got != closed {
		t.Fatalf("automatic checks went on after Close: %d, then %d", closed, got)
	}
	if manual.Load() != 0 {
		t.Fatalf("%d automatic checks ran as manual checks", manual.Load())
	}
}

func TestUpdateManagerChecksWhenAutomaticChecksAreTurnedOn(t *testing.T) {
	var calls atomic.Int32
	m := newUpdateManager(Backend{
		CheckUpdate: func(context.Context, bool) (*updater.Release, error) {
			calls.Add(1)
			return nil, nil
		},
	})
	defer m.Close()

	m.StartAutoCheck(false, 0)
	time.Sleep(30 * time.Millisecond)
	if calls.Load() != 0 {
		t.Fatalf("disabled automatic checks invoked CheckUpdate %d times", calls.Load())
	}

	// Saved from Options: the next hourly look is too far away to wait for.
	m.SetAutoCheck(true)
	deadline := time.Now().Add(2 * time.Second)
	for calls.Load() == 0 {
		if time.Now().After(deadline) {
			t.Fatal("turning automatic checks on did not check")
		}
		time.Sleep(time.Millisecond)
	}

	// Saving again without a change is not a reason to check.
	m.SetAutoCheck(true)
	time.Sleep(30 * time.Millisecond)
	if calls.Load() != 1 {
		t.Fatalf("saving an unchanged preference checked again: %d checks", calls.Load())
	}
}
