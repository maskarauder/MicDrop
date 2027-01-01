import Foundation
import MicDropCore

/// Microphone/duplex status strings (rows owned).
///
/// `title`/`detail`/`actions` port the Android ongoing-notification content of `A/MicrophoneService.kt:474-502` (first
/// match wins). iOS shows them in the in-app status and, for non-mixable rows, in Now Playing; Mute/Unmute has no
/// lock-screen control (no Live Activity in v1). `Messages` holds the remaining user texts so the controller and the
/// session worker use one spelling. Pure; no device identity is ever included.
enum MicrophoneStatusText {
    /// Out-of-app action labels (`A/MicrophoneService.kt:490-501`).
    enum Action: String, CaseIterable, Sendable {
        case unmute = "Unmute"
        case mute = "Mute"
        case resumeDuplex = "Resume listen & talk"
        /// Never produced on iOS (no FOCUS_MANUAL output pause); kept for parity.
        case resumeAudio = "Resume audio"
        case stop = "Stop"

        /// Localized action label for user-visible controls.
        var localizedTitle: String {
            switch self {
            case .unmute: return L10n.string("mic_status.action_unmute", fallback: rawValue)
            case .mute: return L10n.string("mic_status.action_mute", fallback: rawValue)
            case .resumeDuplex: return L10n.string("mic_status.action_resume_duplex", fallback: rawValue)
            case .resumeAudio: return L10n.string("mic_status.action_resume_audio", fallback: rawValue)
            case .stop: return L10n.string("mic_status.action_stop", fallback: rawValue)
            }
        }
    }

    /// Title for duplex (`mode.playback`) sessions.
    static var duplexTitle: String {
        L10n.string("mic_status.duplex_title", fallback: "MicDrop desktop audio + microphone")
    }
    /// Title for microphone-only sessions.
    static var microphoneTitle: String {
        L10n.string("mic_status.microphone_title", fallback: "MicDrop microphone")
    }

    /// Returns the localized title for a duplex or microphone-only session.
    static func title(mode: StreamMode) -> String {
        mode != .microphone ? duplexTitle : microphoneTitle
    }

    /// Formats the localized Now Playing / status detail line for a microphone or duplex session.
    static func detail(
        _ view: MicrophoneView, keptOpenForBackground: Bool = false, replacingInput: Bool = false
    ) -> String {
        let session = view.session
        let playback = view.mode != .microphone  // Kotlin `mode.playback`
        switch session.phase {
        case .stopping:
            return playback
                ? L10n.string("mic_status.stopping_duplex", fallback: "Stopping playback and microphone")
                : L10n.string("mic_status.stopping_mic", fallback: "Stopping microphone return")
        // Only an input replacement closes the worker. Output verification leaves capture independent.
        case .switching where replacingInput || !playback:
            return L10n.string("mic_status.changing_device", fallback: "Changing audio device · audio gated")
        case .pausing:
            return L10n.string("mic_status.pausing_duplex", fallback: "Pausing listen & talk for phone audio")
        case .paused, .interrupted:
            return L10n.string("mic_status.paused_duplex", fallback: "Listen & talk paused · microphone stopped")
        default:
            break
        }
        let outputOn = playback && session.outputEnabled
        let listening: String
        if view.playbackHeld {
            listening = L10n.string("mic_status.playback_paused", fallback: "Playback paused")
        } else if session.phase == .playing && session.hostDeafened {
            listening = L10n.string("mic_status.pc_audio_silenced", fallback: "PC audio silenced")
        } else {
            listening = L10n.string("mic_status.listening", fallback: "Listening")
        }
        if view.microphoneHeld {
            let microphone =
                view.muted
                ? L10n.string("mic_status.mic_muted_lower", fallback: "microphone muted")
                : L10n.string("mic_status.mic_paused_lower", fallback: "microphone paused")
            if outputOn {
                return L10n.format("mic_status.pair_separator", fallback: "%1$@ · %2$@", listening, microphone)
            }
            return view.headsetRecoveryPending
                ? L10n.format(
                    "mic_status.restoring_headset_pair", fallback: "Restoring selected headset · %1$@", microphone)
                : L10n.format("mic_status.recovering_pair", fallback: "Recovering connection · %1$@", microphone)
        }
        if view.changing {
            return playback
                ? L10n.string("mic_status.configuring_duplex", fallback: "Configuring playback and microphone")
                : L10n.string("mic_status.configuring_mic", fallback: "Configuring microphone return")
        }
        // Computer Mute discards the microphone at the PC. The phone still sends it.
        if session.phase == .playing && session.hostMuted && !view.muted {
            let sending = L10n.string("mic_status.sending_host_muted", fallback: "Mic sending · muted on PC")
            return outputOn
                ? L10n.format("mic_status.pair_separator", fallback: "%1$@ · %2$@", sending, listening) : sending
        }
        if view.muted {
            if outputOn {
                let mutedMic = L10n.string("mic_status.mic_muted_lower", fallback: "microphone muted")
                return L10n.format("mic_status.pair_separator", fallback: "%1$@ · %2$@", listening, mutedMic)
            }
            return keptOpenForBackground && !playback
                ? Messages.mutedKeptOpen
                : L10n.string("mic_status.silenced_mic_stopped", fallback: "Silenced · microphone stopped")
        }
        let label = view.input.kind.localizedLabel
        return outputOn
            ? L10n.format("mic_status.listening_and_sending", fallback: "%1$@ · sending %2$@", listening, label)
            : L10n.format("mic_status.sending_to_computer", fallback: "Sending %1$@ to computer", label)
    }

    /// Available actions (`A/MicrophoneService.kt:490-501`): Mute/Unmute iff `canSetMuted(!muted)`,
    /// Resume duplex iff `canResume`, Resume audio iff active with a FOCUS_MANUAL output pause, Stop always.
    static func actions(_ view: MicrophoneView) -> [Action] {
        var actions: [Action] = []
        if view.canSetMuted(!view.muted) { actions.append(view.muted ? .unmute : .mute) }
        if view.canResume { actions.append(.resumeDuplex) }
        if view.session.active && view.session.outputPause == .focusManual { actions.append(.resumeAudio) }
        actions.append(.stop)
        return actions
    }

    /// Localized user-visible texts shared by the microphone controller and session worker.
    enum Messages {
        static var focusDenied: String {
            L10n.string(
                "mic_status.focus_denied",
                fallback: "iOS did not let MicDrop use audio. Stop other playback, keep MicDrop open and tap Connect "
                    + "again.")
        }
        static var startFailed: String {
            L10n.string(
                "mic_status.start_failed",
                fallback: "Microphone return could not start. Keep MicDrop open and allow microphone access in "
                    + "Settings.")
        }
        static var switchTimedOut: String {
            L10n.string(
                "mic_status.switch_timed_out",
                fallback: "Microphone change timed out. Capture stayed stopped. Tap Connect when ready.")
        }
        static var switchReconnectFailed: String {
            L10n.string(
                "mic_status.switch_reconnect_failed",
                fallback: "The selected input could not reconnect. Check permission and the media output, "
                    + "then tap Connect.")
        }
        static var duplexResumeFailed: String { SessionLifecycle.Messages.duplexResumeFailed }
        static var duplexPauseExpired: String { SessionLifecycle.Messages.duplexPauseExpired }

        static var inputRouteChanged: String {
            L10n.string(
                "mic_status.input_route_changed",
                fallback: "The selected microphone or Bluetooth audio route changed.")
        }
        static func headsetNotRestored(seconds: String) -> String {
            L10n.format(
                "mic_status.headset_not_restored",
                fallback: "iOS did not restore the selected headset within %1$@ seconds.",
                seconds)
        }
        static var headsetNotReselected: String {
            L10n.string("mic_status.headset_not_reselected", fallback: "iOS could not reselect the original headset.")
        }
        static var headsetOutputUnverified: String {
            L10n.string(
                "mic_status.headset_output_unverified",
                fallback: "The selected headset output could not be verified. Stop and select the input again.")
        }
        static var microphoneInitFailed: String {
            L10n.string(
                "mic_status.microphone_init_failed",
                fallback: "The selected microphone could not start. Check microphone permission in Settings.")
        }
        static var microphoneStartFailed: String {
            L10n.string("mic_status.microphone_start_failed", fallback: "The selected microphone failed to start.")
        }
        static var microphoneRuntimeFailed: String {
            L10n.string(
                "mic_status.microphone_runtime_failed",
                fallback: "The selected microphone stopped unexpectedly.")
        }
        static var mutedKeptOpen: String {
            L10n.string(
                "mic_status.muted_kept_open",
                fallback: "Muted · microphone kept open so iOS keeps MicDrop running")
        }

        static func inputRouteStopped(detail: String, playback: Bool, action: String = Strings.connect) -> String {
            if playback {
                return L10n.format(
                    "mic_status.input_route_stopped_duplex",
                    fallback: "%1$@ Playback and microphone return stopped. "
                        + "Choose an available input and tap %2$@ again.",
                    detail, action)
            }
            return L10n.format(
                "mic_status.input_route_stopped_mic",
                fallback: "%1$@ Microphone return stopped. Choose an available input and tap %2$@ again.",
                detail, action)
        }

        static func restoringHeadset(playback: Bool, seconds: String) -> String {
            if playback {
                return L10n.format(
                    "mic_status.restoring_headset_duplex",
                    fallback: "Restoring the selected headset for up to %1$@ seconds. "
                        + "Playback and microphone temporarily silenced.",
                    seconds)
            }
            return L10n.format(
                "mic_status.restoring_headset_mic",
                fallback: "Restoring the selected headset for up to %1$@ seconds. Microphone temporarily silenced.",
                seconds)
        }

        static func headsetRestored(muted: Bool) -> String {
            if muted {
                return L10n.string(
                    "mic_status.headset_restored_muted",
                    fallback: "Selected headset restored. Microphone remains muted.")
            }
            return L10n.string("mic_status.headset_restored", fallback: "Selected headset restored.")
        }

        static var serviceEnded: String {
            StopReason.service.endedMessage(microphone: true, reconnectAction: Strings.connect)
        }
    }
}
