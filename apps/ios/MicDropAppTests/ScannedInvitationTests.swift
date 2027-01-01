// SPDX-License-Identifier: MPL-2.0
#if DEBUG
    import Foundation
    import MicDropCore
    import XCTest

    @testable import MicDrop

    final class ScannedInvitationFlowTests: XCTestCase {
        private func invitation(expires: Int64 = 4_102_444_800, legacy: Bool = false) throws -> String {
            let fields: [String: Any] = [
                "host": "192.168.1.50", "port": 9844, "expires_at": expires,
                (legacy ? "fingerprint" : "host_key"): String(repeating: "a", count: 64),
                (legacy ? "token" : "secret"): String(repeating: "b", count: 43),
            ]
            let payload = try JSONSerialization.data(withJSONObject: fields).base64EncodedString()
                .replacingOccurrences(of: "+", with: "-")
                .replacingOccurrences(of: "/", with: "_")
                .replacingOccurrences(of: "=", with: "")
            return (legacy ? ConnectionLink.v2Prefix : PairingInvitation.prefix) + payload
        }

        @MainActor
        func testRetryChecksLegacyExpiryWhileTheSavedViewStillShowsReady() throws {
            var now: Int64 = 99
            let link = try invitation(expires: 100, legacy: true)
            let view = SavedConnectionView.saved(try ConnectionLink.parse(link), now: now)
            func matches(_ saved: String?) -> Bool {
                SavedConnectionStore.matchesSavedLink(link, saved: saved, view: view, now: now)
            }
            XCTAssertTrue(matches(link))
            XCTAssertTrue(matches(" \n\(link)\t"))
            XCTAssertFalse(matches(nil))
            XCTAssertFalse(matches(try invitation(expires: 101, legacy: true)))
            now = 100
            XCTAssertTrue(view.available)
            XCTAssertFalse(matches(link))
            now = 101
            XCTAssertFalse(matches(link))
        }

        @MainActor
        private func model(_ scene: ScreenshotScene = .connection, saved: PendingStore? = nil) -> MainViewModel {
            let fixture = ScreenshotEnvironment(
                launch: ScreenshotLaunch(scene: scene, readyFileName: nil),
                revision: "abcdef123456", versionName: "0.1.0", savedOverride: saved)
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
        func testScanExpiryAnnouncesNextStepOnlyOnceWithoutReadingTheLink() throws {
            var spoken: [String] = []
            let toasts = ToastCenter(announce: { spoken.append($0) })
            let fixture = ScreenshotEnvironment(
                launch: ScreenshotLaunch(scene: .connection, readyFileName: nil),
                revision: "abcdef123456", versionName: "0.1.0")
            let screen = MainViewModel(dependencies: fixture.dependencies, toasts: toasts)
            screen.scenePhaseChanged(.active)

            scan(try invitation(), into: screen)
            screen.refreshScannedCode(now: 4_102_444_800)
            screen.refreshScannedCode(now: 4_102_444_801)
            screen.scenePhaseChanged(.inactive)
            screen.scenePhaseChanged(.active)
            XCTAssertEqual(spoken, [Strings.scanComplete, Strings.scanExpired])
            XCTAssertEqual(toasts.current?.text, Strings.scanExpired)
            screen.clearScannedInvitation()
            XCTAssertNil(toasts.current)

            spoken.removeAll()
            scan(try invitation(expires: 1), into: screen)
            XCTAssertEqual(spoken, [Strings.scanExpired])
            XCTAssertFalse(screen.render.connectEnabled)

            spoken.removeAll()
            scan(try invitation(), into: screen)
            screen.scenePhaseChanged(.inactive)
            screen.refreshScannedCode(now: 4_102_444_800)
            XCTAssertFalse(screen.render.connectEnabled)
            XCTAssertEqual(screen.scanStatus, Strings.scanExpired)
            XCTAssertEqual(spoken, [Strings.scanComplete])
            XCTAssertNil(toasts.current)
            screen.scenePhaseChanged(.active)
            XCTAssertEqual(toasts.current?.text, Strings.scanExpired)
            screen.scenePhaseChanged(.inactive)
            screen.scenePhaseChanged(.active)
            XCTAssertEqual(spoken, [Strings.scanComplete, Strings.scanExpired])
        }

        @MainActor
        func testScanExpiryWhileInactiveRetiresObsoleteNotices() throws {
            let screen = model()
            let code = try invitation()
            @MainActor
            func expireWhileInactive() {
                scan(code, into: screen)
                screen.toasts.cancel()
                screen.scenePhaseChanged(.inactive)
                screen.refreshScannedCode(now: 4_102_444_800)
            }

            expireWhileInactive()
            screen.clearScannedInvitation()
            screen.scenePhaseChanged(.active)
            XCTAssertNil(screen.toasts.current)

            expireWhileInactive()
            screen.invitationChanged("different manual entry")
            screen.scenePhaseChanged(.active)
            XCTAssertNil(screen.toasts.current)

            expireWhileInactive()
            screen.scenePhaseChanged(.background)
            screen.scenePhaseChanged(.active)
            XCTAssertNil(screen.toasts.current)

            expireWhileInactive()
            screen.toasts.show(Strings.defaultFailureNotice)
            let failure = try XCTUnwrap(screen.toasts.current)
            screen.scenePhaseChanged(.active)
            XCTAssertEqual(screen.toasts.current?.id, failure.id)
            screen.toasts.cancel()
            screen.scenePhaseChanged(.inactive)
            screen.scenePhaseChanged(.active)
            XCTAssertNil(screen.toasts.current)
        }

        @MainActor
        func testScanExpiryAfterToastHidesOrAnotherNoticeTakesItsPlace() throws {
            let screen = model()
            scan(try invitation(), into: screen)
            screen.toasts.cancel()
            screen.refreshScannedCode(now: 4_102_444_800)
            XCTAssertEqual(screen.toasts.current?.text, Strings.scanExpired)

            scan(try invitation(), into: screen)
            screen.toasts.show(Strings.defaultFailureNotice)
            let failure = try XCTUnwrap(screen.toasts.current)
            screen.refreshScannedCode(now: 4_102_444_800)
            XCTAssertFalse(screen.render.connectEnabled)
            XCTAssertEqual(screen.scanStatus, Strings.scanExpired)
            screen.clearScannedInvitation()
            XCTAssertEqual(screen.toasts.current?.id, failure.id)

            scan(try invitation(), into: screen)
            screen.scenePhaseChanged(.background)
            screen.refreshScannedCode(now: 4_102_444_800)
            screen.scenePhaseChanged(.active)
            XCTAssertNil(screen.toasts.current)
        }

        @MainActor
        func testWrongQRDoesNotSwitchToTheSavedComputerWithMicrophoneEnabled() throws {
            let screen = model(.microphone)
            let saved = screen.render.connectionSummary
            XCTAssertEqual(screen.render.connectLabel, Strings.reconnect)
            let code = try invitation()
            let other = "https://example.invalid/store"
            scan(code, into: screen)
            scan(other, into: screen)
            screen.refreshScannedCode(now: 4_102_444_801)
            XCTAssertEqual(screen.scanPreview, .rejected)
            XCTAssertTrue(screen.invitationText.isEmpty)
            XCTAssertEqual(screen.scanStatus, Strings.scanInvalid)
            XCTAssertFalse(screen.render.diagnosticsText.contains(other))
            XCTAssertEqual(screen.render.connectionSummary, Strings.scanInvalidTitle)
            XCTAssertEqual(screen.render.connectLabel, Strings.connect)
            XCTAssertFalse(screen.render.connectEnabled)
            screen.connectTapped()
            XCTAssertFalse(screen.isConnectPending)
            screen.scenePhaseChanged(.inactive)
            screen.scenePhaseChanged(.active)
            XCTAssertEqual(screen.scanPreview, .rejected)
            screen.clearScannedInvitation()
            XCTAssertEqual(screen.render.connectionSummary, saved)
            XCTAssertEqual(screen.render.connectLabel, Strings.reconnect)
            XCTAssertTrue(screen.render.connectEnabled)

            scan(other, into: screen)
            screen.invitationChanged(code)
            XCTAssertNil(screen.scanPreview)
            XCTAssertTrue(screen.render.connectEnabled)
            XCTAssertEqual(screen.render.connectLabel, Strings.connect)
            scan(other, into: screen)
            scan(code, into: screen)
            XCTAssertNotNil(screen.scanPreview?.endpoint)
            XCTAssertEqual(screen.render.statusTitle, Strings.scanReadyTitle)
            scan(other, into: screen)
            screen.scenePhaseChanged(.background)
            screen.scenePhaseChanged(.active)
            XCTAssertNil(screen.scanPreview)
            XCTAssertEqual(screen.render.connectLabel, Strings.reconnect)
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
        func testScanExpiryOnReturnRejectsConnectWithASavedMicrophoneSession() throws {
            let screen = model(.microphone)
            let saved = screen.render.connectionSummary
            XCTAssertEqual(screen.render.connectLabel, Strings.reconnect)
            scan(try invitation(), into: screen)
            screen.scenePhaseChanged(.inactive)
            screen.refreshScannedCode(now: 4_102_444_800)
            XCTAssertNil(screen.scanPreview?.endpoint)
            XCTAssertNil(screen.toasts.current)

            screen.scenePhaseChanged(.active)
            let notice = try XCTUnwrap(screen.toasts.current)
            XCTAssertEqual(notice.text, Strings.scanExpired)
            XCTAssertFalse(screen.render.connectEnabled)
            screen.connectTapped()
            XCTAssertFalse(screen.isConnectPending)
            XCTAssertEqual(screen.render.connectionSummary, Strings.scanExpiredTitle)
            XCTAssertEqual(screen.toasts.current?.id, notice.id)

            screen.clearScannedInvitation()
            XCTAssertNil(screen.toasts.current)
            XCTAssertEqual(screen.render.connectionSummary, saved)
            XCTAssertEqual(screen.render.connectLabel, Strings.reconnect)
            XCTAssertTrue(screen.render.connectEnabled)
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

        @MainActor
        private final class PendingStore: SavedConnectionStoring {
            var view = SavedConnectionView(message: "", working: false) {
                didSet { observer?(view) }
            }
            var observer: ((SavedConnectionView) -> Void)?

            func observe(_ observer: @escaping (SavedConnectionView) -> Void) -> ObservationToken {
                self.observer = observer
                observer(view)
                return ObservationToken { [weak self] in self?.observer = nil }
            }
            func pair(_ text: String, label: String) throws -> Int64? {
                view = SavedConnectionView(message: SavedConnectionView.Messages.pairingStarted, pairing: true)
                return 7
            }
            func connection() -> String? { nil }
            func cancelPairing() { view.message = SavedConnectionView.Messages.pairingCancelling }
            func dismissPairingFailure() {}
            func forget() {}
            func updateAddress(host: String, port: Int) throws {}
        }

        @MainActor
        private final class ManualPermissions: PermissionGateway {
            let protectedDataAvailable = true
            let recordPermission = MicrophonePermissions.Status.undetermined
            let cameraAvailable: Bool
            let cameraAuthorization = CameraAuthorization.denied

            init(cameraAvailable: Bool) { self.cameraAvailable = cameraAvailable }

            func requestRecordPermission(_ completion: @escaping (Bool) -> Void) { XCTFail("Unexpected microphone") }
            func requestCameraAccess(_ completion: @escaping (Bool) -> Void) { XCTFail("Unexpected camera") }
            func openSettings() { XCTFail("Unexpected Settings launch") }
        }

        @MainActor
        func testReplacingARejectedPasteWithoutACameraClearsOnlyTheOldWarning() throws {
            let fresh = try invitation()
            for (rejected, warning, cameraAvailable) in [
                ("incomplete", Strings.invalidInvitation, false),
                (PairingInvitation.prefix + "incomplete", Strings.pairingInvitationInvalid, true),
                (try invitation(expires: 1), Strings.pairingInvitationExpired, false),
                (try invitation(expires: 1, legacy: true), Strings.connectionLinkExpiredDetail, true),
            ] {
                let saved = PendingStore()
                var deps = ScreenshotEnvironment(
                    launch: ScreenshotLaunch(scene: .connection, readyFileName: nil)
                ).dependencies
                deps.permissions = ManualPermissions(cameraAvailable: cameraAvailable)
                deps.saved = saved
                let screen = MainViewModel(dependencies: deps)
                screen.scenePhaseChanged(.active)
                screen.scanTapped()
                XCTAssertEqual(
                    screen.scanStatus, cameraAvailable ? Strings.scanCameraDenied : Strings.scanCameraUnavailable)
                XCTAssertEqual(screen.scanSettingsVisible, cameraAvailable)
                screen.invitationChanged(rejected)
                screen.connectTapped()
                XCTAssertEqual(screen.render.statusText, warning)
                screen.invitationChanged(rejected)
                XCTAssertEqual(screen.render.statusText, warning)

                screen.invitationChanged(fresh)
                XCTAssertFalse(screen.render.diagnosticsText.contains(warning))
                XCTAssertNotEqual(screen.render.statusText, warning)
                XCTAssertNotEqual(screen.render.statusTitle, Strings.connectionNeedsAttention)
                XCTAssertNil(screen.toasts.current)
                XCTAssertTrue(screen.render.connectEnabled)
                XCTAssertFalse(screen.isConnectPending)
                XCTAssertFalse(saved.view.pairing)
                screen.connectTapped()
                XCTAssertTrue(saved.view.pairing)
            }
        }

        @MainActor
        func testEditingAPasteOnlyCancelsItsOwnNotice() throws {
            let screen = model()
            screen.invitationChanged("incomplete")
            screen.connectTapped()
            let original = try XCTUnwrap(screen.toasts.current)
            XCTAssertEqual(original.text, Strings.defaultFailureNotice)
            // An independent playback failure can publish identical words over the paste warning.
            screen.toasts.show(Strings.defaultFailureNotice, length: .short)
            let next = try XCTUnwrap(screen.toasts.current)
            XCTAssertNotEqual(next.id, original.id)
            screen.invitationChanged("still incomplete")
            XCTAssertNotEqual(screen.render.statusText, Strings.invalidInvitation)
            XCTAssertEqual(screen.toasts.current?.id, next.id)

            screen.connectTapped()
            let rejected = try XCTUnwrap(screen.toasts.current)
            XCTAssertNotEqual(rejected.id, next.id)
            screen.outputDeviceTapped()
            screen.chooseOutput(try XCTUnwrap(screen.outputChoicesDialog?.first))
            XCTAssertNotEqual(screen.render.statusText, Strings.invalidInvitation)
            XCTAssertEqual(screen.toasts.current?.id, rejected.id)
            screen.invitationChanged("")
            XCTAssertNil(screen.toasts.current)
        }

        @MainActor
        func testClearingAPasteRestoresReconnectButEditingKeepsANewNetworkFailure() throws {
            let paired = model(.microphone)
            paired.invitationChanged("incomplete")
            paired.connectTapped()
            XCTAssertEqual(paired.render.statusText, Strings.invalidInvitation)
            paired.toasts.show(Strings.scanCameraUnavailable, length: .short)
            paired.invitationChanged("")
            XCTAssertNotEqual(paired.render.statusText, Strings.invalidInvitation)
            XCTAssertEqual(paired.toasts.current?.text, Strings.scanCameraUnavailable)
            XCTAssertEqual(paired.render.connectLabel, Strings.reconnect)
            XCTAssertTrue(paired.render.connectEnabled)
            XCTAssertFalse(paired.isConnectPending)

            let saved = PendingStore()
            let screen = model(saved: saved)
            let reason = PairingFailureText.describe(ControlIOError(.localNetworkDenied))
            saved.view.failedPairing(id: 7, reason: reason)
            screen.invitationChanged(try invitation())
            XCTAssertTrue(screen.render.openSettingsVisible)
            XCTAssertEqual(screen.render.statusText, reason)
            XCTAssertFalse(screen.isConnectPending)
        }

        @MainActor
        func testMatchingIDGetsFocusOnceAndRemainsReadableWithoutChangingCopyText() throws {
            let saved = PendingStore()
            let screen = model(saved: saved)
            scan(try invitation(), into: screen)
            screen.connectTapped()
            XCTAssertNil(screen.approvalFocusRequest)
            let id = "012345abcdef"
            let message = PairingClient.pendingText(id)
            let spoken = PairingClient.pendingText("0 1 2 3 4 5 a b c d e f")
            saved.view.message = message
            XCTAssertEqual(screen.approvalFocusRequest, id)
            XCTAssertEqual(screen.approvalAccessibilityLabel, spoken)
            XCTAssertEqual(screen.render.statusText, message)
            XCTAssertEqual(screen.render.savedMessage, message)
            saved.view.message = message
            XCTAssertEqual(screen.approvalFocusRequest, id)
            saved.view.message = PairingClient.retryText
            XCTAssertNil(screen.approvalFocusRequest)
            XCTAssertNil(screen.approvalAccessibilityLabel)
            saved.view.message = message
            XCTAssertNil(screen.approvalFocusRequest)
            XCTAssertEqual(screen.approvalAccessibilityLabel, spoken)
            saved.view.message = PairingClient.pendingText("111111111111")
            XCTAssertEqual(screen.approvalFocusRequest, "111111111111")
            saved.view.message = message
            XCTAssertNil(screen.approvalFocusRequest)
            XCTAssertFalse(screen.render.diagnosticsText.contains(id))
        }

        @MainActor
        func testPastedApprovalRequiresAnActiveConnectAndNeverReplaysAfterExit() throws {
            let id = "012345abcdef"
            let message = PairingClient.pendingText(id)
            for exit in ["Stop", "Cancel", "Background", "Failure"] {
                let saved = PendingStore()
                let screen = model(saved: saved)
                screen.invitationChanged(try invitation())
                screen.connectTapped()
                screen.scenePhaseChanged(.inactive)
                saved.view.message = message
                XCTAssertNil(screen.approvalFocusRequest)
                screen.scenePhaseChanged(.active)
                XCTAssertEqual(screen.approvalFocusRequest, id)
                switch exit {
                case "Stop": screen.stopTapped()
                case "Cancel": screen.cancelPairingTapped()
                case "Background": screen.scenePhaseChanged(.background)
                default: saved.view = SavedConnectionView(message: "Pairing ended", working: false)
                }
                XCTAssertNil(screen.approvalFocusRequest, exit)
                saved.view = SavedConnectionView(message: message, pairing: true)
                screen.scenePhaseChanged(.active)
                XCTAssertNil(screen.approvalFocusRequest, exit)
                XCTAssertNil(model(saved: saved).approvalFocusRequest, "Restoration must not move VoiceOver focus")
            }
        }
    }
#endif
