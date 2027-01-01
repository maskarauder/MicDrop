package desktop

import (
	"sort"
	"time"

	"github.com/maskarauder/MicDrop/internal/i18n"
	"github.com/maskarauder/MicDrop/internal/phonecontrol"
)

// ConnectionMetrics are transport/buffer observations, not end-to-end latency.
type ConnectionMetrics struct {
	RTTMS, JitterMS, PlaybackBufferMS, OutputQueueMS *float64
}

type DeviceConnection struct {
	Key, Name, State, Mode string
	Session                uint64
	HostMuted              bool
	HostDeafened           bool
	HostAudioPending       bool
	HostAudioDesired       DeviceAudioState
	HostAudioMutePending   bool
	HostAudioDeafenPending bool
	UpdatedAt              time.Time
	MetricsAt              time.Time
	Metrics                ConnectionMetrics
	Settings               *phonecontrol.Snapshot
	SettingsExpiresAt      time.Time // Host deadline for fields cached across heartbeats.
	SettingsSupported      bool
	SettingsCommandID      string
	SettingsAckID          string // A timely reply can outlive the fields it accompanied.
	SettingsPending        bool
	SettingsMessage        string
	settingsQueueFailed    bool
	settingsReloaded       bool
	settingsOptOut         uint64 // Local to this session, independent of settings revisions.
}

func copyNumber(value *float64) *float64 {
	if value == nil {
		return nil
	}
	copy := *value
	return &copy
}

func copyConnection(value DeviceConnection) DeviceConnection {
	value.Metrics = ConnectionMetrics{
		RTTMS: copyNumber(value.Metrics.RTTMS), JitterMS: copyNumber(value.Metrics.JitterMS),
		PlaybackBufferMS: copyNumber(value.Metrics.PlaybackBufferMS), OutputQueueMS: copyNumber(value.Metrics.OutputQueueMS),
	}
	value.Settings = phonecontrol.CloneSnapshot(value.Settings)
	return value
}

func (c *Controller) applyDeviceAudioFields(key string, row DeviceConnection) DeviceConnection {
	audio := c.deviceAudio[key]
	row.HostMuted = audio.Muted
	row.HostDeafened = audio.Deafened
	pending := c.deviceAudioPending[key]
	current := pending.visibleFrom != 0
	// A new session can inherit an open gate while a reversal is queued.
	// Wait for that button's reply before showing a saved Mute or Deafen
	// as applied, just as we wait for an outstanding offline click.
	waitMute := pending.offlineMute || (audio.Muted && pending.muteID != 0)
	waitDeafen := pending.offlineDeafen || (audio.Deafened && pending.deafenID != 0)
	if row.Session != 0 && (current || waitMute || waitDeafen) {
		row.HostAudioPending = true
		row.HostAudioDesired = pending.desired
		row.HostAudioMutePending = waitMute || (current && pending.muteID >= pending.visibleFrom)
		row.HostAudioDeafenPending = waitDeafen || (current && pending.deafenID >= pending.visibleFrom)
	} else {
		row.HostAudioPending = false
		row.HostAudioDesired = DeviceAudioState{}
		row.HostAudioMutePending = false
		row.HostAudioDeafenPending = false
	}
	return row
}

// An audio failure replaces the scan prompt even when the other button
// is still pending. A successful reply leaves existing guidance alone.
func (s *Snapshot) reportAudioError(message string) {
	if message != "" {
		s.Message, s.replaceOnStop = message, false
		s.showingInvitationPrompt, s.showingLogRetention = false, false
	}
}

// Workers run in order per phone. A reply includes the host state through
// its request ID, even when the worker combined two unstarted clicks. It may
// confirm one button while a newer request is still changing the other.
func (c *Controller) confirmEarlierButton(e Event) {
	pending, ok := c.deviceAudioPending[e.PhoneKey]
	if !ok || e.Audio == nil {
		return
	}
	mute := pending.muteID != 0 && pending.muteID <= e.RequestID
	deafen := pending.deafenID != 0 && pending.deafenID <= e.RequestID
	if !mute && !deafen {
		return // Both controls already settled or superseded.
	}
	applied := c.deviceAudio[e.PhoneKey]
	if mute {
		pending.muteID = 0
		pending.offlineMute = false
		applied.Muted, pending.desired.Muted = e.Audio.Muted, e.Audio.Muted
	}
	if deafen {
		pending.deafenID = 0
		pending.offlineDeafen = false
		applied.Deafened, pending.desired.Deafened = e.Audio.Deafened, e.Audio.Deafened
	}
	c.deviceAudioPending[e.PhoneKey] = pending
	c.setSavedDeviceAudioLocked(e.PhoneKey, applied)
	c.setDeviceAudioLocked(e.PhoneKey, applied)
	c.state.reportAudioError(e.Message)
}

func (c *Controller) connection(key string) DeviceConnection {
	if row, ok := c.connections[key]; ok {
		return c.applyDeviceAudioFields(key, row)
	}
	row := DeviceConnection{Key: key, Name: i18n.T("phones.paired_phone"), State: "disconnected"}
	for _, phone := range c.state.Phones {
		if phone.Key == key {
			row.Name = phone.Name
			break
		}
	}
	return c.applyDeviceAudioFields(key, row)
}

// Once loaded, the phone list decides membership even during session setup
// and cleanup. Before the first list, a start may have created a row already.
func (c *Controller) removed(key string) bool {
	if key == "" {
		return false
	}
	if !c.state.PhonesLoaded {
		_, exists := c.connections[key]
		return !exists
	}
	for _, phone := range c.state.Phones {
		if phone.Key == key {
			return false
		}
	}
	return true
}

func (c *Controller) connectionState(key, state string) {
	if key == "" || c.removed(key) {
		return
	}
	row := c.connection(key)
	// Reconnecting keeps the same authenticated session and its outstanding edit.
	row.State = state
	c.connections[key] = row
}

func (row *DeviceConnection) clearSettingsCommand() {
	row.SettingsCommandID = ""
	row.SettingsAckID = ""
	row.SettingsPending = false
	row.SettingsMessage = ""
	row.settingsQueueFailed = false
	row.settingsReloaded = false
}

// An edit can fail to enter the desktop queue or the host's per-phone
// queue. Neither failure has a command ID. Retire the previous reply.
func (c *Controller) recordUnsentSettings(key, message string) {
	row := c.connection(key)
	row.clearSettingsCommand()
	row.settingsQueueFailed = true
	row.SettingsMessage = message
	c.connections[key] = row
}

// Only an explicit Reload of a current report can clear an unconfirmed
// edit. Keep that decision with the phone until the next edit or session.
func (c *Controller) reloadPhoneSettings(key string) (DeviceConnection, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	row, ok := c.connections[key]
	if !ok || row.Session == 0 || row.SettingsPending || !phoneSettingsAvailable(row, time.Now()) {
		return DeviceConnection{}, false
	}
	// Keep settingsQueueFailed set so later reports cannot restore an
	// older command's reply as the outcome of this unsent change.
	if row.needsSettingsReload() || row.queueErrorNeedsReload() {
		row.settingsReloaded = true
		c.connections[key] = row
		c.state.Revision++
	}
	return copyConnection(row), true
}

func (c *Controller) disconnectAll() {
	c.sessions = make(map[uint64]*sessionState)
	c.paused = make(map[string]bool)
	clear(c.deviceAudioPending)
	clear(c.deviceAudioLatest)
	c.deviceAudio = make(map[string]DeviceAudioState, len(c.savedDeviceAudio))
	for key, audio := range c.savedDeviceAudio {
		if audio.Muted || audio.Deafened {
			c.deviceAudio[key] = audio
		}
	}
	for key, row := range c.connections {
		row.Session = 0
		row.State = "disconnected"
		row.clearSettingsCommand()
		c.connections[key] = c.applyDeviceAudioFields(key, row)
	}
}

func (c *Controller) syncPhones() {
	allowed := make(map[string]bool, len(c.state.Phones))
	for _, phone := range c.state.Phones {
		allowed[phone.Key] = true
		row := c.connection(phone.Key)
		row.Name = phone.Name
		c.connections[phone.Key] = row
	}
	for key := range c.connections {
		if !allowed[key] {
			delete(c.connections, key)
		}
	}
	for key := range c.paused {
		if !allowed[key] {
			delete(c.paused, key)
		}
	}
	for key := range c.deviceAudio {
		if !allowed[key] {
			delete(c.deviceAudio, key)
		}
	}
	for key := range c.savedDeviceAudio {
		if !allowed[key] {
			delete(c.savedDeviceAudio, key)
		}
	}
	for key := range c.deviceAudioPending {
		if !allowed[key] {
			delete(c.deviceAudioPending, key)
		}
	}
	for key := range c.deviceAudioLatest {
		if !allowed[key] {
			// Keep a strict watermark past every pre-revoke RequestID so an in-flight
			// command cannot overwrite or fail on the same phone after re-pairing.
			c.deviceAudioSeq++
			c.deviceAudioLatest[key] = c.deviceAudioSeq
		}
	}
	changed := c.state.PhoneKey != "" && !allowed[c.state.PhoneKey]
	for id, sess := range c.sessions {
		if sess.key != "" && !allowed[sess.key] {
			// Keep the update guard until cleanup finishes. A new approval
			// must never reattach an already removed session.
			c.unlisted[id] = ""
			delete(c.sessions, id)
			changed = true
		}
	}
	for id, key := range c.unlisted {
		// Approval can also win the race with the phones event. Recover
		// only a pending start, never the old phone's settings or reports.
		if key != "" && allowed[key] {
			row := c.connections[key]
			row.Session, row.State = id, "connecting"
			c.connections[key] = c.applyDeviceAudioFields(key, row)
			c.sessions[id] = &sessionState{key: key, state: "connecting"}
			delete(c.unlisted, id)
			changed = true
		}
	}
	if changed {
		c.refreshAggregate(0, "", "")
	}
}

// A heartbeat can refresh UpdatedAt without carrying settings. Only the
// host settles a pending edit, even when its cached fields have expired.
func (row DeviceConnection) settingsAt(now time.Time) *phonecontrol.Snapshot {
	if !row.SettingsExpiresAt.IsZero() && !now.Before(row.SettingsExpiresAt) {
		return nil
	}
	return row.Settings
}

func (c *Controller) connectionSnapshot() []DeviceConnection {
	now := time.Now()
	result := make([]DeviceConnection, 0, len(c.connections))
	for _, value := range c.connections {
		// Fields may expire here between watchdog polls or at the host
		// before the next poll. Preserve the same result in either case.
		if value.Settings != nil && value.settingsAcknowledged() {
			value.SettingsAckID = value.SettingsCommandID
		}
		value.Settings = value.settingsAt(now)
		result = append(result, copyConnection(value))
	}
	sort.Slice(result, func(i, j int) bool {
		activeI, activeJ := result[i].State != "disconnected", result[j].State != "disconnected"
		if activeI != activeJ {
			return activeI
		}
		if result[i].Name != result[j].Name {
			return result[i].Name < result[j].Name
		}
		return result[i].Key < result[j].Key
	})
	return result
}
