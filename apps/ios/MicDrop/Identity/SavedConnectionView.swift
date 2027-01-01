// Saved-connection view model (`SavedConnections.kt:19-22,55-65`).
//
// Portability note: pure Foundation + MicDropCore. `ControlsInput` (MicDropCore) holds `saved: SavedConnectionView`; if
// that type must see this one, move this file verbatim into `MicDropKit/Sources/MicDropCore/` (it imports nothing
// Apple-only).

import Foundation
import MicDropCore

/// Snapshot published by `SavedConnectionStore`. Defaults equal Android's data-class defaults.
public struct SavedConnectionView: Equatable, Sendable {
    /// Status text for the Connection section (multi-line; may contain the pairing request ID).
    public var message: String
    /// A usable, unexpired saved link exists (enables "Reconnect").
    public var available: Bool
    /// Something exists to Forget (saved link and/or identity).
    public var present: Bool
    /// Keychain IO in progress; Connect/Reconnect/Forget disabled; `connection()` returns nil.
    public var working: Bool
    /// An enrollment is running (shows Cancel pairing).
    public var pairing: Bool
    /// The saved link is v3 (shows Change Windows address).
    public var paired: Bool
    /// Unreadable state; pairing refuses until Forget.
    public var needsForget: Bool
    /// A completed failure is independent of the connection Reconnect will use.
    struct PairingFailure: Equatable, Sendable {
        let id: Int64
        let detail: String
    }
    var pairingFailure: PairingFailure?
    /// Operation id of a saved, non-cancelled pairing (0 = none); consumed by `PairingConnectIntent.take(successID:…)`.
    public var pairingSuccessID: Int64
    /// True only on the publication confirming a saved link write or Forget. Never persisted.
    var destinationCommitted = false

    public init(
        message: String = Messages.loading, available: Bool = false, present: Bool = false,
        working: Bool = true, pairing: Bool = false, paired: Bool = false,
        needsForget: Bool = false, pairingSuccessID: Int64 = 0
    ) {
        self.message = message
        self.available = available
        self.present = present
        self.working = working
        self.pairing = pairing
        self.paired = paired
        self.needsForget = needsForget
        self.pairingSuccessID = pairingSuccessID
    }

    mutating func failedPairing(id: Int64, reason: String) {
        let detail =
            available
            ? L10n.format(
                "saved.failed_pairing_keeps_previous",
                fallback: "%1$@\nReconnect still uses the previously saved computer.",
                reason)
            : reason
        pairingFailure = PairingFailure(id: id, detail: detail)
        pairingSuccessID = 0
    }

    /// Initial observation restores the detail without replaying a toast. Dismiss only the old pairing notice.
    func idleMessage(after previous: SavedConnectionView, current: String?) -> String? {
        if pairing { return nil }
        if pairingFailure?.id == previous.pairingFailure?.id { return current }
        if let pairingFailure { return pairingFailure.detail }
        return current == previous.pairingFailure?.detail ? nil : current
    }

    mutating func cancelledPairing() {
        // Reconnect and the collapsed section use the first line of the restored view.
        message = available ? message + "\n" + Messages.pairingCancelled : Messages.pairingCancelled
        pairingFailure = nil
        pairingSuccessID = 0
    }

    mutating func saveFailed() {
        working = false
        message =
            available
            ? L10n.string(
                "saved.save_failed_with_previous",
                fallback: "Could not confirm saving the connection. "
                    + "Reconnect still uses the previous entry in this app session.")
            : L10n.string(
                "saved.save_failed_retry",
                fallback: "Could not confirm saving the connection. Connect again to retry.")
    }

    /// Localized saved-connection store messages.
    public enum Messages {
        public static var loading: String {
            L10n.string("saved.loading", fallback: "Loading saved connection…")
        }
        // The status card already explains how to pair. Reserve the detail line for saved data and notices.
        public static let noSavedConnection = ""
        public static var savedUnreadable: String {
            L10n.string(
                "saved.unreadable",
                fallback: "Saved connection could not be read. Tap Forget and connect again.")
        }
        public static var savedOrIdentityUnreadable: String {
            L10n.string(
                "saved.or_identity_unreadable",
                fallback: "Saved connection or phone identity could not be read. Tap Forget before pairing again.")
        }
        public static var saveNotConfirmed: String {
            L10n.string("saved.save_not_confirmed", fallback: "Could not confirm saving the connection.")
        }
        public static var forgetting: String {
            L10n.string("saved.forgetting", fallback: "Forgetting saved connection…")
        }
        public static var forgotten: String {
            L10n.string(
                "saved.forgotten",
                fallback: "Saved connection and phone identity forgotten. Your computer may still list this phone; "
                    + "remove it in the desktop app under Phones → Remove phone.")
        }
        public static var forgetNotConfirmed: String {
            L10n.string("saved.forget_not_confirmed", fallback: "Could not confirm removal. Tap Forget again.")
        }
        public static var pairingRefusedUnreadable: String {
            L10n.string(
                "saved.pairing_refused_unreadable",
                fallback: "The saved connection or identity is unreadable. Tap Forget before pairing again.")
        }
        // The three pairing texts are defined once, in MicDropCore's `PairingFailureText`.
        public static var pairingStarted: String { PairingFailureText.connecting }
        public static var pairingCancelling: String { PairingFailureText.cancelling }
        public static var pairingCancelled: String { PairingFailureText.cancelled }
    }

    /// Builds a saved-connection view for a v3 paired record or v2 legacy connection link.
    public static func saved(
        _ link: ConnectionLink, now: Int64,
        formatExpiry: (Int64) -> String = SavedConnectionView.expiryText
    ) -> SavedConnectionView {
        let address = "\(link.endpoint.host.description):\(link.endpoint.port)"
        if link.version.rawValue == 3 {
            let target =
                link.remote.map { L10n.format("saved.remote_via", fallback: "remote via %1$@", $0.displayHost) }
                ?? address
            return SavedConnectionView(
                message: L10n.format(
                    "saved.paired_computer",
                    fallback: "Paired computer: %1$@\nSaved for this phone. Ready to connect.",
                    target),
                available: true, present: true, working: false, paired: true)
        }
        let expired = link.isExpired(now: now)
        let message =
            expired
            ? L10n.format(
                "saved.computer_expired",
                fallback: "Saved computer: %1$@\nLink expired. Paste a new link from the desktop app.",
                address)
            : L10n.format(
                "saved.computer_expires",
                fallback: "Saved computer: %1$@\nLink expires %2$@. Ready to connect.",
                address, formatExpiry(link.expiresAt))
        return SavedConnectionView(
            message: message,
            available: !expired, present: true, working: false)
    }

    /// `DateFormat.getDateTimeInstance(SHORT, SHORT)` equivalent in the user's locale and time zone.
    public static func expiryText(_ unixSeconds: Int64) -> String {
        let formatter = DateFormatter()
        formatter.dateStyle = .short
        formatter.timeStyle = .short
        return formatter.string(from: Date(timeIntervalSince1970: TimeInterval(unixSeconds)))
    }
}
