//go:build windows

package desktop

import (
	"errors"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

// COLORREF values use 0x00BBGGRR.
type controlPalette struct {
	Surface, SurfacePressed, Card, Input, Disabled         uint32
	Text, MutedText, DisabledText                          uint32
	Border, InputBorder, Accent, AccentPressed, AccentText uint32
	TabBg, TabActiveBg                                     uint32
	DestructiveBg, DestructivePressed, DestructiveBorder   uint32
	DestructiveText, ListSelect, ListSelectText            uint32
	Connected, Attention                                   uint32
}

type themeMeasureItem struct {
	Type, ID, ItemID, Width, Height uint32
	Data                            uintptr
}
type themeComboBoxInfo struct {
	Size              uint32
	Item, Button      rect
	ButtonState       uint32
	Combo, Edit, List uintptr
}
type themePaintStruct struct {
	DC              uintptr
	Erase           int32
	Paint           rect
	Restore, Update int32
	Reserved        [32]byte
}

var (
	themeSetWindowTheme = windows.NewLazySystemDLL("uxtheme.dll").NewProc("SetWindowTheme")
	themeDwmAttribute   = windows.NewLazySystemDLL("dwmapi.dll").NewProc("DwmSetWindowAttribute")
	themeComctl32       = windows.NewLazySystemDLL("comctl32.dll")
	themeSetSubclass    = themeComctl32.NewProc("SetWindowSubclass")
	themeRemoveSubclass = themeComctl32.NewProc("RemoveWindowSubclass")
	themeDefSubclass    = themeComctl32.NewProc("DefSubclassProc")
	themeSubclass       uintptr
)

func init() { themeSubclass = windows.NewCallback(themeControlProcedure) }

const (
	themeCheckbox       = 1
	themeCombo          = 2
	themePairingDetails = 3
	themeStatic         = 4
)

func themeSystemColor(index uintptr) uint32 {
	value, _, _ := getSystemColor.Call(index)
	return uint32(value)
}
func themeVisualStyle(hwnd uintptr, highContrast bool) {
	if highContrast {
		themeSetWindowTheme.Call(hwnd, 0, 0)
		return
	}
	empty := wide("")
	themeSetWindowTheme.Call(hwnd, uintptr(unsafe.Pointer(empty)), uintptr(unsafe.Pointer(empty)))
	runtime.KeepAlive(empty)
}

func (u *desktopWindow) updateControlTheme() {
	u.palette = controlPalette{
		Surface:            0x504234, // #344250 tonal button
		SurfacePressed:     0x42362B, // #2B3642
		Card:               0x41352A, // #2A3541 elevated card surface
		Input:              0x2A221B, // #1B222A inset input/list field
		Disabled:           0x3B3025, // #25303B
		Text:               0xF2EEE9, // #E9EEF2
		MutedText:          0xD2C8BD, // #BDC8D2
		DisabledText:       0x8E7E6E, // #6E7E8E
		Border:             0x665646, // #465666 tonal button border
		InputBorder:        0x514539, // #394551 card/input border
		Accent:             u.gold,   // #D4AC45 primary gold
		AccentPressed:      0x379BC2, // #C29B37
		AccentText:         0x221C16, // #161C22
		TabBg:              0x3B3026, // #26303B
		TabActiveBg:        0x263235, // #353226 gold-tinted active tab
		DestructiveBg:      0x2B273E, // #3E272B
		DestructivePressed: 0x221E33, // #331E22
		DestructiveBorder:  0x47427A, // #7A4247
		DestructiveText:    0x828BF2, // #F28B82
		ListSelect:         0x5C4835, // #35485C
		ListSelectText:     0xFFFFFF,
		Connected:          0x9AD46A, // #6AD49A
		Attention:          0x828BF2, // #F28B82
	}
	if u.highContrast {
		bg := themeSystemColor(5)
		btnFace := themeSystemColor(15)
		btnText := themeSystemColor(18)
		disabledText := themeSystemColor(17)
		border := themeSystemColor(8)
		accent := themeSystemColor(13)
		accentText := themeSystemColor(14)
		u.palette = controlPalette{
			Surface:            btnFace,
			SurfacePressed:     accent,
			Card:               bg,
			Input:              bg,
			Disabled:           btnFace,
			Text:               btnText,
			MutedText:          btnText,
			DisabledText:       disabledText,
			Border:             border,
			InputBorder:        border,
			Accent:             accent,
			AccentPressed:      accent,
			AccentText:         accentText,
			TabBg:              btnFace,
			TabActiveBg:        accent,
			DestructiveBg:      btnFace,
			DestructivePressed: accent,
			DestructiveBorder:  border,
			DestructiveText:    btnText,
			ListSelect:         accent,
			ListSelectText:     accentText,
			Connected:          accent,
			Attention:          accent,
		}
	}
	if u.hwnd != 0 {
		dark := uint32(1)
		caption, text, border := u.background, u.foreground, u.panel
		if u.highContrast {
			dark = 0
			caption, text, border = 0xFFFFFFFF, 0xFFFFFFFF, 0xFFFFFFFF
		}
		// These documented attributes are best effort on older Windows builds.
		for _, attribute := range []struct{ id, value uint32 }{{20, dark}, {34, border}, {35, caption}, {36, text}} {
			value := attribute.value
			themeDwmAttribute.Call(u.hwnd, uintptr(attribute.id), uintptr(unsafe.Pointer(&value)), unsafe.Sizeof(value))
		}
	}
	for _, c := range u.controls {
		switch c.class {
		case "BUTTON", "COMBOBOX", "LISTBOX", "EDIT":
			themeVisualStyle(c.handle, u.highContrast)
		}
		invalidateRect.Call(c.handle, 0, 1)
	}
}

func (u *desktopWindow) themeControl(hwnd uintptr, class string, style uintptr) error {
	switch class {
	case "BUTTON", "COMBOBOX", "LISTBOX", "EDIT":
		themeVisualStyle(hwnd, u.highContrast)
	}
	kind := uintptr(0)
	if class == "BUTTON" && style&0xF == 3 { // Keep BS_AUTOCHECKBOX's native behavior.
		kind = themeCheckbox
	} else if class == "COMBOBOX" {
		kind = themeCombo
	} else if u.controlByHandle[hwnd] == idPending {
		kind = themePairingDetails
	} else if class == "STATIC" && style&0x1F != 0xD { // Keep SS_OWNERDRAW QR panels owner-drawn.
		kind = themeStatic
	}
	if kind != 0 {
		ok, _, _ := themeSetSubclass.Call(hwnd, themeSubclass, 1, kind)
		if ok == 0 {
			return errors.New("cannot apply the Windows control theme")
		}
	}
	return nil
}

func (u *desktopWindow) resizeControl(hwnd uintptr, class string) {
	height := uintptr(u.scale(24))
	switch class {
	case "COMBOBOX":
		send(hwnd, 0x153, 0, height)           // CB_SETITEMHEIGHT: fixed list rows.
		send(hwnd, 0x153, ^uintptr(0), height) // Selection field is index -1.
	case "LISTBOX":
		send(hwnd, 0x1A0, 0, height) // LB_SETITEMHEIGHT.
	}
}

func (u *desktopWindow) measureControl(lparam uintptr) bool {
	var item themeMeasureItem
	moveMemory.Call(uintptr(unsafe.Pointer(&item)), lparam, unsafe.Sizeof(item))
	if item.Type != 2 && item.Type != 3 { // ODT_LISTBOX / ODT_COMBOBOX.
		return false
	}
	// This can arrive inside CreateWindow, before the control is in u.controls.
	item.Height = uint32(u.scale(24))
	moveMemory.Call(lparam, uintptr(unsafe.Pointer(&item)), unsafe.Sizeof(item))
	return true
}

func themeFill(dc uintptr, area rect, color uint32) {
	brush, _, _ := gdi32.NewProc("GetStockObject").Call(18) // DC_BRUSH; no owned GDI object.
	gdi32.NewProc("SetDCBrushColor").Call(dc, uintptr(color))
	fillRect.Call(dc, uintptr(unsafe.Pointer(&area)), brush)
}
func themeFrame(dc uintptr, area rect, color uint32) {
	brush, _, _ := gdi32.NewProc("GetStockObject").Call(18)
	gdi32.NewProc("SetDCBrushColor").Call(dc, uintptr(color))
	user32.NewProc("FrameRect").Call(dc, uintptr(unsafe.Pointer(&area)), brush)
}
func themeRoundedRect(dc uintptr, area rect, radius int, fillColor, borderColor uint32) {
	saved, _, _ := gdi32.NewProc("SaveDC").Call(dc)
	defer gdi32.NewProc("RestoreDC").Call(dc, saved)
	brush, _, _ := gdi32.NewProc("GetStockObject").Call(18) // DC_BRUSH
	pen, _, _ := gdi32.NewProc("GetStockObject").Call(19)   // DC_PEN
	gdi32.NewProc("SelectObject").Call(dc, brush)
	gdi32.NewProc("SelectObject").Call(dc, pen)
	gdi32.NewProc("SetDCBrushColor").Call(dc, uintptr(fillColor))
	gdi32.NewProc("SetDCPenColor").Call(dc, uintptr(borderColor))
	r := uintptr(max(radius*2, 0))
	gdi32.NewProc("RoundRect").Call(dc, uintptr(area.Left), uintptr(area.Top), uintptr(area.Right), uintptr(area.Bottom), r, r)
}
func themeInset(area rect, inset int) rect {
	d := int32(inset)
	return rect{area.Left + d, area.Top + d, area.Right - d, area.Bottom - d}
}
func themeEnabled(hwnd uintptr) bool {
	value, _, _ := user32.NewProc("IsWindowEnabled").Call(hwnd)
	return value != 0
}
func (u *desktopWindow) themeTextFont(dc uintptr, area rect, text string, color uint32, flags uintptr, font uintptr) {
	if font == 0 {
		font = u.font
	}
	gdi32.NewProc("SelectObject").Call(dc, font)
	gdi32.NewProc("SetBkMode").Call(dc, 1) // TRANSPARENT: never embossed.
	setTextColor.Call(dc, uintptr(color))
	wideText := wide(text)
	draw := user32.NewProc("DrawTextW")
	if flags&0x10 != 0 { // DT_WORDBREAK: DT_VCENTER only works on single lines.
		measure := area
		draw.Call(dc, uintptr(unsafe.Pointer(wideText)), ^uintptr(0), uintptr(unsafe.Pointer(&measure)), flags|0x400) // DT_CALCRECT
		area.Top += max(0, (area.Bottom-measure.Bottom)/2)
	} else {
		flags |= 4 | 0x20 // DT_VCENTER | DT_SINGLELINE
	}
	draw.Call(dc, uintptr(unsafe.Pointer(wideText)), ^uintptr(0), uintptr(unsafe.Pointer(&area)), flags|0x8000)
	runtime.KeepAlive(wideText)
	runtime.KeepAlive(&area)
}
func (u *desktopWindow) themeText(dc uintptr, area rect, text string, color uint32, flags uintptr) {
	u.themeTextFont(dc, area, text, color, flags, u.font)
}
func themeItemText(hwnd uintptr, kind, index uint32) string {
	if index == ^uint32(0) {
		return ""
	}
	lengthMessage, textMessage := uint32(0x149), uint32(0x148) // CB_GETLBTEXTLEN / TEXT.
	if kind == 2 {
		lengthMessage, textMessage = 0x18A, 0x189 // LB_GETTEXTLEN / TEXT.
	}
	length := int32(send(hwnd, lengthMessage, uintptr(index), 0))
	if length < 0 || length > 8191 {
		return ""
	}
	buffer := make([]uint16, int(length)+1)
	if int32(sendPointer(hwnd, textMessage, uintptr(index), &buffer[0])) < 0 {
		return ""
	}
	return windows.UTF16ToString(buffer)
}

func (u *desktopWindow) drawControl(item *drawItem) bool {
	if item.Type != 2 && item.Type != 3 && item.Type != 4 {
		return false
	}
	saved, _, _ := gdi32.NewProc("SaveDC").Call(item.DC)
	defer gdi32.NewProc("RestoreDC").Call(item.DC, saved)
	disabled := item.State&4 != 0 || !themeEnabled(item.Window)
	selected := item.State&1 != 0
	area := item.Rect
	area.Left += int32(u.scale(8))
	area.Right -= int32(u.scale(8))
	if item.Type == 4 {
		id := int(item.ID)
		c := u.controls[id]
		activeTab := false
		for _, tab := range desktopTabs {
			if id == tab.id && u.page == tab.page {
				activeTab = true
			}
		}
		background, border, foreground := u.palette.Surface, u.palette.Border, u.palette.Text
		font := u.font
		switch c.buttonRole {
		case buttonRolePrimary:
			background, border, foreground = u.palette.Accent, u.palette.Accent, u.palette.AccentText
			font = u.boldFont
			if selected {
				background = u.palette.AccentPressed
			}
		case buttonRoleDestructive:
			background, border, foreground = u.palette.DestructiveBg, u.palette.DestructiveBorder, u.palette.DestructiveText
			font = u.boldFont
			if selected {
				background = u.palette.DestructivePressed
			}
		case buttonRoleTab:
			if activeTab {
				background, border, foreground = u.palette.TabActiveBg, u.palette.Accent, u.palette.Accent
				if u.highContrast {
					foreground = u.palette.AccentText
				}
				font = u.boldFont
			} else {
				background, border, foreground = u.palette.TabBg, u.palette.InputBorder, u.palette.MutedText
				if selected {
					background, foreground = u.palette.Surface, u.palette.Text
				}
			}
		default:
			if selected {
				background = u.palette.SurfacePressed
				if u.highContrast {
					foreground = u.palette.AccentText
				}
			}
		}
		if disabled {
			background, border, foreground = u.palette.Disabled, u.palette.InputBorder, u.palette.DisabledText
			font = u.font
		}
		if u.highContrast {
			themeFill(item.DC, item.Rect, background)
			themeFrame(item.DC, item.Rect, border)
		} else {
			parentBg := u.background
			if c.page == -2 {
				parentBg = u.palette.TabActiveBg
			} else if u.controlOnCard(id, c) {
				parentBg = u.panel
			}
			themeFill(item.DC, item.Rect, parentBg)
			themeRoundedRect(item.DC, item.Rect, u.scale(6), background, border)
		}
		flags := uintptr(1) // DT_CENTER; preserve actual control mnemonics.
		if item.State&0x100 != 0 {
			flags |= 0x100000 // DT_HIDEPREFIX.
		}
		label := textAt(item.Window)
		if c.buttonRole == buttonRoleTab {
			label = windowsTabPaintedLabel(label)
		}
		u.themeTextFont(item.DC, area, label, foreground, flags, font)
		if item.State&0x10 != 0 && item.State&0x200 == 0 && !disabled {
			focus := themeInset(item.Rect, u.scale(3))
			if u.highContrast {
				user32.NewProc("DrawFocusRect").Call(item.DC, uintptr(unsafe.Pointer(&focus)))
			} else {
				color := u.palette.Accent
				if c.buttonRole == buttonRolePrimary {
					color = u.palette.AccentText
				}
				themeFrame(item.DC, focus, color)
			}
		}
		return true
	}

	if item.Type == 3 && item.State&0x1000 != 0 {
		selected = false // Closed selection field; focus is shown on its frame.
	}
	background, foreground := u.palette.Input, u.palette.Text
	if selected {
		background, foreground = u.palette.ListSelect, u.palette.ListSelectText
	}
	if disabled {
		background, foreground = u.palette.Disabled, u.palette.DisabledText
	}
	themeFill(item.DC, item.Rect, background)
	text := themeItemText(item.Window, item.Type, item.ItemID)
	u.themeText(item.DC, area, text, foreground, 0x800) // DT_NOPREFIX for literal device labels.
	if item.State&0x10 != 0 && item.State&0x200 == 0 && !disabled {
		focus := themeInset(item.Rect, u.scale(2))
		if u.highContrast {
			user32.NewProc("DrawFocusRect").Call(item.DC, uintptr(unsafe.Pointer(&focus)))
		} else {
			themeFrame(item.DC, focus, u.palette.Accent)
		}
	}
	return true
}

func (u *desktopWindow) drawCheckbox(hwnd, dc uintptr) {
	saved, _, _ := gdi32.NewProc("SaveDC").Call(dc)
	defer gdi32.NewProc("RestoreDC").Call(dc, saved)
	var area rect
	getClientRect.Call(hwnd, uintptr(unsafe.Pointer(&area)))
	enabledControl := themeEnabled(hwnd)
	background := u.palette.Card
	foreground := u.palette.Text
	if !enabledControl {
		foreground = u.palette.DisabledText
	}
	themeFill(dc, area, background)
	size := int32(u.scale(16))
	top := (area.Bottom - size) / 2
	box := rect{int32(u.scale(2)), top, int32(u.scale(2)) + size, top + size}
	if checked(hwnd) {
		fill, border, checkColor := u.palette.Accent, u.palette.Accent, u.palette.AccentText
		if !enabledControl {
			fill, border, checkColor = u.palette.Disabled, u.palette.InputBorder, u.palette.DisabledText
		}
		themeRoundedRect(dc, box, u.scale(3), fill, border)
		u.themeTextFont(dc, box, "✓", checkColor, 1|0x800, u.boldFont)
	} else {
		fill, border := u.palette.Input, u.palette.Border
		if !enabledControl {
			fill, border = u.palette.Disabled, u.palette.InputBorder
		}
		themeRoundedRect(dc, box, u.scale(3), fill, border)
	}
	label := area
	label.Left = box.Right + int32(u.scale(8))
	label.Right -= int32(u.scale(4))
	uiState := send(hwnd, 0x129, 0, 0) // WM_QUERYUISTATE.
	flags := uintptr(0)
	if uiState&2 != 0 {
		flags |= 0x100000
	}
	if u.controlByHandle[hwnd] == idPhoneFieldBool {
		flags |= 0x10 // DT_WORDBREAK
	}
	u.themeText(dc, label, textAt(hwnd), foreground, flags)
	if send(hwnd, 0xF2, 0, 0)&8 != 0 && uiState&1 == 0 { // BST_FOCUS.
		focus := themeInset(area, u.scale(1))
		themeFrame(dc, focus, u.palette.Accent)
	}
}

func (u *desktopWindow) drawComboFrame(hwnd, dc uintptr) {
	var info themeComboBoxInfo
	info.Size = uint32(unsafe.Sizeof(info))
	ok, _, _ := user32.NewProc("GetComboBoxInfo").Call(hwnd, uintptr(unsafe.Pointer(&info)))
	if ok == 0 {
		return
	}
	saved, _, _ := gdi32.NewProc("SaveDC").Call(dc)
	defer gdi32.NewProc("RestoreDC").Call(dc, saved)
	background, foreground := u.palette.Input, u.palette.MutedText
	if !themeEnabled(hwnd) {
		background, foreground = u.palette.Disabled, u.palette.DisabledText
	} else if info.ButtonState&8 != 0 { // STATE_SYSTEM_PRESSED.
		background, foreground = u.palette.Surface, u.palette.Text
	}
	if info.ButtonState&0x8000 == 0 { // STATE_SYSTEM_INVISIBLE.
		themeFill(dc, info.Button, background)
		u.themeText(dc, info.Button, "▾", foreground, 1|0x800)
	}
	var area rect
	getClientRect.Call(hwnd, uintptr(unsafe.Pointer(&area)))
	innerColor := u.palette.Input
	if !themeEnabled(hwnd) {
		innerColor = u.palette.Disabled
	}
	themeFrame(dc, themeInset(area, 1), innerColor)
	themeFrame(dc, area, u.palette.InputBorder)
}

func (u *desktopWindow) drawDisabledStatic(hwnd, dc uintptr) {
	saved, _, _ := gdi32.NewProc("SaveDC").Call(dc)
	defer gdi32.NewProc("RestoreDC").Call(dc, saved)
	var area rect
	getClientRect.Call(hwnd, uintptr(unsafe.Pointer(&area)))
	id, known := u.controlByHandle[hwnd]
	c := u.controls[id]
	background := u.background
	if known && c.page == -2 {
		background = u.palette.TabActiveBg
	} else if known && u.controlOnCard(id, c) {
		background = u.panel
	}
	themeFill(dc, area, background)
	font := send(hwnd, 0x31, 0, 0) // WM_GETFONT
	if font == 0 {
		font = u.font
	}
	gdi32.NewProc("SelectObject").Call(dc, font)
	gdi32.NewProc("SetBkMode").Call(dc, 1) // TRANSPARENT: never embossed.
	setTextColor.Call(dc, uintptr(u.palette.DisabledText))
	flags := uintptr(0x10) // DT_WORDBREAK: matches default SS_LEFT wrapping.
	style, _, _ := user32.NewProc("GetWindowLongPtrW").Call(hwnd, ^uintptr(15))
	if style&0x80 != 0 { // SS_NOPREFIX
		flags |= 0x800 // DT_NOPREFIX
	} else if send(hwnd, 0x129, 0, 0)&2 != 0 { // WM_QUERYUISTATE / UISF_HIDEACCEL
		flags |= 0x100000 // DT_HIDEPREFIX
	}
	wideText := wide(textAt(hwnd))
	user32.NewProc("DrawTextW").Call(dc, uintptr(unsafe.Pointer(wideText)), ^uintptr(0), uintptr(unsafe.Pointer(&area)), flags)
	runtime.KeepAlive(wideText)
	runtime.KeepAlive(&area)
}

func themeControlProcedure(hwnd uintptr, message uint32, wparam, lparam, subclassID, kind uintptr) uintptr {
	if message == 0x82 { // WM_NCDESTROY: never retain a subclass after HWND reuse.
		themeRemoveSubclass.Call(hwnd, themeSubclass, subclassID)
		r, _, _ := themeDefSubclass.Call(hwnd, uintptr(message), wparam, lparam)
		return r
	}
	u := activeWindow
	if u != nil && !u.highContrast && (kind == themeCheckbox || (kind == themeStatic && !themeEnabled(hwnd))) {
		switch message {
		case 0x14: // Complete custom painting erases the entire client area.
			return 1
		case 0xF:
			var paint themePaintStruct
			dc, _, _ := user32.NewProc("BeginPaint").Call(hwnd, uintptr(unsafe.Pointer(&paint)))
			if dc != 0 {
				if kind == themeCheckbox {
					u.drawCheckbox(hwnd, dc)
				} else {
					u.drawDisabledStatic(hwnd, dc)
				}
			}
			user32.NewProc("EndPaint").Call(hwnd, uintptr(unsafe.Pointer(&paint)))
			return 0
		case 0x317, 0x318:
			if wparam != 0 {
				if kind == themeCheckbox {
					u.drawCheckbox(hwnd, wparam)
				} else {
					u.drawDisabledStatic(hwnd, wparam)
				}
			}
			return 0
		}
	}
	r, _, _ := themeDefSubclass.Call(hwnd, uintptr(message), wparam, lparam)
	if kind == themePairingDetails {
		// The read-only multiline EDIT claims Tab. Let IsDialogMessage
		// navigate in either direction, including in high contrast.
		if message == 0x87 && wparam == 9 { // WM_GETDLGCODE, VK_TAB
			return r &^ 0x4 // DLGC_WANTALLKEYS
		}
		return r
	}
	if u == nil || u.highContrast {
		return r
	}
	if kind == themeStatic {
		if message == 0xA || (!themeEnabled(hwnd) && (message == 0xC || message == 0x30)) {
			// Switch cleanly between native enabled and flat disabled painting.
			invalidateRect.Call(hwnd, 0, 0)
		}
		return r
	}
	if kind == themeCombo && (message == 0xF || message == 0x317 || message == 0x318) {
		dc := wparam
		if message == 0xF {
			dc, _, _ = user32.NewProc("GetDC").Call(hwnd)
			defer user32.NewProc("ReleaseDC").Call(hwnd, dc)
		}
		if dc != 0 {
			u.drawComboFrame(hwnd, dc)
		}
	}
	switch message {
	case 0x7, 0x8, 0xA, 0xC, 0x30, 0xF1, 0xF3, 0x127, 0x128, 0x143, 0x14B, 0x14E, 0x31A:
		// Native BUTTON can repaint during state changes without WM_PAINT.
		// Repaint our flat appearance after preserving its native behavior/state.
		invalidateRect.Call(hwnd, 0, 0)
	case 0x100, 0x101, 0x201, 0x202, 0x14F:
		if kind == themeCombo {
			// Native combo input/dropdown changes can redraw its arrow directly.
			invalidateRect.Call(hwnd, 0, 0)
		}
	}
	return r
}
