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

	"github.com/maskarauder/MicDrop/internal/i18n"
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

type desktopWindow struct {
	backend                    Backend
	controller                 *Controller
	updates                    *updateManager
	updateBannerVisible        bool
	updateBannerOffer          updateOffer
	settings                   Settings
	directory                  string
	page                       int
	headlessTest               bool
	trayRunning, trayConnected bool
	trayStatus                 string
	busy, closing, destroyed   bool
	checkingInventory          bool
	pendingStart               startAction
	cancelRouteCheck           func()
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
	shownAudio                 audioButtons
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

func syncNativeChromeStrings() {
	var strs []*C.char
	cstr := func(s string) *C.char {
		p := C.CString(s)
		strs = append(strs, p)
		return p
	}
	defer func() {
		for _, p := range strs {
			C.free(unsafe.Pointer(p))
		}
	}()
	cfg := C.MdChromeStrings{
		app_title:           cstr(i18n.T("app.title")),
		cancel:              cstr(i18n.T("app.cancel")),
		confirm:             cstr(i18n.T("app.confirm")),
		import_title:        cstr(i18n.T("dialog.import_title")),
		import_filter:       cstr(i18n.T("dialog.import_filter_gtk")),
		import_btn:          cstr(i18n.T("dialog.import_btn_gtk")),
		cancel_btn:          cstr(i18n.T("dialog.cancel_btn_gtk")),
		tray_open:           cstr(i18n.T("tray.open")),
		tray_start:          cstr(i18n.T("tray.start")),
		tray_stop:           cstr(i18n.T("tray.stop")),
		tray_quit:           cstr(i18n.T("tray.quit")),
		tray_stopped_header: cstr(i18n.Tf("tray.header_format", "status", i18n.T("status.stopped"))),
	}
	C.md_ui_set_strings(&cfg)
}

func ShowError(err error) {
	if err == nil {
		return
	}
	syncNativeChromeStrings()
	cs := C.CString(err.Error())
	defer C.free(unsafe.Pointer(cs))
	C.md_ui_show_error(cs)
}

func Run(backend Backend, directory string, background bool) error {
	i18n.InitSystemLocale()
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

	syncNativeChromeStrings()
	cTitle := C.CString(i18n.Tf("app.window_title", "version", version.Current().Version))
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
	u.trayUpdate(i18n.T("status.stopped"), false, false)
	u.refresh()
	if u.closing {
		return nil // The initial tick handled a quit request before startup.
	}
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
	// Keep the target of Mute and Deafen visible when phone rows move.
	reveal := C.int(0)
	if id == idDeviceList {
		reveal = 1
	}
	withCStringArray(labels, func(arr **C.char, count C.int) {
		C.md_ui_set_list_items(C.int(id), arr, count, C.int(selected), reveal)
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
	add(idUpdateBannerText, C.MD_KIND_LABEL, "", -2, 30, 16, -308, 24)
	add(idUpdateBannerAction, C.MD_KIND_BUTTON, i18n.T("update.action_download"), -2, -296, 14, 172, 28)
	uiSetButtonStyle(idUpdateBannerAction, C.MD_STYLE_PRIMARY)
	add(idUpdateBannerDismiss, C.MD_KIND_BUTTON, i18n.T("update.later"), -2, -114, 14, 84, 28)
	uiSetButtonStyle(idUpdateBannerDismiss, C.MD_STYLE_DEFAULT)

	// Persistent header card & navigation tabs.
	add(idTitle, C.MD_KIND_TITLE, i18n.T("app.title"), -1, 30, 18, 148, 32)
	add(idStatus, C.MD_KIND_STATUS, i18n.T("status.stopped"), -1, 30, 54, 148, 40)
	add(idDeviceMicStatus, C.MD_KIND_HINT, "", -1, 30, 96, 148, 38)
	add(idDeviceCount, C.MD_KIND_LABEL, i18n.Plural("header.devices_connected", 0, "count", "0"), -1, 188, 16, -286, 20)
	add(idDeviceList, C.MD_KIND_LIST, "", -1, 188, 38, -286, 52)
	add(idDeviceMetrics, C.MD_KIND_HINT, i18n.T("header.select_phone_metrics"), -1, 188, 96, -286, 38)
	button(idStart, i18n.T("header.start_host"), C.MD_STYLE_PRIMARY, -1, -274, 20, 118)
	button(idStop, i18n.T("header.stop_host"), C.MD_STYLE_DESTRUCTIVE, -1, -148, 20, 118)
	button(idDeviceSettings, i18n.T("header.device_settings"), C.MD_STYLE_DEFAULT, -1, -274, 58, 244)
	button(idDeviceMute, i18n.T("header.mute"), C.MD_STYLE_DEFAULT, -1, -274, 96, 118)
	button(idDeviceDeafen, i18n.T("header.deafen"), C.MD_STYLE_DEFAULT, -1, -148, 96, 118)

	button(idAudio, i18n.T("tabs.audio"), C.MD_STYLE_TAB, -1, 16, 152, 104)
	button(idConnection, i18n.T("tabs.connection"), C.MD_STYLE_TAB, -1, 128, 152, 134)
	button(idPhones, i18n.T("tabs.phones"), C.MD_STYLE_TAB, -1, 270, 152, 112)
	button(idOptions, i18n.T("tabs.options"), C.MD_STYLE_TAB, -1, 390, 152, 112)
	button(idGetApp, i18n.T("tabs.get_app"), C.MD_STYLE_TAB, -1, 510, 152, 174)

	// Persistent footer.
	add(idMessage, C.MD_KIND_HINT, i18n.T("footer.initial"), -1, 18, -76, -18, 32)
	button(idSave, i18n.T("footer.save"), C.MD_STYLE_PRIMARY, -1, 16, -42, 176)
	button(idLogs, i18n.T("footer.logs"), C.MD_STYLE_DEFAULT, -1, 204, -42, 148)
	add(idLogWarning, C.MD_KIND_HINT, "", -1, 364, -38, -132, 22)
	button(idExit, i18n.T("footer.quit"), C.MD_STYLE_DEFAULT, -1, -120, -42, 104)

	// Page 0: Audio.
	section(i18n.T("audio.section"), 0, 34, 208, -34, 24)
	label(i18n.T("audio.capture_label"), 0, 34, 244, -34, 20)
	combo(idCapture, 0, 34, 268, -34)
	hint(i18n.T("audio.capture_hint_linux"), 0, 34, 304, -34, 34)
	label(i18n.T("audio.mic_label"), 0, 34, 344, -34, 20)
	combo(idMicrophone, 0, 34, 368, -34)
	hint(i18n.T("audio.mic_hint_linux"), 0, 34, 404, -34, 36)
	button(idRefreshAudio, i18n.T("audio.refresh"), C.MD_STYLE_DEFAULT, 0, 34, 454, 178)
	button(idCableHelp, i18n.T("audio.cable_help_unix"), C.MD_STYLE_DEFAULT, 0, 224, 454, 164)

	// Page 1: Connection.
	section(i18n.T("connection.section_lan"), 1, 34, 208, -34, 24)
	label(i18n.T("connection.adapter_label"), 1, 34, 240, -34, 20)
	combo(idNetwork, 1, 34, 264, -226)
	button(idRefreshNetwork, i18n.T("connection.refresh"), C.MD_STYLE_DEFAULT, 1, -214, 263, 180)
	label(i18n.T("connection.port_label"), 1, 34, 308, 160, 20)
	add(idPort, C.MD_KIND_EDIT, strconv.Itoa(u.settings.Port), 1, 34, 332, 112, 26)
	button(idFirewall, i18n.T("connection.firewall_linux"), C.MD_STYLE_DEFAULT, 1, 162, 330, 196)
	section(i18n.T("connection.section_remote"), 1, 34, 384, -34, 24)
	add(idRemote, C.MD_KIND_CHECKBOX, i18n.T("connection.enable_remote"), 1, 34, 416, -34, 26)
	add(idRemoteStatus, C.MD_KIND_HINT, i18n.T("connection.reading_remote"), 1, 34, 448, -34, 34)
	button(idImport, i18n.T("connection.import"), C.MD_STYLE_DEFAULT, 1, 34, 490, 230)
	button(idForget, i18n.T("connection.forget"), C.MD_STYLE_DESTRUCTIVE, 1, 276, 490, 220)

	// Page 2: Phones.
	section(i18n.T("phones.section_approved"), 2, 34, 208, -312, 24)
	add(idPhoneList, C.MD_KIND_LIST, "", 2, 34, 236, -312, 114)
	button(idPair, i18n.T("phones.pair"), C.MD_STYLE_PRIMARY, 2, 34, 358, 156)
	button(idRemove, i18n.T("phones.remove"), C.MD_STYLE_DESTRUCTIVE, 2, 202, 358, 166)
	section(i18n.T("phones.section_pending"), 2, 34, 402, -312, 22)
	add(idPending, C.MD_KIND_MULTILINE, i18n.T("phones.no_pending"), 2, 34, 430, -312, 68)
	button(idApprove, i18n.T("phones.approve"), C.MD_STYLE_PRIMARY, 2, 34, 508, 124)
	button(idReject, i18n.T("phones.reject"), C.MD_STYLE_DESTRUCTIVE, 2, 170, 508, 124)
	section(i18n.T("phones.section_invitation"), 2, -282, 208, 248, 24)
	add(idQR, C.MD_KIND_QR, qrPlaceholderText(), 2, -282, 236, 248, 248)
	button(idCopy, i18n.T("phones.copy_link"), C.MD_STYLE_DEFAULT, 2, -282, 494, 248)
	add(idExpiry, C.MD_KIND_HINT, i18n.T("phones.pairing_closed"), 2, -282, 532, 248, 22)

	// Page 3: Options.
	section(i18n.T("options.section_startup"), 3, 34, 206, -34, 22)
	add(idStartup, C.MD_KIND_CHECKBOX, i18n.T("options.startup_linux"), 3, 34, 234, -34, 24)
	add(idNotifications, C.MD_KIND_CHECKBOX, i18n.T("options.notifications"), 3, 34, 262, -34, 24)
	section(i18n.T("options.section_logs"), 3, 34, 298, -34, 22)
	add(idSaveLogs, C.MD_KIND_CHECKBOX, i18n.T("options.save_logs"), 3, 34, 326, -34, 24)
	label(i18n.T("options.log_limit"), 3, 34, 354, -34, 20)
	add(idLogRetention, C.MD_KIND_EDIT, strconv.Itoa(u.settings.LogRetention), 3, 34, 376, 112, 26)
	hint(i18n.T("options.log_limit_hint"), 3, 34, 406, -34, 32)
	section(i18n.T("options.section_updates"), 3, 34, 442, -34, 22)
	add(idCheckUpdates, C.MD_KIND_CHECKBOX, i18n.T("options.auto_updates"), 3, 34, 470, -34, 24)
	button(idCheckUpdatesNow, i18n.T("options.check_updates"), C.MD_STYLE_DEFAULT, 3, 34, 500, 190)
	add(idUpdateStatus, C.MD_KIND_HINT, "", 3, 236, 502, -34, 28)

	// Public store codes are separate from private pairing invitations.
	add(idStoreGuide, C.MD_KIND_LABEL, storeGuideText(), storePage, 34, 202, -34, 30)
	for _, card := range localizedStoreCards() {
		section(card.title, storePage, card.x, 234, 200, 22)
		add(card.qr, C.MD_KIND_STORE_QR, i18n.Tf("store.code_label", "title", card.title), storePage, card.x, 258, 200, 200)
		button(card.button, card.action, C.MD_STYLE_DEFAULT, storePage, card.x, 464, 200)
		if first == nil {
			if data, size := renderStoreQR(card.bitmap()); len(data) > 0 {
				C.md_ui_set_store_qr(C.int(card.qr), (*C.uint8_t)(unsafe.Pointer(&data[0])), C.int(size))
			}
		}
	}
	add(idStoreNext, C.MD_KIND_HINT, storeNextText(), storePage, 34, 496, -34, 30)

	// Page 4: Phone settings editor.
	add(idPhoneSettingsTitle, C.MD_KIND_SECTION, i18n.T("phone_settings.title"), 4, 34, 208, -172, 26)
	button(idPhoneSettingsBack, i18n.T("app.back"), C.MD_STYLE_DEFAULT, 4, -156, 206, 122)
	add(idPhoneSettingsGroup, C.MD_KIND_POPUP, i18n.T("phone_settings.group_a11y"), 4, 34, 246, 332, 28)
	add(idPhoneSettingsList, C.MD_KIND_LIST, i18n.T("phone_settings.list_a11y"), 4, 34, 284, 332, 266)
	add(idPhoneFieldLabel, C.MD_KIND_SECTION, i18n.T("phone_settings.select_setting"), 4, 388, 246, -34, 44)
	add(idPhoneFieldBool, C.MD_KIND_CHECKBOX, i18n.T("app.enabled"), 4, 388, 298, -34, 28)
	add(idPhoneFieldInt, C.MD_KIND_EDIT, "", 4, 388, 298, 140, 26)
	combo(idPhoneFieldChoice, 4, 388, 298, -34)
	add(idPhoneFieldEffect, C.MD_KIND_HINT, "", 4, 388, 336, -34, 50)
	button(idPhoneSettingsApply, i18n.T("phone_settings.apply"), C.MD_STYLE_PRIMARY, 4, 388, 392, 170)
	button(idPhoneSettingsReload, i18n.T("app.reload"), C.MD_STYLE_DEFAULT, 4, 566, 392, 104)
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
		uiSetText(idMessage, i18n.T("options.startup_read_linux"))
	}
	u.setStartupChecked(startup)
	u.tick()
	return nil
}

func (u *desktopWindow) setStartupChecked(yes bool) {
	uiCheck(idStartup, yes)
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
		return s, errors.New(i18n.T("errors.invalid_port"))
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
	uiSetText(idMessage, s.savedMessage())
	return nil
}

func wakeAfterWork() { C.md_app_dispatch_wake() }

func (u *desktopWindow) inventory(r uiResult) {
	u.audioInventory(r, i18n.T("audio.default_linux"), uiComboItems)
	labels, selection := u.networkChoices(r.shown, r.networks)
	uiComboItems(idNetwork, labels, selection)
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
		u.modalRunner("error", i18n.T("app.title"), err.Error())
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
		ok, _ := u.modalRunner("confirm", i18n.T("app.title"), text)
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
		_, chosen := u.modalRunner("file", i18n.T("dialog.import_title"), "")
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
	cs := C.CString(i18n.Tf("tray.header_format", "status", status))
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
	if u.closing {
		u.cancelStart()
	}
	if u.closing && u.modal {
		u.dismissModal()
	}
	if u.requestShow.Swap(false) && !u.closing {
		u.show()
	}
	select {
	case r := <-u.jobs:
		u.busy, u.checkingInventory = false, false
		if r.forgotRemote {
			uiCheck(idRemote, false)
			r.err = u.disableRemote()
		}
		if r.start {
			r.err = u.finishStart(r)
		} else if r.refresh {
			u.inventory(r)
			uiSetText(idRemoteStatus, r.remote)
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
	if u.readyToQuit(state) && !u.modal {
		u.destroyed = true
		<-u.controller.Stop()
		if u.releaseLock != nil {
			u.releaseLock()
		}
		C.md_app_stop_loop()
		return
	}

	u.showStartCheck(&state)
	stopped, ready := state.Phase == "stopped", state.Phase == "ready"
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

	expiry := i18n.T("phones.pairing_closed")
	if state.Link != "" {
		secs := max(0, int(time.Until(state.Expires).Seconds()))
		expiry = i18n.Plural("phones.expires_in", secs, "seconds", strconv.Itoa(secs))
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
	u.updateBannerOffer = snap.offer()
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
			u.showErr(errors.New(i18n.T("store.open_error")))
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
		u.showErr(u.checkStart(startNow))
	case idStop:
		u.cancelStart()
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
			u.work(u.forgetRemote)
		}
	case idSaveLogs:
		// A read-only limit must not block Save or Start. Keep a valid edit.
		if !uiChecked(idSaveLogs) {
			if _, err := parseLogRetention(uiTextAt(idLogRetention)); err != nil {
				uiSetText(idLogRetention, strconv.Itoa(u.settings.LogRetention))
			}
		}
	case idStartup:
		u.showErr(u.changeStartup(uiChecked(idStartup)))
	case idPair:
		u.showErr(u.pairPhone(state))
	case idApprove, idReject:
		if !u.pairing.canDecide(state) {
			break // Refresh the displayed request before accepting a new click.
		}
		pending := state.Pending
		action := "reject"
		if id == idApprove {
			if !u.askConfirm(i18n.Tf("phones.approve_confirm", "nl", "\n", "id", pending.ID, "name", pending.Name, "key", pending.Key)) {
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
				return errors.New(i18n.T("errors.copy_failed"))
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
				u.showErr(errors.New(i18n.T("errors.open_logs_linux")))
			}
		}
	case idFirewall:
		if !u.modal && !u.closing && !u.destroyed {
			port := u.settings.Port
			if p, err := strconv.Atoi(strings.TrimSpace(uiTextAt(idPort))); err == nil && p >= 1 && p <= 65535 {
				port = p
			}
			u.showInfo(
				i18n.T("connection.firewall_linux_title"),
				i18n.Tf("connection.firewall_linux_body", "port", strconv.Itoa(port)),
			)
		}
	case idCableHelp:
		u.showInfo(
			i18n.T("audio.help_title_unix"),
			i18n.Tf("audio.help_body_linux", "refresh", refreshCableText()),
		)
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
			u.showErr(errors.New(i18n.T("errors.open_release_linux")))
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

func selectedRowVisibleForTest(id int) bool {
	return C.md_ui_selected_row_visible_for_test(C.int(id)) != 0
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
