import AppIntents
import Foundation
import MicDropCore
import XCTest

@testable import MicDrop

@MainActor
final class VoiceCommandControllerTests: XCTestCase {
    @MainActor
    private final class Harness {
        var session = SessionView()
        var microphone = MicrophoneView()
        var preferences = AudioPreferences()
        var savedLink: String? = "micdrop-pair://saved"
        var savedRevision: Int64? = 1
        var connectPending = false
        var screenResumed = true
        var deviceLocked = false
        var connectFailure: String?
        var transportResult: SessionView?
        var actions: [String] = []
        var foregroundWaitDeadlineNs: UInt64 = 100_000_000
        var duringLoad: (() async -> Void)?
        var sessionToken: String?
        var pauseRevision: UInt64 = 0
        var onExpiryCheck: (() -> Void)?
        var onScreenCheck: (() -> Void)?
        var now: () -> ContinuousClock.Instant = { .now }

        func makeController(screen: MainViewModel? = nil) -> VoiceCommandController {
            VoiceCommandController(
                dependencies: VoiceCommandController.Dependencies(
                    expireDeadlines: {
                        self.actions.append("expire")
                        self.onExpiryCheck?()
                    },
                    sessionView: { self.session },
                    microphoneView: { self.microphone },
                    loadPreferences: { self.preferences },
                    updatePreferences: { change in
                        self.preferences = change(self.preferences)
                        self.actions.append(
                            "prefs(out=\(self.preferences.outputEnabled),mic=\(self.preferences.microphoneEnabled))")
                    },
                    awaitSavedConnection: {
                        self.actions.append("awaitSaved")
                        await self.duringLoad?()
                        return self.savedLink
                    },
                    savedConnection: { self.savedLink },
                    voiceStartRevision: { self.savedRevision },
                    sessionToken: { self.sessionToken },
                    playbackPauseRevision: { self.pauseRevision },
                    isConnectPending: { screen?.isConnectPending ?? self.connectPending },
                    localOutputTest: { screen?.localOutputTest ?? .idle },
                    isScreenResumed: {
                        self.onScreenCheck?()
                        return self.screenResumed
                    },
                    isDeviceLocked: { self.deviceLocked },
                    connectSaved: {
                        self.actions.append("connectSaved")
                        if let screen { return screen.connectSavedForVoice() }
                        return self.connectFailure
                    },
                    resumePlayback: {
                        self.actions.append("resumePlayback")
                        self.session = self.transportResult ?? SessionView(phase: .connecting)
                    },
                    resumeDuplex: {
                        self.actions.append("resumeDuplex")
                        self.microphone.session = self.transportResult ?? SessionView(phase: .connecting)
                    },
                    pausePlayback: {
                        self.actions.append("pausePlayback")
                        self.session = self.transportResult ?? SessionView(phase: .pausing)
                    },
                    stop: {
                        self.actions.append("stop")
                        screen?.stopForVoice()
                    },
                    setMicrophoneMuted: { muted in
                        self.actions.append("micMuted(\(muted))")
                        if let result = self.transportResult {
                            self.microphone.session = result
                            self.microphone.muted = true
                            self.sessionToken = nil
                            return
                        }
                        self.microphone.muted = muted
                    },
                    setPlaybackOutputEnabled: { enabled in
                        self.actions.append("playbackOut(\(enabled))")
                        self.session.outputEnabled = enabled
                    },
                    setMicrophoneOutputEnabled: { enabled in
                        self.actions.append("micOut(\(enabled))")
                        self.microphone.session.outputEnabled = enabled
                    },
                    refreshUI: { self.actions.append("refresh") },
                    foregroundWaitDeadlineNs: foregroundWaitDeadlineNs,
                    pollIntervalNs: 10_000_000,
                    now: now))
        }
    }

    #if DEBUG
        @MainActor
        private final class Probe: LocalAudioTools, LocalOutputProbing {
            var isReleasing = false
            var onReleased: (() -> Void)?
            var closes = 0
            var releases = 0
            func acquire() -> Bool { true }
            func startProbe(
                onSnapshot: @escaping (OutputSnapshot) -> Void,
                onEnded: @escaping (String) -> Void
            ) -> any LocalOutputProbing { self }
            func playClick() {}
            func close() { closes += 1 }
            func release() {
                releases += 1
                isReleasing = true
            }
        }

        func testLocalOutputTestHonorsVoiceStopAndBlocksStartsThroughRelease() async {
            var deps = ScreenshotEnvironment(
                launch: ScreenshotLaunch(scene: .diagnostics, readyFileName: nil)
            ).dependencies
            let probe = Probe()
            deps.tools = probe
            let screen = MainViewModel(dependencies: deps)
            screen.scenePhaseChanged(.active)
            let saved = deps.saved.connection()
            XCTAssertNotNil(saved)
            screen.invitationChanged("unfinished entry")
            screen.localOutputTestTapped()
            XCTAssertTrue(screen.render.stopEnabled)
            XCTAssertTrue(screen.render.clickVisible)
            XCTAssertTrue(screen.render.clickEnabled)
            XCTAssertFalse(screen.render.connectEnabled)
            let harness = Harness()
            let controller = harness.makeController(screen: screen)
            let start = await controller.perform(.connect)
            XCTAssertFalse(start.performed)
            XCTAssertTrue(start.message.contains("local output test"))
            XCTAssertFalse(harness.actions.contains("awaitSaved"))

            let stop = await controller.perform(.stop)
            XCTAssertTrue(stop.performed)
            XCTAssertTrue(probe.isReleasing)
            XCTAssertFalse(screen.render.clickVisible)
            XCTAssertFalse(screen.render.clickEnabled)
            XCTAssertFalse(screen.render.stopEnabled)
            XCTAssertFalse(screen.render.connectEnabled)
            XCTAssertFalse(screen.render.localTestEnabled)
            let repeated = await controller.perform(.stop)
            XCTAssertTrue(repeated.message.contains("already stopping"))
            XCTAssertEqual(harness.actions.filter { $0 == "stop" }.count, 1)
            XCTAssertEqual(probe.closes, 1)
            XCTAssertEqual(probe.releases, 1)
            let early = await controller.perform(.resume)
            XCTAssertFalse(early.performed)
            XCTAssertTrue(early.message.contains("stopping"))
            XCTAssertEqual(screen.render.statusText, early.message)
            XCTAssertFalse(harness.actions.contains("connectSaved"))
            XCTAssertEqual(deps.saved.connection(), saved)
            XCTAssertEqual(screen.invitationText, "unfinished entry")
            XCTAssertFalse(screen.isConnectPending)

            probe.isReleasing = false
            probe.onReleased?()
            XCTAssertTrue(screen.render.connectEnabled)
            XCTAssertTrue(screen.render.localTestEnabled)
            XCTAssertFalse(screen.render.clickVisible)
            XCTAssertNotEqual(screen.render.statusText, early.message)
            let retry = await controller.perform(.resume)
            XCTAssertTrue(retry.performed)
            XCTAssertEqual(harness.actions.filter { $0 == "connectSaved" }.count, 1)
            XCTAssertTrue(screen.isConnectPending)
        }

        func testLocalOutputTestStartingWhileVoiceLoadsSavedLinkWins() async {
            let env = ScreenshotEnvironment(launch: ScreenshotLaunch(scene: .diagnostics, readyFileName: nil))
            let harness = Harness()
            harness.duringLoad = { env.activateIfNeeded() }
            let result = await harness.makeController(screen: env.mainViewModel).perform(.resume)
            XCTAssertTrue(env.mainViewModel.render.stopEnabled)
            XCTAssertFalse(result.performed)
            XCTAssertFalse(harness.actions.contains("connectSaved"))
        }
    #endif

    func testConnectAwaitsSavedStoreAndTriggersConnectSaved() async {
        let harness = Harness()
        let controller = harness.makeController()

        let outcome = await controller.perform(.connect)
        XCTAssertTrue(outcome.performed)
        XCTAssertTrue(harness.actions.contains("awaitSaved"))
        XCTAssertTrue(harness.actions.contains("connectSaved"))
    }

    func testVoiceStartDoesNotFollowChangedAudioChoicesBeforeConnecting() async {
        for action in [VoiceCommandAction.connect, .resume] {
            for duringLoad in [true, false] {
                let harness = Harness()
                harness.preferences = AudioPreferences(outputEnabled: true, microphoneEnabled: false)
                if duringLoad {
                    harness.duringLoad = { [weak harness] in harness?.preferences.microphoneEnabled = true }
                } else {
                    harness.onScreenCheck = { [weak harness] in harness?.preferences.outputEnabled = false }
                }
                let outcome = await harness.makeController().perform(action)
                XCTAssertFalse(outcome.performed)
                XCTAssertFalse(harness.actions.contains("connectSaved"))
            }
        }
    }

    func testConnectSurfacesImmediateForegroundFailure() async {
        let harness = Harness()
        harness.connectFailure = "Choose a microphone before connecting."
        let controller = harness.makeController()

        let outcome = await controller.perform(.connect)
        XCTAssertFalse(outcome.performed)
        XCTAssertEqual(outcome.message, "Choose a microphone before connecting.")
    }

    func testConnectTimesOutCleanlyWhenForegroundNeverResumes() async {
        let harness = Harness()
        harness.screenResumed = false
        let controller = harness.makeController()

        let outcome = await controller.perform(.connect)
        XCTAssertFalse(outcome.performed)
        XCTAssertFalse(harness.actions.contains("connectSaved"))
    }

    func testForegroundCommandsDoNothingWhenTheSceneNeverActivates() async {
        let mutedDuplex = MicrophoneView(
            session: SessionView(phase: .playing, outputEnabled: false),
            muted: true, changing: false, mode: .duplex)
        let cases: [(VoiceCommandAction, SessionView, MicrophoneView)] = [
            (.connect, SessionView(), MicrophoneView()),
            (.resume, SessionView(phase: .paused), MicrophoneView()),
            (.resume, SessionView(), MicrophoneView(session: SessionView(phase: .paused), mode: .duplex)),
            (.unmute, SessionView(), mutedDuplex),
            (.undeafen, SessionView(), mutedDuplex),
            (.undeafen, SessionView(phase: .playing, outputEnabled: false), MicrophoneView()),
            (.unmute, SessionView(), MicrophoneView()),
            (.undeafen, SessionView(), MicrophoneView()),
        ]
        for (action, session, microphone) in cases {
            let harness = Harness()
            harness.screenResumed = false
            harness.foregroundWaitDeadlineNs = 0
            harness.session = session
            harness.microphone = microphone
            harness.preferences = AudioPreferences(outputEnabled: false, microphoneEnabled: false)
            let outcome = await harness.makeController().perform(action)
            XCTAssertFalse(outcome.performed, "\(action) ran without an active scene")
            XCTAssertTrue(harness.actions.allSatisfy { $0 == "expire" || $0 == "awaitSaved" }, "\(harness.actions)")
        }
    }

    func testStopDuringSavedConnectionLoadCancelsPendingConnect() async {
        let harness = Harness()
        let controller = harness.makeController()
        harness.duringLoad = { [weak controller] in _ = await controller?.perform(.stop) }
        let outcome = await controller.perform(.connect)
        XCTAssertFalse(outcome.performed)
        XCTAssertFalse(harness.actions.contains("connectSaved"))
    }

    func testPendingSetupCannotFallBackToThePreviousComputerAfterCancellation() async {
        for action in [VoiceCommandAction.connect, .resume] {
            let harness = Harness()
            harness.connectPending = true
            harness.savedLink = nil
            harness.duringLoad = { [weak harness] in
                harness?.connectPending = false
                harness?.savedLink = "micdrop-pair://previous"
            }
            let outcome = await harness.makeController().perform(action)
            XCTAssertFalse(outcome.performed)
            XCTAssertFalse(harness.actions.contains("awaitSaved"))
            XCTAssertFalse(harness.actions.contains("connectSaved"))
        }
    }

    func testStoppingSessionCannotTurnIntoIdleConnectDuringLookup() async {
        for action in [VoiceCommandAction.connect, .resume] {
            for duplex in [false, true] {
                let harness = Harness()
                // Both stopping and idle have a nil output action token.
                let stopping = SessionView(phase: .stopping)
                if duplex {
                    harness.microphone = MicrophoneView(session: stopping, mode: .duplex)
                } else {
                    harness.session = stopping
                }
                harness.duringLoad = { [weak harness] in
                    harness?.session = SessionView()
                    harness?.microphone = MicrophoneView()
                }
                let outcome = await harness.makeController().perform(action)
                XCTAssertFalse(outcome.performed)
                XCTAssertFalse(harness.actions.contains("connectSaved"))
            }
        }
    }

    func testVoiceStartDuringAddressChangeRequiresAFreshCommand() async {
        for action in [VoiceCommandAction.connect, .resume] {
            let harness = Harness()
            harness.savedRevision = nil
            harness.savedLink = nil
            harness.duringLoad = { [weak harness] in harness?.savedLink = "micdrop-pair://restored" }
            let controller = harness.makeController()
            let pending = await controller.perform(action)
            XCTAssertFalse(pending.performed)
            XCTAssertFalse(harness.actions.contains("awaitSaved"))
            XCTAssertFalse(harness.actions.contains("connectSaved"))

            harness.savedRevision = 2
            harness.savedLink = "micdrop-pair://restored"
            let fresh = await controller.perform(action)
            XCTAssertTrue(fresh.performed)
            XCTAssertEqual(harness.actions.filter { $0 == "connectSaved" }.count, 1)
        }
    }

    func testVoiceStartCannotFollowAWriteDuringLookupOrActivation() async {
        for action in [VoiceCommandAction.connect, .resume] {
            for duringLookup in [true, false] {
                let harness = Harness()
                if duringLookup {
                    harness.savedLink = nil
                    harness.duringLoad = { [weak harness] in
                        harness?.savedRevision = 2
                        harness?.savedLink = "micdrop-pair://other"
                    }
                } else {
                    // A failed write restores exactly the same link at a new revision.
                    harness.onScreenCheck = { [weak harness] in harness?.savedRevision = 2 }
                }
                let outcome = await harness.makeController().perform(action)
                XCTAssertFalse(outcome.performed)
                XCTAssertFalse(harness.actions.contains("connectSaved"))
            }
        }
    }

    func testIdleConnectCanStillLoadTheFirstSavedComputer() async {
        let harness = Harness()
        harness.savedLink = nil
        harness.duringLoad = { [weak harness] in harness?.savedLink = "micdrop-pair://saved" }
        let outcome = await harness.makeController().perform(.connect)
        XCTAssertTrue(outcome.performed)
        XCTAssertEqual(harness.actions.filter { $0 == "connectSaved" }.count, 1)
    }

    func testNewSetupDuringActivationCannotResumePausedPlayback() async {
        let harness = Harness()
        harness.session = SessionView(phase: .paused)
        harness.sessionToken = "paused"
        harness.onScreenCheck = { [weak harness] in harness?.connectPending = true }
        let outcome = await harness.makeController().perform(.resume)
        XCTAssertFalse(outcome.performed)
        XCTAssertFalse(harness.actions.contains("resumePlayback"))
    }

    func testPendingPairingCannotGainAMicrophoneWhileWaitingForActivation() async {
        for action in [VoiceCommandAction.unmute, .undeafen] {
            for alreadyPending in [true, false] {
                let harness = Harness()
                harness.connectPending = alreadyPending
                harness.preferences = AudioPreferences(outputEnabled: true, microphoneEnabled: false)
                harness.onScreenCheck = { [weak harness] in harness?.connectPending = true }
                let controller = harness.makeController()
                let blocked = await controller.perform(action)
                XCTAssertFalse(blocked.performed)
                XCTAssertTrue(blocked.message.contains("setup"))
                XCTAssertEqual(harness.preferences.connectionMode, .playback)
                XCTAssertFalse(harness.actions.contains("refresh"))

                harness.connectPending = false
                harness.onScreenCheck = nil
                let fresh = await controller.perform(action)
                XCTAssertTrue(fresh.performed)
                XCTAssertEqual(harness.preferences.connectionMode, .duplex)
            }
        }
    }

    func testStopStillCancelsPendingSetupWithoutWaitingForTheSavedLink() async {
        let harness = Harness()
        harness.connectPending = true
        harness.savedLink = nil
        harness.screenResumed = false
        let outcome = await harness.makeController().perform(.stop)
        XCTAssertTrue(outcome.performed)
        XCTAssertTrue(harness.actions.contains("stop"))
        XCTAssertFalse(harness.actions.contains("awaitSaved"))
    }

    func testCancelledUnmuteCannotChangeALiveMicrophone() async {
        let harness = Harness()
        harness.microphone = MicrophoneView(
            session: SessionView(phase: .playing), muted: true, changing: false, mode: .duplex)
        let controller = harness.makeController()
        let unmute = Task { @MainActor in await controller.perform(.unmute) }
        unmute.cancel()
        let outcome = await unmute.value
        XCTAssertFalse(outcome.performed)
        XCTAssertTrue(harness.microphone.muted)
        XCTAssertFalse(harness.actions.contains("micMuted(false)"))
    }

    func testResumeCannotTurnIntoANewConnectionDuringLookup() async {
        let harness = Harness()
        harness.session = SessionView(phase: .paused)
        harness.sessionToken = "paused"
        harness.duringLoad = { [weak harness] in
            harness?.session = SessionView()
            harness?.sessionToken = nil
        }
        let outcome = await harness.makeController().perform(.resume)
        XCTAssertFalse(outcome.performed)
        XCTAssertFalse(harness.actions.contains("connectSaved"))
    }

    func testExpiringDuplexOnEntryCannotRedirectTheCommandToIdle() async {
        for action in [VoiceCommandAction.connect, .resume, .mute, .unmute, .deafen, .undeafen] {
            let harness = Harness()
            let enabled = action != .unmute && action != .undeafen
            harness.preferences = AudioPreferences(outputEnabled: enabled, microphoneEnabled: enabled)
            harness.microphone = MicrophoneView(
                session: SessionView(phase: .interrupted, outputEnabled: enabled), muted: !enabled, mode: .duplex)
            harness.sessionToken = "interrupted"
            harness.onExpiryCheck = { [weak harness] in
                harness?.sessionToken = nil
                harness?.microphone.session = SessionView(
                    phase: .ended, message: SessionLifecycle.Messages.duplexPauseExpired)
            }

            let controller = harness.makeController()
            let expired = await controller.perform(action)
            XCTAssertFalse(expired.performed, "\(action)")
            XCTAssertEqual(expired.message, SessionLifecycle.Messages.duplexPauseExpired)
            XCTAssertEqual(harness.actions, ["expire"])

            // A separate request made while idle can use the saved computer or change the next connection.
            harness.onExpiryCheck = nil
            let fresh = await controller.perform(action)
            XCTAssertTrue(fresh.performed, "\(action)")
            if action == .connect || action == .resume {
                XCTAssertEqual(harness.actions.filter { $0 == "connectSaved" }.count, 1)
            } else {
                XCTAssertEqual(harness.preferences.microphoneEnabled, !enabled)
            }
        }
    }

    func testKeepPausedOverridesAnOlderVoiceResumeOnTheSameSession() async {
        for action in [VoiceCommandAction.connect, .resume] {
            for phase in [SessionPhase.interrupted, .pausing, .paused] {
                let harness = Harness()
                harness.session = SessionView(phase: phase)
                harness.sessionToken = "same playback"
                let keepPaused: () -> Void = { [weak harness] in
                    harness?.pauseRevision &+= 1
                    if phase == .interrupted { harness?.session = SessionView(phase: .paused) }
                }
                if phase == .interrupted {
                    harness.duringLoad = {
                        await Task.yield()
                        keepPaused()
                    }
                } else {
                    // A headset Pause may keep the same phase while the old worker closes
                    // or cancel a media Play lookup and leave the card paused again.
                    harness.screenResumed = false
                    harness.foregroundWaitDeadlineNs = 2_000_000_000
                    harness.onScreenCheck = { [weak harness] in
                        harness?.onScreenCheck = { [weak harness] in
                            keepPaused()
                            harness?.onScreenCheck = nil
                            harness?.screenResumed = true
                        }
                    }
                }
                let controller = harness.makeController()
                let stale = await controller.perform(action)
                XCTAssertFalse(stale.performed)
                XCTAssertEqual(stale.message, "MicDrop command cancelled.")
                XCTAssertFalse(harness.actions.contains("resumePlayback"))
                XCTAssertFalse(harness.actions.contains("connectSaved"))

                harness.duringLoad = nil
                let fresh = await controller.perform(.resume)
                XCTAssertTrue(fresh.performed)
                XCTAssertEqual(harness.actions.filter { $0 == "resumePlayback" }.count, 1)
            }
        }
    }

    func testExistingDuplexResumeDoesNotRequireASavedComputer() async {
        let harness = Harness()
        harness.savedLink = nil
        harness.sessionToken = "paused"
        harness.microphone = MicrophoneView(session: SessionView(phase: .paused), mode: .duplex)
        let outcome = await harness.makeController().perform(.resume)
        XCTAssertTrue(outcome.performed)
        XCTAssertTrue(harness.actions.contains("resumeDuplex"))
        XCTAssertFalse(harness.actions.contains("connectSaved"))
    }

    func testResumeReportsImmediateRejectionWithoutSpeakingPrivateStatusOrTryingAnotherComputer() async {
        for action in [VoiceCommandAction.connect, .resume] {
            for (duplex, message, guidance) in [
                (true, SessionLifecycle.Messages.duplexResumeFailed, "microphone access"),
                (true, SessionLifecycle.Messages.duplexPauseExpired, "5 minutes"),
                (false, SessionLifecycle.Messages.outputReselect, "audio output"),
                (false, "Private computer name and connection details", "check the connection"),
            ] {
                let harness = Harness()
                if duplex {
                    harness.microphone = MicrophoneView(session: SessionView(phase: .paused), mode: .duplex)
                } else {
                    harness.session = SessionView(phase: .interrupted)
                }
                harness.transportResult = SessionView(phase: .ended, message: message)
                let outcome = await harness.makeController().perform(action)
                XCTAssertFalse(outcome.performed)
                XCTAssertTrue(outcome.message.contains(guidance))
                XCTAssertFalse(outcome.message.contains("Private"))
                XCTAssertTrue(harness.actions.contains(duplex ? "resumeDuplex" : "resumePlayback"))
                XCTAssertFalse(harness.actions.contains("connectSaved"))
                XCTAssertEqual(harness.actions.last, "refresh")
            }
        }
    }

    func testQueuedResumeAndPendingSavedLinkLookupStillReportProgress() async {
        for duplex in [true, false] {
            let harness = Harness()
            if duplex {
                harness.microphone = MicrophoneView(session: SessionView(phase: .pausing), mode: .duplex)
            } else {
                harness.session = SessionView(phase: .pausing)
            }
            harness.transportResult = SessionView(phase: .pausing)
            let queued = await harness.makeController().perform(.resume)
            XCTAssertTrue(queued.performed)
            XCTAssertEqual(queued.message, "Resuming MicDrop.")
        }
        let harness = Harness()
        harness.session = SessionView(phase: .paused)
        // PlaybackSessionController.commandView projects a pending Play lookup as connecting.
        let lookup = await harness.makeController().perform(.resume)
        XCTAssertTrue(lookup.performed)
        XCTAssertTrue(harness.actions.contains("resumePlayback"))
    }

    func testResumeWithoutAnAcceptedPlayRequestDoesNotClaimProgress() async {
        for phase in [SessionPhase.paused, .interrupted, .stopping] {
            let harness = Harness()
            harness.session = SessionView(phase: .paused)
            harness.transportResult = SessionView(phase: phase)
            let outcome = await harness.makeController().perform(.resume)
            XCTAssertFalse(outcome.performed)
            XCTAssertFalse(harness.actions.contains("connectSaved"))
        }
    }

    func testPauseDuringStartupReportsStopInsteadOfPromisingAResumableCard() async {
        for phase in [SessionPhase.stopping, .ended] {
            let harness = Harness()
            harness.session = SessionView(phase: .connecting)
            harness.transportResult = SessionView(phase: phase, message: "Private status")
            let outcome = await harness.makeController().perform(.pause)
            XCTAssertFalse(outcome.performed)
            XCTAssertTrue(outcome.message.contains("stopped"))
            XCTAssertFalse(outcome.message.contains("Private"))
            XCTAssertTrue(harness.actions.contains("pausePlayback"))
        }
    }

    func testUnmuteDoesNotFollowAReplacementSessionOrChangeIdlePreferences() async {
        for replacement in [true, false] {
            let harness = Harness()
            harness.preferences = AudioPreferences(microphoneEnabled: false)
            harness.microphone = MicrophoneView(
                session: SessionView(phase: .playing), muted: true, changing: false, mode: .duplex)
            harness.sessionToken = "original"
            harness.onScreenCheck = { [weak harness] in
                harness?.sessionToken = replacement ? "replacement" : nil
                if !replacement { harness?.microphone = MicrophoneView() }
            }
            let outcome = await harness.makeController().perform(.unmute)
            XCTAssertFalse(outcome.performed)
            XCTAssertFalse(harness.preferences.microphoneEnabled)
            XCTAssertFalse(harness.actions.contains("micMuted(false)"))
        }
    }

    func testConnectDoesNotFollowADifferentSavedComputer() async {
        let harness = Harness()
        harness.onScreenCheck = { [weak harness] in harness?.savedLink = "micdrop-pair://other" }
        let outcome = await harness.makeController().perform(.connect)
        XCTAssertFalse(outcome.performed)
        XCTAssertFalse(harness.actions.contains("connectSaved"))
    }

    func testUnmuteRejectsLateActivationAndLateFinalCheck() async {
        // Advance during the first active poll or the final scene check, without a real stall.
        for lateCheck in [2, 3] {
            let harness = Harness()
            harness.screenResumed = false
            harness.microphone = MicrophoneView(
                session: SessionView(phase: .playing), muted: true, changing: false, mode: .duplex)
            let start = ContinuousClock.now
            var checks = 0
            harness.now = { checks >= lateCheck ? start + .seconds(4) : start }
            harness.onScreenCheck = { [weak harness] in
                checks += 1
                if checks == 2 { harness?.screenResumed = true }
            }
            let outcome = await harness.makeController().perform(.unmute)
            XCTAssertFalse(outcome.performed)
            XCTAssertEqual(outcome.message, "Open MicDrop and try again.")
            XCTAssertTrue(harness.microphone.muted)
            XCTAssertFalse(harness.actions.contains("micMuted(false)"))
        }
    }

    func testForegroundDeadlineExcludesLookupAndRejectsExactExpiry() async {
        for elapsed in [99, 100] {
            let harness = Harness()
            var now = ContinuousClock.now
            harness.now = { now }
            harness.duringLoad = { now += .seconds(2) }
            harness.onScreenCheck = { [weak harness] in
                now += .milliseconds(elapsed)
                harness?.onScreenCheck = nil
            }
            let outcome = await harness.makeController().perform(.connect)
            XCTAssertEqual(outcome.performed, elapsed < 100)
            XCTAssertEqual(harness.actions.contains("connectSaved"), elapsed < 100)
        }
    }

    func testUnmuteWaitsForActivationAndAppliesOnce() async {
        let harness = Harness()
        harness.screenResumed = false
        harness.microphone = MicrophoneView(
            session: SessionView(phase: .playing), muted: true, changing: false, mode: .duplex)
        var checks = 0
        harness.onScreenCheck = { [weak harness] in
            checks += 1
            if checks == 2 { harness?.screenResumed = true }
        }
        let outcome = await harness.makeController().perform(.unmute)
        XCTAssertTrue(outcome.performed)
        XCTAssertEqual(harness.actions.filter { $0 == "micMuted(false)" }.count, 1)
        XCTAssertFalse(harness.microphone.muted)
    }

    func testMuteAndDeafenNeverWaitForActivation() async {
        for action in [VoiceCommandAction.mute, .deafen] {
            let harness = Harness()
            harness.screenResumed = false
            harness.onScreenCheck = { XCTFail("Background actions do not require scene activation") }
            harness.microphone = MicrophoneView(
                session: SessionView(phase: .playing), muted: false, changing: false, mode: .duplex)
            let outcome = await harness.makeController().perform(action)
            XCTAssertTrue(outcome.performed)
            XCTAssertTrue(harness.microphone.muted)
            XCTAssertEqual(harness.microphone.session.outputEnabled, action == .mute)
        }
    }

    func testDeafenAndUndeafenDuplexToggleBothOutputAndMicrophone() async {
        let harness = Harness()
        harness.microphone = MicrophoneView(
            session: SessionView(phase: .playing, outputEnabled: true),
            muted: false,
            changing: false,
            mode: .duplex)
        let controller = harness.makeController()

        let deafen = await controller.perform(.deafen)
        XCTAssertTrue(deafen.performed)
        XCTAssertTrue(harness.actions.contains("micOut(false)"))
        XCTAssertTrue(harness.actions.contains("micMuted(true)"))
        XCTAssertFalse(harness.microphone.session.outputEnabled)
        XCTAssertTrue(harness.microphone.muted)

        harness.actions.removeAll()
        let undeafen = await controller.perform(.undeafen)
        XCTAssertTrue(undeafen.performed)
        XCTAssertTrue(harness.actions.contains("micOut(true)"))
        XCTAssertTrue(harness.actions.contains("micMuted(false)"))
        XCTAssertTrue(harness.microphone.session.outputEnabled)
        XCTAssertFalse(harness.microphone.muted)
    }

    func testUndeafenHonorsNewerDuplexSilenceDuringActivation() async {
        for mute in [false, true] {
            let harness = Harness()
            harness.sessionToken = "same duplex"
            harness.microphone = MicrophoneView(
                session: SessionView(phase: .playing, outputEnabled: !mute),
                muted: !mute, changing: false, mode: .duplex)
            harness.screenResumed = false
            harness.foregroundWaitDeadlineNs = 2_000_000_000
            var checks = 0
            harness.onScreenCheck = { [weak harness] in
                checks += 1
                guard checks == 2, let harness else { return }
                // A live Windows edit can switch off the output or request Mute
                // before the worker acknowledges it. Neither replaces the session.
                harness.microphone.session.outputEnabled = false
                harness.microphone.muted = true
                harness.microphone.changing = mute
                harness.screenResumed = true
            }
            let controller = harness.makeController()
            let stale = await controller.perform(.undeafen)
            XCTAssertEqual(stale.message, "MicDrop command cancelled.")
            XCTAssertTrue(harness.microphone.muted)
            XCTAssertFalse(harness.microphone.session.outputEnabled)
            XCTAssertFalse(harness.actions.contains("refresh"))

            harness.microphone.changing = false
            let fresh = await controller.perform(.undeafen)
            XCTAssertTrue(fresh.performed)
            XCTAssertTrue(harness.microphone.session.outputEnabled)
            XCTAssertFalse(harness.microphone.muted)
        }
    }

    func testDuplexAudioReplyReflectsExpiryDuringTheMicrophoneChange() async {
        for phase in [SessionPhase.paused, .interrupted] {
            for action in [VoiceCommandAction.mute, .unmute, .undeafen] {
                let harness = Harness()
                harness.sessionToken = "retained duplex"
                harness.microphone = MicrophoneView(
                    session: SessionView(phase: phase, outputEnabled: action != .undeafen),
                    muted: action != .mute, mode: .duplex)
                // Undeafen applied output first. The mic setter's own deadline check ends the pause.
                harness.transportResult = SessionView(
                    phase: .ended, message: SessionLifecycle.Messages.duplexPauseExpired)
                let outcome = await harness.makeController().perform(action)
                XCTAssertFalse(outcome.performed)
                XCTAssertEqual(outcome.message, SessionLifecycle.Messages.duplexPauseExpired)
                XCTAssertTrue(harness.microphone.muted)
                if action == .undeafen {
                    XCTAssertEqual(harness.actions.filter { $0.hasPrefix("mic") }, ["micOut(true)", "micMuted(false)"])
                }
                XCTAssertEqual(harness.actions.last, "refresh")
            }
        }
    }

    func testFinishingDuplexDoesNotSpeakAnUnconfirmedMuteOrAnUnrelatedEnding() async {
        for phase in [SessionPhase.stopping, .ended] {
            let harness = Harness()
            harness.microphone = MicrophoneView(
                session: SessionView(phase: .pausing), muted: false, changing: true, mode: .duplex)
            harness.transportResult = SessionView(phase: phase, message: "Private status")
            let outcome = await harness.makeController().perform(.mute)
            XCTAssertFalse(outcome.performed)
            XCTAssertEqual(
                outcome.message, L10n.string("voice.command_cancelled", fallback: "MicDrop command cancelled."))
        }
    }

    func testUndeafenStillRestoresOutputDuringAnExistingMuteChange() async {
        let harness = Harness()
        harness.microphone = MicrophoneView(
            session: SessionView(phase: .playing, outputEnabled: false),
            muted: true, changing: true, mode: .duplex)
        let outcome = await harness.makeController().perform(.undeafen)
        XCTAssertFalse(outcome.performed)
        XCTAssertTrue(harness.microphone.session.outputEnabled)
        XCTAssertTrue(harness.microphone.muted)
        XCTAssertFalse(harness.actions.contains("micMuted(false)"))
    }

    func testUndeafenHonorsANewerIdleToggleDuringActivation() async {
        for mute in [false, true] {
            let harness = Harness()
            harness.preferences = AudioPreferences(outputEnabled: !mute, microphoneEnabled: mute)
            harness.onScreenCheck = { [weak harness] in
                harness?.preferences.outputEnabled = false
                harness?.preferences.microphoneEnabled = false
            }
            let outcome = await harness.makeController().perform(.undeafen)
            XCTAssertFalse(outcome.performed)
            XCTAssertFalse(harness.preferences.microphoneEnabled)
            XCTAssertFalse(harness.preferences.outputEnabled)
        }
    }

    func testBackgroundSafeCommandsRunEvenWhenScreenNotResumed() async {
        let harness = Harness()
        harness.screenResumed = false
        harness.session = SessionView(phase: .playing, outputEnabled: true)
        let controller = harness.makeController()

        let pause = await controller.perform(.pause)
        XCTAssertTrue(pause.performed)
        XCTAssertTrue(harness.actions.contains("pausePlayback"))

        harness.actions.removeAll()
        let stop = await controller.perform(.stop)
        XCTAssertTrue(stop.performed)
        XCTAssertTrue(harness.actions.contains("stop"))
    }

    func testIdleDeafenAndUndeafenUpdatePreferences() async {
        let harness = Harness()
        harness.preferences = AudioPreferences(outputEnabled: true, microphoneEnabled: true)
        let controller = harness.makeController()

        let deafen = await controller.perform(.deafen)
        XCTAssertTrue(deafen.performed)
        XCTAssertFalse(harness.preferences.outputEnabled)
        XCTAssertFalse(harness.preferences.microphoneEnabled)

        let undeafen = await controller.perform(.undeafen)
        XCTAssertTrue(undeafen.performed)
        XCTAssertTrue(harness.preferences.outputEnabled)
        XCTAssertTrue(harness.preferences.microphoneEnabled)
    }

    func testAppShortcutsProviderStaysWithinAppleTenShortcutLimit() {
        let shortcuts = MicDropAppShortcuts.appShortcuts
        XCTAssertEqual(shortcuts.count, 8)
        XCTAssertLessThanOrEqual(shortcuts.count, 10)
    }

    func testIntentAuthenticationPoliciesMatchSecurityModel() {
        XCTAssertEqual(ConnectMicDropIntent.authenticationPolicy, .requiresLocalDeviceAuthentication)
        XCTAssertEqual(ResumeMicDropIntent.authenticationPolicy, .requiresLocalDeviceAuthentication)
        XCTAssertEqual(UnmuteMicDropIntent.authenticationPolicy, .requiresLocalDeviceAuthentication)
        XCTAssertEqual(UndeafenMicDropIntent.authenticationPolicy, .requiresLocalDeviceAuthentication)

        XCTAssertEqual(StopMicDropIntent.authenticationPolicy, .alwaysAllowed)
        XCTAssertEqual(PauseMicDropIntent.authenticationPolicy, .alwaysAllowed)
        XCTAssertEqual(MuteMicDropIntent.authenticationPolicy, .alwaysAllowed)
        XCTAssertEqual(DeafenMicDropIntent.authenticationPolicy, .alwaysAllowed)
    }

    func testRelockingWhileWaitingPreventsVoiceAudioChanges() async {
        for action in [VoiceCommandAction.connect, .resume, .unmute, .undeafen] {
            let harness = Harness()
            switch action {
            case .resume:
                harness.microphone = MicrophoneView(session: SessionView(phase: .paused), mode: .duplex)
            case .unmute, .undeafen:
                harness.microphone = MicrophoneView(
                    session: SessionView(phase: .playing, outputEnabled: action == .unmute),
                    muted: true, changing: false, mode: .duplex)
            default:
                break
            }
            // The foreground scene flag can lag the change in protected data availability.
            if action == .connect {
                harness.duringLoad = { [weak harness] in harness?.deviceLocked = true }
            } else {
                harness.onScreenCheck = { [weak harness] in harness?.deviceLocked = true }
            }
            let outcome = await harness.makeController().perform(action)
            XCTAssertFalse(outcome.performed, "\(action) after relock")
            XCTAssertEqual(outcome.message, "Unlock your iPhone first.")
            XCTAssertTrue(harness.actions.allSatisfy { ["expire", "awaitSaved"].contains($0) }, "\(harness.actions)")
        }
    }

    func testLockedDeviceBlocksAudioEnablingAndIdlePrefsWhileAllowingEmergencyControls() async {
        for action in [VoiceCommandAction.connect, .resume, .unmute, .undeafen] {
            let harness = Harness()
            harness.deviceLocked = true
            harness.screenResumed = false
            harness.microphone = MicrophoneView(
                session: SessionView(phase: .playing, outputEnabled: false),
                muted: true, changing: false, mode: .duplex)
            let outcome = await harness.makeController().perform(action)
            XCTAssertFalse(outcome.performed, "\(action) should fail while locked")
            XCTAssertEqual(outcome.message, "Unlock your iPhone first.")
            XCTAssertFalse(harness.actions.contains("awaitSaved"))
            XCTAssertFalse(harness.actions.contains("connectSaved"))
            XCTAssertTrue(harness.microphone.muted)
        }

        // Active-session Stop, Pause, Mute, and Deafen remain usable while locked.
        let activeDuplex = Harness()
        activeDuplex.deviceLocked = true
        activeDuplex.screenResumed = false
        activeDuplex.microphone = MicrophoneView(
            session: SessionView(phase: .playing, outputEnabled: true),
            muted: false, changing: false, mode: .duplex)
        let muteOutcome = await activeDuplex.makeController().perform(.mute)
        XCTAssertTrue(muteOutcome.performed)
        XCTAssertTrue(activeDuplex.microphone.muted)

        let stopOutcome = await activeDuplex.makeController().perform(.stop)
        XCTAssertTrue(stopOutcome.performed)
        XCTAssertTrue(activeDuplex.actions.contains("stop"))

        // Idle Mute and Deafen must not mutate saved preferences while locked.
        for action in [VoiceCommandAction.mute, .deafen] {
            let idle = Harness()
            idle.deviceLocked = true
            idle.screenResumed = false
            idle.preferences = AudioPreferences(outputEnabled: true, microphoneEnabled: true)
            let outcome = await idle.makeController().perform(action)
            XCTAssertFalse(outcome.performed)
            XCTAssertEqual(outcome.message, "Unlock your iPhone first.")
            XCTAssertTrue(idle.preferences.outputEnabled)
            XCTAssertTrue(idle.preferences.microphoneEnabled)
        }
    }
}
