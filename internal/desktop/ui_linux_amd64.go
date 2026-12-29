// SPDX-License-Identifier: MPL-2.0
//go:build linux && amd64

package desktop

/*
#cgo linux LDFLAGS: -ldl

#include <stdlib.h>
#include "gtk_linux.h"
*/
import "C"

import (
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"github.com/maskarauder/MicDrop/internal/updater"
	"github.com/maskarauder/MicDrop/internal/version"
)

const (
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
	idLogWarning
	idDeviceMicStatus
)

type uiResult struct {
	devices  []AudioDevice
	networks []Network
	remote   string
	err      error
	refresh  bool
	message  string
	// shown holds the choices on screen when a refresh began, saved or not,
	// for the refreshed lists to select again.
	shown Settings
}

type desktopWindow struct {
	backend                    Backend
	controller                 *Controller
	updates                    *updateManager
	updateBannerVisible        bool
	settings                   Settings
	directory                  string
	page                       int
	headlessTest               bool
	trayRunning, trayConnected bool
	trayStatus                 string
	busy, closing, destroyed   bool
	modal                      bool
	allowTestModals            bool
	modalRunner                func(kind, title, message string) (bool, string)
	cancelModal                func()
	requestShow                atomic.Bool
	requestQuit                atomic.Bool
	releaseLock                func()
	jobs                       chan uiResult
	closed                     chan struct{}
	devices                    []AudioDevice
	networks                   []Network
	captureIDs, microphoneIDs  []string
	phoneKeys                  []string
	phoneDisplay               string
	deviceKeys                 []string
	deviceListSeen             bool
	restartDeviceKey           string
	deviceDisplay              string
	audioRetry                 time.Time
	phoneEditor                *phoneSettingsEditor
	phoneFieldsVisible         bool
	pairing                    pairingView
	copiedUntil                time.Time
	qr                         [][]bool
	lastRevision               uint64
	statusTone                 int
	labelID                    int
}

var activeWindow *desktopWindow
var uiTestQueue = make(chan func(), 32)
var uiAllowModalsInTest atomic.Bool

//export goMicDropTick
func goMicDropTick() {
	if u := activeWindow; u != nil && !u.destroyed {
		u.tick()
	}
}

//export goMicDropShow
func goMicDropShow() {
	if u := activeWindow; u != nil && !u.destroyed {
		if u.controller.Snapshot().Pending.ID != "" {
			u.selectPage(2)
		}
		u.show()
	}
}

//export goMicDropEvent
func goMicDropEvent(id C.int, kind C.int) {
	u := activeWindow
	if u == nil || u.destroyed {
		return
	}
	ctrlID := int(id)
	evKind := int(kind)
	if evKind == C.MD_EVENT_CHANGE && ctrlID == idDeviceList {
		u.deviceSelectionChanged()
		return
	}
	if evKind == C.MD_EVENT_DBLCLK && ctrlID == idDeviceList {
		u.openPhoneSettings()
		return
	}
	if evKind == C.MD_EVENT_CHANGE && ctrlID == idPhoneSettingsGroup {
		u.phoneSettingsGroupChanged()
		return
	}
	if evKind == C.MD_EVENT_CHANGE && ctrlID == idPhoneSettingsList {
		u.phoneSettingSelected()
		return
	}
	if evKind == C.MD_EVENT_CLICK {
		u.action(ctrlID)
	}
}

//export goMicDropDrainTestQueue
func goMicDropDrainTestQueue() {
	for {
		select {
		case fn := <-uiTestQueue:
			fn()
		default:
			return
		}
	}
}

func ShowError(err error) {
	if err == nil {
		return
	}
	cs := C.CString(err.Error())
	defer C.free(unsafe.Pointer(cs))
	C.md_ui_show_error(cs)
}

func Run(backend Backend, directory string, background bool) error {
	if runtime.GOARCH != "amd64" {
		return errors.New("MicDrop desktop on Linux requires x86_64 (amd64)")
	}
	return runWindow(backend, directory, background, false)
}

func runWindow(backend Backend, directory string, background bool, headlessTest bool) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	var reopenCh chan os.Signal
	var termCh chan os.Signal
	if !headlessTest {
		reopenCh = make(chan os.Signal, 1)
		signal.Notify(reopenCh, syscall.SIGUSR1)
		defer signal.Stop(reopenCh)

		termCh = make(chan os.Signal, 1)
		signal.Notify(termCh, os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
		defer signal.Stop(termCh)
	}

	lockFile, alreadyRunning, err := acquireInstanceLock(directory)
	if err != nil {
		return err
	}
	if alreadyRunning {
		return nil
	}
	releaseLock := sync.OnceFunc(func() {
		_ = syscall.Flock(int(lockFile.Fd()), syscall.LOCK_UN)
		_ = lockFile.Close()
	})
	defer releaseLock()

	settings, err := LoadSettings(directory)
	if err != nil {
		return err // Never overwrite corrupt/newer settings.
	}

	u := &desktopWindow{
		backend:         backend,
		controller:      NewController(backend),
		updates:         newUpdateManager(backend),
		settings:        settings,
		directory:       directory,
		headlessTest:    headlessTest,
		allowTestModals: uiAllowModalsInTest.Load(),
		releaseLock:     releaseLock,
		jobs:            make(chan uiResult, 1),
		closed:          make(chan struct{}),
		labelID:         1000,
	}
	detachWindow := sync.OnceFunc(func() {
		u.destroyed = true
		u.updates.SetWake(nil)
		u.updates.Close()
		if activeWindow == u {
			activeWindow = nil
		}
		close(u.closed)
	})
	activeWindow = u
	defer detachWindow()

	cTitle := C.CString("MicDrop " + version.Current().Version)
	var errBuf [256]C.char
	headlessFlag := C.int(0)
	if headlessTest {
		headlessFlag = 1
	}
	ok := C.md_app_init(cTitle, headlessFlag, C.int(idStart), C.int(idStop), C.int(idExit), &errBuf[0], C.size_t(len(errBuf)))
	C.free(unsafe.Pointer(cTitle))
	if ok == 0 {
		return errors.New(C.GoString(&errBuf[0]))
	}
	defer func() {
		detachWindow()
		C.md_app_cleanup()
	}()
	u.updates.SetWake(func() { C.md_app_dispatch_wake() })

	if reopenCh != nil || termCh != nil {
		go func() {
			for {
				select {
				case <-reopenCh:
					u.requestShow.Store(true)
					C.md_app_dispatch_wake()
				case <-termCh:
					u.requestQuit.Store(true)
					C.md_app_dispatch_wake()
				case <-u.closed:
					return
				}
			}
		}()
	}

	if err := u.build(); err != nil {
		return err
	}
	C.md_ui_layout()
	u.selectPage(0)
	u.trayUpdate("Stopped", false, false)
	u.refresh()
	u.updates.StartAutoCheck(settings.CheckUpdates, updateAutoCheckDelay)

	if background {
		if C.md_app_has_tray() != 0 {
			C.md_app_hide_window()
		} else {
			C.md_app_minimize_window()
		}
		// Startup is explicitly opted in. Existing approved phones still authorize
		// each session; neither startup nor pairing opens capture by itself.
		if err := u.controller.Start(settings); err != nil {
			u.show()
			u.showErr(err)
		}
	} else {
		u.show()
	}

	C.md_app_run()
	<-u.controller.Stop()
	return nil
}

func uiSetText(id int, text string) {
	cs := C.CString(text)
	C.md_ui_set_text(C.int(id), cs)
	C.free(unsafe.Pointer(cs))
}

func uiTextAt(id int) string {
	ptr := C.md_ui_copy_text(C.int(id))
	if ptr == nil {
		return ""
	}
	defer C.free(unsafe.Pointer(ptr))
	return C.GoString(ptr)
}

func accessibleTextForTest(id int) (name, description string) {
	n := C.md_ui_copy_accessible_text_for_test(C.int(id), 0)
	d := C.md_ui_copy_accessible_text_for_test(C.int(id), 1)
	defer C.free(unsafe.Pointer(n))
	defer C.free(unsafe.Pointer(d))
	return C.GoString(n), C.GoString(d)
}

func focusedForTest(id int) bool {
	return C.md_ui_is_focus_for_test(C.int(id)) != 0
}

func uiEnabled(id int, yes bool) {
	v := C.int(0)
	if yes {
		v = 1
	}
	C.md_ui_set_enabled(C.int(id), v)
}

func uiIsEnabled(id int) bool {
	return C.md_ui_is_enabled(C.int(id)) != 0
}

func uiReadOnly(id int, yes bool) {
	v := C.int(0)
	if yes {
		v = 1
	}
	C.md_ui_set_readonly(C.int(id), v)
}

func uiIsReadOnly(id int) bool {
	return C.md_ui_is_readonly(C.int(id)) != 0
}

func uiCheck(id int, yes bool) {
	v := C.int(0)
	if yes {
		v = 1
	}
	C.md_ui_set_checked(C.int(id), v)
}

func uiChecked(id int) bool {
	return C.md_ui_is_checked(C.int(id)) != 0
}

func uiSetVisible(id int, yes bool) {
	v := C.int(0)
	if yes {
		v = 1
		if id == idPhoneFieldBool || id == idPhoneFieldInt || id == idPhoneFieldChoice {
			// The same GTK widget can edit many settings. Refresh its label
			// even when moving directly between two switches.
			C.md_ui_set_field_accessibility(C.int(id), C.int(idPhoneFieldLabel), C.int(idPhoneFieldEffect))
		}
	}
	C.md_ui_set_visible(C.int(id), v)
}

func uiSetButtonStyle(id, style int) {
	C.md_ui_set_button_style(C.int(id), C.int(style))
}

func uiSetButtonDestructive(id int, destructive bool) {
	style := int(C.MD_STYLE_DEFAULT)
	if destructive {
		style = int(C.MD_STYLE_DESTRUCTIVE)
	}
	uiSetButtonStyle(id, style)
}

func uiSetStatusTone(id, tone int) {
	C.md_ui_set_status_tone(C.int(id), C.int(tone))
}

func uiSetMaxLength(id, maxLen int) {
	C.md_ui_set_max_length(C.int(id), C.int(maxLen))
}

func withCStringArray(labels []string, fn func(**C.char, C.int)) {
	if len(labels) == 0 {
		fn(nil, 0)
		return
	}
	ptrSize := unsafe.Sizeof((*C.char)(nil))
	raw := C.malloc(C.size_t(len(labels)) * C.size_t(ptrSize))
	if raw == nil {
		fn(nil, 0)
		return
	}
	defer C.free(raw)
	slice := unsafe.Slice((**C.char)(raw), len(labels))
	for i, s := range labels {
		slice[i] = C.CString(s)
	}
	defer func() {
		for _, p := range slice {
			C.free(unsafe.Pointer(p))
		}
	}()
	fn((**C.char)(raw), C.int(len(labels)))
}

func uiComboItems(id int, labels []string, selected int) {
	withCStringArray(labels, func(arr **C.char, count C.int) {
		C.md_ui_set_popup_items(C.int(id), arr, count, C.int(selected))
	})
}

func uiComboSelected(id int) int {
	return int(C.md_ui_popup_selected(C.int(id)))
}

func uiListItems(id int, labels []string, selected int) {
	withCStringArray(labels, func(arr **C.char, count C.int) {
		C.md_ui_set_list_items(C.int(id), arr, count, C.int(selected))
	})
}

func uiListSelected(id int) int {
	return int(C.md_ui_list_selected(C.int(id)))
}

func (u *desktopWindow) add(id, kind int, title string, page, x, y, w, h int) error {
	cs := C.CString(title)
	ok := C.md_ui_add_control(C.int(id), C.int(kind), cs, C.int(page), C.int(x), C.int(y), C.int(w), C.int(h))
	C.free(unsafe.Pointer(cs))
	if ok == 0 {
		return fmt.Errorf("create Linux control %d failed", id)
	}
	return nil
}

func (u *desktopWindow) build() error {
	var first error
	add := func(id, kind int, title string, page, x, y, w, h int) {
		if first == nil {
			first = u.add(id, kind, title, page, x, y, w, h)
		}
	}
	label := func(text string, page, x, y, w, h int) {
		u.labelID++
		add(u.labelID, C.MD_KIND_LABEL, text, page, x, y, w, h)
	}
	section := func(text string, page, x, y, w, h int) {
		u.labelID++
		add(u.labelID, C.MD_KIND_SECTION, text, page, x, y, w, h)
	}
	hint := func(text string, page, x, y, w, h int) {
		u.labelID++
		add(u.labelID, C.MD_KIND_HINT, text, page, x, y, w, h)
	}
	button := func(id int, text string, style, page, x, y, w int) {
		kind := C.MD_KIND_BUTTON
		if style == C.MD_STYLE_TAB || style == C.MD_STYLE_TAB_ACTIVE {
			kind = C.MD_KIND_TAB
		}
		add(id, kind, text, page, x, y, w, 30)
		uiSetButtonStyle(id, style)
	}
	combo := func(id, page, x, y, w int) {
		add(id, C.MD_KIND_POPUP, "", page, x, y, w, 28)
	}

	// Collapsible top update banner (page -2; visible only when an update is available).
	add(idUpdateBannerText, C.MD_KIND_LABEL, "", -2, 30, 18, -278, 20)
	add(idUpdateBannerAction, C.MD_KIND_BUTTON, "Download update", -2, -266, 14, 152, 28)
	uiSetButtonStyle(idUpdateBannerAction, C.MD_STYLE_PRIMARY)
	add(idUpdateBannerDismiss, C.MD_KIND_BUTTON, "Later", -2, -104, 14, 74, 28)
	uiSetButtonStyle(idUpdateBannerDismiss, C.MD_STYLE_DEFAULT)

	// Persistent header card & navigation tabs.
	add(idTitle, C.MD_KIND_TITLE, "MicDrop", -1, 30, 18, 148, 32)
	add(idStatus, C.MD_KIND_STATUS, "Stopped", -1, 30, 54, 148, 40)
	add(idDeviceMicStatus, C.MD_KIND_HINT, "", -1, 30, 96, 148, 38)
	add(idDeviceCount, C.MD_KIND_LABEL, "0 devices connected", -1, 188, 16, -268, 20)
	add(idDeviceList, C.MD_KIND_LIST, "", -1, 188, 38, -268, 52)
	add(idDeviceMetrics, C.MD_KIND_HINT, "Select a phone to view its connection.", -1, 188, 96, -268, 38)
	button(idStart, "Start host", C.MD_STYLE_PRIMARY, -1, -252, 20, 106)
	button(idStop, "Stop host", C.MD_STYLE_DESTRUCTIVE, -1, -136, 20, 106)
	button(idDeviceSettings, "Device settings…", C.MD_STYLE_DEFAULT, -1, -252, 58, 222)
	button(idDeviceMute, "Mute", C.MD_STYLE_DEFAULT, -1, -252, 96, 106)
	button(idDeviceDeafen, "Deafen", C.MD_STYLE_DEFAULT, -1, -136, 96, 106)

	button(idAudio, "Audio", C.MD_STYLE_TAB, -1, 16, 152, 108)
	button(idConnection, "Connection", C.MD_STYLE_TAB, -1, 132, 152, 124)
	button(idPhones, "Phones", C.MD_STYLE_TAB, -1, 264, 152, 108)
	button(idOptions, "Options", C.MD_STYLE_TAB, -1, 380, 152, 108)
	button(idGetApp, "Get phone app", C.MD_STYLE_TAB, -1, 496, 152, 152)

	// Persistent footer.
	add(idMessage, C.MD_KIND_HINT, "Select your audio devices and LAN adapter, then start the host.", -1, 18, -76, -18, 26)
	button(idSave, "Save settings", C.MD_STYLE_PRIMARY, -1, 16, -42, 136)
	button(idLogs, "Open logs", C.MD_STYLE_DEFAULT, -1, 164, -42, 120)
	add(idLogWarning, C.MD_KIND_HINT, "", -1, 296, -38, -124, 22)
	button(idExit, "Quit", C.MD_STYLE_DEFAULT, -1, -112, -42, 96)

	// Page 0: Audio.
	section("Audio routing", 0, 34, 208, -34, 24)
	label("Desktop audio source", 0, 34, 244, -34, 20)
	combo(idCapture, 0, 34, 268, -34)
	hint("PipeWire / PulseAudio capture starts only while a phone is connected.", 0, 34, 304, -34, 22)
	label("Phone microphone destination", 0, 34, 344, -34, 20)
	combo(idMicrophone, 0, 34, 368, -34)
	hint("Select a virtual sink (e.g. MicDropCable) here and its source as the microphone input in voice apps.", 0, 34, 404, -34, 36)
	button(idRefreshAudio, "Refresh devices", C.MD_STYLE_DEFAULT, 0, 34, 454, 148)
	button(idCableHelp, "Audio setup…", C.MD_STYLE_DEFAULT, 0, 194, 454, 136)

	// Page 1: Connection.
	section("Local network", 1, 34, 208, -34, 24)
	label("LAN adapter", 1, 34, 240, -34, 20)
	combo(idNetwork, 1, 34, 264, -206)
	button(idRefreshNetwork, "Refresh network", C.MD_STYLE_DEFAULT, 1, -194, 263, 160)
	label("Control port", 1, 34, 308, 120, 20)
	add(idPort, C.MD_KIND_EDIT, strconv.Itoa(u.settings.Port), 1, 34, 332, 112, 26)
	button(idFirewall, "Linux Firewall…", C.MD_STYLE_DEFAULT, 1, 162, 330, 176)
	section("Remote access", 1, 34, 384, -34, 24)
	add(idRemote, C.MD_KIND_CHECKBOX, "Enable remote connections", 1, 34, 416, -34, 26)
	add(idRemoteStatus, C.MD_KIND_HINT, "Reading remote configuration…", 1, 34, 448, -34, 34)
	button(idImport, "Import remote config…", C.MD_STYLE_DEFAULT, 1, 34, 490, 196)
	button(idForget, "Forget remote config", C.MD_STYLE_DESTRUCTIVE, 1, 242, 490, 184)

	// Page 2: Phones.
	section("Approved phones", 2, 34, 208, -312, 24)
	add(idPhoneList, C.MD_KIND_LIST, "", 2, 34, 236, -312, 114)
	button(idPair, "Pair a phone", C.MD_STYLE_PRIMARY, 2, 34, 358, 144)
	button(idRemove, "Remove phone", C.MD_STYLE_DESTRUCTIVE, 2, 190, 358, 152)
	section("Pending approval", 2, 34, 402, -312, 22)
	add(idPending, C.MD_KIND_MULTILINE, "No pending approval.", 2, 34, 430, -312, 68)
	button(idApprove, "Approve", C.MD_STYLE_PRIMARY, 2, 34, 508, 110)
	button(idReject, "Reject", C.MD_STYLE_DESTRUCTIVE, 2, 156, 508, 110)
	section("Pairing invitation", 2, -282, 208, 248, 24)
	add(idQR, C.MD_KIND_QR, qrPlaceholder, 2, -282, 236, 248, 248)
	button(idCopy, "Copy pairing link", C.MD_STYLE_DEFAULT, 2, -282, 494, 248)
	add(idExpiry, C.MD_KIND_HINT, "Pairing is closed.", 2, -282, 532, 248, 22)

	// Page 3: Options.
	section("Startup & notifications", 3, 34, 206, -34, 22)
	add(idStartup, C.MD_KIND_CHECKBOX, "Start host when I sign in", 3, 34, 234, -34, 24)
	add(idNotifications, C.MD_KIND_CHECKBOX, "Show connection, pairing, and update notifications", 3, 34, 262, -34, 24)
	section("Connection logs", 3, 34, 298, -34, 22)
	add(idSaveLogs, C.MD_KIND_CHECKBOX, "Save connection logs", 3, 34, 326, -34, 24)
	label("Maximum saved logs (0 keeps all)", 3, 34, 354, -34, 20)
	add(idLogRetention, C.MD_KIND_EDIT, strconv.Itoa(u.settings.LogRetention), 3, 34, 376, 112, 26)
	hint("Prunes oldest logs above the limit; active and existing files are kept.", 3, 34, 408, -34, 22)
	section("Updates", 3, 34, 442, -34, 22)
	add(idCheckUpdates, C.MD_KIND_CHECKBOX, "Check for updates automatically", 3, 34, 470, -34, 24)
	button(idCheckUpdatesNow, "Check for updates", C.MD_STYLE_DEFAULT, 3, 34, 500, 160)
	add(idUpdateStatus, C.MD_KIND_HINT, "", 3, 206, 505, -34, 22)

	// Public store codes are separate from private pairing invitations.
	add(idStoreGuide, C.MD_KIND_LABEL, storeGuide, storePage, 34, 206, -34, 22)
	for _, card := range storeCards {
		section(card.title, storePage, card.x, 234, 200, 22)
		add(card.qr, C.MD_KIND_STORE_QR, card.title+" store code", storePage, card.x, 258, 200, 200)
		button(card.button, card.action, C.MD_STYLE_DEFAULT, storePage, card.x, 464, 200)
		if first == nil {
			if data, size := renderStoreQR(card.bitmap()); len(data) > 0 {
				C.md_ui_set_store_qr(C.int(card.qr), (*C.uint8_t)(unsafe.Pointer(&data[0])), C.int(size))
			}
		}
	}
	add(idStoreNext, C.MD_KIND_HINT, storeNext, storePage, 34, 502, -34, 22)

	// Page 4: Phone settings editor.
	add(idPhoneSettingsTitle, C.MD_KIND_SECTION, "Phone settings", 4, 34, 208, -162, 26)
	button(idPhoneSettingsBack, "Back", C.MD_STYLE_DEFAULT, 4, -146, 206, 112)
	add(idPhoneSettingsGroup, C.MD_KIND_POPUP, "Settings group", 4, 34, 246, 332, 28)
	add(idPhoneSettingsList, C.MD_KIND_LIST, "Phone settings", 4, 34, 284, 332, 266)
	add(idPhoneFieldLabel, C.MD_KIND_SECTION, "Select a setting.", 4, 388, 246, -34, 44)
	add(idPhoneFieldBool, C.MD_KIND_CHECKBOX, "Enabled", 4, 388, 298, -34, 28)
	add(idPhoneFieldInt, C.MD_KIND_EDIT, "", 4, 388, 298, 140, 26)
	combo(idPhoneFieldChoice, 4, 388, 298, -34)
	add(idPhoneFieldEffect, C.MD_KIND_HINT, "", 4, 388, 336, -34, 44)
	button(idPhoneSettingsApply, "Apply setting", C.MD_STYLE_PRIMARY, 4, 388, 392, 148)
	button(idPhoneSettingsReload, "Reload", C.MD_STYLE_DEFAULT, 4, 548, 392, 112)
	add(idPhoneSettingsStatus, C.MD_KIND_HINT, "", 4, 388, 436, -34, 114)

	if first != nil {
		return first
	}
	C.md_ui_finish_phone_editor(idPhoneSettingsList, idPhoneSettingsBack)

	uiCheck(idRemote, u.settings.Remote)
	uiCheck(idNotifications, u.settings.Notifications)
	uiCheck(idSaveLogs, u.settings.SaveLogs)
	uiCheck(idCheckUpdates, u.settings.CheckUpdates)
	startup, err := startupEnabled()
	if err != nil {
		uiSetText(idMessage, "Linux autostart preference could not be read.")
	}
	uiCheck(idStartup, startup)
	u.tick()
	return nil
}

func (u *desktopWindow) selectPage(page int) {
	u.page = page
	C.md_ui_select_page(C.int(page))
	for _, tab := range desktopTabs {
		style := C.MD_STYLE_TAB
		if tab.page == page {
			style = C.MD_STYLE_TAB_ACTIVE
		}
		uiSetButtonStyle(tab.id, style)
	}
	u.phoneEditorVisibility()
}

func (u *desktopWindow) show() {
	C.md_app_show_window(1)
}

// Read device and adapter choices independently of unfinished numeric edits.
func (u *desktopWindow) inventorySettings() Settings {
	s := u.settings.Clone()
	selection := uiComboSelected(idNetwork)
	if selection >= 0 && selection < len(u.networks) {
		s.Interface = u.networks[selection].Interface
		s.AddressHint = u.networks[selection].Address
	}
	selection = uiComboSelected(idCapture)
	if selection >= 0 && selection < len(u.captureIDs) {
		s.CaptureDevice = u.captureIDs[selection]
	}
	selection = uiComboSelected(idMicrophone)
	if selection >= 0 && selection < len(u.microphoneIDs) {
		s.MicrophoneDevice = u.microphoneIDs[selection]
	}
	return s
}

func (u *desktopWindow) preferences() (Settings, error) {
	s := u.inventorySettings()
	port, err := strconv.Atoi(strings.TrimSpace(uiTextAt(idPort)))
	if err != nil {
		return s, errors.New("enter a LAN port between 1 and 65535")
	}
	s.Port = port
	s.Remote = uiChecked(idRemote)
	s.Notifications = uiChecked(idNotifications)
	s.SaveLogs = uiChecked(idSaveLogs)
	s.CheckUpdates = uiChecked(idCheckUpdates)
	retention, err := parseLogRetention(uiTextAt(idLogRetention))
	if err != nil {
		return s, err
	}
	s.LogRetention = retention
	return s, s.Validate()
}

func (u *desktopWindow) commitPreferences(s Settings) error {
	if err := SaveSettings(u.directory, s); err != nil {
		return err
	}
	u.settings = s
	u.updates.SetAutoCheck(s.CheckUpdates)
	uiSetText(idMessage, "Settings saved.")
	return nil
}

func (u *desktopWindow) work(fn func() uiResult) {
	if u.busy || u.closing {
		return
	}
	u.busy = true
	u.tick()
	go func() {
		result := fn()
		select {
		case u.jobs <- result:
			C.md_app_dispatch_wake()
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
	u.work(func() uiResult {
		devices, err := u.backend.Devices()
		networks, netErr := Networks()
		if err == nil {
			err = netErr
		}
		remote, _ := u.backend.RemoteStatus()
		return uiResult{devices: devices, networks: networks, remote: remote, err: err, refresh: true, shown: shown}
	})
}

func (u *desktopWindow) inventory(r uiResult) {
	u.devices = r.devices
	for _, input := range []struct {
		id           int
		saved, first string
	}{
		{idCapture, r.shown.CaptureDevice, "Default Linux output"},
		{idMicrophone, r.shown.MicrophoneDevice, "Disabled — desktop playback only"},
	} {
		ids := []string{""}
		labels := []string{input.first}
		selection := 0
		found := input.saved == ""
		for _, device := range r.devices {
			ids = append(ids, device.ID)
			labels = append(labels, device.Name)
			if device.ID == input.saved {
				selection = len(ids) - 1
				found = true
			}
		}
		if !found {
			ids = append(ids, input.saved)
			labels = append(labels, "Saved device unavailable — select a replacement")
			selection = len(ids) - 1
		}
		uiComboItems(input.id, labels, selection)
		if input.id == idCapture {
			u.captureIDs = ids
		} else {
			u.microphoneIDs = ids
		}
	}
	u.networks = append([]Network{{}}, r.networks...)
	labels := []string{"Choose your home LAN adapter"}
	selection := 0
	found := r.shown.Interface == ""
	resolved, resolveErr := ResolveNetwork(r.shown, r.networks)
	for i, n := range r.networks {
		labels = append(labels, n.Label())
		if resolveErr == nil && n == resolved {
			selection = i + 1
			found = true
		}
	}
	if !found {
		u.networks = append(u.networks, Network{r.shown.Interface, r.shown.AddressHint})
		labels = append(labels, "Saved adapter unavailable — "+r.shown.Interface)
		selection = len(labels) - 1
	}
	uiComboItems(idNetwork, labels, selection)
	uiSetText(idRemoteStatus, r.remote)
}

func (u *desktopWindow) dismissModal() {
	if u.cancelModal != nil {
		u.cancelModal()
	}
	C.md_ui_dismiss_modals()
}

func (u *desktopWindow) finishModal() {
	u.modal = false
	if u.closing && !u.destroyed {
		C.md_app_dispatch_wake()
	}
}

func (u *desktopWindow) showErr(err error) {
	if err == nil || u.closing || u.destroyed || u.modal {
		return
	}
	if u.headlessTest && !u.allowTestModals && u.modalRunner == nil {
		uiSetText(idMessage, err.Error())
		return
	}
	u.modal = true
	defer u.finishModal()
	if u.modalRunner != nil {
		u.modalRunner("error", "MicDrop", err.Error())
		return
	}
	ShowError(err)
}

func (u *desktopWindow) showInfo(title, message string) {
	if u.closing || u.destroyed || u.modal || (u.headlessTest && !u.allowTestModals && u.modalRunner == nil) {
		return
	}
	u.modal = true
	defer u.finishModal()
	if u.modalRunner != nil {
		u.modalRunner("info", title, message)
		return
	}
	cTitle := C.CString(title)
	cMsg := C.CString(message)
	defer C.free(unsafe.Pointer(cTitle))
	defer C.free(unsafe.Pointer(cMsg))
	C.md_ui_show_info(cTitle, cMsg)
}

func (u *desktopWindow) askConfirm(text string) bool {
	if u.closing || u.destroyed || u.modal || (u.headlessTest && !u.allowTestModals && u.modalRunner == nil) {
		return false
	}
	u.modal = true
	defer u.finishModal()
	if u.modalRunner != nil {
		ok, _ := u.modalRunner("confirm", "MicDrop", text)
		return ok && !u.closing
	}
	cs := C.CString(text)
	defer C.free(unsafe.Pointer(cs))
	return C.md_ui_confirm(cs) != 0 && !u.closing
}

func (u *desktopWindow) pickConfig() (string, error) {
	if u.closing || u.destroyed || u.modal || (u.headlessTest && !u.allowTestModals && u.modalRunner == nil) {
		return "", nil
	}
	u.modal = true
	defer u.finishModal()
	if u.modalRunner != nil {
		_, chosen := u.modalRunner("file", "Import private MicDrop remote configuration", "")
		if u.closing {
			return "", nil
		}
		return chosen, nil
	}
	ptr := C.md_ui_choose_json_file()
	if ptr == nil {
		return "", nil
	}
	defer C.free(unsafe.Pointer(ptr))
	if u.closing {
		return "", nil
	}
	return C.GoString(ptr), nil
}

func (u *desktopWindow) trayUpdate(status string, running, connected bool) {
	if u.destroyed {
		return
	}
	if u.trayStatus == status && u.trayRunning == running && u.trayConnected == connected {
		return
	}
	u.trayStatus = status
	u.trayRunning = running
	u.trayConnected = connected
	cs := C.CString(status)
	runFlag := C.int(0)
	if running {
		runFlag = 1
	}
	connFlag := C.int(0)
	if connected {
		connFlag = 1
	}
	C.md_ui_update_tray(cs, runFlag, connFlag)
	C.free(unsafe.Pointer(cs))
}

func (u *desktopWindow) notify(notice Notice) {
	if u.destroyed || u.headlessTest {
		return
	}
	cTitle := C.CString(notice.Title)
	cBody := C.CString(notice.Message)
	warnFlag := C.int(0)
	if notice.Warning {
		warnFlag = 1
	}
	C.md_ui_notify(cTitle, cBody, warnFlag)
	C.free(unsafe.Pointer(cTitle))
	C.free(unsafe.Pointer(cBody))
}

func (u *desktopWindow) tick() {
	if u.destroyed {
		return
	}
	if u.requestQuit.Swap(false) && !u.closing {
		u.closing = true
		u.updates.Close()
		u.controller.Stop()
	}
	if u.closing && u.modal {
		u.dismissModal()
	}
	if u.requestShow.Swap(false) && !u.closing {
		u.show()
	}
	select {
	case r := <-u.jobs:
		u.busy = false
		if r.refresh {
			u.inventory(r)
		} else {
			remote, _ := u.backend.RemoteStatus()
			uiSetText(idRemoteStatus, remote)
		}
		if r.err != nil {
			if u.modal && !u.closing {
				uiSetText(idMessage, r.err.Error())
			} else if !u.closing {
				u.showErr(r.err)
			}
		} else if r.message != "" {
			uiSetText(idMessage, r.message)
		}
	default:
	}

	state := u.controller.Snapshot()
	u.renderConnections(state)
	stopped, ready := state.Phase == "stopped", state.Phase == "ready"
	if u.closing && stopped && !u.busy && !u.modal {
		u.destroyed = true
		<-u.controller.Stop()
		if u.releaseLock != nil {
			u.releaseLock()
		}
		C.md_app_stop_loop()
		return
	}

	editable := stopped && !u.busy && !u.closing
	for _, id := range []int{
		idStart, idSave, idCapture, idMicrophone, idRefreshAudio,
		idNetwork, idRefreshNetwork, idRemote, idImport, idForget,
		idNotifications, idSaveLogs, idCheckUpdates,
	} {
		uiEnabled(id, editable)
	}
	uiReadOnly(idPort, !editable)
	uiReadOnly(idLogRetention, !editable || !uiChecked(idSaveLogs))
	uiEnabled(idStop, !stopped && state.Phase != "stopping" && !u.closing)
	uiEnabled(idStartup, !u.closing)
	canPair := ready && !state.pairingBusy() && !u.closing
	uiEnabled(idPair, canPair)
	uiEnabled(idRemove, canPair && len(state.Phones) != 0)
	uiEnabled(idPhoneList, ready && !u.closing)
	view := state.pairingCard(canPair, editable)
	canDecide := ready && view.canDecide(state) && !u.closing
	uiEnabled(idApprove, canDecide && !state.needsPairingSlot())
	uiEnabled(idReject, canDecide)
	uiEnabled(idCopy, view.offersLink() && !u.closing)

	if uiTextAt(idStatus) != state.Status {
		uiSetText(idStatus, state.Status)
	}
	if tone := hostStatusTone(state); tone != u.statusTone {
		u.statusTone = tone
		uiSetStatusTone(idStatus, tone)
	}
	if state.Revision != u.lastRevision {
		u.lastRevision = state.Revision
		if warning := state.logWarning(); uiTextAt(idLogWarning) != warning {
			uiSetText(idLogWarning, warning)
		}
		if state.Message != "" {
			uiSetText(idMessage, state.Message)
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
			idx := uiListSelected(idPhoneList)
			if idx >= 0 && idx < len(u.phoneKeys) {
				selected = u.phoneKeys[idx]
			}
			u.phoneDisplay = phoneDisplay.String()
			u.phoneKeys = nil
			var labels []string
			selIndex := -1
			for i, phone := range state.Phones {
				u.phoneKeys = append(u.phoneKeys, phone.Key)
				labels = append(labels, phone.Name+"  ·  "+phone.Key[:min(12, len(phone.Key))])
				if phone.Key == selected {
					selIndex = i
				}
			}
			uiListItems(idPhoneList, labels, selIndex)
		}
	}

	pending := u.pairingDetails(state, "\n", time.Now())
	if uiTextAt(idPending) != pending {
		uiSetText(idPending, pending)
	}
	if view != u.pairing {
		u.pairing = view
		var hint string
		u.qr, hint = view.qrDisplay()
		uiSetText(idQR, hint)
		if pixels, size := renderQRBitmapRGBA(u.qr, 520); len(pixels) > 0 && size > 0 {
			C.md_ui_set_qr_rgba((*C.uint8_t)(unsafe.Pointer(&pixels[0])), C.int(size))
		} else {
			C.md_ui_set_qr_rgba(nil, 0)
		}
	}

	expiry := "Pairing is closed."
	if state.Link != "" {
		expiry = "Private · expires in " + strconv.Itoa(max(0, int(time.Until(state.Expires).Seconds()))) + " seconds"
	}
	if uiTextAt(idExpiry) != expiry {
		uiSetText(idExpiry, expiry)
	}

	u.trayUpdate(state.Status, !stopped, state.SessionState == "connected")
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
	if uiTextAt(idUpdateStatus) != snap.StatusText {
		uiSetText(idUpdateStatus, snap.StatusText)
	}
	uiEnabled(idCheckUpdatesNow, !u.closing && !snap.Checking && !snap.Installing)
	if snap.BannerVisible {
		if uiTextAt(idUpdateBannerText) != snap.BannerText {
			uiSetText(idUpdateBannerText, snap.BannerText)
		}
		if uiTextAt(idUpdateBannerAction) != snap.ActionLabel {
			uiSetText(idUpdateBannerAction, snap.ActionLabel)
		}
		uiEnabled(idUpdateBannerAction, !u.closing && !snap.Installing)
		uiEnabled(idUpdateBannerDismiss, !u.closing && !snap.Installing)
	}
	if snap.BannerVisible != u.updateBannerVisible {
		u.updateBannerVisible = snap.BannerVisible
		offset := C.int(0)
		if u.updateBannerVisible {
			offset = C.int(updateBannerHeight)
		}
		C.md_ui_set_banner_offset(offset)
	}
	if note := u.updates.TakeNotice(); note != nil && u.settings.Notifications {
		u.notify(*note)
	}
	if err := u.updates.TakeError(); err != nil {
		u.showErr(err)
	}
}

func (u *desktopWindow) action(id int) {
	state := u.controller.Snapshot()
	if u.closing || u.destroyed || (u.modal && id != idStop && id != idExit) {
		return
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
		url := storeURL(id)
		if u.headlessTest {
			uiSetText(idMessage, url)
			return
		}
		cs := C.CString(url)
		ok := C.md_ui_open_url(cs)
		C.free(unsafe.Pointer(cs))
		if ok == 0 {
			u.showErr(errors.New("Could not open the store. Scan its code with your phone camera."))
		}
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
		u.showErr(u.startHost())
	case idStop:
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
		u.work(func() uiResult {
			return uiResult{err: u.backend.ImportRemote(path), message: "Remote config imported. Enable remote connections and save."}
		})
	case idForget:
		if state.Phase != "stopped" || u.busy {
			return
		}
		if u.askConfirm("Remove remote configuration? Paired phones stay on LAN; remote access will require re-importing a config.") {
			if u.closing || u.destroyed || u.busy || u.controller.Snapshot().Phase != "stopped" {
				return
			}
			u.work(func() uiResult {
				return uiResult{err: u.backend.ForgetRemote(), message: "Remote config removed."}
			})
		}
	case idSaveLogs:
		// A read-only limit must not block Save or Start. Keep a valid edit.
		if !uiChecked(idSaveLogs) {
			if _, err := parseLogRetention(uiTextAt(idLogRetention)); err != nil {
				uiSetText(idLogRetention, strconv.Itoa(u.settings.LogRetention))
			}
		}
	case idStartup:
		yes := uiChecked(idStartup)
		if yes {
			if state.Phase != "stopped" || u.busy {
				u.showErr(errors.New("stop the host and save its settings before enabling startup"))
				uiCheck(idStartup, false)
				return
			}
			if err := u.saveForStartup(); err != nil {
				u.showErr(err)
				uiCheck(idStartup, false)
				return
			}
		}
		if err := setStartup(yes); err != nil {
			u.showErr(err)
			actual, _ := startupEnabled()
			uiCheck(idStartup, actual)
		}
	case idPair:
		u.showErr(u.pairPhone(state))
	case idApprove, idReject:
		if !u.pairing.canDecide(state) {
			break // Refresh the displayed request before accepting a new click.
		}
		pending := state.Pending
		action := "reject"
		if id == idApprove {
			if !u.askConfirm("Approve this phone only if its request ID matches:\n\n" + pending.ID + "\n\nUnverified name: " + pending.Name + "\nPhone key: " + pending.Key) {
				return
			}
			action = "approve"
		}
		if u.closing || u.destroyed {
			return
		}
		u.showErr(u.controller.Command(Command{Action: action, Value: pending.ID}))
	case idRemove:
		idx := uiListSelected(idPhoneList)
		u.showErr(u.removePhone(state, idx, "\n"))
	case idCopy:
		u.showErr(u.copyPairingLink(state, func(link string) error {
			cs := C.CString(link)
			ok := C.md_ui_copy_clipboard(cs)
			C.free(unsafe.Pointer(cs))
			if ok == 0 {
				return errors.New("cannot copy pairing link")
			}
			return nil
		}))
	case idLogs:
		directory := filepath.Join(u.directory, "logs")
		if err := os.MkdirAll(directory, 0700); err != nil {
			u.showErr(err)
		} else {
			cs := C.CString(directory)
			ok := C.md_ui_open_path(cs)
			C.free(unsafe.Pointer(cs))
			if ok == 0 {
				u.showErr(errors.New("Linux desktop could not open the logs folder"))
			}
		}
	case idFirewall:
		if !u.modal && !u.closing && !u.destroyed {
			port := u.settings.Port
			if p, err := strconv.Atoi(strings.TrimSpace(uiTextAt(idPort))); err == nil && p >= 1 && p <= 65535 {
				port = p
			}
			u.showInfo(
				"Linux firewall ports",
				fmt.Sprintf(
					"Allow these ports on your trusted LAN if ufw or firewalld blocks connections:\n\n"+
						"• Control: %d/tcp\n"+
						"• Discovery (mDNS): 5353/udp\n"+
						"• Audio media: ephemeral UDP on LAN\n\n"+
						"ufw: sudo ufw allow %d/tcp\n"+
						"firewalld: sudo firewall-cmd --add-port=%d/tcp --add-service=mdns",
					port, port, port),
			)
		}
	case idCableHelp:
		u.showInfo(
			"Audio and virtual microphone setup",
			"Desktop audio:\n"+
				"Captures PipeWire or PulseAudio monitor sources automatically while a phone is connected.\n\n"+
				"Phone microphone (optional):\n"+
				"Create a virtual sink and source:\n"+
				"  pactl load-module module-null-sink sink_name=MicDropCable sink_properties=device.description=MicDropCable\n"+
				"  pactl load-module module-remap-source master=MicDropCable.monitor source_name=MicDropMic source_properties=device.description=MicDropMic\n\n"+
				"Choose MicDropCable here and MicDropMic (or Monitor of MicDropCable) in your voice app.",
		)
	case idCheckUpdatesNow:
		if u.updates != nil {
			u.updates.CheckNow()
		}
	case idUpdateBannerDismiss:
		if u.updates != nil {
			u.updates.Dismiss()
		}
	case idUpdateBannerAction:
		if u.updates == nil {
			return
		}
		snap := u.updates.Snapshot()
		if snap.Available == nil || snap.Installing {
			return
		}
		if err := updater.ValidateReleaseURL(snap.Available.PageURL); err != nil {
			u.showErr(err)
			return
		}
		if u.headlessTest {
			uiSetText(idMessage, snap.Available.PageURL)
			return
		}
		cs := C.CString(snap.Available.PageURL)
		ok := C.md_ui_open_url(cs)
		C.free(unsafe.Pointer(cs))
		if ok == 0 {
			u.showErr(errors.New("Linux desktop could not open the MicDrop release page"))
		}
	case idExit:
		u.closing = true
		u.updates.Close()
		u.dismissModal()
		u.controller.Stop()
	}
	u.tick()
}

func wakeTestQueue() {
	C.md_app_wake_test()
}

func triggerControlForTest(id, kind int) {
	C.md_ui_trigger(C.int(id), C.int(kind))
}

func popupCountForTest(id int) int {
	return int(C.md_ui_popup_count(C.int(id)))
}

func popupFindExactForTest(id int, title string) int {
	cs := C.CString(title)
	defer C.free(unsafe.Pointer(cs))
	return int(C.md_ui_popup_find_exact(C.int(id), cs))
}

func controlVisibleForTest(id int) bool {
	return C.md_ui_control_visible_for_test(C.int(id)) != 0
}

func controlBoundsForTest(id int) (bool, int, int, int, int, int, int) {
	var x, y, w, h, winW, winH C.int
	ok := C.md_ui_check_bounds(C.int(id), &x, &y, &w, &h, &winW, &winH)
	return ok != 0, int(x), int(y), int(w), int(h), int(winW), int(winH)
}

func tabFromForTest(id int) int {
	return int(C.md_ui_tab_from_for_test(C.int(id)))
}

func capturePNGForTest(path string) bool {
	cs := C.CString(path)
	defer C.free(unsafe.Pointer(cs))
	return C.md_ui_capture_png(cs) != 0
}

func hasActiveModalForTest() bool {
	return C.md_ui_has_active_modal() != 0
}

func hasTrayForTest() bool {
	return C.md_app_has_tray() != 0
}

func windowVisibleForTest() bool {
	return C.md_ui_window_visible_for_test() != 0
}

func closeWindowForTest() {
	C.md_ui_close_window_for_test()
}

func configureTrayForTest(simIndicator bool, hostOverride int, dbusAddr string) {
	sim := C.int(0)
	if simIndicator {
		sim = 1
	}
	var cAddr *C.char
	if dbusAddr != "" {
		cAddr = C.CString(dbusAddr)
		defer C.free(unsafe.Pointer(cAddr))
	}
	C.md_test_configure_tray(sim, C.int(hostOverride), cAddr)
}

func setAllowModalsForTest(allow bool) {
	uiAllowModalsInTest.Store(allow)
	flag := C.int(0)
	if allow {
		flag = 1
	}
	C.md_test_set_allow_modals(flag)
}

func dismissModalsForTest() {
	C.md_ui_dismiss_modals()
}

func liveModalObjectsForTest() int {
	return int(C.md_test_live_modal_objects())
}

func trayCleanupStatsForTest() (liveObjects int, menuDestroyedBeforeIndicator bool, criticalLogs int) {
	var live, destroyedBefore, criticals C.int
	C.md_test_tray_cleanup_stats(&live, &destroyedBefore, &criticals)
	return int(live), destroyedBefore != 0, int(criticals)
}
