package main

import (
	"sync/atomic"

	"github.com/maskarauder/MicDrop/internal/desktop"
	"github.com/maskarauder/MicDrop/internal/rtc"
	"github.com/maskarauder/MicDrop/internal/session"
)

func desktopPhoneState(phone *session.PhoneStatus, native *rtc.Status) desktop.DeviceConnection {
	row := desktop.DeviceConnection{
		Key: phone.Client, Session: phone.Session, HostMuted: phone.HostMuted, HostDeafened: phone.HostDeafened,
		UpdatedAt: phone.UpdatedAt, SettingsExpiresAt: phone.SettingsExpiresAt,
		Settings: phone.Control, SettingsSupported: phone.ControlNegotiated, SettingsCommandID: phone.SettingsCommandID,
		SettingsAckID: phone.SettingsAckID, SettingsPending: phone.Pending, SettingsMessage: phone.Message,
	}
	if native != nil {
		switch native.Direction {
		case "duplex":
			row.Mode = desktop.ModeDuplex
		case "phone_microphone":
			row.Mode = desktop.ModeMicOnly
		default:
			row.Mode = "Desktop playback"
		}
	}
	if report := phone.Report; report != nil {
		// The first poll after an ICE restart can carry a report collected
		// on the previous route. Its arrival time also dates the mic label.
		if native != nil && report.LANRecovery != nil && report.LANRecovery.Restarts != native.ICERestarts {
			return row
		}
		row.MetricsAt = phone.ReportAt
		row.Metrics.RTTMS = report.Metrics["rtt_ms"]
		row.Metrics.JitterMS = report.Metrics["jitter_ms"]
		row.Metrics.PlaybackBufferMS = report.Metrics["buffer_ms"]
		if report.Output != nil {
			row.Metrics.OutputQueueMS = report.Output.EstimatedQueueMS
		}
		if mic := report.Microphone; mic != nil {
			switch {
			case row.Mode == desktop.ModeMicOnly && mic.State == "muted":
				row.Mode = desktop.ModeMicOnlyMuted
			case row.Mode == desktop.ModeMicOnly && mic.State == "waiting":
				row.Mode = desktop.ModeMicOnlyWaiting
			case row.Mode == desktop.ModeDuplex && mic.State == "muted":
				row.Mode = desktop.ModeDuplexMuted
			case row.Mode == desktop.ModeDuplex && mic.State == "waiting":
				row.Mode = desktop.ModeDuplexWaiting
			}
		}
	}
	return row
}

// The desktop editor survives listener restarts. Never reuse its session ID
// for another connection, even if the phone and settings revision match.
var desktopSession atomic.Uint64

func desktopSessionStatus(entry session.SessionStatus) desktop.Event {
	// As in Server.checkMedia, an old selected ICE pair can still report
	// connected before the answer or the new continuous route is ready.
	status := &entry.Status
	state := status.State
	oldPair := status.ContinuousICE != nil && status.ICERestarts > 0 && !status.ICEGenerationCurrent
	if state == "connected" && (status.RecoveryPending || oldPair) {
		state = "checking"
	}
	return desktop.Event{Kind: "session_status", Session: entry.Session, PhoneKey: entry.Client, State: state}
}

func (d *desktopStream) publishWatchdog(entry session.SessionStatus, phone *session.PhoneStatus) {
	event := desktopSessionStatus(entry)
	if phone != nil {
		row := desktopPhoneState(phone, &entry.Status)
		event.Connection = &row
	}
	d.emit(event)
}

// Only authenticated offer metadata reaches the desktop; the resume reason is
// one of the host's fixed labels, never raw header text.
func desktopSessionBegin(offer session.OfferOptions) desktop.Event {
	return desktop.Event{Kind: "session_begin", Session: desktopSession.Add(1), PhoneKey: offer.ClientKey, Resuming: offer.Resuming, ResumeReason: offer.ResumeReason}
}

// A session that could not start also tells the desktop why. The reason alone
// gives the person at the computer nothing to act on, and the phone can only
// send them to this app. The cause follows session_end, which sets the message.
func desktopSessionEnd(id uint64, ended string, setupErr error, finalStatus *rtc.Status) []desktop.Event {
	events := []desktop.Event{{
		Kind: "session_end", Session: id, Message: ended,
		CaptureFailed: finalStatus != nil && finalStatus.CaptureFailed,
	}}
	if ended == "session_initialization_failed" && setupErr != nil {
		events = append(events, desktop.Event{Kind: "message", Message: desktop.SessionSetupMessage(setupErr)})
	}
	return events
}
