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
        private func model() -> MainViewModel {
            let fixture = ScreenshotEnvironment(
                launch: ScreenshotLaunch(scene: .connection, readyFileName: nil),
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
            XCTAssertTrue(screen.hasScannedInvitation)
            XCTAssertTrue(screen.render.connectEnabled)
            XCTAssertFalse(screen.isConnectPending)
            XCTAssertFalse(screen.render.stopEnabled)
            XCTAssertEqual(screen.render.statusTitle, Strings.scanReadyTitle)
            XCTAssertTrue(screen.scanStatus.contains("192.168.1.50:9844"))
            XCTAssertFalse(screen.scanStatus.contains(PairingInvitation.prefix))
            XCTAssertFalse(screen.render.diagnosticsText.contains(PairingInvitation.prefix))
            screen.clearScannedInvitation()
            XCTAssertFalse(screen.hasScannedInvitation)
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
            XCTAssertFalse(screen.hasScannedInvitation)
            screen.invitationChanged("")
            XCTAssertFalse(screen.render.connectEnabled)
            for rejected in ["invalid", try invitation(expires: 1)] {
                scan(code, into: screen)
                scan(rejected, into: screen)
                XCTAssertFalse(screen.hasScannedInvitation)
                XCTAssertFalse(screen.render.connectEnabled)
                XCTAssertFalse(screen.scanStatus.contains("192.168.1.50"))
            }
        }

        @MainActor
        func testLeavingTheAppDiscardsReadyAndUndeliveredCodes() throws {
            let screen = model()
            let code = try invitation()
            scan(code, into: screen)
            screen.scenePhaseChanged(.inactive)
            screen.scenePhaseChanged(.active)
            XCTAssertTrue(screen.hasScannedInvitation)
            screen.scenePhaseChanged(.background)
            screen.scenePhaseChanged(.active)
            XCTAssertFalse(screen.render.connectEnabled)
            XCTAssertTrue(screen.scanStatus.isEmpty)

            screen.scanTapped()
            screen.scannerFinished(.decoded(code))
            screen.scenePhaseChanged(.background)
            screen.scannerDismissed()
            screen.scenePhaseChanged(.active)
            XCTAssertFalse(screen.hasScannedInvitation)
            XCTAssertFalse(screen.render.connectEnabled)
        }
    }
#endif
