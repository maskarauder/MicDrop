// SPDX-License-Identifier: MPL-2.0
//go:build windows

package desktop

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/maskarauder/MicDrop/internal/i18n"
)

func TestWindowsDesktopControlsLocalized(t *testing.T) {
	defer i18n.SetLocale("en")

	for _, loc := range []string{"es", "de", "ja"} {
		t.Run(loc, func(t *testing.T) {
			i18n.SetLocale(loc)
			class := fmt.Sprintf("MicDrop.Desktop.I18n.%s.%d.%d", loc, os.Getpid(), time.Now().UnixNano())
			started := make(chan func(Event), 1)
			finished := make(chan error, 1)
			backend := Backend{
				Networks: func() ([]Network, error) { return []Network{{Interface: "Test LAN", Address: "192.168.1.50"}}, nil },
				Run: func(ctx context.Context, _ Settings, _ <-chan Command, emit func(Event)) error {
					emit(Event{Kind: "ready", Message: i18n.Tf("connection.lan_control", "addr", "192.168.1.50:9844"), ReplaceOnStop: true})
					started <- emit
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
			s.Interface = "Test LAN"
			s.Notifications = false
			if err := SaveSettings(dir, s); err != nil {
				t.Fatal(err)
			}
			go func() { finished <- runWindow(backend, dir, true, class) }()
			select {
			case <-started:
			case err := <-finished:
				t.Fatalf("window did not start in %s: %v", loc, err)
			case <-time.After(10 * time.Second):
				t.Fatalf("window startup timed out in %s", loc)
			}
			classPtr := wide(class)
			hwnd, _, _ := findWindow.Call(uintptr(unsafe.Pointer(classPtr)), 0)
			runtime.KeepAlive(classPtr)
			if hwnd == 0 {
				t.Fatalf("test window missing for %s", loc)
			}
			defer func() {
				postMessage.Call(hwnd, 0x111, uintptr(idExit), 0)
				select {
				case err := <-finished:
					if err != nil {
						t.Error(err)
					}
				case <-time.After(10 * time.Second):
					t.Error("Exit timed out")
				}
			}()

			child := func(id int) uintptr {
				h, _, _ := user32.NewProc("GetDlgItem").Call(hwnd, uintptr(id))
				return h
			}
			checkFits := func(id int, labels ...string) {
				t.Helper()
				ctrl := child(id)
				var area rect
				getClientRect.Call(ctrl, uintptr(unsafe.Pointer(&area)))
				dc, _, _ := user32.NewProc("GetDC").Call(ctrl)
				if dc == 0 || area.Right == 0 {
					t.Fatalf("control %d area unavailable", id)
				}
				defer user32.NewProc("ReleaseDC").Call(ctrl, dc)
				font := send(ctrl, 0x31, 0, 0)
				prev, _, _ := gdi32.NewProc("SelectObject").Call(dc, font)
				defer gdi32.NewProc("SelectObject").Call(dc, prev)
				for _, lbl := range labels {
					needed := area
					text := wide(lbl)
					height, _, _ := user32.NewProc("DrawTextW").Call(dc, uintptr(unsafe.Pointer(text)), ^uintptr(0), uintptr(unsafe.Pointer(&needed)), 0x400|0x10)
					runtime.KeepAlive(text)
					if height == 0 || needed.Right > area.Right || needed.Bottom > area.Bottom {
						t.Errorf("[%s] control %d label %q needs %+v, have %+v", loc, id, lbl, needed, area)
					}
				}
			}

			checkFits(idStatus,
				i18n.T("status.restoring"),
				i18n.T("status.ready"),
				i18n.Plural("status.phones_connected", 4, "count", "4"),
			)
			checkFits(idDeviceMicStatus,
				strings.ReplaceAll(i18n.T("metrics.duplex_mic_muted"), "\n", "\r\n"),
				strings.ReplaceAll(i18n.T("metrics.duplex_mic_waiting"), "\n", "\r\n"),
			)

			// Verify hidden combo labels strip Win32 mnemonics (including Japanese "(&D)") cleanly.
			send(hwnd, 0x111, uintptr(idConnection), 0)
			if hiddenCapture := textAt(child(idCaptureLabel)); strings.Contains(hiddenCapture, "&") || strings.Contains(hiddenCapture, "(D)") {
				t.Errorf("[%s] hidden capture label kept mnemonic artifact: %q", loc, hiddenCapture)
			}

			// Verify all primary controls stay within client bounds across every page.
			var client rect
			getClientRect.Call(hwnd, uintptr(unsafe.Pointer(&client)))
			for _, pageID := range []int{idAudio, idConnection, idPhones, idOptions, idGetApp} {
				send(hwnd, 0x111, uintptr(pageID), 0)
				for _, id := range []int{idStart, idStop, idDeviceSettings, idDeviceMute, idDeviceDeafen, idAudio, idConnection, idPhones, idOptions, idGetApp, idSave, idLogs, idExit, idMessage, idStoreGuide, idStoreNext} {
					var bounds rect
					user32.NewProc("GetWindowRect").Call(child(id), uintptr(unsafe.Pointer(&bounds)))
					user32.NewProc("MapWindowPoints").Call(0, hwnd, uintptr(unsafe.Pointer(&bounds)), 2)
					if bounds.Left < 0 || bounds.Top < 0 || bounds.Right > client.Right || bounds.Bottom > client.Bottom {
						t.Errorf("[%s] page %d control %d outside client %+v: %+v", loc, pageID, id, client, bounds)
					}
				}
			}
		})
	}
}
