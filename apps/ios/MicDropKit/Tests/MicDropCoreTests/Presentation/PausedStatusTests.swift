import Foundation
import MicDropCore
import XCTest

/// A paused playback session tells its owner how to get the audio back. Play is a media control (lock screen,
/// Control Center); in the app the action is the button in the action bar. The status card names Reconnect only
/// while that button is offered, and the lifecycle text that the media controls rely on stays as it is.
final class PausedStatusTests: XCTestCase {
    private let paused = SessionLifecycle.Messages.paused
    private let acknowledged = ReportText.StopConfirmation.acknowledged.suffix
    private let hint = "Paused. Tap Reconnect here or Play in the media controls."

    private func render(
        _ phase: SessionPhase = .paused, message: String, _ configure: (inout ControlsInput) -> Void = { _ in }
    ) -> ControlsRender {
        PresentationFixtures.derive { input in
            input.saved = PresentationFixtures.pairedSaved
            input.session = PresentationFixtures.session(phase, message: message)
            configure(&input)
        }
    }

    func testASavedConnectionNamesReconnectAndKeepsTheAcknowledgement() {
        XCTAssertEqual(Strings.statusPausedReconnect, hint)
        XCTAssertEqual(paused, "Paused. Play reconnects to live audio.")

        let acknowledgedPause = render(message: paused + acknowledged)
        XCTAssertTrue(acknowledgedPause.connectEnabled)
        XCTAssertEqual(acknowledgedPause.connectLabel, Strings.reconnect)
        XCTAssertEqual(acknowledgedPause.statusTitle, "Paused")
        XCTAssertEqual(
            acknowledgedPause.statusText,
            PresentationFixtures.destination + "\n" + hint + "\nYour computer confirmed the stream ended.")

        let plainPause = render(message: paused)
        XCTAssertEqual(plainPause.statusText, PresentationFixtures.destination + "\n" + hint)
    }

    func testRestoredPlaybackAdvicePreservesTheReceiptAndYieldsToDiscoveryAndOutputNotices() {
        var input = PresentationFixtures.idle {
            $0.saved = PresentationFixtures.pairedSaved
            $0.session = SessionView(phase: .paused, message: paused + acknowledged)
            $0.restoredPause = .differentConnection
        }
        let mismatch = ControlsDeriver.derive(input)
        XCTAssertEqual(mismatch.statusText, "Paused. The saved connection differs from this session." + acknowledged)
        input.rediscoverOnRetry = true
        let find = ControlsDeriver.derive(input)
        XCTAssertEqual(find.statusText, Strings.statusPausedFind + acknowledged)
        XCTAssertEqual(find.diagnosticsText, mismatch.diagnosticsText)
        input.rediscoverOnRetry = false
        input.idleMessage = Strings.outputReselect
        XCTAssertEqual(ControlsDeriver.derive(input).statusText, Strings.outputReselect)
    }

    func testLivePauseUsesTheConfirmedDestinationForAdviceInEachLanguage() {
        for locale in ["en", "es", "de", "ja"] {
            L10n.withLocale(locale) {
                let receipt = ReportText.StopConfirmation.acknowledged.suffix
                for reconnect in [false, true] {
                    var lifecycle = SessionLifecycle()
                    lifecycle.begin("session", destination: "")
                    lifecycle.setDestination("session", "B", savedPlayback: reconnect)
                    lifecycle.update("session", phase: .playing)
                    lifecycle.pause("session", automatic: false)
                    lifecycle.finish("session", message: SessionLifecycle.Messages.paused + receipt)
                    var input = ControlsInput(session: lifecycle.view, saved: PresentationFixtures.pairedSaved)
                    func check(_ hint: String) {
                        let card = ControlsDeriver.derive(input)
                        XCTAssertEqual(card.statusText, "B\n" + hint + receipt)
                        XCTAssertTrue(card.connectEnabled)
                        XCTAssertEqual(card.connectLabel, Strings.reconnect)
                    }
                    check(Strings.statusPausedReconnect)
                    input.restoredPause = .unverified
                    check(Strings.statusPausedShort)
                    input.restoredPause = .differentConnection
                    check(Strings.statusPausedDifferentConnection)
                    input.rediscoverOnRetry = true
                    check(Strings.statusPausedFind)
                }
            }
        }
    }

    func testPausedDiscoveryNamesTheNextStepWithoutPromisingSoundWhenListenIsOff() {
        for (locale, prompt) in [
            ("en", "Paused. Tap %1$@, then select your computer."),
            ("es", "En pausa. Pulsa %1$@ y selecciona tu equipo."),
            ("de", "Pausiert. Tippe auf %1$@ und wähle dann deinen Computer aus."),
            ("ja", "一時停止中です。「%1$@」をタップしてから、パソコンを選んでください。"),
        ] {
            L10n.withLocale(locale) {
                let receipt = ReportText.StopConfirmation.acknowledged.suffix
                let session = SessionView(
                    phase: .paused, message: SessionLifecycle.Messages.paused + receipt, outputEnabled: false)
                var input = ControlsInput(
                    session: session, saved: PresentationFixtures.pairedSaved, latestDiagnostics: "report",
                    rediscoverOnRetry: true)
                let card = ControlsDeriver.derive(input)
                XCTAssertTrue(card.discoveryEnabled)
                XCTAssertEqual(card.discoveryButtonLabel, Strings.findWindows)
                XCTAssertEqual(card.statusText, L10n.apply(prompt, arguments: [card.discoveryButtonLabel]) + receipt)
                XCTAssertEqual(card.quickListenLabel, Strings.quickListenOff)
                XCTAssertFalse(card.outputChecked)
                XCTAssertEqual(card.diagnosticsText, "report")

                input.discovery.searching = true
                XCTAssertEqual(ControlsDeriver.derive(input).statusText, Strings.statusPausedShort + receipt)
            }
        }
    }

    func testPausingAndInterruptedPlaybackShowPausedWithoutTurningOutputOff() {
        for phase in [SessionPhase.pausing, .paused, .interrupted] {
            let enabled = render(phase, message: paused)
            XCTAssertTrue(enabled.outputChecked)
            XCTAssertEqual(enabled.quickListenLabel, "Listen · Paused")
            XCTAssertFalse(enabled.quickListenActive)
            XCTAssertEqual(enabled.outputToggleLabel, "Play desktop audio (paused)")
            XCTAssertEqual(enabled.outputStateText, "Audio paused")
            XCTAssertTrue(enabled.outputSummary.hasPrefix("Audio paused · "))

            let disabled = render(phase, message: paused) { $0.session.outputEnabled = false }
            XCTAssertEqual(disabled.quickListenLabel, "Listen · Off")
            XCTAssertEqual(disabled.outputStateText, "Audio silenced")
            XCTAssertFalse(disabled.outputChecked)
        }
        let live = render(.playing, message: "")
        XCTAssertEqual(live.quickListenLabel, "Listen · On")
        XCTAssertTrue(live.quickListenActive)
    }

    func testDuplexPauseKeepsTheResumeChoiceAndAnOutputHoldLeavesTheMicrophoneLive() {
        for phase in [SessionPhase.pausing, .paused, .interrupted] {
            for muted in [false, true] {
                let duplex = render(message: paused) {
                    $0.mic = PresentationFixtures.mic(phase, mode: .duplex, muted: muted)
                }
                XCTAssertEqual(duplex.quickListenLabel, "Listen · Paused")
                XCTAssertEqual(duplex.micChecked, !muted)
                XCTAssertEqual(duplex.micToggleLabel, "Send microphone on resume")
                XCTAssertEqual(duplex.micToggleHelp, Strings.microphonePausedHelp)
                XCTAssertEqual(duplex.quickMicLabel, muted ? "Mic · Muted" : "Mic · Paused")
                XCTAssertFalse(duplex.quickMicActive)
                XCTAssertTrue(
                    duplex.microphoneSummary.hasPrefix(muted ? "Microphone muted · " : "Microphone paused · "))
                XCTAssertEqual(duplex.connectLabel, Strings.resumeDuplex)
            }
        }
        let held = render(message: "") {
            $0.mic = PresentationFixtures.mic(.playing, mode: .duplex, outputPause: .bluetooth)
        }
        XCTAssertEqual(held.quickListenLabel, "Listen · Paused")
        XCTAssertEqual(held.quickMicLabel, "Mic · On")
        XCTAssertTrue(held.quickMicActive)
        XCTAssertEqual(held.micToggleLabel, Strings.enableMicrophone)
    }

    func testNetworkHoldFollowsTheWorkerAndKeepsTheUsersChoices() {
        for phase in [SessionPhase.recovering, .playing] {
            var session = PresentationFixtures.session(phase)
            session.networkHeld = true
            let playback = PresentationFixtures.derive { $0.session = session }
            XCTAssertEqual(playback.quickListenLabel, "Listen · Paused")
            XCTAssertTrue(playback.outputChecked)
            XCTAssertFalse(playback.quickListenActive)
            XCTAssertNotEqual(MediaPresentation.nowPlayingStatus(session, automatic: false, queued: false), "Live")
            var mic = MicrophoneView(session: session, muted: true, mode: .duplex)
            let silenced = PresentationFixtures.derive { $0.mic = mic }
            XCTAssertEqual(silenced.quickListenLabel, "Listen · Paused")
            XCTAssertEqual(silenced.quickMicLabel, "Mic · Muted")
            mic.session.networkHeld = false
            mic.microphoneRecoveryPending = true
            mic.muted = false
            let verifying = PresentationFixtures.derive { $0.mic = mic }
            XCTAssertEqual(verifying.quickListenLabel, "Listen · On")
            XCTAssertEqual(verifying.quickMicLabel, "Mic · Paused")
            mic.microphoneRecoveryPending = false
            let live = PresentationFixtures.derive { $0.mic = mic }
            XCTAssertEqual(live.quickMicLabel, "Mic · On")
        }
    }

    func testHeadsetRecoveryShowsTheHoldWithoutOverridingMuteOrOfferingManualResume() {
        var input = PresentationFixtures.idle()
        input.mic = PresentationFixtures.mic(.routeRecovering, mode: .duplex, input: PresentationFixtures.scoInput)
        input.mic.headsetRecoveryPending = true
        let held = ControlsDeriver.derive(input)
        XCTAssertTrue(held.outputChecked)
        XCTAssertTrue(held.micChecked)
        XCTAssertEqual(held.quickListenLabel, "Listen · Paused")
        XCTAssertEqual(held.quickMicLabel, "Mic · Paused")
        XCTAssertEqual(held.micToggleLabel, "Send microphone on resume")
        XCTAssertEqual(held.micToggleHelp, Strings.microphoneHeadsetRecoveryHelp)
        XCTAssertTrue(held.outputSummary.hasPrefix("Audio paused · "))
        XCTAssertFalse(held.resumeDuplex)

        input.mic.muted = true
        input.mic.session.outputEnabled = false
        let silenced = ControlsDeriver.derive(input)
        XCTAssertEqual(silenced.quickListenLabel, "Listen · Off")
        XCTAssertEqual(silenced.outputToggleLabel, Strings.enableAudio)
        XCTAssertEqual(silenced.quickMicLabel, "Mic · Muted")
        XCTAssertTrue(silenced.microphoneSummary.hasPrefix("Microphone muted · "))

        input.mic = PresentationFixtures.mic(.routeRecovering, mode: .duplex, outputPause: .selectedBluetooth)
        let outputOnly = ControlsDeriver.derive(input)
        XCTAssertEqual(outputOnly.quickListenLabel, "Listen · Paused")
        XCTAssertEqual(outputOnly.quickMicLabel, "Mic · On")
        XCTAssertTrue(outputOnly.quickMicActive)
    }

    func testLossOfAutomaticResumeAfterCleanupStillNamesTheDuplexButton() {
        var session = SessionLifecycle()
        session.begin("call", destination: "host")
        session.update("call", phase: .playing)
        session.pause("call", automatic: true, duplex: true)
        session.finish("call", message: SessionLifecycle.Messages.duplexPaused(automatic: true))
        XCTAssertEqual(session.view.phase, .interrupted)
        session.pause("call", automatic: false, duplex: true)
        let screen = PresentationFixtures.derive {
            $0.mic = MicrophoneView(session: session.view, muted: false, mode: .duplex)
        }
        XCTAssertEqual(screen.connectLabel, Strings.resumeDuplex)
        XCTAssertTrue(screen.statusText.contains("Tap \(screen.connectLabel)"))
        XCTAssertFalse(screen.statusText.contains("Play reconnects"))
    }

    func testAnotherActionOrADisabledOneKeepsTheLifecycleText() {
        let unchanged = PresentationFixtures.destination + "\n" + paused + acknowledged

        // A pasted invitation makes the button Connect, and it may be for another computer.
        let pasted = render(message: paused + acknowledged) { $0.entered = "micdrop://pair/v1/example" }
        XCTAssertTrue(pasted.connectEnabled)
        XCTAssertEqual(pasted.connectLabel, Strings.connect)
        XCTAssertEqual(pasted.statusText, unchanged)

        // Without a saved connection there is nothing to reconnect to from the app.
        let unsaved = render(message: paused + acknowledged) { $0.saved = PresentationFixtures.emptySaved }
        XCTAssertFalse(unsaved.connectEnabled)
        XCTAssertEqual(unsaved.statusText, unchanged)

        // A connection attempt that is already under way.
        let pending = render(message: paused + acknowledged) { $0.pendingConnect = true }
        XCTAssertFalse(pending.connectEnabled)
        XCTAssertEqual(pending.connectLabel, Strings.connecting)
        XCTAssertEqual(pending.statusText, unchanged)

        // The saved connection is still being read or written.
        let working = render(message: paused + acknowledged) { $0.saved.working = true }
        XCTAssertFalse(working.connectEnabled)
        XCTAssertEqual(working.statusText, unchanged)

        // Still pausing: the button is not offered until the stream has ended.
        let pausing = render(.pausing, message: paused)
        XCTAssertFalse(pausing.connectEnabled)
        XCTAssertEqual(pausing.statusText, PresentationFixtures.destination + "\n" + paused)
    }

    func testUnconfirmedPauseStillOffersPlayWithoutClaimingTheComputerStopped() {
        for receipt in [ReportText.StopConfirmation.retryOnConnect, .watchdog] {
            let screen = render(message: paused + receipt.suffix)
            XCTAssertEqual(screen.statusTitle, "Paused")
            XCTAssertTrue(screen.statusText.contains(hint))
            XCTAssertTrue(screen.statusText.contains("Your computer did not confirm."))
            XCTAssertEqual(screen.statusText.contains("retry"), receipt == .retryOnConnect)
            XCTAssertFalse(screen.statusText.contains("Stop"))
        }
    }

    func testOtherPausesKeepTheirOwnText() {
        let interrupted = render(.interrupted, message: SessionLifecycle.Messages.automaticPause)
        XCTAssertEqual(
            interrupted.statusText, PresentationFixtures.destination + "\n" + SessionLifecycle.Messages.automaticPause)

        // Listen and talk resumes from its own button.
        let duplex = render(message: paused) { $0.mic = PresentationFixtures.mic(.paused, mode: .duplex) }
        XCTAssertEqual(duplex.connectLabel, Strings.resumeDuplex)
        XCTAssertFalse(duplex.statusText.contains(hint))
    }
}
