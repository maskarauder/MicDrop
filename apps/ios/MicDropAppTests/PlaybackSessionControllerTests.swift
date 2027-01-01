import Foundation
import MicDropCore
import XCTest

@testable import MicDrop

/// `PlaybackSessionController` over a fake worker (parity): the resume hint marks only Play and focus resumes
/// (`PlaybackService.kt:325, 372, 409`), the phone settings binding exposes and applies "Play desktop audio"
/// (`PlaybackService.kt:234-241`) for the session only and, under phone-control rules, switches the session's output
/// live through `setOutputSelection` so later resumes keep working, and automatic route updates never overwrite an
/// output saved for the next connection outside the session (`PlaybackService.kt:246-251`). Creates no audio session,
/// capture or HTTP; the activation never touches `RTCAudioSession` and the stores live in a temporary directory.
final class PlaybackSessionControllerTests: XCTestCase {
    private static let pin = OutputSelection(
        kind: .bluetooth, portType: RouteOutput.PortType.bluetoothA2DP, uid: "test-bluetooth-output")

    private final class Clock: MonotonicClock, @unchecked Sendable {
        let time = Locked<Int64>(1_000)
        func nowMs() -> Int64 { time.value }
        func advance(_ milliseconds: Int64) { time.withLock { $0 += milliseconds } }
    }

    private final class Receiver: StreamReceiving {
        let callbacks: SessionCallbacks
        private(set) var closes: [StopReason] = []
        private(set) var outputEnabled: [Bool] = []
        /// Every output switch forwarded to this worker (`setOutputSelection`, the gated route change).
        private(set) var selections: [OutputSelection] = []
        /// Whether a reported output selection belongs to this worker (`matchesOutputSelection`).
        var outputSelectionMatches = false
        var verifyingOutput = false
        var protectSpeakerOnResume = false
        var networkHeld = false
        init(_ callbacks: SessionCallbacks) { self.callbacks = callbacks }
        func start() {}
        func close(_ reason: StopReason) { closes.append(reason) }
        func setOutputEnabled(_ enabled: Bool) { outputEnabled.append(enabled) }
        func setOutputSelection(_ s: OutputSelection) { selections.append(s) }
        func setOutputFocus(_ p: OutputPause?) {}
        func setMicrophoneMuted(_ muted: Bool) { XCTFail("playback has no microphone") }
        var microphoneMuteRequested: Bool { true }
        func matchesOutputSelection(_ s: OutputSelection) -> Bool { outputSelectionMatches }
        func matchesOutputState(pause: OutputPause?, protectedSpeaker: Bool) -> Bool {
            closes.isEmpty && protectedSpeaker == protectSpeakerOnResume
        }
        func mediaOutputBecomingNoisy() -> Bool { false }
        func outputSwitchPending() -> Bool { verifyingOutput }
        func expireBackgroundSetup() {}
    }

    private final class Made {
        var receivers: [Receiver] = []
        /// Every worker configuration, in Connect order.
        var configurations: [SessionConfiguration] = []
        var store: AudioPreferencesStore?
        var directory: URL?
        var tickets: PausedPlaybackStore?
        var denyBackgroundStart = false
        var duringLookup: (@MainActor () -> Void)?
        var savedLookup: (@MainActor () throws -> String?)?
        var beforeOutputRefreshReturns: (@MainActor () -> Void)?
        var duringActivation: (@MainActor () -> Void)?
        var expireLease: (@MainActor () -> Void)?
        var unavailableOutput: OutputSelection?
        let clock = Clock()
        /// The provider refresh accepts the iPhone speaker pin only while this is true (the playback plan's
        /// `speakerPinnable`); every other output always refreshes.
        var speakerPinnable = true
        var inspector: ReturningRoute?
    }

    /// The live settings of a playback session: "Play desktop audio" and its output, which applies live.
    private static func live(_ enabled: Bool, _ output: OutputSelection = OutputSelection()) -> PhoneLiveSettings {
        PhoneLiveSettings(outputEnabled: enabled, output: output, outputAppliesLive: true)
    }

    private static func pairedLink(host: String = "192.168.1.2") throws -> String {
        try ConnectionLink.paired(
            host: host, port: 8443, hostKey: String(repeating: "ab", count: 32),
            clientKey: String(repeating: "cd", count: 32)
        ).pairedRecord()
    }

    /// A playback controller whose saved connection is `pairedLink()` (so a media-Play lookup matches the ticket),
    /// connected once with a fake worker that is still CONNECTING. `outputEnabled` is the saved "Play desktop audio",
    /// which the Connect passes as the UI does (`MainViewModel.swift:865`).
    @MainActor
    private func connectedController(_ made: Made, outputEnabled: Bool = true) throws -> PlaybackSessionController {
        let controller = try makeController(made, outputEnabled: outputEnabled)
        controller.connect(
            text: try Self.pairedLink(), fastRecovery: true, baseline: nil, reconnect: false,
            outputEnabled: outputEnabled, outputSelection: OutputSelection())
        XCTAssertEqual(made.configurations.count, 1)
        return controller
    }

    /// Reusing the directory with new stores models relaunch without sharing either store's in-memory cache.
    @MainActor
    private func makeController(
        _ made: Made, outputEnabled: Bool = true, savedRecord: String? = nil
    ) throws -> PlaybackSessionController {
        let directory =
            made.directory
            ?? FileManager.default.temporaryDirectory.appendingPathComponent(
                "MicDropTests-\(UUID().uuidString)", isDirectory: true)
        let store = AudioPreferencesStore(directory: directory)
        if made.directory == nil {
            try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
            addTeardownBlock { try? FileManager.default.removeItem(at: directory) }
            made.directory = directory
            store.update { previous in
                var next = previous
                next.outputEnabled = outputEnabled
                return next
            }
        }
        let link = try savedRecord ?? Self.pairedLink()
        made.store = store
        let tickets = PausedPlaybackStore(directory: directory)
        made.tickets = tickets
        let lease = BackgroundExecutionLease.Backend(
            begin: { _, expire in
                made.expireLease = expire
                return 1
            }, end: { _ in made.expireLease = nil })
        var dependencies = PlaybackSessionController.Dependencies(
            arbiter: AudioSessionArbiter(owner: AudioSessionOwner()),
            preferences: store,
            pausedPlayback: tickets,
            controlLog: ControlEventLog(clock: made.clock), clock: made.clock,
            makeReceiver: { configuration, callbacks in
                let receiver = Receiver(callbacks)
                made.receivers.append(receiver)
                made.configurations.append(configuration)
                return receiver
            },
            outputAvailable: { $0 != made.unavailableOutput },
            outputRefresh: { selection in
                made.beforeOutputRefreshReturns?()
                return made.speakerPinnable || selection.kind != .phone ? selection : nil
            },
            loadSavedLink: {
                made.duringLookup?()
                if let lookup = made.savedLookup { return try lookup() }
                return link
            }, rememberLink: { _ in },
            makeLease: { name, onExpire in BackgroundExecutionLease(name: name, backend: lease, onExpire: onExpire) },
            prepareAudio: { plan, completion in
                made.duringActivation?()
                if made.denyBackgroundStart {
                    completion(.failure(.init(kind: .backgroundStart, code: nil)))
                    return
                }
                completion(.success(AudioSessionArbiter.Activation(id: .max, plan: plan)))
            },
            advancedAudio: { AdvancedAudioPreferences() })
        if let inspector = made.inspector {
            let routes = inspector.routes
            dependencies.outputAvailable = { routes.available($0) }
            dependencies.outputRefresh = { routes.refresh($0) }
            dependencies.bluetoothMediaInRoute = { inspector.bluetoothMediaInRoute }
            dependencies.bluetoothMediaGeneration = { inspector.bluetoothGeneration }
        }
        return PlaybackSessionController(dependencies: dependencies)
    }

    /// The newest worker, after it reported PLAYING (the session is resumable from here).
    @MainActor
    private func playing(_ made: Made) throws -> Receiver {
        let receiver = try XCTUnwrap(made.receivers.last)
        receiver.callbacks.onPhase(.playing)
        return receiver
    }

    /// Pause, and the worker's end after its `/stop user_pause`.
    @MainActor
    private func pauseAndEnd(_ controller: PlaybackSessionController, _ receiver: Receiver) {
        controller.pause()
        XCTAssertEqual(controller.view.phase, .pausing)
        receiver.callbacks.onEnded(StreamEnd(reason: .pause, message: "Paused."))
        XCTAssertEqual(controller.view.phase, .paused)
    }

    /// The media-Play lookup is a main-actor `Task`: run the main queue until `condition` holds.
    @MainActor
    private func waitUntil(_ condition: () -> Bool, file: StaticString = #filePath, line: UInt = #line) {
        let deadline = Date().addingTimeInterval(5)
        while !condition() && Date() < deadline {
            RunLoop.main.run(until: Date().addingTimeInterval(0.01))
        }
        XCTAssertTrue(condition(), "timed out", file: file, line: line)
    }

    /// A paused card has no active audio session. Losing wired headphones during the pause,
    /// the saved-link lookup or activation must still hold playback on the built-in speaker.
    @MainActor
    func testUnplugWhilePausedOrResumingProtectsDefaultPlayback() throws {
        enum Loss: CaseIterable { case none, paused, afterFocusLoss, lookup, activating, speakerChosenAfterLoss }
        for loss in Loss.allCases {
            let made = Made()
            let controller = try connectedController(made)
            let worker = try playing(made)
            if loss == .afterFocusLoss {
                controller.interruptionBegan()
                worker.callbacks.onEnded(StreamEnd(reason: .focusTransient, message: "Paused."))
                controller.interruptionEnded(shouldResume: false)
            } else {
                pauseAndEnd(controller, worker)
            }
            XCTAssertEqual(controller.view.phase, .paused)
            switch loss {
            case .none: break
            case .lookup:
                made.duringLookup = { [weak controller] in controller?.outputDeviceUnavailable() }
            case .activating:
                made.duringActivation = { [weak controller] in controller?.outputDeviceUnavailable() }
            case .paused, .afterFocusLoss, .speakerChosenAfterLoss:
                controller.outputDeviceUnavailable()
                if loss == .speakerChosenAfterLoss { XCTAssertTrue(controller.setOutputSelection(.restored(.phone))) }
            }
            XCTAssertEqual(made.configurations.count, 1)
            controller.playFromMediaControls()
            waitUntil { made.configurations.count == 2 }
            let resumed = try XCTUnwrap(made.configurations.last)
            XCTAssertEqual(resumed.resume, .manual)
            XCTAssertTrue(resumed.initiallyOutputEnabled)
            XCTAssertEqual(resumed.outputSelection.kind, loss == .speakerChosenAfterLoss ? .phone : .default)
            let shouldHold = loss != .none && loss != .speakerChosenAfterLoss
            XCTAssertEqual(resumed.protectedDefaultSpeaker, shouldHold, "\(loss)")
            let policy = DefaultOutputPolicy(resumed.outputSelection, protectedSpeaker: resumed.protectedDefaultSpeaker)
            policy.observe([.phone])
            XCTAssertEqual(policy.held, shouldHold, "\(loss)")
            policy.observe([.wired])
            XCTAssertFalse(policy.held)
            controller.stop()
        }
    }

    /// The paused card also offers Reconnect in the app. It starts a fresh transport without a resume hint,
    /// but reconnecting to that same saved computer must honor the unplug just like media Play.
    @MainActor
    func testPausedUnplugProtectsDefaultOutputOnSameComputerReconnectOnly() throws {
        enum Action: CaseIterable { case reconnect, chooseSpeaker, stopFirst, newConnect, differentComputer }
        for action in Action.allCases {
            let made = Made()
            let controller = try connectedController(made)
            pauseAndEnd(controller, try playing(made))
            controller.outputDeviceUnavailable()
            var link = try Self.pairedLink()
            switch action {
            case .chooseSpeaker: XCTAssertTrue(controller.setOutputSelection(.restored(.phone)))
            case .stopFirst: controller.stop()
            case .differentComputer:
                link = try ConnectionLink.paired(
                    host: "192.168.1.3", port: 8443, hostKey: String(repeating: "ef", count: 32),
                    clientKey: String(repeating: "cd", count: 32)
                ).pairedRecord()
            case .reconnect, .newConnect: break
            }
            controller.connect(
                text: link, fastRecovery: true, baseline: nil, reconnect: action != .newConnect,
                outputEnabled: true, outputSelection: controller.view.outputSelection)
            XCTAssertEqual(made.configurations.count, 2, "\(action)")
            let next = try XCTUnwrap(made.configurations.last)
            XCTAssertNil(next.resume)
            XCTAssertTrue(next.initiallyOutputEnabled)
            XCTAssertEqual(next.outputSelection.kind, action == .chooseSpeaker ? .phone : .default)
            let policy = DefaultOutputPolicy(next.outputSelection, protectedSpeaker: next.protectedDefaultSpeaker)
            policy.observe([.phone])
            XCTAssertEqual(policy.held, action == .reconnect, "\(action)")
            policy.observe([.wired])
            XCTAssertFalse(policy.held)
            controller.stop()
        }
    }

    /// A global route event cannot establish loss of a paused session's selected device.
    @MainActor
    func testUnplugWhilePausedPreservesAnExplicitOutputAndThePlayTicket() throws {
        let made = Made()
        let controller = try connectedController(made)
        let worker = try playing(made)
        XCTAssertTrue(controller.setOutputSelection(Self.pin))
        pauseAndEnd(controller, worker)
        controller.outputDeviceUnavailable()
        XCTAssertEqual(controller.view.phase, .paused)
        made.duringActivation = { [weak controller] in controller?.outputDeviceUnavailable() }
        controller.playFromMediaControls()
        waitUntil { made.configurations.count == 2 }
        XCTAssertEqual(made.configurations.last?.outputSelection, Self.pin)
        XCTAssertEqual(made.configurations.last?.protectedDefaultSpeaker, false)
        controller.stop()
    }

    @MainActor
    func testRouteChangeDuringPauseOrFocusResumeKeepsTheSelectedOutput() throws {
        enum Loss: CaseIterable { case pausing, interrupting, interrupted, activating }
        for loss in Loss.allCases {
            for output in [Self.pin, .default, .fallbackSpeaker()] {
                let made = Made()
                let controller = try connectedController(made)
                defer { controller.stop() }
                let worker = try playing(made)
                XCTAssertTrue(controller.setOutputSelection(output))
                let ticket = try XCTUnwrap(made.tickets?.ticket())
                if loss == .pausing {
                    controller.pause()
                    controller.outputDeviceUnavailable()
                    XCTAssertEqual(made.tickets?.ticket()?.id, ticket.id)
                    controller.playFromMediaControls()
                    worker.callbacks.onEnded(StreamEnd(reason: .pause, message: "Paused."))
                } else {
                    controller.interruptionBegan()
                    if loss == .interrupting { controller.outputDeviceUnavailable() }
                    worker.callbacks.onEnded(StreamEnd(reason: .focusTransient, message: "Paused."))
                    if loss == .interrupted { controller.outputDeviceUnavailable() }
                    if loss == .activating {
                        made.duringActivation = { [weak controller] in controller?.outputDeviceUnavailable() }
                    }
                    XCTAssertEqual(made.tickets?.ticket()?.id, ticket.id, "\(loss)")
                    controller.interruptionEnded(shouldResume: true)
                }
                XCTAssertEqual(made.configurations.count, 2, "\(loss)")
                let next = try XCTUnwrap(made.configurations.last)
                XCTAssertEqual(next.resume, loss == .pausing ? .manual : .focusRegain, "\(loss)")
                XCTAssertEqual(next.outputSelection, output, "\(loss)")
                XCTAssertEqual(next.protectedDefaultSpeaker, !output.explicit, "\(loss)")
            }
        }
    }

    @MainActor
    func testInterruptedBluetoothRecoveryStopsAdvertisingTheOldWaitOnTheMediaCard() throws {
        let made = Made()
        let controller = try connectedController(made)
        defer { controller.stop() }
        let worker = try playing(made)
        XCTAssertTrue(controller.setOutputSelection(Self.pin))
        worker.callbacks.onOutputState(.selectedBluetooth, false)
        worker.callbacks.onPhase(.routeRecovering)
        func card() throws -> NowPlayingPublisher.Card {
            try XCTUnwrap(NowPlayingPublisher.playbackCard(controller.nowPlayingState))
        }
        let wait = try XCTUnwrap(controller.view.outputPauseDetail)
        XCTAssertEqual(try card().artist, wait)
        controller.setOutputEnabled(false)
        XCTAssertEqual(try card().artist, "Play desktop audio is off")
        XCTAssertEqual(try card().album, SessionPhase.routeRecovering.label)
        XCTAssertEqual(try card().rate, 1)
        controller.setOutputEnabled(true)
        XCTAssertEqual(try card().artist, wait)
        controller.interruptionBegan()
        XCTAssertEqual(controller.view.phase, .pausing)
        XCTAssertEqual(try card().artist, NowPlayingPublisher.defaultArtist)
        worker.callbacks.onEnded(StreamEnd(reason: .focusTransient, message: "Paused."))
        XCTAssertEqual(controller.view.phase, .interrupted)
        XCTAssertEqual(try card().artist, NowPlayingPublisher.defaultArtist)
        controller.setOutputEnabled(false)
        XCTAssertEqual(try card().artist, NowPlayingPublisher.defaultArtist)
        XCTAssertEqual(try card().album, SessionPhase.interrupted.label)
        controller.setOutputEnabled(true)
        controller.toggleFromMediaControls()
        XCTAssertEqual(controller.view.phase, .paused)
        XCTAssertEqual(try card().artist, NowPlayingPublisher.defaultArtist)
        XCTAssertEqual(try card().rate, 0)
        controller.interruptionEnded(shouldResume: true)
        XCTAssertEqual(made.configurations.count, 1)
        controller.playFromMediaControls()
        XCTAssertTrue(controller.view.playLookupPending)
        XCTAssertEqual(try card().artist, NowPlayingPublisher.defaultArtist)
        waitUntil { made.configurations.count == 2 }
        XCTAssertEqual(made.configurations.last?.outputSelection, Self.pin)
        let next = try playing(made)
        next.callbacks.onOutputState(.selectedBluetooth, false)
        XCTAssertEqual(try card().artist, wait)
    }

    @MainActor
    func testUnhandledRouteLossStillStopsTheLivePinnedWorker() throws {
        let made = Made()
        let controller = try connectedController(made)
        let worker = try playing(made)
        XCTAssertTrue(controller.setOutputSelection(Self.pin))
        controller.outputDeviceUnavailable()
        XCTAssertEqual(worker.closes, [.output])
        XCTAssertEqual(controller.view.phase, .stopping)
        XCTAssertNil(made.tickets?.ticket())
        worker.callbacks.onEnded(StreamEnd(reason: .output, message: StopReason.output.message))
        XCTAssertEqual(controller.view.phase, .ended)
    }

    @MainActor
    func testMissingSelectedOutputStillBlocksFocusResume() throws {
        let made = Made()
        let controller = try connectedController(made)
        let worker = try playing(made)
        XCTAssertTrue(controller.setOutputSelection(Self.pin))
        controller.interruptionBegan()
        worker.callbacks.onEnded(StreamEnd(reason: .focusTransient, message: "Paused."))
        made.unavailableOutput = Self.pin
        controller.outputDeviceUnavailable()
        controller.interruptionEnded(shouldResume: true)
        XCTAssertEqual(made.configurations.count, 1)
        XCTAssertEqual(controller.view.phase, .ended)
        XCTAssertEqual(controller.view.message, SessionLifecycle.Messages.outputReselect)
        XCTAssertNil(made.tickets?.ticket())
    }

    #if DEBUG
        @MainActor
        func testNewMediaPlayFailureOutranksTheScanUntilAnotherScanArrives() throws {
            let made = Made()
            let controller = try connectedController(made)
            defer { controller.stop() }
            let worker = try playing(made)
            XCTAssertTrue(controller.setOutputSelection(Self.pin))
            pauseAndEnd(controller, worker)
            var deps = ScreenshotEnvironment(
                launch: ScreenshotLaunch(scene: .diagnostics, readyFileName: nil)
            ).dependencies
            deps.playback = controller
            let screen = MainViewModel(dependencies: deps)
            screen.scenePhaseChanged(.active)
            func scan() {
                screen.scanTapped()
                XCTAssertTrue(screen.scannerPresented)
                screen.scannerFinished(.decoded("not a pairing code"))
                screen.scannerDismissed()
                XCTAssertEqual(screen.render.statusTitle, Strings.scanInvalidTitle)
                XCTAssertFalse(screen.render.connectEnabled)
            }
            scan()
            controller.playFromMediaControls()
            screen.pauseTapped()
            XCTAssertEqual(controller.view.phase, .paused)
            XCTAssertEqual(screen.render.statusTitle, Strings.scanInvalidTitle)

            // This preflight fails before a new connecting view is published.
            made.unavailableOutput = Self.pin
            controller.playFromMediaControls()
            waitUntil { controller.view.phase == .ended }
            XCTAssertEqual(controller.view.message, SessionLifecycle.Messages.outputReselect)
            XCTAssertEqual(screen.render.statusText, controller.view.message)
            XCTAssertEqual(screen.scanPreview, .rejected)
            XCTAssertEqual(screen.render.connectionSummary, Strings.scanInvalidTitle)
            XCTAssertFalse(screen.render.connectEnabled)
            XCTAssertEqual(made.receivers.count, 1)

            scan()
            screen.derive()
            XCTAssertEqual(screen.render.statusTitle, Strings.scanInvalidTitle)
            screen.clearScannedInvitation()
            XCTAssertEqual(screen.render.statusText, controller.view.message)
            XCTAssertEqual(screen.render.connectLabel, Strings.reconnect)
        }

        @MainActor
        func testRestoredPauseDoesNotPromisePlaybackAtADifferentSavedAddress() throws {
            for moved in [false, true] {
                var deps = ScreenshotEnvironment(
                    launch: ScreenshotLaunch(scene: .diagnostics, readyFileName: nil)
                ).dependencies
                let saved = try XCTUnwrap(deps.saved.connection())
                let link = try ConnectionLink.parse(saved)
                let found = DiscoveredHost(
                    host: moved ? "192.168.1.43" : ScreenshotEnvironment.hostAddress,
                    port: ScreenshotEnvironment.hostPort, keyHint: ScreenshotEnvironment.hostKey)
                let played = try found.connection(for: link).pairedRecord()
                let made = Made()
                // The fake's rememberLink does nothing. The pause ticket is written, but the
                // saved computer retains its earlier address if the discovery write failed.
                do {
                    let original = try makeController(made, savedRecord: saved)
                    original.connect(
                        text: played, fastRecovery: true, baseline: nil, reconnect: true,
                        outputEnabled: true, outputSelection: OutputSelection())
                    pauseAndEnd(original, try playing(made))
                }
                let restored = try makeController(made, savedRecord: saved)
                defer { restored.stop() }
                let ticket = try XCTUnwrap(made.tickets?.ticket())
                XCTAssertTrue(ticket.matches(played))
                XCTAssertEqual(ticket.matches(saved), !moved)
                deps.playback = restored
                let screen = MainViewModel(dependencies: deps, toasts: ToastCenter(announce: { _ in }))
                screen.scenePhaseChanged(.active)
                XCTAssertEqual(restored.view.phase, .paused)
                XCTAssertEqual(restored.view.message, SessionLifecycle.Messages.paused)
                XCTAssertEqual(made.tickets?.ticket(), ticket)
                XCTAssertEqual(made.receivers.count, 1, "Restoring a paused card must not start playback")
                XCTAssertTrue(screen.render.connectEnabled)
                XCTAssertEqual(screen.render.connectLabel, Strings.reconnect)
                if moved {
                    let hint = screen.render.statusText
                    XCTAssertEqual(hint, "Paused. The saved connection differs from this session.")
                    XCTAssertFalse(
                        hint.contains("Play in the media controls") || hint.contains("Play reconnects"),
                        "Play cannot resume the moved address")
                    XCTAssertFalse(hint.contains("Tap \(Strings.reconnect)"), "Reconnect targets the old address")
                    XCTAssertFalse(hint.contains(Strings.findWindows))
                } else {
                    XCTAssertEqual(screen.render.statusText, Strings.statusPausedReconnect)
                }
                restored.playFromMediaControls()
                XCTAssertTrue(screen.render.statusText.contains("Checking the saved computer"))
                waitUntil { !restored.view.playLookupPending }
                if moved {
                    XCTAssertEqual(restored.view.phase, .ended)
                    XCTAssertEqual(made.receivers.count, 1, "Play must not substitute the old address")
                    XCTAssertEqual(
                        screen.render.statusText,
                        "Playback could not resume. The saved connection differs from this session. "
                            + "Check the computer address before reconnecting.")
                    screen.connectTapped()
                }
                XCTAssertEqual(made.receivers.count, 2)
                let next = try XCTUnwrap(made.configurations.last)
                XCTAssertTrue(next.linkText == saved)
                XCTAssertEqual(next.resume, moved ? nil : .manual)
            }
        }

        @MainActor
        private final class LoadingStore: SavedConnectionStoring {
            var view = SavedConnectionView() {
                didSet { observer?(view) }
            }
            var record: String?
            private(set) var reads = 0
            private var observer: ((SavedConnectionView) -> Void)?

            func observe(_ observer: @escaping (SavedConnectionView) -> Void) -> ObservationToken {
                self.observer = observer
                observer(view)
                return ObservationToken { [weak self] in self?.observer = nil }
            }

            func connection() -> String? {
                reads += 1
                return record
            }
            func pair(_ text: String, label: String) throws -> Int64? { nil }
            func cancelPairing() {}
            func dismissPairingFailure() {}
            func forget() {}
            func updateAddress(host: String, port: Int) throws {}
        }

        @MainActor
        func testLivePauseAfterFailedSaveChecksTheComputerEvenAfterRetainedLinkResumes() throws {
            enum Resume: CaseIterable { case none, interruption, queuedPlay }
            for resume in Resume.allCases {
                let previous = try Self.pairedLink(host: "192.168.1.3")
                let played = try Self.pairedLink()
                let saved = LoadingStore()
                saved.record = previous
                saved.view = .saved(try ConnectionLink.parse(previous), now: 0)
                let made = Made()
                let controller = try makeController(made, savedRecord: previous)
                defer { controller.stop() }
                var deps = ScreenshotEnvironment(
                    launch: ScreenshotLaunch(scene: .diagnostics, readyFileName: nil)
                ).dependencies
                deps.playback = controller
                deps.saved = saved
                let screen = MainViewModel(dependencies: deps, toasts: ToastCenter(announce: { _ in }))
                screen.scenePhaseChanged(.active)
                controller.connect(
                    text: played, fastRecovery: true, baseline: nil, reconnect: false,
                    outputEnabled: true, outputSelection: OutputSelection())
                var worker = try playing(made)
                if resume != .none {
                    saved.view.saveFailed()
                    // Both paths keep the live link and set reconnect on the new worker.
                    if resume == .interruption {
                        controller.interruptionBegan()
                        worker.callbacks.onEnded(StreamEnd(reason: .focusTransient, message: "Paused."))
                        controller.interruptionEnded(shouldResume: true)
                    } else {
                        controller.pause()
                        controller.playFromMediaControls()
                        worker.callbacks.onEnded(StreamEnd(reason: .pause, message: "Paused."))
                    }
                    XCTAssertEqual(made.receivers.count, 2)
                    XCTAssertTrue(made.configurations.last?.linkText == played)
                    worker = try playing(made)
                }

                saved.view.working = true
                let receipt = "\nWindows acknowledged Stop."
                if resume == .interruption {
                    controller.interruptionBegan()
                    worker.callbacks.onEnded(StreamEnd(reason: .focusTransient, message: "Paused." + receipt))
                    controller.interruptionEnded(shouldResume: false)
                } else {
                    controller.pause()
                    worker.callbacks.onEnded(StreamEnd(reason: .pause, message: "Paused." + receipt))
                }
                XCTAssertEqual(controller.view.phase, .paused)
                XCTAssertTrue(screen.render.statusText.hasSuffix(Strings.statusPausedShort + receipt))
                saved.view.saveFailed()
                XCTAssertTrue(screen.render.connectEnabled)
                XCTAssertEqual(screen.render.connectLabel, Strings.reconnect)
                let hint = Strings.statusPausedDifferentConnection + receipt
                XCTAssertTrue(screen.render.statusText.hasSuffix(hint), "\(resume)")
                let reads = saved.reads
                controller.playFromMediaControls()
                XCTAssertEqual(screen.render.statusText, Strings.statusCheckingSaved)
                XCTAssertEqual(saved.reads, reads)
                controller.pause()
                XCTAssertTrue(screen.render.statusText.hasSuffix(hint))
                XCTAssertEqual(made.receivers.count, resume == .none ? 1 : 2)
            }
        }

        @MainActor
        func testLivePauseOffersPlayOnlyWithAMatchingTicketAndLoadedPairing() throws {
            let made = Made()
            let controller = try connectedController(made)
            defer { controller.stop() }
            let saved = LoadingStore()
            var deps = ScreenshotEnvironment(
                launch: ScreenshotLaunch(scene: .connection, readyFileName: nil)
            ).dependencies
            deps.playback = controller
            deps.saved = saved
            let screen = MainViewModel(dependencies: deps, toasts: ToastCenter(announce: { _ in }))
            screen.scenePhaseChanged(.active)
            pauseAndEnd(controller, try playing(made))
            for available in [false, true] {
                // An expired or still available legacy link can publish from connection().
                saved.view = SavedConnectionView(available: available, present: true, working: false)
                XCTAssertTrue(screen.render.statusText.hasSuffix(Strings.statusPausedShort))
                XCTAssertEqual(screen.render.connectEnabled, available)
            }
            saved.view = SavedConnectionView(working: false)
            XCTAssertTrue(screen.render.statusText.hasSuffix(Strings.statusPausedShort))
            XCTAssertEqual(saved.reads, 0)
            let record = try Self.pairedLink()
            saved.record = record
            let confirmed = SavedConnectionView.saved(try ConnectionLink.parse(record), now: 0)
            saved.view = confirmed
            XCTAssertTrue(screen.render.statusText.hasSuffix(Strings.statusPausedReconnect))
            let tickets = try XCTUnwrap(made.tickets)
            tickets.save(ResumeTicket(id: "replacement", link: record, fast: true))
            saved.view = confirmed
            XCTAssertTrue(screen.render.statusText.hasSuffix(Strings.statusPausedShort))
            tickets.clear()
            saved.view = confirmed
            XCTAssertTrue(screen.render.statusText.hasSuffix(Strings.statusPausedShort))
            XCTAssertEqual(saved.reads, 1)
            XCTAssertEqual(made.receivers.count, 1)
        }

        @MainActor
        func testRestoredPauseWaitsForTheLoadedPairingAndNeverRevivesAReleasedTicket() throws {
            let made = Made()
            let original = try connectedController(made)
            pauseAndEnd(original, try playing(made))
            original.outputDeviceUnavailable()
            let restored = try makeController(made)
            let tickets = try XCTUnwrap(made.tickets)
            let ticket = try XCTUnwrap(tickets.ticket())
            XCTAssertTrue(ticket.protectDefaultSpeaker)
            let saved = LoadingStore()
            var deps = ScreenshotEnvironment(
                launch: ScreenshotLaunch(scene: .connection, readyFileName: nil)
            ).dependencies
            deps.playback = restored
            deps.saved = saved
            let screen = MainViewModel(dependencies: deps, toasts: ToastCenter(announce: { _ in }))
            screen.scenePhaseChanged(.active)
            XCTAssertEqual(screen.render.statusText, "Paused.")
            XCTAssertEqual(saved.reads, 0)
            // An unpaired legacy link can publish an expiry synchronously from connection().
            saved.view = SavedConnectionView(message: "Saved link", available: true, present: true, working: false)
            XCTAssertEqual(screen.render.statusText, "Paused.")
            XCTAssertEqual(saved.reads, 0)
            let link = try ConnectionLink.parse(Self.pairedLink())
            let other = link.withEndpoint(try LANEndpoint(host: "192.168.1.3", port: 8443))
            saved.record = try other.pairedRecord()
            saved.view = .saved(other, now: 0)
            XCTAssertEqual(screen.render.statusText, "Paused. The saved connection differs from this session.")
            screen.derive()
            XCTAssertEqual(saved.reads, 1, "Rendering does not query the saved connection")
            saved.record = try link.pairedRecord()
            saved.view = .saved(link, now: 0)
            XCTAssertEqual(screen.render.statusText, Strings.statusPausedReconnect)
            XCTAssertEqual(tickets.ticket(), ticket)
            let replacement = ResumeTicket(id: "replacement", link: try link.pairedRecord(), fast: true)
            tickets.save(replacement)
            saved.view = .saved(other, now: 0)
            XCTAssertEqual(screen.render.statusText, "Paused.")
            XCTAssertEqual(tickets.ticket(), replacement)
            tickets.clear()
            saved.view = .saved(other, now: 0)
            XCTAssertEqual(screen.render.statusText, "Paused.")
            XCTAssertEqual(saved.reads, 2)
            XCTAssertNil(tickets.ticket())
            screen.stopTapped()
            saved.view = .saved(link, now: 0)
            XCTAssertEqual(restored.view.phase, .ended)
            XCTAssertFalse(screen.render.statusText.contains("Paused"))
            XCTAssertEqual(made.receivers.count, 1)
        }
    #endif

    @MainActor
    func testRestoredCardProtectsTheSpeakerOnPlayAndSamePCReconnect() throws {
        enum Evidence: CaseIterable { case none, unpluggedDuringPause, firstRoute, playing, interrupted, speakerChosen }
        for evidence in Evidence.allCases {
            for reconnect in [false, true] {
                let made = Made()
                let original = try connectedController(made)
                let worker = try XCTUnwrap(made.receivers.last)
                worker.protectSpeakerOnResume = evidence == .firstRoute
                worker.callbacks.onPhase(.playing)
                switch evidence {
                case .firstRoute: break
                case .playing:
                    worker.protectSpeakerOnResume = true
                    worker.callbacks.onOutputState(nil, true)
                case .interrupted:
                    original.interruptionBegan()
                    worker.callbacks.onEnded(StreamEnd(reason: .focusTransient, message: "Paused."))
                    original.outputDeviceUnavailable()
                case .none, .unpluggedDuringPause, .speakerChosen:
                    pauseAndEnd(original, worker)
                    if evidence != .none { original.outputDeviceUnavailable() }
                    if evidence == .speakerChosen {
                        XCTAssertTrue(original.setOutputSelection(.restored(.phone)))
                        XCTAssertTrue(original.setOutputSelection(OutputSelection()))
                    }
                }
                let restored = try makeController(made)
                XCTAssertEqual(restored.view.phase, .paused)
                XCTAssertEqual(made.configurations.count, 1, "launch must not start playback")
                if reconnect {
                    restored.connect(
                        text: try Self.pairedLink(), fastRecovery: true, baseline: nil, reconnect: true,
                        outputEnabled: true, outputSelection: restored.view.outputSelection)
                } else {
                    restored.playFromMediaControls()
                    waitUntil { made.configurations.count == 2 }
                }
                let next = try XCTUnwrap(made.configurations.last)
                XCTAssertEqual(next.resume, reconnect ? nil : .manual)
                let policy = DefaultOutputPolicy(next.outputSelection, protectedSpeaker: next.protectedDefaultSpeaker)
                policy.observe([.phone])
                XCTAssertEqual(policy.held, evidence != .none && evidence != .speakerChosen, "\(evidence) \(reconnect)")
                policy.observe([.wired])
                XCTAssertFalse(policy.held)
                restored.stop()
            }
        }
    }

    private final class ReturningRoute: AudioRouteInspecting, @unchecked Sendable {
        var bluetoothGeneration: UInt64 = 0
        var port = RouteOutput.PortType.builtInSpeaker
        @MainActor var routes: OutputChoices {
            OutputChoices(inspector: self, pinContext: { .init(plan: .playback(), input: nil) })
        }
        var speakerOverrideSupported: Bool { false }
        func currentOutputs() -> [RouteOutputInfo] {
            [RouteOutputInfo(output: RouteOutput(portType: port, uid: "test"), name: "", channels: 2)]
        }
        func overrideToSpeaker() throws { XCTFail("playback never overrides the route") }
        func clearSpeakerOverride() throws { XCTFail("no override") }
    }

    #if DEBUG
        @MainActor
        func testLiveOutputPickerWarningYieldsToWindowsChoice() throws {
            let inspector = ReturningRoute()
            let made = Made()
            made.inspector = inspector
            let controller = try connectedController(made)
            defer { controller.stop() }
            let binding = try XCTUnwrap(made.configurations.last?.phoneControl)
            var deps = ScreenshotEnvironment(
                launch: ScreenshotLaunch(scene: .diagnostics, readyFileName: nil)
            ).dependencies
            deps.playback = controller
            deps.outputs = inspector.routes
            var routeChanged: (@MainActor (MainViewAudioEvent) -> Void)?
            deps.subscribeAudioEvents = { callback in
                routeChanged = callback
                return ObservationToken {}
            }
            let screen = MainViewModel(dependencies: deps, toasts: ToastCenter(announce: { _ in }))
            screen.scenePhaseChanged(.active)
            let worker = try playing(made)
            worker.callbacks.onOutputState(nil, false)

            // The picker stays open while iOS moves from the speaker to a headset.
            screen.outputDeviceTapped()
            let speaker = try XCTUnwrap(screen.outputChoicesDialog?.first { $0.selection.kind == .phone })
            inspector.port = RouteOutput.PortType.bluetoothA2DP
            routeChanged?(.routeChanged(oldDeviceUnavailable: false))
            screen.chooseOutput(speaker)
            XCTAssertTrue(screen.render.statusText.contains(Strings.outputReselect))
            XCTAssertThrowsError(try binding.applyOutput(speaker.selection))
            binding.changed()
            XCTAssertTrue(screen.render.statusText.contains(Strings.outputReselect))

            // Neither a route notification nor another phone settings snapshot proves a new pick.
            inspector.port = RouteOutput.PortType.builtInSpeaker
            routeChanged?(.routeChanged(oldDeviceUnavailable: true))
            binding.changed()
            XCTAssertTrue(screen.render.statusText.contains(Strings.outputReselect))
            inspector.port = RouteOutput.PortType.bluetoothA2DP
            routeChanged?(.routeChanged(oldDeviceUnavailable: false))
            worker.callbacks.onHostAudioState(false, true)
            XCTAssertEqual(screen.render.statusTitle, Strings.statusDeviceAttention)
            XCTAssertFalse(screen.render.statusText.contains(Strings.undeafenHint))

            let headset = try XCTUnwrap(inspector.routes.choices().first { $0.selection.kind == .bluetooth })
            worker.verifyingOutput = true
            try binding.applyOutput(headset.selection)
            XCTAssertEqual(worker.selections, [headset.selection])
            XCTAssertFalse(screen.render.statusText.contains(Strings.outputReselect))
            XCTAssertTrue(screen.render.statusText.contains(OutputPause.route.detail))
            XCTAssertFalse(screen.render.statusText.contains(Strings.undeafenHint))
            worker.verifyingOutput = false
            worker.callbacks.onOutputState(nil, false)
            XCTAssertEqual(screen.render.statusTitle, Strings.statusConnected)
            XCTAssertTrue(screen.render.statusText.contains(Strings.undeafenHint))
            XCTAssertEqual(made.configurations.count, 1)

            // A second stale pick must not mask a later failure of this stream.
            screen.outputDeviceTapped()
            let oldHeadset = try XCTUnwrap(screen.outputChoicesDialog?.first { $0.selection == headset.selection })
            inspector.port = RouteOutput.PortType.builtInSpeaker
            routeChanged?(.routeChanged(oldDeviceUnavailable: true))
            screen.chooseOutput(oldHeadset)
            XCTAssertTrue(screen.render.statusText.contains(Strings.outputReselect))
            let failure = StopReason.failure.message
            worker.callbacks.onEnded(StreamEnd(reason: .failure, message: failure))
            XCTAssertEqual(controller.view.phase, .ended)
            XCTAssertEqual(screen.render.statusText, failure)
        }

        @MainActor
        func testLiveOutputPickerWarningYieldsToWindowsChoiceOfDefault() throws {
            for automaticReturn in [false, true] {
                let inspector = ReturningRoute()
                let made = Made()
                made.inspector = inspector
                let controller = try connectedController(made)
                defer { controller.stop() }
                let binding = try XCTUnwrap(made.configurations.last?.phoneControl)
                var deps = ScreenshotEnvironment(
                    launch: ScreenshotLaunch(scene: .diagnostics, readyFileName: nil)
                ).dependencies
                deps.playback = controller
                deps.outputs = inspector.routes
                let screen = MainViewModel(dependencies: deps, toasts: ToastCenter(announce: { _ in }))
                screen.scenePhaseChanged(.active)
                let worker = try playing(made)
                worker.protectSpeakerOnResume = true
                worker.callbacks.onOutputState(.bluetooth, true)
                screen.statusOutputActionTapped()
                XCTAssertEqual(controller.view.outputSelection, .fallbackSpeaker())
                worker.protectSpeakerOnResume = false
                worker.callbacks.onOutputState(nil, false)

                // A stale pick fails while the temporary speaker is still selected.
                screen.outputDeviceTapped()
                let speaker = try XCTUnwrap(screen.outputChoicesDialog?.first { $0.selection.kind == .phone })
                inspector.port = RouteOutput.PortType.bluetoothA2DP
                screen.chooseOutput(speaker)
                XCTAssertTrue(screen.render.statusText.contains(Strings.outputReselect))
                if automaticReturn {
                    worker.outputSelectionMatches = true
                    worker.protectSpeakerOnResume = true
                    worker.callbacks.onOutputSelection(.default)
                    worker.callbacks.onOutputState(nil, true)
                    XCTAssertEqual(controller.view.outputSelection, .default)
                }
                binding.changed()
                XCTAssertTrue(screen.render.statusText.contains(Strings.outputReselect))

                // Windows may request system routing directly or reaffirm it after the automatic return.
                try binding.applyOutput(.default)
                XCTAssertEqual(worker.selections, [.fallbackSpeaker(), .default])
                XCTAssertFalse(screen.render.statusText.contains(Strings.outputReselect))
                binding.changed()
                XCTAssertFalse(screen.render.statusText.contains(Strings.outputReselect))
            }
        }

        @MainActor
        func testBluetoothReturnAfterPauseUsesSystemOutputOnTheNextStart() throws {
            enum Action: CaseIterable {
                case play, reconnect, focus, muted, permanentPin, noReturn, wired, queued, lostAgain, newerPin
                case duringCleanup, lostDuringCleanup
            }
            for action in Action.allCases {
                let inspector = ReturningRoute()
                var deps = ScreenshotEnvironment(
                    launch: ScreenshotLaunch(scene: .diagnostics, readyFileName: nil)
                ).dependencies
                let made = Made()
                made.inspector = inspector
                let controller = try connectedController(made)
                defer { controller.stop() }
                deps.playback = controller
                deps.outputs = inspector.routes
                var routeChanged: (@MainActor (MainViewAudioEvent) -> Void)?
                deps.subscribeAudioEvents = { callback in
                    routeChanged = callback
                    return ObservationToken {}
                }
                let screen = MainViewModel(dependencies: deps, toasts: ToastCenter(announce: { _ in }))
                screen.scenePhaseChanged(.active)
                let worker = try playing(made)
                worker.protectSpeakerOnResume = true
                worker.callbacks.onOutputState(.bluetooth, true)
                XCTAssertTrue(screen.render.outputActionEnabled)
                if action == .permanentPin {
                    XCTAssertTrue(controller.setOutputSelection(.restored(.phone)))
                } else {
                    screen.statusOutputActionTapped()
                    XCTAssertEqual(controller.view.outputSelection, .fallbackSpeaker())
                }
                worker.protectSpeakerOnResume = false
                worker.callbacks.onOutputState(nil, false)
                if action == .muted { controller.setOutputEnabled(false) }
                if action == .focus {
                    controller.interruptionBegan()
                    worker.callbacks.onEnded(StreamEnd(reason: .focusTransient, message: "Paused."))
                    XCTAssertEqual(controller.view.phase, .interrupted)
                } else if action == .queued || action == .duringCleanup || action == .lostDuringCleanup {
                    controller.pause()
                    if action == .queued { controller.playFromMediaControls() }
                } else {
                    pauseAndEnd(controller, worker)
                }
                if action == .newerPin { made.store?.rememberOutput(Self.pin) }
                if action != .noReturn {
                    inspector.port =
                        action == .wired ? RouteOutput.PortType.headphones : RouteOutput.PortType.bluetoothA2DP
                    // A route notification can be delayed until after Play or focus gain.
                    if action == .lostAgain || action == .lostDuringCleanup {
                        routeChanged?(.routeChanged(oldDeviceUnavailable: false))
                    }
                    if action == .lostAgain || action == .duringCleanup || action == .lostDuringCleanup {
                        if action == .duringCleanup {
                            worker.callbacks.onEnded(StreamEnd(reason: .pause, message: "Paused."))
                        }
                        inspector.port = RouteOutput.PortType.builtInSpeaker
                        controller.outputDeviceUnavailable()
                        if action == .lostDuringCleanup {
                            worker.callbacks.onEnded(StreamEnd(reason: .pause, message: "Paused."))
                        }
                        XCTAssertEqual(made.tickets?.ticket()?.protectDefaultSpeaker, true)
                    }
                }
                XCTAssertEqual(made.configurations.count, 1)
                switch action {
                case .queued:
                    worker.callbacks.onEnded(StreamEnd(reason: .pause, message: "Paused."))
                case .reconnect:
                    XCTAssertTrue(screen.render.connectEnabled)
                    screen.connect(try Self.pairedLink(), reconnect: true)
                case .focus:
                    controller.interruptionEnded(shouldResume: true)
                default:
                    controller.playFromMediaControls()
                    waitUntil { !controller.view.playLookupPending }
                }
                if action == .permanentPin || action == .wired || action == .newerPin {
                    XCTAssertEqual(made.configurations.count, 1)
                    XCTAssertEqual(controller.view.message, SessionLifecycle.Messages.outputReselect)
                    continue
                }
                guard made.configurations.count == 2 else {
                    XCTFail("Temporary speaker blocked \(action) after return, phase \(controller.view.phase)")
                    continue
                }
                let next = made.configurations[1]
                XCTAssertEqual(next.outputSelection, action == .noReturn ? .fallbackSpeaker() : .default)
                XCTAssertEqual(next.initiallyOutputEnabled, action != .muted)
                let policy = DefaultOutputPolicy(
                    next.outputSelection, protectedSpeaker: next.protectedDefaultSpeaker)
                policy.observe([.phone])
                XCTAssertEqual(policy.held, action != .noReturn)
                policy.observe([.bluetooth])
                XCTAssertFalse(policy.held)
            }
        }
    #endif

    @MainActor
    func testBluetoothReturnAfterPauseSurvivesTwoEventsBeforeMainDelivery() throws {
        enum Order: CaseIterable { case beforeChoice, afterChoice, afterPause, beforePlay, newerChoice }
        for order in Order.allCases {
            let inspector = ReturningRoute()
            let made = Made()
            made.inspector = inspector
            let controller = try connectedController(made)
            defer { controller.stop() }
            let worker = try playing(made)
            // The monitor has already captured a Bluetooth route followed by the speaker.
            // Neither main-queue callback has run, so a fresh currentRoute sees only the speaker.
            func roundTrip() {
                inspector.port = RouteOutput.PortType.bluetoothA2DP
                inspector.bluetoothGeneration &+= 1
                inspector.port = RouteOutput.PortType.builtInSpeaker
            }
            if order == .beforeChoice { roundTrip() }
            XCTAssertTrue(controller.setOutputSelection(.fallbackSpeaker()))
            if order == .afterChoice || order == .newerChoice {
                roundTrip()
                if order == .newerChoice { XCTAssertTrue(controller.setOutputSelection(.fallbackSpeaker())) }
            }
            pauseAndEnd(controller, worker)
            if order == .afterPause || order == .beforePlay { roundTrip() }
            if order != .beforePlay {
                controller.refreshPausedOutput()
                controller.outputDeviceUnavailable()
                controller.refreshPausedOutput()
            }
            XCTAssertEqual(made.configurations.count, 1)
            controller.playFromMediaControls()
            waitUntil { !controller.view.playLookupPending }
            XCTAssertEqual(made.configurations.count, 2)
            let next = try XCTUnwrap(made.configurations.last)
            let returned = order != .beforeChoice && order != .newerChoice
            XCTAssertEqual(next.outputSelection, returned ? .default : .fallbackSpeaker(), "\(order)")
            let policy = DefaultOutputPolicy(next.outputSelection, protectedSpeaker: next.protectedDefaultSpeaker)
            policy.observe([.phone])
            XCTAssertEqual(policy.held, returned, "\(order)")
        }
    }

    @MainActor
    func testBluetoothReturnAfterStopDoesNotOverrideTheNextTemporaryChoice() throws {
        let made = Made()
        let inspector = ReturningRoute()
        made.inspector = inspector
        let controller = try connectedController(made)
        defer { controller.stop() }
        let first = try playing(made)
        XCTAssertTrue(controller.setOutputSelection(.fallbackSpeaker()))
        controller.stop()
        first.callbacks.onEnded(StreamEnd(reason: .user, message: "Stopped."))
        inspector.bluetoothGeneration &+= 1
        controller.connect(
            text: try Self.pairedLink(), fastRecovery: true, baseline: nil, reconnect: true,
            outputEnabled: true, outputSelection: .fallbackSpeaker())
        XCTAssertEqual(made.configurations.count, 2)
        pauseAndEnd(controller, try playing(made))
        controller.refreshPausedOutput()
        XCTAssertEqual(controller.view.outputSelection, .fallbackSpeaker())
        XCTAssertEqual(made.tickets?.ticket()?.protectDefaultSpeaker, false)
    }

    @MainActor
    func testBluetoothReturnBeforePauseRetiresOnlyTheTemporarySpeaker() throws {
        enum Event: CaseIterable { case play, focusReturn, relaunch, reconnect, stillOnSpeaker, pinnedSpeaker }
        for event in Event.allCases {
            let made = Made()
            let controller = try connectedController(made)
            let worker = try playing(made)
            let speaker: OutputSelection = event == .pinnedSpeaker ? .restored(.phone) : .fallbackSpeaker()
            XCTAssertTrue(controller.setOutputSelection(speaker))

            // Bluetooth returned on the worker, but Pause can run before the selection callback.
            let route = OutputRouteChange(speaker)
            let policy = DefaultOutputPolicy(speaker)
            if route.returnToDefault(route.ticket, bluetoothReturned: event != .stillOnSpeaker) {
                policy.select(route.selection, protectSpeakerOnReturn: true)
            }
            worker.protectSpeakerOnResume = policy.protectSpeakerOnResume
            if event == .focusReturn {
                controller.interruptionBegan()
            } else {
                controller.pause()
            }
            worker.callbacks.onOutputSelection(route.selection)
            worker.callbacks.onEnded(StreamEnd(reason: .pause, message: "Paused."))
            let returned = event != .pinnedSpeaker && event != .stillOnSpeaker
            XCTAssertEqual(made.tickets?.ticket()?.protectDefaultSpeaker, returned, "\(event)")
            XCTAssertEqual(controller.view.outputSelection, route.selection, "\(event)")

            let resumed = event == .relaunch ? try makeController(made) : controller
            defer { resumed.stop() }
            if event == .focusReturn {
                resumed.interruptionEnded(shouldResume: true)
            } else if event == .reconnect {
                resumed.connect(
                    text: try Self.pairedLink(), fastRecovery: true, baseline: nil, reconnect: true,
                    outputEnabled: true, outputSelection: resumed.view.outputSelection)
            } else {
                resumed.playFromMediaControls()
                waitUntil { made.configurations.count == 2 }
            }
            let next = try XCTUnwrap(made.configurations.last)
            XCTAssertEqual(next.outputSelection, route.selection, "\(event)")
            let guardPolicy = DefaultOutputPolicy(
                next.outputSelection, protectedSpeaker: next.protectedDefaultSpeaker)
            guardPolicy.observe([.phone])
            XCTAssertEqual(guardPolicy.held, returned, "\(event)")
            guardPolicy.observe([.bluetooth])
            XCTAssertFalse(guardPolicy.held)
        }
    }

    @MainActor
    func testTemporarySpeakerTicketProtectionSurvivesEitherCallbackOrder() throws {
        for stateFirst in [false, true] {
            for saved in [OutputSelection.default, .restored(.phone), Self.pin] {
                let made = Made()
                let controller = try connectedController(made)
                let worker = try playing(made)
                XCTAssertTrue(controller.setOutputSelection(.fallbackSpeaker()))
                let store = try XCTUnwrap(made.store)
                XCTAssertEqual(store.restoredOutputSelection(), .default)
                if saved.explicit { try store.saveForNextConnection(.init(output: saved)) }
                XCTAssertEqual(made.tickets?.ticket()?.protectDefaultSpeaker, false)

                // After a brief Bluetooth return and loss, the worker and route observer can post in either order.
                worker.protectSpeakerOnResume = true
                worker.outputSelectionMatches = true
                if stateFirst {
                    worker.callbacks.onOutputState(.bluetooth, true)
                    XCTAssertEqual(store.restoredOutputSelection(), saved, "state alone cannot rewrite a choice")
                }
                worker.callbacks.onOutputSelection(.default)
                if !stateFirst { worker.callbacks.onOutputState(.bluetooth, true) }
                XCTAssertEqual(controller.view.outputSelection, .default)
                XCTAssertEqual(controller.view.outputPause, .bluetooth)
                XCTAssertEqual(made.tickets?.ticket()?.protectDefaultSpeaker, true)

                // Relaunch without a graceful Pause taking another route snapshot. An unrelated pin survives.
                let restored = try makeController(made)
                XCTAssertEqual(restored.view.phase, .paused)
                XCTAssertEqual(restored.view.outputSelection, saved == Self.pin ? Self.pin : .default)
                XCTAssertEqual(made.tickets?.ticket()?.protectDefaultSpeaker, true)
            }
        }
    }

    @MainActor
    func testTemporarySpeakerReturnCannotReprotectANewerSpeakerChoice() throws {
        for newer in [OutputSelection.fallbackSpeaker(), .restored(.phone)] {
            let made = Made()
            let controller = try connectedController(made)
            defer { controller.stop() }
            let worker = try playing(made)
            XCTAssertTrue(controller.setOutputSelection(.fallbackSpeaker()))
            worker.protectSpeakerOnResume = true
            worker.callbacks.onOutputState(.bluetooth, true)
            XCTAssertTrue(controller.setOutputSelection(newer))
            worker.protectSpeakerOnResume = false
            worker.outputSelectionMatches = false
            worker.callbacks.onOutputSelection(.default)
            worker.callbacks.onOutputState(.bluetooth, true)
            XCTAssertEqual(controller.view.outputSelection, newer)
            XCTAssertNil(controller.view.outputPause)
            XCTAssertEqual(made.tickets?.ticket()?.protectDefaultSpeaker, false)
            XCTAssertEqual(made.store?.restoredOutputSelection(), newer.temporarySpeaker ? .default : newer)
        }
    }

    @MainActor
    func testBluetoothReturnBeforeFirstPlayingProtectsTheRestoredTicket() throws {
        let made = Made()
        let controller = try makeController(made)
        controller.connect(
            text: try Self.pairedLink(), fastRecovery: true, baseline: nil, reconnect: true, outputEnabled: true,
            outputSelection: .fallbackSpeaker())
        let worker = try XCTUnwrap(made.receivers.last)
        worker.protectSpeakerOnResume = true
        worker.callbacks.onPhase(.playing)
        let restored = try makeController(made)
        XCTAssertEqual(restored.view.phase, .paused)
        XCTAssertEqual(made.tickets?.ticket()?.protectDefaultSpeaker, true)
        XCTAssertEqual(controller.view.outputSelection, .default)
        XCTAssertEqual(made.configurations.count, 1)
    }

    @MainActor
    func testPauseBeforeQueuedRouteCallbackUsesTheLastWorkerRoute() throws {
        let made = Made()
        let controller = try connectedController(made)
        let worker = try playing(made)
        worker.protectSpeakerOnResume = true
        controller.interruptionBegan()
        worker.callbacks.onOutputState(nil, false)
        worker.callbacks.onEnded(StreamEnd(reason: .focusTransient, message: "Paused."))
        controller.interruptionEnded(shouldResume: true)
        XCTAssertEqual(made.configurations.count, 2)
        XCTAssertTrue(try XCTUnwrap(made.configurations.last).protectedDefaultSpeaker)
        controller.stop()
    }

    @MainActor
    func testTerminationSnapshotsOnceAndHonorsANewerUnplugDuringTeardown() throws {
        for pausing in [false, true] {
            let made = Made()
            let controller = try connectedController(made, outputEnabled: false)
            let worker = try playing(made)
            if pausing {
                controller.pause()
                controller.outputDeviceUnavailable()
            } else {
                worker.protectSpeakerOnResume = true
            }
            controller.applicationWillTerminate()
            let restored = try makeController(made)
            restored.playFromMediaControls()
            waitUntil { made.configurations.count == 2 }
            let next = try XCTUnwrap(made.configurations.last)
            XCTAssertTrue(next.protectedDefaultSpeaker)
            XCTAssertFalse(next.initiallyOutputEnabled)
            restored.stop()
        }
    }

    @MainActor
    func testLateUnplugNeverReplacesOrRecreatesAnotherTicket() throws {
        let made = Made()
        let controller = try connectedController(made)
        let worker = try playing(made)
        let tickets = try XCTUnwrap(made.tickets)
        controller.pause()
        tickets.clear()
        controller.outputDeviceUnavailable()
        worker.callbacks.onEnded(StreamEnd(reason: .pause, message: "Paused."))
        XCTAssertNil(tickets.ticket())
        let other = ResumeTicket(id: "replacement", link: try Self.pairedLink(), fast: true)
        tickets.save(other)
        controller.outputDeviceUnavailable()
        XCTAssertEqual(tickets.ticket(), other)
        controller.playFromMediaControls()
        XCTAssertFalse(controller.presentation.playWhenReady)
        XCTAssertEqual(tickets.ticket(), other)
        XCTAssertEqual(made.configurations.count, 1)
    }

    func testSpeakerProtectionRoundTripsAndOlderTicketsStillDecode() throws {
        let old = Data(#"{"id":"card","digest":"test","fast":false}"#.utf8)
        let expected = ResumeTicket(id: "card", digest: "test", fast: false)
        XCTAssertEqual(PausedPlaybackStore.decode(old), expected)
        XCTAssertEqual(try JSONDecoder().decode(ResumeTicket.self, from: old), expected)
        var updated = expected
        updated.protectDefaultSpeaker = true
        let encoded = try PausedPlaybackStore.encode(updated)
        XCTAssertEqual(PausedPlaybackStore.decode(encoded), updated)
        XCTAssertEqual(try JSONDecoder().decode(ResumeTicket.self, from: encoded), updated)
        let invalid = Data(#"{"id":"card","digest":"test","protectDefaultSpeaker":1}"#.utf8)
        XCTAssertNil(PausedPlaybackStore.decode(invalid))
    }

    // MARK: - Resume hint

    #if DEBUG
        @MainActor
        private final class LocalTest: LocalAudioTools, LocalOutputProbing {
            var available = false
            var starts = 0
            var ended: ((String) -> Void)?
            func acquire() -> Bool { available }
            func release() {}
            func startProbe(
                onSnapshot: @escaping (OutputSnapshot) -> Void,
                onEnded: @escaping (String) -> Void
            ) -> any LocalOutputProbing {
                starts += 1
                ended = onEnded
                return self
            }
            func playClick() {}
            func close() {}
        }

        @MainActor
        func testMediaPlayRetiresOnlyTheRejectedPasteWarningWhenResuming() throws {
            enum Result: CaseIterable { case playing, newerNotice, missingOutput, activationDenied }
            for result in Result.allCases {
                let made = Made()
                let controller = try connectedController(made)
                defer { controller.stop() }
                let receiver = try playing(made)
                if result == .missingOutput { XCTAssertTrue(controller.setOutputSelection(Self.pin)) }
                pauseAndEnd(controller, receiver)
                var deps = ScreenshotEnvironment(
                    launch: ScreenshotLaunch(scene: .diagnostics, readyFileName: nil)
                ).dependencies
                deps.playback = controller
                let toasts = ToastCenter(announce: { _ in })
                let screen = MainViewModel(dependencies: deps, toasts: toasts)
                screen.scenePhaseChanged(.active)
                let draft = "incomplete invitation"
                screen.invitationChanged(draft)
                screen.connectTapped()
                let warning = try XCTUnwrap(toasts.current)
                XCTAssertTrue(screen.render.statusText.contains(Strings.invalidInvitation))

                // Keep paused cancels the lookup. The draft still owns the next Connect.
                controller.playFromMediaControls()
                screen.pauseTapped()
                XCTAssertEqual(controller.view.phase, .paused)
                XCTAssertEqual(toasts.current, warning)
                XCTAssertTrue(screen.render.statusText.contains(Strings.invalidInvitation))

                if result == .activationDenied { made.denyBackgroundStart = true }
                if result == .missingOutput { made.unavailableOutput = Self.pin }
                if result == .newerNotice { toasts.show(Strings.defaultFailureNotice) }
                let previous = toasts.current
                controller.playFromMediaControls()
                waitUntil { !controller.view.playLookupPending }
                switch result {
                case .playing, .newerNotice:
                    XCTAssertEqual(made.configurations.last?.resume, .manual)
                    XCTAssertEqual(toasts.current, result == .newerNotice ? previous : nil)
                    _ = try playing(made)
                    XCTAssertEqual(screen.render.statusTitle, Strings.statusConnected)
                    XCTAssertFalse(screen.render.invitationEnabled)
                case .missingOutput, .activationDenied:
                    XCTAssertEqual(controller.view.phase, .ended)
                    XCTAssertEqual(screen.render.statusText, controller.view.message)
                    XCTAssertNotNil(toasts.current)
                    XCTAssertNotEqual(toasts.current?.id, warning.id)
                }
                XCTAssertFalse(screen.render.statusText.contains(Strings.invalidInvitation))
                XCTAssertEqual(screen.invitationText, draft)
            }
        }

        @MainActor
        func testLocalOutputFailureAfterIdleDenialAllowsRetryWithoutStopping() throws {
            var deps = ScreenshotEnvironment(
                launch: ScreenshotLaunch(scene: .diagnostics, readyFileName: nil)
            ).dependencies
            let test = LocalTest()
            deps.tools = test
            let toasts = ToastCenter(announce: { _ in })
            let screen = MainViewModel(dependencies: deps, toasts: toasts)
            screen.scenePhaseChanged(.active)
            screen.localOutputTestTapped()
            XCTAssertEqual(test.starts, 0)
            XCTAssertEqual(screen.render.statusTitle, Strings.statusLocalTest)
            XCTAssertEqual(screen.render.statusText, Strings.localOutputBusy)
            XCTAssertEqual(toasts.current?.text, Strings.focusDenied)

            test.available = true
            screen.localOutputTestTapped()
            let ended = try XCTUnwrap(test.ended)
            ended(Strings.localOutputFailed)
            XCTAssertEqual(screen.render.statusTitle, Strings.statusLocalTest)
            XCTAssertEqual(screen.render.statusText, Strings.localOutputFailed)
            XCTAssertTrue(screen.render.statusText.contains("start the test again"))
            XCTAssertFalse(screen.render.statusText.contains("Stop"))
            XCTAssertEqual(toasts.current?.text, Strings.localOutputFailedNotice)
            XCTAssertFalse(screen.render.stopEnabled)
            XCTAssertFalse(screen.render.clickVisible)
            XCTAssertTrue(screen.render.localTestEnabled)
            screen.localOutputTestTapped()
            ended(Strings.localOutputFailed)
            XCTAssertEqual(test.starts, 2)
            XCTAssertEqual(screen.render.statusText, Strings.statusProbeRunning)
            screen.stopTapped()
        }

        @MainActor
        func testDeniedLocalOutputTestKeepsPausedPlaybackUntilPlayOrRetry() throws {
            for retry in [false, true] {
                let made = Made()
                let controller = try connectedController(made)
                defer { controller.stop() }
                pauseAndEnd(controller, try playing(made))
                controller.outputDeviceUnavailable()
                let ticket = try XCTUnwrap(made.tickets?.ticket())
                XCTAssertTrue(ticket.protectDefaultSpeaker)
                var deps = ScreenshotEnvironment(
                    launch: ScreenshotLaunch(scene: .diagnostics, readyFileName: nil)
                ).dependencies
                let test = LocalTest()
                deps.tools = test
                deps.playback = controller
                let toasts = ToastCenter(announce: { _ in })
                let screen = MainViewModel(dependencies: deps, toasts: toasts)
                screen.scenePhaseChanged(.active)
                XCTAssertTrue(screen.render.localTestEnabled)
                screen.localOutputTestTapped()
                XCTAssertEqual(test.starts, 0)
                XCTAssertEqual(toasts.current?.text, Strings.focusDenied)
                XCTAssertEqual(controller.view.phase, .paused)
                XCTAssertEqual(made.tickets?.ticket(), ticket)
                XCTAssertEqual(NowPlayingPublisher.playbackCard(controller.nowPlayingState)?.rate, 0)
                XCTAssertTrue(screen.render.localTestEnabled)
                XCTAssertEqual(made.configurations.count, 1)

                if retry {
                    test.available = true
                    screen.localOutputTestTapped()
                    screen.localOutputTestTapped()
                    XCTAssertEqual(test.starts, 1)
                    XCTAssertTrue(screen.render.clickEnabled)
                    XCTAssertNil(made.tickets?.ticket())
                    XCTAssertFalse(controller.presentation.visible)
                    controller.playFromMediaControls()
                    XCTAssertFalse(controller.view.playLookupPending)
                    screen.stopTapped()
                } else {
                    controller.playFromMediaControls()
                    XCTAssertTrue(controller.view.playLookupPending)
                    guard controller.view.playLookupPending else { continue }
                    waitUntil { made.configurations.count == 2 }
                    XCTAssertEqual(made.configurations.last?.resume, .manual)
                    XCTAssertEqual(made.configurations.last?.protectedDefaultSpeaker, true)
                    _ = try playing(made)
                    XCTAssertEqual(screen.render.statusTitle, Strings.statusConnected)
                }
            }
        }
    #endif

    @MainActor
    func testRejectedMediaPlayExplainsWhyTheSavedConnectionCannotResume() throws {
        enum Outcome: CaseIterable { case changed, unavailable, failed, ticketCleared }
        struct LoadFailure: Error {}
        for locale in L10n.supportedLocales {
            try L10n.withLocale(locale) {
                for outcome in Outcome.allCases {
                    let made = Made()
                    do {
                        let original = try connectedController(made)
                        pauseAndEnd(original, try playing(made))
                    }
                    let saved = try Self.pairedLink(host: "192.168.1.43")
                    let controller = try makeController(made, savedRecord: saved)
                    defer { controller.stop() }
                    let token = try XCTUnwrap(controller.token)
                    XCTAssertTrue(controller.presentation.visible)
                    XCTAssertFalse(controller.presentation.playWhenReady)
                    switch outcome {
                    case .changed: break
                    case .unavailable: made.savedLookup = { nil }
                    case .failed: made.savedLookup = { throw LoadFailure() }
                    case .ticketCleared: made.tickets?.clear()
                    }
                    controller.playFromMediaControls()
                    waitUntil { !controller.view.playLookupPending }
                    XCTAssertEqual(controller.view.failureId, token)
                    XCTAssertEqual(controller.view.phase, .ended)
                    XCTAssertFalse(controller.presentation.visible)
                    XCTAssertNil(made.tickets?.ticket())
                    XCTAssertEqual(made.configurations.count, 1, "Play must not substitute another address")

                    let available = outcome == .changed || outcome == .ticketCleared
                    let state = ControlsInput.SavedState(available: available, working: false, paired: available)
                    var input = ControlsInput(session: controller.view, saved: state)
                    let key =
                        outcome == .changed
                        ? "session.msg_playback_resume_different" : "session.msg_playback_resume_unavailable"
                    let expected = try XCTUnwrap(L10n.table(forLocale: locale)[key])
                    XCTAssertFalse(expected.isEmpty)
                    XCTAssertNotEqual(expected, StopReason.failure.message)
                    if locale == "en", outcome != .changed {
                        XCTAssertEqual(expected, "Playback could not resume. Check the saved connection in MicDrop.")
                    }
                    XCTAssertEqual(ControlsDeriver.derive(input).statusText, expected, locale)
                    XCTAssertEqual(ControlsDeriver.derive(input).connectEnabled, available)
                    input.entered = "replacement"
                    XCTAssertEqual(ControlsDeriver.derive(input).statusText, expected, locale)
                    if outcome == .changed {
                        // Only an in-process discovery remembers that the computer moved.
                        input.rediscoverOnRetry = true
                        XCTAssertEqual(ControlsDeriver.derive(input).statusText, expected, locale)
                        input.entered = ""
                        let find = ControlsDeriver.derive(input)
                        XCTAssertTrue(find.discoveryEnabled)
                        XCTAssertEqual(find.discoveryButtonLabel, Strings.findWindows)
                        XCTAssertEqual(
                            find.statusText,
                            StopReason.failure.message.replacingOccurrences(
                                of: Strings.reconnect, with: Strings.findWindows))
                        input.discovery.searching = true
                        XCTAssertEqual(ControlsDeriver.derive(input).statusText, expected, locale)
                    }
                }
            }
        }
    }

    @MainActor
    func testAppCanKeepPausedWhileMediaPlayChecksTheSavedComputer() throws {
        let made = Made()
        let controller = try connectedController(made)
        defer { controller.stop() }
        pauseAndEnd(controller, try playing(made))
        let ticket = try XCTUnwrap(made.tickets?.ticket())
        var shown = SessionView()
        let observation = controller.observe { shown = $0 }
        defer { observation.cancel() }
        let saved = ControlsInput.SavedState(available: true, working: false, paired: true)
        XCTAssertTrue(ControlsDeriver.derive(ControlsInput(session: shown, saved: saved)).connectEnabled)

        controller.playFromMediaControls()
        XCTAssertEqual(shown.phase, .paused)
        XCTAssertTrue(shown.busy)
        XCTAssertEqual(controller.commandView.phase, .connecting)
        for loading in [true, false] {
            let state = loading ? ControlsInput.SavedState() : saved
            let card = ControlsDeriver.derive(ControlsInput(session: shown, saved: state))
            XCTAssertEqual(card.statusTitle, Strings.statusConnecting)
            XCTAssertTrue(card.statusText.contains("Checking the saved computer"))
            XCTAssertFalse(card.statusText.contains("Play reconnects"))
            XCTAssertFalse(card.connectEnabled)
            XCTAssertEqual(card.connectLabel, Strings.connecting)
            XCTAssertFalse(card.scanEnabled)
            XCTAssertTrue(card.stopEnabled)
            XCTAssertTrue(card.pauseVisible && card.pauseEnabled)
            XCTAssertEqual(card.pauseLabel, Strings.keepPaused)
            XCTAssertFalse(card.quickListenActive)
        }
        controller.connect(
            text: try Self.pairedLink(), fastRecovery: true, baseline: nil, reconnect: true,
            outputEnabled: true, outputSelection: OutputSelection())
        XCTAssertEqual(made.configurations.count, 1, "A delayed Reconnect tap must not take over Play")
        controller.pause()
        let paused = ControlsDeriver.derive(ControlsInput(session: shown, saved: saved))
        XCTAssertFalse(shown.busy)
        XCTAssertTrue(paused.connectEnabled)
        XCTAssertFalse(paused.pauseVisible)
        XCTAssertEqual(made.tickets?.ticket(), ticket)
        XCTAssertEqual(made.configurations.count, 1)

        controller.playFromMediaControls()
        waitUntil { made.configurations.count == 2 }
        XCTAssertEqual(shown.phase, .connecting)
        let connecting = ControlsDeriver.derive(ControlsInput(session: shown, saved: saved))
        XCTAssertFalse(connecting.statusText.contains("Checking the saved computer"))
        XCTAssertFalse(connecting.pauseVisible)
    }

    @MainActor
    func testCancelledPlayDoesNotRepublishPendingStateToLaterObservers() throws {
        let made = Made()
        let controller = try connectedController(made)
        defer { controller.stop() }
        pauseAndEnd(controller, try playing(made))
        var cancelled = false
        let first = controller.observe { view in
            if view.playLookupPending && !cancelled {
                cancelled = true
                made.expireLease?()
            }
        }
        var last = SessionView()
        let second = controller.observe { last = $0 }
        defer {
            first.cancel()
            second.cancel()
        }
        controller.playFromMediaControls()
        XCTAssertTrue(cancelled)
        XCTAssertFalse(controller.view.busy)
        XCTAssertFalse(last.busy)
        XCTAssertEqual(last.phase, .paused)
        XCTAssertEqual(made.configurations.count, 1)
    }

    @MainActor
    func testPendingMediaPlayCanBeCancelledBeforeTheSavedLinkReturns() throws {
        enum Event: CaseIterable { case toggle, voicePause, interruption, leaseExpiry }
        for event in Event.allCases {
            let made = Made()
            let controller = try connectedController(made)
            defer {
                made.duringLookup = nil
                controller.stop()
            }
            pauseAndEnd(controller, try playing(made))
            let pausedToken = controller.token
            var handled = false
            made.duringLookup = {
                // The next event arrives before the saved link returns.
                made.duringLookup = nil
                switch event {
                case .toggle: controller.toggleFromMediaControls()
                case .voicePause:
                    let state = VoiceCommandState(session: controller.commandView)
                    XCTAssertNil(VoiceCommandPlanner.plan(.resume, state: state).effect)
                    let plan = VoiceCommandPlanner.plan(.pause, state: state)
                    XCTAssertEqual(plan.effect, .pausePlayback)
                    if plan.effect == .pausePlayback { controller.pause() }
                case .interruption: controller.interruptionBegan()
                case .leaseExpiry: made.expireLease?()
                }
                XCTAssertTrue(Task.isCancelled, "\(event) must cancel the lookup")
                handled = true
            }
            controller.playFromMediaControls()
            XCTAssertTrue(controller.presentation.playWhenReady)
            XCTAssertTrue(controller.presentation.buffering)
            let card = try XCTUnwrap(NowPlayingPublisher.playbackCard(controller.nowPlayingState))
            XCTAssertEqual(card.rate, 1)
            XCTAssertEqual(card.album, SessionPhase.connecting.label)
            waitUntil { handled }

            XCTAssertEqual(controller.token, pausedToken)
            XCTAssertEqual(controller.view.phase, .paused)
            XCTAssertFalse(controller.presentation.playWhenReady)
            XCTAssertEqual(controller.commandView.phase, .paused)
            XCTAssertEqual(made.configurations.count, 1, "\(event) must prevent a stale resume")
            XCTAssertNil(made.expireLease)
            controller.playFromMediaControls()
            waitUntil { made.configurations.count == 2 }
            XCTAssertEqual(made.configurations.last?.resume, .manual)
        }
    }

    @MainActor
    func testMediaResetDuringPlayLookupRequiresAnExplicitReconnect() throws {
        let made = Made()
        let controller = try connectedController(made)
        pauseAndEnd(controller, try playing(made))
        let token = try XCTUnwrap(controller.token)
        var handled = false
        made.duringLookup = {
            controller.mediaServicesWereReset()
            XCTAssertTrue(Task.isCancelled)
            handled = true
        }
        controller.playFromMediaControls()
        waitUntil { handled }
        made.duringLookup = nil
        XCTAssertEqual(controller.view.phase, .ended)
        XCTAssertEqual(controller.view.failureId, token)
        XCTAssertFalse(controller.presentation.visible)
        XCTAssertNil(made.expireLease)
        controller.playFromMediaControls()
        XCTAssertEqual(made.configurations.count, 1)
    }

    @MainActor
    func testEarlyPlaybackStopDoesNotAdvertiseAPauseOrAutomaticResume() throws {
        enum Timing: CaseIterable { case initialWorker, resumeActivation, resumeWorker, workerFailure }
        for timing in Timing.allCases {
            for reason in [StopReason.pause, .focusTransient] {
                let made = Made()
                let controller = try connectedController(made)
                func interrupt() {
                    XCTAssertTrue(controller.presentation.playWhenReady)
                    if reason == .pause { controller.toggleFromMediaControls() } else { controller.interruptionBegan() }
                }
                if timing == .resumeWorker || timing == .resumeActivation {
                    pauseAndEnd(controller, try playing(made))
                    if timing == .resumeActivation { made.duringActivation = interrupt }
                    controller.playFromMediaControls()
                    waitUntil { !controller.view.playLookupPending }
                    made.duringActivation = nil
                }
                let receipt = timing == .resumeActivation ? "" : ReportText.StopConfirmation.acknowledged.suffix
                if timing != .resumeActivation {
                    let worker = try XCTUnwrap(made.receivers.last)
                    interrupt()
                    XCTAssertEqual(worker.closes, [reason])
                    let end = timing == .workerFailure ? StopReason.failure : reason
                    worker.callbacks.onEnded(StreamEnd(reason: end, message: end.message + receipt))
                }
                let stopped =
                    reason == .pause ? "Stopped. Playback could not be paused." : "Stopped after an audio interruption."
                let expected = timing == .workerFailure ? StopReason.failure.message : stopped
                XCTAssertEqual(controller.view.phase, .ended)
                XCTAssertEqual(controller.view.message, expected + receipt)
                XCTAssertEqual(controller.view.failureId != nil, timing == .workerFailure)
                let status = ControlsDeriver.derive(ControlsInput(session: controller.view))
                XCTAssertEqual(status.statusText, expected)
                XCTAssertFalse(controller.presentation.visible)
                XCTAssertNil(made.tickets?.ticket())
                controller.interruptionEnded(shouldResume: true)
                XCTAssertEqual(made.configurations.count, timing == .resumeWorker ? 2 : 1)
            }
        }
    }

    @MainActor
    func testMediaResetDuringPauseCleanupEndsAsFailureAndKeepsTheStopConfirmation() throws {
        let made = Made()
        let controller = try connectedController(made)
        let receiver = try playing(made)
        let token = try XCTUnwrap(controller.token)
        controller.pause()
        controller.playFromMediaControls()
        controller.mediaServicesWereReset()
        let suffix = ReportText.StopConfirmation.acknowledged.suffix
        receiver.callbacks.onEnded(StreamEnd(reason: .pause, message: StopReason.pause.message + suffix))
        XCTAssertEqual(controller.view.phase, .ended)
        XCTAssertEqual(controller.view.message, StopReason.failure.message + suffix)
        XCTAssertEqual(controller.view.failureId, token)
        XCTAssertEqual(made.configurations.count, 1)
    }

    @MainActor
    func testStopDuringPauseCleanupKeepsWorkerConfirmationAndCancelsPlay() throws {
        for reason in [StopReason.pause, .focusTransient, .focusPermanent, .failure] {
            let made = Made()
            let controller = try connectedController(made)
            let receiver = try playing(made)
            let token = try XCTUnwrap(controller.token)
            if reason == .pause {
                controller.pause()
                controller.playFromMediaControls()
            } else {
                controller.interruptionBegan()
                if reason == .focusPermanent { controller.interruptionEnded(shouldResume: false) }
            }
            XCTAssertEqual(controller.view.phase, .pausing)
            controller.stop()
            XCTAssertEqual(controller.view.phase, .stopping)
            let suffix = reason == .focusTransient ? "" : ReportText.StopConfirmation.acknowledged.suffix
            receiver.callbacks.onEnded(
                StreamEnd(reason: reason, message: reason.message + suffix, diagnostics: "worker report"))
            XCTAssertEqual(controller.view.phase, .ended)
            let expected = reason == .failure ? reason.message : StopReason.user.message
            XCTAssertEqual(controller.view.message, expected + suffix)
            XCTAssertEqual(controller.view.failureId, reason == .failure ? token : nil)
            XCTAssertTrue(controller.view.diagnostics?.contains("worker report") == true)
            XCTAssertNil(controller.token)
            XCTAssertFalse(controller.presentation.visible)
            controller.playFromMediaControls()
            XCTAssertEqual(made.configurations.count, 1)
        }
    }

    /// Lock-screen/Control Center Play from PAUSED (the saved-ticket lookup) and a Play queued during PAUSING are
    /// manual resumes; the first Connect is not.
    @MainActor
    func testMediaPlayAndAQueuedPlayCarryTheResumeHint() throws {
        let made = Made()
        let controller = try connectedController(made)
        XCTAssertEqual(made.configurations.map(\.resume), [nil], "Connect")

        pauseAndEnd(controller, try playing(made))
        controller.playFromMediaControls()
        waitUntil { made.configurations.count == 2 }
        XCTAssertEqual(made.configurations.map(\.resume), [nil, .manual], "media Play from PAUSED")

        let second = try playing(made)
        controller.pause()
        controller.playFromMediaControls()
        XCTAssertEqual(made.configurations.count, 2, "queued until the worker ended")
        second.callbacks.onEnded(StreamEnd(reason: .pause, message: "Paused."))
        XCTAssertEqual(made.configurations.map(\.resume), [nil, .manual, .manual], "a Play queued during PAUSING")
        XCTAssertEqual(made.configurations.map(\.reconnect), [false, true, true])
        controller.stop()
    }

    @MainActor
    func testDeniedMediaPlayEndsTheCardAndAllowsAnExplicitReconnect() throws {
        let made = Made()
        let controller = try connectedController(made)
        pauseAndEnd(controller, try playing(made))
        made.denyBackgroundStart = true
        controller.playFromMediaControls()
        waitUntil { controller.view.phase == .ended }

        XCTAssertEqual(controller.view.message, SessionLifecycle.Messages.backgroundStartDenied)
        XCTAssertFalse(controller.presentation.visible)
        XCTAssertNil(controller.token)
        made.denyBackgroundStart = false
        controller.playFromMediaControls()
        XCTAssertEqual(made.configurations.count, 1, "Play has no retained session to resume")

        controller.connect(
            text: try Self.pairedLink(), fastRecovery: true, baseline: nil, reconnect: true, outputEnabled: true,
            outputSelection: OutputSelection())
        XCTAssertEqual(made.configurations.map(\.resume), [nil, nil], "Reconnect starts a new attempt")
        controller.stop()
    }

    /// Every interruption resume carries its specific reason: `focusRegain` for focus return, `manual` for a user Play
    /// while INTERRUPTED and `manual` for a Play after the 5-minute window turned the interruption into PAUSED.
    @MainActor
    func testInterruptionResumesCarryTheResumeHint() throws {
        let made = Made()
        let controller = try connectedController(made)
        func interrupt(_ receiver: Receiver) {
            controller.interruptionBegan()
            receiver.callbacks.onEnded(StreamEnd(reason: .focusTransient, message: "Paused."))
            XCTAssertEqual(controller.view.phase, .interrupted)
        }

        interrupt(try playing(made))
        controller.interruptionEnded(shouldResume: true)
        XCTAssertEqual(made.configurations.map(\.resume), [nil, .focusRegain], "focus return")

        interrupt(try playing(made))
        controller.playFromMediaControls()
        XCTAssertEqual(made.configurations.map(\.resume), [nil, .focusRegain, .manual], "Play while INTERRUPTED")

        interrupt(try playing(made))
        made.clock.advance(PlaybackSessionController.interruptionWindowMs)
        controller.playFromMediaControls()
        XCTAssertEqual(controller.view.phase, .paused, "the window lapsed: PAUSED, then the saved-ticket lookup")
        waitUntil { made.configurations.count == 4 }
        XCTAssertEqual(made.configurations.last?.resume, .manual, "Play after the interruption window")
        controller.stop()
    }

    @MainActor
    func testHeadsetPauseInvalidatesPendingVoiceResumeBeforeAndAfterCleanup() throws {
        for closing in [true, false] {
            let made = Made()
            let controller = try connectedController(made)
            defer { controller.stop() }
            let receiver = try playing(made)
            controller.interruptionBegan()
            let end = StreamEnd(reason: .focusTransient, message: "Paused.")
            if !closing { receiver.callbacks.onEnded(end) }

            let token = controller.outputActionToken()
            let revision = controller.pauseRevision
            XCTAssertTrue(controller.presentation.playWhenReady)
            controller.toggleFromMediaControls()
            XCTAssertEqual(controller.outputActionToken(), token)
            XCTAssertNotEqual(controller.pauseRevision, revision)
            XCTAssertFalse(controller.presentation.playWhenReady)
            if closing { receiver.callbacks.onEnded(end) }
            XCTAssertEqual(controller.view.phase, .paused)
        }
    }

    @MainActor
    func testFocusReturnDuringTeardownMustStillBeInTimeWhenTheWorkerEnds() throws {
        for expired in [false, true] {
            let made = Made()
            let controller = try connectedController(made)
            let receiver = try playing(made)
            controller.interruptionBegan()
            made.clock.advance(PlaybackSessionController.interruptionWindowMs - 1)
            controller.interruptionEnded(shouldResume: true)
            XCTAssertEqual(controller.view.phase, .pausing)
            if expired { made.clock.advance(1) }
            receiver.callbacks.onEnded(
                StreamEnd(reason: .focusTransient, message: "Paused.\nWindows acknowledged Stop."))
            if expired {
                XCTAssertEqual(controller.view.phase, .paused)
                XCTAssertEqual(
                    controller.view.message, SessionLifecycle.Messages.paused + "\nWindows acknowledged Stop.")
                XCTAssertEqual(made.configurations.count, 1)
                controller.interruptionEnded(shouldResume: true)
                XCTAssertEqual(made.configurations.count, 1)
                controller.playFromMediaControls()
                waitUntil { made.configurations.count == 2 }
                XCTAssertEqual(made.configurations.last?.resume, .manual)
            } else {
                XCTAssertEqual(made.configurations.map(\.resume), [nil, .focusRegain])
            }
            controller.stop()
        }
    }

    @MainActor
    func testPublishingInterruptedCardCanUseTheLastMomentOfAutomaticResume() throws {
        for delay in [Int64(0), 1, 2] {
            let made = Made()
            let controller = try connectedController(made)
            let worker = try playing(made)
            let observation = controller.observe { view in
                if view.phase == .interrupted { made.clock.advance(delay) }
            }
            defer { observation.cancel() }
            controller.interruptionBegan()
            made.clock.advance(PlaybackSessionController.interruptionWindowMs - 1)
            controller.interruptionEnded(shouldResume: true)
            let suffix = ReportText.StopConfirmation.retryOnConnect.suffix
            worker.callbacks.onEnded(StreamEnd(reason: .focusTransient, message: "Paused." + suffix))
            if delay == 0 {
                XCTAssertEqual(made.configurations.map(\.resume), [nil, .focusRegain])
            } else {
                XCTAssertEqual(controller.view.phase, .paused)
                XCTAssertEqual(controller.view.message, SessionLifecycle.Messages.paused + suffix)
                XCTAssertEqual(made.configurations.count, 1)
                controller.playFromMediaControls()
                waitUntil { made.configurations.count == 2 }
                XCTAssertEqual(made.configurations.last?.resume, .manual)
            }
            controller.stop()
        }
    }

    @MainActor
    func testPlaybackRechecksFocusDeadlineAfterVerifyingTheRoute() throws {
        for manual in [false, true] {
            for delay: Int64 in [0, 1, 2] {
                let made = Made()
                let controller = try connectedController(made)
                defer { controller.stop() }
                let worker = try playing(made)
                let ticket = try XCTUnwrap(made.tickets?.ticket())
                controller.interruptionBegan()
                let suffix = ReportText.StopConfirmation.retryOnConnect.suffix
                worker.callbacks.onEnded(StreamEnd(reason: .focusTransient, message: "Paused." + suffix))
                XCTAssertEqual(controller.view.phase, .interrupted)

                let clock = made.clock
                clock.advance(PlaybackSessionController.interruptionWindowMs - 1)
                var refreshed = false
                made.beforeOutputRefreshReturns = {
                    refreshed = true
                    clock.advance(delay)
                }
                var activated = false
                made.duringActivation = { activated = true }
                if manual {
                    controller.playFromMediaControls()
                } else {
                    controller.interruptionEnded(shouldResume: true)
                }
                XCTAssertTrue(refreshed)
                XCTAssertEqual(activated, manual || delay == 0)
                if manual || delay == 0 {
                    XCTAssertEqual(made.configurations.map(\.resume), [nil, manual ? .manual : .focusRegain])
                } else {
                    XCTAssertEqual(controller.view.phase, .paused)
                    XCTAssertEqual(controller.view.message, SessionLifecycle.Messages.paused + suffix)
                    XCTAssertEqual(made.tickets?.ticket()?.id, ticket.id)
                    controller.interruptionEnded(shouldResume: true)
                    XCTAssertEqual(made.configurations.count, 1)
                    controller.playFromMediaControls()
                    waitUntil { made.configurations.count == 2 }
                    XCTAssertEqual(made.configurations.last?.resume, .manual)
                }
            }
        }
    }

    @MainActor
    func testPausedCardKeepsUnconfirmedStopWhenFocusChangesAfterCleanup() throws {
        enum Transition: CaseIterable { case keepPaused, permanentLoss, deadline }
        for transition in Transition.allCases {
            let made = Made()
            let controller = try connectedController(made)
            let worker = try playing(made)
            let suffix = ReportText.StopConfirmation.watchdog.suffix
            controller.interruptionBegan()
            worker.callbacks.onEnded(
                StreamEnd(reason: .focusTransient, message: StopReason.focusTransient.message + suffix))
            XCTAssertEqual(controller.view.phase, .interrupted)
            XCTAssertTrue(controller.view.message.hasSuffix(suffix))
            switch transition {
            case .keepPaused: controller.pause()
            case .permanentLoss: controller.interruptionEnded(shouldResume: false)
            case .deadline:
                let revision = controller.pauseRevision
                made.clock.advance(PlaybackSessionController.interruptionWindowMs)
                XCTAssertTrue(controller.expireInterruptionIfNeeded())
                XCTAssertEqual(controller.pauseRevision, revision, "Expiry alone is not a user Pause")
            }
            XCTAssertEqual(controller.view.phase, .paused)
            XCTAssertEqual(controller.view.message, SessionLifecycle.Messages.paused + suffix, "\(transition)")
            let card = ControlsDeriver.derive(ControlsInput(session: controller.view))
            XCTAssertTrue(card.statusText.hasSuffix(suffix))
            XCTAssertEqual(made.configurations.count, 1)
            controller.stop()
        }
    }

    @MainActor
    func testExpiredFocusWindowDoesNotDiscardAnExplicitPlayQueuedDuringCleanup() throws {
        let made = Made()
        let controller = try connectedController(made)
        let receiver = try playing(made)
        controller.interruptionBegan()
        controller.playFromMediaControls()
        made.clock.advance(PlaybackSessionController.interruptionWindowMs)
        receiver.callbacks.onEnded(StreamEnd(reason: .focusTransient, message: "Paused."))
        XCTAssertEqual(made.configurations.map(\.resume), [nil, .manual])
        controller.stop()
    }

    /// Connect or Reconnect while PAUSED, and Connect after Stop while paused, are explicit connections: Windows
    /// still remembers the pause and only the missing hint makes them new (`controller.go:300-305`).
    @MainActor
    func testConnectAndReconnectNeverCarryTheResumeHint() throws {
        let made = Made()
        let controller = try connectedController(made)
        let link = try Self.pairedLink()
        pauseAndEnd(controller, try playing(made))
        controller.connect(
            text: link, fastRecovery: true, baseline: nil, reconnect: true, outputEnabled: true,
            outputSelection: OutputSelection())
        XCTAssertEqual(made.configurations.map(\.resume), [nil, nil], "Reconnect while PAUSED")

        pauseAndEnd(controller, try playing(made))
        controller.stop()
        XCTAssertEqual(controller.view.phase, .ended)
        controller.connect(
            text: link, fastRecovery: true, baseline: nil, reconnect: false, outputEnabled: true,
            outputSelection: OutputSelection())
        XCTAssertEqual(made.configurations.map(\.resume), [nil, nil, nil], "Connect after Stop")
        controller.stop()
    }

    @MainActor
    func testPlaybackShowsTheOutputHoldUntilTheRequestedRouteVerifies() throws {
        let made = Made()
        let controller = try connectedController(made)
        defer { controller.stop() }
        let worker = try playing(made)
        worker.callbacks.onOutputState(nil, false)
        func controls() -> ControlsRender {
            ControlsDeriver.derive(ControlsInput(session: controller.view))
        }
        func card() throws -> NowPlayingPublisher.Card {
            try XCTUnwrap(NowPlayingPublisher.playbackCard(controller.nowPlayingState))
        }
        XCTAssertTrue(controls().quickListenActive)
        worker.verifyingOutput = true
        XCTAssertTrue(controller.setOutputSelection(Self.pin))
        // Playback is already held before the queued switching callback arrives.
        XCTAssertFalse(controls().quickListenActive)
        XCTAssertEqual(try card().album, Strings.audioPaused)
        XCTAssertEqual(try card().rate, 1)
        worker.callbacks.onPhase(.switching)
        worker.callbacks.onOutputState(nil, false)
        XCTAssertEqual(controls().quickListenLabel, "Listen · Paused")
        let switching = try card()
        XCTAssertEqual(switching.artist, OutputPause.route.detail)
        controller.setOutputEnabled(false)
        XCTAssertEqual(controls().quickListenLabel, "Listen · Off")
        var off = switching
        off.artist = "Play desktop audio is off"
        XCTAssertEqual(try card(), off)
        controller.setOutputEnabled(true)
        XCTAssertEqual(try card(), switching)
        worker.callbacks.onOutputState(.selectedBluetooth, false)
        XCTAssertEqual(controller.view.outputPause, .selectedBluetooth)
        worker.callbacks.onOutputState(nil, false)
        XCTAssertTrue(controller.view.outputPaused)

        // A verified selection can arrive before the next Playing callback.
        worker.verifyingOutput = false
        worker.outputSelectionMatches = true
        worker.callbacks.onOutputSelection(Self.pin)
        XCTAssertTrue(controls().quickListenActive)
        worker.callbacks.onPhase(.playing)
        XCTAssertEqual(try card().album, "Live")
        XCTAssertEqual(worker.selections, [Self.pin])
        XCTAssertEqual(worker.outputEnabled, [false, true])
        XCTAssertTrue(worker.closes.isEmpty)
    }

    /// Windows sends silence to a deafened phone. The headset button still pauses the live stream.
    @MainActor
    func testNowPlayingExplainsHostDeafenOnlyForOtherwiseAudiblePlayback() throws {
        let made = Made()
        let controller = try connectedController(made)
        let worker = try playing(made)
        func card() throws -> NowPlayingPublisher.Card {
            try XCTUnwrap(NowPlayingPublisher.playbackCard(controller.nowPlayingState))
        }
        worker.callbacks.onOutputState(nil, false)
        let live = try card()
        XCTAssertEqual(live.album, "Live")
        var deafened = live
        deafened.artist = "Deafened by computer"
        deafened.album = "Audio paused"

        worker.callbacks.onDiagnostics("Private report")
        worker.callbacks.onStatus("Private session details")
        worker.callbacks.onHostAudioState(true, true)
        XCTAssertEqual(try card(), deafened)
        worker.callbacks.onHostAudioState(false, true)
        XCTAssertEqual(try card(), deafened, "Unmute affects only the microphone")
        worker.callbacks.onHostAudioState(true, false)
        XCTAssertEqual(try card(), live, "Undeafen restores the listening card")

        worker.callbacks.onHostAudioState(false, true)
        controller.setOutputEnabled(false)
        var off = live
        off.artist = "Play desktop audio is off"
        off.album = "Audio silenced"
        XCTAssertEqual(try card(), off)
        worker.callbacks.onHostAudioState(false, false)
        XCTAssertEqual(try card(), off, "Undeafen cannot turn on the phone's playback switch")
        worker.callbacks.onHostAudioState(false, true)
        worker.callbacks.onOutputState(.bluetooth, false)
        XCTAssertEqual(try card(), off)
        controller.setOutputEnabled(true)
        worker.callbacks.onOutputState(.bluetooth, false)
        XCTAssertEqual(try card().artist, controller.view.outputPauseDetail)
        worker.networkHeld = true
        worker.callbacks.onOutputState(nil, false)
        XCTAssertEqual(try card().artist, live.artist)
        XCTAssertEqual(try card().album, "Audio paused")
        worker.networkHeld = false
        worker.callbacks.onPhase(.playing)
        XCTAssertEqual(try card(), deafened)
        controller.toggleFromMediaControls()
        XCTAssertEqual(try card().album, "Paused")
        XCTAssertEqual(try card().rate, 0)
        XCTAssertEqual(worker.closes, [.pause])
        controller.stop()
    }

    // MARK: - Phone settings exchange v1 (D046)

    /// The binding exposes "Play desktop audio" and the session's output only while the session is active and neither
    /// PAUSING nor STOPPING, applies "Play desktop audio" through `setOutputEnabled` (forwarded, but not saved, so the
    /// next Connect keeps the phone's value) and refuses a microphone field. The session itself, Play from PAUSED
    /// included, keeps the Windows value.
    @MainActor
    func testTheLiveBindingExposesAndAppliesPlayDesktopAudio() throws {
        let made = Made()
        let controller = try connectedController(made)
        let store = try XCTUnwrap(made.store)
        let binding = try XCTUnwrap(made.configurations.last?.phoneControl)
        XCTAssertEqual(binding.current(), Self.live(true), "CONNECTING")
        let receiver = try playing(made)
        XCTAssertEqual(binding.current(), Self.live(true))

        try binding.apply(PhoneLiveSettings(outputEnabled: false))
        XCTAssertFalse(controller.view.outputEnabled)
        let off = try XCTUnwrap(NowPlayingPublisher.playbackCard(controller.nowPlayingState))
        XCTAssertEqual(off.artist, "Play desktop audio is off")
        XCTAssertEqual(off.album, "Audio silenced")
        XCTAssertEqual(off.rate, 1)
        XCTAssertTrue(store.load().outputEnabled, "a Windows edit is not saved for the next Connect")
        XCTAssertEqual(receiver.outputEnabled, [false])
        XCTAssertEqual(binding.current(), Self.live(false))
        XCTAssertThrowsError(try binding.apply(PhoneLiveSettings(microphoneMuted: true)), "no microphone")
        XCTAssertThrowsError(try binding.apply(PhoneLiveSettings(outputEnabled: true, microphoneMuted: false)))
        XCTAssertThrowsError(
            try binding.apply(PhoneLiveSettings(outputEnabled: true, output: Self.pin)), "the output has its own hook")
        XCTAssertEqual(receiver.outputEnabled, [false], "a refused command changes nothing")
        XCTAssertTrue(receiver.selections.isEmpty)

        controller.pause()
        XCTAssertNil(binding.current(), "pausing")
        XCTAssertThrowsError(try binding.apply(PhoneLiveSettings(outputEnabled: true)))
        receiver.callbacks.onEnded(StreamEnd(reason: .pause, message: "Paused."))
        XCTAssertNil(binding.current(), "paused: Windows changes nothing until Play")
        let paused = try XCTUnwrap(NowPlayingPublisher.playbackCard(controller.nowPlayingState))
        XCTAssertEqual(paused.artist, NowPlayingPublisher.defaultArtist)
        XCTAssertEqual(paused.album, "Paused")
        XCTAssertEqual(paused.rate, 0)
        XCTAssertTrue(store.load().outputEnabled)

        controller.playFromMediaControls()
        waitUntil { made.configurations.count == 2 }
        let resumed = try XCTUnwrap(made.configurations.last?.phoneControl)
        XCTAssertEqual(resumed.current(), Self.live(false))
        XCTAssertNil(binding.current(), "the earlier session's binding stays empty")
        let resumedReceiver = try playing(made)
        let playingAgain = try XCTUnwrap(NowPlayingPublisher.playbackCard(controller.nowPlayingState))
        XCTAssertEqual(playingAgain.artist, "Play desktop audio is off")
        XCTAssertEqual(playingAgain.album, "Audio silenced")
        XCTAssertEqual(playingAgain.rate, 1)
        controller.setOutputEnabled(false)
        XCTAssertFalse(store.load().outputEnabled, "the phone's own toggle still saves")
        XCTAssertEqual(resumedReceiver.outputEnabled, [false])
        controller.stop()
        XCTAssertNil(resumed.current(), "stopping")
    }

    /// the ON direction: with "Play desktop audio" saved off, a Windows ON plays desktop audio in this session and is
    /// never saved; Play from PAUSED is the same session and keeps the Windows ON; an explicit Connect from PAUSED,
    /// which the UI makes with the saved value, starts OFF again, so Windows changed no later Connect.
    @MainActor
    func testAWindowsPlayDesktopAudioOnLastsOnlyForTheSession() throws {
        let made = Made()
        let controller = try connectedController(made, outputEnabled: false)
        let store = try XCTUnwrap(made.store)
        let binding = try XCTUnwrap(made.configurations.last?.phoneControl)
        XCTAssertEqual(made.configurations.last?.initiallyOutputEnabled, false)
        let receiver = try playing(made)
        XCTAssertEqual(binding.current(), Self.live(false))

        try binding.apply(PhoneLiveSettings(outputEnabled: true))
        XCTAssertTrue(controller.view.outputEnabled)
        XCTAssertEqual(receiver.outputEnabled, [true])
        XCTAssertEqual(binding.current(), Self.live(true))
        XCTAssertFalse(store.load().outputEnabled, "a Windows ON is not saved")

        pauseAndEnd(controller, receiver)
        controller.playFromMediaControls()
        waitUntil { made.configurations.count == 2 }
        XCTAssertEqual(made.configurations.last?.resuming, true)
        XCTAssertEqual(made.configurations.last?.initiallyOutputEnabled, true, "Play from PAUSED keeps the Windows ON")
        XCTAssertEqual(try XCTUnwrap(made.configurations.last?.phoneControl).current(), Self.live(true))
        XCTAssertFalse(store.load().outputEnabled)

        pauseAndEnd(controller, try playing(made))
        controller.connect(
            text: try Self.pairedLink(), fastRecovery: true, baseline: nil, reconnect: true,
            outputEnabled: store.load().outputEnabled, outputSelection: OutputSelection())
        XCTAssertEqual(made.configurations.count, 3)
        XCTAssertEqual(made.configurations.last?.resuming, false, "an explicit Connect")
        XCTAssertEqual(made.configurations.last?.initiallyOutputEnabled, false, "the saved OFF again")
        XCTAssertFalse(controller.view.outputEnabled)
        XCTAssertEqual(try XCTUnwrap(made.configurations.last?.phoneControl).current(), Self.live(false))
        XCTAssertFalse(store.load().outputEnabled)
        controller.stop()
    }

    /// a Windows output choice in PLAYING takes the phone's own `setOutputSelection`: forwarded to the worker (which
    /// keeps playback gated until the new route verifies), adopted by the session and saved like a local choice. So
    /// Play from PAUSED, a Play queued during PAUSING and an interruption resume reuse it and pass the output
    /// preflight; a choice that was only saved ended each of them with `output_reselect`. CONNECTING, SWITCHING and
    /// PAUSED refuse it, nothing reconnects, and "Play desktop audio" is unchanged.
    @MainActor
    func testAWindowsOutputChoiceAppliesToTheRunningSessionAndItsResumes() throws {
        let made = Made()
        let controller = try connectedController(made)
        let store = try XCTUnwrap(made.store)
        let binding = try XCTUnwrap(made.configurations.last?.phoneControl)
        XCTAssertThrowsError(try binding.applyOutput(Self.pin), "CONNECTING")
        let receiver = try playing(made)
        XCTAssertTrue(receiver.selections.isEmpty)

        try binding.applyOutput(Self.pin)
        XCTAssertEqual(receiver.selections, [Self.pin], "the worker's gated, verified switch")
        XCTAssertEqual(controller.view.outputSelection, Self.pin)
        XCTAssertEqual(binding.current(), Self.live(true, Self.pin), "Windows now sees the session's new output")
        XCTAssertEqual(store.restoredOutputSelection(), Self.pin, "saved like a local choice")
        XCTAssertEqual(store.load().preferredOutputKind, .bluetooth)
        XCTAssertEqual(store.selectionGeneration, 0, "not a next-connection save")
        XCTAssertTrue(controller.view.outputEnabled)
        XCTAssertTrue(receiver.outputEnabled.isEmpty, "Play desktop audio untouched")
        XCTAssertEqual(made.configurations.count, 1, "no reconnect")

        receiver.callbacks.onPhase(.switching)
        XCTAssertThrowsError(try binding.applyOutput(OutputSelection()), "SWITCHING")
        XCTAssertEqual(receiver.selections, [Self.pin])
        receiver.callbacks.onPhase(.playing)

        pauseAndEnd(controller, receiver)
        XCTAssertThrowsError(try binding.applyOutput(OutputSelection()), "PAUSED: no live binding")
        controller.playFromMediaControls()
        waitUntil { made.configurations.count == 2 }
        XCTAssertEqual(controller.view.phase, .connecting, "Play from PAUSED passed the output preflight")
        XCTAssertEqual(made.configurations.last?.outputSelection, Self.pin)

        let second = try playing(made)
        controller.pause()
        controller.playFromMediaControls()
        second.callbacks.onEnded(StreamEnd(reason: .pause, message: "Paused."))
        XCTAssertEqual(made.configurations.count, 3)
        XCTAssertEqual(controller.view.phase, .connecting, "a Play queued during PAUSING")
        XCTAssertEqual(made.configurations.last?.outputSelection, Self.pin)

        let third = try playing(made)
        controller.interruptionBegan()
        third.callbacks.onEnded(StreamEnd(reason: .focusTransient, message: "Paused."))
        XCTAssertEqual(controller.view.phase, .interrupted)
        controller.interruptionEnded(shouldResume: true)
        XCTAssertEqual(made.configurations.count, 4)
        XCTAssertEqual(controller.view.phase, .connecting, "an interruption resume")
        XCTAssertEqual(made.configurations.last?.outputSelection, Self.pin)
        XCTAssertEqual(made.configurations.map(\.initiallyOutputEnabled), [true, true, true, true])
        controller.stop()
    }

    /// Stop right after a Windows output choice wins: the worker closes for the user, the binding goes empty and
    /// refuses a later choice, and nothing restarts when the worker ends.
    @MainActor
    func testStopRightAfterAWindowsOutputChoiceWins() throws {
        let made = Made()
        let controller = try connectedController(made)
        let binding = try XCTUnwrap(made.configurations.last?.phoneControl)
        let receiver = try playing(made)
        try binding.applyOutput(Self.pin)
        controller.stop()
        XCTAssertEqual(receiver.closes, [.user])
        XCTAssertNil(binding.current(), "stopping")
        XCTAssertThrowsError(try binding.applyOutput(OutputSelection()))
        XCTAssertEqual(receiver.selections, [Self.pin])
        receiver.callbacks.onEnded(StreamEnd(reason: .user, message: "Stopped."))
        XCTAssertEqual(controller.view.phase, .ended)
        XCTAssertEqual(made.configurations.count, 1, "nothing restarts")
        XCTAssertThrowsError(try binding.applyOutput(OutputSelection()), "ended")
    }

    /// A request to switch and enable playback must leave the previous output silent if the controller refuses
    /// the switch during CONNECTING. Retrying the old command after PLAYING must preserve the rejection.
    @MainActor
    func testCombinedOutputEditWaitsForAnAcceptedSwitch() throws {
        let made = Made()
        let controller = try connectedController(made, outputEnabled: false)
        defer { controller.stop() }
        let receiver = try XCTUnwrap(made.receivers.last)
        let fixture = try PhoneControlFixture(self)
        fixture.route.value = [PhoneControlFixture.bluetooth]
        let adapter = fixture.adapter(binding: try XCTUnwrap(made.configurations.last?.phoneControl))
        let snapshot = adapter.current()
        let output = try XCTUnwrap(snapshot.settings.first { $0.key == PhoneControlKeys.output })
        let bluetooth = try XCTUnwrap(output.choices.last)
        let changes: [(String, ControlJSON.Value)] = [
            (PhoneControlKeys.outputEnabled, .bool(true)), (PhoneControlKeys.output, .string(bluetooth.value)),
        ]
        let command = PhoneControlFixture.command(1, base: snapshot.revision, changes)
        adapter.receiveOnMain(command)
        XCTAssertEqual(adapter.acknowledgment?.status, .rejected)
        XCTAssertFalse(controller.view.outputEnabled)
        XCTAssertTrue(receiver.outputEnabled.isEmpty)
        XCTAssertTrue(receiver.selections.isEmpty)

        receiver.callbacks.onPhase(.playing)
        adapter.receiveOnMain(command)
        XCTAssertEqual(adapter.acknowledgment?.status, .rejected)
        XCTAssertTrue(receiver.outputEnabled.isEmpty)
        XCTAssertTrue(receiver.selections.isEmpty)
        adapter.receiveOnMain(PhoneControlFixture.command(2, base: adapter.current().revision, changes))
        XCTAssertEqual(adapter.acknowledgment?.status, .applied)
        XCTAssertEqual(receiver.selections, [PhoneControlFixture.bluetoothPin])
        XCTAssertEqual(receiver.outputEnabled, [true])
        XCTAssertFalse(try XCTUnwrap(made.store).load().outputEnabled, "the live edit is session-only")
    }

    /// Windows may pin the iPhone speaker under the in-app chooser's rules only: the provider refresh refuses it while
    /// the plan cannot force the speaker, so the command fails and nothing changes; once it can, the speaker switch is
    /// the same gated request as the phone's own.
    @MainActor
    func testAWindowsSpeakerPinFollowsTheChoosersPinnableRule() throws {
        let made = Made()
        made.speakerPinnable = false
        let controller = try connectedController(made)
        let store = try XCTUnwrap(made.store)
        let binding = try XCTUnwrap(made.configurations.last?.phoneControl)
        let receiver = try playing(made)
        let speaker = OutputSelection.restored(.phone)
        XCTAssertThrowsError(try binding.applyOutput(speaker))
        XCTAssertFalse(controller.setOutputSelection(speaker), "the phone's chooser refuses it the same way")
        XCTAssertTrue(receiver.selections.isEmpty)
        XCTAssertEqual(controller.view.outputSelection, OutputSelection())
        XCTAssertEqual(store.restoredOutputSelection(), OutputSelection())

        made.speakerPinnable = true
        try binding.applyOutput(speaker)
        XCTAssertEqual(receiver.selections, [speaker])
        XCTAssertEqual(controller.view.outputSelection, speaker)
        controller.stop()
    }

    /// An automatic route update is saved only while the saved output is the session's previous or new endpoint; an
    /// output saved for the next connection outside this session (modelled with the Windows next-connection save, which
    /// applies only to microphone-only sessions) survives it, and an explicit local choice still saves.
    @MainActor
    func testAnAutomaticOutputUpdateNeverOverwritesAnOutputSavedOutsideTheSession() throws {
        let made = Made()
        let controller = try connectedController(made)
        let store = try XCTUnwrap(made.store)
        let receiver = try playing(made)
        receiver.outputSelectionMatches = true

        // A kind the update will rewrite but that still restores DEFAULT, the session's endpoint: the guard lets a
        // matching update through and it is saved (Android `savedOutput.sameEndpoint(outputSelection)`).
        store.update { previous in
            var next = previous
            next.preferredOutputKind = nil
            return next
        }
        XCTAssertEqual(store.restoredOutputSelection(), OutputSelection())
        receiver.callbacks.onOutputSelection(OutputSelection())
        XCTAssertEqual(store.load().preferredOutputKind, .default, "the saved output was the session's: saved")

        let speaker = OutputSelection.restored(.phone)
        try store.saveForNextConnection(.init(output: speaker))
        receiver.callbacks.onOutputSelection(OutputSelection())
        XCTAssertEqual(store.restoredOutputSelection(), speaker, "the other choice is kept for the next Connect")
        XCTAssertEqual(store.load().preferredOutputKind, .phone)
        XCTAssertEqual(controller.view.outputSelection, OutputSelection(), "the session keeps its route")

        XCTAssertTrue(controller.setOutputSelection(OutputSelection()), "an explicit local choice keeps authority")
        XCTAssertEqual(store.restoredOutputSelection(), OutputSelection())
        receiver.callbacks.onOutputSelection(OutputSelection())
        XCTAssertEqual(store.restoredOutputSelection(), OutputSelection())
        controller.stop()
    }
}
