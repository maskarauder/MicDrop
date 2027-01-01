// SPDX-License-Identifier: MPL-2.0
//go:build linux && amd64

package desktop

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestManualStartKeepsOfflineAudioChanges(t *testing.T) {
	for _, action := range []string{"start", "close", "stop", "error"} {
		t.Run(action, func(t *testing.T) {
			runs := make(chan Settings, 1)
			b := Backend{Run: func(ctx context.Context, settings Settings, _ <-chan Command, _ func(Event)) error {
				runs <- settings
				<-ctx.Done()
				return nil
			}}
			u := desktopWindow{controller: NewController(b), settings: Defaults(), directory: t.TempDir(), pendingStart: startNow}
			t.Cleanup(func() { <-u.controller.Stop() })
			s := u.settings.Clone()
			s.Interface, s.Port = "Test LAN", 9876
			result := uiResult{start: true, shown: s}
			key := strings.Repeat("a", 64)
			if err := u.changeDeviceAudio("stopped", DeviceConnection{Key: key}, true, false); err != nil {
				t.Fatal(err)
			}
			switch action {
			case "close":
				u.closing = true
			case "stop":
				u.cancelStart()
			case "error":
				result.err = context.Canceled
			}
			if err := u.finishStart(result); err != result.err || u.pendingStart != noStart {
				t.Fatalf("check completion: %v", err)
			}
			want := Defaults()
			if action == "start" {
				want = s
			} else if u.controller.Snapshot().Phase != "stopped" {
				t.Fatal("started despite cancellation or failure")
			}
			want.SetDeviceAudio(key, DeviceAudioState{Muted: true})
			if got, err := LoadSettings(u.directory); err != nil || !got.Equal(want) || !u.settings.Equal(want) {
				t.Fatalf("saved %+v, memory %+v, want %+v, err %v", got, u.settings, want, err)
			}
			if action == "start" {
				select {
				case got := <-runs:
					if !got.Equal(want) {
						t.Fatal("Start lost a mute from during device checks")
					}
				case <-time.After(3 * time.Second):
					t.Fatal("validated Start did not run")
				}
			}
		})
	}
}

func TestLinuxQuitDuringStartChecks(t *testing.T) {
	for _, tc := range []struct {
		name           string
		action         startAction
		stop, adapters bool
	}{
		{name: "start", action: startNow},
		{name: "canceled start", action: startNow, stop: true},
		{name: "sign-in", action: startAtSignIn},
		{name: "adapter check", action: startNow, adapters: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			entered, resume := make(chan struct{}), make(chan struct{})
			release := sync.OnceFunc(func() { close(resume) })
			defer release()
			b := Backend{
				Networks: func() ([]Network, error) {
					if tc.adapters {
						close(entered)
						<-resume
					}
					return testLAN()
				},
				Devices: func() ([]AudioDevice, error) {
					if tc.adapters {
						t.Error("Quit during adapter check still started device enumeration")
					} else {
						close(entered)
						<-resume
					}
					return []AudioDevice{{ID: "speaker", Default: true}}, nil
				},
			}
			u := desktopWindow{controller: NewController(b), backend: b, directory: t.TempDir(),
				settings: Defaults(), headlessTest: true, jobs: make(chan uiResult, 1)}
			if err := SaveSettings(u.directory, u.settings); err != nil {
				t.Fatal(err)
			}
			draft := u.settings.Clone()
			draft.Interface, draft.Port = "Test LAN", 9876
			u.beginRouteCheck(tc.action, draft)
			select {
			case <-entered:
			case <-time.After(5 * time.Second):
				t.Fatal("start check never entered the inventory")
			}
			if tc.stop {
				u.action(idStop)
			}
			u.action(idExit)
			release()
			if !u.destroyed {
				t.Error("Quit waited for a read-only start check")
			}
			select {
			case result := <-u.jobs:
				var want error
				if tc.adapters {
					want = context.Canceled
				}
				if !result.start || !errors.Is(result.err, want) {
					t.Fatalf("unexpected Start result after Quit: %+v", result)
				}
				u.jobs <- result
			case <-time.After(5 * time.Second):
				t.Fatal("start check never finished")
			}
			u.tick()
			if got, err := LoadSettings(u.directory); err != nil || !got.Equal(Defaults()) {
				t.Fatalf("Quit saved the draft: %+v, %v", got, err)
			}
		})
	}
}
