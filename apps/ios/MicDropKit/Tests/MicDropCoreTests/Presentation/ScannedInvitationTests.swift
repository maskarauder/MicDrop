// SPDX-License-Identifier: MPL-2.0
import MicDropCore
import XCTest

final class ScannedInvitationTests: XCTestCase {
    func testScanOffersConnectAndShowsTheRightTargetEvenAfterAnEarlierSession() throws {
        let endpoint = try LANEndpoint(host: "192.168.1.50", port: 9844)
        for saved in [PresentationFixtures.emptySaved, PresentationFixtures.pairedSaved] {
            for phase: SessionPhase in [.idle, .ended] {
                let r = PresentationFixtures.derive {
                    $0.saved = saved
                    $0.scannedEndpoint = endpoint
                    $0.settingsLinkSuggested = true
                    $0.session = SessionView(phase: phase, message: "Earlier attempt", failureId: "old")
                    $0.prefs.microphoneEnabled = true
                    $0.microphoneAvailable = false
                }
                XCTAssertTrue(r.connectEnabled)
                XCTAssertEqual(r.connectLabel, Strings.connect)
                XCTAssertFalse(r.emphasizeScanAction)
                XCTAssertEqual(r.statusTitle, "Ready to pair")
                XCTAssertEqual(r.statusTone, .ready)
                XCTAssertEqual(r.statusText, "Scanned computer at 192.168.1.50:9844. Tap Connect.")
                XCTAssertEqual(r.connectionSummary, r.statusText)
                XCTAssertFalse(r.openSettingsVisible)
                XCTAssertEqual(r.savedMessage, saved.message)
                XCTAssertFalse(r.diagnosticsText.contains("192.168.1.50"))
            }
        }
    }

    func testScanDoesNotMaskAPermissionPromptOrFreshError() throws {
        let endpoint = try LANEndpoint(host: "192.168.1.50", port: 9844)
        var input = PresentationFixtures.idle { $0.scannedEndpoint = endpoint }
        input.pendingInputChoice = true
        let prompt = ControlsDeriver.derive(input)
        XCTAssertFalse(prompt.connectEnabled)
        XCTAssertEqual(prompt.statusText, Strings.statusInputPermissionText)
        input.pendingInputChoice = false
        input.idleMessage = Strings.outputReselect
        XCTAssertEqual(ControlsDeriver.derive(input).statusText, Strings.outputReselect)
        input.idleMessage = nil
        input.scannedEndpoint = nil
        let cleared = ControlsDeriver.derive(input)
        XCTAssertTrue(cleared.emphasizeScanAction)
        XCTAssertFalse(cleared.connectEnabled)
        XCTAssertEqual(cleared.statusText, Strings.statusNotPaired)
    }
}
