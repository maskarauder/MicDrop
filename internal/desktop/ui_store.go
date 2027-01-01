// SPDX-License-Identifier: MPL-2.0
//go:build windows || (darwin && arm64) || (linux && amd64)

package desktop

import (
	"strconv"

	"github.com/maskarauder/MicDrop/internal/i18n"
	"github.com/maskarauder/MicDrop/internal/pairing"
	"github.com/maskarauder/MicDrop/internal/session"
	qrcode "github.com/skip2/go-qrcode"
)

// The device settings editor uses page 4 and has no tab.
const storePage = 5

const (
	idGetApp = 200 + iota
	idPlayQR
	idAppleQR
	idPlayStore
	idAppleStore
	idStoreGuide
	idStoreNext
)

const (
	playURL  = "https://play.google.com/store/apps/details?id=com.maskarauder.micdrop"
	appleURL = "https://apps.apple.com/us/app/micdrop-audio/id6834570593"
)

var desktopTabs = [...]struct {
	id, page     int
	windowsLabel string
}{
	{idAudio, 0, "&Audio"},
	{idConnection, 1, "&Connection"},
	{idPhones, 2, "&Phones"},
	{idOptions, 3, "&Options"},
	{idGetApp, storePage, "Get phone app"},
}

func desktopTabWindowsLabel(id int) string {
	switch id {
	case idAudio:
		return i18n.T("tabs.win.audio")
	case idConnection:
		return i18n.T("tabs.win.connection")
	case idPhones:
		return i18n.T("tabs.win.phones")
	case idOptions:
		return i18n.T("tabs.win.options")
	case idGetApp:
		return i18n.T("tabs.win.get_app")
	default:
		return ""
	}
}

type storeCard struct {
	qr, button, x      int
	title, action, url string
}

// Generate only public store URLs locally. Never derive these from the host,
// its current invitation, a phone name, or the clipboard.
var storeCards = [...]storeCard{
	{idPlayQR, idPlayStore, 98, "Android 12+ (arm64)", "Open Google Play", playURL},
	{idAppleQR, idAppleStore, -298, "iPhone (iOS 17+)", "Open App Store", appleURL},
}

func localizedStoreCards() []storeCard {
	return []storeCard{
		{idPlayQR, idPlayStore, 98, i18n.T("store.android_title"), i18n.T("store.android_action"), playURL},
		{idAppleQR, idAppleStore, -298, i18n.T("store.iphone_title"), i18n.T("store.iphone_action"), appleURL},
	}
}

func storeURL(button int) string {
	for _, card := range storeCards {
		if card.button == button {
			return card.url
		}
	}
	return ""
}

func (c storeCard) bitmap() [][]bool {
	code, err := qrcode.New(c.url, qrcode.Medium)
	if err != nil {
		return nil
	}
	return code.Bitmap()
}

// Bitmap already includes the standard four-module border. The 200-point
// card has 8-point insets. Draw two pixels per point so resizing at 1x and 2x
// keeps each module the same width on both axes.
func renderStoreQR(bitmap [][]bool) ([]byte, int) {
	return renderPaddedQR(bitmap, 2*(200-2*8), 0)
}

const (
	storeGuide = "Scan with your phone camera. Pay once for the phone app. The desktop app is free."
	storeNext  = "In Connection, check your LAN adapter. Click Start host to pair or reconnect."
)

func storeGuideText() string { return i18n.T("store.guide") }
func storeNextText() string  { return i18n.T("store.next") }

// Pair a phone replaces a live invitation and can cancel a pending request.
// Follow the same snapshot as the Phones tab without copying any private data.
func (s Snapshot) storeStep(busy bool) string {
	// Start is disabled during a desktop job. The job can finish without
	// changing the controller revision, so check on every render.
	switch s.Phase {
	case "stopped":
		if busy {
			return i18n.T("store.step_busy")
		}
		if s.Failed {
			return i18n.T("store.step_failed")
		}
		return storeNextText()
	case "starting":
		return i18n.T("store.step_starting")
	case "stopping":
		return i18n.T("store.step_stopping")
	case "ready":
		// A connecting or recovering phone still uses a stream. Paused and
		// offline phones only count against the separate saved-phone limit.
		streams := 0
		for _, row := range s.Connections {
			if row.Session != 0 {
				streams++
			}
		}
		switch {
		case s.removing != "":
			return removalWaitText()
		case s.Pending.deciding:
			return decisionWaitText()
		case s.needsPairingSlot():
			return i18n.T("store.step_list_full")
		case s.Pending.ID != "":
			return i18n.T("store.step_pending")
		case streams >= session.MaxConcurrentSessions:
			return i18n.Tf("store.step_streams_full", "count", strconv.Itoa(session.MaxConcurrentSessions))
		case len(s.Phones) >= pairing.MaxDevices:
			return i18n.Tf("store.step_phones_full", "count", strconv.Itoa(pairing.MaxDevices))
		case s.Link != "":
			return i18n.T("store.step_scan")
		case len(s.Phones) > 0 && !s.HasActiveSession():
			// The phone's resume action depends on the audio mode.
			if s.SessionState == "paused" || s.SessionState == "interrupted" {
				return i18n.T("store.step_paused")
			}
			return i18n.T("store.step_paired")
		default:
			return i18n.T("store.step_new")
		}
	default:
		return storeNextText()
	}
}
