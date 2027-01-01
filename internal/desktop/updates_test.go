// SPDX-License-Identifier: MPL-2.0

package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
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
		InstallUpdate: func(_ context.Context, got updater.Release, _ func() bool, progress func(string)) error {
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
	m.Dismiss(snap.Available.Version)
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
	if !m.StartInstall(*rel, nil) {
		t.Fatal("StartInstall did not start the install")
	}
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

// offering returns a manager that has found testUpdateRelease, as the window's
// has before anyone can press Install update.
func offering(backend Backend) *updateManager {
	rel := testUpdateRelease()
	backend.CheckUpdate = func(context.Context, bool) (*updater.Release, error) { return &rel, nil }
	m := newUpdateManager(backend)
	m.runCheck(true)
	return m
}

// The window puts the host back when an install fails, so it must learn of the
// failure exactly once, and not before Installing has cleared.
func TestUpdateManagerReportsFailedInstallOnce(t *testing.T) {
	failure := errors.New("installer signature did not match")
	release := make(chan struct{})
	m := offering(Backend{
		CanInstall: true,
		InstallUpdate: func(context.Context, updater.Release, func() bool, func(string)) error {
			<-release
			return failure
		},
	})
	defer m.Close()

	if !m.StartInstall(testUpdateRelease(), nil) {
		t.Fatal("StartInstall did not start the install")
	}
	if m.StartInstall(testUpdateRelease(), nil) {
		t.Fatal("a second install started while the first was running")
	}
	if err := m.TakeError(); err != nil || !m.Snapshot().Installing {
		t.Fatalf("failure reported while installing: %v", err)
	}
	close(release)
	deadline := time.Now().Add(2 * time.Second)
	for m.Snapshot().Installing {
		if time.Now().After(deadline) {
			t.Fatal("Installing flag did not clear")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := m.TakeError(); !errors.Is(err, failure) {
		t.Fatalf("failed install not reported once Installing cleared: %v", err)
	}
	if err := m.TakeError(); err != nil {
		t.Fatalf("failed install reported twice: %v", err)
	}
}

// A failure that nobody has collected must not pass for the next install's.
func TestUpdateManagerNewInstallDropsEarlierFailure(t *testing.T) {
	outcomes := make(chan error)
	m := offering(Backend{
		CanInstall: true,
		InstallUpdate: func(ctx context.Context, _ updater.Release, _ func() bool, _ func(string)) error {
			select {
			case err := <-outcomes:
				return err
			case <-ctx.Done():
				return ctx.Err()
			}
		},
	})
	defer m.Close()

	if !m.StartInstall(testUpdateRelease(), nil) {
		t.Fatal("StartInstall did not start the install")
	}
	outcomes <- errors.New("download interrupted")
	deadline := time.Now().Add(2 * time.Second)
	for m.Snapshot().Installing {
		if time.Now().After(deadline) {
			t.Fatal("Installing flag did not clear")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !m.StartInstall(testUpdateRelease(), nil) {
		t.Fatal("a second install did not start after the first failed")
	}
	if err := m.TakeError(); err != nil {
		t.Fatalf("the earlier failure was reported for a running install: %v", err)
	}
}

func TestUpdateManagerReportsNothingAfterClose(t *testing.T) {
	release := make(chan struct{})
	m := offering(Backend{
		CanInstall: true,
		InstallUpdate: func(context.Context, updater.Release, func() bool, func(string)) error {
			<-release
			return errors.New("download interrupted")
		},
	})
	if !m.StartInstall(testUpdateRelease(), nil) {
		t.Fatal("StartInstall did not start the install")
	}
	m.Close()
	close(release)
	deadline := time.Now().Add(2 * time.Second)
	for m.Snapshot().Installing {
		if time.Now().After(deadline) {
			t.Fatal("Installing flag did not clear")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := m.TakeError(); err != nil {
		t.Fatalf("a failure was reported after the window closed: %v", err)
	}
	if m.StartInstall(testUpdateRelease(), nil) {
		t.Fatal("an install started after the window closed")
	}
}

// The installer learns whether to bring the host back when setup is about to
// start, not when the install was confirmed: a download leaves time for a Stop.
func TestUpdateManagerAsksAboutTheHostWhenTheInstallerStarts(t *testing.T) {
	for _, tc := range []struct {
		name             string
		asked            bool // Whether the caller has a question to pass on.
		atClick, atSetup bool // Its answer then, and once the download is over.
	}{
		{name: "host stopped during the download", asked: true, atClick: true, atSetup: false},
		{name: "host started during the download", asked: true, atClick: false, atSetup: true},
		{name: "host running throughout", asked: true, atClick: true, atSetup: true},
		{name: "no question", asked: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var hostDueBack atomic.Bool
			hostDueBack.Store(tc.atClick)
			downloaded, answers := make(chan struct{}), make(chan bool, 1)
			m := offering(Backend{
				CanInstall: true,
				InstallUpdate: func(_ context.Context, _ updater.Release, resumeHost func() bool, _ func(string)) error {
					<-downloaded
					answers <- resumeHost()
					return nil
				},
			})
			defer m.Close()

			var question func() bool
			if tc.asked {
				question = hostDueBack.Load
			}
			if !m.StartInstall(testUpdateRelease(), question) {
				t.Fatal("StartInstall did not start the install")
			}
			hostDueBack.Store(tc.atSetup)
			close(downloaded)
			select {
			case got := <-answers:
				if got != tc.atSetup {
					t.Fatalf("the installer heard %v, want %v", got, tc.atSetup)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("the installer never asked")
			}
		})
	}
}

func TestUpdateBannerActionRequiresDisplayedOffer(t *testing.T) {
	first := testUpdateRelease()
	current := &first
	m := newUpdateManager(Backend{
		CanInstall:    true,
		CheckUpdate:   func(context.Context, bool) (*updater.Release, error) { return current, nil },
		InstallUpdate: func(context.Context, updater.Release, func() bool, func(string)) error { return nil },
	})
	defer m.Close()
	m.runCheck(true)
	shown := m.Snapshot().offer()
	rebuilt := first
	rebuilt.AssetBytes++
	pageOnly := updater.Release{Version: first.Version, PageURL: first.PageURL}
	for _, tc := range []struct {
		name string
		next *updater.Release
		want bool
	}{
		{"rebuilt installer", &rebuilt, false},
		{"page instead of installer", &pageOnly, false},
		{"withdrawn", nil, false},
		{"identical after another check", &first, true},
	} {
		current = tc.next
		m.runCheck(true)
		if got := shown.matches(m.Snapshot()); got != tc.want {
			t.Errorf("%s: matches = %v, want %v", tc.name, got, tc.want)
		}
	}
	snap := m.Snapshot()
	snap.Checking = true
	snap.StatusText = "Checking for updates…"
	if !shown.matches(snap) {
		t.Error("checking disabled the displayed offer")
	}
	snap.Installing = true
	if shown.matches(snap) {
		t.Error("a running install was still actionable")
	}
	snap = m.Snapshot()
	snap.CanInstall = false
	if shown.matches(snap) {
		t.Error("Install changed to Download without a redraw")
	}
	m.Dismiss(first.Version)
	if shown.matches(m.Snapshot()) {
		t.Error("a dismissed offer was still actionable")
	}
}

// The user confirms one release. A check can end while they are being asked,
// and what they confirmed must not go to the installer if it is no longer the
// release on offer.
func TestUpdateManagerInstallsOnlyTheReleaseOnOffer(t *testing.T) {
	confirmed := testUpdateRelease()
	newer := confirmed
	newer.Version = "0.2.1"
	newer.PageURL = updater.ReleasePageBaseURL + newer.Version
	rebuilt := confirmed
	rebuilt.AssetSHA256 = strings.Repeat("b", 64)
	for _, tc := range []struct {
		name   string
		latest *updater.Release // What the check that ends during the confirmation finds.
		starts bool
	}{
		{"withdrawn", nil, false},
		{"replaced by a newer release", &newer, false},
		{"published again with another installer", &rebuilt, false},
		{"unchanged", &confirmed, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			latest := &confirmed
			installed := make(chan updater.Release, 1)
			m := newUpdateManager(Backend{
				CanInstall:  true,
				CheckUpdate: func(context.Context, bool) (*updater.Release, error) { return latest, nil },
				InstallUpdate: func(_ context.Context, rel updater.Release, _ func() bool, _ func(string)) error {
					installed <- rel
					return nil
				},
			})
			defer m.Close()
			m.runCheck(true)
			latest = tc.latest
			m.runCheck(true)

			if started := m.StartInstall(confirmed, nil); started != tc.starts {
				t.Fatalf("StartInstall = %v, want %v", started, tc.starts)
			}
			wait := 50 * time.Millisecond
			if tc.starts {
				wait = 2 * time.Second
			}
			select {
			case rel := <-installed:
				if !tc.starts || rel != confirmed {
					t.Fatalf("the installer got %+v", rel)
				}
			case <-time.After(wait):
				if tc.starts {
					t.Fatal("the installer did not run")
				}
			}
		})
	}
}

// A check can still be under way when an install begins. Its answer must not
// take the place of the install's progress in the banner and the status.
func TestUpdateManagerIgnoresCheckThatEndsDuringInstall(t *testing.T) {
	rel := testUpdateRelease()
	asked, answer := make(chan struct{}, 2), make(chan *updater.Release, 1)
	answer <- &rel
	finish := make(chan struct{})
	m := newUpdateManager(Backend{
		CanInstall: true,
		CheckUpdate: func(ctx context.Context, _ bool) (*updater.Release, error) {
			asked <- struct{}{}
			select {
			case latest := <-answer:
				return latest, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		},
		InstallUpdate: func(ctx context.Context, _ updater.Release, _ func() bool, _ func(string)) error {
			select {
			case <-finish:
			case <-ctx.Done():
			}
			return nil
		},
	})
	defer m.Close()
	defer close(finish)
	m.runCheck(true)
	<-asked

	done := make(chan struct{})
	go func() {
		m.runCheck(true)
		close(done)
	}()
	select {
	case <-asked:
	case <-time.After(2 * time.Second):
		t.Fatal("the second check did not start")
	}
	if !m.StartInstall(rel, nil) {
		t.Fatal("StartInstall did not start the install")
	}
	installing := m.Snapshot()
	answer <- nil // Nothing newer any more.
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("the second check did not end")
	}
	got := m.Snapshot()
	if !got.Installing || !got.BannerVisible || got.BannerText != installing.BannerText || got.StatusText != installing.StatusText {
		t.Fatalf("a check that ended during the install changed its progress from %+v to %+v", installing, got)
	}
}

// The check can also end after the install it overlapped has ended. Its
// answer is older than the install's outcome and must not replace it, while a
// check started afterwards still answers.
func TestUpdateManagerKeepsTheInstallOutcomeFromAnOlderCheck(t *testing.T) {
	for _, tc := range []struct {
		name   string
		result error
		status string
	}{
		{name: "setup started", status: "Installer started for MicDrop " + testUpdateRelease().Version + "."},
		{name: "install failed", result: errors.New("fixture failed"), status: "Update failed: fixture failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rel := testUpdateRelease()
			asked, answer := make(chan struct{}, 3), make(chan *updater.Release, 1)
			answer <- &rel
			m := newUpdateManager(Backend{
				CanInstall: true,
				CheckUpdate: func(ctx context.Context, _ bool) (*updater.Release, error) {
					asked <- struct{}{}
					select {
					case latest := <-answer:
						return latest, nil
					case <-ctx.Done():
						return nil, ctx.Err()
					}
				},
				InstallUpdate: func(context.Context, updater.Release, func() bool, func(string)) error {
					return tc.result
				},
			})
			defer m.Close()
			m.runCheck(true)
			<-asked

			older := make(chan struct{})
			go func() {
				m.runCheck(true)
				close(older)
			}()
			<-asked
			if !m.StartInstall(rel, nil) {
				t.Fatal("StartInstall did not start the install")
			}
			deadline := time.Now().Add(2 * time.Second)
			for m.Snapshot().Installing {
				if time.Now().After(deadline) {
					t.Fatal("the install did not end")
				}
				time.Sleep(time.Millisecond)
			}
			outcome := m.Snapshot()
			if outcome.StatusText != tc.status {
				t.Fatalf("status after the install is %q, want %q", outcome.StatusText, tc.status)
			}
			answer <- nil // The older check: nothing newer.
			select {
			case <-older:
			case <-time.After(2 * time.Second):
				t.Fatal("the older check did not end")
			}
			if got := m.Snapshot(); got.StatusText != outcome.StatusText || got.Checking || got.Available == nil || *got.Available != rel {
				t.Fatalf("an older check changed the install's outcome from %+v to %+v", outcome, got)
			}
			if err := m.TakeError(); !errors.Is(err, tc.result) {
				t.Fatalf("TakeError = %v, want %v", err, tc.result)
			}

			answer <- nil // A new check answers as usual.
			m.runCheck(true)
			if got := m.Snapshot(); got.StatusText != "MicDrop "+m.currentVer+" is up to date." || got.Available != nil {
				t.Fatalf("a check after the install did not answer: %+v", got)
			}
		})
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

func TestUpdateManagerManualClickDuringAutomaticCheck(t *testing.T) {
	for _, result := range []string{"skipped", "canceled", "current", "dismissed", "install", "close"} {
		t.Run(result, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				rel := testUpdateRelease()
				answer := make(chan struct{})
				manualCalls := 0
				m := newUpdateManager(Backend{
					CheckUpdate: func(ctx context.Context, manual bool) (*updater.Release, error) {
						if manual {
							manualCalls++
							return nil, ctx.Err()
						}
						<-answer
						switch result {
						case "current":
							return nil, nil
						case "dismissed":
							return &rel, nil
						case "canceled":
							return nil, ctx.Err()
						default:
							return nil, updater.ErrCheckSkipped
						}
					},
					InstallUpdate: func(context.Context, updater.Release, func() bool, func(string)) error { return nil },
				})
				defer m.Close()
				if result == "dismissed" || result == "install" {
					m.available = &rel
					m.Dismiss(rel.Version)
				}
				m.SetAutoCheck(true)
				go m.runCheck(false)
				synctest.Wait()
				// The button is still enabled until the window redraws.
				m.CheckNow()
				m.CheckNow()
				if got := m.Snapshot().StatusText; got != "Checking for updates…" {
					t.Errorf("joining the check kept stale status %q", got)
				}
				synctest.Wait()
				if manualCalls != 0 || !m.Snapshot().Checking {
					t.Fatal("manual check overlapped the automatic request")
				}
				switch result {
				case "canceled":
					m.SetAutoCheck(false)
				case "install":
					if !m.StartInstall(rel, nil) {
						t.Fatal("could not start simulated installation")
					}
					synctest.Wait()
					// The older automatic reply still has to drain. A
					// delayed click must not replace the install outcome.
					m.CheckNow()
					synctest.Wait()
				case "close":
					m.Close()
				}
				close(answer)
				synctest.Wait()
				got := m.Snapshot()
				wantCalls := 0
				ok := strings.Contains(got.StatusText, "up to date")
				switch result {
				case "skipped", "canceled":
					wantCalls = 1
				case "dismissed":
					ok = got.BannerVisible
				case "install":
					ok = strings.Contains(got.StatusText, "Installer started")
				case "close":
					ok = true
				}
				if !ok || got.Checking || manualCalls != wantCalls {
					t.Fatalf("manual click outcome: status=%q visible=%t checking=%t manual=%d want=%d", got.StatusText, got.BannerVisible, got.Checking, manualCalls, wantCalls)
				}
			})
		})
	}
}

func TestUpdateManagerLaterBeforeRedraw(t *testing.T) {
	first := testUpdateRelease()
	next := first
	next.Version = "0.3.0"
	m := newUpdateManager(Backend{
		CheckUpdate: func(context.Context, bool) (*updater.Release, error) { return &next, nil },
	})
	defer m.Close()
	m.available = &first
	shown := m.Snapshot().Available.Version
	m.SetAutoCheck(true)
	m.runCheck(false)
	// The window still shows the first version until the next redraw.
	m.Dismiss(shown)
	got := m.Snapshot()
	if !got.BannerVisible || got.Available == nil || *got.Available != next {
		t.Fatalf("Later on %s hid the unseen %s offer", shown, next.Version)
	}
	m.Dismiss(got.Available.Version)
	if m.Snapshot().BannerVisible {
		t.Fatal("Later no longer hid the displayed update")
	}
}

func TestUpdateManagerLaterDuringCheck(t *testing.T) {
	for _, result := range []string{"manual", "joined", "skipped", "canceled", "new version", "check again"} {
		t.Run(result, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				offered := testUpdateRelease()
				latest := offered
				if result == "new version" {
					latest.Version = "0.3.0"
				}
				answer := make(chan struct{})
				m := newUpdateManager(Backend{
					CheckUpdate: func(ctx context.Context, manual bool) (*updater.Release, error) {
						<-answer
						if !manual && result == "skipped" {
							return nil, updater.ErrCheckSkipped
						}
						if ctx.Err() != nil {
							return nil, ctx.Err()
						}
						return &latest, nil
					},
				})
				defer m.Close()
				m.available = &offered
				m.notifiedVer = offered.Version
				if result != "manual" {
					m.SetAutoCheck(true)
					go m.runCheck(false)
					synctest.Wait()
				}
				m.CheckNow()
				// Later remains enabled while checking. It can be pressed
				// even before the manual check's worker gets to run.
				m.Dismiss(offered.Version)
				if result == "check again" {
					m.CheckNow()
				}
				synctest.Wait()
				if result == "canceled" {
					m.SetAutoCheck(false)
				}
				close(answer)
				synctest.Wait()
				got := m.Snapshot()
				show := result == "new version" || result == "check again"
				if got.Checking || got.Available == nil || *got.Available != latest || got.BannerVisible != show {
					t.Fatalf("after Later: visible=%t want=%t checking=%t offer=%+v", got.BannerVisible, show, got.Checking, got.Available)
				}
			})
		})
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

func TestUpdateManagerOptOutDuringCheck(t *testing.T) {
	for _, tc := range []struct {
		name             string
		manual, reenable bool
	}{
		{"automatic", false, false},
		{"automatic then reenabled", false, true},
		{"manual", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rel := testUpdateRelease()
			var m *updateManager
			m = newUpdateManager(Backend{
				CheckUpdate: func(ctx context.Context, manual bool) (*updater.Release, error) {
					if !tc.manual && manual {
						if ctx.Err() != nil {
							t.Error("later manual check was canceled")
						}
						return &rel, nil
					}
					m.SetAutoCheck(true)
					if ctx.Err() != nil {
						t.Error("saving unchanged settings canceled the check")
					}
					m.SetAutoCheck(false)
					if canceled := ctx.Err() != nil; canceled == tc.manual {
						t.Errorf("check canceled = %t, manual = %t", canceled, tc.manual)
					}
					if tc.reenable {
						m.SetAutoCheck(true)
					}
					// A reply can win the race with cancellation.
					return &rel, nil
				},
			})
			defer m.Close()
			m.SetAutoCheck(true)
			before := m.Snapshot()
			refreshed := false
			m.SetWake(func() {
				if !m.Snapshot().Checking {
					refreshed = true
				}
			})
			m.runCheck(tc.manual)
			got, note := m.Snapshot(), m.TakeNotice()
			if !refreshed {
				t.Error("window did not learn that checking ended")
			}
			if got.Checking || got.BannerVisible != tc.manual || (note != nil) != tc.manual {
				t.Errorf("after opt-out: checking=%t banner=%t notice=%t", got.Checking, got.BannerVisible, note != nil)
			}
			if !tc.manual {
				if got.StatusText != before.StatusText || got.Available != nil {
					t.Errorf("canceled check changed the offer: %+v", got)
				}
				m.runCheck(true)
				if !m.Snapshot().BannerVisible || m.TakeNotice() == nil {
					t.Error("manual check after opt-out did not announce the release")
				}
			}
		})
	}
}

func TestUpdateManagerOptOutWithExistingOffer(t *testing.T) {
	offered := testUpdateRelease()
	rebuilt := offered
	rebuilt.AssetSHA256 = strings.Repeat("b", 64)
	for _, tc := range []struct {
		name   string
		latest *updater.Release
		err    error
		keep   bool
	}{
		{"withdrawn", nil, nil, false},
		{"rebuilt", &rebuilt, nil, false},
		{"same", &offered, nil, true},
		{"interrupted", nil, context.Canceled, true},
		{"skipped", nil, updater.ErrCheckSkipped, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var m *updateManager
			m = newUpdateManager(Backend{
				CanInstall:    true,
				InstallUpdate: func(context.Context, updater.Release, func() bool, func(string)) error { return nil },
				CheckUpdate: func(_ context.Context, manual bool) (*updater.Release, error) {
					if manual {
						return &offered, nil
					}
					m.SetAutoCheck(false)
					return tc.latest, tc.err
				},
			})
			defer m.Close()
			launched := m.Snapshot().StatusText
			m.SetAutoCheck(true)
			m.runCheck(true)
			m.runCheck(false)
			got := m.Snapshot()
			if got.CanInstall != tc.keep || got.BannerVisible != tc.keep || (m.TakeNotice() != nil) != tc.keep {
				t.Errorf("keep offer = %t, got %+v", tc.keep, got)
			}
			if !tc.keep && (got.Available != nil || got.StatusText != launched || m.StartInstall(offered, nil)) {
				t.Error("superseded offer survived opt-out")
			}
		})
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

// latestRelease answers every update check with a manifest for the version it
// returns, so that a test decides what the release page says and when.
type latestRelease func() string

func (latest latestRelease) RoundTrip(r *http.Request) (*http.Response, error) {
	v := latest()
	body, err := json.Marshal(updater.Manifest{Schema: 1, Version: v, Assets: []updater.Asset{
		{Name: updater.PlatformAssetName(v, "windows", "amd64"), Bytes: 1024, SHA256: strings.Repeat("a", 64)},
	}})
	if err != nil {
		return nil, err
	}
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(string(body))), Header: make(http.Header), Request: r}, nil
}

// A release can be withdrawn after MicDrop has offered it. The next automatic
// check that gets an answer must take the offer back, as Check for updates
// does; one that is not due yet has no answer and leaves the offer alone.
func TestUpdateManagerAutomaticCheckTakesBackWithdrawnOffer(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	latest, requests := "0.1.3", 0
	client := updater.NewClient(t.TempDir())
	client.CurrentVersion, client.GOOS, client.GOARCH = "0.1.2", "windows", "amd64"
	client.Now = func() time.Time { return now }
	client.HTTPClient = &http.Client{Transport: latestRelease(func() string {
		requests++
		return latest
	})}
	m := newUpdateManager(Backend{
		CanInstall:    true,
		CheckUpdate:   client.Check,
		InstallUpdate: func(context.Context, updater.Release, func() bool, func(string)) error { return nil },
	})
	defer m.Close()
	m.SetAutoCheck(true)

	m.runCheck(false)
	offered := m.Snapshot()
	if requests != 1 || !offered.BannerVisible || !offered.CanInstall || offered.Available.Version != "0.1.3" {
		t.Fatalf("0.1.3 was not offered after %d requests: %+v", requests, offered)
	}

	// The release is withdrawn, but an hour later no check is due.
	latest = "0.1.2"
	now = now.Add(time.Hour)
	m.runCheck(false)
	if got := m.Snapshot(); requests != 1 || !got.BannerVisible || got.StatusText != offered.StatusText {
		t.Fatalf("a check that was not due changed the offer after %d requests: %+v", requests, got)
	}

	now = now.Add(updater.AutoCheckInterval)
	m.runCheck(false)
	got := m.Snapshot()
	if requests != 2 || got.Available != nil || got.BannerVisible || got.CanInstall {
		t.Fatalf("the withdrawn release is still on offer after %d requests: %+v", requests, got)
	}
	if !strings.Contains(got.StatusText, "is up to date") {
		t.Fatalf("status after the offer was taken back: %q", got.StatusText)
	}
	if note := m.TakeNotice(); note != nil {
		t.Fatalf("the withdrawn release is still announced: %+v", note)
	}
}

type staticManifest struct{ body string }

func (s staticManifest) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(s.body)), Header: make(http.Header), Request: nil}, nil
}

// GitHub can answer just before automatic checks are turned off. The desktop
// discards that reply, so turning checks back on must still be able to use it.
func TestReenabledAutoCheckAfterDiscardedSuccessFindsUpdate(t *testing.T) {
	manifest, err := json.Marshal(updater.Manifest{
		Schema:  1,
		Version: "0.2.0",
		Assets: []updater.Asset{{
			Name:   "MicDrop-0.2.0-windows-x64-setup.exe",
			Bytes:  1024,
			SHA256: strings.Repeat("a", 64),
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_800_000_000, 0)
	client := updater.NewClient(t.TempDir())
	client.CurrentVersion, client.GOOS, client.GOARCH = "0.1.8", "windows", "amd64"
	client.Now = func() time.Time { return now }
	client.HTTPClient = &http.Client{Transport: staticManifest{body: string(manifest)}}

	started := make(chan struct{})
	release := make(chan struct{})
	var first atomic.Bool
	m := newUpdateManager(Backend{
		CheckUpdate: func(ctx context.Context, manual bool) (*updater.Release, error) {
			rel, err := client.Check(ctx, manual)
			if first.CompareAndSwap(false, true) {
				close(started)
				<-release
			}
			return rel, err
		},
	})
	defer m.Close()
	m.StartAutoCheck(true, time.Hour)
	go m.runCheck(false)
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("automatic check did not finish fetching")
	}
	m.SetAutoCheck(false)
	close(release)

	deadline := time.Now().Add(2 * time.Second)
	for m.Snapshot().Checking {
		if time.Now().After(deadline) {
			t.Fatal("cancelled automatic check did not drain")
		}
		time.Sleep(time.Millisecond)
	}
	if snap := m.Snapshot(); snap.BannerVisible || snap.Available != nil {
		t.Fatalf("opt-out still announced the discarded check: %+v", snap)
	}

	m.SetAutoCheck(true)
	deadline = time.Now().Add(2 * time.Second)
	for !m.Snapshot().BannerVisible {
		if time.Now().After(deadline) {
			t.Fatalf("re-enabled automatic check did not announce 0.2.0: %+v", m.Snapshot())
		}
		time.Sleep(time.Millisecond)
	}
}

// A retry after re-enable is still an automatic check: a second opt-out must
// cancel it. Check Now remains the non-cancellable manual control.
func TestAbandonedAutoRetryHonorsSecondOptOut(t *testing.T) {
	rel := testUpdateRelease()
	firstStarted := make(chan struct{})
	firstRelease := make(chan struct{})
	retryStarted := make(chan struct{})
	retryRelease := make(chan struct{})
	var calls atomic.Int32
	var retryCanceled atomic.Bool
	m := newUpdateManager(Backend{
		CheckUpdate: func(ctx context.Context, manual bool) (*updater.Release, error) {
			n := calls.Add(1)
			switch n {
			case 1:
				close(firstStarted)
				<-firstRelease
				return &rel, nil
			case 2:
				close(retryStarted)
				select {
				case <-retryRelease:
					if ctx.Err() != nil {
						retryCanceled.Store(true)
						return nil, ctx.Err()
					}
					return &rel, nil
				case <-ctx.Done():
					retryCanceled.Store(true)
					return nil, ctx.Err()
				}
			default:
				if manual {
					return &rel, nil
				}
				return nil, updater.ErrCheckSkipped
			}
		},
	})
	defer m.Close()
	m.StartAutoCheck(true, time.Hour)
	go m.runCheck(false)
	select {
	case <-firstStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("automatic check did not start")
	}
	m.SetAutoCheck(false)
	close(firstRelease)
	deadline := time.Now().Add(2 * time.Second)
	for m.Snapshot().Checking {
		if time.Now().After(deadline) {
			t.Fatal("cancelled automatic check did not drain")
		}
		time.Sleep(time.Millisecond)
	}

	m.SetAutoCheck(true)
	select {
	case <-retryStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("re-enabled automatic retry did not start")
	}
	m.SetAutoCheck(false)
	close(retryRelease)
	deadline = time.Now().Add(2 * time.Second)
	for m.Snapshot().Checking {
		if time.Now().After(deadline) {
			t.Fatal("retry did not drain after the second opt-out")
		}
		time.Sleep(time.Millisecond)
	}
	if !retryCanceled.Load() {
		t.Fatal("second opt-out did not cancel the automatic retry")
	}
	if snap := m.Snapshot(); snap.BannerVisible || snap.Available != nil {
		t.Fatalf("second opt-out still announced the retry: %+v", snap)
	}
	if note := m.TakeNotice(); note != nil {
		t.Fatalf("second opt-out still emitted a notice: %+v", note)
	}

	m.CheckNow()
	deadline = time.Now().Add(2 * time.Second)
	for !m.Snapshot().BannerVisible {
		if time.Now().After(deadline) {
			t.Fatalf("Check Now did not announce after automatic checks were off: %+v", m.Snapshot())
		}
		time.Sleep(time.Millisecond)
	}
}

// What an automatic check may change besides taking an offer back: nothing.
func TestUpdateManagerAutomaticCheckOtherwiseStaysQuiet(t *testing.T) {
	rel := testUpdateRelease()
	var answer func() (*updater.Release, error)
	m := newUpdateManager(Backend{
		CheckUpdate: func(context.Context, bool) (*updater.Release, error) { return answer() },
	})
	defer m.Close()
	m.SetAutoCheck(true)
	launched := m.Snapshot().StatusText

	// Nothing newer, nothing on offer: the status stays as it was at launch.
	answer = func() (*updater.Release, error) { return nil, nil }
	m.runCheck(false)
	if got := m.Snapshot().StatusText; got != launched {
		t.Fatalf("an automatic check with nothing to report changed the status to %q", got)
	}

	// A check that fails knows nothing about the release that is on offer.
	answer = func() (*updater.Release, error) { return &rel, nil }
	m.runCheck(false)
	offered := m.Snapshot()
	answer = func() (*updater.Release, error) {
		return nil, errors.New("could not reach GitHub to check for updates")
	}
	m.runCheck(false)
	if got := m.Snapshot(); !got.BannerVisible || got.StatusText != offered.StatusText {
		t.Fatalf("a failed automatic check changed the offer: %+v", got)
	}
}
