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

    func testIdentityUpgradeKeepsTheFreshInvitationAction() {
        let upgrade = ConnectionFailure.describe(.pairing, SignalingTLSFailure(.windows, .keyUpdate))
        let screen = PresentationFixtures.derive {
            $0.saved = PresentationFixtures.pairedSaved
            $0.session = end(upgrade)
        }
        XCTAssertEqual(screen.statusText, upgrade)
        XCTAssertTrue(upgrade.hasSuffix("tap Connect."))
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
