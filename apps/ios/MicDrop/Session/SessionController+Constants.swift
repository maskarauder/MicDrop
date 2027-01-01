import Foundation
import MicDropCore

extension SessionController {

    /// Client constants (Appendix C, a). Every value is the Kotlin value; sources cited per line.
    enum Timing {
        /// `Thread(..., "MicDrop-session")` (`StreamReceiver.kt:157`).
        static let workerThreadName = "MicDrop-session"
        /// `/offer` (`StreamReceiver.kt:1214`).
        static let offerTimeoutMs = 40_000
        /// 423 busy retry spacing (`StreamReceiver.kt:1228`).
        static let busyRetrySpacingMs = 500
        /// Default request timeout (`StreamReceiver.kt:1653`).
        static let defaultRequestTimeoutMs = 8_000
        /// Remote minimum for non-stop, non-recover requests (`StreamReceiver.kt:1656`).
        static let remoteMinimumTimeoutMs = 8_000
        /// Wait after a retryable status failure (`StreamReceiver.kt:654`).
        static let statusRetryWaitMs = 500
        /// Loop waits (`StreamReceiver.kt:769`).
        static let healthyWaitMs = 2_000
        static let handoffWaitMs = 100
        static let heldWaitMs = 500
        static let probingWaitMs = 20
        /// Report throttle while probing (`nextRouteReportAt`, `StreamReceiver.kt:765`).
        static let routeReportIntervalMs: Int64 = 2_000
        /// `getStats` wait (`StreamReceiver.kt:692`).
        static let statsTimeoutMs = 5_000
        /// `awaitSDP` default (`StreamReceiver.kt:1701`).
        static let sdpTimeoutMs = 15_000
        /// Initial gathering deadline / fast-relay poll (`StreamReceiver.kt:518,535`).
        static let gatheringDeadlineMs: Int64 = 15_000
        static let fastRelayPollMs: Int64 = 50
        /// Restoration `/microphone` clamp maximum (`StreamReceiver.kt:1389,1480`); the ordinary
        /// `/microphone` uses the configured LAN/rendezvous request budgets.
        static let restorationGateMaxMs: Int64 = 2_000
        /// Recovery budgets `clamp(remaining, 1, max)` (`StreamReceiver.kt:1586-1618`).
        static let recoverOfferMaxMs: Int64 = 18_000
        static let recoverySdpMaxMs: Int64 = 5_000
        static let recoveryGatheringMaxMs: Int64 = 8_000
        static let recoverAnswerMaxMs: Int64 = 5_000
        /// `/stop` (final and previous-Stop retry) (`StreamReceiver.kt:829,1206-1207`).
        static let stopTimeoutRemoteMs = 5_000
        static let stopTimeoutLanMs = 2_000
        /// `/cancel-offer` (`StreamReceiver.kt:849`).
        static let cancelOfferTimeoutMs = 5_000
        /// Microphone unmute activation / verification / muted BT output verification
        /// (`StreamReceiver.kt:1250,1255,1282`).
        static let unmuteActivationMs: Int64 = 5_000
        static let unmuteVerifyMs: Int64 = 2_000
        static let unmuteVerifyBluetoothMs: Int64 = 5_000
        static let microphonePollMs = 20
        static let mutedBluetoothOutputVerifyMs: Int64 = 5_000
        /// `applicationWillTerminate` wait for the worker's Stop.
        static let terminateWaitLanMs = 2_000
        static let terminateWaitRemoteMs = 3_000
        /// SDP bound (`StreamReceiver.kt:391,1588`).
        static let maxSdpLength = 65_536
        /// Backstop for the bridged `/v1/ice` fetch (URLSession resource timeout 16 s).
        static let remoteICEBackstopMs = 20_000
    }

    /// User-visible localized messages and fixed-English copy-report lines emitted by the worker.
    enum Messages {
        static var finishingPreviousSession: String { SessionStopRetry.finishingPreviousText }
        static var networkChanged: String {
            L10n.string(
                "session.network_changed",
                fallback: "Network changed. Restoring audio; microphone and output choices are retained…")
        }
        static var restoringMediaConnection: String {
            L10n.string(
                "session.restoring_media_connection",
                fallback: "Restoring the current media connection. Selected devices and mute settings are retained…")
        }

        static func connectionInterrupted(seconds: String) -> String {
            L10n.format(
                "session.connection_interrupted",
                fallback: "Connection interrupted. Trying the current Windows session for up to %1$@ seconds…",
                seconds)
        }

        static func mediaRecoveryTimeout(seconds: String, action: String) -> String {
            L10n.format(
                "session.media_recovery_timeout",
                fallback: "The audio connection did not recover within %1$@ seconds. "
                    + "Tap %2$@ after Windows finishes the session.",
                seconds, action)
        }

        static func controlRecoveryTimeout(seconds: String, action: String) -> String {
            L10n.format(
                "session.control_recovery_timeout",
                fallback: "Connection control did not recover within %1$@ seconds. "
                    + "Tap %2$@ after Windows finishes the session.",
                seconds, action)
        }

        static func hostAudioStopped(action: String) -> String {
            L10n.format(
                "session.host_audio_stopped",
                fallback: "Windows audio stopped. Tap %1$@ after Windows finishes the session.",
                action)
        }

        static func connectionLost(action: String) -> String {
            L10n.format(
                "session.connection_lost",
                fallback: "Connection lost. Tap %1$@ after Windows finishes the session.",
                action)
        }

        static var cleanupFailed: String {
            L10n.string(
                "session.cleanup_failed",
                fallback: "Audio cleanup failed [TEARDOWN_FAILED]. Restart MicDrop before retrying.")
        }
        static var backgroundSetupExpired: String { SessionLifecycle.Messages.backgroundSetupExpired }

        // Terminal diagnostics delivery (fixed English for copy reports).
        static let terminalNotConfirmed = "not confirmed"
        static let terminalUnavailable = "unavailable on this Windows build"
        static let terminalRejected = "rejected; retained in iPhone copy report"
        static let cancellationUnconfirmed = "not sent; pending offer cancellation unconfirmed"
        static let cancellationAcknowledged = "not sent; pending offer cancellation acknowledged"
        static let terminalDiagnosticsUnavailable = "Terminal connection diagnostics unavailable."

        // Microphone route (localized user-facing status).
        static var inputRouteChanged: String { MicrophoneStatusText.Messages.inputRouteChanged }
        static func headsetNotRestored(seconds: String) -> String {
            MicrophoneStatusText.Messages.headsetNotRestored(seconds: seconds)
        }
        static var headsetNotReselected: String { MicrophoneStatusText.Messages.headsetNotReselected }
        static var headsetOutputUnverified: String { MicrophoneStatusText.Messages.headsetOutputUnverified }

        static func stopForInputRouteChange(detail: String, playback: Bool, action: String) -> String {
            MicrophoneStatusText.Messages.inputRouteStopped(detail: detail, playback: playback, action: action)
        }

        static func restoringHeadset(playback: Bool, seconds: String) -> String {
            MicrophoneStatusText.Messages.restoringHeadset(playback: playback, seconds: seconds)
        }

        static func headsetRestored(muted: Bool) -> String {
            MicrophoneStatusText.Messages.headsetRestored(muted: muted)
        }

        // Capture / playout failures.
        static var microphoneInitFailed: String { MicrophoneStatusText.Messages.microphoneInitFailed }
        static var microphoneStartFailed: String { MicrophoneStatusText.Messages.microphoneStartFailed }
        static var microphoneRuntimeFailed: String { MicrophoneStatusText.Messages.microphoneRuntimeFailed }
        static var outputInitFailed: String { OutputRouteChange.Text.outputInitFailed }
        static var outputStartFailed: String { OutputRouteChange.Text.outputStartFailed }
        static var outputRuntimeFailed: String { OutputRouteChange.Text.outputRuntimeFailed }

        static var mutedKeepAlive: String { MicrophoneStatusText.Messages.mutedKeptOpen }

        /// Localized remote network status line shown on the status card.
        static func networkStatus(label: String, restoring: Bool) -> String {
            NetworkHandoff.statusText(defaultNetwork: label, restoring: restoring)
        }

        /// Copy-report signalling line for remote sessions (`StreamReceiver.kt:742`).
        static func remoteSignaling(forceRelay: Bool) -> String {
            "Remote signaling: HTTPS rendezvous · Cellular media candidates: allowed · Force TURN relay: \(forceRelay)"
        }

        /// Copy-report handoff line for remote sessions (`StreamReceiver.kt:761`).
        static func networkHandoffs(_ count: Int, defaultNetwork: String) -> String {
            "Network handoffs detected: \(count) · Signaling: rendezvous · Default network: \(defaultNetwork)"
        }

        /// `"App audio output: enabled|silenced"` (`StreamReceiver.kt:741`).
        static func appAudioOutput(enabled: Bool) -> String {
            "App audio output: \(enabled ? "enabled" : "silenced")"
        }
    }

    /// Flat JSON values for the small control bodies the worker sends (`/offer`, `/cancel-offer`, `/answer`,
    /// `/microphone`, `/recover-offer`, `/recover-answer`, `/stop` without diagnostics). Integers are encoded as JSON
    /// integers.
    enum WireValue {
        case int(Int)
        case int64(Int64)
        case bool(Bool)
        case string(String)
    }

    /// Compact UTF-8 JSON object encoder for flat control bodies. Key order is irrelevant to the host
    /// (`DisallowUnknownFields` only rejects unknown keys); slashes are not escaped.
    enum WireBody {
        static func object(_ fields: [(String, WireValue)]) -> Data {
            var object: [String: Any] = [:]
            for (key, value) in fields {
                switch value {
                case .int(let number): object[key] = number
                case .int64(let number): object[key] = number
                case .bool(let flag): object[key] = flag
                case .string(let text): object[key] = text
                }
            }
            return (try? JSONSerialization.data(withJSONObject: object, options: [.withoutEscapingSlashes]))
                ?? Data("{}".utf8)
        }

        /// `{"version":V}` (`/cancel-offer`, and the base of an ICE-only `/status` body).
        static func version(_ version: Int) -> Data { object([("version", .int(version))]) }

        /// `{"reason":"<wire>"}` (`/stop` without diagnostics, previous-Stop retry).
        static func stop(reason: String) -> Data { object([("reason", .string(reason))]) }
    }
}
