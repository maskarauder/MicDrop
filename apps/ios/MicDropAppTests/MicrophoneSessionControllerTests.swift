import AVFoundation
import Foundation
import MediaPlayer
import MicDropCore
import XCTest

@testable import MicDrop

/// `MicrophoneSessionController` over a fake worker (Android main `1dcaa7a` parity follow-up): Now Playing follows
/// the worker's actual retained muted capture rather than the keep-alive setting, and the background lease covers
/// microphone-only headset recovery. Creates no audio session, capture or HTTP; the lease backend only counts.
final class MicrophoneSessionControllerTests: XCTestCase {
    private static let usb = AudioPortDescriptor(
        uid: "test-usb", type: MicrophoneKind.PortType.usbAudio, isInput: true)
    private static let headset = AudioPortDescriptor(
        uid: "test-hfp", type: MicrophoneKind.PortType.bluetoothHFP, isInput: true)
    private static let silenced = "Silenced · microphone stopped"
    private static let pin = OutputSelection(
        kind: .bluetooth, portType: RouteOutput.PortType.bluetoothA2DP, uid: "test-bluetooth-output")

    private final class Clock: MonotonicClock, @unchecked Sendable {
        let time = Locked<Int64>(1_000)
        func nowMs() -> Int64 { time.value }
        func advance(_ milliseconds: Int64) { time.withLock { $0 += milliseconds } }
    }

    /// Record permission as iOS reports it now; a test may revoke it mid-session (Settings).
    private final class Permission: MicrophonePermissionProviding, @unchecked Sendable {
        var status: MicrophonePermissions.Status = .granted
        /// Permission prompts requested (Windows must never cause one).
        private(set) var requests = 0
        func request() async -> Bool {
            requests += 1
            return status == .granted
        }
    }

    /// The worker side: keeps the callbacks so the test can publish as the session would (on main).
    private final class Receiver: StreamReceiving {
        let callbacks: SessionCallbacks
        private(set) var closes: [StopReason] = []
        private(set) var outputEnabled: [Bool] = []
        var onOutputChange: (() -> Void)?
        private(set) var muteRequests: [Bool] = []
        /// Every output switch forwarded to this worker (`setOutputSelection`, the gated route change).
        private(set) var selections: [OutputSelection] = []
        var desiredMuted = false
        var protectSpeakerOnResume = false
        var headsetRecoveryPending = false
        var networkHeld = false
        var microphoneRecoveryPending = false
        /// Whether a reported output selection belongs to this worker (`matchesOutputSelection`).
        var outputSelectionMatches = false
        var verifyingOutput = false
        var outputPause: OutputPause?
        init(_ callbacks: SessionCallbacks) { self.callbacks = callbacks }
        func start() {}
        func close(_ reason: StopReason) { closes.append(reason) }
        func setOutputEnabled(_ enabled: Bool) {
            outputEnabled.append(enabled)
            onOutputChange?()
        }
        func setOutputSelection(_ s: OutputSelection) { selections.append(s) }
        func setOutputFocus(_ p: OutputPause?) {}
        func setMicrophoneMuted(_ muted: Bool) {
            muteRequests.append(muted)
            desiredMuted = muted
        }
        var microphoneMuteRequested: Bool { desiredMuted }
        func matchesOutputSelection(_ s: OutputSelection) -> Bool { outputSelectionMatches }
        func matchesOutputState(pause: OutputPause?, protectedSpeaker: Bool) -> Bool {
            pause == outputPause && protectedSpeaker == (pause == .bluetooth)
        }
        func mediaOutputBecomingNoisy() -> Bool { false }
        func outputSwitchPending() -> Bool { verifyingOutput }
        func expireBackgroundSetup() {}
    }

    private final class Made {
        var receivers: [Receiver] = []
        /// Every worker configuration, in Connect order.
        var configurations: [SessionConfiguration] = []
        var tickets: PausedPlaybackStore?
        var unavailableOutput: OutputSelection?
        /// Deliver a route change while the next audio activation is pending.
        var beforeActivationCompletes: (@MainActor () -> Void)?
        var nextAdvanced: AdvancedAudioPreferences?
        var beforeOutputRefreshReturns: (@MainActor () -> Void)?
        /// Background tasks currently begun through the lease backend.
        var leases = 0
        /// `reloadKeepAlive` calls (one per new connection).
        var keepAliveReloads = 0
        /// `rememberOutput` calls (session route updates and local choices).
        var outputSaves = 0
        /// The controller's audio preferences and remembered devices (a temporary directory).
        var store: AudioPreferencesStore?
    }

    /// A controller whose Advanced keep-alive setting is on (the default) unless `keep` says otherwise. Its
    /// remembered output is the temporary store's (`made.store`), as in production. `keepAlive` is the Advanced
    /// store whose saved keep-alive `reloadKeepAlive` makes live (none: only counted); `permission` is granted unless
    /// the test changes it.
    @MainActor
    private func makeController(
        _ made: Made, keep: Bool = true, keepAlive: AdvancedAudioPreferencesStore? = nil,
        permission: Permission = Permission(), clock: Clock = Clock()
    ) throws -> MicrophoneSessionController {
        let advanced = try AdvancedAudioPreferences(keepMicrophoneActiveWhileMuted: keep)
        let directory = FileManager.default.temporaryDirectory.appendingPathComponent(
            "MicDropTests-\(UUID().uuidString)", isDirectory: true)
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
        addTeardownBlock { try? FileManager.default.removeItem(at: directory) }
        let store = AudioPreferencesStore(directory: directory)
        made.store = store
        let lease = BackgroundExecutionLease.Backend(
            begin: { _, _ in
                made.leases += 1
                return made.leases
            }, end: { _ in made.leases -= 1 })
        return MicrophoneSessionController(
            dependencies: MicrophoneSessionController.Dependencies(
                clock: clock, permission: permission,
                inputAvailable: { _ in true },
                outputAvailable: { _, _ in true },
                refreshOutput: { selection, _ in
                    made.beforeOutputRefreshReturns?()
                    return selection == made.unavailableOutput ? nil : selection
                },
                loadPreferences: { store.load() },
                updatePreferences: { change in _ = store.update(change) },
                activateAudio: { _, completion in
                    made.beforeActivationCompletes?()
                    completion(.success)
                },
                deactivateAudio: {},
                makeReceiver: { configuration, callbacks in
                    let receiver = Receiver(callbacks)
                    made.receivers.append(receiver)
                    made.configurations.append(configuration)
                    return receiver
                },
                rememberConnection: { _ in },
                makeLease: { onExpire in BackgroundExecutionLease(name: "test", backend: lease, onExpire: onExpire) },
                observesApplicationState: false,
                restoredOutput: { store.restoredOutputSelection() },
                rememberOutput: { selection in
                    made.outputSaves += 1
                    store.rememberOutput(selection)
                },
                rememberInput: { _ = store.rememberInput($0) },
                advancedAudio: { made.nextAdvanced ?? advanced },
                reloadKeepAlive: {
                    made.keepAliveReloads += 1
                    keepAlive?.reloadLive()
                }))
    }

    private static func pairedLink() throws -> String {
        try ConnectionLink.paired(
            host: "192.168.1.2", port: 8443, hostKey: String(repeating: "ab", count: 32),
            clientKey: String(repeating: "cd", count: 32)
        ).pairedRecord()
    }

    /// Connect, then the worker reports PLAYING with the microphone unmuted.
    @MainActor
    private func connectPlaying(
        _ controller: MicrophoneSessionController, _ made: Made, mode: StreamMode,
        port: AudioPortDescriptor = MicrophoneSessionControllerTests.usb, outputEnabled: Bool = true
    ) throws -> Receiver {
        try controller.connect(
            text: try Self.pairedLink(), mode: mode, input: try XCTUnwrap(MicrophoneSelection(port: port)),
            outputEnabled: outputEnabled, fastRecovery: true, outputSelection: OutputSelection())
        let receiver = try XCTUnwrap(made.receivers.last)
        receiver.callbacks.onPhase(.playing)
        receiver.callbacks.onMicrophoneCaptureEnabled()
        receiver.callbacks.onMicrophoneState(false, false)
        XCTAssertEqual(controller.view.session.phase, .playing)
        XCTAssertFalse(controller.view.muted)
        return receiver
    }

    /// The live settings binding the controller passed to its newest worker.
    private static func binding(_ made: Made) throws -> PhoneControlBinding {
        try XCTUnwrap(made.configurations.last?.phoneControl)
    }

    /// Connect, then the worker reports PLAYING and an applied Mute.
    @MainActor
    private func connectMuted(
        _ controller: MicrophoneSessionController, _ made: Made, mode: StreamMode = .microphone,
        port: AudioPortDescriptor = MicrophoneSessionControllerTests.usb
    ) throws -> Receiver {
        try controller.connect(
            text: try Self.pairedLink(), mode: mode, input: try XCTUnwrap(MicrophoneSelection(port: port)),
            outputEnabled: false, fastRecovery: true, outputSelection: OutputSelection())
        let receiver = try XCTUnwrap(made.receivers.last)
        receiver.callbacks.onPhase(.playing)
        receiver.desiredMuted = true
        receiver.callbacks.onMicrophoneState(true, false)
        XCTAssertEqual(controller.view.session.phase, .playing)
        XCTAssertTrue(controller.view.muted)
        XCTAssertFalse(controller.view.changing)
        return receiver
    }

    /// Connect, the phone's Mute while CONNECTING (before the worker opened capture), then the worker applies it and
    /// reports PLAYING: a live muted session in which the phone never had an unmuted microphone.
    @MainActor
    private func connectMutedBeforeCapture(
        _ controller: MicrophoneSessionController, _ made: Made, mode: StreamMode = .microphone
    ) throws -> Receiver {
        try controller.connect(
            text: try Self.pairedLink(), mode: mode, input: try XCTUnwrap(MicrophoneSelection(port: Self.usb)),
            outputEnabled: true, fastRecovery: true, outputSelection: OutputSelection())
        let receiver = try XCTUnwrap(made.receivers.last)
        XCTAssertEqual(controller.view.session.phase, .connecting)
        controller.setMuted(true)
        XCTAssertEqual(receiver.muteRequests, [true], "the phone's Mute is accepted while connecting")
        receiver.callbacks.onMicrophoneState(true, false)
        receiver.callbacks.onPhase(.playing)
        XCTAssertEqual(controller.view.session.phase, .playing)
        XCTAssertTrue(controller.view.muted)
        XCTAssertFalse(controller.view.changing)
        return receiver
    }

    /// The `live.microphone_muted` value the newest worker's live session advertises now (nil: the field is not
    /// offered); fails unless that session is live.
    @MainActor
    private static func offeredMute(_ made: Made) throws -> Bool? {
        try XCTUnwrap(try binding(made).current(), "a live session").microphoneMuted
    }

    @MainActor
    func testNowPlayingFollowsTheWorkersRetainedCaptureNotTheSetting() throws {
        let made = Made()
        let controller = try makeController(made)
        let first = try connectMuted(controller, made)
        controller.applicationActiveChanged(false)
        XCTAssertFalse(controller.captureRetainedWhileMuted)
        XCTAssertEqual(controller.nowPlayingDetail, Self.silenced, "the setting alone never claims an open microphone")

        first.callbacks.onMicrophoneCaptureRetained(true)
        XCTAssertTrue(controller.captureRetainedWhileMuted)
        XCTAssertEqual(controller.nowPlayingDetail, MicrophoneStatusText.Messages.mutedKeptOpen)
        first.callbacks.onMicrophoneCaptureRetained(false)
        XCTAssertEqual(controller.nowPlayingDetail, Self.silenced, "for example headset recovery paused capture")
        first.callbacks.onMicrophoneCaptureRetained(true)
        controller.applicationActiveChanged(true)
        XCTAssertEqual(controller.nowPlayingDetail, Self.silenced, "never claimed in the foreground")
        controller.applicationActiveChanged(false)
        XCTAssertEqual(controller.nowPlayingDetail, MicrophoneStatusText.Messages.mutedKeptOpen)

        controller.stop()
        XCTAssertFalse(controller.captureRetainedWhileMuted, "Stop clears it")
        first.callbacks.onMicrophoneCaptureRetained(true)
        XCTAssertFalse(controller.captureRetainedWhileMuted, "a stopping worker is ignored")
        first.callbacks.onEnded(StreamEnd(reason: .user, message: "Stopped."))
        XCTAssertEqual(controller.view.session.phase, .ended)

        let second = try connectMuted(controller, made)
        XCTAssertFalse(controller.captureRetainedWhileMuted, "a new receiver starts at false")
        first.callbacks.onMicrophoneCaptureRetained(true)
        XCTAssertFalse(controller.captureRetainedWhileMuted, "a callback from a superseded token is ignored")
        XCTAssertEqual(controller.nowPlayingDetail, Self.silenced)
        second.callbacks.onMicrophoneCaptureRetained(true)
        XCTAssertEqual(controller.nowPlayingDetail, MicrophoneStatusText.Messages.mutedKeptOpen)
        controller.stop()
        second.callbacks.onEnded(StreamEnd(reason: .user, message: "Stopped."))
        XCTAssertFalse(controller.captureRetainedWhileMuted)
    }

    @MainActor
    func testTheSettingOffNeverClaimsAKeptOpenMicrophone() throws {
        let made = Made()
        let controller = try makeController(made, keep: false)
        let receiver = try connectMuted(controller, made)
        controller.applicationActiveChanged(false)
        XCTAssertEqual(controller.nowPlayingDetail, Self.silenced)
        controller.stop()
        receiver.callbacks.onEnded(StreamEnd(reason: .user, message: "Stopped."))
    }

    @MainActor
    func testNowPlayingDistinguishesTheComputersMuteFromStoppingTheMicrophone() throws {
        let made = Made()
        let controller = try makeController(made)
        let worker = try connectPlaying(controller, made, mode: .duplex)
        worker.callbacks.onOutputState(nil, false)
        func card() throws -> NowPlayingPublisher.Card {
            try XCTUnwrap(
                NowPlayingPublisher.microphoneCard(
                    controller.view, title: controller.nowPlayingTitle, detail: controller.nowPlayingDetail))
        }
        let live = try card()
        XCTAssertEqual(live.artist, "Listening · sending USB microphone")
        worker.callbacks.onDiagnostics("Private report")
        worker.callbacks.onStatus("Private session details")
        worker.callbacks.onHostAudioState(true, false)
        XCTAssertEqual(try card().artist, "Mic sending · muted on PC · Listening")
        worker.callbacks.onHostAudioState(true, true)
        XCTAssertEqual(try card().artist, "Mic sending · muted on PC · PC audio silenced")
        XCTAssertEqual(try card().rate, 1)
        XCTAssertFalse(controller.view.muted)
        XCTAssertTrue(worker.muteRequests.isEmpty)

        worker.microphoneRecoveryPending = true
        worker.callbacks.onPhase(.playing)
        XCTAssertEqual(try card().artist, "PC audio silenced · microphone paused")
        XCTAssertEqual(try card().album, "Audio paused")
        worker.microphoneRecoveryPending = false
        worker.callbacks.onHostAudioState(false, true)
        XCTAssertEqual(try card().artist, "PC audio silenced · sending USB microphone")
        worker.callbacks.onHostAudioState(false, false)
        XCTAssertEqual(try card(), live)
        controller.stop()
    }

    @MainActor
    func testDuplexDeafenMatchesTheLockScreenAfterTheWorkerConfirmsMute() throws {
        let made = Made()
        let controller = try makeController(made)
        defer { controller.stop() }
        let worker = try connectPlaying(controller, made, mode: .duplex)
        worker.callbacks.onOutputState(nil, false)
        func card() throws -> NowPlayingPublisher.Card {
            try XCTUnwrap(
                NowPlayingPublisher.microphoneCard(
                    controller.view, title: controller.nowPlayingTitle, detail: controller.nowPlayingDetail))
        }
        let plan = VoiceCommandPlanner.plan(.deafen, state: .init(microphone: controller.view))
        guard case .setDeafened(let output, let mute) = plan.effect else { return XCTFail("Expected Deafen") }
        controller.setOutputEnabled(output)
        XCTAssertEqual(try card().album, SessionPhase.playing.label, "The microphone still sends")
        controller.setMuted(try XCTUnwrap(mute))
        XCTAssertTrue(controller.view.changing)
        worker.callbacks.onMicrophoneState(true, false)
        XCTAssertEqual(try card().artist, Self.silenced)
        XCTAssertEqual(try card().album, Strings.audioSilenced)
        XCTAssertEqual(try card().rate, 1)
        controller.setOutputEnabled(true)
        XCTAssertEqual(try card().album, SessionPhase.playing.label, "Listening with a muted mic")
        XCTAssertEqual(worker.muteRequests, [true])
    }

    @MainActor
    func testComputerAudioNoticesRespectLocalHoldsAndMixableMicrophones() throws {
        var view = MicrophoneView(
            session: SessionView(phase: .playing, hostMuted: true, hostDeafened: true),
            muted: false, mode: .duplex)
        view.session.outputPause = .route
        XCTAssertEqual(MicrophoneStatusText.detail(view), "Mic sending · muted on PC · Playback paused")
        view.session.outputPause = nil
        view.muted = true
        XCTAssertEqual(MicrophoneStatusText.detail(view), "PC audio silenced · microphone muted")
        let silent = NowPlayingPublisher.microphoneCard(
            view, title: "MicDrop", detail: MicrophoneStatusText.detail(view))
        XCTAssertEqual(silent?.album, "Audio paused")
        XCTAssertEqual(silent?.rate, 1)
        view.session.outputPause = .route
        let paused = NowPlayingPublisher.microphoneCard(
            view, title: "MicDrop", detail: MicrophoneStatusText.detail(view))
        XCTAssertEqual(paused?.artist, "Playback paused · microphone muted")
        XCTAssertEqual(paused?.album, "Audio paused")
        view.session.outputPause = nil
        view.session.networkHeld = true
        XCTAssertEqual(MicrophoneStatusText.detail(view), "Playback paused · microphone muted")
        view.session.networkHeld = false
        view.muted = false
        view.session.outputEnabled = false
        XCTAssertEqual(MicrophoneStatusText.detail(view), "Mic sending · muted on PC")
        view.mode = .microphone
        view.session.outputEnabled = true
        XCTAssertNil(
            NowPlayingPublisher.microphoneCard(view, title: "MicDrop", detail: MicrophoneStatusText.detail(view)))
        view.input = MicrophoneSelection(kind: .sco)
        let card = NowPlayingPublisher.microphoneCard(view, title: "MicDrop", detail: MicrophoneStatusText.detail(view))
        XCTAssertEqual(card?.artist, "Mic sending · muted on PC")
        view.muted = true
        XCTAssertEqual(
            MicrophoneStatusText.detail(view, keptOpenForBackground: true),
            MicrophoneStatusText.Messages.mutedKeptOpen)
    }

    @MainActor
    func testNowPlayingStatusWaitsForAudioWithoutChangingThePauseCommand() throws {
        for mode in [StreamMode.microphone, .duplex] {
            for muted in [false, true] {
                var view = MicrophoneView(
                    session: SessionView(phase: .playing), muted: muted, mode: mode,
                    input: MicrophoneSelection(kind: .sco))
                view.microphoneRecoveryPending = true
                let held = try XCTUnwrap(
                    NowPlayingPublisher.microphoneCard(
                        view, title: "MicDrop", detail: MicrophoneStatusText.detail(view)))
                XCTAssertEqual(held.album, "Audio paused")
                XCTAssertEqual(held.rate, 1)
                view.microphoneRecoveryPending = false
                let restored = NowPlayingPublisher.microphoneCard(view, title: "MicDrop", detail: "")
                XCTAssertEqual(restored?.album, SessionPhase.playing.label)
            }
        }
        var media = MicrophoneView(session: SessionView(phase: .playing), muted: false, mode: .duplex)
        media.microphoneRecoveryPending = true
        let listening = NowPlayingPublisher.microphoneCard(media, title: "MicDrop", detail: "")
        XCTAssertEqual(listening?.album, SessionPhase.playing.label)
        media.session.networkHeld = true
        let held = NowPlayingPublisher.microphoneCard(media, title: "MicDrop", detail: "")
        XCTAssertEqual(held?.album, "Audio paused")
    }

    @MainActor
    func testNetworkHoldCanOutlastThePhaseAndMicrophoneVerificationCanOutlastTheHold() throws {
        for port in [Self.usb, Self.headset] {
            let made = Made()
            let controller = try makeController(made)
            let receiver = try connectPlaying(controller, made, mode: .duplex, port: port)
            receiver.callbacks.onOutputState(nil, false)
            receiver.networkHeld = true
            receiver.microphoneRecoveryPending = true
            for phase in [SessionPhase.recovering, .playing] {
                receiver.callbacks.onPhase(phase)
                let held = ControlsDeriver.derive(ControlsInput(mic: controller.view))
                XCTAssertEqual(held.quickListenLabel, "Listen · Paused")
                XCTAssertEqual(held.quickMicLabel, "Mic · Paused")
                XCTAssertFalse(controller.nowPlayingDetail.contains("sending"))
            }
            receiver.networkHeld = false
            receiver.callbacks.onPhase(.playing)
            let verifying = ControlsDeriver.derive(ControlsInput(mic: controller.view))
            XCTAssertEqual(verifying.quickListenActive, port == Self.usb)
            XCTAssertFalse(verifying.quickMicActive)
            XCTAssertFalse(controller.nowPlayingDetail.contains("sending"))
            receiver.microphoneRecoveryPending = false
            receiver.callbacks.onMicrophoneCaptureEnabled()
            let live = ControlsDeriver.derive(ControlsInput(mic: controller.view))
            XCTAssertTrue(live.quickListenActive)
            XCTAssertTrue(live.quickMicActive)
            XCTAssertTrue(controller.nowPlayingDetail.contains("sending"))
            controller.stop()
            receiver.callbacks.onEnded(StreamEnd(reason: .user, message: "Stopped."))
        }
    }

    @MainActor
    func testHeadsetLossPausesTheControlsUntilTheGatesReopenEvenBeforeTheNextHeartbeat() throws {
        for mode in [StreamMode.microphone, .duplex] {
            let made = Made()
            let controller = try makeController(made)
            let receiver = try connectPlaying(controller, made, mode: mode, port: Self.headset)
            receiver.headsetRecoveryPending = true
            receiver.callbacks.onPhase(.routeRecovering)
            receiver.callbacks.onMicrophoneState(false, false)
            let held = ControlsDeriver.derive(ControlsInput(mic: controller.view))
            XCTAssertNil(controller.view.session.outputPause, "the headset owns both gates")
            XCTAssertTrue(held.micToggleEnabled)
            XCTAssertTrue(held.micChecked)
            XCTAssertFalse(held.quickMicActive)
            XCTAssertEqual(held.quickMicLabel, "Mic · Paused")
            XCTAssertTrue(held.microphoneSummary.hasPrefix("Microphone paused · "))
            XCTAssertEqual(held.quickListenLabel, mode == .duplex ? "Listen · Paused" : "Listen · Off")
            XCTAssertFalse(held.quickListenActive)
            XCTAssertEqual(held.outputStateText, mode == .duplex ? "Audio paused" : "Audio silenced")
            XCTAssertFalse(held.resumeDuplex, "the headset returns automatically")
            XCTAssertTrue(controller.nowPlayingDetail.contains("paused"))

            receiver.headsetRecoveryPending = false
            receiver.callbacks.onMicrophoneCaptureEnabled()
            XCTAssertEqual(controller.view.session.phase, .routeRecovering)
            let live = ControlsDeriver.derive(ControlsInput(mic: controller.view))
            XCTAssertTrue(live.quickMicActive)
            XCTAssertEqual(live.quickListenActive, mode == .duplex)
            XCTAssertFalse(controller.nowPlayingDetail.contains("paused"))
            controller.stop()
            receiver.callbacks.onEnded(StreamEnd(reason: .user, message: "Stopped."))
        }
    }

    /// Microphone-only headset recovery pauses capture and has no playout, so ROUTE_RECOVERING holds the lease
    /// (bounded by iOS); duplex keeps playout running silenced and needs it only for an output pause.
    @MainActor
    func testMicrophoneOnlyHeadsetRecoveryHoldsTheBackgroundLease() throws {
        let made = Made()
        let controller = try makeController(made)
        let microphone = try connectMuted(controller, made, port: Self.headset)
        XCTAssertEqual(made.leases, 0, "connected: running audio I/O keeps the app alive")
        microphone.callbacks.onPhase(.routeRecovering)
        XCTAssertEqual(made.leases, 1, "headset recovery: capture paused, no playout")
        microphone.callbacks.onPhase(.playing)
        XCTAssertEqual(made.leases, 0, "released once the headset is restored")
        microphone.callbacks.onPhase(.routeRecovering)
        XCTAssertEqual(made.leases, 1)
        controller.stop()
        microphone.callbacks.onEnded(StreamEnd(reason: .user, message: "Stopped."))
        XCTAssertEqual(made.leases, 0, "Stop ends the lease")

        let duplex = try connectMuted(controller, made, mode: .duplex, port: Self.headset)
        XCTAssertNil(controller.view.session.outputPause)
        XCTAssertEqual(made.leases, 0)
        duplex.callbacks.onPhase(.routeRecovering)
        XCTAssertEqual(made.leases, 0, "duplex headset recovery without an output pause")
        controller.stop()
        duplex.callbacks.onEnded(StreamEnd(reason: .user, message: "Stopped."))
        XCTAssertEqual(made.leases, 0)
    }

    // MARK: - Phone settings exchange v1 (D046)

    /// Microphone-only advertises only the mute and duplex also "Play desktop audio". The mute field disappears while a
    /// change is in flight, and while muted in the background unless a muted capture is already running; a pausing,
    /// stopping, ended or superseded session advertises nothing.
    @MainActor
    func testLiveFieldsFollowTheModeTheChangeStateAndTheBackgroundRule() throws {
        let made = Made()
        let controller = try makeController(made)
        let microphone = try connectPlaying(controller, made, mode: .microphone)
        let binding = try Self.binding(made)
        XCTAssertEqual(binding.current(), PhoneLiveSettings(microphoneMuted: false))
        controller.applicationActiveChanged(false)
        XCTAssertEqual(binding.current(), PhoneLiveSettings(microphoneMuted: false), "Mute is offered in background")
        controller.setMuted(true)
        XCTAssertEqual(binding.current(), PhoneLiveSettings(), "a mute in flight hides the field")
        microphone.callbacks.onMicrophoneState(true, false)
        XCTAssertEqual(binding.current(), PhoneLiveSettings(), "muted in the background, no capture running")
        microphone.callbacks.onMicrophoneCaptureRetained(true)
        XCTAssertEqual(binding.current(), PhoneLiveSettings(microphoneMuted: true), "the muted capture runs")
        microphone.callbacks.onMicrophoneCaptureRetained(false)
        XCTAssertEqual(binding.current(), PhoneLiveSettings())
        controller.applicationActiveChanged(true)
        XCTAssertEqual(binding.current(), PhoneLiveSettings(microphoneMuted: true), "foreground")
        controller.stop()
        XCTAssertNil(binding.current(), "stopping")
        microphone.callbacks.onEnded(StreamEnd(reason: .user, message: "Stopped."))
        XCTAssertNil(binding.current(), "ended")

        let duplex = try connectPlaying(controller, made, mode: .duplex)
        let duplexBinding = try Self.binding(made)
        XCTAssertEqual(
            duplexBinding.current(),
            PhoneLiveSettings(
                outputEnabled: true, microphoneMuted: false, output: OutputSelection(), outputAppliesLive: true))
        XCTAssertNil(binding.current(), "an earlier session's binding stays empty")
        controller.handleInterruption(began: true, shouldResume: false)
        XCTAssertNil(duplexBinding.current(), "pausing")
        duplex.callbacks.onEnded(StreamEnd(reason: .focusTransient, message: "Paused."))
        XCTAssertEqual(controller.view.session.phase, .interrupted)
        XCTAssertNil(duplexBinding.current(), "interrupted")
        controller.stop()
    }

    @MainActor
    func testLocalMuteSupersedesAnUnconfirmedUnmuteAndItsLateCallback() throws {
        for phase in [SessionPhase.playing, .recovering] {
            let made = Made()
            let controller = try makeController(made)
            let receiver = try connectPlaying(controller, made, mode: .duplex)
            let binding = try Self.binding(made)
            let store = try XCTUnwrap(made.store)
            controller.setMuted(true)
            receiver.callbacks.onMicrophoneState(true, false)
            controller.setMuted(false)
            receiver.callbacks.onPhase(phase)
            XCTAssertTrue(controller.view.changing)
            XCTAssertNil(binding.current()?.microphoneMuted)

            controller.setMuted(true)
            XCTAssertEqual(receiver.muteRequests, [true, false, true])
            XCTAssertFalse(store.load().microphoneEnabled)
            receiver.callbacks.onMicrophoneState(false, false)
            XCTAssertTrue(controller.view.muted)
            XCTAssertTrue(controller.view.changing, "the stale Unmute cannot acknowledge Mute")
            XCTAssertThrowsError(try binding.apply(PhoneLiveSettings(microphoneMuted: false)))
            receiver.callbacks.onMicrophoneState(true, false)
            XCTAssertTrue(controller.view.muted)
            XCTAssertFalse(controller.view.changing)
            controller.stop()
            receiver.callbacks.onEnded(StreamEnd(reason: .user, message: "Stopped."))
        }
    }

    /// Windows Mute and Unmute go through `setMuted` (its guard, the worker's gated flow) and "Play desktop audio"
    /// through `setOutputEnabled`; a field the session does not advertise now is refused with no state change. Only
    /// a Windows Mute is saved (`microphoneEnabled = false`); an unmute and the output change end with the session.
    @MainActor
    func testWindowsLiveChangesUseTheControllersOwnGuardedPaths() throws {
        let made = Made()
        let controller = try makeController(made)
        let duplex = try connectPlaying(controller, made, mode: .duplex)
        let binding = try Self.binding(made)
        let store = try XCTUnwrap(made.store)
        store.update { previous in
            var next = previous
            next.microphoneEnabled = true
            return next
        }

        try binding.apply(PhoneLiveSettings(microphoneMuted: true))
        XCTAssertTrue(controller.view.muted)
        XCTAssertTrue(controller.view.changing)
        XCTAssertEqual(duplex.muteRequests, [true])
        XCTAssertFalse(store.load().microphoneEnabled, "a Windows Mute is saved like the phone's own")
        duplex.callbacks.onMicrophoneState(true, false)
        try binding.apply(PhoneLiveSettings(microphoneMuted: false))
        XCTAssertEqual(duplex.muteRequests, [true, false], "the worker verifies and reopens the authorized capture")
        XCTAssertFalse(controller.view.muted)
        XCTAssertFalse(store.load().microphoneEnabled, "a Windows unmute is never saved")
        duplex.callbacks.onMicrophoneState(false, false)

        try binding.apply(PhoneLiveSettings(outputEnabled: false))
        XCTAssertFalse(controller.view.session.outputEnabled)
        XCTAssertEqual(duplex.outputEnabled, [false])
        XCTAssertTrue(store.load().outputEnabled, "a Windows output edit is never saved")

        controller.setMuted(true)
        XCTAssertThrowsError(try binding.apply(PhoneLiveSettings(microphoneMuted: false)), "a change in flight")
        XCTAssertEqual(duplex.muteRequests, [true, false, true])
        controller.stop()
        duplex.callbacks.onEnded(StreamEnd(reason: .user, message: "Stopped."))
        XCTAssertThrowsError(try binding.apply(PhoneLiveSettings(outputEnabled: true)), "an ended session")
        XCTAssertTrue(store.load().outputEnabled)

        let microphone = try connectPlaying(controller, made, mode: .microphone)
        XCTAssertThrowsError(
            try Self.binding(made).apply(PhoneLiveSettings(outputEnabled: true)), "microphone-only has no output")
        XCTAssertTrue(microphone.outputEnabled.isEmpty)
        XCTAssertTrue(store.load().outputEnabled)
        controller.setMuted(true)
        microphone.callbacks.onMicrophoneState(true, false)
        controller.setMuted(false)
        XCTAssertEqual(microphone.muteRequests, [true, false])
        XCTAssertTrue(store.load().microphoneEnabled, "the phone's own Unmute still saves")
        controller.stop()
    }

    /// The phone muted (saved off), Windows unmuted this session: after Stop the saved preference still says off, so
    /// the next Connect is playback-only and no Windows command reaches a new connection's microphone.
    @MainActor
    func testAWindowsUnmuteDoesNotCarryIntoTheNextConnect() throws {
        let made = Made()
        let controller = try makeController(made)
        let store = try XCTUnwrap(made.store)
        store.update { previous in
            var next = previous
            next.microphoneEnabled = true
            return next
        }
        let microphone = try connectPlaying(controller, made, mode: .microphone)
        controller.setMuted(true)
        microphone.callbacks.onMicrophoneState(true, false)
        XCTAssertFalse(store.load().microphoneEnabled, "the phone's Mute is saved")

        try Self.binding(made).apply(PhoneLiveSettings(microphoneMuted: false))
        XCTAssertEqual(microphone.muteRequests, [true, false])
        microphone.callbacks.onMicrophoneState(false, false)
        XCTAssertFalse(controller.view.muted, "this session is unmuted")
        controller.stop()
        microphone.callbacks.onEnded(StreamEnd(reason: .user, message: "Stopped."))

        XCTAssertFalse(store.load().microphoneEnabled)
        XCTAssertEqual(store.load().connectionMode, .playback, "the next Connect starts no microphone")
    }

    /// for "Play desktop audio" in duplex: the phone turned it off (saved, so the next Connect would be
    /// microphone-only), Windows turns it on for this session, and a duplex focus resume keeps the Windows ON. After
    /// Stop the saved preferences still pick microphone-only, so the Windows edit changed no later Connect's mode.
    @MainActor
    func testAWindowsPlayDesktopAudioOnLeavesTheNextConnectionModeUnchanged() throws {
        let made = Made()
        let controller = try makeController(made)
        let store = try XCTUnwrap(made.store)
        store.update { previous in
            var next = previous
            next.microphoneEnabled = true
            return next
        }
        XCTAssertEqual(store.load().connectionMode, .duplex)
        let duplex = try connectPlaying(controller, made, mode: .duplex)
        controller.setOutputEnabled(false)
        XCTAssertEqual(duplex.outputEnabled, [false])
        XCTAssertEqual(store.load().connectionMode, .microphone, "the phone's own toggle is saved")

        try Self.binding(made).apply(PhoneLiveSettings(outputEnabled: true))
        XCTAssertTrue(controller.view.session.outputEnabled)
        XCTAssertEqual(duplex.outputEnabled, [false, true])
        XCTAssertFalse(store.load().outputEnabled, "a Windows ON is not saved")

        controller.handleInterruption(began: true, shouldResume: false)
        duplex.callbacks.onEnded(StreamEnd(reason: .focusTransient, message: "Paused."))
        XCTAssertEqual(controller.view.session.phase, .interrupted)
        controller.handleInterruption(began: false, shouldResume: true)
        XCTAssertEqual(made.configurations.map(\.resuming), [false, true], "the duplex focus resume")
        XCTAssertEqual(made.configurations.last?.initiallyOutputEnabled, true, "the session keeps the Windows ON")
        let resumed = try XCTUnwrap(made.receivers.last)
        resumed.callbacks.onPhase(.playing)
        XCTAssertEqual(try Self.binding(made).current()?.outputEnabled, true)
        controller.stop()
        resumed.callbacks.onEnded(StreamEnd(reason: .user, message: "Stopped."))

        XCTAssertFalse(store.load().outputEnabled)
        XCTAssertTrue(store.load().microphoneEnabled)
        XCTAssertEqual(store.load().connectionMode, .microphone, "the next Connect is the phone's choice")
    }

    /// Initial remote/trickle setup suspends network audio before the first microphone control. That path publishes the
    /// user's unmuted request with `pending: false` even though capture never ran (`suspendForNetwork`). A Mute before
    /// media becomes ready must therefore still leave Windows unable to start the first capture.
    @MainActor
    func testANetworkHoldBeforeCaptureDoesNotAuthorizeWindowsUnmute() throws {
        for mode in [StreamMode.microphone, .duplex] {
            let made = Made()
            let controller = try makeController(made)
            try controller.connect(
                text: try Self.pairedLink(), mode: mode, input: .builtIn,
                outputEnabled: true, fastRecovery: true, outputSelection: OutputSelection())
            let receiver = try XCTUnwrap(made.receivers.last)
            receiver.callbacks.onMicrophoneState(false, false)
            controller.setMuted(true)
            receiver.callbacks.onMicrophoneState(true, false)
            receiver.callbacks.onPhase(.playing)

            XCTAssertNil(try Self.offeredMute(made), "\(mode): a desired-state report is not capture evidence")
            XCTAssertThrowsError(try Self.binding(made).apply(PhoneLiveSettings(microphoneMuted: false)))
            XCTAssertEqual(receiver.muteRequests, [true], "Windows must not start the first capture")
            XCTAssertTrue(controller.view.muted)
            controller.stop()
            receiver.callbacks.onEnded(StreamEnd(reason: .user, message: "Stopped."))
        }
    }

    /// a Mute tapped while connecting lets the session reach PLAYING without ever opening capture, so Windows is
    /// offered no Unmute, even in the foreground, and an unmute command is refused with no mute request and nothing
    /// saved. Once the phone itself unmutes, the field appears and stays after the phone mutes again.
    @MainActor
    func testWindowsGetsNoUnmuteUntilThePhoneItselfOpenedCapture() throws {
        for mode in [StreamMode.microphone, .duplex] {
            let made = Made()
            let controller = try makeController(made)
            let store = try XCTUnwrap(made.store)
            let receiver = try connectMutedBeforeCapture(controller, made, mode: mode)
            let binding = try Self.binding(made)
            XCTAssertNil(try Self.offeredMute(made), "\(mode): the phone never opened capture")
            XCTAssertThrowsError(try binding.apply(PhoneLiveSettings(microphoneMuted: false)), "\(mode)")
            XCTAssertEqual(receiver.muteRequests, [true], "\(mode): no mute request reached the worker")
            XCTAssertTrue(controller.view.muted)
            XCTAssertFalse(store.load().microphoneEnabled, "\(mode): only the phone's Mute was saved")

            controller.setMuted(false)
            XCTAssertNil(try Self.offeredMute(made), "\(mode): the phone's unmute is in flight")
            receiver.callbacks.onMicrophoneCaptureEnabled()
            receiver.callbacks.onMicrophoneState(false, false)
            XCTAssertEqual(try Self.offeredMute(made), false, "\(mode): the phone opened capture")
            controller.setMuted(true)
            receiver.callbacks.onMicrophoneState(true, false)
            XCTAssertEqual(try Self.offeredMute(made), true, "\(mode): Windows may now unmute this session")
            try binding.apply(PhoneLiveSettings(microphoneMuted: false))
            XCTAssertEqual(receiver.muteRequests, [true, false, true, false])
            XCTAssertFalse(controller.view.muted)
            controller.stop()
            receiver.callbacks.onEnded(StreamEnd(reason: .user, message: "Stopped."))
        }
    }

    /// A verified capture may finish on the worker just before the phone mutes on main. Its queued evidence still
    /// belongs to this session; neither desired-state reports nor retained muted capture can supply that evidence.
    @MainActor
    func testVerifiedCaptureEvidenceSurvivesALaterLocalMuteButNotStopOrANewSession() throws {
        let made = Made()
        let controller = try makeController(made)
        let first = try connectMutedBeforeCapture(controller, made)
        first.callbacks.onMicrophoneCaptureRetained(true)
        XCTAssertNil(try Self.offeredMute(made), "muted keep-alive is not a phone-enabled microphone")

        controller.setMuted(false)
        // Route recovery allows a safety Mute while Unmute is pending. The worker opened capture, then the
        // phone muted before main dequeued its success notification.
        first.callbacks.onPhase(.routeRecovering)
        controller.setMuted(true)
        first.callbacks.onMicrophoneCaptureEnabled()
        first.callbacks.onMicrophoneState(true, false)
        XCTAssertEqual(try Self.offeredMute(made), true, "actual capture history survives a later local Mute")
        controller.stop()
        first.callbacks.onMicrophoneCaptureEnabled()
        XCTAssertNil(try Self.binding(made).current(), "a stopping session cannot publish authorization")
        first.callbacks.onEnded(StreamEnd(reason: .user, message: "Stopped."))

        let next = try connectMutedBeforeCapture(controller, made)
        first.callbacks.onMicrophoneCaptureEnabled()
        XCTAssertNil(try Self.offeredMute(made), "an older receiver cannot authorize the new session")
        XCTAssertThrowsError(try Self.binding(made).apply(PhoneLiveSettings(microphoneMuted: false)))
        XCTAssertEqual(next.muteRequests, [true])
        controller.stop()
        next.callbacks.onEnded(StreamEnd(reason: .user, message: "Stopped."))
    }

    /// The phone-enabled capture belongs to the authorized session: it survives the input-switch replacement and a
    /// duplex focus resume, whose new workers start muted and never report an unmuted microphone themselves, and it
    /// ends with Stop, so after the next Connect a Mute tapped while connecting again leaves Windows no Unmute.
    @MainActor
    func testThePhoneEnabledCaptureSurvivesTheSessionsReplacementsButNotStop() throws {
        let made = Made()
        let controller = try makeController(made)
        let first = try connectPlaying(controller, made, mode: .microphone)
        controller.setMuted(true)
        first.callbacks.onMicrophoneState(true, false)
        XCTAssertEqual(try Self.offeredMute(made), true)

        let token = try XCTUnwrap(controller.inputActionToken())
        XCTAssertTrue(controller.switchInput(.builtIn, expectedToken: token))
        first.callbacks.onEnded(StreamEnd(reason: .pause, message: "Paused."))
        XCTAssertEqual(made.configurations.count, 2, "the replacement connection started")
        XCTAssertEqual(made.configurations.last?.initiallyMicrophoneMuted, true)
        let replacement = try XCTUnwrap(made.receivers.last)
        replacement.desiredMuted = true
        replacement.callbacks.onMicrophoneState(true, false)
        replacement.callbacks.onPhase(.playing)
        XCTAssertEqual(try Self.offeredMute(made), true, "input switch: the same authorized session")
        try Self.binding(made).apply(PhoneLiveSettings(microphoneMuted: false))
        XCTAssertEqual(replacement.muteRequests, [false], "the replacement reopens the authorized capture")
        controller.stop()
        replacement.callbacks.onEnded(StreamEnd(reason: .user, message: "Stopped."))

        let duplex = try connectPlaying(controller, made, mode: .duplex)
        controller.setMuted(true)
        duplex.callbacks.onMicrophoneState(true, false)
        controller.handleInterruption(began: true, shouldResume: false)
        duplex.callbacks.onEnded(StreamEnd(reason: .focusTransient, message: "Paused."))
        XCTAssertEqual(controller.view.session.phase, .interrupted)
        controller.handleInterruption(began: false, shouldResume: true)
        XCTAssertEqual(made.configurations.last?.resuming, true, "focus resume")
        XCTAssertEqual(made.configurations.last?.initiallyMicrophoneMuted, true)
        let resumed = try XCTUnwrap(made.receivers.last)
        resumed.desiredMuted = true
        resumed.callbacks.onMicrophoneState(true, false)
        resumed.callbacks.onPhase(.playing)
        XCTAssertEqual(try Self.offeredMute(made), true, "duplex resume: the same authorized session")
        controller.stop()
        resumed.callbacks.onEnded(StreamEnd(reason: .user, message: "Stopped."))

        let next = try connectMutedBeforeCapture(controller, made, mode: .duplex)
        XCTAssertNil(try Self.offeredMute(made), "Stop ended the session's authorization")
        XCTAssertThrowsError(try Self.binding(made).apply(PhoneLiveSettings(microphoneMuted: false)))
        XCTAssertEqual(next.muteRequests, [true])
        controller.stop()
    }

    /// Capture authorization reads permission at every snapshot and apply, not only at Connect. With record permission
    /// revoked during a session (Settings), Mute is still offered and applied while the microphone is on, but the muted
    /// session offers Windows no Unmute and an unmute command is refused with no mute request.
    @MainActor
    func testRevokedPermissionWithdrawsTheWindowsUnmute() throws {
        let made = Made()
        let permission = Permission()
        let controller = try makeController(made, permission: permission)
        let duplex = try connectPlaying(controller, made, mode: .duplex)
        let binding = try Self.binding(made)
        permission.status = .denied
        XCTAssertEqual(try Self.offeredMute(made), false, "the Mute direction is unchanged")
        try binding.apply(PhoneLiveSettings(microphoneMuted: true))
        XCTAssertEqual(duplex.muteRequests, [true])
        duplex.callbacks.onMicrophoneState(true, false)
        XCTAssertNil(try Self.offeredMute(made), "no Unmute without permission")
        XCTAssertThrowsError(try binding.apply(PhoneLiveSettings(microphoneMuted: false)))
        XCTAssertEqual(duplex.muteRequests, [true], "nothing reached the worker")
        XCTAssertTrue(controller.view.muted)
        permission.status = .undetermined
        XCTAssertNil(try Self.offeredMute(made), "only a granted permission counts")
        permission.status = .granted
        XCTAssertEqual(try Self.offeredMute(made), true, "read live, not cached")
        controller.stop()
    }

    /// With in a muted microphone-only session whose **Keep microphone active while muted in background** is off: in
    /// the background its worker releases capture (`MicrophoneBackgroundKeepAliveTests`), so no audio I/O runs and iOS
    /// may suspend MicDrop, which then stops sending `/status` and Windows' row goes stale. Phone control does nothing
    /// to stay alive or reopen the microphone: the Windows snapshot withdraws `live.microphone_muted` as soon as
    /// MicDrop leaves the foreground, an unmute naming it (current or stale editor) is rejected, and no mute request,
    /// capture start, permission prompt, background task or reconnect follows. Back in the foreground the Unmute is
    /// offered again.
    @MainActor
    func testABackgroundMutedSessionWithoutKeepAliveWithdrawsTheWindowsUnmute() throws {
        let fixture = try PhoneControlFixture(self)
        let made = Made()
        let permission = Permission()
        let controller = try makeController(made, keep: false, permission: permission)
        let microphone = try connectPlaying(controller, made, mode: .microphone)
        controller.setMuted(true)
        microphone.callbacks.onMicrophoneState(true, false)
        let adapter = fixture.adapter(binding: try Self.binding(made))
        func mute(_ snapshot: PhoneSettingsSnapshot) -> PhoneSetting? {
            snapshot.settings.first { $0.key == PhoneControlKeys.microphoneMuted }
        }
        let foreground = adapter.current()
        XCTAssertEqual(mute(foreground)?.value, .bool(true), "foreground: Windows may unmute")

        controller.applicationActiveChanged(false)
        microphone.callbacks.onMicrophoneCaptureRetained(false)
        XCTAssertFalse(controller.captureRetainedWhileMuted)
        XCTAssertEqual(controller.nowPlayingDetail, Self.silenced)
        let background = adapter.current()
        XCTAssertTrue(background.enabled, "the session is still live")
        XCTAssertNil(mute(background), "withdrawn in the background")
        XCTAssertNotEqual(background.revision, foreground.revision, "a stale editor must reload")
        XCTAssertNil(background.hostValidationError())
        let unmute: [(String, ControlJSON.Value)] = [(PhoneControlKeys.microphoneMuted, .bool(false))]
        adapter.receiveOnMain(PhoneControlFixture.command(1, base: background.revision, unmute))
        XCTAssertEqual(adapter.acknowledgment?.status, .rejected)
        XCTAssertEqual(adapter.acknowledgment?.message, PhoneControlSession.invalidValueText)
        adapter.receiveOnMain(PhoneControlFixture.command(2, base: foreground.revision, unmute))
        XCTAssertEqual(adapter.acknowledgment?.message, PhoneControlSession.staleText)
        XCTAssertEqual(microphone.muteRequests, [true], "no request reached the worker: no capture start")
        XCTAssertTrue(controller.view.muted)
        XCTAssertEqual(permission.requests, 0, "no permission prompt")
        XCTAssertEqual(made.leases, 0, "no background task of its own")
        XCTAssertEqual(made.configurations.count, 1, "no reconnect")

        controller.applicationActiveChanged(true)
        XCTAssertEqual(mute(adapter.current())?.value, .bool(true), "foreground again")
        controller.stop()
    }

    @MainActor
    func testMediaResetCancelsDuplexResumeAndInputReplacementDuringTeardown() throws {
        enum Pending: CaseIterable { case resume, focusGain, inputSwitch }
        for pending in Pending.allCases {
            let made = Made()
            let controller = try makeController(made)
            let receiver = try connectPlaying(controller, made, mode: .duplex)
            let token = try XCTUnwrap(controller.inputActionToken())
            let coordinator = try makeCoordinator(
                microphone: controller, clock: Clock(), store: try XCTUnwrap(made.store))
            if pending == .inputSwitch {
                XCTAssertTrue(controller.switchInput(.builtIn, expectedToken: token))
            } else {
                controller.handleInterruption(began: true, shouldResume: false)
                if pending == .resume {
                    controller.resume()
                } else {
                    controller.handleInterruption(began: false, shouldResume: true)
                }
            }
            // A worker already closing for Pause retains its first reason and ignores the reset.
            let original = try XCTUnwrap(receiver.closes.first)
            coordinator.handle(.mediaServicesWereReset)
            XCTAssertEqual(controller.view.session.phase, .stopping, "\(pending)")
            receiver.callbacks.onEnded(StreamEnd(reason: original, message: original.message))
            XCTAssertEqual(controller.view.session.phase, .ended)
            XCTAssertEqual(controller.view.session.failureId, token)
            XCTAssertFalse(controller.view.ownsSession)
            XCTAssertEqual(made.configurations.count, 1, "\(pending) must wait for an explicit Connect")
        }
    }

    @MainActor
    func testMediaResetDuringMicrophoneSetupStopsTheWorkerBeforeItStartsAudio() throws {
        let made = Made()
        let controller = try makeController(made)
        try controller.connect(
            text: try Self.pairedLink(), mode: .microphone, input: .builtIn,
            outputEnabled: false, fastRecovery: true, outputSelection: OutputSelection())
        let receiver = try XCTUnwrap(made.receivers.first)
        XCTAssertEqual(controller.view.session.phase, .connecting)
        controller.mediaServicesWereReset()
        XCTAssertEqual(receiver.closes, [.failure])
        receiver.callbacks.onPhase(.playing)
        XCTAssertEqual(controller.view.session.phase, .stopping)
        let failure = "The selected microphone stopped unexpectedly."
        receiver.callbacks.onEnded(StreamEnd(reason: .failure, message: failure))
        XCTAssertEqual(controller.view.session.phase, .ended)
        XCTAssertEqual(controller.view.session.message, failure)
        XCTAssertNotNil(controller.view.session.failureId)
    }

    @MainActor
    func testInputChangeDeadlineKeepsTheWorkerFailureOrReportsTimeoutWithStopFeedback() throws {
        for reason in [StopReason.pause, .failure] {
            for delay in [Int64(19_999), 20_000, 20_001] {
                let made = Made()
                let clock = Clock()
                let controller = try makeController(made, clock: clock)
                let worker = try connectPlaying(controller, made, mode: .duplex)
                let token = try XCTUnwrap(controller.inputActionToken())
                XCTAssertTrue(controller.switchInput(.builtIn, expectedToken: token))
                clock.advance(delay)
                let suffix = ReportText.StopConfirmation.retryOnConnect.suffix
                let detail = reason == .failure ? "USB input failed.\nChoose a different microphone." : "Paused."
                let end = StreamEnd(reason: reason, message: detail + suffix, diagnostics: "worker report")
                worker.callbacks.onEnded(end)
                if reason == .pause && delay < MicrophoneSessionController.inputChangeTimeoutMs {
                    XCTAssertEqual(made.configurations.count, 2)
                    XCTAssertEqual(made.configurations.last?.resume, .automatic)
                    worker.callbacks.onEnded(end)
                    XCTAssertEqual(made.configurations.count, 2)
                    controller.stop()
                } else {
                    let expected = reason == .failure ? detail : MicrophoneStatusText.Messages.switchTimedOut
                    XCTAssertEqual(controller.view.session.phase, .ended)
                    XCTAssertEqual(controller.view.session.message, expected + suffix)
                    XCTAssertEqual(controller.view.session.diagnostics, "worker report")
                    XCTAssertNotNil(controller.view.session.failureId)
                    XCTAssertFalse(controller.view.canResume)
                    XCTAssertTrue(controller.view.muted)
                    XCTAssertEqual(made.configurations.count, 1)
                }
            }
        }
    }

    @MainActor
    func testInterruptionDuringInputChangeCannotReviveAnExpiredSwitch() throws {
        for delay in [Int64(19_999), 20_000, 20_001] {
            for focusReturnsFirst in [false, true] {
                let made = Made()
                let clock = Clock()
                let controller = try makeController(made, clock: clock)
                let worker = try connectPlaying(controller, made, mode: .duplex)
                let token = try XCTUnwrap(controller.inputActionToken())
                XCTAssertTrue(controller.switchInput(.builtIn, expectedToken: token))

                // An interruption can reach the main actor before a delayed switch timer.
                clock.advance(delay)
                controller.handleInterruption(began: true, shouldResume: false)
                clock.advance(10)
                if focusReturnsFirst { controller.handleInterruption(began: false, shouldResume: true) }
                let suffix = ReportText.StopConfirmation.retryOnConnect.suffix
                worker.callbacks.onEnded(StreamEnd(reason: .pause, message: StopReason.pause.message + suffix))
                if !focusReturnsFirst { controller.handleInterruption(began: false, shouldResume: true) }

                if delay < MicrophoneSessionController.inputChangeTimeoutMs {
                    XCTAssertEqual(made.configurations.count, 2)
                    XCTAssertEqual(made.configurations.last?.resume, .focusRegain)
                    controller.stop()
                } else {
                    XCTAssertEqual(made.configurations.count, 1)
                    XCTAssertEqual(controller.view.session.phase, .ended)
                    let expected = MicrophoneStatusText.Messages.switchTimedOut + suffix
                    XCTAssertEqual(controller.view.session.message, expected)
                    XCTAssertEqual(controller.view.session.failureId, token)
                    XCTAssertFalse(controller.view.canResume)
                    XCTAssertTrue(controller.view.muted)
                }
            }
        }
    }

    @MainActor
    func testInterruptionDuringInputChangePreservesStopAndWorkerFailure() throws {
        for userStopped in [false, true] {
            let made = Made()
            let clock = Clock()
            let controller = try makeController(made, clock: clock)
            let worker = try connectPlaying(controller, made, mode: .duplex)
            let token = try XCTUnwrap(controller.inputActionToken())
            XCTAssertTrue(controller.switchInput(.builtIn, expectedToken: token))
            clock.advance(MicrophoneSessionController.inputChangeTimeoutMs)
            if userStopped { controller.stop() }
            controller.handleInterruption(began: true, shouldResume: false)
            controller.handleInterruption(began: false, shouldResume: true)
            let suffix = ReportText.StopConfirmation.retryOnConnect.suffix
            let failure = "USB input failed."
            let reason: StopReason = userStopped ? .pause : .failure
            let message = userStopped ? StopReason.pause.message : failure
            worker.callbacks.onEnded(StreamEnd(reason: reason, message: message + suffix))

            let expected = userStopped ? StopReason.user.message : failure
            XCTAssertEqual(controller.view.session.message, expected + suffix)
            XCTAssertEqual(controller.view.session.failureId, userStopped ? nil : token)
            XCTAssertEqual(controller.view.session.phase, .ended)
            XCTAssertEqual(made.configurations.count, 1)
        }
    }

    @MainActor
    func testInputChangePermissionLossKeepsTheStopWarningAndRequiresExplicitConnect() throws {
        let made = Made()
        let permission = Permission()
        let controller = try makeController(made, permission: permission)
        let worker = try connectPlaying(controller, made, mode: .microphone)
        let token = try XCTUnwrap(controller.inputActionToken())
        XCTAssertTrue(controller.switchInput(.builtIn, expectedToken: token))
        permission.status = .denied
        let suffix = ReportText.StopConfirmation.watchdog.suffix
        worker.callbacks.onEnded(StreamEnd(reason: .pause, message: "Paused." + suffix, diagnostics: "report"))
        XCTAssertEqual(controller.view.session.phase, .ended)
        XCTAssertEqual(controller.view.session.message, MicrophoneStatusText.Messages.switchReconnectFailed + suffix)
        XCTAssertEqual(controller.view.session.diagnostics, "report")
        XCTAssertNotNil(controller.view.session.failureId)
        XCTAssertFalse(controller.view.canResume)
        XCTAssertTrue(controller.view.muted)
        XCTAssertEqual(made.configurations.count, 1)
        XCTAssertEqual(permission.requests, 0)
    }

    @MainActor
    func testStopDuringDuplexPauseCleanupPreservesConfirmationAndWorkerFailure() throws {
        for reason in [StopReason.focusTransient, .failure] {
            let made = Made()
            let controller = try makeController(made)
            let receiver = try connectPlaying(controller, made, mode: .duplex)
            controller.handleInterruption(began: true, shouldResume: false)
            controller.resume()
            controller.stop()
            let suffix = ReportText.StopConfirmation.retryOnConnect.suffix
            receiver.callbacks.onEnded(
                StreamEnd(reason: reason, message: reason.message + suffix, diagnostics: "worker report"))
            XCTAssertEqual(controller.view.session.phase, .ended)
            let expected = reason == .failure ? reason.message : StopReason.user.message
            XCTAssertEqual(controller.view.session.message, expected + suffix)
            XCTAssertEqual(controller.view.session.failureId != nil, reason == .failure)
            XCTAssertEqual(controller.view.session.diagnostics, "worker report")
            XCTAssertFalse(controller.view.canResume)
            XCTAssertEqual(made.configurations.count, 1)
        }
    }

    /// A call can outlast the duplex worker. Losing wired headphones then must still protect the
    /// next worker from playing desktop audio on the built-in speaker.
    @MainActor
    func testDuplexHeadphoneLossBetweenWorkersProtectsTheSpeakerOnResume() throws {
        enum Loss: CaseIterable { case none, interrupted, paused, reactivating, speakerChosenAfterLoss }
        let input = AudioPortDescriptor(uid: "mic", type: MicrophoneKind.PortType.builtInMic, isInput: true)
        let unplug = AudioSessionEventMonitor.Event.routeChanged(
            .init(
                reasonRawValue: AVAudioSession.RouteChangeReason.oldDeviceUnavailable.rawValue,
                previousOutputs: [RouteOutput(portType: RouteOutput.PortType.headphones, uid: "wired")],
                currentOutputs: [RouteOutput(portType: RouteOutput.PortType.builtInSpeaker, uid: "speaker")],
                previousInputs: [input], currentInputs: [input]))
        for loss in Loss.allCases {
            let made = Made()
            let clock = Clock()
            let controller = try makeController(made, clock: clock)
            let coordinator = try makeCoordinator(
                microphone: controller, clock: clock, store: try XCTUnwrap(made.store))
            let worker = try connectPlaying(controller, made, mode: .duplex, port: input)
            coordinator.handle(.interruptionBegan(.default))
            worker.callbacks.onEnded(StreamEnd(reason: .focusTransient, message: "Paused."))
            XCTAssertEqual(controller.view.session.phase, .interrupted)
            if loss == .paused { coordinator.handle(.interruptionEnded(shouldResume: false)) }
            switch loss {
            case .none: break
            case .reactivating:
                made.beforeActivationCompletes = { [weak coordinator] in coordinator?.handle(unplug) }
            case .interrupted, .paused, .speakerChosenAfterLoss:
                coordinator.handle(unplug)
                if loss == .speakerChosenAfterLoss { XCTAssertTrue(controller.setOutputSelection(.restored(.phone))) }
            }
            XCTAssertEqual(made.configurations.count, 1)
            if loss == .paused {
                controller.resume()
            } else {
                coordinator.handle(.interruptionEnded(shouldResume: true))
            }
            XCTAssertEqual(made.configurations.count, 2)
            let resumed = try XCTUnwrap(made.configurations.last)
            XCTAssertEqual(resumed.resume, loss == .paused ? .manual : .focusRegain)
            XCTAssertTrue(resumed.initiallyOutputEnabled)
            XCTAssertEqual(resumed.outputSelection.kind, loss == .speakerChosenAfterLoss ? .phone : .default)
            let policy = DefaultOutputPolicy(resumed.outputSelection, protectedSpeaker: resumed.protectedDefaultSpeaker)
            policy.observe([.phone])
            let shouldHold = loss != .none && loss != .speakerChosenAfterLoss
            XCTAssertEqual(resumed.protectedDefaultSpeaker, shouldHold, "\(loss)")
            XCTAssertEqual(policy.held, shouldHold, "\(loss)")
            policy.observe([.wired])
            XCTAssertFalse(policy.held)
            controller.stop()
        }
    }

    @MainActor
    func testLeavingADuplexHeadsetProtectsTheSpeakerAcrossInputChangesAndResumes() throws {
        enum Loss: CaseIterable { case noNotification, recovering, switching, interrupted, paused, afterPausedSwitch }
        for loss in Loss.allCases {
            for enabled in [true, false] {
                let made = Made()
                let controller = try makeController(made)
                defer { controller.stop() }
                let worker = try connectPlaying(controller, made, mode: .duplex, port: Self.headset)
                if !enabled { controller.setOutputEnabled(false) }
                controller.setMuted(true)
                worker.callbacks.onMicrophoneState(true, false)
                if loss == .recovering {
                    worker.headsetRecoveryPending = true
                    worker.callbacks.onPhase(.routeRecovering)
                } else if loss == .interrupted || loss == .paused || loss == .afterPausedSwitch {
                    controller.handleInterruption(began: true, shouldResume: false)
                    worker.callbacks.onEnded(StreamEnd(reason: .focusTransient, message: "Paused."))
                    if loss != .interrupted { controller.handleInterruption(began: false, shouldResume: false) }
                }
                if loss == .recovering || loss == .interrupted || loss == .paused {
                    controller.outputDeviceUnavailable()
                }
                let token = try XCTUnwrap(controller.inputActionToken())
                XCTAssertTrue(controller.switchInput(.builtIn, expectedToken: token))
                if loss == .switching || loss == .afterPausedSwitch { controller.outputDeviceUnavailable() }
                // The old headset worker cannot clear protection while the new route is pending.
                worker.callbacks.onOutputState(nil, false)
                XCTAssertEqual(made.configurations.count, 1)
                switch loss {
                case .interrupted: controller.handleInterruption(began: false, shouldResume: true)
                case .paused, .afterPausedSwitch: controller.resume()
                default: worker.callbacks.onEnded(StreamEnd(reason: .pause, message: "Paused."))
                }
                XCTAssertEqual(made.configurations.count, 2)
                let next = try XCTUnwrap(made.configurations.last)
                XCTAssertEqual(next.microphoneSelection, .builtIn)
                XCTAssertTrue(next.initiallyMicrophoneMuted)
                XCTAssertEqual(next.initiallyOutputEnabled, enabled)
                XCTAssertEqual(next.outputSelection, .default)
                let policy = DefaultOutputPolicy(next.outputSelection, protectedSpeaker: next.protectedDefaultSpeaker)
                policy.observe([.phone])
                XCTAssertTrue(policy.held, "\(loss), audio enabled: \(enabled)")
                policy.observe([.bluetooth])
                XCTAssertFalse(policy.held)
            }
        }
    }

    @MainActor
    func testDuplexHeadsetProtectionRespectsSpeakerChoiceBeforeAndAfterInputSwitch() throws {
        for speakerFirst in [true, false] {
            let made = Made()
            let controller = try makeController(made)
            let worker = try connectPlaying(controller, made, mode: .duplex, port: Self.headset)
            let speaker = OutputSelection.restored(.phone)
            if speakerFirst { XCTAssertTrue(controller.setOutputSelection(speaker)) }
            let token = try XCTUnwrap(controller.inputActionToken())
            XCTAssertTrue(controller.switchInput(.builtIn, expectedToken: token))
            worker.callbacks.onEnded(StreamEnd(reason: .pause, message: "Paused."))
            let next = try XCTUnwrap(made.receivers.last)
            next.callbacks.onPhase(.playing)
            XCTAssertEqual(made.configurations.last?.protectedDefaultSpeaker, !speakerFirst)
            if !speakerFirst {
                XCTAssertTrue(controller.setOutputSelection(speaker))
                XCTAssertEqual(next.selections, [speaker])
            }
            controller.handleInterruption(began: true, shouldResume: false)
            next.callbacks.onEnded(StreamEnd(reason: .focusTransient, message: "Paused."))
            controller.handleInterruption(began: false, shouldResume: true)
            XCTAssertEqual(made.configurations.count, 3)
            XCTAssertEqual(made.configurations.last?.outputSelection, speaker)
            XCTAssertEqual(made.configurations.last?.protectedDefaultSpeaker, false)
            controller.stop()
        }
    }

    @MainActor
    func testHeadsetRouteNoticesLeaveTheSameInputAndUnrelatedSessionsAlone() throws {
        for mode in [StreamMode.microphone, .duplex] {
            let made = Made()
            let controller = try makeController(made)
            var worker = try connectPlaying(controller, made, mode: mode, port: Self.headset)
            controller.outputDeviceUnavailable()
            let same = try XCTUnwrap(MicrophoneSelection(port: Self.headset))
            XCTAssertTrue(controller.switchInput(same, expectedToken: try XCTUnwrap(controller.inputActionToken())))
            XCTAssertTrue(worker.closes.isEmpty)
            if mode == .duplex {
                controller.handleInterruption(began: true, shouldResume: false)
                worker.callbacks.onEnded(StreamEnd(reason: .focusTransient, message: "Paused."))
                controller.handleInterruption(began: false, shouldResume: true)
                XCTAssertEqual(made.configurations.last?.microphoneSelection, same)
                XCTAssertEqual(made.configurations.last?.protectedDefaultSpeaker, false)
                worker = try XCTUnwrap(made.receivers.last)
                worker.callbacks.onPhase(.playing)
            }
            let token = try XCTUnwrap(controller.inputActionToken())
            XCTAssertTrue(controller.switchInput(.builtIn, expectedToken: token))
            worker.callbacks.onEnded(StreamEnd(reason: .pause, message: "Paused."))
            XCTAssertEqual(made.configurations.last?.protectedDefaultSpeaker, mode == .duplex)
            controller.stop()
            made.receivers.last?.callbacks.onEnded(StreamEnd(reason: .user, message: "Stopped."))
            _ = try connectPlaying(controller, made, mode: .duplex)
            XCTAssertEqual(made.configurations.last?.protectedDefaultSpeaker, false)
            controller.stop()
        }
    }

    @MainActor
    func testDuplexOutputVerificationKeepsTheMicrophoneStatusIndependent() throws {
        let made = Made()
        let controller = try makeController(made)
        defer { controller.stop() }
        let worker = try connectPlaying(controller, made, mode: .duplex)
        worker.callbacks.onOutputState(nil, false)
        worker.verifyingOutput = true
        XCTAssertTrue(controller.setOutputSelection(Self.pin))
        // The output gate closes before the main queue receives the phase. The microphone stays open.
        XCTAssertTrue(controller.view.session.outputPaused)
        worker.callbacks.onPhase(.switching)
        let controls = ControlsDeriver.derive(ControlsInput(mic: controller.view))
        XCTAssertEqual(controls.quickListenLabel, "Listen · Paused")
        XCTAssertTrue(controls.quickMicActive)
        XCTAssertEqual(controller.nowPlayingDetail, "Playback paused · sending USB microphone")
        XCTAssertTrue(worker.muteRequests.isEmpty)
        XCTAssertTrue(worker.closes.isEmpty)

        worker.networkHeld = true
        worker.callbacks.onPhase(.switching)
        XCTAssertEqual(controller.nowPlayingDetail, "Playback paused · microphone paused")
        worker.networkHeld = false
        worker.microphoneRecoveryPending = true
        worker.callbacks.onPhase(.switching)
        XCTAssertEqual(controller.nowPlayingDetail, "Playback paused · microphone paused")
        worker.microphoneRecoveryPending = false
        worker.callbacks.onMicrophoneCaptureEnabled()
        XCTAssertEqual(controller.nowPlayingDetail, "Playback paused · sending USB microphone")

        // Verification can finish before the next phase update.
        worker.verifyingOutput = false
        worker.outputSelectionMatches = true
        worker.callbacks.onOutputSelection(Self.pin)
        XCTAssertFalse(controller.view.session.outputPaused)
        XCTAssertEqual(controller.nowPlayingDetail, "Listening · sending USB microphone")
        worker.callbacks.onPhase(.playing)
        XCTAssertTrue(controller.switchInput(.builtIn, expectedToken: try XCTUnwrap(controller.inputActionToken())))
        XCTAssertTrue(controller.view.session.outputPaused)
        XCTAssertEqual(controller.nowPlayingDetail, "Changing audio device · audio gated")
    }

    @MainActor
    func testDuplexOutputVerificationHonorsMuteAndTheConfiguredBluetoothWait() throws {
        let made = Made()
        let controller = try makeController(made)
        defer { controller.stop() }
        let worker = try connectPlaying(controller, made, mode: .duplex)
        worker.callbacks.onOutputState(nil, false)
        worker.verifyingOutput = true
        XCTAssertTrue(controller.setOutputSelection(Self.pin))
        worker.callbacks.onPhase(.switching)
        controller.setMuted(true)
        XCTAssertEqual(worker.muteRequests, [true])
        XCTAssertFalse(controller.nowPlayingDetail.contains("sending"))
        worker.callbacks.onMicrophoneState(true, false)
        XCTAssertEqual(controller.nowPlayingDetail, "Playback paused · microphone muted")
        worker.outputPause = .selectedBluetooth
        worker.callbacks.onOutputState(.selectedBluetooth, false)
        worker.callbacks.onPhase(.routeRecovering)
        XCTAssertEqual(controller.view.session.outputPause, .selectedBluetooth)
        XCTAssertEqual(controller.nowPlayingDetail, "Playback paused · microphone muted")
        controller.setOutputEnabled(false)
        XCTAssertEqual(controller.nowPlayingDetail, Self.silenced)
    }

    @MainActor
    func testDuplexReplacementDoesNotReviveTheClosedWorkersBluetoothWait() throws {
        enum Next: CaseIterable { case inputSwitch, focusReturn, resume }
        for next in Next.allCases {
            let made = Made()
            let controller = try makeController(made)
            defer { controller.stop() }
            let worker = try connectPlaying(controller, made, mode: .duplex)
            XCTAssertTrue(controller.setOutputSelection(Self.pin))
            worker.outputPause = .selectedBluetooth
            worker.callbacks.onOutputState(.selectedBluetooth, false)
            worker.callbacks.onPhase(.routeRecovering)
            let wait = try XCTUnwrap(controller.view.session.outputPauseDetail)
            XCTAssertTrue(wait.contains("seconds"))
            made.nextAdvanced = try AdvancedAudioPreferences(bluetoothRecoveryMs: 7_500)
            var activating: SessionView?
            made.beforeActivationCompletes = { [weak controller] in activating = controller?.view.session }
            if next == .inputSwitch {
                let token = try XCTUnwrap(controller.inputActionToken())
                XCTAssertTrue(controller.switchInput(.builtIn, expectedToken: token))
                XCTAssertTrue(controller.view.session.outputPaused)
                XCTAssertNotEqual(controller.view.session.outputPauseDetail, wait)
                worker.callbacks.onEnded(StreamEnd(reason: .pause, message: "Paused."))
            } else {
                controller.handleInterruption(began: true, shouldResume: false)
                worker.callbacks.onEnded(StreamEnd(reason: .focusTransient, message: "Paused."))
                XCTAssertNil(controller.view.session.outputPauseDetail)
                controller.handleInterruption(began: false, shouldResume: next == .focusReturn)
                if next == .resume { controller.resume() }
            }
            let pending = try XCTUnwrap(activating)
            XCTAssertEqual(pending.phase, .connecting)
            XCTAssertNil(pending.outputPauseDetail)
            XCTAssertNil(pending.bluetoothRecoveryMs)
            XCTAssertEqual(made.configurations.last?.outputSelection, Self.pin)
            worker.callbacks.onOutputState(.selectedBluetooth, false)
            XCTAssertNil(controller.view.session.outputPauseDetail)
            let replacement = try XCTUnwrap(made.receivers.last)
            replacement.outputPause = .selectedBluetooth
            replacement.callbacks.onOutputState(.selectedBluetooth, false)
            let fresh = OutputPause.selectedBluetooth.detail(bluetoothRecoveryMs: 7_500)
            XCTAssertEqual(controller.view.session.outputPauseDetail, fresh)
            let controls = ControlsDeriver.derive(ControlsInput(mic: controller.view))
            XCTAssertTrue(controls.outputHelp.contains(fresh))
            XCTAssertTrue(controls.statusText.contains(fresh))
        }
    }

    @MainActor
    func testDuplexSpeakerWarningSurvivesPauseUntilAnExplicitChoice() throws {
        let builtIn = AudioPortDescriptor(uid: "mic", type: MicrophoneKind.PortType.builtInMic, isInput: true)
        for chooseSpeaker in [false, true] {
            let made = Made()
            let controller = try makeController(made)
            defer { controller.stop() }
            let worker = try connectPlaying(controller, made, mode: .duplex, port: builtIn)
            worker.outputPause = .bluetooth
            worker.callbacks.onOutputState(.bluetooth, true)
            controller.handleInterruption(began: true, shouldResume: false)
            worker.callbacks.onEnded(StreamEnd(reason: .focusTransient, message: "Paused."))
            controller.handleInterruption(began: false, shouldResume: false)
            XCTAssertEqual(controller.view.session.outputPauseDetail, OutputPause.bluetooth.detail)
            let choice: OutputSelection = chooseSpeaker ? .restored(.phone) : .default
            XCTAssertTrue(controller.setOutputSelection(choice))
            XCTAssertTrue(controller.view.session.outputPaused)
            let warning = chooseSpeaker ? nil : OutputPause.bluetooth.detail
            XCTAssertEqual(controller.view.session.outputPauseDetail, warning)
            made.beforeActivationCompletes = { [weak controller] in
                XCTAssertEqual(controller?.view.session.outputPauseDetail, warning)
            }
            controller.resume()
            XCTAssertEqual(made.configurations.last?.protectedDefaultSpeaker, !chooseSpeaker)
            XCTAssertEqual(made.configurations.last?.outputSelection, choice)
        }
    }

    @MainActor
    func testDuplexReplacementUsesTheClosedWorkersHeadphoneRoute() throws {
        enum Next: CaseIterable { case inputSwitch, focusReturn, resume }
        enum Output: CaseIterable { case headphones, unchanged, speaker }
        for next in Next.allCases {
            for output in Output.allCases {
                let made = Made()
                let controller = try makeController(made)
                let worker = try connectPlaying(controller, made, mode: .duplex)
                controller.setMuted(true)
                worker.callbacks.onMicrophoneState(true, false)
                // The route callback has not reached the main queue when the worker closes.
                worker.protectSpeakerOnResume = output != .unchanged
                if output == .speaker { XCTAssertTrue(controller.setOutputSelection(.restored(.phone))) }
                if next == .inputSwitch {
                    let token = try XCTUnwrap(controller.inputActionToken())
                    XCTAssertTrue(controller.switchInput(.builtIn, expectedToken: token))
                    worker.callbacks.onEnded(StreamEnd(reason: .pause, message: "Paused."))
                } else {
                    controller.handleInterruption(began: true, shouldResume: false)
                    worker.callbacks.onEnded(StreamEnd(reason: .focusTransient, message: "Paused."))
                    controller.handleInterruption(began: false, shouldResume: next == .focusReturn)
                    if next == .resume { controller.resume() }
                }
                XCTAssertEqual(made.configurations.count, 2)
                let replacement = try XCTUnwrap(made.configurations.last)
                XCTAssertTrue(replacement.initiallyMicrophoneMuted)
                XCTAssertTrue(replacement.initiallyOutputEnabled)
                XCTAssertEqual(replacement.protectedDefaultSpeaker, output == .headphones, "\(next) \(output)")
                controller.stop()
            }
        }
    }

    @MainActor
    func testBluetoothReturnBeforeDuplexCloseRetiresTheTemporarySpeaker() throws {
        for switchingInput in [false, true] {
            for returned in [false, true] {
                let made = Made()
                let controller = try makeController(made)
                let worker = try connectPlaying(controller, made, mode: .duplex)
                controller.setMuted(true)
                worker.callbacks.onMicrophoneState(true, false)
                XCTAssertTrue(controller.setOutputSelection(.fallbackSpeaker()))
                // The worker returns to protected default before its callback reaches the main actor.
                worker.protectSpeakerOnResume = returned
                if switchingInput {
                    let token = try XCTUnwrap(controller.inputActionToken())
                    XCTAssertTrue(controller.switchInput(.builtIn, expectedToken: token))
                } else {
                    controller.handleInterruption(began: true, shouldResume: false)
                }
                if returned { worker.callbacks.onOutputSelection(.default) }
                worker.callbacks.onEnded(StreamEnd(reason: .pause, message: "Paused."))
                if !switchingInput { controller.handleInterruption(began: false, shouldResume: true) }
                XCTAssertEqual(made.configurations.count, 2)
                let next = try XCTUnwrap(made.configurations.last)
                XCTAssertTrue(next.initiallyMicrophoneMuted)
                XCTAssertEqual(next.outputSelection, returned ? .default : .fallbackSpeaker())
                XCTAssertEqual(next.protectedDefaultSpeaker, returned)
                controller.stop()
            }
        }
    }

    @MainActor
    func testHeadphoneProtectionDoesNotAuthorizeDuplexResume() throws {
        for revoked in [false, true] {
            let made = Made()
            let clock = Clock()
            let permission = Permission()
            let controller = try makeController(made, permission: permission, clock: clock)
            let worker = try connectPlaying(controller, made, mode: .duplex)
            worker.protectSpeakerOnResume = true
            controller.handleInterruption(began: true, shouldResume: false)
            worker.callbacks.onEnded(StreamEnd(reason: .focusTransient, message: "Paused."))
            if revoked { permission.status = .denied } else { clock.advance(300_000) }
            controller.handleInterruption(began: false, shouldResume: true)
            XCTAssertEqual(made.configurations.count, 1)
            XCTAssertEqual(permission.requests, 0)
            XCTAssertEqual(controller.view.session.phase, .ended)
            XCTAssertTrue(controller.view.muted)
        }
    }

    @MainActor
    func testPermanentLossShowsDuplexResumeBeforeOrAfterWorkerCleanup() throws {
        for lossFirst in [false, true] {
            let made = Made()
            let controller = try makeController(made)
            let worker = try connectPlaying(controller, made, mode: .duplex)
            controller.handleInterruption(began: true, shouldResume: false)
            if lossFirst { controller.handleInterruption(began: false, shouldResume: false) }
            let suffix = ReportText.StopConfirmation.retryOnConnect.suffix
            worker.callbacks.onEnded(
                StreamEnd(reason: .focusTransient, message: StopReason.focusTransient.message + suffix))
            if !lossFirst { controller.handleInterruption(began: false, shouldResume: false) }
            XCTAssertEqual(controller.view.session.phase, .paused)
            let expected = SessionLifecycle.Messages.duplexPaused(automatic: false) + suffix
            XCTAssertEqual(controller.view.session.message, expected)
            XCTAssertTrue(ControlsDeriver.derive(ControlsInput(mic: controller.view)).statusText.hasSuffix(expected))
            XCTAssertTrue(controller.view.canResume)
            XCTAssertFalse(controller.view.muted)
            XCTAssertEqual(made.configurations.count, 1)
            controller.stop()
        }
    }

    /// The resume hint (`SessionConfiguration.resume`) marks duplex resumes (`focusRegain` for focus return, `manual`
    /// for Resume from PAUSED and a Resume queued during PAUSING, `MicrophoneService.kt:389`) and the input-switch
    /// replacement (`automatic`, `:483`); an explicit Connect sends none. Only an explicit Connect makes the saved
    /// keep-alive live; resumes and the replacement keep the session's.
    @MainActor
    func testOnlyDuplexResumesCarryTheResumeHint() throws {
        let made = Made()
        let controller = try makeController(made)
        let first = try connectPlaying(controller, made, mode: .duplex)
        XCTAssertEqual(made.configurations.map(\.resume), [nil], "Connect")

        controller.handleInterruption(began: true, shouldResume: false)
        first.callbacks.onEnded(StreamEnd(reason: .focusTransient, message: "Paused."))
        XCTAssertEqual(controller.view.session.phase, .interrupted)
        controller.handleInterruption(began: false, shouldResume: true)
        XCTAssertEqual(made.configurations.map(\.resume), [nil, .focusRegain], "focus return")

        let second = try XCTUnwrap(made.receivers.last)
        second.callbacks.onPhase(.playing)
        controller.handleInterruption(began: true, shouldResume: false)
        controller.handleInterruption(began: false, shouldResume: false)
        second.callbacks.onEnded(StreamEnd(reason: .focusPermanent, message: "Paused."))
        XCTAssertEqual(controller.view.session.phase, .paused)
        controller.resume()
        XCTAssertEqual(made.configurations.map(\.resume), [nil, .focusRegain, .manual], "Resume from PAUSED")

        let third = try XCTUnwrap(made.receivers.last)
        third.callbacks.onPhase(.playing)
        controller.handleInterruption(began: true, shouldResume: false)
        controller.resume()
        XCTAssertEqual(made.configurations.count, 3, "queued until the worker ended")
        third.callbacks.onEnded(StreamEnd(reason: .focusTransient, message: "Paused."))
        XCTAssertEqual(made.configurations.map(\.resume), [nil, .focusRegain, .manual, .manual], "queued Resume")

        let fourth = try XCTUnwrap(made.receivers.last)
        fourth.callbacks.onPhase(.playing)
        let token = try XCTUnwrap(controller.inputActionToken())
        XCTAssertTrue(controller.switchInput(.builtIn, expectedToken: token))
        XCTAssertNil(try Self.binding(made).current(), "a worker superseded by the input switch changes nothing")
        fourth.callbacks.onEnded(StreamEnd(reason: .pause, message: "Paused."))
        XCTAssertEqual(
            made.configurations.map(\.resume), [nil, .focusRegain, .manual, .manual, .automatic], "input switch")
        XCTAssertEqual(made.keepAliveReloads, 1, "the first Connect only")

        let fifth = try XCTUnwrap(made.receivers.last)
        controller.stop()
        fifth.callbacks.onEnded(StreamEnd(reason: .user, message: "Stopped."))
        _ = try connectPlaying(controller, made, mode: .duplex)
        XCTAssertNil(made.configurations.last?.resume, "Connect after Stop")
        XCTAssertEqual(made.keepAliveReloads, 2)
        controller.stop()
    }

    /// A Windows keep-alive edit made during a microphone-only session stays held through the user's input switch,
    /// whose replacement connection belongs to the same session, and becomes live only at the next explicit Connect, so
    /// the switch cannot turn on a muted background capture.
    @MainActor
    func testAWindowsKeepAliveEditWaitsForTheNextConnectNotAnInputSwitch() throws {
        let directory = FileManager.default.temporaryDirectory.appendingPathComponent(
            "MicDropTests-\(UUID().uuidString)", isDirectory: true)
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
        addTeardownBlock { try? FileManager.default.removeItem(at: directory) }
        let advanced = AdvancedAudioPreferencesStore(directory: directory)
        try advanced.save(try AdvancedAudioPreferences(keepMicrophoneActiveWhileMuted: false))
        let made = Made()
        let controller = try makeController(made, keepAlive: advanced)
        let first = try connectPlaying(controller, made, mode: .microphone)
        XCTAssertEqual(made.keepAliveReloads, 1)

        try advanced.saveForNextConnection(try AdvancedAudioPreferences(keepMicrophoneActiveWhileMuted: true))
        XCTAssertFalse(advanced.liveKeepMicrophoneActive())
        let token = try XCTUnwrap(controller.inputActionToken())
        XCTAssertTrue(controller.switchInput(.builtIn, expectedToken: token))
        first.callbacks.onEnded(StreamEnd(reason: .pause, message: "Paused."))
        XCTAssertEqual(made.configurations.count, 2, "the replacement connection started")
        XCTAssertFalse(advanced.liveKeepMicrophoneActive(), "an input switch is not the next Connect")
        XCTAssertEqual(made.keepAliveReloads, 1)

        let second = try XCTUnwrap(made.receivers.last)
        controller.stop()
        second.callbacks.onEnded(StreamEnd(reason: .user, message: "Stopped."))
        _ = try connectPlaying(controller, made, mode: .microphone)
        XCTAssertTrue(advanced.liveKeepMicrophoneActive(), "the next Connect adopts the Windows edit")
        XCTAssertEqual(made.keepAliveReloads, 2)
        controller.stop()
    }

    /// with, through the adapter and this controller's real binding: one Windows command saves
    /// `audio.keep_microphone_active` for the next connection and switches the duplex session's output now. The output
    /// change is the in-session switch, never a Connect, so the held keep-alive edit stays held through it, a duplex
    /// focus resume and an input switch (`keepAliveReloads` stays 1), and becomes live only at the next explicit
    /// Connect (here microphone-only, the mode the keep-alive serves).
    @MainActor
    func testAWindowsOutputChangeNeverMakesAHeldKeepAliveEditLive() throws {
        let fixture = try PhoneControlFixture(self)
        try fixture.advanced.save(try AdvancedAudioPreferences(keepMicrophoneActiveWhileMuted: false))
        fixture.route.value = [PhoneControlFixture.speaker, PhoneControlFixture.bluetooth]
        let made = Made()
        let controller = try makeController(made, keepAlive: fixture.advanced)
        let duplex = try connectPlaying(controller, made, mode: .duplex)
        XCTAssertEqual(made.keepAliveReloads, 1)
        let adapter = fixture.adapter(binding: try Self.binding(made))
        let snapshot = adapter.current()
        let output = try XCTUnwrap(snapshot.settings.first { $0.key == PhoneControlKeys.output })
        XCTAssertEqual(output.effect, .live)
        let bluetooth = try XCTUnwrap(output.choices.last)
        XCTAssertEqual(bluetooth.label, "Bluetooth media output 1 · Synthetic output")
        let changes: [(String, ControlJSON.Value)] = [
            (PhoneControlKeys.keepMicrophoneActive, .bool(true)), (PhoneControlKeys.output, .string(bluetooth.value)),
        ]
        adapter.receiveOnMain(PhoneControlFixture.command(1, base: snapshot.revision, changes))
        XCTAssertEqual(adapter.acknowledgment?.status, .applied)
        XCTAssertEqual(adapter.acknowledgment?.message, PhoneControlSession.savedText)
        XCTAssertEqual(duplex.selections, [PhoneControlFixture.bluetoothPin], "the output switched now")
        XCTAssertEqual(controller.view.session.outputSelection, PhoneControlFixture.bluetoothPin)
        XCTAssertTrue(fixture.advanced.load().keepMicrophoneActiveWhileMuted, "saved for the next connection")
        XCTAssertFalse(fixture.advanced.liveKeepMicrophoneActive(), "the running session keeps its keep-alive")
        XCTAssertEqual(made.keepAliveReloads, 1)
        XCTAssertEqual(made.configurations.count, 1, "no reconnect")

        controller.handleInterruption(began: true, shouldResume: false)
        duplex.callbacks.onEnded(StreamEnd(reason: .focusTransient, message: "Paused."))
        controller.handleInterruption(began: false, shouldResume: true)
        XCTAssertEqual(made.configurations.map(\.resuming), [false, true], "the duplex focus resume")
        XCTAssertEqual(made.configurations.last?.outputSelection, PhoneControlFixture.bluetoothPin)
        let resumed = try XCTUnwrap(made.receivers.last)
        resumed.callbacks.onPhase(.playing)
        let token = try XCTUnwrap(controller.inputActionToken())
        XCTAssertTrue(controller.switchInput(.builtIn, expectedToken: token))
        resumed.callbacks.onEnded(StreamEnd(reason: .pause, message: "Paused."))
        XCTAssertEqual(made.configurations.count, 3, "the input-switch replacement started")
        XCTAssertFalse(fixture.advanced.liveKeepMicrophoneActive())
        XCTAssertEqual(made.keepAliveReloads, 1, "neither the output change, the resume nor the switch reloaded it")

        let replacement = try XCTUnwrap(made.receivers.last)
        controller.stop()
        replacement.callbacks.onEnded(StreamEnd(reason: .user, message: "Stopped."))
        _ = try connectPlaying(controller, made, mode: .microphone)
        XCTAssertEqual(made.keepAliveReloads, 2)
        XCTAssertTrue(fixture.advanced.liveKeepMicrophoneActive(), "the next Connect adopts the Windows edit")
        controller.stop()
    }

    /// in duplex with a phone, wired or USB microphone: a Windows output choice takes the phone's own
    /// `setOutputSelection` and the worker switches now. Mute, the change state, "Play desktop audio", permission and
    /// the keep-alive are untouched, nothing reconnects, and the choice is saved like a local one, so a duplex resume
    /// and an input switch pass their output preflight (a choice that was only saved failed the resume with
    /// `duplexResumeFailed` and refused the switch). CONNECTING and a superseded, switching worker refuse it.
    @MainActor
    func testAWindowsOutputChoiceSwitchesANonBluetoothDuplexSessionLive() throws {
        let made = Made()
        let permission = Permission()
        let controller = try makeController(made, permission: permission)
        let store = try XCTUnwrap(made.store)
        try controller.connect(
            text: try Self.pairedLink(), mode: .duplex, input: try XCTUnwrap(MicrophoneSelection(port: Self.usb)),
            outputEnabled: true, fastRecovery: true, outputSelection: OutputSelection())
        XCTAssertThrowsError(try Self.binding(made).applyOutput(Self.pin), "CONNECTING")
        let duplex = try XCTUnwrap(made.receivers.last)
        duplex.callbacks.onPhase(.playing)
        duplex.callbacks.onMicrophoneState(false, false)
        let binding = try Self.binding(made)
        XCTAssertEqual(binding.current()?.output, OutputSelection())
        XCTAssertEqual(binding.current()?.outputAppliesLive, true)

        try binding.applyOutput(Self.pin)
        XCTAssertEqual(duplex.selections, [Self.pin], "the worker's gated, verified switch")
        XCTAssertEqual(controller.view.session.outputSelection, Self.pin)
        XCTAssertEqual(binding.current()?.output, Self.pin)
        XCTAssertEqual(store.restoredOutputSelection(), Self.pin, "saved like a local choice")
        XCTAssertEqual(store.selectionGeneration, 0, "not a next-connection save")
        XCTAssertFalse(controller.view.muted)
        XCTAssertFalse(controller.view.changing)
        XCTAssertTrue(duplex.muteRequests.isEmpty)
        XCTAssertTrue(duplex.outputEnabled.isEmpty)
        XCTAssertEqual(made.configurations.count, 1, "no reconnect")

        controller.handleInterruption(began: true, shouldResume: false)
        duplex.callbacks.onEnded(StreamEnd(reason: .focusTransient, message: "Paused."))
        XCTAssertEqual(controller.view.session.phase, .interrupted)
        XCTAssertThrowsError(try binding.applyOutput(OutputSelection()), "INTERRUPTED: no live binding")
        controller.resume()
        XCTAssertEqual(made.configurations.count, 2)
        XCTAssertEqual(controller.view.session.phase, .connecting, "the duplex resume passed the output preflight")
        XCTAssertEqual(made.configurations.last?.outputSelection, Self.pin)

        let resumed = try XCTUnwrap(made.receivers.last)
        resumed.callbacks.onPhase(.playing)
        let token = try XCTUnwrap(controller.inputActionToken())
        XCTAssertTrue(controller.switchInput(.builtIn, expectedToken: token), "the input switch is allowed")
        XCTAssertEqual(controller.view.session.phase, .switching)
        XCTAssertThrowsError(try Self.binding(made).applyOutput(OutputSelection()), "SWITCHING")
        resumed.callbacks.onEnded(StreamEnd(reason: .pause, message: "Paused."))
        XCTAssertEqual(made.configurations.count, 3, "the replacement connection started")
        XCTAssertEqual(made.configurations.last?.outputSelection, Self.pin)
        XCTAssertEqual(resumed.selections, [], "the refused choice reached no worker")
        XCTAssertEqual(made.keepAliveReloads, 1, "only the Connect reloaded the keep-alive (E2)")
        XCTAssertEqual(permission.requests, 0, "no permission prompt")
        controller.stop()
    }

    /// A duplex session with a Bluetooth headset microphone keeps its coupled headset route: a Windows output choice
    /// is stored and saved like the phone's "Media output after headset mic" but not forwarded (`next_connection`),
    /// and the next switch to a phone, wired or USB microphone uses it.
    @MainActor
    func testABluetoothHeadsetDuplexHoldsAWindowsOutputForTheNextNonBluetoothInput() throws {
        let made = Made()
        let controller = try makeController(made)
        let store = try XCTUnwrap(made.store)
        let headset = try connectPlaying(controller, made, mode: .duplex, port: Self.headset)
        let binding = try Self.binding(made)
        XCTAssertEqual(binding.current()?.output, OutputSelection())
        XCTAssertEqual(binding.current()?.outputAppliesLive, false)

        try binding.applyOutput(Self.pin)
        XCTAssertTrue(headset.selections.isEmpty, "the headset route is unchanged")
        XCTAssertEqual(controller.view.session.outputSelection, Self.pin)
        XCTAssertEqual(store.restoredOutputSelection(), Self.pin)
        XCTAssertFalse(controller.view.muted)

        let token = try XCTUnwrap(controller.inputActionToken())
        XCTAssertTrue(controller.switchInput(.builtIn, expectedToken: token))
        headset.callbacks.onEnded(StreamEnd(reason: .pause, message: "Paused."))
        XCTAssertEqual(made.configurations.count, 2)
        XCTAssertEqual(made.configurations.last?.microphoneSelection.kind, .builtIn)
        XCTAssertEqual(made.configurations.last?.outputSelection, Self.pin, "the held choice applies now")
        XCTAssertEqual(try Self.binding(made).current()?.outputAppliesLive, true)
        XCTAssertEqual(made.keepAliveReloads, 1)
        controller.stop()
    }

    @MainActor
    func testTemporarySpeakerCannotCarryAcrossAHeadsetMicSwitchOrResume() throws {
        for interrupted in [false, true] {
            let made = Made()
            let controller = try makeController(made)
            let headset = try XCTUnwrap(MicrophoneSelection(port: Self.headset))
            try controller.connect(
                text: try Self.pairedLink(), mode: .duplex, input: headset, outputEnabled: true,
                fastRecovery: true, outputSelection: .fallbackSpeaker())
            let worker = try XCTUnwrap(made.receivers.last)
            worker.callbacks.onPhase(.playing)
            if interrupted {
                controller.handleInterruption(began: true, shouldResume: false)
                worker.callbacks.onEnded(StreamEnd(reason: .focusTransient, message: "Paused."))
            }
            let token = try XCTUnwrap(controller.inputActionToken())
            XCTAssertFalse(controller.switchInput(.builtIn, expectedToken: token))
            XCTAssertEqual(controller.view.input, headset)
            XCTAssertEqual(made.configurations.count, 1)
            XCTAssertTrue(controller.setOutputSelection(.default))
            XCTAssertTrue(controller.switchInput(.builtIn, expectedToken: token))
            if interrupted {
                controller.handleInterruption(began: false, shouldResume: true)
            } else {
                worker.callbacks.onEnded(StreamEnd(reason: .pause, message: "Paused."))
            }
            XCTAssertEqual(made.configurations.count, 2)
            XCTAssertEqual(made.configurations.last?.microphoneSelection, .builtIn)
            XCTAssertEqual(made.configurations.last?.outputSelection, .default)
            controller.stop()
        }
    }

    /// Microphone-only has no output: the binding reports none and refuses an output, so the adapter saves a Windows
    /// choice for the next connection instead (`PhoneControlAdapterTests`).
    @MainActor
    func testMicrophoneOnlyHasNoOutputForWindowsToSwitch() throws {
        let made = Made()
        let controller = try makeController(made)
        let microphone = try connectPlaying(controller, made, mode: .microphone)
        let binding = try Self.binding(made)
        XCTAssertNil(binding.current()?.output)
        XCTAssertEqual(binding.current()?.outputAppliesLive, false)
        XCTAssertThrowsError(try binding.applyOutput(Self.pin))
        XCTAssertTrue(microphone.selections.isEmpty)
        XCTAssertEqual(made.outputSaves, 0)
        controller.stop()
    }

    /// An automatic output update of the session is saved only while the saved output is the session's previous or new
    /// endpoint (`MicrophoneService.kt:216-221`), so an output saved for the next connection outside this session
    /// (modelled with the Windows next-connection save, which applies only to microphone-only sessions) survives.
    @MainActor
    func testAnAutomaticOutputUpdateNeverOverwritesAnOutputSavedOutsideTheSession() throws {
        let made = Made()
        let controller = try makeController(made)
        let store = try XCTUnwrap(made.store)
        let duplex = try connectPlaying(controller, made, mode: .duplex)
        duplex.outputSelectionMatches = true
        XCTAssertEqual(store.restoredOutputSelection(), OutputSelection(), "the session follows the saved output")
        duplex.callbacks.onOutputSelection(OutputSelection())
        XCTAssertEqual(made.outputSaves, 1, "the saved output is the session's: the update is saved")

        let speaker = OutputSelection.restored(.phone)
        try store.saveForNextConnection(.init(output: speaker))
        duplex.callbacks.onOutputSelection(OutputSelection())
        XCTAssertEqual(made.outputSaves, 1, "the other choice is neither of the session's endpoints")
        XCTAssertEqual(store.restoredOutputSelection(), speaker)
        XCTAssertEqual(controller.view.session.outputSelection, OutputSelection(), "the session keeps its route")

        XCTAssertTrue(controller.setOutputSelection(OutputSelection()), "an explicit local choice keeps authority")
        XCTAssertEqual(made.outputSaves, 2)
        XCTAssertEqual(store.restoredOutputSelection(), OutputSelection())
        controller.stop()
    }

    @MainActor
    func testDesktopUnmuteMustStillBeAllowedAfterChangingPlayback() throws {
        for delay: Int64 in [0, 1, 2] {
            let fixture = try PhoneControlFixture(self)
            let made = Made()
            let controller = try makeController(made)
            let duplex = try connectPlaying(controller, made, mode: .duplex)
            controller.setMuted(true)
            duplex.callbacks.onMicrophoneState(true, false)
            let adapter = fixture.adapter(binding: try Self.binding(made))
            let command = PhoneControlFixture.command(
                1, base: adapter.current().revision,
                [
                    (PhoneControlKeys.microphoneMuted, .bool(false)), (PhoneControlKeys.outputEnabled, .bool(false)),
                    (PhoneControlKeys.fastRecovery, .bool(false)),
                ])
            duplex.onOutputChange = { fixture.clock.advance(delay) }
            let deadline = fixture.clock.nowMs() + 1
            adapter.receiveOnMain(command, deadlineMs: deadline)
            adapter.receiveOnMain(command)  // A replay after recovery cannot retry the unmute.
            XCTAssertEqual(duplex.outputEnabled, [false])
            XCTAssertEqual(duplex.muteRequests, delay == 0 ? [true, false] : [true])
            XCTAssertEqual(controller.view.muted, delay != 0)
            XCTAssertEqual(fixture.writes.value, delay == 0 ? ["audio"] : [])
            XCTAssertEqual(adapter.acknowledgment?.status, delay == 0 ? .applied : .rejected)
            controller.stop()
        }
    }

    /// A live command requesting both outputEnabled and microphoneMuted when mute is unavailable (e.g. muted before
    /// the phone enabled capture) must fail before mutating outputEnabled.
    @MainActor
    func testApplyPhoneLiveSettingsRejectsUnavailableMuteBeforeMutatingOutputEnabled() throws {
        let made = Made()
        let controller = try makeController(made)
        let duplex = try connectMutedBeforeCapture(controller, made, mode: .duplex)
        // Phone starts muted before capture was enabled in this session, so microphoneMuted is not advertised.
        let binding = try Self.binding(made)
        XCTAssertEqual(binding.current()?.outputEnabled, true)
        XCTAssertNil(binding.current()?.microphoneMuted)
        XCTAssertThrowsError(
            try binding.apply(PhoneLiveSettings(outputEnabled: false, microphoneMuted: false)))
        XCTAssertTrue(
            controller.view.session.outputEnabled, "rejected multi-field command must not mutate outputEnabled")
        XCTAssertTrue(duplex.outputEnabled.isEmpty)
        controller.stop()
    }

    @MainActor
    private func makeCoordinator(
        microphone: MicrophoneSessionController, clock: Clock, store: AudioPreferencesStore, listener: Made? = nil
    ) throws -> SessionCoordinator {
        let directory = FileManager.default.temporaryDirectory.appendingPathComponent(
            "MicDropCoordinatorTests-\(UUID().uuidString)", isDirectory: true)
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
        addTeardownBlock { try? FileManager.default.removeItem(at: directory) }
        let controlLog = ControlEventLog(clock: clock)
        let lease = BackgroundExecutionLease.Backend(begin: { _, _ in 1 }, end: { _ in })
        let tickets = PausedPlaybackStore(directory: directory)
        listener?.tickets = tickets
        let playback = PlaybackSessionController(
            dependencies: PlaybackSessionController.Dependencies(
                arbiter: AudioSessionArbiter(owner: AudioSessionOwner()),
                preferences: store,
                pausedPlayback: tickets,
                controlLog: controlLog, clock: clock,
                makeReceiver: { configuration, callbacks in
                    guard let listener else { fatalError("unexpected playback receiver") }
                    let receiver = Receiver(callbacks)
                    listener.receivers.append(receiver)
                    listener.configurations.append(configuration)
                    return receiver
                },
                outputAvailable: { $0 != listener?.unavailableOutput },
                outputRefresh: { $0 },
                loadSavedLink: { listener?.configurations.first?.linkText }, rememberLink: { _ in },
                makeLease: { name, onExpire in BackgroundExecutionLease(name: name, backend: lease, onExpire: onExpire)
                },
                prepareAudio: { plan, completion in
                    completion(.success(AudioSessionArbiter.Activation(id: .max, plan: plan)))
                },
                advancedAudio: { AdvancedAudioPreferences() }))
        return SessionCoordinator(
            playback: playback, microphone: microphone,
            monitor: AudioSessionEventMonitor(center: NotificationCenter()),
            nowPlaying: NowPlayingPublisher(), commands: RemoteCommandRouter(),
            controlLog: controlLog)
    }

    @MainActor
    func testMediaPlayChecksDuplexResumeAfterPreflightButAcceptsQueuedPlay() throws {
        enum Scenario: CaseIterable { case revoked, expiredDuringCheck, queued, immediate }
        for scenario in Scenario.allCases {
            let made = Made()
            let clock = Clock()
            let permission = Permission()
            let mic = try makeController(made, permission: permission, clock: clock)
            let coordinator = try makeCoordinator(microphone: mic, clock: clock, store: try XCTUnwrap(made.store))
            XCTAssertEqual(coordinator.playCommand(), .noActionableNowPlayingItem)
            let first = try connectPlaying(mic, made, mode: .duplex)
            XCTAssertEqual(coordinator.playCommand(), .commandFailed)
            XCTAssertEqual(coordinator.togglePlayPauseCommand(), .commandFailed)
            mic.handleInterruption(began: true, shouldResume: false)
            let end = StreamEnd(reason: .focusTransient, message: "Paused.")
            if scenario != .queued { first.callbacks.onEnded(end) }
            if scenario == .revoked { permission.status = .denied }
            if scenario == .expiredDuringCheck {
                clock.advance(299_999)
                made.beforeOutputRefreshReturns = { clock.advance(1) }
            }
            XCTAssertTrue(mic.view.canResume)
            let result = coordinator.playCommand()
            if scenario == .queued {
                XCTAssertEqual(mic.view.session.phase, .pausing)
                XCTAssertEqual(made.configurations.count, 1)
                first.callbacks.onEnded(end)
            }
            let accepted = scenario == .queued || scenario == .immediate
            XCTAssertEqual(mic.view.session.phase, accepted ? .connecting : .ended)
            XCTAssertEqual(made.configurations.count, accepted ? 2 : 1)
            XCTAssertEqual(permission.requests, 0)
            XCTAssertEqual(result, accepted ? .success : .commandFailed)
            mic.stop()
        }
    }

    @MainActor
    func testMediaPlayAndHeadsetToggleConfirmOnlyAcceptedPlaybackRequests() throws {
        enum Scenario: CaseIterable { case noTicket, replacedTicket, missingOutput, lookup, queued, starting }
        for toggle in [false, true] {
            for scenario in Scenario.allCases {
                if toggle && scenario == .missingOutput { continue }  // Interrupted playback offers Pause.
                let made = Made()
                let clock = Clock()
                let mic = try makeController(made, clock: clock)
                let coordinator = try makeCoordinator(
                    microphone: mic, clock: clock, store: try XCTUnwrap(made.store), listener: made)
                let playback = coordinator.playback
                defer { playback.stop() }
                playback.connect(
                    text: try Self.pairedLink(), fastRecovery: true, baseline: nil, reconnect: false,
                    outputEnabled: true, outputSelection: OutputSelection())
                let first = try XCTUnwrap(made.receivers.first)
                XCTAssertEqual(coordinator.playCommand(), .success, "Playback is already starting")
                if scenario == .starting {
                    XCTAssertEqual(toggle ? coordinator.togglePlayPauseCommand() : coordinator.pauseCommand(), .success)
                    XCTAssertEqual(playback.view.phase, .stopping)
                    continue
                }
                first.callbacks.onPhase(.playing)
                if scenario == .missingOutput {
                    XCTAssertTrue(playback.setOutputSelection(Self.pin))
                    playback.interruptionBegan()
                    first.callbacks.onEnded(StreamEnd(reason: .focusTransient, message: "Paused."))
                    made.unavailableOutput = Self.pin
                } else {
                    playback.pause()
                    if scenario != .queued { first.callbacks.onEnded(StreamEnd(reason: .pause, message: "Paused.")) }
                    if scenario == .noTicket { try XCTUnwrap(made.tickets).clear() }
                    if scenario == .replacedTicket {
                        let tickets = try XCTUnwrap(made.tickets)
                        let original = try XCTUnwrap(tickets.ticket())
                        tickets.save(ResumeTicket(id: "different", digest: original.digest))
                    }
                }
                let result = toggle ? coordinator.togglePlayPauseCommand() : coordinator.playCommand()
                let accepted = scenario == .lookup || scenario == .queued
                XCTAssertEqual(result, accepted ? .success : .commandFailed)
                XCTAssertEqual(made.configurations.count, 1)
                XCTAssertEqual(playback.presentation.playWhenReady, accepted)
                if accepted {
                    XCTAssertEqual(playback.commandView.phase, scenario == .queued ? .pausing : .connecting)
                    XCTAssertEqual(coordinator.playCommand(), .success, "Play is already pending")
                    XCTAssertEqual(coordinator.togglePlayPauseCommand(), .success)
                    XCTAssertFalse(playback.presentation.playWhenReady)
                } else {
                    XCTAssertEqual(playback.view.phase, scenario == .replacedTicket ? .paused : .ended)
                }
            }
        }
    }

    /// A headset toggle follows the button shown before the command wakes the app. A timeout
    /// processed by that same command must not turn the request to stay paused into Play.
    @MainActor
    func testHeadsetToggleKeepsInterruptedPlaybackPausedAcrossTheDeadline() throws {
        for delay: Int64 in [-1, 0, 1] {
            for closing in [false, true] {
                let made = Made()
                let clock = Clock()
                let microphone = try makeController(made, clock: clock)
                let coordinator = try makeCoordinator(
                    microphone: microphone, clock: clock, store: try XCTUnwrap(made.store), listener: made)
                let playback = coordinator.playback
                playback.connect(
                    text: try Self.pairedLink(), fastRecovery: true, baseline: nil, reconnect: false,
                    outputEnabled: true, outputSelection: OutputSelection())
                let worker = try XCTUnwrap(made.receivers.first)
                worker.callbacks.onPhase(.playing)
                playback.interruptionBegan()
                let end = StreamEnd(reason: .focusTransient, message: "Paused.")
                if !closing { worker.callbacks.onEnded(end) }
                XCTAssertTrue(playback.presentation.suppressed)
                XCTAssertTrue(playback.presentation.playWhenReady)

                let revision = playback.pauseRevision
                clock.advance(PlaybackSessionController.interruptionWindowMs + delay)
                XCTAssertEqual(coordinator.togglePlayPauseCommand(), .success)
                XCTAssertEqual(playback.pauseRevision, revision &+ 1, "Cancel any older voice Resume, delay \(delay)")
                XCTAssertFalse(playback.presentation.playWhenReady)
                if closing { worker.callbacks.onEnded(end) }
                playback.interruptionEnded(shouldResume: true)
                XCTAssertEqual(playback.commandView.phase, .paused)
                XCTAssertEqual(made.configurations.count, 1)

                XCTAssertEqual(coordinator.togglePlayPauseCommand(), .success)
                XCTAssertEqual(playback.pauseRevision, revision &+ 1, "The second click is Play")
                XCTAssertEqual(playback.commandView.phase, .connecting)
                playback.stop()
            }
        }
    }

    @MainActor
    func testDuplexResumeRechecksConsentAfterVerifyingTheRoute() throws {
        for manual in [false, true] {
            for delay: Int64 in [0, 1, 2] {
                let made = Made()
                let clock = Clock()
                let controller = try makeController(made, clock: clock)
                let first = try connectPlaying(controller, made, mode: .duplex)
                controller.handleInterruption(began: true, shouldResume: false)
                first.callbacks.onEnded(StreamEnd(reason: .focusTransient, message: "Paused."))
                if manual { controller.handleInterruption(began: false, shouldResume: false) }

                clock.advance(299_999)
                var refreshed = false
                made.beforeOutputRefreshReturns = {
                    refreshed = true
                    clock.advance(delay)
                }
                var activated = false
                made.beforeActivationCompletes = { activated = true }
                if manual {
                    controller.resume()
                } else {
                    controller.handleInterruption(began: false, shouldResume: true)
                }
                XCTAssertTrue(refreshed)
                XCTAssertEqual(activated, delay == 0)
                if delay == 0 {
                    XCTAssertEqual(made.configurations.count, 2)
                    XCTAssertEqual(made.configurations.last?.resume, manual ? .manual : .focusRegain)
                } else {
                    XCTAssertEqual(made.configurations.count, 1)
                    XCTAssertEqual(controller.view.session.phase, .ended)
                    XCTAssertEqual(controller.view.session.message, MicrophoneStatusText.Messages.duplexPauseExpired)
                    XCTAssertTrue(controller.view.muted)
                    XCTAssertFalse(controller.view.canResume)
                }
            }
        }
    }

    @MainActor
    func testLateDuplexCleanupNeverOffersResume() throws {
        let made = Made()
        let clock = Clock()
        let controller = try makeController(made, clock: clock)
        let first = try connectPlaying(controller, made, mode: .duplex)
        controller.handleInterruption(began: true, shouldResume: false)
        var phases: [SessionPhase] = []
        let observation = controller.observe { phases.append($0.session.phase) }
        defer { _ = observation }
        phases.removeAll()
        clock.advance(300_000)
        first.callbacks.onEnded(StreamEnd(reason: .focusTransient, message: "Paused."))
        XCTAssertFalse(phases.contains(.interrupted))
        XCTAssertFalse(phases.contains(.paused))
        XCTAssertEqual(controller.view.session.phase, .ended)
        XCTAssertEqual(controller.view.session.message, MicrophoneStatusText.Messages.duplexPauseExpired)
        XCTAssertEqual(made.configurations.count, 1)
    }

    #if DEBUG
        @MainActor
        func testOutputChoiceAtDuplexExpiryKeepsTheReasonOnScreen() throws {
            for paused in [false, true] {
                let made = Made()
                let clock = Clock()
                let controller = try makeController(made, clock: clock)
                var deps = ScreenshotEnvironment(
                    launch: ScreenshotLaunch(scene: .connection, readyFileName: nil)
                ).dependencies
                deps.microphone = controller
                let screen = MainViewModel(dependencies: deps, toasts: ToastCenter(announce: { _ in }))
                screen.scenePhaseChanged(.active)
                let worker = try connectPlaying(controller, made, mode: .duplex)
                controller.handleInterruption(began: true, shouldResume: false)
                worker.callbacks.onEnded(StreamEnd(reason: .focusTransient, message: "Paused."))
                if paused { controller.handleInterruption(began: false, shouldResume: false) }
                XCTAssertEqual(controller.view.session.phase, paused ? .paused : .interrupted)

                if paused {
                    // A genuine rejection while still paused should show the picker warning.
                    screen.outputDeviceTapped()
                    let phone = try XCTUnwrap(screen.outputChoicesDialog?.first { $0.selection.kind == .phone })
                    made.unavailableOutput = phone.selection
                    screen.chooseOutput(phone)
                    XCTAssertTrue(screen.render.statusText.contains(Strings.outputChangeUnavailable))
                    XCTAssertNotNil(screen.toasts.current)
                    screen.toasts.cancel()
                }

                // The timer has not run yet. The setter expires the session during the tap.
                screen.outputDeviceTapped()
                let choice = try XCTUnwrap(screen.outputChoicesDialog?.first { $0.selection == .default })
                clock.advance(300_000)
                screen.chooseOutput(choice)
                XCTAssertEqual(controller.view.session.phase, .ended)
                XCTAssertEqual(screen.render.statusText, SessionLifecycle.Messages.duplexPauseExpired)
                XCTAssertNil(screen.toasts.current)
                XCTAssertEqual(made.outputSaves, 0)
                XCTAssertEqual(made.configurations.count, 1)
            }
        }

        @MainActor
        func testRejectedMicrophonePickOnlyWarnsWhileItsSessionIsRetained() throws {
            enum Timing: CaseIterable { case live, paused, expiresDuringLookup }
            let phone = PhoneControlFixture.builtInPort
            for timing in Timing.allCases {
                for unplugged in [false, true] {
                    let made = Made()
                    let clock = Clock()
                    let permission = Permission()
                    let controller = try makeController(made, permission: permission, clock: clock)
                    defer { controller.stop() }
                    let store = try XCTUnwrap(made.store)
                    var ports = [phone, Self.usb]
                    var delay: Int64 = 0
                    let inventory = MicrophoneInventory(
                        sources: .init(
                            currentInputs: {
                                clock.advance(delay)
                                delay = 0
                                return ports
                            },
                            currentCategoryListsBluetooth: { false }, idleInputs: { ports }))
                    inventory.sessionState = {
                        .init(retained: controller.ownsSession, microphoneInput: controller.view.input)
                    }
                    var deps = ScreenshotEnvironment(
                        launch: ScreenshotLaunch(scene: .connection, readyFileName: nil)
                    ).dependencies
                    deps.microphone = controller
                    deps.settings = store
                    deps.inputs = inventory
                    let screen = MainViewModel(dependencies: deps, toasts: ToastCenter(announce: { _ in }))
                    screen.scenePhaseChanged(.active)
                    let worker = try connectPlaying(controller, made, mode: .duplex, port: phone)
                    if timing != .live {
                        controller.handleInterruption(began: true, shouldResume: false)
                        worker.callbacks.onEnded(StreamEnd(reason: .focusTransient, message: "Paused."))
                        controller.handleInterruption(began: false, shouldResume: false)
                    }
                    screen.microphoneInputTapped()
                    let usb = try XCTUnwrap(screen.inputChoicesDialog?.first { $0.selection.kind == .usb })
                    if unplugged {
                        ports = [phone]
                    } else {
                        // The controller's own permission check now rejects the switch.
                        permission.status = .denied
                    }
                    if timing == .expiresDuringLookup {
                        clock.advance(299_999)
                        delay = 1
                    }
                    screen.chooseMicrophone(usb, from: screen.deviceDialogID)
                    if timing == .expiresDuringLookup {
                        XCTAssertNil(screen.toasts.current)
                    } else {
                        let warning =
                            unplugged ? MicrophoneRouteProblem.unavailable.detail : Strings.inputChangeUnavailable
                        XCTAssertTrue(screen.render.statusText.contains(warning))
                        XCTAssertNotNil(screen.toasts.current)
                        if timing == .live {
                            try Self.binding(made).applyOutput(Self.pin)
                            XCTAssertTrue(screen.render.statusText.contains(warning))
                            worker.callbacks.onEnded(StreamEnd(reason: .failure, message: StopReason.failure.message))
                        } else {
                            clock.advance(300_000)
                            XCTAssertTrue(controller.expirePauseIfNeeded())
                        }
                    }
                    XCTAssertEqual(controller.view.session.phase, .ended)
                    let ending =
                        timing == .live ? StopReason.failure.message : SessionLifecycle.Messages.duplexPauseExpired
                    XCTAssertEqual(screen.render.statusText, ending)
                    XCTAssertEqual(store.restoredMicrophoneSelection(), .builtIn)
                    XCTAssertEqual(made.configurations.count, 1)
                }
            }
        }

        @MainActor
        private final class DisconnectedOutput: OutputRouteProviding {
            var onRefresh: (() -> Void)?
            var onList: (() -> Void)?
            func choices() -> [OutputChoice] {
                onList?()
                return [OutputChoice(selection: PhoneControlFixture.bluetoothPin, title: "Headphones")]
            }
            func available(_ selection: OutputSelection) -> Bool { !selection.explicit }
            func refresh(_ selection: OutputSelection) -> OutputSelection? {
                onRefresh?()
                return available(selection) ? selection : nil
            }
        }

        @MainActor
        func testExpiredMicPickerDoesNotWarnOrScrollToAMissingOutput() throws {
            enum Query: CaseIterable { case list, failedList, missingOutput }
            let phone = PhoneControlFixture.builtInPort
            for query in Query.allCases {
                for expires in [false, true] {
                    let made = Made()
                    let clock = Clock()
                    let controller = try makeController(made, clock: clock)
                    defer { controller.stop() }
                    let outputs = DisconnectedOutput()
                    var readingList = false
                    let inventory = MicrophoneInventory(
                        sources: .init(
                            currentInputs: {
                                if readingList {
                                    readingList = false
                                    clock.advance(1)
                                    if query == .failedList { return nil }
                                }
                                return [phone, Self.usb]
                            },
                            currentCategoryListsBluetooth: { false }, idleInputs: { [phone] }))
                    inventory.sessionState = {
                        .init(retained: controller.ownsSession, microphoneInput: controller.view.input)
                    }
                    var deps = ScreenshotEnvironment(
                        launch: ScreenshotLaunch(scene: .connection, readyFileName: nil)
                    ).dependencies
                    deps.microphone = controller
                    deps.settings = try XCTUnwrap(made.store)
                    deps.inputs = inventory
                    deps.outputs = outputs
                    let screen = MainViewModel(dependencies: deps, toasts: ToastCenter(announce: { _ in }))
                    screen.scenePhaseChanged(.active)
                    let worker = try connectPlaying(controller, made, mode: .duplex, port: phone)
                    if query == .missingOutput { try Self.binding(made).applyOutput(Self.pin) }
                    controller.handleInterruption(began: true, shouldResume: false)
                    worker.callbacks.onEnded(StreamEnd(reason: .focusTransient, message: "Paused."))
                    clock.advance(expires ? 299_999 : 299_998)
                    readingList = query != .missingOutput
                    screen.microphoneInputTapped()
                    if query == .missingOutput {
                        let usb = try XCTUnwrap(screen.inputChoicesDialog?.first { $0.selection.kind == .usb })
                        outputs.onRefresh = { clock.advance(1) }
                        screen.chooseMicrophone(usb, from: screen.deviceDialogID)
                    }
                    if expires {
                        XCTAssertNil(screen.toasts.current)
                        XCTAssertNil(screen.sectionRequest)
                    } else {
                        if query == .list {
                            XCTAssertNotNil(screen.inputChoicesDialog)
                            XCTAssertNil(screen.toasts.current)
                        } else {
                            let warning = query == .failedList ? Strings.listInputsFailed : Strings.outputReselect
                            XCTAssertTrue(screen.render.statusText.contains(warning))
                            XCTAssertEqual(screen.sectionRequest?.section, query == .missingOutput ? .output : nil)
                        }
                        clock.advance(1)
                        XCTAssertTrue(controller.expirePauseIfNeeded())
                    }
                    XCTAssertNil(screen.inputChoicesDialog)
                    XCTAssertEqual(controller.view.session.phase, .ended)
                    XCTAssertEqual(screen.render.statusText, SessionLifecycle.Messages.duplexPauseExpired)
                    XCTAssertEqual(made.configurations.count, 1)
                }
            }
        }

        @MainActor
        func testOutputMenuAndMissingRouteRespectTheDuplexDeadline() throws {
            for readingList in [false, true] {
                for expires in [false, true] {
                    let made = Made()
                    let clock = Clock()
                    let controller = try makeController(made, clock: clock)
                    defer { controller.stop() }
                    let outputs = DisconnectedOutput()
                    var deps = ScreenshotEnvironment(
                        launch: ScreenshotLaunch(scene: .connection, readyFileName: nil)
                    ).dependencies
                    deps.microphone = controller
                    deps.outputs = outputs
                    let screen = MainViewModel(dependencies: deps, toasts: ToastCenter(announce: { _ in }))
                    screen.scenePhaseChanged(.active)
                    let worker = try connectPlaying(controller, made, mode: .duplex)
                    controller.handleInterruption(began: true, shouldResume: false)
                    worker.callbacks.onEnded(StreamEnd(reason: .focusTransient, message: "Paused."))
                    clock.advance(expires ? 299_999 : 299_998)
                    if readingList { outputs.onList = { clock.advance(1) } }
                    screen.outputDeviceTapped()
                    outputs.onList = nil
                    if !readingList {
                        let headphones = try XCTUnwrap(screen.outputChoicesDialog?.first)
                        outputs.onRefresh = { clock.advance(1) }
                        screen.chooseOutput(headphones, from: screen.deviceDialogID)
                    }
                    if expires {
                        XCTAssertNil(screen.toasts.current)
                    } else {
                        if readingList {
                            XCTAssertNotNil(screen.outputChoicesDialog)
                        } else {
                            XCTAssertTrue(screen.render.statusText.contains(Strings.outputReselect))
                        }
                        clock.advance(1)
                        XCTAssertTrue(controller.expirePauseIfNeeded())
                    }
                    XCTAssertNil(screen.outputChoicesDialog)
                    XCTAssertEqual(controller.view.session.phase, .ended)
                    XCTAssertEqual(screen.render.statusText, SessionLifecycle.Messages.duplexPauseExpired)
                    XCTAssertEqual(made.outputSaves, 0)
                    XCTAssertEqual(made.configurations.count, 1)
                }
            }
        }

        @MainActor
        func testInputRefreshCrossingDuplexExpiryKeepsTheReasonOnScreen() throws {
            let phone = AudioPortDescriptor(uid: "mic", type: MicrophoneKind.PortType.builtInMic, isInput: true)
            let ports = [phone, Self.usb]
            for expires in [false, true] {
                let made = Made()
                let clock = Clock()
                let controller = try makeController(made, clock: clock)
                defer { controller.stop() }
                var tickOnRead = false
                let inventory = MicrophoneInventory(
                    sources: .init(
                        currentInputs: {
                            if tickOnRead {
                                tickOnRead = false
                                clock.advance(1)
                            }
                            return ports
                        },
                        currentCategoryListsBluetooth: { false }, idleInputs: { ports }))
                inventory.sessionState = {
                    .init(retained: controller.ownsSession, microphoneInput: controller.view.input)
                }
                var deps = ScreenshotEnvironment(
                    launch: ScreenshotLaunch(scene: .connection, readyFileName: nil)
                ).dependencies
                deps.microphone = controller
                deps.inputs = inventory
                let screen = MainViewModel(dependencies: deps, toasts: ToastCenter(announce: { _ in }))
                screen.scenePhaseChanged(.active)
                let worker = try connectPlaying(controller, made, mode: .duplex, port: phone)
                controller.handleInterruption(began: true, shouldResume: false)
                worker.callbacks.onEnded(StreamEnd(reason: .focusTransient, message: "Paused."))
                screen.microphoneInputTapped()
                let usb = try XCTUnwrap(screen.inputChoicesDialog?.first { $0.selection.kind == .usb })

                // Both token checks pass. Reading the input list then takes the final millisecond.
                clock.advance(expires ? 299_999 : 299_998)
                tickOnRead = true
                screen.chooseMicrophone(usb)
                XCTAssertFalse(tickOnRead)
                XCTAssertEqual(controller.view.session.phase, expires ? .ended : .interrupted)
                if expires {
                    XCTAssertEqual(screen.render.statusText, SessionLifecycle.Messages.duplexPauseExpired)
                }
                XCTAssertNil(screen.toasts.current)
                let saved = try XCTUnwrap(made.store).restoredMicrophoneSelection()
                XCTAssertEqual(saved, expires ? .builtIn : usb.selection)
                XCTAssertEqual(made.configurations.count, 1)
            }
        }
    #endif

    /// Returning to foreground after the 5-minute duplex interruption deadline elapsed while suspended must expire
    /// the microphone pause and clear the Now Playing card.
    @MainActor
    func testSessionCoordinatorSceneChangedExpiresDuplexPauseAfterDeadline() throws {
        let made = Made()
        let clock = Clock()
        let controller = try makeController(made, clock: clock)
        let store = try XCTUnwrap(made.store)
        let coordinator = try makeCoordinator(microphone: controller, clock: clock, store: store)
        let duplex = try connectPlaying(controller, made, mode: .duplex)
        coordinator.refreshPresentation()

        controller.handleInterruption(began: true, shouldResume: false)
        duplex.callbacks.onEnded(StreamEnd(reason: .focusTransient, message: "Paused."))
        coordinator.refreshPresentation()
        XCTAssertEqual(controller.view.session.phase, .interrupted)
        XCTAssertTrue(coordinator.microphoneOwnsSession)
        XCTAssertNotNil(coordinator.nowPlaying.current)

        clock.advance(300_000)
        coordinator.sceneChanged(visible: true, active: true)
        XCTAssertEqual(controller.view.session.phase, .ended)
        XCTAssertEqual(controller.view.session.message, MicrophoneStatusText.Messages.duplexPauseExpired)
        XCTAssertFalse(coordinator.microphoneOwnsSession)
        XCTAssertNil(coordinator.nowPlaying.current)
    }

    /// Lock-screen or headset Play after the 5-minute duplex interruption deadline elapsed while suspended must
    /// expire the session rather than returning `.success` to MediaPlayer.
    @MainActor
    func testSessionCoordinatorPlayCommandRejectsExpiredDuplexPause() throws {
        let made = Made()
        let clock = Clock()
        let controller = try makeController(made, clock: clock)
        let store = try XCTUnwrap(made.store)
        let coordinator = try makeCoordinator(microphone: controller, clock: clock, store: store)
        let observation = controller.observe { _ in coordinator.refreshPresentation() }
        defer { _ = observation }
        let duplex = try connectPlaying(controller, made, mode: .duplex)

        controller.handleInterruption(began: true, shouldResume: false)
        duplex.callbacks.onEnded(StreamEnd(reason: .focusTransient, message: "Paused."))
        XCTAssertEqual(controller.view.session.phase, .interrupted)
        XCTAssertTrue(controller.view.canResume)
        XCTAssertNotNil(coordinator.nowPlaying.current)

        clock.advance(300_000)
        let status = coordinator.playCommand()
        XCTAssertEqual(status, .noActionableNowPlayingItem)
        XCTAssertEqual(controller.view.session.phase, .ended)
        XCTAssertEqual(controller.view.session.message, MicrophoneStatusText.Messages.duplexPauseExpired)
        XCTAssertEqual(made.configurations.count, 1, "expired duplex pause must not start a resume connection")
        XCTAssertNil(coordinator.nowPlaying.current)
    }

    #if DEBUG
        @MainActor
        func testDuplexDeviceMenusDoNotFollowAnEndedOrRestartedSession() throws {
            enum Change: CaseIterable { case stop, expiry, resume }
            let phone = AudioPortDescriptor(uid: "mic", type: MicrophoneKind.PortType.builtInMic, isInput: true)
            let ports = [phone, Self.usb]
            for change in Change.allCases {
                for input in [false, true] {
                    let made = Made()
                    let clock = Clock()
                    let controller = try makeController(made, clock: clock)
                    defer { controller.stop() }
                    let store = try XCTUnwrap(made.store)
                    let inventory = MicrophoneInventory(
                        sources: .init(
                            currentInputs: { ports }, currentCategoryListsBluetooth: { false }, idleInputs: { ports }))
                    inventory.sessionState = {
                        .init(retained: controller.ownsSession, microphoneInput: controller.view.input)
                    }
                    var deps = ScreenshotEnvironment(
                        launch: ScreenshotLaunch(scene: .connection, readyFileName: nil)
                    ).dependencies
                    deps.microphone = controller
                    deps.settings = store
                    deps.inputs = inventory
                    let screen = MainViewModel(dependencies: deps, toasts: ToastCenter(announce: { _ in }))
                    screen.scenePhaseChanged(.active)
                    let worker = try connectPlaying(controller, made, mode: .duplex, port: phone)
                    controller.handleInterruption(began: true, shouldResume: false)
                    worker.callbacks.onEnded(StreamEnd(reason: .focusTransient, message: "Paused."))
                    let choose: () -> Void
                    if input {
                        screen.microphoneInputTapped()
                        let usb = try XCTUnwrap(screen.inputChoicesDialog?.first { $0.selection.kind == .usb })
                        let id = screen.deviceDialogID
                        choose = { screen.chooseMicrophone(usb, from: id) }
                    } else {
                        screen.outputDeviceTapped()
                        let speaker = try XCTUnwrap(screen.outputChoicesDialog?.first { $0.selection.kind == .phone })
                        let id = screen.deviceDialogID
                        choose = { screen.chooseOutput(speaker, from: id) }
                    }

                    switch change {
                    case .stop:
                        controller.stop()
                    case .expiry:
                        clock.advance(300_000)
                        XCTAssertTrue(controller.expirePauseIfNeeded())
                    case .resume:
                        controller.handleInterruption(began: false, shouldResume: true)
                        XCTAssertEqual(made.receivers.count, 2)
                        let resumed = try XCTUnwrap(made.receivers.last)
                        resumed.callbacks.onPhase(.playing)
                        resumed.callbacks.onMicrophoneCaptureEnabled()
                        resumed.callbacks.onMicrophoneState(false, false)
                    }
                    XCTAssertNil(screen.outputChoicesDialog)
                    XCTAssertNil(screen.inputChoicesDialog)
                    let status = screen.render.statusText
                    choose()  // A button action already dispatched by the old dialog.
                    XCTAssertEqual(screen.render.statusText, status)
                    XCTAssertEqual(store.restoredMicrophoneSelection(), .builtIn)
                    XCTAssertEqual(store.restoredOutputSelection(), .default)
                    XCTAssertEqual(controller.view.session.phase, change == .resume ? .playing : .ended)
                    if change == .resume {
                        let resumed = try XCTUnwrap(made.receivers.last)
                        XCTAssertTrue(resumed.closes.isEmpty)
                        XCTAssertTrue(resumed.selections.isEmpty)
                    }

                    // The same row in a fresh menu is an intentional choice, even while idle.
                    if input {
                        screen.microphoneInputTapped()
                        choose()
                        let usb = try XCTUnwrap(screen.inputChoicesDialog?.first { $0.selection.kind == .usb })
                        let id = screen.deviceDialogID
                        screen.inputChoicesDialog = nil  // SwiftUI can dismiss before dispatch.
                        screen.chooseMicrophone(usb, from: id)
                        XCTAssertEqual(store.restoredMicrophoneSelection(), usb.selection)
                    } else {
                        screen.outputDeviceTapped()
                        choose()
                        let speaker = try XCTUnwrap(screen.outputChoicesDialog?.first { $0.selection.kind == .phone })
                        let id = screen.deviceDialogID
                        screen.outputChoicesDialog = nil
                        screen.chooseOutput(speaker, from: id)
                        XCTAssertEqual(store.restoredOutputSelection(), speaker.selection)
                    }
                }
            }
        }
    #endif
}
