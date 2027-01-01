// Session lifecycle phase. Port of `SessionLifecycle.kt:3-7`. Not a wire value: raw values are the Swift case names and
// are never sent to the host.

/// Phase of a playback, microphone or duplex session as shown by the app and lock screen.
///
/// `label` is the status-card title (`MainActivity.kt:1311-1325`). The `interrupted` label is the iOS adaptation from
/// ("audio focus" is an Android term). The `routeRecovering` label is route-neutral on iOS: besides headset-microphone
/// recovery (Android's only use, "Restoring selected headset"), it covers the selected Bluetooth output (car audio,
/// hearing aids), the iPhone-speaker repair and default-route probing (`SessionPhase.heartbeat`).
public enum SessionPhase: String, CaseIterable, Sendable {
    case idle
    case connecting
    case playing
    case recovering
    case routeRecovering
    case pausing
    case paused
    case interrupted
    case switching
    case stopping
    case ended

    /// Localized status title for the session phase.
    public var label: String {
        switch self {
        case .idle: return L10n.string("session.phase_idle", fallback: "Ready")
        case .connecting: return L10n.string("session.phase_connecting", fallback: "Connecting")
        case .playing: return L10n.string("session.phase_playing", fallback: "Playing")
        case .recovering: return L10n.string("session.phase_recovering", fallback: "Recovering connection")
        case .routeRecovering:
            return L10n.string("session.phase_route_recovering", fallback: "Restoring selected audio device")
        case .pausing: return L10n.string("session.phase_pausing", fallback: "Pausing")
        case .paused: return L10n.string("session.phase_paused", fallback: "Paused")
        case .interrupted:
            return L10n.string("session.phase_interrupted", fallback: "Waiting for interruption to end")
        case .switching: return L10n.string("session.phase_switching", fallback: "Changing audio device")
        case .stopping: return L10n.string("session.phase_stopping", fallback: "Stopping")
        case .ended: return L10n.string("session.phase_ended", fallback: "Stopped")
        }
    }
}
