//go:build windows

package desktop

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/maskarauder/MicDrop/internal/i18n"
	"github.com/maskarauder/MicDrop/internal/updater"
	"github.com/maskarauder/MicDrop/internal/version"
	"golang.org/x/sys/windows"
)

const (
	wmTray  = 0x8001
	wmShow  = 0x8002
	idStart = 100 + iota
	idStop
	idAudio
	idConnection
	idPhones
	idSave
	idLogs
	idExit
	idCapture
	idMicrophone
	idRefreshAudio
	idCableHelp
	idNetwork
	idRefreshNetwork
	idPort
	idRemote
	idRemoteStatus
	idImport
	idForget
	idStartup
	idNotifications
	idPhoneList
	idRemove
	idPair
	idPending
	idApprove
	idReject
	idQR
	idCopy
	idExpiry
	idStatus
	idMessage
	idTitle
	idFirewall
	idOptions
	idSaveLogs
	idLogRetention
	idDeviceCount
	idDeviceList
	idDeviceMetrics
	idDeviceSettings
	idDeviceMute
	idDeviceDeafen
	idPhoneSettingsTitle
	idPhoneSettingsGroup
	idPhoneSettingsList
	idPhoneFieldLabel
	idPhoneFieldBool
	idPhoneFieldInt
	idPhoneFieldChoice
	idPhoneFieldEffect
	idPhoneSettingsStatus
	idPhoneSettingsApply
	idPhoneSettingsReload
	idPhoneSettingsBack
	idCheckUpdates
	idCheckUpdatesNow
	idUpdateStatus
	idUpdateBannerText
	idUpdateBannerAction
	idUpdateBannerDismiss
	idInvitationTitle
	idLogWarning
	idPhoneSettingsGroupLabel
	idPhoneSettingsListLabel
	idCaptureLabel
	idMicrophoneLabel
	idNetworkLabel
	idDeviceMicStatus
)

// The Phones and phone settings pages need this client height, in 96 DPI
// units, while the update banner shows: their last row then ends at 598 and the
// content card 86 above the window's lower edge. Below it they get the short
// layout; see layout.
const bannerFitHeight = 684

// The smallest window, in 96 DPI units. It fits a 672 high work area:
// 1920x1080 at 150 % or 1280x720 at 100 %, with a 48 high taskbar. Its client
// area is about 633 high.
const minWindowWidth, minWindowHeight = 720, 672

const stopHostCaption = "S&top host"

// A client area less than this high, in 96 DPI units, gets the compact chrome.
// Every page then still ends on the content card with the update banner
// showing, down to the smallest window. Windows of 700 and more (a client of
// 661 and more) keep the regular chrome, pixel for pixel.
const compactHeight = 660

// chrome says where the window's fixed parts go, in 96 DPI units: the update
// banner, the header, the tabs, the content card and the footer. Controls keep
// the positions that build gives them, and move by these amounts.
type chrome struct {
	push    int // How far the banner pushes the header, tabs and pages down.
	banner  int // How far the banner card and its controls move down.
	header  int // How far the header card and its controls move down.
	tabs    int // How far the tabs move down.
	card    int // How far the content card's top edge moves down.
	page    int // How far the page controls move down.
	message int // How far the footer message moves down.
	buttons int // How far the footer buttons move down.
	bottom  int // From the content card's lower edge to the client area's.
}

// chromeFor returns the regular chrome, or the compact one, which keeps 6
// between the window's parts instead of 8 to 12 and starts each page 4 closer
// to the top of the content card.
func chromeFor(compact, banner bool) chrome {
	c := chrome{bottom: 86}
	if compact {
		c = chrome{banner: -4, header: -4, tabs: -8, card: -12, page: -16, message: 8, buttons: 6, bottom: 74}
	}
	if banner {
		// The banner card is 36 high, and 8 separate it from the header, or 6.
		c.push = updateBannerHeight
		if compact {
			c.push -= 2
		}
	}
	return c
}

// shift returns how far chrome c moves control id.
func (c chrome) shift(id int, ctl control) int {
	switch {
	case ctl.page == -2:
		return c.banner
	case id == idMessage:
		return c.message
	case id == idSave || id == idLogs || id == idLogWarning || id == idExit:
		return c.buttons
	case id == idAudio || id == idConnection || id == idPhones || id == idOptions || id == idGetApp:
		return c.push + c.tabs
	case ctl.page == -1:
		return c.push + c.header
	}
	return c.push + c.page
}

// chrome returns the chrome for the window's current size and banner.
func (u *desktopWindow) chrome() chrome {
	return chromeFor(u.compact, u.updateBannerVisible)
}

type labelRole int

const (
	labelRoleBody labelRole = iota
	labelRoleTitle
	labelRoleSection
	labelRoleHint
	labelRoleStatus
)

type buttonRole int

const (
	buttonRoleDefault buttonRole = iota
	buttonRolePrimary
	buttonRoleDestructive
	buttonRoleTab
)

type control struct {
	handle           uintptr
	class            string
	accessText       string
	page, x, y, w, h int
	labelRole        labelRole
	buttonRole       buttonRole
}
type desktopWindow struct {
	hwnd, instance, icon                uintptr
	controls                            map[int]control
	controlByHandle                     map[uintptr]int
	storeCodes                          map[int][][]bool
	backend                             Backend
	controller                          *Controller
	updates                             *updateManager
	updateBannerVisible                 bool
	updateBannerOffer                   updateOffer
	shortLayout, compact                bool
	settings                            Settings
	directory                           string
	page, dpi, statusTone               int
	font, boldFont, sectionFont         uintptr
	smallFont, titleFont                uintptr
	backgroundBrush, panelBrush         uintptr
	background, panel, foreground, gold uint32
	highContrast                        bool
	palette                             controlPalette
	taskbarMessage                      uint32
	tray                                bool
	trayStatus                          string
	busy, closing, destroyed, modal     bool
	checkingInventory                   bool
	pendingStart                        startAction
	resumeHost                          atomic.Pointer[stoppedHost] // The running host that an install stopped.
	updateErr                           error                       // That install's failure, until failedUpdate lets it be shown.
	jobs                                chan uiResult
	closed                              chan struct{}
	devices                             []AudioDevice
	networks                            []Network
	captureIDs, microphoneIDs           []string
	phoneKeys                           []string
	phoneDisplay                        string
	deviceKeys                          []string
	deviceListSeen                      bool
	restartDeviceKey                    string
	deviceDisplay                       string
	shownAudio                          audioButtons
	audioRetry                          time.Time
	phoneEditor                         *phoneSettingsEditor
	phoneFieldsVisible                  bool
	pairing                             pairingView
	copiedUntil                         time.Time
	qr                                  [][]bool
	qrHint                              string
	lastRevision                        uint64
	labelID                             int
}

// Windows dispatches on the locked UI thread. A single desktop per user/session
// owns this pointer; callbacks from the host only update Controller's mutex state.
var activeWindow *desktopWindow
var desktopWndProc = windows.NewCallback(desktopProcedure)

func ShowError(err error) { showError(0, err) }

func Run(backend Backend, directory string, background bool) error {
	i18n.InitSystemLocale()
	if runtime.GOARCH != "amd64" {
		return errors.New("MicDrop desktop requires Windows x64")
	}
	token := windows.GetCurrentProcessToken()
	user, err := token.GetTokenUser()
	if err != nil {
		return err
	}
	className := "MicDrop.Desktop." + user.User.Sid.String()
	return runWindow(backend, directory, background, className)
}

func runWindow(backend Backend, directory string, background bool, className string) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	mutex, err := windows.CreateMutex(nil, false, wide(`Local\`+className))
	if mutex != 0 {
		defer windows.CloseHandle(mutex)
	}
	if errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
		existingClass := wide(className)
		hwnd, _, _ := findWindow.Call(uintptr(unsafe.Pointer(existingClass)), 0)
		runtime.KeepAlive(existingClass)
		if hwnd != 0 {
			postMessage.Call(hwnd, wmShow, 0, 0)
			setForeground.Call(hwnd)
		}
		return nil
	}
	if err != nil {
		return err
	}
	settings, err := LoadSettings(directory)
	if err != nil {
		return err
	} // Never overwrite corrupt/newer settings.
	user32.NewProc("SetProcessDpiAwarenessContext").Call(^uintptr(3)) // Per-monitor V2; manifest normally sets this.
	var instance windows.Handle
	if err := windows.GetModuleHandleEx(2, nil, &instance); err != nil {
		return err
	}
	icon, _, _ := loadIcon.Call(0, 32512) // Standard Windows application icon; branding placeholder.
	cursor, _, _ := loadCursor.Call(0, 32512)
	wc := windowClass{Proc: desktopWndProc, Instance: uintptr(instance), Icon: icon, SmallIcon: icon, Cursor: cursor, ClassName: wide(className)}
	wc.Size = uint32(unsafe.Sizeof(wc))
	atom, _, callErr := registerClass.Call(uintptr(unsafe.Pointer(&wc)))
	runtime.KeepAlive(&wc)
	if atom == 0 {
		return fmt.Errorf("register desktop window: %w", callErr)
	}
	defer func() {
		unregisterClass.Call(uintptr(unsafe.Pointer(wc.ClassName)), uintptr(instance))
		runtime.KeepAlive(wc.ClassName)
	}()
	u := &desktopWindow{instance: uintptr(instance), icon: icon, backend: backend, controller: NewController(backend), updates: newUpdateManager(backend), settings: settings, directory: directory, controls: make(map[int]control), controlByHandle: make(map[uintptr]int), dpi: 96, jobs: make(chan uiResult, 1), closed: make(chan struct{}), labelID: 1000}
	activeWindow = u
	defer func() { u.updates.Close(); activeWindow = nil; close(u.closed) }()
	u.colors()
	defer u.releaseGraphics()
	windowTitle := wide(i18n.Tf("app.window_title", "version", version.Current().Version))
	hwnd, _, callErr := createWindow.Call(0x10000, uintptr(unsafe.Pointer(wc.ClassName)), uintptr(unsafe.Pointer(windowTitle)), 0xCF0000|0x02000000, 0x80000000, 0x80000000, 880, 750, 0, 0, uintptr(instance), 0)
	runtime.KeepAlive(wc.ClassName)
	runtime.KeepAlive(windowTitle)
	if hwnd == 0 {
		return fmt.Errorf("create desktop window: %w", callErr)
	}
	u.hwnd = hwnd
	u.updateControlTheme()
	defer destroyWindow.Call(hwnd)
	dpi, _, _ := getDPI.Call(hwnd)
	if dpi != 0 {
		u.dpi = int(dpi)
	}
	u.fonts()
	if err := u.build(); err != nil {
		return err
	}
	taskbarMsg := wide("TaskbarCreated")
	message, _, _ := registerMessage.Call(uintptr(unsafe.Pointer(taskbarMsg)))
	runtime.KeepAlive(taskbarMsg)
	u.taskbarMessage = uint32(message)
	// Size for the screen the window starts on, whose scale u.dpi holds. That
	// is not always the main screen, the only one SPI_GETWORKAREA describes.
	work, ok := windowWorkArea(hwnd)
	if !ok {
		systemParameters.Call(0x30, 0, uintptr(unsafe.Pointer(&work)), 0)
	}
	width, height := u.scale(880), u.scale(750)
	if work.Right > work.Left {
		width = min(width, int(work.Right-work.Left)-24)
		height = min(height, int(work.Bottom-work.Top)-24)
	}
	setWindowPos.Call(hwnd, 0, 0, 0, uintptr(width), uintptr(height), 0x16)
	u.keepInsideWorkArea()
	u.layout()
	u.selectPage(0)
	u.trayUpdate(i18n.T("status.stopped"))
	defer u.removeTray()
	showWindow.Call(hwnd, 1)
	setTimer.Call(hwnd, 1, 250, 0)
	defer killTimer.Call(hwnd, 1)
	u.refresh()
	u.updates.StartAutoCheck(settings.CheckUpdates, updateAutoCheckDelay)
	if background {
		if u.tray {
			showWindow.Call(hwnd, 0)
		}
		// Startup is explicitly opted in. Existing approved phones still authorize
		// each session; neither startup nor pairing opens capture by itself.
		if err := u.controller.Start(settings); err != nil {
			u.show()
			u.showErr(err)
		}
	}
	for {
		var message windowMessage
		result, _, err := getMessage.Call(uintptr(unsafe.Pointer(&message)), 0, 0, 0)
		if int32(result) == -1 {
			<-u.controller.Stop()
			return fmt.Errorf("Windows message loop: %w", err)
		}
		if result == 0 {
			break
		}
		handled, _, _ := isDialogMessage.Call(hwnd, uintptr(unsafe.Pointer(&message)))
		if handled == 0 {
			translateMessage.Call(uintptr(unsafe.Pointer(&message)))
			dispatchMessage.Call(uintptr(unsafe.Pointer(&message)))
		}
	}
	<-u.controller.Stop()
	return nil
}
func (u *desktopWindow) scale(n int) int { return n * u.dpi / 96 }
func (u *desktopWindow) releaseGraphics() {
	for _, object := range []uintptr{u.font, u.boldFont, u.sectionFont, u.smallFont, u.titleFont, u.backgroundBrush, u.panelBrush} {
		if object != 0 {
			deleteObject.Call(object)
		}
	}
}
func (u *desktopWindow) controlOnCard(id int, c control) bool {
	if c.page >= 0 {
		return true
	}
	switch id {
	case idTitle, idStatus, idDeviceMicStatus, idDeviceCount, idDeviceList, idDeviceMetrics, idStart, idStop, idDeviceSettings, idDeviceMute, idDeviceDeafen:
		return true
	}
	return false
}
func (u *desktopWindow) statusColor() uint32 {
	if u.highContrast {
		return u.gold
	}
	switch u.statusTone {
	case statusToneConnected:
		return u.palette.Connected
	case statusToneReady:
		return u.gold
	case statusToneAttention:
		return u.palette.Attention
	default:
		return u.palette.MutedText
	}
}
func (u *desktopWindow) controlFont(c control) uintptr {
	switch c.labelRole {
	case labelRoleTitle:
		return u.titleFont
	case labelRoleSection:
		return u.sectionFont
	case labelRoleHint:
		return u.smallFont
	case labelRoleStatus:
		return u.boldFont
	default:
		return u.font
	}
}
func (u *desktopWindow) colors() {
	u.background = 0x312820
	u.panel = 0x41352A
	u.foreground = 0xF2EEE9
	u.gold = 0x45ACD4
	var contrast struct {
		Size, Flags uint32
		Scheme      *uint16
	}
	contrast.Size = uint32(unsafe.Sizeof(contrast))
	systemParameters.Call(0x42, uintptr(contrast.Size), uintptr(unsafe.Pointer(&contrast)), 0)
	u.highContrast = contrast.Flags&1 != 0
	if u.highContrast {
		bg, _, _ := getSystemColor.Call(5)
		fg, _, _ := getSystemColor.Call(8)
		accent, _, _ := getSystemColor.Call(13)
		u.background = uint32(bg)
		u.panel = uint32(bg)
		u.foreground = uint32(fg)
		u.gold = uint32(accent)
	}
	for _, p := range []*uintptr{&u.backgroundBrush, &u.panelBrush} {
		if *p != 0 {
			deleteObject.Call(*p)
		}
	}
	u.backgroundBrush, _, _ = createBrush.Call(uintptr(u.background))
	u.panelBrush, _, _ = createBrush.Call(uintptr(u.panel))
	u.updateControlTheme()
}
func (u *desktopWindow) fonts() {
	old, oldBold, oldSection, oldSmall, oldTitle := u.font, u.boldFont, u.sectionFont, u.smallFont, u.titleFont
	face := wide("Segoe UI")
	u.font, _, _ = createFont.Call(uintptr(-int32(u.scale(14))), 0, 0, 0, 400, 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(face)))
	u.boldFont, _, _ = createFont.Call(uintptr(-int32(u.scale(14))), 0, 0, 0, 600, 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(face)))
	u.sectionFont, _, _ = createFont.Call(uintptr(-int32(u.scale(16))), 0, 0, 0, 600, 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(face)))
	u.smallFont, _, _ = createFont.Call(uintptr(-int32(u.scale(13))), 0, 0, 0, 400, 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(face)))
	u.titleFont, _, _ = createFont.Call(uintptr(-int32(u.scale(25))), 0, 0, 0, 600, 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(face)))
	runtime.KeepAlive(face)
	for _, c := range u.controls {
		send(c.handle, 0x30, u.controlFont(c), 1)
		u.resizeControl(c.handle, c.class)
	}
	for _, f := range []uintptr{old, oldBold, oldSection, oldSmall, oldTitle} {
		if f != 0 {
			deleteObject.Call(f)
		}
	}
}
func (u *desktopWindow) add(id int, class, title string, style uintptr, page, x, y, w, h int) error {
	if class == "STATIC" && !strings.Contains(title, "&") {
		// SS_NOPREFIX keeps a phone name like "M&A" from defining Alt+A.
		style |= 0x80
	}
	classPtr, titlePtr := wide(class), wide(title)
	hwnd, _, err := createWindow.Call(0, uintptr(unsafe.Pointer(classPtr)), uintptr(unsafe.Pointer(titlePtr)), 0x40000000|0x10000000|style, 0, 0, 0, 0, u.hwnd, uintptr(id), u.instance, 0)
	runtime.KeepAlive(classPtr)
	runtime.KeepAlive(titlePtr)
	if hwnd == 0 {
		return fmt.Errorf("create %s control: %w", class, err)
	}
	c := control{handle: hwnd, class: class, page: page, x: x, y: y, w: w, h: h}
	if page >= 0 && strings.Contains(strings.ReplaceAll(title, "&&", ""), "&") {
		c.accessText = title
	}
	u.controls[id] = c
	u.controlByHandle[hwnd] = id
	if err := u.themeControl(hwnd, class, style); err != nil {
		return err
	}
	send(hwnd, 0x30, u.controlFont(c), 0)
	u.resizeControl(hwnd, class)
	return nil
}
func (u *desktopWindow) setLabelRole(id int, role labelRole) {
	c, ok := u.controls[id]
	if !ok {
		return
	}
	c.labelRole = role
	u.controls[id] = c
	send(c.handle, 0x30, u.controlFont(c), 0)
}
func (u *desktopWindow) setButtonRole(id int, role buttonRole) {
	c, ok := u.controls[id]
	if !ok || c.buttonRole == role {
		return
	}
	c.buttonRole = role
	u.controls[id] = c
	if c.handle != 0 {
		invalidateRect.Call(c.handle, 0, 1)
	}
}
func (u *desktopWindow) build() error {
	var first error
	add := func(id int, class, title string, style uintptr, page, x, y, w, h int) {
		if first == nil {
			first = u.add(id, class, title, style, page, x, y, w, h)
		}
	}
	label := func(text string, page, x, y, w, h int) {
		u.labelID++
		add(u.labelID, "STATIC", text, 0, page, x, y, w, h)
	}
	section := func(text string, page, x, y, w, h int) {
		u.labelID++
		add(u.labelID, "STATIC", text, 0, page, x, y, w, h)
		u.setLabelRole(u.labelID, labelRoleSection)
	}
	hint := func(text string, page, x, y, w, h int) {
		u.labelID++
		add(u.labelID, "STATIC", text, 0, page, x, y, w, h)
		u.setLabelRole(u.labelID, labelRoleHint)
	}
	button := func(id int, text string, role buttonRole, page, x, y, w int) {
		add(id, "BUTTON", text, 0x10000|0xB, page, x, y, w, 30)
		u.setButtonRole(id, role)
	}
	combo := func(id, page, x, y, w int) {
		add(id, "COMBOBOX", "", 0x10000|0x200000|3|0x10|0x200, page, x, y, w, 220)
	}

	// Collapsible top update banner (page -2; visible only when an update is available).
	add(idUpdateBannerText, "STATIC", "", 0, -2, 30, 16, -308, 24)
	add(idUpdateBannerAction, "BUTTON", i18n.T("update.action_download"), 0x10000|0xB, -2, -296, 14, 172, 28)
	u.setButtonRole(idUpdateBannerAction, buttonRolePrimary)
	add(idUpdateBannerDismiss, "BUTTON", i18n.T("update.later"), 0x10000|0xB, -2, -114, 14, 84, 28)
	u.setButtonRole(idUpdateBannerDismiss, buttonRoleDefault)

	// Persistent header card & navigation tabs.
	add(idTitle, "STATIC", i18n.T("app.title"), 0, -1, 30, 18, 148, 32)
	u.setLabelRole(idTitle, labelRoleTitle)
	add(idStatus, "STATIC", i18n.T("status.stopped"), 0, -1, 30, 54, 148, 40)
	u.setLabelRole(idStatus, labelRoleStatus)
	add(idDeviceMicStatus, "STATIC", "", 0, -1, 30, 96, 148, 38)
	u.setLabelRole(idDeviceMicStatus, labelRoleHint)
	add(idDeviceCount, "STATIC", i18n.Plural("header.devices_connected", 0, "count", "0"), 0, -1, 188, 16, -286, 20)
	add(idDeviceList, "LISTBOX", "", 0x10000|0x800000|0x200000|1|0x10|0x40, -1, 188, 38, -286, 52)
	add(idDeviceMetrics, "STATIC", i18n.T("header.select_phone_metrics"), 0, -1, 188, 96, -286, 38)
	u.setLabelRole(idDeviceMetrics, labelRoleHint)
	button(idStart, i18n.T("header.start_host.win"), buttonRolePrimary, -1, -274, 20, 118)
	button(idStop, i18n.T("header.stop_host.win"), buttonRoleDestructive, -1, -148, 20, 118)
	button(idDeviceSettings, i18n.T("header.device_settings"), buttonRoleDefault, -1, -274, 58, 244)
	button(idDeviceMute, i18n.T("header.mute"), buttonRoleDefault, -1, -274, 96, 118)
	button(idDeviceDeafen, i18n.T("header.deafen"), buttonRoleDefault, -1, -148, 96, 118)

	button(idAudio, i18n.T("tabs.win.audio"), buttonRoleTab, -1, 16, 152, 104)
	button(idConnection, i18n.T("tabs.win.connection"), buttonRoleTab, -1, 128, 152, 134)
	button(idPhones, i18n.T("tabs.win.phones"), buttonRoleTab, -1, 270, 152, 112)
	button(idOptions, i18n.T("tabs.win.options"), buttonRoleTab, -1, 390, 152, 112)
	button(idGetApp, i18n.T("tabs.win.get_app"), buttonRoleTab, -1, 510, 152, 174)

	// Page 0: Audio.
	section(i18n.T("audio.section"), 0, 34, 208, -34, 24)
	add(idCaptureLabel, "STATIC", i18n.T("audio.capture_label.win"), 0, 0, 34, 244, -34, 20)
	combo(idCapture, 0, 34, 268, -34)
	hint(i18n.T("audio.capture_hint_windows"), 0, 34, 304, -34, 34)
	add(idMicrophoneLabel, "STATIC", i18n.T("audio.mic_label.win"), 0, 0, 34, 344, -34, 20)
	combo(idMicrophone, 0, 34, 368, -34)
	hint(i18n.T("audio.mic_hint_windows"), 0, 34, 404, -34, 36)
	button(idRefreshAudio, i18n.T("audio.refresh.win"), buttonRoleDefault, 0, 34, 454, 178)
	button(idCableHelp, i18n.T("audio.cable_help_windows"), buttonRoleDefault, 0, 224, 454, 164)

	// Page 1: Connection.
	section(i18n.T("connection.section_lan"), 1, 34, 208, -34, 24)
	add(idNetworkLabel, "STATIC", i18n.T("connection.adapter_label.win"), 0, 1, 34, 240, -34, 20)
	combo(idNetwork, 1, 34, 264, -226)
	button(idRefreshNetwork, i18n.T("connection.refresh.win"), buttonRoleDefault, 1, -214, 264, 180)
	label(i18n.T("connection.port_label.win"), 1, 34, 308, 160, 20)
	add(idPort, "EDIT", strconv.Itoa(u.settings.Port), 0x10000|0x800000|0x2000, 1, 34, 332, 112, 28)
	button(idFirewall, i18n.T("connection.firewall_windows"), buttonRoleDefault, 1, 162, 331, 196)
	section(i18n.T("connection.section_remote"), 1, 34, 384, -34, 24)
	add(idRemote, "BUTTON", i18n.T("connection.enable_remote.win"), 0x10000|3, 1, 34, 416, -34, 26)
	add(idRemoteStatus, "STATIC", i18n.T("connection.reading_remote"), 0, 1, 34, 448, -34, 34)
	u.setLabelRole(idRemoteStatus, labelRoleHint)
	button(idImport, i18n.T("connection.import.win"), buttonRoleDefault, 1, 34, 490, 230)
	button(idForget, i18n.T("connection.forget"), buttonRoleDestructive, 1, 276, 490, 220)

	// Page 2: Phones.
	section(i18n.T("phones.section_approved"), 2, 34, 208, -312, 24)
	add(idPhoneList, "LISTBOX", "", 0x10000|0x800000|0x200000|1|0x10|0x40, 2, 34, 236, -312, 114)
	button(idPair, i18n.T("phones.pair"), buttonRolePrimary, 2, 34, 358, 156)
	button(idRemove, i18n.T("phones.remove"), buttonRoleDestructive, 2, 202, 358, 166)
	section(i18n.T("phones.section_pending"), 2, 34, 402, -312, 22)
	add(idPending, "EDIT", i18n.T("phones.no_pending"), 0x10000|0x800000|0x200000|4|0x800|0x40, 2, 34, 430, -312, 68)
	button(idApprove, i18n.T("phones.approve"), buttonRolePrimary, 2, 34, 508, 124)
	button(idReject, i18n.T("phones.reject"), buttonRoleDestructive, 2, 170, 508, 124)
	add(idInvitationTitle, "STATIC", i18n.T("phones.section_invitation"), 0, 2, -282, 208, 248, 24)
	u.setLabelRole(idInvitationTitle, labelRoleSection)
	add(idQR, "STATIC", qrPlaceholderText(), 0xD, 2, -282, 236, 248, 248)
	button(idCopy, i18n.T("phones.copy_link"), buttonRoleDefault, 2, -282, 494, 248)
	add(idExpiry, "STATIC", i18n.T("phones.pairing_closed"), 0, 2, -282, 532, 248, 22)
	u.setLabelRole(idExpiry, labelRoleHint)

	// Page 3: Options.
	section(i18n.EscapeWin32Ampersand(i18n.T("options.section_startup")), 3, 34, 206, -34, 22)
	add(idStartup, "BUTTON", i18n.T("options.startup_windows"), 0x10000|3, 3, 34, 234, -34, 24)
	add(idNotifications, "BUTTON", i18n.T("options.notifications"), 0x10000|3, 3, 34, 262, -34, 24)
	section(i18n.T("options.section_logs"), 3, 34, 298, -34, 22)
	add(idSaveLogs, "BUTTON", i18n.T("options.save_logs"), 0x10000|3, 3, 34, 326, -34, 24)
	label(i18n.T("options.log_limit.win"), 3, 34, 354, -34, 20)
	add(idLogRetention, "EDIT", strconv.Itoa(u.settings.LogRetention), 0x10000|0x800000|0x2000, 3, 34, 376, 112, 28)
	hint(i18n.T("options.log_limit_hint"), 3, 34, 406, -34, 32)
	section(i18n.T("options.section_updates"), 3, 34, 442, -34, 22)
	add(idCheckUpdates, "BUTTON", i18n.T("options.auto_updates"), 0x10000|3, 3, 34, 470, -34, 24)
	button(idCheckUpdatesNow, i18n.T("options.check_updates.win"), buttonRoleDefault, 3, 34, 500, 190)
	add(idUpdateStatus, "STATIC", "", 0, 3, 236, 502, -34, 28)
	u.setLabelRole(idUpdateStatus, labelRoleHint)

	// Public store codes are separate from private pairing invitations.
	add(idStoreGuide, "STATIC", storeGuideText(), 0, storePage, 34, 202, -34, 30)
	u.storeCodes = make(map[int][][]bool)
	for _, card := range localizedStoreCards() {
		section(card.title, storePage, card.x, 234, 200, 22)
		u.storeCodes[card.qr] = card.bitmap()
		add(card.qr, "STATIC", i18n.Tf("store.code_label", "title", card.title), 0xD, storePage, card.x, 258, 200, 200)
		button(card.button, card.action, buttonRoleDefault, storePage, card.x, 464, 200)
	}
	add(idStoreNext, "STATIC", storeNextText(), 0, storePage, 34, 496, -34, 30)
	u.setLabelRole(idStoreNext, labelRoleHint)

	// Page 4: Phone settings editor.
	add(idPhoneSettingsTitle, "STATIC", i18n.T("phone_settings.title"), 0, 4, 34, 208, -172, 26)
	u.setLabelRole(idPhoneSettingsTitle, labelRoleSection)
	button(idPhoneSettingsBack, i18n.T("app.back"), buttonRoleDefault, 4, -156, 206, 122)
	// Share one row above the list. Windows uses the static immediately
	// before each picker in creation order as its accessible name.
	add(idPhoneSettingsGroupLabel, "STATIC", i18n.T("phone_settings.group_label"), 0, 4, 154, 251, 64, 22)
	combo(idPhoneSettingsGroup, 4, 222, 246, 144)
	add(idPhoneSettingsListLabel, "STATIC", i18n.T("phone_settings.list_label"), 0, 4, 34, 249, 116, 24)
	u.setLabelRole(idPhoneSettingsListLabel, labelRoleSection)
	add(idPhoneSettingsList, "LISTBOX", "", 0x10000|0x800000|0x200000|1|0x10|0x40, 4, 34, 284, 332, 266)
	add(idPhoneFieldLabel, "STATIC", i18n.T("phone_settings.select_setting"), 0, 4, 388, 246, -34, 44)
	u.setLabelRole(idPhoneFieldLabel, labelRoleSection)
	// BS_AUTOCHECKBOX | BS_MULTILINE. Keep the center aligned with the
	// other fields and allow two lines at the minimum window width.
	add(idPhoneFieldBool, "BUTTON", "", 0x10000|3|0x2000, 4, 388, 290, -34, 44)
	add(idPhoneFieldInt, "EDIT", "", 0x10000|0x800000, 4, 388, 298, 140, 28)
	combo(idPhoneFieldChoice, 4, 388, 298, -34)
	add(idPhoneFieldEffect, "STATIC", "", 0, 4, 388, 336, -34, 50)
	u.setLabelRole(idPhoneFieldEffect, labelRoleHint)
	button(idPhoneSettingsApply, i18n.T("phone_settings.apply"), buttonRolePrimary, 4, 388, 392, 170)
	button(idPhoneSettingsReload, i18n.T("app.reload"), buttonRoleDefault, 4, 566, 392, 104)
	add(idPhoneSettingsStatus, "STATIC", "", 0, 4, 388, 436, -34, 114)
	u.setLabelRole(idPhoneSettingsStatus, labelRoleHint)

	// Windows follows creation order for Tab. Reach the active page's
	// controls before Save, Open logs and Exit at the bottom of the window.
	add(idMessage, "STATIC", i18n.T("footer.initial"), 0, -1, 18, -76, -18, 32)
	u.setLabelRole(idMessage, labelRoleHint)
	button(idSave, i18n.T("footer.save.win"), buttonRolePrimary, -1, 16, -42, 176)
	button(idLogs, i18n.T("footer.logs.win"), buttonRoleDefault, -1, 204, -42, 148)
	add(idLogWarning, "STATIC", "", 0, -1, 364, -38, -132, 22)
	u.setLabelRole(idLogWarning, labelRoleHint)
	button(idExit, i18n.T("footer.exit.win"), buttonRoleDefault, -1, -120, -42, 104)

	if first != nil {
		return first
	}
	check(u.controls[idRemote].handle, u.settings.Remote)
	check(u.controls[idNotifications].handle, u.settings.Notifications)
	check(u.controls[idSaveLogs].handle, u.settings.SaveLogs)
	check(u.controls[idCheckUpdates].handle, u.settings.CheckUpdates)
	startup, err := startupEnabled()
	if err != nil {
		setText(u.controls[idMessage].handle, i18n.T("options.startup_read_windows"))
	}
	u.setStartupChecked(startup)
	u.tick()
	return nil
}

func (u *desktopWindow) setStartupChecked(yes bool) {
	check(u.controls[idStartup].handle, yes)
}

// windowWorkArea returns the work area of the screen the window is on.
func windowWorkArea(hwnd uintptr) (rect, bool) {
	monitor, _, _ := user32.NewProc("MonitorFromWindow").Call(hwnd, 2) // MONITOR_DEFAULTTONEAREST
	info := monitorInfo{Size: uint32(unsafe.Sizeof(monitorInfo{}))}
	ok, _, _ := user32.NewProc("GetMonitorInfoW").Call(monitor, uintptr(unsafe.Pointer(&info)))
	return info.Work, ok != 0
}

// startInside returns where a window with this frame should start: inside work
// when it fits, and at work's top and left when it does not, so that the title
// bar stays reachable.
func startInside(frame, work rect) (x, y int32) {
	x = max(work.Left, min(frame.Left, work.Right-(frame.Right-frame.Left)))
	y = max(work.Top, min(frame.Top, work.Bottom-(frame.Bottom-frame.Top)))
	return x, y
}

// keepInsideWorkArea applies startInside. Windows picks the starting position
// before the window has its final size, which can leave the lower edge and
// the footer buttons behind the taskbar.
func (u *desktopWindow) keepInsideWorkArea() {
	work, ok := windowWorkArea(u.hwnd)
	if !ok {
		return
	}
	var frame rect
	user32.NewProc("GetWindowRect").Call(u.hwnd, uintptr(unsafe.Pointer(&frame)))
	if x, y := startInside(frame, work); x != frame.Left || y != frame.Top {
		setWindowPos.Call(u.hwnd, 0, uintptr(x), uintptr(y), 0, 0, 0x15)
	}
}

const (
	swpNoZOrder    = 0x0004
	swpNoActivate  = 0x0010
	swpNoCopyBits  = 0x0100
	swpLayoutFlags = swpNoZOrder | swpNoActivate | swpNoCopyBits

	rdwInvalidate  = 0x0001
	rdwErase       = 0x0004
	rdwAllChildren = 0x0080
	rdwFrame       = 0x0400
	rdwRedrawAll   = rdwInvalidate | rdwErase | rdwFrame | rdwAllChildren
)

type controlPlacement struct {
	handle     uintptr
	x, y, w, h int
}

// applyLayout repositions child controls together without copying stale pixels
// from their old positions, avoiding sibling-overlap artifacts when controls
// shift across each other's previous bounds (such as when the update banner
// toggles).
func (u *desktopWindow) applyLayout(placements []controlPlacement) {
	if len(placements) == 0 {
		return
	}
	hdwp, _, _ := beginDeferPos.Call(uintptr(len(placements)))
	if hdwp != 0 {
		for _, p := range placements {
			hdwp, _, _ = deferWindowPos.Call(hdwp, p.handle, 0, uintptr(p.x), uintptr(p.y), uintptr(p.w), uintptr(p.h), swpLayoutFlags)
			if hdwp == 0 {
				break
			}
		}
		if hdwp != 0 {
			if ok, _, _ := endDeferPos.Call(hdwp); ok != 0 {
				return
			}
		}
	}
	for _, p := range placements {
		setWindowPos.Call(p.handle, 0, uintptr(p.x), uintptr(p.y), uintptr(p.w), uintptr(p.h), swpLayoutFlags)
	}
}

// redraw invalidates both the parent surface and all child controls (including
// their frames). The main window uses WS_CLIPCHILDREN, so plain InvalidateRect
// on u.hwnd does not repaint child windows.
func (u *desktopWindow) redraw() {
	if u.hwnd != 0 {
		redrawWindow.Call(u.hwnd, 0, 0, rdwRedrawAll)
	}
}

func (u *desktopWindow) setBannerVisibility(visible bool) {
	mode := uintptr(0)
	if visible {
		mode = 5
	}
	for _, c := range u.controls {
		if c.page == -2 {
			showWindow.Call(c.handle, mode)
		}
	}
}

func (u *desktopWindow) layout() {
	if u.hwnd == 0 {
		return
	}
	var area rect
	getClientRect.Call(u.hwnd, uintptr(unsafe.Pointer(&area)))
	width, height := int(area.Right)*96/u.dpi, int(area.Bottom)*96/u.dpi
	u.compact = height < compactHeight
	chrome := u.chrome()
	// A window too short for the banner keeps both pages on the content card:
	// the pairing status takes the invitation title's row, the approved phones
	// list gives up the remainder it cannot show (a list box shows whole rows
	// only) and the controls under it follow, and the phone settings list and
	// status give up one row.
	u.shortLayout = u.updateBannerVisible && height < bannerFitHeight
	title, phones := u.controls[idInvitationTitle], u.controls[idPhoneList]
	const row = 24 // List rows; see resizeControl.
	placements := make([]controlPlacement, 0, len(u.controls))
	for id, c := range u.controls {
		if c.handle == 0 {
			continue
		}
		x, y, w, h := c.x, c.y, c.w, c.h
		if u.shortLayout {
			switch {
			case id == idExpiry:
				y = title.y
			case id == idPhoneList:
				h -= (h - 2) % row
			case id == idPhoneSettingsList || id == idPhoneSettingsStatus:
				h -= row
			case c.page == phones.page && c.x >= 0 && c.y > phones.y:
				y -= (phones.h - 2) % row
			}
		}
		if x < 0 {
			x = width + x
		}
		y += chrome.shift(id, c)
		if y < 0 {
			y = height + y
		}
		if w < 0 {
			w = width - x + w
		}
		placements = append(placements, controlPlacement{
			handle: c.handle,
			x:      u.scale(x),
			y:      u.scale(y),
			w:      u.scale(max(w, 1)),
			h:      u.scale(h),
		})
	}
	u.applyLayout(placements)
	if title.handle != 0 {
		mode := uintptr(0)
		if u.page == title.page && !u.shortLayout {
			mode = 5
		}
		showWindow.Call(title.handle, mode)
	}
	u.redraw()
}

const windowsTabSelectedSuffix = " (selected)"

func windowsTabSelectedSuffixText() string { return i18n.T("tabs.selected_suffix") }

func windowsTabPaintedLabel(text string) string {
	return strings.TrimSuffix(text, windowsTabSelectedSuffixText())
}

func comboLabelTarget(id int) int {
	switch id {
	case idCaptureLabel:
		return idCapture
	case idMicrophoneLabel:
		return idMicrophone
	case idNetworkLabel:
		return idNetwork
	}
	return 0
}

func (u *desktopWindow) syncAccessText(id int, c control, visible bool) {
	if c.accessText == "" {
		return
	}
	title := c.accessText
	locked := false
	if target := comboLabelTarget(id); target != 0 {
		locked = !themeEnabled(u.controls[target].handle)
	}
	if !visible || locked {
		title = i18n.StripWin32Mnemonic(title)
	}
	if textAt(c.handle) != title {
		setText(c.handle, title)
	}
}

func (u *desktopWindow) selectPage(page int) {
	u.page = page
	for id, c := range u.controls {
		mode := uintptr(0)
		if c.page == -2 {
			if u.updateBannerVisible {
				mode = 5
			}
		} else if c.page < 0 || c.page == page {
			mode = 5
		}
		if id == idInvitationTitle && u.shortLayout {
			mode = 0 // The pairing status has its row.
		}
		// IsDialogMessage also matches mnemonics on hidden controls.
		u.syncAccessText(id, c, mode != 0)
		showWindow.Call(c.handle, mode)
	}
	for _, tab := range desktopTabs {
		id := tab.id
		text := desktopTabWindowsLabel(id)
		if tab.page == page {
			text += windowsTabSelectedSuffixText()
		}
		setText(u.controls[id].handle, text)
		invalidateRect.Call(u.controls[id].handle, 0, 1)
	}
	u.phoneEditorVisibility()
	u.redraw()
}
func (u *desktopWindow) show() { showWindow.Call(u.hwnd, 9); setForeground.Call(u.hwnd) }

// Read device and adapter choices independently of unfinished numeric edits.
func (u *desktopWindow) inventorySettings() Settings {
	s := u.settings.Clone()
	selection := int(int32(send(u.controls[idNetwork].handle, 0x147, 0, 0)))
	if selection >= 0 && selection < len(u.networks) {
		s.Interface = u.networks[selection].Interface
		s.AddressHint = u.networks[selection].Address
	}
	selection = int(int32(send(u.controls[idCapture].handle, 0x147, 0, 0)))
	if selection >= 0 && selection < len(u.captureIDs) {
		s.CaptureDevice = u.captureIDs[selection]
	}
	selection = int(int32(send(u.controls[idMicrophone].handle, 0x147, 0, 0)))
	if selection >= 0 && selection < len(u.microphoneIDs) {
		s.MicrophoneDevice = u.microphoneIDs[selection]
	}
	return s
}

func (u *desktopWindow) preferences() (Settings, error) {
	s := u.inventorySettings()
	port, err := strconv.Atoi(strings.TrimSpace(textAt(u.controls[idPort].handle)))
	if err != nil {
		return s, errors.New(i18n.T("errors.invalid_port"))
	}
	s.Port = port
	s.Remote = checked(u.controls[idRemote].handle)
	s.Notifications = checked(u.controls[idNotifications].handle)
	s.SaveLogs = checked(u.controls[idSaveLogs].handle)
	s.CheckUpdates = checked(u.controls[idCheckUpdates].handle)
	retention, err := parseLogRetention(textAt(u.controls[idLogRetention].handle))
	if err != nil {
		return s, err
	}
	s.LogRetention = retention
	return s, s.Validate()
}
func (u *desktopWindow) commitPreferences(s Settings) error {
	if err := u.saveSettings(s); err != nil {
		return err
	}
	setText(u.controls[idMessage].handle, s.savedMessage())
	return nil
}
func (u *desktopWindow) saveSettings(s Settings) error {
	if err := SaveSettings(u.directory, s); err != nil {
		return err
	}
	u.resumeHost.Store(nil) // See failedUpdate: a Save or Start is the newer choice.
	u.settings = s
	u.updates.SetAutoCheck(s.CheckUpdates)
	return nil
}
func (u *desktopWindow) work(fn func() uiResult) {
	// Start and sign-in only check routes in the worker. Their settings
	// are committed by finishStart on this thread, unless we're closing.
	u.runWork(u.pendingStart != noStart, fn)
}
func (u *desktopWindow) runWork(checkingInventory bool, fn func() uiResult) {
	if u.busy || u.closing {
		return
	}
	// Remember the job even if Stop clears pendingStart before Exit.
	u.busy, u.checkingInventory = true, checkingInventory
	u.tick()
	go func() {
		result := fn()
		select {
		case u.jobs <- result:
		case <-u.closed:
		}
	}()
}
func (u *desktopWindow) refresh() {
	if u.busy {
		return
	}
	// Keep the user's choices on screen while refreshing device inventories,
	// but not as settings: u.settings stays what was saved, because Mute and
	// Deafen save it along with the phone's audio.
	shown := u.inventorySettings()
	u.runWork(true, func() uiResult {
		devices, err := u.backend.Devices()
		select {
		case <-u.closed:
			return uiResult{}
		default:
		}
		networks, netErr := u.backend.networks()
		if err == nil {
			err = netErr
		}
		remote, _ := u.backend.RemoteStatus()
		return uiResult{devices: devices, networks: networks, remote: remote, err: err, refresh: true, shown: shown}
	})
}
func comboItems(hwnd uintptr, labels []string, selected int) {
	send(hwnd, 0x14B, 0, 0)
	for _, label := range labels {
		sendText(hwnd, 0x143, 0, label)
	}
	if selected >= 0 {
		send(hwnd, 0x14E, uintptr(selected), 0)
	}
}
func (u *desktopWindow) inventory(r uiResult) {
	u.audioInventory(r, i18n.T("audio.default_windows"), func(id int, labels []string, selected int) {
		comboItems(u.controls[id].handle, labels, selected)
	})
	labels, selection := u.networkChoices(r.shown, r.networks)
	comboItems(u.controls[idNetwork].handle, labels, selection)
	u.syncRestartDraft() // Refresh can resolve the adapter to a different address.
}

// The device list stays available even when empty, one Tab before the
// next host action. A repeated Space there cannot undo Start or Stop.
// For Refresh, keep the user on the tab containing the choices they asked for.
func (u *desktopWindow) hostFocusTarget(id int) uintptr {
	// The tray can start and stop a hidden window that still owns focus.
	if visible, _, _ := user32.NewProc("IsWindowVisible").Call(u.hwnd); visible == 0 {
		return 0
	}
	switch id {
	case idStart, idStop, idDeviceList:
		return u.controls[idDeviceList].handle
	case idRefreshAudio, idAudio:
		if u.page == 0 {
			return u.controls[idAudio].handle
		}
	case idRefreshNetwork, idConnection:
		if u.page == 1 {
			return u.controls[idConnection].handle
		}
	}
	return 0
}

func (u *desktopWindow) showErr(err error) {
	if err == nil || u.closing || u.destroyed || u.modal {
		return
	}
	before, _, _ := getFocus.Call()
	id := u.controlByHandle[before]
	u.modal = true
	defer func() { u.modal = false }()
	showError(u.hwnd, err)
	// A failed check can finish while Stop has focus. Windows may return
	// focus to the frame after the prompt, even when the button is gone.
	if u.closing || u.destroyed {
		return
	}
	if focus, _, _ := getFocus.Call(); focus == u.hwnd {
		if target := u.hostFocusTarget(id); target != 0 {
			setFocus.Call(target)
		}
	}
}
func (u *desktopWindow) askConfirm(text string) bool {
	if u.closing || u.destroyed || u.modal {
		return false
	}
	u.modal = true
	defer func() { u.modal = false }()
	return confirm(u.hwnd, text)
}
func (u *desktopWindow) pickConfig() (string, error) {
	if u.closing || u.destroyed || u.modal {
		return "", nil
	}
	u.modal = true
	defer func() { u.modal = false }()
	return chooseConfig(u.hwnd)
}

// Disabling the focused button clears keyboard focus. Keep the user on
// the updated request text, never on a decision they could trigger by mistake.
func (u *desktopWindow) enablePairingAction(id int, yes bool) {
	hwnd := u.controls[id].handle
	if !yes && u.page == 2 && !u.closing && !u.modal {
		if focus, _, _ := getFocus.Call(); focus == hwnd && focus != 0 {
			setFocus.Call(u.controls[idPending].handle)
		}
	}
	enabled(hwnd, yes)
}

// Windows can leave focus on the frame after either answer to a prompt.
// Return to the request details only if no other control took focus.
func (u *desktopWindow) recoverPairingFocus() {
	if u.closing || u.destroyed || u.modal || u.page != 2 {
		return
	}
	details := u.controls[idPending].handle
	if focus, _, _ := getFocus.Call(); focus == u.hwnd {
		if visible, _, _ := user32.NewProc("IsWindowVisible").Call(details); visible != 0 {
			setFocus.Call(details)
		}
	}
}

func (u *desktopWindow) tick() {
	if u.hwnd == 0 || u.destroyed || len(u.controls) == 0 {
		return
	}
	select {
	case r := <-u.jobs:
		u.busy, u.checkingInventory = false, false
		if r.forgotRemote {
			check(u.controls[idRemote].handle, false)
			r.err = u.disableRemote()
		}
		if r.start {
			r.err = u.finishStart(r)
		} else if r.refresh {
			u.inventory(r)
			setText(u.controls[idRemoteStatus].handle, r.remote)
		} else {
			remote, _ := u.backend.RemoteStatus()
			setText(u.controls[idRemoteStatus].handle, remote)
		}
		if r.err != nil {
			if u.modal && !u.closing {
				setText(u.controls[idMessage].handle, r.err.Error())
			} else {
				u.showErr(r.err)
			}
		} else if r.message != "" {
			setText(u.controls[idMessage].handle, r.message)
		}
	default:
	}
	state := u.controller.Snapshot()
	u.renderConnections(state)
	// Check the real host before showing a pending Start as "starting".
	// Exit waits for host shutdown, Import and Forget, but a read-only
	// inventory can finish without the window. Its worker only sends to jobs.
	if u.closing && state.Phase == "stopped" && (!u.busy || u.checkingInventory) && !u.modal {
		destroyWindow.Call(u.hwnd)
		return
	}
	u.showStartCheck(&state)
	stopped, ready := state.Phase == "stopped", state.Phase == "ready"
	editable := stopped && !u.busy && !u.closing
	// Install update stopped the host but may bring it back. Keep Stop
	// available to decline that restart without canceling the update.
	canStop := !stopped && state.Phase != "stopping"
	restartPending := u.resumeHost.Load() != nil
	stopEnabled := !u.closing && (canStop || restartPending)
	// Disabling the focused button clears keyboard focus.
	if !u.closing && !u.modal {
		focus, _, _ := getFocus.Call()
		id := u.controlByHandle[focus]
		startOrRefresh := id == idStart || id == idRefreshAudio || id == idRefreshNetwork
		if (!editable && startOrRefresh) || (!stopEnabled && id == idStop) {
			if target := u.hostFocusTarget(id); target != 0 {
				setFocus.Call(target)
			}
		}
	}
	for _, id := range []int{idStart, idSave, idCapture, idMicrophone, idRefreshAudio, idNetwork, idRefreshNetwork, idRemote, idImport, idForget, idNotifications, idSaveLogs, idCheckUpdates} {
		enabled(u.controls[id].handle, editable)
	}
	// Strip combo-label mnemonics while their pickers are locked so
	// IsDialogMessage never skips to the next enabled control (e.g. Cable setup),
	// without disabling the STATIC control (which triggers Win32 embossed text).
	for _, id := range []int{idCaptureLabel, idMicrophoneLabel, idNetworkLabel} {
		c := u.controls[id]
		u.syncAccessText(id, c, c.page == u.page)
	}
	// Read-only preserves selectable, flat text while still preventing edits
	// during a session; a disabled native EDIT forces Windows' gray text color.
	readOnly(u.controls[idPort].handle, !editable)
	readOnly(u.controls[idLogRetention].handle, !editable || !checked(u.controls[idSaveLogs].handle))
	stop := u.controls[idStop].handle
	caption := i18n.T("header.stop_host.win")
	if !canStop && restartPending {
		caption = i18n.T("header.stay_off.win")
	}
	if textAt(stop) != caption {
		setText(stop, caption)
	}
	enabled(stop, stopEnabled)
	enabled(u.controls[idStartup].handle, !u.closing)
	pending := u.pairingDetails(state, "\r\n", time.Now())
	if textAt(u.controls[idPending].handle) != pending {
		setText(u.controls[idPending].handle, pending)
	}
	canPair := ready && !state.pairingBusy() && !u.closing
	u.enablePairingAction(idPair, canPair)
	u.enablePairingAction(idRemove, canPair && len(state.Phones) != 0)
	enabled(u.controls[idPhoneList].handle, ready && !u.closing)
	view := state.pairingCard(canPair, editable)
	canDecide := ready && view.canDecide(state) && !u.closing
	u.enablePairingAction(idApprove, canDecide && !state.needsPairingSlot())
	u.enablePairingAction(idReject, canDecide)
	u.enablePairingAction(idCopy, view.offersLink() && !u.closing)
	if textAt(u.controls[idStatus].handle) != state.Status {
		setText(u.controls[idStatus].handle, state.Status)
	}
	if tone := hostStatusTone(state); tone != u.statusTone {
		u.statusTone = tone
		invalidateRect.Call(u.controls[idStatus].handle, 0, 1)
	}
	if state.Revision != u.lastRevision {
		u.lastRevision = state.Revision
		if warning := state.logWarning(); textAt(u.controls[idLogWarning].handle) != warning {
			setText(u.controls[idLogWarning].handle, warning)
		}
		if state.Message != "" {
			setText(u.controls[idMessage].handle, state.Message)
		}
		if stopped && state.Failed {
			u.show()
		}
		var phoneDisplay strings.Builder
		for _, phone := range state.Phones {
			fmt.Fprintf(&phoneDisplay, "%s\x00%s\n", phone.Name, phone.Key)
		}
		if phoneDisplay.String() != u.phoneDisplay {
			selected := ""
			idx := int(int32(send(u.controls[idPhoneList].handle, 0x188, 0, 0)))
			if idx >= 0 && idx < len(u.phoneKeys) {
				selected = u.phoneKeys[idx]
			}
			u.phoneDisplay = phoneDisplay.String()
			u.phoneKeys = nil
			send(u.controls[idPhoneList].handle, 0x184, 0, 0)
			for i, phone := range state.Phones {
				u.phoneKeys = append(u.phoneKeys, phone.Key)
				label := phone.Name + "  ·  " + phone.Key[:min(12, len(phone.Key))]
				sendText(u.controls[idPhoneList].handle, 0x180, 0, label)
				if phone.Key == selected {
					send(u.controls[idPhoneList].handle, 0x186, uintptr(i), 0)
				}
			}
		}
	}
	if view != u.pairing {
		u.pairing = view
		u.qr, u.qrHint = view.qrDisplay()
		setText(u.controls[idQR].handle, u.qrHint)
		invalidateRect.Call(u.controls[idQR].handle, 0, 1)
	}
	expiry := i18n.T("phones.pairing_closed")
	if state.Link != "" {
		secs := max(0, int(time.Until(state.Expires).Seconds()))
		expiry = i18n.Plural("phones.expires_in", secs, "seconds", strconv.Itoa(secs))
	}
	if textAt(u.controls[idExpiry].handle) != expiry {
		setText(u.controls[idExpiry].handle, expiry)
	}
	u.trayUpdate(state.Status)
	for _, notice := range u.controller.Notices() {
		if u.settings.Notifications {
			u.notify(notice)
		}
	}
	u.syncUpdate()
}
func (u *desktopWindow) syncUpdate() {
	if u.updates == nil {
		return
	}
	snap := u.updates.Snapshot()
	if textAt(u.controls[idUpdateStatus].handle) != snap.StatusText {
		setText(u.controls[idUpdateStatus].handle, snap.StatusText)
	}
	enabled(u.controls[idCheckUpdatesNow].handle, !u.closing && !snap.Checking && !snap.Installing)
	u.updateBannerOffer = snap.offer()
	if snap.BannerVisible {
		if textAt(u.controls[idUpdateBannerText].handle) != snap.BannerText {
			setText(u.controls[idUpdateBannerText].handle, snap.BannerText)
		}
		if textAt(u.controls[idUpdateBannerAction].handle) != snap.ActionLabel {
			setText(u.controls[idUpdateBannerAction].handle, snap.ActionLabel)
		}
		enabled(u.controls[idUpdateBannerAction].handle, !u.closing && !snap.Installing)
		enabled(u.controls[idUpdateBannerDismiss].handle, !u.closing && !snap.Installing)
	}
	if snap.BannerVisible != u.updateBannerVisible {
		u.updateBannerVisible = snap.BannerVisible
		if !u.updateBannerVisible {
			u.setBannerVisibility(false)
			u.layout()
		} else {
			u.layout()
			u.setBannerVisibility(true)
			u.redraw()
		}
	}
	if note := u.updates.TakeNotice(); note != nil && u.settings.Notifications {
		u.notify(*note)
	}
	u.showErr(u.failedUpdate())
}

// stoppedHost is a running host that an install stopped. If the installer
// never starts, the host runs again unless the user has moved on by then.
type stoppedHost struct {
	settings Settings    // What the host ran with.
	shown    Settings    // What the settings controls showed,
	valid    bool        // and whether that could have been saved.
	edited   atomic.Bool // The current draft differs, as reported by the UI thread.
}

// Read the controls before taking the update and controller locks. The
// installer may ask about resuming as soon as its worker starts.
func (u *desktopWindow) installUpdate(rel updater.Release) error {
	shown, readErr := u.preferences()
	err := u.updates.startInstall(rel, u.resumeAfterUpdate, func() error {
		stopped, err := u.controller.stopForUpdate()
		if stopped {
			u.resumeHost.Store(&stoppedHost{settings: u.settings.Clone(), shown: shown.Clone(), valid: readErr == nil})
		}
		return err
	})
	if err == nil {
		u.cancelStart()
		u.updateErr = nil // An earlier install's failure is out of date now.
		u.syncConfirmedDeviceAudio(u.controller.Snapshot())
	}
	return err
}

// resumeAfterUpdate reports whether the update is interrupting a running host,
// which setup then offers to start again. That is so while the host that the
// install stopped is still due back (failedUpdate says what cancels that), and
// while a host is starting or running. The installer asks from its own
// goroutine just before setup starts, so this reads nothing but resumeHost and
// the controller, which other goroutines may read.
func (u *desktopWindow) resumeAfterUpdate() bool {
	if host := u.resumeHost.Load(); host != nil {
		return !host.edited.Load()
	}
	phase := u.controller.Snapshot().Phase
	return phase == "starting" || phase == "ready"
}

// Mute and Deafen are saved as they are pressed, so a restart can't undo them.
func (h *stoppedHost) unchanged(shown Settings, err error) bool {
	before := h.shown
	before.DeviceAudio, shown.DeviceAudio = nil, nil
	return (err == nil) == h.valid && before.Equal(shown)
}

// Publish edits immediately, without waiting for a timer tick or making
// setup read controls from its worker. Undoing an edit can restore the
// restart offer, but Stay off, Save and Exit discard the pending host.
func (u *desktopWindow) syncRestartDraft() {
	if host := u.resumeHost.Load(); host != nil {
		host.edited.Store(!host.unchanged(u.preferences()))
	}
}

// failedUpdate returns a failed install's error when it is time to show it: no
// other dialog is open, and the host that the install stopped is back if it is
// to come back. That host starts once the old one has finished cleaning up and
// before the error, which stays on screen until someone dismisses it. A Stop,
// Start, Save, Import, Forget or Exit since then is the user's newer choice,
// and so is any edit to the settings controls, saved or not: the window must
// not show settings that the host is not running with.
func (u *desktopWindow) failedUpdate() error {
	if u.updateErr == nil {
		u.updateErr = u.updates.TakeError()
	}
	if u.updateErr == nil || u.modal || u.closing || u.destroyed {
		return nil
	}
	if host := u.resumeHost.Load(); host != nil {
		if u.busy || u.controller.Snapshot().Phase == "stopping" {
			return nil
		}
		u.resumeHost.Store(nil)
		if host.unchanged(u.preferences()) {
			// Mute and Deafen pressed in the meantime are saved and stay.
			restart := host.settings.Clone()
			restart.DeviceAudio = u.settings.Clone().DeviceAudio
			_ = u.controller.Start(restart)
		}
	}
	err := u.updateErr
	u.updateErr = nil
	return err
}
func (u *desktopWindow) action(id int) {
	state := u.controller.Snapshot()
	if u.closing || u.destroyed || (u.modal && id != idStop && id != idExit) {
		return
	}
	if u.page == 2 && (id == idPair || id == idRemove || id == idApprove) {
		if focus, _, _ := getFocus.Call(); focus != 0 && focus == u.controls[id].handle {
			defer u.recoverPairingFocus()
		}
	}
	u.syncConfirmedDeviceAudio(state)
	switch id {
	case idAudio:
		u.selectPage(0)
	case idConnection:
		u.selectPage(1)
	case idPhones:
		u.selectPage(2)
	case idOptions:
		u.selectPage(3)
	case idGetApp:
		u.selectPage(storePage)
	case idPlayStore, idAppleStore:
		if u.page != storePage {
			return
		}
		u.showErr(shellOpen(u.hwnd, storeURL(id)))
	case idDeviceSettings:
		u.openPhoneSettings()
	case idDeviceMute:
		u.toggleDeviceAudio(true, false)
	case idDeviceDeafen:
		u.toggleDeviceAudio(false, true)
	case idPhoneSettingsBack:
		u.selectPage(2)
	case idPhoneSettingsApply:
		u.applyPhoneSetting()
	case idPhoneSettingsReload:
		u.reloadPhoneSettings()
	case idStart:
		if u.busy || state.Phase != "stopped" {
			return
		}
		u.showErr(u.checkStart(startNow))
	case idStop:
		u.cancelStart()
		u.resumeHost.Store(nil)
		u.controller.Stop()
	case idSave:
		if !u.busy && state.Phase == "stopped" {
			u.showErr(u.save())
		}
	case idRefreshAudio, idRefreshNetwork:
		if state.Phase == "stopped" {
			u.refresh()
		}
	case idImport:
		if state.Phase != "stopped" || u.busy {
			return
		}
		path, err := u.pickConfig()
		if err != nil {
			u.showErr(err)
			return
		}
		if path == "" || u.closing || u.destroyed || u.busy || u.controller.Snapshot().Phase != "stopped" {
			return
		}
		u.resumeHost.Store(nil)
		u.work(func() uiResult {
			return uiResult{err: u.backend.ImportRemote(path), message: i18n.T("connection.remote_imported")}
		})
	case idForget:
		if state.Phase != "stopped" || u.busy {
			return
		}
		if u.askConfirm(forgetRemotePromptText()) {
			if u.closing || u.destroyed || u.busy || u.controller.Snapshot().Phase != "stopped" {
				return
			}
			u.resumeHost.Store(nil)
			u.work(u.forgetRemote)
		}
	case idSaveLogs:
		// A read-only limit must not block Save or Start. Keep a valid edit.
		if !checked(u.controls[idSaveLogs].handle) {
			if _, err := parseLogRetention(textAt(u.controls[idLogRetention].handle)); err != nil {
				setText(u.controls[idLogRetention].handle, strconv.Itoa(u.settings.LogRetention))
			}
		}
	case idStartup:
		u.showErr(u.changeStartup(checked(u.controls[idStartup].handle)))
	case idPair:
		u.showErr(u.pairPhone(state))
	case idApprove, idReject:
		if !u.pairing.canDecide(state) {
			break // Refresh the displayed request before accepting a new click.
		}
		pending := state.Pending
		action := "reject"
		if id == idApprove {
			if !u.askConfirm(i18n.Tf("phones.approve_confirm", "nl", "\r\n", "id", pending.ID, "name", pending.Name, "key", pending.Key)) {
				return
			}
			action = "approve"
		}
		u.showErr(u.controller.Command(Command{Action: action, Value: pending.ID}))
	case idRemove:
		idx := int(int32(send(u.controls[idPhoneList].handle, 0x188, 0, 0)))
		u.showErr(u.removePhone(state, idx, "\r\n"))
	case idCopy:
		u.showErr(u.copyPairingLink(state, func(link string) error {
			return copyText(u.hwnd, link)
		}))
	case idLogs:
		directory := filepath.Join(u.directory, "logs")
		if err := os.MkdirAll(directory, 0700); err != nil {
			u.showErr(err)
		} else {
			u.showErr(shellOpen(u.hwnd, directory))
		}
	case idFirewall:
		u.showErr(openFirewall(u.hwnd))
	case idCableHelp:
		if !u.modal {
			u.modal = true
			helpText := wide(strings.ReplaceAll(i18n.Tf("audio.help_body_windows", "refresh", refreshCableText()), "\n", "\r\n"))
			helpTitle := wide(i18n.T("audio.help_title_windows"))
			messageBox.Call(u.hwnd, uintptr(unsafe.Pointer(helpText)), uintptr(unsafe.Pointer(helpTitle)), 0x40)
			runtime.KeepAlive(helpText)
			runtime.KeepAlive(helpTitle)
			u.modal = false
		}
	case idCheckUpdatesNow:
		if u.updates != nil {
			u.updates.CheckNow()
		}
	case idUpdateBannerDismiss:
		if u.updates != nil {
			u.updates.Dismiss(u.updateBannerOffer.release.Version)
		}
	case idUpdateBannerAction:
		if u.updates == nil {
			return
		}
		snap := u.updates.Snapshot()
		if !u.updateBannerOffer.matches(snap) {
			break // Refresh the banner before acting on a different offer.
		}
		if snap.CanInstall {
			if state.HasActiveSession() {
				u.showErr(errActivePhone)
				return
			}
			if !u.askConfirm(i18n.Tf("update.confirm_install", "version", snap.Available.Version, "nl", "\r\n")) {
				return
			}
			if u.closing || u.destroyed {
				return
			}
			u.showErr(u.installUpdate(*snap.Available))
		} else {
			if err := updater.ValidateReleaseURL(snap.Available.PageURL); err != nil {
				u.showErr(err)
				return
			}
			u.showErr(shellOpen(u.hwnd, snap.Available.PageURL))
		}
	case idExit:
		u.closing = true
		u.resumeHost.Store(nil)
		u.updates.Close()
		u.controller.Stop()
	}
	u.tick()
}
func (u *desktopWindow) trayData() iconData {
	d := iconData{Window: u.hwnd, ID: 1, Flags: 1 | 2 | 4, Callback: wmTray, Icon: u.icon}
	d.Size = uint32(unsafe.Sizeof(d))
	copy(d.Tip[:len(d.Tip)-1], utf16Text(i18n.Tf("tray.header_format", "status", u.trayStatus)))
	return d
}
func utf16Text(text string) []uint16 { value, _ := windows.UTF16FromString(text); return value }
func (u *desktopWindow) trayUpdate(status string) {
	if u.destroyed || (u.tray && u.trayStatus == status) {
		return
	}
	u.trayStatus = status
	data := u.trayData()
	operation := uintptr(1)
	if !u.tray {
		operation = 0
	}
	ok, _, _ := notifyIcon.Call(operation, uintptr(unsafe.Pointer(&data)))
	if ok != 0 {
		u.tray = true
		if operation == 0 {
			data.Version = 4
			notifyIcon.Call(4, uintptr(unsafe.Pointer(&data)))
		}
	}
}
func (u *desktopWindow) removeTray() {
	if u.tray {
		data := u.trayData()
		notifyIcon.Call(2, uintptr(unsafe.Pointer(&data)))
		u.tray = false
	}
}
func (u *desktopWindow) notify(notice Notice) {
	if !u.tray || u.destroyed {
		return
	}
	data := u.trayData()
	data.Flags = 0x10
	data.InfoFlags = 1 | 0x80
	if notice.Warning {
		data.InfoFlags = 2 | 0x80
	}
	copy(data.Title[:len(data.Title)-1], utf16Text(notice.Title))
	copy(data.Info[:len(data.Info)-1], utf16Text(notice.Message))
	notifyIcon.Call(1, uintptr(unsafe.Pointer(&data)))
}
func (u *desktopWindow) trayMenu() {
	if u.closing || u.destroyed || u.modal {
		return
	}
	menu, _, _ := createMenu.Call()
	if menu == 0 {
		return
	}
	defer destroyMenu.Call(menu)
	openLabel := wide(i18n.T("tray.open"))
	appendMenu.Call(menu, 0, wmShow, uintptr(unsafe.Pointer(openLabel)))
	runtime.KeepAlive(openLabel)
	action := idStart
	label := i18n.T("tray.start")
	if u.pendingStart != noStart || u.controller.Snapshot().Phase != "stopped" {
		action = idStop
		label = i18n.T("tray.stop")
	}
	actionLabel := wide(label)
	appendMenu.Call(menu, 0, uintptr(action), uintptr(unsafe.Pointer(actionLabel)))
	runtime.KeepAlive(actionLabel)
	exitLabel := wide(i18n.T("tray.exit"))
	appendMenu.Call(menu, 0, uintptr(idExit), uintptr(unsafe.Pointer(exitLabel)))
	runtime.KeepAlive(exitLabel)
	var cursor point
	getCursorPos.Call(uintptr(unsafe.Pointer(&cursor)))
	setForeground.Call(u.hwnd)
	u.modal = true
	command, _, _ := trackMenu.Call(menu, 0x100|2, uintptr(cursor.X), uintptr(cursor.Y), 0, u.hwnd, 0)
	u.modal = false
	if command == wmShow {
		u.show()
	} else if command != 0 {
		u.action(int(command))
	}
	postMessage.Call(u.hwnd, 0, 0, 0)
}
func (u *desktopWindow) drawQR(item *drawItem) {
	qr := u.qr
	if item.ID != idQR {
		qr = u.storeCodes[int(item.ID)]
		if len(qr) == 0 {
			return
		}
	}
	if qr == nil {
		if u.highContrast {
			fillRect.Call(item.DC, uintptr(unsafe.Pointer(&item.Rect)), u.panelBrush)
			themeFrame(item.DC, item.Rect, u.palette.InputBorder)
		} else {
			themeFill(item.DC, item.Rect, u.panel)
			themeRoundedRect(item.DC, item.Rect, u.scale(8), u.palette.Input, u.palette.InputBorder)
		}
		area := themeInset(item.Rect, u.scale(18))
		area.Top += int32(u.scale(60))
		gdi32.NewProc("SelectObject").Call(item.DC, u.smallFont)
		gdi32.NewProc("SetBkMode").Call(item.DC, 1) // TRANSPARENT
		setTextColor.Call(item.DC, uintptr(u.palette.MutedText))
		text := u.qrHint
		if text == "" {
			text = qrPlaceholderText()
		}
		hint := wide(strings.ReplaceAll(text, "\n", "\r\n"))
		user32.NewProc("DrawTextW").Call(item.DC, uintptr(unsafe.Pointer(hint)), ^uintptr(0), uintptr(unsafe.Pointer(&area)), 1|0x10|0x800)
		runtime.KeepAlive(hint)
		return
	}
	if u.highContrast {
		fillRect.Call(item.DC, uintptr(unsafe.Pointer(&item.Rect)), u.panelBrush)
		themeFrame(item.DC, item.Rect, u.palette.InputBorder)
	} else {
		themeFill(item.DC, item.Rect, u.panel)
		themeRoundedRect(item.DC, item.Rect, u.scale(8), u.palette.Input, u.palette.InputBorder)
	}
	pad := themeInset(item.Rect, u.scale(8))
	white, _, _ := gdi32.NewProc("GetStockObject").Call(0)
	black, _, _ := gdi32.NewProc("GetStockObject").Call(4)
	fillRect.Call(item.DC, uintptr(unsafe.Pointer(&pad)), white)
	size := len(qr)
	scale := min(int(pad.Right-pad.Left), int(pad.Bottom-pad.Top)) / size
	if scale < 1 {
		return
	}
	x := int(pad.Left) + (int(pad.Right-pad.Left)-size*scale)/2
	y := int(pad.Top) + (int(pad.Bottom-pad.Top)-size*scale)/2
	for row, values := range qr {
		for col, dark := range values {
			if dark {
				r := rect{int32(x + col*scale), int32(y + row*scale), int32(x + (col+1)*scale), int32(y + (row+1)*scale)}
				fillRect.Call(item.DC, uintptr(unsafe.Pointer(&r)), black)
			}
		}
	}
}
func desktopProcedure(hwnd uintptr, message uint32, wparam, lparam uintptr) uintptr {
	u := activeWindow
	if u == nil {
		r, _, _ := defWindowProc.Call(hwnd, uintptr(message), wparam, lparam)
		return r
	}
	if message == u.taskbarMessage && u.taskbarMessage != 0 {
		u.tray = false
		u.trayUpdate(u.controller.Snapshot().Status)
		return 0
	}
	switch message {
	case wmShow:
		u.show()
		return 0
	case wmTray:
		switch uint32(lparam) & 0xffff {
		case 0x400, 0x401, 0x203, 0x405:
			if u.controller.Snapshot().Pending.ID != "" {
				u.selectPage(2)
			}
			u.show()
		case 0x7B, 0x205:
			u.trayMenu()
		}
		return 0
	case 0x111:
		id := int(wparam & 0xffff)
		notification := uint32(wparam >> 16)
		switch id {
		case idPort, idLogRetention:
			if notification == 0x300 { // EN_CHANGE
				u.syncRestartDraft()
			}
		case idCapture, idMicrophone, idNetwork:
			if notification == 1 { // CBN_SELCHANGE
				u.syncRestartDraft()
			}
		case idRemote, idNotifications, idSaveLogs, idCheckUpdates:
			if notification == 0 { // BN_CLICKED
				u.syncRestartDraft()
			}
		}
		if notification == 1 && id == idDeviceList {
			u.deviceSelectionChanged()
		} else if notification == 2 && id == idDeviceList {
			u.openPhoneSettings()
		} else if notification == 1 && id == idPhoneSettingsGroup {
			u.phoneSettingsGroupChanged()
		} else if notification == 1 && id == idPhoneSettingsList {
			u.phoneSettingSelected()
		} else if notification == 0 {
			u.action(id)
		}
		return 0
	case 0x113:
		u.tick()
		return 0
	case 0x5:
		if wparam != 1 {
			u.layout()
		}
		return 0
	case 0x24:
		var info minMaxInfo
		moveMemory.Call(uintptr(unsafe.Pointer(&info)), lparam, unsafe.Sizeof(info))
		info.MinTrackSize = point{int32(u.scale(minWindowWidth)), int32(u.scale(minWindowHeight))}
		moveMemory.Call(lparam, uintptr(unsafe.Pointer(&info)), unsafe.Sizeof(info))
		return 0
	case 0x2E0:
		u.dpi = int(wparam & 0xffff)
		u.fonts()
		var r rect
		moveMemory.Call(uintptr(unsafe.Pointer(&r)), lparam, unsafe.Sizeof(r))
		setWindowPos.Call(hwnd, 0, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top), 0x14)
		u.layout()
		return 0
	case 0x1A:
		u.colors()
		u.redraw()
		return 0
	case 0x14:
		var r rect
		getClientRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
		fillRect.Call(wparam, uintptr(unsafe.Pointer(&r)), u.backgroundBrush)
		if !u.highContrast && r.Right > int32(u.scale(60)) && r.Bottom > int32(u.scale(260)) {
			c := u.chrome()
			if u.updateBannerVisible {
				bannerCard := rect{int32(u.scale(16)), int32(u.scale(10 + c.banner)), r.Right - int32(u.scale(16)), int32(u.scale(46 + c.banner))}
				themeRoundedRect(wparam, bannerCard, u.scale(8), u.palette.TabActiveBg, u.palette.Accent)
			}
			top := c.push + c.header
			headerCard := rect{int32(u.scale(16)), int32(u.scale(10 + top)), r.Right - int32(u.scale(16)), int32(u.scale(142 + top))}
			themeRoundedRect(wparam, headerCard, u.scale(10), u.panel, u.palette.InputBorder)
			contentCard := rect{int32(u.scale(16)), int32(u.scale(192 + c.push + c.card)), r.Right - int32(u.scale(16)), r.Bottom - int32(u.scale(c.bottom))}
			themeRoundedRect(wparam, contentCard, u.scale(10), u.panel, u.palette.InputBorder)
		}
		return 1
	case 0x138, 0x133, 0x134, 0x135:
		id, known := u.controlByHandle[lparam]
		c := u.controls[id]
		isField := message == 0x133 || message == 0x134 || (known && (c.class == "EDIT" || c.class == "LISTBOX"))
		if isField {
			foreground, background := u.palette.Text, u.palette.Input
			available, _, _ := user32.NewProc("IsWindowEnabled").Call(lparam)
			if available == 0 {
				foreground, background = u.palette.DisabledText, u.palette.Disabled
			} else if message == 0x138 && c.class == "EDIT" {
				foreground, background = u.palette.MutedText, u.palette.Disabled
			}
			brush, _, _ := gdi32.NewProc("GetStockObject").Call(18) // DC_BRUSH
			gdi32.NewProc("SetDCBrushColor").Call(wparam, uintptr(background))
			setTextColor.Call(wparam, uintptr(foreground))
			setBackgroundColor.Call(wparam, uintptr(background))
			return brush
		}
		if !u.highContrast && known && c.page == -2 {
			brush, _, _ := gdi32.NewProc("GetStockObject").Call(18) // DC_BRUSH
			gdi32.NewProc("SetDCBrushColor").Call(wparam, uintptr(u.palette.TabActiveBg))
			setTextColor.Call(wparam, uintptr(u.palette.Text))
			setBackgroundColor.Call(wparam, uintptr(u.palette.TabActiveBg))
			return brush
		}
		background, brush := u.background, u.backgroundBrush
		if !u.highContrast && known && u.controlOnCard(id, c) {
			background, brush = u.panel, u.panelBrush
		}
		foreground := u.foreground
		if known {
			switch c.labelRole {
			case labelRoleTitle:
				foreground = u.gold
			case labelRoleStatus:
				foreground = u.statusColor()
			case labelRoleHint:
				foreground = u.palette.MutedText
			}
		}
		setTextColor.Call(wparam, uintptr(foreground))
		setBackgroundColor.Call(wparam, uintptr(background))
		return brush
	case 0x2C: // WM_MEASUREITEM arrives while owner-drawn controls are created.
		if u.measureControl(lparam) {
			return 1
		}
	case 0x2B:
		var item drawItem
		moveMemory.Call(uintptr(unsafe.Pointer(&item)), lparam, unsafe.Sizeof(item))
		if u.drawControl(&item) {
			return 1
		}
		if item.ID == idQR || item.ID == idPlayQR || item.ID == idAppleQR {
			saved, _, _ := gdi32.NewProc("SaveDC").Call(item.DC)
			u.drawQR(&item)
			gdi32.NewProc("RestoreDC").Call(item.DC, saved)
			return 1
		}
	case 0x10:
		if u.tray {
			showWindow.Call(hwnd, 0)
		} else {
			u.closing = true
			u.resumeHost.Store(nil)
			u.updates.Close()
			u.controller.Stop()
			u.tick()
		}
		return 0
	case 0x11:
		// A normal Exit remains asynchronous. Windows logoff gets a bounded cleanup
		// opportunity; process termination will release any remaining OS resources.
		u.cancelStart()
		u.resumeHost.Store(nil)
		done := u.controller.stopForLogoff(u.syncConfirmedDeviceAudio)
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
		return 1
	case 0x16:
		if wparam != 0 {
			u.removeTray()
			destroyWindow.Call(hwnd)
		}
		return 0
	case 0x2:
		u.removeTray()
		u.destroyed = true
		postQuitMessage.Call(0)
		return 0
	}
	r, _, _ := defWindowProc.Call(hwnd, uintptr(message), wparam, lparam)
	return r
}
