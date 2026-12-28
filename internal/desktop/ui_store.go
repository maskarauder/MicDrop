// SPDX-License-Identifier: MPL-2.0
//go:build windows || (darwin && arm64) || (linux && amd64)

package desktop

import qrcode "github.com/skip2/go-qrcode"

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
	storeNext  = "Start the host if needed. In Phones, use Pair a phone for a new code. Scan it in MicDrop."
)
