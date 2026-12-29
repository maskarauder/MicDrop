// SPDX-License-Identifier: MPL-2.0
//go:build linux && amd64

package desktop

import (
	"context"
	"strings"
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
