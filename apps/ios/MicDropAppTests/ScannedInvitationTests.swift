// SPDX-License-Identifier: MPL-2.0
#if DEBUG
    import Foundation
    import MicDropCore
    import XCTest

    @testable import MicDrop

    final class ScannedInvitationFlowTests: XCTestCase {
        private func invitation(expires: Int64 = 4_102_444_800) throws -> String {
            let fields: [String: Any] = [
                "host": "192.168.1.50", "port": 9844, "host_key": String(repeating: "a", count: 64),
                "secret": String(repeating: "b", count: 43), "expires_at": expires,
            ]
            let payload = try JSONSerialization.data(withJSONObject: fields).base64EncodedString()
                .replacingOccurrences(of: "+", with: "-")
                .replacingOccurrences(of: "/", with: "_")
                .replacingOccurrences(of: "=", with: "")
            return PairingInvitation.prefix + payload
        }

        @MainActor
        private func model(_ scene: ScreenshotScene = .connection) -> MainViewModel {
            let fixture = ScreenshotEnvironment(
                launch: ScreenshotLaunch(scene: scene, readyFileName: nil),
                revision: "abcdef123456", versionName: "0.1.0")
            fixture.activateIfNeeded()
            return fixture.mainViewModel
        }

        @MainActor
        private func scan(_ code: String, into model: MainViewModel) {
            model.scanTapped()
            XCTAssertTrue(model.scannerPresented)
            model.scannerFinished(.decoded(code))
            model.scannerDismissed()
        }

        @MainActor
        func testReadyScanStaysOutOfManualEntryAndDoesNotConnect() throws {
            let screen = model()
            screen.invitationChanged("older manual entry")
            scan(try invitation(), into: screen)
            XCTAssertTrue(screen.invitationText.isEmpty)
            XCTAssertNotNil(screen.scanPreview?.endpoint)
            XCTAssertTrue(screen.render.connectEnabled)
            XCTAssertFalse(screen.isConnectPending)
            XCTAssertFalse(screen.render.stopEnabled)
            XCTAssertEqual(screen.render.statusTitle, Strings.scanReadyTitle)
            XCTAssertTrue(screen.scanStatus.contains("192.168.1.50:9844"))
            XCTAssertFalse(screen.scanStatus.contains(PairingInvitation.prefix))
            XCTAssertFalse(screen.render.diagnosticsText.contains(PairingInvitation.prefix))
            screen.clearScannedInvitation()
            XCTAssertNil(screen.scanPreview?.endpoint)
            XCTAssertTrue(screen.scanStatus.isEmpty)
            XCTAssertFalse(screen.render.connectEnabled)
        }

        @MainActor
        func testEditingAndRejectedRescansNeverFallBackToThePreviousCode() throws {
            let screen = model()
            let code = try invitation()
            scan(code, into: screen)
            screen.invitationChanged("different manual entry")
            XCTAssertTrue(screen.scanStatus.isEmpty)
            XCTAssertNil(screen.scanPreview?.endpoint)
            screen.invitationChanged("")
            XCTAssertFalse(screen.render.connectEnabled)
            for rejected in ["invalid", try invitation(expires: 1)] {
                scan(code, into: screen)
                scan(rejected, into: screen)
                XCTAssertNil(screen.scanPreview?.endpoint)
                XCTAssertFalse(screen.render.connectEnabled)
                XCTAssertFalse(screen.scanStatus.contains("192.168.1.50"))
            }
        }

        @MainActor
        func testExpiryUpdatesBothViewsAndCannotClearAReplacementOrRollback() throws {
            let screen = model()
            let expiry: Int64 = 4_102_444_800
            scan(try invitation(expires: expiry), into: screen)
            screen.refreshScannedCode(now: TimeInterval(expiry) - 0.01)
            XCTAssertTrue(screen.render.connectEnabled)
            screen.refreshScannedCode(now: TimeInterval(expiry))
            XCTAssertEqual(screen.scanPreview, .expired)
            XCTAssertEqual(screen.scanStatus, Strings.scanExpired)
            XCTAssertEqual(screen.render.statusTitle, Strings.scanExpiredTitle)
            XCTAssertEqual(screen.render.statusText, Strings.scanExpired)
            XCTAssertEqual(screen.render.connectionSummary, Strings.scanExpiredTitle)
            XCTAssertFalse(screen.render.connectEnabled)
            screen.connectTapped()
            XCTAssertFalse(screen.isConnectPending)
            screen.scenePhaseChanged(.inactive)
            screen.scenePhaseChanged(.active)
            XCTAssertEqual(screen.scanPreview, .expired)
            XCTAssertFalse(screen.render.connectEnabled)

            scan(try invitation(expires: expiry + 20), into: screen)
            screen.refreshScannedCode(now: TimeInterval(expiry))
            XCTAssertNotNil(screen.scanPreview?.endpoint)
            XCTAssertTrue(screen.render.connectEnabled)
            screen.clearScannedInvitation()
            screen.refreshScannedCode(now: TimeInterval(expiry + 21))
            XCTAssertNil(screen.scanPreview)
            XCTAssertTrue(screen.scanStatus.isEmpty)
        }

        @MainActor
        func testExpiryCannotSilentlySelectASavedComputer() throws {
            let screen = model(.microphone)
            XCTAssertEqual(screen.render.connectLabel, Strings.reconnect)
            let previous = screen.render.connectionSummary
            scan(try invitation(), into: screen)
            screen.refreshScannedCode(now: 4_102_444_800)
            XCTAssertEqual(screen.render.connectLabel, Strings.connect)
            XCTAssertFalse(screen.render.connectEnabled)
            XCTAssertTrue(screen.render.emphasizeScanAction)
            XCTAssertEqual(screen.render.connectionSummary, Strings.scanExpiredTitle)
            screen.clearScannedInvitation()
            XCTAssertEqual(screen.render.connectLabel, Strings.reconnect)
            XCTAssertTrue(screen.render.connectEnabled)
            XCTAssertEqual(screen.render.connectionSummary, previous)
        }

        @MainActor
        func testLeavingTheAppDiscardsReadyAndUndeliveredCodes() throws {
            let screen = model()
            let code = try invitation()
            scan(code, into: screen)
            screen.scenePhaseChanged(.inactive)
            screen.scenePhaseChanged(.active)
            XCTAssertNotNil(screen.scanPreview?.endpoint)
            screen.scenePhaseChanged(.background)
            screen.scenePhaseChanged(.active)
            XCTAssertFalse(screen.render.connectEnabled)
            XCTAssertTrue(screen.scanStatus.isEmpty)

            screen.scanTapped()
            screen.scannerFinished(.decoded(code))
            screen.scenePhaseChanged(.background)
            screen.scannerDismissed()
            screen.scenePhaseChanged(.active)
            XCTAssertNil(screen.scanPreview?.endpoint)
            XCTAssertFalse(screen.render.connectEnabled)
        }
    }
#endif
