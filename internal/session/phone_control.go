package session

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/maskarauder/MicDrop/internal/diagnostics"
	"github.com/maskarauder/MicDrop/internal/phonecontrol"
	"github.com/maskarauder/MicDrop/internal/rtc"
)

func readPhoneControl(r *http.Request, version int) (bool, bool) {
	values := r.Header.Values(phonecontrol.Header)
	if len(values) == 0 {
		return false, true
	}
	return true, version == 3 && len(values) == 1 && values[0] == "1"
}

// PhoneStatus is an isolated view for desktop presentation. The report's
// counters are not physical audio latency and remain separate from log storage.
type PhoneStatus struct {
	Client            string
	Session           uint64
	Control           *phonecontrol.Snapshot
	SettingsExpiresAt time.Time
	ControlNegotiated bool // The /offer capability; known before the first snapshot.
	SettingsCommandID string
	SettingsAckID     string
	Pending           bool
	Message           string
	Report            *diagnostics.AndroidReport
	ReportAt          time.Time
	UpdatedAt         time.Time
	HostMuted         bool
	HostDeafened      bool
}

func clonePhoneReport(report *diagnostics.AndroidReport) *diagnostics.AndroidReport {
	if report == nil {
		return nil
	}
	// Validated reports contain only bounded JSON data. Copy all nested maps and
	// pointers so a UI consumer cannot race with request processing or mutate it.
	data, err := json.Marshal(report)
	if err != nil {
		return nil
	}
	var result diagnostics.AndroidReport
	if json.Unmarshal(data, &result) != nil {
		return nil
	}
	return &result
}

func (h *Host) PhoneStatus() *PhoneStatus {
	list := h.PhoneStatuses()
	if len(list) == 0 {
		return nil
	}
	return &list[0]
}

func (h *Host) phoneStatusFor(current *managedSession, media *rtc.Status) *PhoneStatus {
	if current == nil || current.server == nil {
		return nil
	}
	client := current.client
	if h.authority != nil && !h.authority.Allowed(client) {
		return nil
	}
	s := current.server
	s.mu.Lock()
	if s.stopped || s.retiring.Load() {
		s.mu.Unlock()
		return nil
	}
	// A phone poll can change readiness even without a restart. Don't
	// combine its settings with an older, conflicting watchdog sample.
	if media != nil && (media.ICERestarts != s.recovery.generation || media.RecoveryPending != s.recovery.pending ||
		s.mediaReady(media) != s.recovery.mediaReady) {
		s.mu.Unlock()
		return nil
	}
	control, pending, message := s.phoneSettings.View(s.now())
	settingsExpiresAt := s.phoneSettings.SnapshotDeadline()
	commandID, ackID := s.phoneSettings.LastCommandID(), s.phoneSettings.LastAckID()
	hostMuted, hostDeafened := s.hostMuted, s.hostDeafened
	report := clonePhoneReport(s.phoneReport)
	reportAt, updatedAt := s.phoneReportAt, s.lastSeen
	negotiated := s.phoneControl
	s.mu.Unlock()
	return &PhoneStatus{
		Client: client, Session: current.resources.ID, Control: control, SettingsExpiresAt: settingsExpiresAt, ControlNegotiated: negotiated,
		SettingsCommandID: commandID, SettingsAckID: ackID, Pending: pending, Message: message,
		Report: report, ReportAt: reportAt, UpdatedAt: updatedAt,
		HostMuted: hostMuted, HostDeafened: hostDeafened,
	}
}

func (h *Host) PhoneStatuses() []PhoneStatus {
	h.mu.Lock()
	if h.closed != "" {
		h.mu.Unlock()
		return nil
	}
	sessions := h.snapshotReadyLocked()
	h.mu.Unlock()
	var results []PhoneStatus
	for _, current := range sessions {
		if status := h.phoneStatusFor(current, nil); status != nil {
			results = append(results, *status)
		}
	}
	return results
}

// QueuePhoneSettings targets an authenticated identity and the current media
// session. No command is retained by Host or carried into a later connection.
func (h *Host) QueuePhoneSettings(client string, sessionID uint64, edit phonecontrol.Edit) (string, error) {
	h.mu.Lock()
	current := h.active[client]
	if h.authority == nil || client == "" || sessionID == 0 || h.closed != "" || current == nil || current.server == nil || current.resources.ID != sessionID {
		h.mu.Unlock()
		return "", errors.New("that phone is not currently connected")
	}
	s := current.server
	h.mu.Unlock()
	if !h.authority.Allowed(client) {
		return "", errors.New("that phone is no longer approved")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	if !s.phoneControl || !s.answered || s.stopped || s.retiring.Load() || s.heartbeatExpired(now) || s.recoveryElapsed(now) {
		return "", errors.New("phone settings are unavailable; connect an updated phone app")
	}
	// A control report can arrive while media is still connecting, even
	// without a disconnected sample. Keep pending edits, but require the
	// latest native status to confirm the route before queuing a new one.
	if !s.recovery.mediaReady || !s.disconnectedAt.IsZero() {
		return "", errors.New("wait for the phone to reconnect before changing its settings")
	}
	return s.phoneSettings.Queue(edit, now)
}
