// SPDX-License-Identifier: MPL-2.0
//go:build linux && amd64

package desktop

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestForgetRemotePreservesLANProfile(t *testing.T) {
	for _, tc := range []struct {
		name                      string
		confirm, fail, saveFailed bool
	}{
		{"cancel", false, false, false},
		{"backend failure", true, true, false},
		{"removed", true, false, false},
		{"removed but settings unwritable", true, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			s := Defaults()
			s.Interface, s.AddressHint, s.Remote = "LAN", "192.168.1.2", true
			key := strings.Repeat("a", 64)
			s.SetDeviceAudio(key, DeviceAudioState{Muted: true})
			if err := SaveSettings(dir, s); err != nil {
				t.Fatal(err)
			}
			var called bool
			backend := Backend{
				ForgetRemote: func() error {
					called = true
					if tc.fail {
						return errors.New("config still in use")
					}
					return nil
				},
				RemoteStatus: func() (string, error) { return "No remote configuration imported", errors.New("absent") },
			}
			u := desktopWindow{controller: NewController(backend), backend: backend, directory: dir,
				settings: s.Clone(), headlessTest: true, jobs: make(chan uiResult, 1)}
			if tc.saveFailed {
				u.directory = dir + "/desktop-v1.json" // A regular file, even when running as root.
			}
			var warning string
			u.modalRunner = func(kind, title, message string) (bool, string) {
				if kind == "error" {
					warning = message
				}
				return tc.confirm, ""
			}
			forget := func() {
				t.Helper()
				u.action(idForget)
				for deadline := time.Now().Add(3 * time.Second); u.busy; {
					if time.Now().After(deadline) {
						t.Fatal("Forget did not finish")
					}
					time.Sleep(time.Millisecond)
					u.tick()
				}
			}
			forget()
			if called != tc.confirm {
				t.Fatalf("called=%v, confirmed=%v", called, tc.confirm)
			}
			if tc.fail && warning != "config still in use" {
				t.Fatalf("missing backend error: %q", warning)
			}
			if tc.saveFailed {
				if !strings.Contains(warning, "Save settings") {
					t.Fatalf("missing recovery instruction after partial failure: %q", warning)
				}
				if got, err := LoadSettings(dir); err != nil || !got.Equal(s) || !u.settings.Equal(s) {
					t.Fatalf("failed save changed the last saved settings: %+v, %v", got, err)
				}
				// Forget is idempotent. Retry after storage recovers.
				warning, u.directory = "", dir
				forget()
			}
			if tc.confirm && !tc.fail {
				if warning != "" {
					t.Fatalf("unexpected warning after Forget: %q", warning)
				}
				s.Remote = false
				if err := u.validateRemote(u.settings); err != nil {
					t.Errorf("Forget left startup dependent on the removed config: %v", err)
				}
			}
			if !u.settings.Equal(s) {
				t.Errorf("in-memory profile after Forget = %+v, want %+v", u.settings, s)
			}
			if got, err := LoadSettings(dir); err != nil || !got.Equal(s) {
				t.Errorf("saved profile after Forget = %+v, want %+v, err=%v", got, s, err)
			}
		})
	}
}

func TestLinuxQuitDrainsForgetRemote(t *testing.T) {
	release := make(chan struct{})
	b := Backend{
		ForgetRemote: func() error { <-release; return nil },
		RemoteStatus: func() (string, error) { return "No remote configuration imported", nil },
	}
	u := desktopWindow{controller: NewController(b), backend: b, directory: t.TempDir(),
		settings: Defaults(), headlessTest: true, jobs: make(chan uiResult, 1)}
	u.settings.Remote = true
	if err := SaveSettings(u.directory, u.settings); err != nil {
		t.Fatal(err)
	}
	u.work(u.forgetRemote)
	u.action(idExit)
	close(release)
	if u.destroyed || !u.closing {
		t.Fatal("Quit skipped a pending settings change")
	}
	select {
	case result := <-u.jobs:
		u.jobs <- result
	case <-time.After(5 * time.Second):
		t.Fatal("Forget never finished")
	}
	u.tick()
	if got, err := LoadSettings(u.directory); err != nil || got.Remote || !u.destroyed {
		t.Fatalf("Quit must save LAN-only mode before closing: %+v, closed=%v, err=%v", got, u.destroyed, err)
	}
}
