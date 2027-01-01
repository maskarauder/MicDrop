// Pure session state machine. Port of `SessionLifecycle.kt:48-136` with iOS automatic-pause wording. Fully
// covered by the port of `SessionLifecycleTest.kt`.

/// Per-session state shared by a controller, its UI and its media controls.
///
/// A value type held by a `@MainActor` controller (`PlaybackSessionController`,
/// `MicrophoneSessionController`); every mutation happens on the main actor. A fresh random `token`
/// per connection attempt rejects delayed worker callbacks, stale media commands and old UI actions.
///
/// Invariants: once STOPPING no late callback changes the view; a pause can only disarm automatic resume, never re-arm
/// it; `finish` requires an active phase, so Stop from PAUSED or INTERRUPTED goes through `stopping(_:)` first.
public struct SessionLifecycle: Equatable, Sendable {
    public private(set) var view: SessionView
    public private(set) var token: String?
    /// Automatic resume is armed (transient interruption).
    public private(set) var resumeOnFocus = false
    /// The interruption ended while the previous worker was still tearing down; resume after `finish`.
    public private(set) var focusReturned = false
    /// A Play arrived during PAUSING; reconnect once the previous worker has ended.
    public private(set) var playAfterPause = false
    /// A worker can still report Pause after a full Stop. Preserve its receipt but correct the headline.
    private var terminalOverride: StopReason?

    public init(initial: SessionView = SessionView()) {
        view = initial
        token = nil
    }

    /// Starts a new attempt (`SessionLifecycle.kt:61-66`). Rejected while a worker is active. Replaces the
    /// view with a fresh CONNECTING view, so diagnostics, `failureId` and `networkStatus` are reset.
    @discardableResult
    public mutating func begin(_ id: String, destination: String) -> Bool {
        if view.active { return false }
        clearIntent()
        token = id
        view = SessionView(phase: .connecting, message: Messages.connecting, destination: destination)
        return true
    }

    /// Applies a worker callback (`SessionLifecycle.kt:67-73`). Ignored for another token, when not active,
    /// and once PAUSING or STOPPING (stop wins). Only non-nil fields are copied.
    @discardableResult
    public mutating func update(
        _ id: String, phase: SessionPhase? = nil, message: String? = nil,
        diagnostics: String? = nil, networkStatus: String? = nil,
        hostMuted: Bool? = nil, hostDeafened: Bool? = nil
    ) -> Bool {
        guard token == id, view.active, view.phase != .stopping, view.phase != .pausing else { return false }
        if let phase { view.phase = phase }
        if let message { view.message = message }
        if let diagnostics { view.diagnostics = diagnostics }
        if let networkStatus { view.networkStatus = networkStatus }
        if let hostMuted { view.hostMuted = hostMuted }
        if let hostDeafened { view.hostDeafened = hostDeafened }
        return true
    }

    /// `SessionLifecycle.kt:74-76`.
    public mutating func setDestination(_ id: String, _ destination: String, savedPlayback: Bool? = nil) {
        guard token == id else { return }
        view.destination = destination
        view.savedPlayback = savedPlayback
    }

    /// Live microphone change: finish the current stream before reconnecting (`SessionLifecycle.kt:77-82`).
    @discardableResult
    public mutating func switchRoute(_ id: String) -> Bool {
        guard token == id else { return false }
        switch view.phase {
        case .playing, .recovering, .routeRecovering: break
        default: return false
        }
        clearIntent()
        view.phase = .switching
        view.message = Messages.switchingMicrophone
        return true
    }

    /// Enters STOPPING from any retained phase (`SessionLifecycle.kt:83-88`); cancels automatic resume and
    /// queued Play.
    @discardableResult
    public mutating func stopping(_ id: String, reason: StopReason? = nil) -> Bool {
        guard token == id, view.retained, view.phase != .stopping else { return false }
        clearIntent()
        // Before playback becomes resumable, a Pause or interruption goes straight to Stop.
        // No Play action survives, and the saved computer may belong to an earlier session.
        switch reason {
        case .pause, .focusTransient, .focusPermanent: terminalOverride = reason
        default: if view.phase == .pausing { terminalOverride = reason }
        }
        view.phase = .stopping
        view.message = Messages.stopping
        return true
    }

    /// Worker ended (`SessionLifecycle.kt:89-99`). A non-failed end during PAUSING becomes INTERRUPTED
    /// (automatic resume armed) or PAUSED and keeps the token; anything else becomes ENDED, clears the
    /// token and records `failureId` for a failure. `diagnostics` replaces the current text only when
    /// non-nil.
    @discardableResult
    public mutating func finish(
        _ id: String, message: String, failed: Bool = false,
        diagnostics: String? = nil
    ) -> Bool {
        guard token == id, view.active else { return false }
        if let diagnostics { view.diagnostics = diagnostics }
        view.hostMuted = false
        view.hostDeafened = false
        if view.phase == .pausing && !failed {
            view.phase = resumeOnFocus ? .interrupted : .paused
            view.message = message
        } else {
            view.phase = .ended
            if let terminalOverride, !failed {
                let headline: String
                switch terminalOverride {
                case .pause: headline = Messages.stoppedNotPaused
                case .focusTransient, .focusPermanent: headline = Messages.stoppedInterruption
                default: headline = terminalOverride.message
                }
                view.message = headline + Self.confirmationSuffix(message)
            } else {
                view.message = message
            }
            // A reset can supersede a worker already closing successfully for Pause.
            view.failureId = failed || terminalOverride == .failure ? id : nil
            token = nil
            clearIntent()
        }
        return true
    }

    /// Pause, automatic (interruption) or manual (`SessionLifecycle.kt:101-114`).
    ///
    /// From a live phase: PAUSING with `resumeOnFocus = automatic`. While PAUSING/INTERRUPTED a repeated
    /// pause can only disarm (manual) or clear a pending `focusReturned` (automatic). INTERRUPTED with a
    /// manual pause goes directly to PAUSED (no worker is running). PAUSED is not busy, so it is rejected.
    @discardableResult
    public mutating func pause(_ id: String, automatic: Bool, duplex: Bool = false) -> Bool {
        guard token == id, view.busy, view.phase != .stopping else { return false }
        playAfterPause = false
        if view.phase != .pausing && view.phase != .interrupted {
            resumeOnFocus = automatic
            focusReturned = false
        } else if !automatic {
            resumeOnFocus = false
            focusReturned = false
        } else {
            focusReturned = false
        }
        // Only INTERRUPTED has a completed worker's Stop feedback. Keep it when the pause
        // hint changes after cleanup, without copying live status lines into a new pause.
        let confirmation = view.phase == .interrupted ? Self.confirmationSuffix(view.message) : ""
        if view.phase == .interrupted {
            view.phase = automatic ? .interrupted : .paused
        } else {
            view.phase = .pausing
        }
        let hint =
            duplex
            ? Messages.duplexPaused(automatic: resumeOnFocus)
            : (resumeOnFocus ? Messages.automaticPause : Messages.paused)
        view.message = hint + confirmation
        return true
    }

    /// The interruption ended with permission to resume (`SessionLifecycle.kt:116-122`). Returns true only
    /// when resume can start now (INTERRUPTED); during PAUSING teardown the gain is remembered in
    /// `focusReturned` so two peers never share the audio module.
    @discardableResult
    public mutating func focusGained() -> Bool {
        if !resumeOnFocus { return false }
        focusReturned = true
        return view.phase == .interrupted
    }

    /// Restores the retained paused card from a resume ticket at launch (`SessionLifecycle.kt:124-128`).
    public mutating func restorePause(_ id: String) {
        if view.busy { return }
        token = id
        clearIntent()
        view.phase = .paused
        view.message = Messages.paused
        view.failureId = nil
    }

    /// Play during PAUSING: reconnect after the previous worker ended (`SessionLifecycle.kt:130-135`).
    @discardableResult
    public mutating func queuePlay(_ id: String) -> Bool {
        guard token == id, view.phase == .pausing else { return false }
        playAfterPause = true
        resumeOnFocus = false
        focusReturned = false
        view.message = Messages.queuedPlay
        return true
    }

    /// Worker confirmation lines carried into a pausing `finish` (`PlaybackService.kt:376`): the part of the
    /// worker message after its first `"\n"`, prefixed with `"\n"`, or `""` when there is none. A pausing
    /// finish shows `view.message + confirmationSuffix(end.message)`, e.g.
    /// `"Paused. Play reconnects to live audio.\nYour computer confirmed the stream ended."`.
    public static func confirmationSuffix(_ workerMessage: String) -> String {
        guard let newline = workerMessage.firstIndex(of: "\n") else { return "" }
        let rest = String(workerMessage[workerMessage.index(after: newline)...])
        return rest.isEmpty ? "" : "\n" + rest
    }

    private mutating func clearIntent() {
        terminalOverride = nil
        resumeOnFocus = false
        focusReturned = false
        playAfterPause = false
    }
}

extension SessionLifecycle {
    /// Lifecycle-owned localized user-visible strings.
    public enum Messages {
        public static var connecting: String {
            L10n.string("session.msg_connecting", fallback: "Connecting securely to your computer…")
        }
        public static var stopping: String {
            L10n.string("session.msg_stopping", fallback: "Stopping locally and notifying your computer…")
        }
        public static var automaticPause: String {
            L10n.string(
                "session.msg_automatic_pause",
                fallback: "Interrupted. Will resume when iOS ends the audio interruption (up to 5 minutes).")
        }
        public static var paused: String {
            L10n.string("session.msg_paused", fallback: "Paused. Play reconnects to live audio.")
        }
        public static var queuedPlay: String {
            L10n.string(
                "session.msg_queued_play",
                fallback: "Play requested. Finishing the previous stream before reconnecting…")
        }
        public static var switchingMicrophone: String {
            L10n.string(
                "session.msg_switching_microphone",
                fallback: "Changing microphone. Finishing the current stream before reconnecting…")
        }
        public static var linkUnavailable: String {
            L10n.string(
                "session.msg_link_unavailable",
                fallback: "The connection link is unavailable or expired. Paste a current link from the desktop app.")
        }
        public static var playbackResumeDifferent: String {
            L10n.string(
                "session.msg_playback_resume_different",
                fallback: "Playback could not resume. The saved connection differs from this session. "
                    + "Check the computer address before reconnecting.")
        }
        public static var playbackResumeUnavailable: String {
            L10n.string(
                "session.msg_playback_resume_unavailable",
                fallback: "Playback could not resume. Check the saved connection in MicDrop.")
        }
        public static var playbackStartFailed: String {
            L10n.string(
                "session.msg_playback_start_failed",
                fallback: "Playback could not start. Open MicDrop and check the pairing link.")
        }
        public static var backgroundStartDenied: String {
            L10n.string(
                "session.msg_background_start_denied",
                fallback: "iOS could not start background playback. Open MicDrop and connect again.")
        }
        public static var startTimeout: String {
            L10n.string(
                "session.msg_start_timeout",
                fallback: "iOS did not make playback ready. Open MicDrop and try Reconnect.")
        }
        public static var audioBusy: String { Strings.focusDenied }
        public static var outputReselect: String {
            L10n.string(
                "session.msg_output_reselect",
                fallback: "The selected media output is unavailable. Reconnect it or choose another output. "
                    + "If iOS is hiding a connected device, use AirPlay & Bluetooth output… to make it the iPhone "
                    + "output (tap Stop first if a session is running or paused), then choose it.")
        }
        public static var serviceEnded: String {
            L10n.string(
                "session.msg_service_ended",
                fallback: "Playback service ended. Use Reconnect after your computer finishes the stream.")
        }
        public static var backgroundSetupExpired: String {
            L10n.string(
                "session.msg_background_setup_expired",
                fallback: "iOS paused MicDrop in the background before audio started. Open MicDrop and tap Reconnect.")
        }
        public static var savedConnectionUnavailable: String {
            L10n.string("session.msg_saved_connection_unavailable", fallback: "Saved connection could not be loaded.")
        }
        public static var duplexPauseExpired: String {
            L10n.string(
                "session.msg_duplex_pause_expired",
                fallback: "Listen & talk pause ended after 5 minutes. Tap Connect to start again.")
        }
        public static var duplexResumeFailed: String {
            L10n.string(
                "session.msg_duplex_resume_failed",
                fallback: "Listen & talk could not resume. Check microphone permission and the selected input, "
                    + "then tap Connect again.")
        }
        public static var stoppedNotPaused: String {
            L10n.string("session.msg_stopped_not_paused", fallback: "Stopped. Playback could not be paused.")
        }
        public static var stoppedInterruption: String {
            L10n.string("session.msg_stopped_interruption", fallback: "Stopped after an audio interruption.")
        }

        /// Duplex pausing finish message for automatic or manual resume.
        public static func duplexPaused(automatic: Bool) -> String {
            if automatic {
                return L10n.string(
                    "session.msg_duplex_paused_auto",
                    fallback: "Listen & talk paused for phone audio. "
                        + "Will resume when the interruption ends (up to 5 minutes).")
            }
            return L10n.string(
                "session.msg_duplex_paused_manual",
                fallback: "Listen & talk paused for phone audio. "
                    + "Tap Resume listen & talk when ready (within 5 minutes).")
        }
    }
}
