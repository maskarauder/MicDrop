import Foundation

/// Pairing progress/result texts and the pairing retry classification (Android `SavedConnections.kt:188-233`,
/// `PairingClient.kt:113-118`; and).
public enum PairingFailureText {
    /// Start of enrollment.
    public static var connecting: String {
        L10n.string("pairing.connecting", fallback: "Connecting securely to your computer for pairing…")
    }
    /// While a cancel is in progress.
    public static var cancelling: String {
        L10n.string("pairing.cancelling", fallback: "Cancelling pairing…")
    }
    /// Cancelled before the record was saved.
    public static var cancelled: String {
        L10n.string(
            "pairing.cancelled",
            fallback: "Pairing cancelled. To undo an approval, open Phones → Remove phone on the computer that "
                + "showed the pairing request.")
    }
    /// HTTP 409/410, including window exhaustion.
    public static var windowEnded: String {
        L10n.string(
            "pairing.window_ended",
            fallback: "Pairing ended, was rejected, or another phone is pending. "
                + "In the desktop app, open Phones → Pair a phone for a new invitation.")
    }
    /// Appended to every other failure.
    public static var notSavedSuffix: String {
        L10n.string(
            "pairing.not_saved_suffix",
            fallback: "Pairing was not saved. Your computer may already have approved this phone; retry the same "
                + "invitation while it is valid, or select Pair a phone in the desktop app for a new one.")
    }
    /// UI pre-flight: expired invitation.
    public static var expiredInvitation: String { Strings.pairingInvitationExpired }
    /// UI pre-flight: unparsable invitation.
    public static var invalidInvitation: String { Strings.pairingInvitationInvalid }
    /// Brief notice accompanying an expired link or invitation.
    public static var expiredNotice: String { Strings.connectionLinkExpired }

    /// Final message for a failed or cancelled enrollment.
    public static func describe(_ error: Error) -> String {
        if isCancellation(error) {
            return cancelled
        }
        if let http = error as? HTTPFailure, http.status == 409 || http.status == 410 {
            return windowEnded
        }
        // Reconnect and the last stream report can both belong to a previously saved computer.
        let failure = ConnectionFailure.descriptionParts(stage: .pairing, error: error, action: Strings.reconnect)
        let detail: String
        switch failure.code {
        case "HTTP_400":
            detail = L10n.string(
                "pairing.request_rejected",
                fallback: "Your computer rejected the pairing request. Check that both apps are up to date.")
        case "TLS_CONNECTION":
            detail = ConnectionFailure.checkNetworkAdvice
        default:
            detail =
                ConnectionFailure.replacingAdviceWithoutRetry(
                    in: failure.detail, action: Strings.reconnect, sessionReportAvailable: false) ?? failure.detail
        }
        let base = "\(failure.headline)\n\(detail)"
        return isLocalNetworkDenied(error) ? base : base + "\n" + notSavedSuffix
    }

    /// Pairing retry rule (`PairingClient.kt:113-118`), delegated to the single classification table
    /// `ConnectionFailure.pairingRetryable`: `HTTPFailure` iff 429 or 503; `SignalingTLSFailure` never (fatal);
    /// `SignalingStreamEnded` and every `ControlIOError` (unreachable, timed out, Local Network denied, rendezvous,
    /// protocol violation, …) yes; everything else (reply/JSON errors, `ControlResponseError`, `PairingClient.Failure`,
    /// link errors) no. Callers check cancellation first.
    public static func isRetryable(_ error: Error) -> Bool {
        ConnectionFailure.pairingRetryable(error)
    }

    /// `CancellationError` or `SessionStopped` anywhere in the cause chain (last row).
    public static func isCancellation(_ error: Error) -> Bool {
        ConnectionFailure.isCancellation(error)
    }

    /// A `ControlIOError` with kind `.localNetworkDenied` in the cause chain (iOS only).
    public static func isLocalNetworkDenied(_ error: Error) -> Bool {
        ConnectionFailure.causes(of: error).contains { cause in
            guard let io = cause as? ControlIOError else {
                return false
            }
            if case .localNetworkDenied = io.kind {
                return true
            }
            return false
        }
    }
}
