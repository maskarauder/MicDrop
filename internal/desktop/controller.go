package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/maskarauder/MicDrop/internal/i18n"
	"github.com/maskarauder/MicDrop/internal/phonecontrol"
	"github.com/maskarauder/MicDrop/internal/updater"
)

// A button updates one control even though Audio also carries the full
// target for pending labels. Commands with no restriction set both.
type AudioControl uint8

const (
	BothControls AudioControl = iota
	MuteOnly
	DeafenOnly
)

type Command struct {
	Action, Value string
	Session       uint64
	RequestID     uint64
	WindowID      uint64 // Local invitation generation. Never enqueue the private link.
	Settings      *phonecontrol.Edit
	Audio         *DeviceAudioState
	AudioOnly     AudioControl
}
type Phone struct{ Name, Key string }
type Pending struct {
	ID, Name, Key string
	deciding      bool // An Approve or Reject was queued for this request.
}
type Event struct {
	Kind              string
	Message           string
	ReplaceOnStop     bool
	Session           uint64
	RequestID         uint64
	SettingsCommandID string
	PhoneKey          string
	Resuming          bool
	ResumeReason      string // Host-validated label; meaningful only with Resuming.
	CaptureFailed     bool   // Reported by the final native status on session_end.
	State             string
	Link              string
	Expires           time.Time
	WindowID          uint64
	Pending           Pending
	Phones            []Phone
	Connection        *DeviceConnection
	Audio             *DeviceAudioState
}
type Backend struct {
	Run           func(context.Context, Settings, <-chan Command, func(Event)) error
	Networks      func() ([]Network, error)
	Devices       func() ([]AudioDevice, error)
	RemoteStatus  func() (string, error)
	ImportRemote  func(string) error
	ForgetRemote  func() error
	CheckUpdate   func(context.Context, bool) (*updater.Release, error)
	InstallUpdate func(context.Context, updater.Release, func() bool, func(string)) error // The func() bool is StartInstall's resumeHost.
	CanInstall    bool
}
type Notice struct {
	Title, Message string
	Warning        bool
}
type queuedNotice struct {
	Notice
	session    uint64 // Only connection and recovery notices require a live session.
	isApproval bool
}
type Snapshot struct {
	Phase        string
	Status       string
	Message      string
	Failed       bool
	Session      uint64
	PhoneKey     string
	SessionState string
	Link         string
	Expires      time.Time
	Pending      Pending
	Phones       []Phone
	PhonesLoaded bool
	Connections  []DeviceConnection
	Revision     uint64

	unlistedSession         bool
	removing                string // Wait for the host's saved phone list, not just the QR closing.
	replaceOnStop           bool
	showingInvitationPrompt bool
	showingLogRetention     bool
	logIncomplete           bool
	logPruneFailed          bool
	// The window may miss a confirmation between two clicks. Keep the
	// controller's last confirmed preferences for rows still in flight.
	confirmedAudio map[string]DeviceAudioState
}

// Each desktop view retains its last footer when Message is empty. Mark
// running-host guidance for replacement on Stop so action errors can stay.
func (s *Snapshot) hostGuidance(message string) {
	s.Message = message
	s.replaceOnStop = true
	s.showingInvitationPrompt = false
	s.showingLogRetention = false
}

// LogRetentionWarning is advisory. Cleanup runs in the background during
// startup and when sessions open or end.
const LogRetentionWarning = "Some old connection logs could not be removed; audio can continue."

func logRetentionWarningText() string { return i18n.T("footer.log_retention_warning") }

func (s Snapshot) hasActionError() bool {
	return s.Message != "" && !s.replaceOnStop
}

// HasActiveSession reports whether any phone currently has an active or
// initializing media session, including cleanup after removing a phone.
func (s Snapshot) HasActiveSession() bool {
	if s.Session != 0 || s.unlistedSession {
		return true
	}
	for _, conn := range s.Connections {
		if conn.Session != 0 {
			return true
		}
	}
	return false
}

type sessionState struct {
	key            string
	state          string
	connected      bool
	interrupted    bool
	resuming       bool
	settingsQueued bool
}

type pendingDeviceAudio struct {
	desired          DeviceAudioState
	muteID, deafenID uint64
	visibleFrom      uint64 // First request in the current session, zero after disconnect.
}

// Controller serializes host ownership. Stop cancels immediately, but a new
// Start cannot run until the old host has closed media, listeners and its lock.
// Host callbacks never call Win32 or wait for the UI thread.
type Controller struct {
	mu                 sync.Mutex
	backend            Backend
	state              Snapshot
	generation         uint64
	windowID           uint64
	cancel             context.CancelFunc
	done               chan struct{}
	commands           chan Command
	notices            []queuedNotice
	sessions           map[uint64]*sessionState
	unlisted           map[uint64]string // Session to pending phone key, or "" for cleanup only.
	paused             map[string]bool
	connections        map[string]DeviceConnection
	deviceAudio        map[string]DeviceAudioState
	savedDeviceAudio   map[string]DeviceAudioState
	deviceAudioPending map[string]pendingDeviceAudio
	deviceAudioSeq     uint64
	deviceAudioLatest  map[string]uint64
}

func NewController(backend Backend) *Controller {
	return &Controller{
		backend:            backend,
		state:              Snapshot{Phase: "stopped", Status: i18n.T("status.stopped")},
		sessions:           make(map[uint64]*sessionState),
		unlisted:           make(map[uint64]string),
		paused:             make(map[string]bool),
		connections:        make(map[string]DeviceConnection),
		deviceAudio:        make(map[string]DeviceAudioState),
		savedDeviceAudio:   make(map[string]DeviceAudioState),
		deviceAudioPending: make(map[string]pendingDeviceAudio),
		deviceAudioLatest:  make(map[string]uint64),
	}
}

const (
	invitationPrompt = "In MicDrop, scan the QR code on the Phones tab, then tap Connect."
	approvalTitle    = "Pairing approval requested"
)

func invitationPromptText() string { return i18n.T("phones.invitation_prompt") }
func approvalTitleText() string    { return i18n.T("controller.notice_approval_title") }

func (s Snapshot) logWarning() string {
	if s.logIncomplete {
		return i18n.T("footer.log_incomplete")
	}
	if s.logPruneFailed && !s.showingLogRetention {
		return i18n.T("footer.log_prune_short")
	}
	return ""
}

func (c *Controller) closeInvitationLocked() {
	c.windowID = 0
	c.state.Link = ""
	c.state.Expires = time.Time{}
	c.state.Pending = Pending{}
	c.clearApprovalNoticeLocked()
}

func (c *Controller) clearApprovalNoticeLocked() {
	c.notices = slices.DeleteFunc(c.notices, func(n queuedNotice) bool { return n.isApproval })
}

// Expiry has no backend event. Retire the invitation once so all desktop
// views see a revision change, even if the host is otherwise idle.
func (c *Controller) expireInvitationLocked() {
	if c.state.Expires.IsZero() || time.Now().Before(c.state.Expires) {
		return
	}
	c.closeInvitationLocked()
	if c.state.showingInvitationPrompt && c.state.removing == "" {
		c.state.hostGuidance(i18n.T("phones.pairing_expired"))
	}
	c.state.Revision++
}

func (c *Controller) Snapshot() Snapshot {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.snapshotLocked()
}

// The command loop is gone, but peer cleanup can still publish session
// endings and confirmations. Unlike an intentional Stop, report the error.
const listenerCleanup = "listener_cleanup"

func (c *Controller) snapshotLocked() Snapshot {
	c.expireInvitationLocked()
	s := c.state
	// Revoking any phone also closes enrollment. Hide the outgoing code
	// and request while saving, without predicting the new approval list.
	if s.removing != "" {
		s.Link, s.Expires, s.Pending = "", time.Time{}, Pending{}
		if s.showingInvitationPrompt {
			s.Message = removalWaitText()
			s.showingInvitationPrompt = false
		}
	}
	// Replace only the scan prompt. A different phone may already be
	// streaming, and a newer action error or session update takes priority.
	if s.Phase == "ready" && s.Pending.ID != "" {
		if s.SessionState == "" {
			s.Status = i18n.T("status.check_request_id")
			if s.Pending.deciding {
				s.Status = i18n.T("status.updating_pairing")
			}
		}
		if s.showingInvitationPrompt {
			s.Message = i18n.T("phones.approve_hint")
			if s.Pending.deciding {
				s.Message = decisionWaitText()
			} else if s.needsPairingSlot() {
				s.Message = pairingListFullText()
			}
		}
	}
	s.unlistedSession = len(c.unlisted) != 0
	s.Phones = append([]Phone(nil), s.Phones...)
	s.Connections = c.connectionSnapshot()
	if s.Phase == listenerCleanup {
		// Keep Session for the update guard while retiring the UI targets.
		s.Phase, s.Status, s.SessionState = "stopping", i18n.T("status.stopping"), ""
		s.hostGuidance(i18n.T("controller.ending.listener_stopped"))
		for i := range s.Connections {
			row := &s.Connections[i]
			row.Session, row.State = 0, "disconnected"
			row.clearSettingsCommand()
			// The command loop can drop queued changes. Show only the last
			// saved controls here, leaving in-flight replies tracked in c.
			row.HostAudioPending = false
			row.HostAudioMutePending, row.HostAudioDeafenPending = false, false
			row.HostAudioDesired = DeviceAudioState{}
		}
	}
	if len(c.deviceAudioPending) != 0 {
		s.confirmedAudio = make(map[string]DeviceAudioState, len(c.deviceAudioPending))
		for key := range c.deviceAudioPending {
			s.confirmedAudio[key] = c.savedDeviceAudio[key]
		}
	}
	return s
}
func (c *Controller) Notices() []Notice {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.expireInvitationLocked()
	c.pruneConnectionNotices(0)
	var result []Notice
	for _, n := range c.notices {
		result = append(result, n.Notice)
	}
	c.notices = nil
	return result
}

// Only announce a connection that is still up when the UI polls. Also
// prune before enqueueing so repeated recoveries cannot crowd out warnings.
func (c *Controller) pruneConnectionNotices(replacing uint64) {
	c.notices = slices.DeleteFunc(c.notices, func(n queuedNotice) bool {
		if n.session == 0 {
			return false
		}
		s := c.sessions[n.session]
		return c.state.Phase == listenerCleanup || s == nil || s.state != "connected" || n.session == replacing
	})
}

func (c *Controller) notice(session uint64, title, message string, warning bool) {
	c.pushNotice(session, title, message, warning, false)
}

func (c *Controller) pushNotice(session uint64, title, message string, warning, isApproval bool) {
	c.pruneConnectionNotices(session)
	if len(c.notices) >= 8 {
		c.notices = c.notices[1:]
	}
	c.notices = append(c.notices, queuedNotice{Notice: Notice{title, message, warning}, session: session, isApproval: isApproval})
}
func setAudioMap(m *map[string]DeviceAudioState, key string, audio DeviceAudioState) {
	if key == "" {
		return
	}
	if !audio.Muted && !audio.Deafened {
		delete(*m, key)
		return
	}
	if *m == nil {
		*m = make(map[string]DeviceAudioState)
	}
	(*m)[key] = audio
}
func (c *Controller) applyDeviceAudioToRowLocked(key string) {
	if row, ok := c.connections[key]; ok {
		c.connections[key] = c.applyDeviceAudioFields(key, row)
	}
}
func (c *Controller) setDeviceAudioLocked(key string, audio DeviceAudioState) {
	setAudioMap(&c.deviceAudio, key, audio)
	c.applyDeviceAudioToRowLocked(key)
}
func (c *Controller) setSavedDeviceAudioLocked(key string, audio DeviceAudioState) {
	setAudioMap(&c.savedDeviceAudio, key, audio)
}
func (c *Controller) hasActiveSessionLocked(key string) bool {
	if key == "" {
		return false
	}
	if row, ok := c.connections[key]; ok && row.Session != 0 {
		return true
	}
	for _, sess := range c.sessions {
		if sess.key == key {
			return true
		}
	}
	for _, pendingKey := range c.unlisted {
		if pendingKey == key {
			return true
		}
	}
	return false
}

// SyncDeviceAudio updates the cached per-device server-side mute/deafen state
// without requiring the host to be running.
func (c *Controller) SyncDeviceAudio(key string, audio DeviceAudioState) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.deviceAudioPending, key)
	c.setSavedDeviceAudioLocked(key, audio)
	c.setDeviceAudioLocked(key, audio)
	c.state.Revision++
}

func (c *Controller) phoneName(key string) string {
	if key == "" {
		return ""
	}
	defaultName := i18n.T("phones.paired_phone")
	isDefault := func(name string) bool {
		return name == "" || name == "Paired phone" || name == defaultName
	}
	for _, phone := range c.state.Phones {
		if phone.Key == key && !isDefault(phone.Name) {
			return phone.Name
		}
	}
	if row, ok := c.connections[key]; ok && !isDefault(row.Name) {
		return row.Name
	}
	return ""
}

func (c *Controller) refreshAggregate(focusSession uint64, focusKey, endState string) {
	if len(c.sessions) > 0 {
		connected, reconnecting := 0, 0
		for _, sess := range c.sessions {
			switch sess.state {
			case "connected":
				connected++
			case "reconnecting":
				reconnecting++
			}
		}
		switch {
		case connected == 1:
			c.state.SessionState = "connected"
			c.state.Status = i18n.T("status.phone_connected")
		case connected > 1:
			c.state.SessionState = "connected"
			c.state.Status = i18n.Plural("status.phones_connected", connected, "count", strconv.Itoa(connected))
		case reconnecting > 0:
			c.state.SessionState = "reconnecting"
			c.state.Status = i18n.T("status.restoring")
		default:
			c.state.SessionState = "connecting"
			c.state.Status = i18n.T("status.connecting")
		}
		if focusSession != 0 {
			if sess, ok := c.sessions[focusSession]; ok && (connected == 0 || sess.state == "connected") {
				c.state.Session = focusSession
				c.state.PhoneKey = sess.key
				return
			}
		}
		var bestID uint64
		var bestKey string
		for id, sess := range c.sessions {
			if sess.state == c.state.SessionState && id >= bestID {
				bestID, bestKey = id, sess.key
			}
		}
		if bestID == 0 {
			for id, sess := range c.sessions {
				if id >= bestID {
					bestID, bestKey = id, sess.key
				}
			}
		}
		c.state.Session = bestID
		c.state.PhoneKey = bestKey
		return
	}
	c.state.Session = 0
	if endState == "paused" {
		c.state.SessionState = "paused"
		c.state.Status = i18n.T("status.paused")
		c.state.PhoneKey = focusKey
		return
	}
	if endState == "interrupted" {
		c.state.SessionState = "interrupted"
		c.state.Status = i18n.T("status.interrupted")
		c.state.PhoneKey = focusKey
		return
	}
	for _, row := range c.connectionSnapshot() {
		if row.State == "paused" {
			c.state.SessionState = "paused"
			c.state.Status = i18n.T("status.paused")
			c.state.PhoneKey = row.Key
			return
		}
		if row.State == "interrupted" {
			c.state.SessionState = "interrupted"
			c.state.Status = i18n.T("status.interrupted")
			c.state.PhoneKey = row.Key
			return
		}
	}
	c.state.SessionState = ""
	c.state.Status = i18n.T("status.ready")
	c.state.PhoneKey = ""
}

func (c *Controller) Start(settings Settings) error {
	if err := settings.Validate(); err != nil {
		return err
	}
	settings = settings.Clone()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state.Phase != "stopped" {
		return errors.New(i18n.T("errors.wait_stop"))
	}
	ctx, cancel := context.WithCancel(context.Background())
	c.cancel = cancel
	c.done = make(chan struct{})
	c.commands = make(chan Command, 16)
	c.generation++
	generation := c.generation
	c.state = Snapshot{Phase: "starting", Status: i18n.T("status.starting"), Revision: c.state.Revision + 1}
	c.notices = nil
	c.sessions = make(map[uint64]*sessionState)
	c.unlisted = make(map[uint64]string)
	c.paused = make(map[string]bool)
	c.connections = make(map[string]DeviceConnection)
	c.deviceAudio = make(map[string]DeviceAudioState, len(settings.DeviceAudio))
	c.savedDeviceAudio = make(map[string]DeviceAudioState, len(settings.DeviceAudio))
	c.deviceAudioPending = make(map[string]pendingDeviceAudio)
	c.deviceAudioLatest = make(map[string]uint64)
	for key, audio := range settings.DeviceAudio {
		if audio.Muted || audio.Deafened {
			c.deviceAudio[key] = audio
			c.savedDeviceAudio[key] = audio
		}
	}
	done, commands := c.done, c.commands
	go func() {
		err := c.backend.Run(ctx, settings, commands, func(event Event) { c.publish(generation, event) })
		c.mu.Lock()
		stopping := c.state.Phase == "stopping"
		c.state.Phase = "stopped"
		c.state.Status = i18n.T("status.stopped")
		c.closeInvitationLocked()
		c.state.removing = ""
		c.state.Session = 0
		c.state.PhoneKey = ""
		c.state.SessionState = ""
		// Unlisted sessions also block updates until backend cleanup ends.
		clear(c.unlisted)
		c.disconnectAll()
		c.state.Revision++
		if c.state.Failed {
			msg := pairingSaveFailureText()
			c.state.Message = msg
			c.state.showingInvitationPrompt, c.state.showingLogRetention = false, false
			c.notice(0, i18n.T("controller.notice_stopped_title"), msg, true)
		} else if err != nil && !stopping {
			c.state.Message = err.Error()
			c.state.showingInvitationPrompt, c.state.showingLogRetention = false, false
			c.state.Failed = true
			c.notice(0, i18n.T("controller.notice_start_failed_title"), i18n.T("controller.notice_start_failed_body"), true)
		} else if c.state.replaceOnStop {
			c.state.Message = i18n.T("controller.msg_stopped_guide")
			c.state.showingInvitationPrompt, c.state.showingLogRetention = false, false
		}
		c.cancel = nil
		close(done)
		c.mu.Unlock()
		cancel()
	}()
	return nil
}
func (c *Controller) Stop() <-chan struct{} {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.stopLocked()
}

type localizedError string

func (k localizedError) Error() string { return i18n.T(string(k)) }

var errActivePhone error = localizedError("update.active_phone")

// A saved phone can reconnect while the window confirms an update. Check
// and stop under the same lock that publishes new sessions. Report whether
// this install actually interrupted a running host.
func (c *Controller) stopForUpdate() (bool, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.snapshotLocked().HasActiveSession() {
		return false, errActivePhone
	}
	if c.state.Phase != "ready" && c.state.Phase != "starting" {
		return false, nil
	}
	c.stopLocked()
	return true, nil
}

func (c *Controller) stopLocked() <-chan struct{} {
	if c.state.Phase == "stopping" {
		return c.done
	}
	if c.cancel != nil {
		c.state.Phase = "stopping"
		c.state.Status = i18n.T("status.stopping")
		// Clear the header and tray indicators with the rows. Keep Session
		// for the update guard until the backend finishes cleaning up.
		c.state.SessionState = ""
		if c.state.replaceOnStop {
			c.state.Message = i18n.T("controller.msg_stopping_guide")
			c.state.showingInvitationPrompt, c.state.showingLogRetention = false, false
		}
		c.closeInvitationLocked()
		c.state.removing = ""
		c.disconnectAll()
		c.state.Revision++
		c.notices = nil
		c.cancel()
		return c.done
	}
	done := make(chan struct{})
	close(done)
	return done
}
func (c *Controller) Command(command Command) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if command.Action == "pair" {
		c.expireInvitationLocked()
	}
	return c.commandLocked(command)
}

func (c *Controller) commandLocked(command Command) error {
	if c.state.Phase != "ready" {
		return errors.New(i18n.T("errors.start_before_manage"))
	}
	switch command.Action {
	case "pair", "approve", "reject", "revoke":
		if c.state.removing != "" {
			return errors.New(removalWaitText())
		}
		if c.state.Pending.deciding {
			return errors.New(decisionWaitText())
		}
	}
	var settingsSession *sessionState
	switch command.Action {
	case "pair":
		command.WindowID, command.Value = c.windowID, c.state.Pending.ID
	case "phone_settings":
		row, ok := c.connections[command.Value]
		now := time.Now()
		if !ok || row.Session == 0 || row.State != "connected" || !freshPhoneTime(row.UpdatedAt, now) {
			return errors.New(i18n.T("errors.connect_before_settings"))
		}
		if command.Session != 0 && command.Session != row.Session {
			return errors.New(i18n.T("errors.session_changed"))
		}
		sess, hasSession := c.sessions[row.Session]
		if !hasSession || sess.key != command.Value {
			return errors.New(i18n.T("errors.connect_before_settings"))
		}
		if row.SettingsPending {
			return errors.New(i18n.T("errors.wait_previous_change"))
		}
		if row.needsSettingsReload() || row.queueErrorNeedsReload() {
			return errors.New(i18n.T("errors.reload_before_change"))
		}
		if command.Settings == nil {
			return errors.New(i18n.T("errors.no_settings_changes"))
		}
		if err := phonecontrol.ValidateEdit(row.settingsAt(now), *command.Settings); err != nil {
			return err
		}
		copy := *command.Settings
		copy.Changes = make(map[string]json.RawMessage, len(command.Settings.Changes))
		for key, value := range command.Settings.Changes {
			copy.Changes[key] = append(json.RawMessage(nil), value...)
		}
		command.Settings = &copy
		command.Session = row.Session
		settingsSession = sess
	case "device_audio":
		if command.Value == "" || command.Audio == nil {
			return errors.New(i18n.T("errors.select_phone"))
		}
		if c.removed(command.Value) {
			return errors.New(i18n.T("errors.select_phone"))
		}
		copy := *command.Audio
		command.Audio = &copy
		command.RequestID = c.deviceAudioSeq + 1
	case "approve", "reject":
		if command.Value == "" || c.state.Pending.ID != command.Value || !time.Now().Before(c.state.Expires) {
			return errors.New(i18n.T("errors.request_expired"))
		}
		if command.Action == "approve" && c.state.needsPairingSlot() {
			return errors.New(pairingListFullText())
		}
	case "revoke":
		found := false
		for _, p := range c.state.Phones {
			if p.Key == command.Value {
				found = true
			}
		}
		if !found {
			return errors.New(i18n.T("errors.select_phone"))
		}
	default:
		return errors.New(i18n.T("errors.unknown_command"))
	}
	select {
	case c.commands <- command:
		if command.Action == "revoke" {
			c.state.removing = command.Value
			c.clearApprovalNoticeLocked()
			c.state.Revision++
		} else if command.Action == "approve" || command.Action == "reject" {
			c.state.Pending.deciding = true
			c.clearApprovalNoticeLocked()
			c.state.Revision++
		} else if command.Action == "phone_settings" {
			settingsSession.settingsQueued = true
			row := c.connections[command.Value]
			row.clearSettingsCommand()
			row.SettingsPending = true
			row.SettingsMessage = i18n.T("phone_settings.status_waiting")
			c.connections[command.Value] = row
			c.state.Revision++
		} else if command.Action == "device_audio" {
			c.deviceAudioSeq = command.RequestID
			if c.deviceAudioLatest == nil {
				c.deviceAudioLatest = make(map[string]uint64)
			}
			c.deviceAudioLatest[command.Value] = command.RequestID
			if c.deviceAudioPending == nil {
				c.deviceAudioPending = make(map[string]pendingDeviceAudio)
			}
			// Even an offline click can reach a live session if the phone
			// reconnects before dispatch. Retain its button ID so an error
			// can restore the applied value while the other button waits.
			active := c.hasActiveSessionLocked(command.Value)
			applied := c.deviceAudio[command.Value]
			pending := c.deviceAudioPending[command.Value]
			if active && pending.visibleFrom == 0 {
				pending.visibleFrom = command.RequestID
			}
			pending.desired = *command.Audio
			if command.AudioOnly != DeafenOnly && (pending.muteID != 0 || pending.desired.Muted != applied.Muted) {
				pending.muteID = command.RequestID
			}
			if command.AudioOnly != MuteOnly && (pending.deafenID != 0 || pending.desired.Deafened != applied.Deafened) {
				pending.deafenID = command.RequestID
			}
			c.deviceAudioPending[command.Value] = pending
			if active {
				c.applyDeviceAudioToRowLocked(command.Value)
			} else {
				// Offline preferences still display and save immediately.
				c.setSavedDeviceAudioLocked(command.Value, *command.Audio)
				c.setDeviceAudioLocked(command.Value, *command.Audio)
			}
			c.state.Revision++
		}
		return nil
	default:
		if command.Action == "phone_settings" {
			c.recordUnsentSettings(command.Value, i18n.T("errors.desktop_busy"))
			c.state.Revision++
			return errors.New(i18n.T("errors.reload_unsent"))
		}
		return errors.New(i18n.T("errors.operation_pending"))
	}
}

const pairingSaveFailure = "Could not verify saved phone approvals. Check pairing storage before restarting."

func pairingSaveFailureText() string { return i18n.T("phones.save_failure") }

func (c *Controller) publish(generation uint64, e Event) {
	c.mu.Lock()
	defer c.mu.Unlock()
	// A log can fail to flush during Stop. Keep the warning separate from
	// session guidance and pairing errors until the next host run.
	if e.Kind == "log_incomplete" {
		if generation == c.generation && c.cancel != nil && !c.state.logIncomplete {
			c.state.logIncomplete = true
			c.state.Revision++
		}
		return
	}
	// The manager can no longer authorize any phone. Retire the QR and
	// stop every session. Preserve the warning even if Stop raced the save.
	if e.Kind == "pairing_failed" && generation == c.generation && c.cancel != nil {
		c.stopLocked()
		c.state.Failed = true
		c.state.Message = pairingSaveFailureText()
		c.state.showingInvitationPrompt, c.state.showingLogRetention = false, false
		c.state.Revision++
		return
	}
	if generation != c.generation || c.state.Phase == "stopping" || c.state.Phase == "stopped" {
		return
	}
	if e.Kind == "pairing_error" {
		// The request can expire while waiting in the command queue.
		// Keep the new-code instructions or a newer request's feedback.
		c.expireInvitationLocked()
		if !c.state.Pending.deciding || c.state.Pending.ID != e.Pending.ID {
			return
		}
	}
	if e.Kind == "pending" {
		c.expireInvitationLocked()
		if c.state.Link == "" || e.Pending.ID == "" || c.state.Pending.ID == e.Pending.ID {
			return
		}
	}
	c.state.Revision++
	switch e.Kind {
	case "listener_stopped":
		c.state.Phase = listenerCleanup
		c.closeInvitationLocked()
		c.state.removing = ""
	case "lan_listener_stopped":
		// The remote host and any connected phones are still running.
		// Keep an outstanding action error or a current scan/approval prompt.
		if c.state.Phase == "ready" && !c.state.hasActionError() && !c.state.showingInvitationPrompt {
			c.state.Message = i18n.T("connection.lan_listener_unavailable_remote")
			c.state.replaceOnStop, c.state.showingLogRetention = false, false
		}
	case "ready":
		starting := c.state.Phase == "starting"
		c.state.Phase = "ready"
		// Saved phones can reach the listener while discovery is starting.
		// Keep their status and any setup failure ahead of a routine address.
		if !starting || c.state.SessionState == "" {
			c.state.Status = i18n.T("status.ready")
		}
		address := e.ReplaceOnStop || strings.HasPrefix(e.Message, "LAN control: ")
		if !starting || !c.state.hasActionError() || (e.Message != "" && !address) {
			// A failed LAN listener still takes precedence.
			c.state.Message, c.state.replaceOnStop = e.Message, address
			c.state.showingInvitationPrompt, c.state.showingLogRetention = false, false
		}
	case "phones":
		c.state.Phones = append([]Phone(nil), e.Phones...)
		c.state.PhonesLoaded = true
		c.syncPhones()
		if c.removed(c.state.removing) {
			c.state.removing = ""
		}
	case "device_audio":
		if e.PhoneKey == "" || c.removed(e.PhoneKey) {
			return
		}
		if e.RequestID != 0 && e.RequestID < c.deviceAudioLatest[e.PhoneKey] {
			c.confirmEarlierButton(e)
			return
		}
		if e.RequestID == 0 {
			if _, pending := c.deviceAudioPending[e.PhoneKey]; pending {
				return
			}
		}
		delete(c.deviceAudioPending, e.PhoneKey)
		if e.Audio != nil {
			c.setSavedDeviceAudioLocked(e.PhoneKey, *e.Audio)
			c.setDeviceAudioLocked(e.PhoneKey, *e.Audio)
		} else {
			c.applyDeviceAudioToRowLocked(e.PhoneKey)
		}
		if e.Message != "" {
			c.state.Message, c.state.replaceOnStop = e.Message, false
			c.state.showingInvitationPrompt, c.state.showingLogRetention = false, false
		}
	case "phone_state":
		sess, ok := c.sessions[e.Session]
		if !ok || e.Connection == nil || (sess.key != "" && e.Connection.Key != sess.key) || c.removed(sess.key) {
			return
		}
		row := copyConnection(*e.Connection)
		previous := c.connection(row.Key)
		// The watchdog and per-phone command worker publish independently.
		// A report captured before Queue succeeded cannot settle this edit.
		if previous.SettingsCommandID != "" && row.SettingsCommandID != previous.SettingsCommandID {
			return
		}
		row.Name, row.State, row.Session = previous.Name, previous.State, e.Session
		row.settingsReloaded = previous.settingsReloaded
		// Off and back on can restore the same revision between UI updates.
		// Remember an observed opt-out even while media is reconnecting.
		row.settingsOptOut = previous.settingsOptOut
		if row.Settings != nil && !row.Settings.Enabled && (previous.Settings == nil || previous.Settings.Enabled) {
			row.settingsOptOut++
		}
		// Keep controller's applied and pending deviceAudio authoritative so
		// an in-flight watchdog snapshot cannot flicker or clear pending state.
		row = c.applyDeviceAudioFields(row.Key, row)
		if sess.settingsQueued || previous.settingsQueueFailed {
			// A local queue error has no host command ID. Keep it visible even
			// when a report arrives before the editor next renders.
			row.SettingsCommandID, row.SettingsAckID = "", ""
			row.SettingsPending, row.SettingsMessage = previous.SettingsPending, previous.SettingsMessage
			row.settingsQueueFailed = previous.settingsQueueFailed
		}
		c.connections[row.Key] = row
	case "phone_settings_queued":
		if sess, ok := c.sessions[e.Session]; ok && sess.key == e.PhoneKey && sess.settingsQueued {
			sess.settingsQueued = false
			row := c.connection(e.PhoneKey)
			row.SettingsCommandID = e.SettingsCommandID
			c.connections[e.PhoneKey] = row
		}
	case "phone_settings_error":
		sess, ok := c.sessions[e.Session]
		if !ok || sess.key != e.PhoneKey {
			return
		}
		sess.settingsQueued = false
		if c.removed(e.PhoneKey) {
			return
		}
		c.recordUnsentSettings(e.PhoneKey, e.Message)
	case "invitation":
		c.closeInvitationLocked()
		c.windowID = e.WindowID
		c.state.Link = e.Link
		c.state.Expires = e.Expires
		c.state.hostGuidance(invitationPromptText())
		c.state.showingInvitationPrompt = true
	case "pending":
		c.state.Pending = e.Pending
		if c.state.removing != "" {
			break
		}
		if c.state.needsPairingSlot() {
			c.pushNotice(0, approvalTitleText(), i18n.T("controller.notice_approval_full"), false, true)
		} else {
			c.pushNotice(0, approvalTitleText(), i18n.T("controller.notice_approval_body"), false, true)
		}
	case "pairing_closed":
		c.closeInvitationLocked()
		c.state.hostGuidance(e.Message)
	case "pairing_error":
		c.state.Pending.deciding = false
		c.state.Message, c.state.replaceOnStop = e.Message, false
		c.state.showingInvitationPrompt, c.state.showingLogRetention = false, false
	case "message":
		if e.Message == LogRetentionWarning || e.Message == logRetentionWarningText() {
			// Show the full advisory only in an empty footer. Keep the
			// shorter warning beside Open logs once other guidance appears.
			c.state.logPruneFailed = true
			if c.state.Message == "" {
				c.state.hostGuidance(logRetentionWarningText())
				c.state.showingLogRetention = true
			}
			return
		}
		c.state.Message, c.state.replaceOnStop = e.Message, false
		c.state.showingInvitationPrompt, c.state.showingLogRetention = false, false
	case "session_begin":
		if e.Session == 0 {
			return
		}
		// A reserved offer may only reach the factory after the phone list
		// changed. Track setup for the updater without creating a control row.
		if c.state.PhonesLoaded && c.removed(e.PhoneKey) {
			c.unlisted[e.Session] = e.PhoneKey
			return
		}
		for id, old := range c.sessions {
			if old.key == e.PhoneKey {
				delete(c.sessions, id)
			}
		}
		// Pausing closes the media transport. Only an explicit resume from the
		// same authenticated phone continues that interaction without a toast.
		// A fresh Connect after Stop is still a new connection, even if Stop
		// occurred while paused and there was no live transport to notify us.
		resuming := e.Resuming && e.PhoneKey != "" && c.paused[e.PhoneKey]
		if e.PhoneKey != "" {
			delete(c.paused, e.PhoneKey)
		}
		c.sessions[e.Session] = &sessionState{key: e.PhoneKey, state: "connecting", resuming: resuming}
		if e.PhoneKey != "" {
			row := c.connection(e.PhoneKey)
			row.Session = e.Session
			row.State = "connecting"
			row.settingsOptOut = 0
			row.clearSettingsCommand()
			// The last session's report does not describe this one: settings
			// and statistics wait for the phone's first report on it, and
			// nothing can be edited before that. SettingsSupported stays, so
			// that the editor waits for that report rather than asking for a
			// phone update.
			row.Mode, row.UpdatedAt, row.MetricsAt = "", time.Time{}, time.Time{}
			row.Metrics, row.Settings, row.SettingsExpiresAt = ConnectionMetrics{}, nil, time.Time{}
			c.connections[e.PhoneKey] = row
		}
		c.state.hostGuidance(i18n.T("controller.msg_connecting"))
		if resuming {
			// The reason only words the resume; "manual" also covers accessory
			// and OS Play, so no text claims that a person pressed Play.
			switch e.ResumeReason {
			case "focus_regain":
				c.state.Message = i18n.T("controller.msg_resume_focus")
			case "automatic":
				c.state.Message = i18n.T("controller.msg_resume_auto")
			default:
				c.state.Message = i18n.T("controller.msg_resume_default")
			}
		}
		c.refreshAggregate(e.Session, e.PhoneKey, "")
	case "session_status":
		sess, ok := c.sessions[e.Session]
		if !ok {
			return
		}
		switch e.State {
		case "connected":
			sess.state = "connected"
			c.connectionState(sess.key, "connected")
			// Refresh lifecycle guidance only on a transition. Routine status
			// polls must not erase a later settings/pairing action error.
			if !sess.connected {
				c.state.hostGuidance(i18n.T("controller.msg_connected"))
			} else if sess.interrupted {
				c.state.hostGuidance(i18n.T("controller.msg_restored"))
			}
			if !sess.connected && !sess.resuming {
				body := i18n.T("controller.notice_connected_generic")
				if name := c.phoneName(sess.key); name != "" {
					body = i18n.Tf("controller.notice_connected_named", "name", name)
				}
				c.notice(e.Session, i18n.T("controller.notice_connected_title"), body, false)
			} else if sess.connected && sess.interrupted {
				body := i18n.T("controller.notice_restored_generic")
				if name := c.phoneName(sess.key); name != "" {
					body = i18n.Tf("controller.notice_restored_named", "name", name)
				}
				c.notice(e.Session, i18n.T("controller.notice_restored_title"), body, false)
			}
			sess.resuming = false
			sess.connected = true
			sess.interrupted = false
		case "disconnected", "failed", "checking", "new", "connecting":
			// A poll can miss the disconnect. Treat new and connecting
			// like checking, with a quiet first setup and a visible recovery.
			state := "connecting"
			if sess.connected || e.State == "disconnected" || e.State == "failed" {
				state = "reconnecting"
			}
			sess.state = state
			c.connectionState(sess.key, state)
			if sess.connected {
				if !sess.interrupted {
					c.state.hostGuidance(i18n.T("controller.msg_interrupted"))
				}
				sess.interrupted = true
			}
		}
		c.refreshAggregate(e.Session, sess.key, "")
	case "session_end":
		delete(c.unlisted, e.Session)
		sess, ok := c.sessions[e.Session]
		if !ok {
			return
		}
		delete(c.sessions, e.Session)
		ending, known := sessionEnding(e)
		c.state.hostGuidance(ending)
		endState := "disconnected"
		// Another pause can beat the first status poll of an explicit resume.
		// Keep that phone's existing interaction, but never suppress the first
		// connection notice for a phone that only reached initial setup.
		continuing := sess.key != "" && (sess.connected || sess.resuming)
		switch e.Message {
		case "receiver_pause":
			if continuing {
				c.paused[sess.key] = true
			}
			endState = "paused"
			// The phone has two ways back, and their names differ between phones.
			c.state.Message = i18n.T("controller.msg_paused_phone")
		case "receiver_focus_lost", "receiver_focus_lost_transient", "receiver_focus_lost_permanent":
			if continuing {
				c.paused[sess.key] = true
			}
			endState = "interrupted"
			c.state.Message = i18n.T("controller.msg_interrupted_phone")
		case "receiver_stop", "offer_cancelled", "host_stopped", "device_revoked":
			// Intentional lifecycle transitions are not connection failures.
		default:
			c.state.replaceOnStop = false
			// The same sentence as the window, so that the notification says why,
			// and the phone's name, as Phone connected and Connection restored give it.
			body := ending
			if !known {
				body = i18n.T("controller.notice_ended_unknown")
			}
			if name := c.phoneName(sess.key); name != "" {
				body = name + ": " + body
			}
			c.notice(0, i18n.T("controller.notice_ended_title"), body, true)
		}
		if sess.key != "" {
			// Clear the UI targets but retain the request IDs. The worker can
			// confirm one control after teardown while the other is queued.
			if pending, ok := c.deviceAudioPending[sess.key]; ok {
				pending.visibleFrom = 0
				pending.desired = DeviceAudioState{}
				c.deviceAudioPending[sess.key] = pending
			}
			setAudioMap(&c.deviceAudio, sess.key, c.savedDeviceAudio[sess.key])
			row := c.connection(sess.key)
			row.Session = 0
			row.State = endState
			row.clearSettingsCommand()
			c.connections[sess.key] = row
		}
		c.refreshAggregate(0, sess.key, endState)
	}
}

// What the window says about a session that has ended, for each reason the
// host or the phone can give. Each is one line in the message area. Pauses and
// interruptions have their own text above, and a setup that failed on this
// computer is followed by its cause.
var sessionEndings = map[string]string{
	// Someone ended it.
	"receiver_stop":   "Stopped on the phone.",
	"offer_cancelled": "The phone cancelled its connection attempt.",
	"host_stopped":    "The host was stopped.",
	"device_revoked":  "This phone is no longer paired, so its session ended.",
	// The phone could not go on.
	"receiver_output_lost":     "The phone's audio output was disconnected. Choose one there and reconnect.",
	"receiver_service_stopped": "MicDrop stopped running on the phone. Reconnect from the phone.",
	"receiver_failure":         "The phone reported that the connection failed. Reconnect from the phone.",
	// The connection could not be set up, or could not be kept.
	"listener_stopped":              "This computer stopped accepting connections. Choose Start host when available.",
	"invitation_expired":            "The invitation expired before the phone connected.",
	"pairing_timeout":               "The phone did not finish connecting in time. Try again from the phone.",
	"session_initialization_failed": "The session could not start on this computer.",
	"session_creation_failed":       "This computer could not create the session. Try again from the phone.",
	"microphone_return_unavailable": "The phone asked to send its microphone, which this host cannot receive.",
	"offer_failed":                  "This computer could not prepare the connection. Try again from the phone.",
	"answer_rejected":               "The phone's reply could not be used. Try again from the phone.",
	"ice_exchange_failed":           "The phone and this computer could not exchange network routes. Try again.",
	"receiver_timeout":              "The phone stopped responding. Check its network, then reconnect from the phone.",
	"audio_session_lost":            "The audio session with the phone was lost. Reconnect from the phone.",
	"microphone_bridge_failed":      "The phone microphone destination stopped working. Check it in Audio.",
	"statistics_unavailable":        "This computer could not read the connection's state. Reconnect from the phone.",
}

const captureFailureMessage = "Audio capture failed. Check this computer's output and reconnect from the phone."

// Capture and transport failures share a reason. Only a confirmed capture
// failure calls for checking this computer's output.
func sessionEnding(e Event) (string, bool) {
	if e.Message == "audio_session_lost" && e.CaptureFailed {
		return i18n.T("controller.ending.capture_failed"), true
	}
	if _, ok := sessionEndings[e.Message]; ok {
		return i18n.T("controller.ending." + e.Message), true
	}
	return i18n.Tf("controller.ending.unknown", "reason", e.Message), false
}
