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
        let detail = available ? "\(reason)\nReconnect still uses the previously saved computer." : reason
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
        message = Messages.saveNotConfirmed
        message +=
            available
            ? " Reconnect still uses the previous entry in this app session."
            : " Connect again to retry."
    }

    /// Verbatim store messages (`SavedConnections.kt`).
    public enum Messages {
        public static let loading = "Loading saved connection…"
        // The status card already explains how to pair. Reserve the detail line for saved data and notices.
        public static let noSavedConnection = ""
        public static let savedUnreadable = "Saved connection could not be read. Tap Forget and connect again."
        public static let savedOrIdentityUnreadable =
            "Saved connection or phone identity could not be read. Tap Forget before pairing again."
        public static let saveNotConfirmed = "Could not confirm saving the connection."
        public static let forgetting = "Forgetting saved connection…"
        public static let forgotten =
            "Saved connection and phone identity forgotten. Your computer may still list this phone; remove it in the desktop app under Phones → Remove phone."
        public static let forgetNotConfirmed = "Could not confirm removal. Tap Forget again."
        public static let pairingRefusedUnreadable =
            "The saved connection or identity is unreadable. Tap Forget before pairing again."
        // The three pairing texts are defined once, in MicDropCore's `PairingFailureText`.
        public static let pairingStarted = PairingFailureText.connecting
        public static let pairingCancelling = PairingFailureText.cancelling
        public static let pairingCancelled = PairingFailureText.cancelled
        static let pairedSuffix = "\nSaved for this phone. Ready to connect."
        static let linkExpired = "Link expired. Paste a new link from the desktop app."
    }

    /// `savedView(text)` (`SavedConnections.kt:55-65`).
    ///
    /// - v3: `Paired Windows: <host>:<port>` or `Paired Windows: remote via <URL host>`, then the
    ///   paired suffix; `available = present = paired = true`, `working = false`.
    /// - v2: `Saved Windows: <host>:<port>\n` + expired text or
    ///   `Link expires <date>. Connect uses the audio options below.`; `available = !expired`,
    ///   `present = true`, `working = false`.
    ///
    /// `formatExpiry` renders Unix seconds as short date + short time (`expiryText(_:)`).
    public static func saved(
        _ link: ConnectionLink, now: Int64,
        formatExpiry: (Int64) -> String = SavedConnectionView.expiryText
    ) -> SavedConnectionView {
        let address = "\(link.endpoint.host.description):\(link.endpoint.port)"
        if link.version.rawValue == 3 {
            let target = link.remote.map { "remote via \($0.displayHost)" } ?? address
            return SavedConnectionView(
                message: "Paired computer: \(target)" + Messages.pairedSuffix,
                available: true, present: true, working: false, paired: true)
        }
        let expired = link.isExpired(now: now)
        let detail =
            expired
            ? Messages.linkExpired
            : "Link expires \(formatExpiry(link.expiresAt)). Ready to connect."
        return SavedConnectionView(
            message: "Saved computer: \(address)\n" + detail,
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
