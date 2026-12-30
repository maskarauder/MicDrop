import Foundation
import MicDropCore
import XCTest

/// the Debugging section became Advanced (connection and host controls) and Diagnostics (reports and local tools), the
/// test tone was removed, and Play click shows only while the local output probe runs (`MainActivity.kt:499-519`,
/// `:1367-1368`, `:1388-1390`).
final class AdvancedDiagnosticsControlsTests: XCTestCase {
    func testTheSectionTextsAreAndroidsWithTheIPhoneAdaptation() {
        XCTAssertEqual(Strings.advanced, "Advanced")
        XCTAssertEqual(Strings.diagnostics, "Diagnostics")
        XCTAssertEqual(Strings.advancedHelp, "Connection order and timeouts apply the next time you connect.")
        XCTAssertEqual(
            Strings.diagnosticsHelp,
            "Copy a report for troubleshooting, or test audio playback on this iPhone "
                + "without connecting to a computer.")
        XCTAssertEqual(Strings.connectionSettings, "Connection settings")
        XCTAssertEqual(
            Strings.advancedSummary(recoverySeconds: "30"),
            "Recovery window: 30 s \u{00B7} Connection and computer controls")
        XCTAssertEqual(
            Strings.diagnosticsSummary(versionName: "0.1.0-dev"), "MicDrop 0.1.0-dev \u{00B7} Reports and notices")
        XCTAssertEqual(Strings.statusProbeRunning, "Tap Play click in Diagnostics. Stop ends the test.")
        XCTAssertEqual(Strings.stop, "Stop")
    }

    /// Platform-neutral pairing guidance across Windows, macOS, and Linux desktop apps.
    func testThePairingGuidanceNamesTheDesktopApp() {
        XCTAssertEqual(
            Strings.connectionHelp,
            "On your computer, open Phones \u{2192} Pair a phone. Scan here and tap Connect. "
                + "Approve only if the request IDs match.")
        XCTAssertEqual(Strings.desktopAppLink, "Need the free desktop app? maskarauder.com/micdrop")
        XCTAssertEqual(Strings.invitationRequired, "Scan a pairing QR code or paste a link first.")
        XCTAssertEqual(
            Strings.discoveryPairFirst,
            "Finding a computer on Wi-Fi does not pair it automatically. In the desktop app, open Phones \u{2192} "
                + "Pair a phone. Scan its QR code or paste the link, then tap Connect. "
                + "Approve only if the request IDs match.")
        XCTAssertEqual(
            Strings.scanPrompt, "Scan the code from Phones → Pair a phone on your computer. Tap Cancel to paste a link."
        )
        XCTAssertEqual(
            Strings.scanExpired,
            "That pairing QR expired. Open Phones \u{2192} Pair a phone in the desktop app for a new code.")
        XCTAssertEqual(
            Strings.pairingInvitationExpired,
            "That pairing invitation expired. In the desktop app, open Phones \u{2192} Pair a phone for a new one.")
        XCTAssertEqual(
            PairingClient.pendingText("0123456789ab"),
            "Waiting for approval on your computer.\nRequest ID: 0123456789ab\n"
                + "In the desktop app, open Phones, check that this request ID matches, then select Approve.")
        XCTAssertEqual(
            PairingFailureText.cancelled,
            "Pairing cancelled. To undo an approval, open Phones \u{2192} Remove phone on the computer that showed the pairing request."
        )
        XCTAssertEqual(
            PairingFailureText.windowEnded,
            "Pairing ended, was rejected, or another phone is pending. In the desktop app, open Phones \u{2192} Pair a phone for a new invitation."
        )
        XCTAssertEqual(
            PairingFailureText.notSavedSuffix,
            "Pairing was not saved. Your computer may already have approved this phone; retry the same invitation while it is valid, or select Pair a phone in the desktop app for a new one."
        )
        XCTAssertEqual(PairingFailureText.expiredInvitation, Strings.pairingInvitationExpired)
        for text in [
            Strings.connectionHelp, Strings.discoveryPairFirst, Strings.scanPrompt, Strings.scanExpired,
            Strings.pairingInvitationExpired, PairingClient.pendingText("0123456789ab"),
            PairingFailureText.cancelled, PairingFailureText.windowEnded, PairingFailureText.notSavedSuffix,
            PairingFailureText.expiredInvitation, ConnectionFailure.httpDetail(status: 403, action: "Reconnect"),
        ] {
            XCTAssertFalse(text.contains("console"), text)
            XCTAssertFalse(text.contains("Enter pair"), text)
            XCTAssertFalse(text.contains("enter: approve"), text)
            XCTAssertFalse(text.contains("use devices"), text)
        }
    }

    func testTheAdvancedSummaryShowsTheSavedRecoveryWindowInSeconds() {
        let cases: [(Int, String)] = [
            (30_000, "30"), (5_500, "5.5"), (300_000, "300"), (5_000, "5"), (12_345, "12.345"), (30_250, "30.25"),
        ]
        for (milliseconds, seconds) in cases {
            let render = PresentationFixtures.derive { $0.recoveryWindowMs = milliseconds }
            XCTAssertEqual(
                render.advancedSummary, "Recovery window: \(seconds) s \u{00B7} Connection and computer controls",
                "\(milliseconds) ms")
            XCTAssertEqual(
                render.advancedSummary,
                Strings.advancedSummary(recoverySeconds: ConnectionPreferences.seconds(milliseconds)))
        }
    }

    func testTheDiagnosticsSummaryShowsTheVersionNameAndTheBuildLabelTheRevision() {
        let render = PresentationFixtures.derive { input in
            input.versionName = "1.2.3"
            input.revision = "0123456789ab"
        }
        XCTAssertEqual(render.diagnosticsSummary, "MicDrop 1.2.3 \u{00B7} Reports and notices")
        XCTAssertEqual(render.buildLabel, "Build 0123456789ab")
    }

    func testDefaultsAreTheFallbackBuildAndTheDefaultRecoveryWindow() {
        let input = ControlsInput()
        XCTAssertEqual(input.versionName, BuildInfo.fallbackVersionName)
        XCTAssertEqual(input.recoveryWindowMs, 30_000)
        XCTAssertEqual(input.recoveryWindowMs, ConnectionPreferences()[.recovery])
        let render = ControlsDeriver.derive(input)
        XCTAssertEqual(render.advancedSummary, "Recovery window: 30 s \u{00B7} Connection and computer controls")
        XCTAssertEqual(render.diagnosticsSummary, "MicDrop 0.1.0-dev \u{00B7} Reports and notices")
        XCTAssertEqual(render.buildLabel, "Build local")
    }

    /// `ControlsInput` is `Equatable` so a caller can skip an unchanged derive; a new recovery window or version
    /// must still re-derive the summaries.
    func testTheSummaryInputsTakePartInEquality() {
        XCTAssertNotEqual(ControlsInput(recoveryWindowMs: 30_000), ControlsInput(recoveryWindowMs: 45_000))
        XCTAssertNotEqual(ControlsInput(versionName: "0.1.0"), ControlsInput(versionName: "0.2.0"))
        XCTAssertEqual(ControlsInput(recoveryWindowMs: 45_000), ControlsInput(recoveryWindowMs: 45_000))
    }

    /// The old Debugging summary said whether a report existed; the new summaries do not, and the report still
    /// enables Copy last stream report.
    func testTheSummariesDoNotDependOnAReport() {
        let without = PresentationFixtures.derive()
        let with = PresentationFixtures.derive { $0.latestDiagnostics = "report" }
        XCTAssertEqual(without.advancedSummary, with.advancedSummary)
        XCTAssertEqual(without.diagnosticsSummary, with.diagnosticsSummary)
        XCTAssertFalse(without.copyEnabled)
        XCTAssertTrue(with.copyEnabled)
    }

    func testPlayClickIsShownAndEnabledOnlyWhileTheLocalOutputProbeRuns() {
        let idle = PresentationFixtures.derive()
        XCTAssertTrue(idle.idle)
        XCTAssertFalse(idle.clickVisible)
        XCTAssertFalse(idle.clickEnabled)
        XCTAssertTrue(idle.localTestEnabled)
        XCTAssertNotEqual(idle.statusText, Strings.statusProbeRunning)

        let probe = PresentationFixtures.derive { $0.localProbeRunning = true }
        XCTAssertFalse(probe.idle)
        XCTAssertTrue(probe.clickVisible)
        XCTAssertTrue(probe.clickEnabled)
        XCTAssertFalse(probe.localTestEnabled)
        XCTAssertFalse(probe.fastRecoveryEnabled)
        XCTAssertFalse(probe.connectEnabled)
        XCTAssertTrue(probe.stopEnabled)
        XCTAssertEqual(probe.statusTitle, Strings.statusLocalTest)
        XCTAssertEqual(probe.statusTone, .ready)
        XCTAssertEqual(probe.statusText, Strings.statusProbeRunning)

        let playing = PresentationFixtures.derive { input in
            input.saved = PresentationFixtures.pairedSaved
            input.session = PresentationFixtures.session(.playing)
        }
        let duplex = PresentationFixtures.derive { input in
            input.saved = PresentationFixtures.pairedSaved
            input.mic = PresentationFixtures.mic(.playing, mode: .duplex)
        }
        let connecting = PresentationFixtures.derive { $0.pendingConnect = true }
        let pairing = PresentationFixtures.derive { $0.saved = PresentationFixtures.pairingSaved }
        let others = [("playing", playing), ("duplex", duplex), ("pending Connect", connecting), ("pairing", pairing)]
        for (name, render) in others {
            XCTAssertFalse(render.clickVisible, name)
            XCTAssertFalse(render.clickEnabled, name)
            XCTAssertNotEqual(render.statusText, Strings.statusProbeRunning, name)
        }
    }

    func testFirstPairingDoesNotRepeatTheStatusCardOrHideOtherNotices() {
        let first = PresentationFixtures.derive()
        XCTAssertEqual(first.statusText, Strings.statusNotPaired)
        XCTAssertTrue(first.savedMessage.isEmpty)
        XCTAssertEqual(first.connectionSummary, Strings.statusNotPaired)

        let withIdentity = PresentationFixtures.derive {
            $0.saved = ControlsInput.SavedState(message: "", present: true, working: false)
        }
        XCTAssertTrue(withIdentity.forgetEnabled)
        XCTAssertEqual(withIdentity.connectionSummary, Strings.statusNotPaired)

        let pending = PresentationFixtures.derive { $0.saved = PresentationFixtures.pairingSaved }
        XCTAssertEqual(pending.savedMessage, PresentationFixtures.waitingMessage)
        XCTAssertEqual(pending.connectionSummary, "Waiting for approval on your computer.")

        let unreadable = PresentationFixtures.derive {
            $0.saved = ControlsInput.SavedState(
                message: "Could not read the saved connection.", present: true, working: false)
        }
        XCTAssertEqual(unreadable.savedMessage, "Could not read the saved connection.")
        XCTAssertEqual(unreadable.connectionSummary, unreadable.savedMessage)
    }

    func testConnectRequiresInvitationOrSavedConnectionWhenIdle() {
        let emptyIdle = PresentationFixtures.derive()
        XCTAssertTrue(emptyIdle.idle)
        XCTAssertFalse(emptyIdle.connectEnabled)
        XCTAssertTrue(emptyIdle.emphasizeScanAction)
        XCTAssertEqual(emptyIdle.connectLabel, Strings.connect)
        XCTAssertEqual(emptyIdle.statusText, Strings.statusNotPaired)

        let withInvitation = PresentationFixtures.derive { $0.entered = "micdrop://pair/v1/example" }
        XCTAssertTrue(withInvitation.connectEnabled)
        XCTAssertFalse(withInvitation.emphasizeScanAction)
        XCTAssertEqual(withInvitation.connectLabel, Strings.connect)

        let withSaved = PresentationFixtures.derive { $0.saved = PresentationFixtures.pairedSaved }
        XCTAssertTrue(withSaved.connectEnabled)
        XCTAssertFalse(withSaved.emphasizeScanAction)
        XCTAssertTrue(withSaved.savedPaired)
        XCTAssertEqual(withSaved.connectLabel, Strings.reconnect)
        XCTAssertEqual(withSaved.statusText, "Paired computer: 192.168.1.20:9844")

        let resumable = PresentationFixtures.derive { input in
            input.mic = PresentationFixtures.mic(.paused, mode: .duplex)
        }
        XCTAssertTrue(resumable.connectEnabled)
        XCTAssertEqual(resumable.connectLabel, Strings.resumeDuplex)
    }

    func testLocalOutputFailuresKeepTheTestTitleAndOfferRetryWithoutStop() {
        for message in [Strings.localOutputFailed, Strings.localOutputBusy] {
            let card = PresentationFixtures.derive { $0.idleMessage = message }
            XCTAssertEqual(card.statusTitle, Strings.statusLocalTest)
            XCTAssertEqual(card.statusTone, .attention)
            XCTAssertEqual(card.statusText, message)
            XCTAssertTrue(card.localTestEnabled)
            XCTAssertFalse(card.stopEnabled)
            XCTAssertFalse(card.clickVisible)
        }
        let connection = PresentationFixtures.derive { $0.idleMessage = Strings.focusDenied }
        XCTAssertEqual(connection.statusTitle, Strings.connectionNeedsAttention)
    }

    func testStatusToneDifferentiatesReadyConnectedAndAttention() {
        let ready = PresentationFixtures.derive()
        XCTAssertEqual(ready.statusTitle, Strings.statusReady)
        XCTAssertEqual(ready.statusTone, .ready)

        let connected = PresentationFixtures.derive { input in
            input.saved = PresentationFixtures.pairedSaved
            input.session = PresentationFixtures.session(.playing)
        }
        XCTAssertEqual(connected.statusTitle, Strings.statusConnected)
        XCTAssertEqual(connected.statusTone, .connected)

        let duplexConnected = PresentationFixtures.derive { input in
            input.saved = PresentationFixtures.pairedSaved
            input.mic = PresentationFixtures.mic(.playing, mode: .duplex)
        }
        XCTAssertEqual(duplexConnected.statusTitle, Strings.statusConnected)
        XCTAssertEqual(duplexConnected.statusTone, .connected)

        let paused = PresentationFixtures.derive { input in
            input.saved = PresentationFixtures.pairedSaved
            input.session = PresentationFixtures.session(.paused)
        }
        XCTAssertEqual(paused.statusTone, .ready)

        let connectionAttention = PresentationFixtures.derive { $0.idleMessage = "Connection timed out." }
        XCTAssertEqual(connectionAttention.statusTitle, Strings.connectionNeedsAttention)
        XCTAssertEqual(connectionAttention.statusTone, .attention)

        let deviceAttention = PresentationFixtures.derive { input in
            input.saved = PresentationFixtures.pairedSaved
            input.session = PresentationFixtures.session(.playing)
            input.idleMessage = Strings.outputReselect
        }
        XCTAssertEqual(deviceAttention.statusTitle, Strings.statusDeviceAttention)
        XCTAssertEqual(deviceAttention.statusTone, .attention)
    }
}
