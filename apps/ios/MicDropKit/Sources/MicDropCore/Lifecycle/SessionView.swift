// Published session view. Port of `SessionLifecycle.kt:28-46`.

/// Immutable-by-convention snapshot the controllers publish to the UI and Now Playing.
///
/// Field defaults follow Kotlin `SessionView`; `message` uses the iOS default of (the UI never shows it in the idle
/// state). `outputEnabled`, `outputSelection` and `outputPause` are overlaid by the owning controller in its
/// `shownView()` (`PlaybackService.kt:455-457`), and on iOS `bluetoothRecoveryMs`.
public struct SessionView: Equatable, Sendable {
    /// Default ready message shown before any connection starts.
    public static var readyMessage: String {
        L10n.string(
            "session.ready_message",
            fallback: "Ready. Choose your output in Control Center or with AirPlay.")
    }

    public var phase: SessionPhase
    public var message: String
    public var diagnostics: String?
    /// `"Windows: <host>:<port>"` once the link was parsed, else `""`.
    public var destination: String
    /// Playback used a saved route or resume, a fresh link (false), or has no playback destination (nil).
    /// Used to label setup and output recovery. It carries no link or ticket.
    public internal(set) var savedPlayback: Bool?
    /// Session token of a session that ended with failure; the UI shows a one-shot notice when it changes.
    public var failureId: String?
    public var outputEnabled: Bool
    public var outputSelection: OutputSelection
    public var outputPause: OutputPause?
    /// Transport audio can remain held through a healthy heartbeat, independently of the route.
    public var networkHeld = false
    /// Media Play is checking the saved computer. The ticket stays paused and cancellable
    /// until the check finishes, but a second connection must not start from the app.
    public var playLookupPending = false
    /// Remote-mode network line (`"Network: Wi-Fi"`, …), else `""`.
    public var networkStatus: String
    /// Independent host-side mute/deafen flags reported on `/status`.
    public var hostMuted: Bool
    public var hostDeafened: Bool
    /// iOS: the session's Bluetooth route recovery window (Advanced, `SessionConfiguration.bluetoothRecoveryMs`),
    /// set by the owning controller once it configured a session; nil before, and the pause text then names no time.
    public var bluetoothRecoveryMs: Int64?

    public init(
        phase: SessionPhase = .idle,
        message: String = SessionView.readyMessage,
        diagnostics: String? = nil,
        destination: String = "",
        failureId: String? = nil,
        outputEnabled: Bool = true,
        outputSelection: OutputSelection = OutputSelection(),
        outputPause: OutputPause? = nil,
        networkStatus: String = "",
        hostMuted: Bool = false,
        hostDeafened: Bool = false,
        bluetoothRecoveryMs: Int64? = nil
    ) {
        self.phase = phase
        self.message = message
        self.diagnostics = diagnostics
        self.destination = destination
        self.failureId = failureId
        self.outputEnabled = outputEnabled
        self.outputSelection = outputSelection
        self.outputPause = outputPause
        self.networkStatus = networkStatus
        self.hostMuted = hostMuted
        self.hostDeafened = hostDeafened
        self.bluetoothRecoveryMs = bluetoothRecoveryMs
    }

    /// A worker owns or is finishing the session: CONNECTING, PLAYING, RECOVERING, ROUTE_RECOVERING,
    /// SWITCHING, PAUSING or STOPPING (`SessionLifecycle.kt:33-34`).
    public var active: Bool {
        switch phase {
        case .connecting, .playing, .recovering, .routeRecovering, .switching, .pausing, .stopping:
            return true
        case .idle, .paused, .interrupted, .ended:
            return false
        }
    }

    /// Includes the controller's pending Play before a worker can start.
    public var busy: Bool { active || phase == .interrupted || playLookupPending }

    /// `busy || phase == .paused` (`SessionLifecycle.kt:36`). A retained session keeps its token.
    public var retained: Bool { busy || phase == .paused }

    /// `retained && phase != .stopping` (`SessionLifecycle.kt:37`).
    public var canSetOutput: Bool { retained && phase != .stopping }

    /// A session pause silences playback even with a healthy route. Keep the user's output choice
    /// and any separate route hold intact for resume.
    public var outputPaused: Bool {
        outputEnabled
            && (networkHeld || outputPause != nil || phase == .pausing || phase == .paused || phase == .interrupted)
    }

    /// The user-visible `outputPause` text (status card, output help, Now Playing), with this session's
    /// selected-Bluetooth window when known.
    public var outputPauseDetail: String? {
        guard let outputPause else { return nil }
        // A closing worker no longer probes the route or owns a Bluetooth recovery timer.
        // Keep the underlying hold and speaker protection. A ticket lookup only looks like Connecting.
        if outputPause == .selectedBluetooth || outputPause == .route {
            guard active, phase != .pausing, phase != .stopping, !playLookupPending else { return nil }
        }
        guard let bluetoothRecoveryMs else { return outputPause.localizedDetail }
        return outputPause.localizedDetail(bluetoothRecoveryMs: bluetoothRecoveryMs)
    }

    /// Temporary speaker fallback is offered only on a live default-output session held for Bluetooth
    /// (`SessionLifecycle.kt:42-43`).
    public var canUsePhoneSpeaker: Bool {
        outputEnabled && !outputSelection.explicit && outputPause == .bluetooth
            && (phase == .playing || phase == .recovering)
    }

    /// Android `canFollowAndroidOutput` (`SessionLifecycle.kt:44-45`), iOS name.
    public var canFollowSystemOutput: Bool {
        outputEnabled && outputSelection.kind == .phone && (phase == .playing || phase == .recovering)
    }

    /// The worker publishes periodic diagnostics through `onStatus` with a `" snapshot:"` marker; the UI hides such
    /// messages from the status card (`MainActivity.kt:1330`).
    public var messageIsDiagnosticSnapshot: Bool { message.contains(" snapshot:") }
}
