// SPDX-License-Identifier: MPL-2.0
//go:build windows || (darwin && arm64) || (linux && amd64)

package desktop

import (
	"fmt"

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

// Pair a phone replaces a live invitation and can cancel a pending request.
// Follow the same snapshot as the Phones tab without copying any private data.
func (s Snapshot) storeStep(busy bool) string {
	// Start is disabled during a desktop job. The job can finish without
	// changing the controller revision, so check on every render.
	switch s.Phase {
	case "stopped":
		if busy {
			return "Wait for MicDrop to finish. The next step will appear here."
		}
		if s.Failed {
			return "Check your settings, then retry Start host."
		}
		return storeNext
	case "starting":
		return "Wait for the host to start, then open Phones."
	case "stopping":
		return "Wait for the host to stop before starting it again."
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
			return removalWait
		case s.Pending.deciding:
			return decisionWait
		case s.needsPairingSlot():
			return "Phone list full. In Phones, review the request and the saved phones."
		case s.Pending.ID != "":
			return "Return to Phones to check the request IDs and pairing status."
		case streams >= session.MaxConcurrentSessions:
			return fmt.Sprintf("%d streams in use. Tap Stop on one phone to make room for another.", session.MaxConcurrentSessions)
		case len(s.Phones) >= pairing.MaxDevices:
			return fmt.Sprintf("%d saved phones. Only a new phone needs a free slot. Review the list in Phones.", pairing.MaxDevices)
		case s.Link != "":
			return "In MicDrop, scan the private code on the Phones tab, then tap Connect."
		case len(s.Phones) > 0 && !s.HasActiveSession():
			// The phone's resume action depends on the audio mode.
			if s.SessionState == "paused" || s.SessionState == "interrupted" {
				return "Resume on your phone when ready. New phone? Choose Phones → Pair a phone."
			}
			return "Paired phone? Tap Reconnect in MicDrop. New phone? Choose Phones → Pair a phone."
		default:
			return "For a new phone, open Phones → Pair a phone. Scan the private code in MicDrop."
		}
	default:
		return storeNext
	}
}
