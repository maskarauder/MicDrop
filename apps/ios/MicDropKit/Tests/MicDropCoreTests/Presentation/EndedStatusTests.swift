// SPDX-License-Identifier: MPL-2.0
import MicDropCore
import XCTest

final class EndedStatusTests: XCTestCase {
    private let receipt = "\nWindows acknowledged Stop."

    private func end(_ message: String, failed: Bool = true) -> SessionView {
        var session = SessionLifecycle()
        XCTAssertTrue(session.begin("attempt", destination: PresentationFixtures.destination))
        XCTAssertTrue(session.finish("attempt", message: message, failed: failed))
        return session.view
    }

    func testActionSurvivesFailedPlaybackButReceiptAndReportStayInDiagnostics() {
        for error: Error in [HTTPFailure(403), HTTPFailure(423), ControlIOError(.localNetworkDenied)] {
            let described = ConnectionFailure.describe(stage: .playback, error: error)
            let full = described + receipt
            let screen = PresentationFixtures.derive {
                $0.saved = PresentationFixtures.pairedSaved
                $0.session = end(full)
                $0.latestDiagnostics = "Report only"
            }
            XCTAssertEqual(screen.statusText, described)
            XCTAssertEqual(screen.statusTitle, Strings.connectionNeedsAttention)
            XCTAssertEqual(screen.statusTone, .attention)
            XCTAssertEqual(screen.diagnosticsText, full + "\n\nReport only")
            XCTAssertTrue(screen.connectEnabled)
        }
    }

    func testFailedDuplexShowsTheActionOfferedOnScreenAndPreservesTheOriginalReport() {
        let original = ConnectionFailure.describe(.offer, HTTPFailure(423), action: StreamMode.duplex.reconnectAction)
        let view = end(original)
        var input = PresentationFixtures.idle {
            $0.saved = PresentationFixtures.pairedSaved
            $0.mic = MicrophoneView(session: view, muted: false, mode: .duplex)
            $0.showingMicrophone = true
        }
        let screen = ControlsDeriver.derive(input)
        XCTAssertTrue(screen.statusText.contains("4-phone limit"))
        XCTAssertTrue(screen.statusText.contains("tap \(screen.connectLabel)."))
        XCTAssertEqual(screen.connectLabel, Strings.reconnect)
        XCTAssertEqual(screen.diagnosticsText, original)

        input.entered = "micdrop://pair/v1/example"
        XCTAssertEqual(ControlsDeriver.derive(input).statusText, original)
        input.idleMessage = "Choose an output."
        XCTAssertEqual(ControlsDeriver.derive(input).statusText, input.idleMessage)
    }

    func testSingleLineMicAndDuplexStopsFollowTheButtonAndKeepTheReport() {
        let cases: [(StreamMode, String, Bool)] = [
            (.microphone, StreamMode.microphone.endedMessage(.focus), false),
            (.duplex, StreamMode.duplex.endedMessage(.service), false),
            (.duplex, StreamMode.duplex.endedMessage(.output), false),
            (.microphone, StreamMode.microphone.endedMessage(.failure), true),
            (.duplex, SessionLifecycle.Messages.duplexPauseExpired, false),
            (.duplex, SessionLifecycle.Messages.duplexResumeFailed, true),
            (.duplex, "Connection lost. Tap Connect after Windows finishes the session.", true),
            (
                .microphone,
                "The selected input could not reconnect. Check permission and the media output, then tap Connect.", true
            ),
        ]
        for (mode, message, failed) in cases {
            let original = message + receipt
            let view = end(original, failed: failed)
            var input = PresentationFixtures.idle {
                $0.saved = PresentationFixtures.pairedSaved
                $0.prefs = AudioPreferences(microphoneEnabled: true)
                $0.mic = MicrophoneView(session: view, muted: true, mode: mode)
                $0.showingMicrophone = true
            }
            let screen = ControlsDeriver.derive(input)
            XCTAssertTrue(screen.connectEnabled)
            XCTAssertEqual(screen.connectLabel, Strings.reconnect)
            XCTAssertEqual(screen.statusText, message.replacingOccurrences(of: " Connect", with: " Reconnect"))
            XCTAssertEqual(screen.diagnosticsText, original)

            input.microphoneAvailable = false
            let disabled = ControlsDeriver.derive(input)
            XCTAssertFalse(disabled.connectEnabled)
            XCTAssertEqual(disabled.statusText, message)
            input.entered = "micdrop://pair/v1/example"
            let fresh = ControlsDeriver.derive(input)
            XCTAssertEqual(fresh.connectLabel, Strings.connect)
            XCTAssertEqual(fresh.statusText, message)
        }
    }

    func testPermissionAndStartFailuresFollowTheEnabledActionButFreshPairingKeepsConnect() {
        for message in [MicrophonePermissions.deniedText, Strings.connectStartFailed] {
            var input = PresentationFixtures.idle {
                $0.saved = PresentationFixtures.pairedSaved
                $0.idleMessage = message
                $0.settingsLinkSuggested = message == MicrophonePermissions.deniedText
            }
            let screen = ControlsDeriver.derive(input)
            XCTAssertTrue(screen.connectEnabled)
            XCTAssertEqual(screen.connectLabel, Strings.reconnect)
            XCTAssertEqual(screen.statusText, message.replacingOccurrences(of: " Connect", with: " Reconnect"))
            XCTAssertEqual(screen.diagnosticsText, message)
            XCTAssertEqual(screen.openSettingsVisible, input.settingsLinkSuggested)

            var paused = input
            paused.session = PresentationFixtures.session(.paused, message: SessionLifecycle.Messages.paused)
            let retained = ControlsDeriver.derive(paused)
            XCTAssertEqual(retained.connectLabel, Strings.reconnect)
            XCTAssertTrue(retained.statusText.hasSuffix(screen.statusText))
            XCTAssertEqual(retained.diagnosticsText, message)

            input.playbackAvailable = false
            XCTAssertEqual(ControlsDeriver.derive(input).statusText, message)
            input.playbackAvailable = true
            input.entered = "micdrop://pair/v1/example"
            XCTAssertEqual(ControlsDeriver.derive(input).statusText, message)
            input.entered = ""
            input.idleMessage = Strings.invalidInvitation
            XCTAssertEqual(ControlsDeriver.derive(input).statusText, Strings.invalidInvitation)
        }
    }

    func testRetryFormattingLeavesOtherInstructionsAlone() {
        for message in [
            "Connect headphones before retrying.", "Open Connect settings.", "Stopped.", "Tap Connect settings.",
            "Tap Connect when ready. Check the cable first.", "Open Connections.", "Tap Reconnect when ready.",
        ] {
            let screen = PresentationFixtures.derive {
                $0.saved = PresentationFixtures.pairedSaved
                $0.session = end(message)
            }
            XCTAssertEqual(screen.statusText, message)
        }
        let named = PresentationFixtures.derive {
            $0.saved = PresentationFixtures.pairedSaved
            $0.session = end("Studio Connect disappeared. Choose an available input and tap Connect again.")
        }
        XCTAssertEqual(
            named.statusText, "Studio Connect disappeared. Choose an available input and tap Reconnect again.")
    }

    func testIdentityUpgradeKeepsTheFreshInvitationAction() {
        let upgrade = ConnectionFailure.describe(.pairing, SignalingTLSFailure(.windows, .keyUpdate))
        let screen = PresentationFixtures.derive {
            $0.saved = PresentationFixtures.pairedSaved
            $0.session = end(upgrade)
        }
        XCTAssertEqual(screen.statusText, upgrade)
        XCTAssertTrue(upgrade.hasSuffix("tap Connect."))
    }

    func testUnsavedDiscoveryRetriesOnlyChangeTheButtonAndKeepTheOriginalReport() {
        for message in [
            ConnectionFailure.describe(.pairing, HTTPFailure(410)),
            ConnectionFailure.describe(.pairing, HTTPFailure(423), action: Strings.connect),
            SessionLifecycle.Messages.backgroundSetupExpired,
            StreamMode.duplex.endedMessage(.focus),
            "Studio Connect disappeared. Choose an available input and tap Connect again.",
        ] {
            let full = message + receipt
            let screen = PresentationFixtures.derive {
                $0.saved = PresentationFixtures.pairedSaved
                $0.session = end(full)
                $0.rediscoverOnRetry = true
            }
            XCTAssertEqual(screen.connectLabel, Strings.reconnect)
            XCTAssertTrue(screen.discoveryEnabled)
            XCTAssertTrue(screen.statusText.contains(screen.discoveryButtonLabel))
            XCTAssertFalse(screen.statusText.contains(" Reconnect"))
            XCTAssertFalse(screen.statusText.contains("tap Connect"))
            if message.hasPrefix("Studio") { XCTAssertTrue(screen.statusText.hasPrefix("Studio Connect")) }
            XCTAssertEqual(screen.diagnosticsText, full)
        }
    }

    func testDraftHidesOnlyTheUnavailablePlaybackRetryUntilCleared() throws {
        for status in [409, 410, 423] {
            let advice =
                status == 423
                ? "Stop a session or wait for the previous setup to finish."
                : "If the link has expired, reopen the desktop app and paste a new link."
            for moved in [false, true] {
                let message = ConnectionFailure.describe(
                    .pairing, HTTPFailure(status), action: moved ? Strings.connect : Strings.reconnect)
                var input = PresentationFixtures.idle {
                    $0.saved = PresentationFixtures.pairedSaved
                    $0.session = end(message + receipt)
                    $0.rediscoverOnRetry = moved
                    $0.entered = moved ? "" : "replacement"
                    $0.discovery = DiscoveryView(searching: moved)
                }
                let screen = ControlsDeriver.derive(input)
                let cause = try XCTUnwrap(message.components(separatedBy: ". ").first)
                XCTAssertEqual(screen.statusText, cause + ". " + advice)
                XCTAssertEqual(screen.diagnosticsText, message + receipt)
                input.entered = ""
                input.discovery = DiscoveryView()
                let retry = moved ? Strings.findWindows : Strings.reconnect
                let restored = ConnectionFailure.describe(.pairing, HTTPFailure(status), action: retry)
                XCTAssertEqual(ControlsDeriver.derive(input).statusText, restored)
            }
        }
        for message in [
            SessionLifecycle.Messages.startTimeout,
            "Studio Reconnect disappeared. Tap Reconnect after Windows finishes the session.",
        ] {
            var input = PresentationFixtures.idle {
                $0.saved = PresentationFixtures.pairedSaved
                $0.session = end(message + receipt)
                $0.entered = "replacement"
            }
            let screen = ControlsDeriver.derive(input)
            XCTAssertEqual(screen.connectLabel, Strings.connect)
            XCTAssertTrue(screen.connectEnabled)
            let cause = try XCTUnwrap(message.components(separatedBy: ". ").first)
            XCTAssertEqual(screen.statusText, cause + ".")
            XCTAssertEqual(screen.diagnosticsText, message + receipt)
            input.entered = ""
            XCTAssertEqual(ControlsDeriver.derive(input).statusText, message)
        }
        for message in [
            SessionLifecycle.Messages.outputReselect, "Output unavailable. Reconnect headphones.",
            "Output unavailable. Use Reconnect if your headphones offer it.",
            ConnectionFailure.describe(.pairing, HTTPFailure(410), action: Strings.connect),
            ConnectionFailure.describe(.pairing, HTTPFailure(423), action: Strings.connect),
        ] {
            let screen = PresentationFixtures.derive {
                $0.saved = PresentationFixtures.pairedSaved
                $0.session = end(message)
                $0.entered = "replacement"
            }
            XCTAssertEqual(screen.statusText, message)
        }
    }

    func testHiddenPlaybackRetryKeepsTheLocalizedDesktopAndReportSteps() {
        for (locale, desktop, report) in [
            ("en", "Check the desktop app.", "Copy the session report."),
            ("es", "Revisa la app de escritorio.", "Copia el informe de sesión."),
            ("de", "Prüfe die Desktop-App.", "Kopiere den Sitzungsbericht."),
            ("ja", "デスクトップアプリを確認してください。", "セッションレポートをコピーしてください。"),
        ] {
            L10n.withLocale(locale) {
                let failures: [(Error, String)] = [(HTTPFailure(500), desktop), (SignalingRoutesUnavailable(), report)]
                for (error, step) in failures {
                    let original = ConnectionFailure.describe(.offer, error)
                    var input = PresentationFixtures.idle {
                        $0.saved = PresentationFixtures.pairedSaved
                        $0.session = end(original + receipt)
                        $0.entered = "replacement"
                    }
                    let draft = ControlsDeriver.derive(input)
                    XCTAssertEqual(draft.connectLabel, Strings.connect)
                    XCTAssertTrue(draft.statusText.hasPrefix(String(original.prefix { $0 != "\n" })))
                    XCTAssertTrue(draft.statusText.hasSuffix(step), draft.statusText)
                    XCTAssertFalse(draft.statusText.contains(Strings.reconnect), draft.statusText)
                    XCTAssertEqual(draft.diagnosticsText, original + receipt)

                    input.entered = ""
                    XCTAssertEqual(ControlsDeriver.derive(input).statusText, original)
                    input.scanPreview = .expired
                    input.playbackFailedAfterScan = true
                    XCTAssertEqual(ControlsDeriver.derive(input).statusText, draft.statusText)

                    input.scanPreview = nil
                    input.playbackFailedAfterScan = false
                    input.rediscoverOnRetry = true
                    input.discovery = DiscoveryView(searching: true)
                    XCTAssertEqual(ControlsDeriver.derive(input).statusText, draft.statusText)
                    input.discovery = DiscoveryView()
                    let find = ConnectionFailure.describe(.offer, error, action: Strings.findWindows)
                    XCTAssertEqual(ControlsDeriver.derive(input).statusText, find)

                    let fresh = ConnectionFailure.describe(.offer, error, action: Strings.connect)
                    input.session = end(fresh)
                    input.rediscoverOnRetry = false
                    input.entered = "replacement"
                    XCTAssertEqual(ControlsDeriver.derive(input).statusText, fresh)
                }
            }
        }
    }

    private func playbackFailure(_ message: String, saved: Bool, afterPlaying: Bool = false) -> SessionView {
        var session = SessionLifecycle()
        XCTAssertTrue(session.begin("attempt", destination: ""))
        session.setDestination("attempt", PresentationFixtures.destination, savedPlayback: saved)
        if afterPlaying {
            XCTAssertTrue(session.update("attempt", phase: .playing))
            XCTAssertTrue(session.update("attempt", phase: .recovering))
        }
        XCTAssertTrue(session.finish("attempt", message: message + receipt, failed: true))
        return session.view
    }

    func testPastedPlaybackSetupFailureRequiresTheLinkBeforeConnect() {
        for locale in L10n.supportedLocales {
            L10n.withLocale(locale) {
                var messages = [
                    SessionLifecycle.Messages.startTimeout, SessionLifecycle.Messages.backgroundSetupExpired,
                ]
                for stage in [ConnectionStage.pairing, .submitting] {
                    messages += [409, 410, 423, 429, 500, 503].map {
                        ConnectionFailure.describe(stage, HTTPFailure($0))
                    }
                }
                for message in messages {
                    var input = PresentationFixtures.idle {
                        $0.saved = PresentationFixtures.pairedSaved
                        $0.session = playbackFailure(message, saved: true)
                    }
                    XCTAssertEqual(ControlsDeriver.derive(input).statusText, message)
                    // A new draft hides the saved retry but preserves the cause and any recovery step.
                    input.entered = "another link"
                    let draft = ControlsDeriver.derive(input)
                    XCTAssertFalse(draft.statusText.isEmpty)
                    XCTAssertEqual(draft.connectLabel, Strings.connect)
                    XCTAssertTrue(Strings.invalidInvitation.contains(draft.connectLabel))

                    input.entered = ""
                    input.session = playbackFailure(message, saved: false)
                    for saved in [PresentationFixtures.emptySaved, PresentationFixtures.pairedSaved] {
                        input.saved = saved
                        let card = ControlsDeriver.derive(input)
                        XCTAssertEqual(card.connectEnabled, saved.available)
                        XCTAssertEqual(card.connectLabel, saved.available ? Strings.reconnect : Strings.connect)
                        XCTAssertEqual(card.statusText, draft.statusText + "\n" + Strings.invalidInvitation)
                        XCTAssertFalse(card.statusText.contains(Strings.reconnect), card.statusText)
                        XCTAssertEqual(card.diagnosticsText, message + receipt)
                    }
                }
            }
        }
    }

    func testPastedPlaybackFailureAfterPlayingKeepsTheSavedRetry() {
        for locale in L10n.supportedLocales {
            L10n.withLocale(locale) {
                for error: Error in [HTTPFailure(423), HTTPFailure(500), SignalingRoutesUnavailable()] {
                    let message = ConnectionFailure.describe(.playback, error)
                    let card = PresentationFixtures.derive {
                        $0.saved = PresentationFixtures.pairedSaved
                        $0.session = playbackFailure(message, saved: false, afterPlaying: true)
                    }
                    XCTAssertEqual(card.connectLabel, Strings.reconnect)
                    XCTAssertEqual(card.statusText, message)
                    XCTAssertEqual(card.diagnosticsText, message + receipt)
                }
            }
        }
    }

    func testNewPlaybackFailureDoesNotRedirectConnectAwayFromTheScan() throws {
        let endpoint = try LANEndpoint(host: "192.168.1.50", port: 9844)
        let ready = ControlsInput.ScanPreview.ready(endpoint, expiresAt: 2_000_000_000)
        let message = ConnectionFailure.describe(.playback, HTTPFailure(423))
        for scan in [ready, .expired, .rejected] {
            for moved in [false, true] {
                var input = PresentationFixtures.idle {
                    $0.saved = PresentationFixtures.pairedSaved
                    $0.session = end(message + receipt)
                    $0.scanPreview = scan
                    $0.rediscoverOnRetry = moved
                }
                let summary = ControlsDeriver.derive(input).connectionSummary
                input.playbackFailedAfterScan = true
                let card = ControlsDeriver.derive(input)
                XCTAssertEqual(card.statusTitle, Strings.connectionNeedsAttention)
                XCTAssertTrue(card.statusText.hasSuffix("Stop a session or wait for the previous setup to finish."))
                XCTAssertEqual(card.connectionSummary, summary)
                XCTAssertEqual(card.connectLabel, Strings.connect)
                XCTAssertEqual(card.connectEnabled, scan == ready)
                XCTAssertEqual(card.diagnosticsText, message + receipt)
                input.session = end(SessionLifecycle.Messages.startTimeout)
                XCTAssertEqual(ControlsDeriver.derive(input).statusText, "iOS did not make playback ready.")
            }
        }
    }

    func testOutputRecoveryKeepsTheDeviceAdviceAndNamesOnlyAnAvailableRetry() {
        typealias Output = OutputRouteChange.Text
        for message in [
            Output.selectFailed, Output.speakerRestoreTimeout, Output.verifyTimeout, Output.bluetoothVerifyTimeout,
            Output.bluetoothRestoreTimeout(seconds: "7.5"),
        ] {
            let advice = message.replacingOccurrences(of: " and Connect again.", with: "")
            var playback = SessionLifecycle()
            XCTAssertTrue(playback.begin("fresh", destination: ""))
            playback.setDestination("fresh", PresentationFixtures.destination, savedPlayback: false)
            XCTAssertTrue(playback.finish("fresh", message: message + receipt, failed: true))
            var input = PresentationFixtures.idle {
                $0.session = playback.view
                $0.entered = "new invitation"
            }
            XCTAssertEqual(ControlsDeriver.derive(input).statusText, message)
            input.saved = PresentationFixtures.pairedSaved
            XCTAssertEqual(ControlsDeriver.derive(input).statusText, message)
            input.entered = ""
            XCTAssertEqual(ControlsDeriver.derive(input).statusText, advice + ".")
            // Media Play resumed the saved computer. Connect still belongs to the draft.
            XCTAssertTrue(playback.begin("play", destination: ""))
            XCTAssertNil(playback.view.savedPlayback)
            playback.setDestination("play", PresentationFixtures.destination, savedPlayback: true)
            playback.setDestination("fresh", "stale", savedPlayback: false)
            XCTAssertTrue(playback.finish("play", message: message + receipt, failed: true))
            XCTAssertEqual(playback.view.savedPlayback, true)
            input.session = playback.view
            input.entered = "replacement"
            let draft = ControlsDeriver.derive(input)
            XCTAssertEqual(draft.statusText, advice + ".")
            XCTAssertEqual(draft.diagnosticsText, message + receipt)
            input.entered = ""
            XCTAssertEqual(ControlsDeriver.derive(input).statusText, advice + ", then tap Reconnect.")
            input.rediscoverOnRetry = true
            let moved = ControlsDeriver.derive(input)
            XCTAssertEqual(moved.statusText, advice + ", then tap \(Strings.findWindows).")
            XCTAssertEqual(moved.diagnosticsText, message + receipt)
            input.discovery = DiscoveryView(searching: true)
            XCTAssertEqual(ControlsDeriver.derive(input).statusText, advice + ".")
            input.discovery = DiscoveryView()
            input.entered = "replacement"
            XCTAssertEqual(ControlsDeriver.derive(input).statusText, advice + ".")
            input.rediscoverOnRetry = false
            input.showingMicrophone = true
            input.mic = MicrophoneView(session: end(message), muted: false, mode: .duplex)
            XCTAssertEqual(ControlsDeriver.derive(input).statusText, message)
        }
        let unrelated = "Headphones unavailable. Choose an input and Connect again."
        var playback = SessionLifecycle()
        XCTAssertTrue(playback.begin("play", destination: ""))
        playback.setDestination("play", PresentationFixtures.destination, savedPlayback: true)
        XCTAssertTrue(playback.finish("play", message: unrelated, failed: true))
        let screen = PresentationFixtures.derive {
            $0.saved = PresentationFixtures.pairedSaved
            $0.session = playback.view
        }
        XCTAssertEqual(screen.statusText, unrelated)
    }

    func testNormalStopsAndOtherMessagesStayCompact() {
        let stopped = PresentationFixtures.derive { $0.session = end("Stopped." + receipt, failed: false) }
        XCTAssertEqual(stopped.statusText, "Stopped.")
        XCTAssertEqual(stopped.statusTone, .ready)
        XCTAssertEqual(stopped.statusTitle, SessionPhase.ended.label)

        let other = PresentationFixtures.derive { $0.session = end("Connection ended.\nReport only") }
        XCTAssertEqual(other.statusText, "Connection ended.")
        let snapshot = PresentationFixtures.derive { $0.session = end("Audio snapshot:\nReport only") }
        XCTAssertEqual(snapshot.statusText, Strings.statusStopped)

        let message = ConnectionFailure.describe(.offer, HTTPFailure(403))
        let normal = PresentationFixtures.derive { $0.session = end(message, failed: false) }
        XCTAssertEqual(normal.statusText, ControlsDeriver.firstLine(message))
    }
}
