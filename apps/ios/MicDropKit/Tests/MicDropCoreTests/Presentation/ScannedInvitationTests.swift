// SPDX-License-Identifier: MPL-2.0
import Foundation
import MicDropCore
import XCTest

final class ScannedInvitationTests: XCTestCase {
    func testDesktopAppShareIsOnlyOfferedBeforeStartingSetup() throws {
        let endpoint = try LANEndpoint(host: "192.168.1.50", port: 9844)
        XCTAssertEqual(Strings.desktopAppURLString, "https://maskarauder.com/micdrop/")
        XCTAssertTrue(PresentationFixtures.derive().showDesktopAppShare)
        XCTAssertTrue(PresentationFixtures.derive().desktopAppLinkEnabled)
        let paired = PresentationFixtures.derive { $0.saved = PresentationFixtures.pairedSaved }
        XCTAssertTrue(paired.desktopAppLinkEnabled)
        XCTAssertFalse(paired.showDesktopAppShare)
        // A failed first pairing can leave the phone identity but no usable connection.
        XCTAssertTrue(PresentationFixtures.derive { $0.saved.present = true }.showDesktopAppShare)
        let busy: [(inout ControlsInput) -> Void] = [
            { $0.entered = "micdrop://pair/v1/example" },
            { $0.scanPreview = .ready(endpoint, expiresAt: 2_000_000_000) },
            { $0.scanPreview = .expired },
            { $0.saved = PresentationFixtures.pairingSaved },
            { $0.pendingConnect = true },
            { $0.pendingMicrophone = true },
            { $0.localProbeRunning = true },
            { $0.discovery.searching = true },
            {
                $0.discovery.hosts = [
                    DiscoveredHost(host: "192.168.1.50", port: 9844, keyHint: PresentationFixtures.pin)
                ]
            },
        ]
        for (index, configure) in busy.enumerated() {
            let render = PresentationFixtures.derive(configure)
            XCTAssertFalse(render.showDesktopAppShare, "case \(index)")
            XCTAssertFalse(render.desktopAppLinkEnabled, "case \(index)")
            let replacing = PresentationFixtures.derive {
                $0.saved = PresentationFixtures.pairedSaved
                configure(&$0)
            }
            XCTAssertFalse(replacing.desktopAppLinkEnabled, "paired case \(index)")
        }
    }

    func testScanOffersConnectAndShowsTheRightTargetEvenAfterAnEarlierSession() throws {
        let endpoint = try LANEndpoint(host: "192.168.1.50", port: 9844)
        for saved in [PresentationFixtures.emptySaved, PresentationFixtures.pairedSaved] {
            for phase: SessionPhase in [.idle, .ended] {
                let r = PresentationFixtures.derive {
                    $0.saved = saved
                    $0.scanPreview = .ready(endpoint, expiresAt: 2_000_000_000)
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
        var input = PresentationFixtures.idle { $0.scanPreview = .ready(endpoint, expiresAt: 2_000_000_000) }
        input.pendingInputChoice = true
        let prompt = ControlsDeriver.derive(input)
        XCTAssertFalse(prompt.connectEnabled)
        XCTAssertEqual(prompt.statusText, Strings.statusInputPermissionText)
        input.pendingInputChoice = false
        input.idleMessage = Strings.outputReselect
        XCTAssertEqual(ControlsDeriver.derive(input).statusText, Strings.outputReselect)
        input.idleMessage = nil
        input.scanPreview = nil
        let cleared = ControlsDeriver.derive(input)
        XCTAssertTrue(cleared.emphasizeScanAction)
        XCTAssertFalse(cleared.connectEnabled)
        XCTAssertEqual(cleared.statusText, Strings.statusNotPaired)
    }

    func testStagedCodeMustStopOfferingConnectAtItsDeadline() throws {
        let endpoint = try LANEndpoint(host: "192.168.1.50", port: 9844)
        let code = try PairingInvitation(
            endpoint: endpoint, hostKey: String(repeating: "a", count: 64),
            secret: String(repeating: "b", count: 43), expiresAt: 2_000_000_000, remote: nil)
        let deadline = TimeInterval(code.expiresAt)
        for saved in [PresentationFixtures.emptySaved, PresentationFixtures.pairedSaved] {
            var input = PresentationFixtures.idle {
                $0.saved = saved
                $0.scanPreview = .ready(code.endpoint, expiresAt: code.expiresAt)
            }
            XCTAssertFalse(code.isExpired(now: code.expiresAt - 1))
            XCTAssertEqual(input.scanPreview?.refresh(now: deadline - 0.25), 0.25)
            XCTAssertTrue(ControlsDeriver.derive(input).connectEnabled)
            XCTAssertTrue(code.isExpired(now: code.expiresAt))
            XCTAssertNil(input.scanPreview?.refresh(now: deadline))
            XCTAssertEqual(input.scanPreview, .expired)
            XCTAssertNil(input.scanPreview?.endpoint)
            let expired = ControlsDeriver.derive(input)
            XCTAssertFalse(expired.connectEnabled)
            XCTAssertEqual(expired.connectLabel, Strings.connect)
            XCTAssertTrue(expired.emphasizeScanAction)
            XCTAssertTrue(expired.scanEnabled)
            XCTAssertEqual(expired.statusTitle, Strings.scanExpiredTitle)
            XCTAssertEqual(expired.statusTone, .attention)
            XCTAssertEqual(expired.statusText, Strings.scanExpired)
            XCTAssertEqual(expired.connectionSummary, Strings.scanExpiredTitle)
            XCTAssertEqual(expired.savedMessage, saved.message)
            XCTAssertNil(input.scanPreview?.refresh(now: deadline - 1))
            input.idleMessage = Strings.outputReselect
            XCTAssertEqual(ControlsDeriver.derive(input).statusText, Strings.outputReselect)
            input.scanPreview = nil
            let cleared = ControlsDeriver.derive(input)
            XCTAssertEqual(cleared.connectEnabled, saved.available)
            XCTAssertEqual(cleared.connectLabel, saved.available ? Strings.reconnect : Strings.connect)
        }
    }

    func testRejectedScanRequiresANewChoiceWithOrWithoutASavedComputer() {
        for saved in [PresentationFixtures.emptySaved, PresentationFixtures.pairedSaved] {
            var input = PresentationFixtures.idle {
                $0.saved = saved
                $0.prefs.microphoneEnabled = true
                $0.scanPreview = .rejected
                $0.settingsLinkSuggested = true
            }
            XCTAssertNil(input.scanPreview?.endpoint)
            XCTAssertNil(input.scanPreview?.refresh(now: 1))
            XCTAssertEqual(input.scanPreview, .rejected)
            let rejected = ControlsDeriver.derive(input)
            XCTAssertFalse(rejected.connectEnabled)
            XCTAssertEqual(rejected.connectLabel, Strings.connect)
            XCTAssertTrue(rejected.scanEnabled)
            XCTAssertTrue(rejected.emphasizeScanAction)
            XCTAssertTrue(rejected.invitationEnabled)
            XCTAssertEqual(rejected.statusTitle, "Not a pairing code")
            XCTAssertEqual(rejected.connectionSummary, rejected.statusTitle)
            XCTAssertEqual(rejected.statusTone, .attention)
            XCTAssertTrue(rejected.statusText.contains("Phones → Pair a phone"))
            XCTAssertTrue(rejected.statusText.contains(Strings.clearScannedCode))
            XCTAssertEqual(rejected.savedMessage, saved.message)
            XCTAssertFalse(rejected.openSettingsVisible)
            input.idleMessage = Strings.outputReselect
            XCTAssertEqual(ControlsDeriver.derive(input).statusText, Strings.outputReselect)
            input.scanPreview = nil
            XCTAssertEqual(ControlsDeriver.derive(input).connectEnabled, saved.available)
        }
    }

    func testLongExpiryIsBoundedAndOldWakeRechecksCurrentDeadline() throws {
        let endpoint = try LANEndpoint(host: "192.168.1.50", port: 9844)
        var preview = ControlsInput.ScanPreview.ready(endpoint, expiresAt: UnixTime.maxExpiry)
        XCTAssertEqual(preview.refresh(now: 1), 60)
        XCTAssertEqual(preview.endpoint, endpoint)
        XCTAssertNil(preview.refresh(now: TimeInterval(UnixTime.maxExpiry) + 1))
        XCTAssertEqual(preview, .expired)
    }
}
