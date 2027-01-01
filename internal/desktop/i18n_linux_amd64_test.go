// SPDX-License-Identifier: MPL-2.0
//go:build linux && amd64

package desktop

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/maskarauder/MicDrop/internal/i18n"
)

func TestLinuxDesktopControlsLocalizedNoOverlapOrOverflow(t *testing.T) {
	if !hasLinuxDisplay() {
		t.Skip("Linux GUI test requires DISPLAY or WAYLAND_DISPLAY")
	}
	defer i18n.SetLocale("en")

	for _, loc := range []string{"es", "de", "ja"} {
		t.Run(loc, func(t *testing.T) {
			i18n.SetLocale(loc)
			t.Setenv("XDG_CONFIG_HOME", filepath.Join(t.TempDir(), "xdg-config"))

			started := make(chan struct{}, 1)
			finished := make(chan error, 1)
			backend := Backend{
				Networks: func() ([]Network, error) { return []Network{{Interface: "eth0", Address: "192.168.1.50"}}, nil },
				Run: func(ctx context.Context, _ Settings, _ <-chan Command, emit func(Event)) error {
					emit(Event{Kind: "ready", Message: i18n.Tf("connection.lan_control", "addr", "192.168.1.50:9844"), ReplaceOnStop: true})
					select {
					case started <- struct{}{}:
					default:
					}
					<-ctx.Done()
					return nil
				},
				Devices: func() ([]AudioDevice, error) {
					return []AudioDevice{{ID: "speaker", Name: "Speakers", Default: true}}, nil
				},
				RemoteStatus: func() (string, error) { return i18n.T("connection.no_remote"), nil },
			}
			dir := t.TempDir()
			s := Defaults()
			s.Interface = "eth0"
			s.Notifications = false
			if err := SaveSettings(dir, s); err != nil {
				t.Fatal(err)
			}
			linuxMainThread <- func() {
				finished <- runWindow(backend, dir, true, true)
			}
			select {
			case <-started:
			case err := <-finished:
				t.Fatalf("window failed to start in %s: %v", loc, err)
			case <-time.After(linuxWindowStartupTimeout):
				t.Fatalf("window startup timed out in %s", loc)
			}

			uiDo := func(fn func()) {
				done := make(chan struct{})
				uiTestQueue <- func() {
					defer close(done)
					fn()
				}
				wakeTestQueue()
				select {
				case <-done:
				case <-time.After(10 * time.Second):
					t.Fatalf("UI action timed out in %s", loc)
				}
			}
			defer func() {
				uiDo(func() { triggerControlForTest(idExit, 0) })
				select {
				case err := <-finished:
					if err != nil {
						t.Error(err)
					}
				case <-time.After(15 * time.Second):
					t.Error("Linux window exit timed out")
				}
			}()

			headerFooterIDs := []int{
				idTitle, idStatus, idDeviceMicStatus, idDeviceCount, idDeviceList, idDeviceMetrics,
				idStart, idStop, idDeviceSettings, idDeviceMute, idDeviceDeafen,
				idAudio, idConnection, idPhones, idOptions, idGetApp,
				idMessage, idSave, idLogs, idExit,
			}
			for _, page := range []struct {
				id       int
				name     string
				controls []int
			}{
				{idAudio, "audio", []int{idCapture, idMicrophone, idRefreshAudio, idCableHelp}},
				{idConnection, "connection", []int{idNetwork, idRefreshNetwork, idPort, idRemote, idRemoteStatus, idImport, idForget, idFirewall}},
				{idPhones, "phones", []int{idPhoneList, idRemove, idPair, idPending, idApprove, idReject, idQR, idCopy, idExpiry}},
				{idOptions, "options", []int{idStartup, idNotifications, idSaveLogs, idLogRetention, idCheckUpdates, idCheckUpdatesNow, idUpdateStatus}},
				{idGetApp, "get-phone-app", []int{idStoreGuide, idPlayQR, idPlayStore, idAppleQR, idAppleStore, idStoreNext}},
			} {
				uiDo(func() { triggerControlForTest(page.id, 0) })
				type box struct{ id, x, y, w, h int }
				var boxes []box
				allIDs := append(append([]int(nil), headerFooterIDs...), page.controls...)
				for _, id := range allIDs {
					var ok bool
					var x, y, w, h, winW, winH int
					uiDo(func() { ok, x, y, w, h, winW, winH = controlBoundsForTest(id) })
					if !ok || w <= 0 || h <= 0 || x < 0 || y < 0 || x+w > winW || y+h > winH {
						t.Errorf("[%s] control %d outside client bounds on %s: (%d,%d,%d,%d) in %dx%d", loc, id, page.name, x, y, w, h, winW, winH)
					}
					boxes = append(boxes, box{id, x, y, w, h})
				}
				for i := 0; i < len(boxes); i++ {
					for j := i + 1; j < len(boxes); j++ {
						a, b := boxes[i], boxes[j]
						if a.x < b.x+b.w && a.x+a.w > b.x && a.y < b.y+b.h && a.y+a.h > b.y {
							t.Errorf("[%s] controls %d (%d,%d,%d,%d) and %d (%d,%d,%d,%d) overlap on %s",
								loc, a.id, a.x, a.y, a.w, a.h, b.id, b.x, b.y, b.w, b.h, page.name)
						}
					}
				}
			}

			// Verify Store page guide does not overflow mdWrapSlot into a rogue Tab stop.
			uiDo(func() { triggerControlForTest(idGetApp, 0) })
			var next int
			uiDo(func() { next = tabFromForTest(idGetApp) })
			if next != idPlayStore {
				t.Errorf("[%s] Tab from Get phone app reached %d (want %d; negative indicates slot overflow)", loc, next, idPlayStore)
			}
		})
	}
}
