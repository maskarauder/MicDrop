// SPDX-License-Identifier: MPL-2.0
#if DEBUG
    import MicDropCore
    import XCTest

    @testable import MicDrop

    final class CameraPermissionTests: XCTestCase {
        @MainActor
        private final class Permissions: PermissionGateway {
            let protectedDataAvailable = true
            let recordPermission = MicrophonePermissions.Status.undetermined
            let cameraAvailable = true
            var cameraAuthorization = CameraAuthorization.notDetermined
            var requests: [(Bool) -> Void] = []

            func requestRecordPermission(_ completion: @escaping (Bool) -> Void) { XCTFail("Unexpected microphone") }
            func requestCameraAccess(_ completion: @escaping (Bool) -> Void) { requests.append(completion) }
            func openSettings() { XCTFail("Unexpected Settings launch") }
        }

        @MainActor
        private func screen(_ permissions: Permissions) -> MainViewModel {
            var deps = ScreenshotEnvironment(
                launch: ScreenshotLaunch(scene: .connection, readyFileName: nil)
            ).dependencies
            deps.permissions = permissions
            let model = MainViewModel(dependencies: deps)
            model.scenePhaseChanged(.active)
            return model
        }

        @MainActor
        func testBackgroundCancelsBothPendingAndDeliveredCameraAnswers() throws {
            for granted in [true, false] {
                for when in ["inactive", "background", "returned"] {
                    let permissions = Permissions()
                    let model = screen(permissions)
                    model.scanTapped()
                    let answer = try XCTUnwrap(permissions.requests.first)
                    model.scenePhaseChanged(.inactive)
                    if when == "inactive" { answer(granted) }
                    model.scenePhaseChanged(.background)
                    if when == "background" { answer(granted) }
                    model.scenePhaseChanged(.active)
                    if when == "returned" { answer(granted) }
                    XCTAssertFalse(model.scannerPresented, when)
                    XCTAssertFalse(model.scanSettingsVisible, when)
                    XCTAssertTrue(model.scanStatus.isEmpty, when)
                    permissions.cameraAuthorization = .authorized
                    model.scanTapped()
                    XCTAssertTrue(model.scannerPresented)
                }
            }
        }

        @MainActor
        func testCameraAnswerSurvivesInactiveOnlyAndIsConsumedOnce() throws {
            for granted in [true, false] {
                let permissions = Permissions()
                let model = screen(permissions)
                model.scanTapped()
                model.scanTapped()
                XCTAssertEqual(permissions.requests.count, 1)
                let answer = try XCTUnwrap(permissions.requests.first)
                model.scenePhaseChanged(.inactive)
                answer(granted)
                answer(!granted)
                XCTAssertFalse(model.scannerPresented)
                XCTAssertFalse(model.scanSettingsVisible)
                model.scenePhaseChanged(.active)
                XCTAssertEqual(model.scannerPresented, granted)
                XCTAssertEqual(model.scanSettingsVisible, !granted)
                XCTAssertEqual(model.scanStatus, granted ? "" : Strings.scanCameraDenied)
                if granted {
                    model.scannerFinished(.cancelled)
                    model.scannerDismissed()
                }
                answer(true)
                model.scenePhaseChanged(.inactive)
                model.scenePhaseChanged(.active)
                XCTAssertFalse(model.scannerPresented)
            }
        }

        @MainActor
        func testOlderCameraAnswerCannotCompleteANewerRequest() throws {
            for granted in [true, false] {
                let permissions = Permissions()
                let model = screen(permissions)
                model.scanTapped()
                let old = try XCTUnwrap(permissions.requests.first)
                model.scenePhaseChanged(.background)
                model.scenePhaseChanged(.active)
                model.scanTapped()
                XCTAssertEqual(permissions.requests.count, 2)
                old(!granted)
                XCTAssertFalse(model.scannerPresented)
                XCTAssertFalse(model.scanSettingsVisible)
                try XCTUnwrap(permissions.requests.last)(granted)
                old(!granted)
                XCTAssertEqual(model.scannerPresented, granted)
                XCTAssertEqual(model.scanSettingsVisible, !granted)
            }
        }

        @MainActor
        func testReturningFromSettingsRechecksDenialWithoutOpeningScanner() {
            let permissions = Permissions()
            let model = screen(permissions)
            permissions.cameraAuthorization = .denied
            model.scanTapped()
            XCTAssertTrue(model.scanSettingsVisible)
            model.scenePhaseChanged(.background)
            model.scenePhaseChanged(.active)
            XCTAssertTrue(model.scanSettingsVisible)
            XCTAssertEqual(model.scanStatus, Strings.scanCameraDenied)
            model.scenePhaseChanged(.background)
            permissions.cameraAuthorization = .authorized
            model.scenePhaseChanged(.active)
            XCTAssertFalse(model.scanSettingsVisible)
            XCTAssertTrue(model.scanStatus.isEmpty)
            XCTAssertFalse(model.scannerPresented)
            XCTAssertTrue(permissions.requests.isEmpty)
            model.scanTapped()
            XCTAssertTrue(model.scannerPresented)
            model.scannerFinished(.cameraUnavailable)
            model.scannerDismissed()
            model.scenePhaseChanged(.inactive)
            model.scenePhaseChanged(.active)
            XCTAssertEqual(model.scanStatus, Strings.scanCameraUnavailable)
        }

        @MainActor
        func testManualEntrySupersedesPendingCameraAccess() throws {
            for granted in [true, false] {
                let permissions = Permissions()
                let model = screen(permissions)
                model.scanTapped()
                model.invitationChanged("manual entry")
                try XCTUnwrap(permissions.requests.first)(granted)
                XCTAssertFalse(model.scannerPresented)
                XCTAssertTrue(model.scanStatus.isEmpty)
                XCTAssertFalse(model.scanSettingsVisible)
                XCTAssertEqual(model.invitationText, "manual entry")
            }
        }
    }
#endif
