// SPDX-License-Identifier: MPL-2.0

//go:build windows

package desktop

import (
	"maps"
	"syscall"
	"testing"
	"unsafe"
)

// The message area shows one line. In the smallest window, every sentence
// about an ended session has to fit it in the font the window really uses.
func TestWindowsSessionEndingsFitTheMessageLine(t *testing.T) {
	w := newInstallWindow(t)
	dpi, _, _ := getDPI.Call(w.hwnd)
	if ok, _, _ := setWindowPos.Call(w.hwnd, 0, 0, 0, 720*dpi/96, 700*dpi/96, 0x16); ok == 0 {
		t.Fatal("resize failed")
	}
	message := w.child(idMessage)
	var line rect
	getClientRect.Call(message, uintptr(unsafe.Pointer(&line)))
	dc, _, _ := user32.NewProc("GetDC").Call(message)
	if dc == 0 || line.Right == 0 {
		t.Fatal("message area unavailable", dc, line)
	}
	defer user32.NewProc("ReleaseDC").Call(message, dc)
	font, _, _ := sendMessage.Call(message, 0x31, 0, 0) // WM_GETFONT
	previous, _, _ := gdi32.NewProc("SelectObject").Call(dc, font)
	defer gdi32.NewProc("SelectObject").Call(dc, previous)
	widest := int32(0)
	messages := maps.Clone(sessionEndings)
	messages["audio_session_lost (capture)"] = captureFailureMessage
	// A failed setup can replace the generic ending with device-specific advice.
	for _, s := range []Settings{{CaptureDevice: "missing"}, {MicrophoneDevice: "missing"}} {
		if err := ValidateDevices(s, nil); err != nil {
			messages[err.Error()] = SessionSetupMessage(err)
		}
	}
	for reason, text := range messages {
		units, err := syscall.UTF16FromString(text)
		if err != nil {
			t.Fatal(err)
		}
		var size struct{ width, height int32 }
		if ok, _, _ := gdi32.NewProc("GetTextExtentPoint32W").Call(dc, uintptr(unsafe.Pointer(&units[0])), uintptr(len(units)-1), uintptr(unsafe.Pointer(&size))); ok == 0 {
			t.Fatal("could not measure", reason)
		}
		if size.width > line.Right {
			t.Errorf("%q is %d pixels wide, and the message line has %d: %q", reason, size.width, line.Right, text)
		}
		widest = max(widest, size.width)
	}
	t.Logf("widest sentence %d of %d pixels at %d DPI", widest, line.Right, dpi)
}
