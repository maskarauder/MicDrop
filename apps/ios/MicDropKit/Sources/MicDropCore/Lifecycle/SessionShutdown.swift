// Teardown ordering helper. Port of `SessionShutdown.complete` (`SessionLifecycle.kt:161-170`, step 7). Synchronous per
// (the worker thread blocks in its own waits).

/// Remote notification precedes native destruction so a normal Stop does not race the host's ICE
/// watchdog; media is always released, even when notification fails.
public enum SessionShutdown {
    /// A canceled connection attempt may never have produced a stream.
    public static func confirmationSuffix(
        hasToken: Bool, pendingCancellation: Bool, acknowledged: Bool, retryRecorded: Bool
    ) -> String {
        guard hasToken else {
            guard pendingCancellation else { return "" }
            return acknowledged
                ? L10n.string(
                    "session.confirm_cancel_acknowledged",
                    fallback: "\nYour computer confirmed the connection attempt was canceled.")
                : L10n.string(
                    "session.confirm_cancel_unconfirmed",
                    fallback: "\nThe connection attempt ended on this phone. Your computer did not confirm.")
        }
        if acknowledged { return ReportText.StopConfirmation.acknowledged.suffix }
        return (retryRecorded ? ReportText.StopConfirmation.retryOnConnect : .watchdog).suffix
    }

    /// Calls `notifyRemote` (any thrown error counts as "not acknowledged"), then always `releaseMedia`.
    /// The caller has already muted local output (`StreamReceiving.close`). Returns the acknowledgment.
    ///
    /// - Parameters:
    ///   - notifyRemote: sends `/stop` or `/cancel-offer` (or nothing) and returns whether Windows
    ///     acknowledged it.
    ///   - releaseMedia: disposes peer, tracks, factory, ADM and routes in the documented order; handles its
    ///     own failures (teardown failure text belongs to the worker).
    public static func complete(notifyRemote: () throws -> Bool, releaseMedia: () -> Void) -> Bool {
        complete(notifyRemote: notifyRemote, releaseMedia: { _ in releaseMedia() })
    }

    /// Hand the receipt to the journal before a native disposal can interrupt cleanup.
    public static func complete(notifyRemote: () throws -> Bool, releaseMedia: (Bool) -> Void) -> Bool {
        var acknowledged = false
        do {
            acknowledged = try notifyRemote()
        } catch {
            acknowledged = false
        }
        releaseMedia(acknowledged)
        return acknowledged
    }
}
