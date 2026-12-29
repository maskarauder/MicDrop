// SPDX-License-Identifier: MPL-2.0
#if DEBUG
    import MicDropCore
    import XCTest

    @testable import MicDrop

    final class VoiceMicrophonePermissionTests: XCTestCase {
        @MainActor
        private final class Saved: SavedConnectionStoring {
            let view: SavedConnectionView
            var record: String?

            init(_ current: any SavedConnectionStoring) {
                view = current.view
                record = current.connection()
            }

            func observe(_ observer: @escaping (SavedConnectionView) -> Void) -> ObservationToken {
                observer(view)
                return ObservationToken {}
            }

            func connection() -> String? { record }
            func pair(_ text: String, label: String) throws -> Int64? { nil }
            func cancelPairing() {}
            func dismissPairingFailure() {}
            func forget() { record = nil }
            func updateAddress(host: String, port: Int) throws {}
        }

        @MainActor
        private final class Permissions: PermissionGateway {
            var protectedDataAvailable = true
            var recordPermission = MicrophonePermissions.Status.undetermined
            var cameraAvailable: Bool { false }
            var cameraAuthorization: CameraAuthorization { .denied }
            private var requests: [(Bool) -> Void] = []

            func requestRecordPermission(_ completion: @escaping (Bool) -> Void) { requests.append(completion) }
            func requestCameraAccess(_ completion: @escaping (Bool) -> Void) {}
            func openSettings() {}

            func answer(_ granted: Bool) {
                guard !requests.isEmpty else { return XCTFail("Missing permission request") }
                recordPermission = granted ? .granted : .denied
                requests.removeFirst()(granted)
            }
        }

        @MainActor
        private final class Microphone: MicrophoneSessionControlling {
            let view = MicrophoneView()
            var starts: [StreamMode] = []

            func observe(_ observer: @escaping (MicrophoneView) -> Void) -> ObservationToken {
                observer(view)
                return ObservationToken {}
            }

            func connect(
                text: String, mode: StreamMode, input: MicrophoneSelection, outputEnabled: Bool,
                fastRecovery: Bool, outputSelection: OutputSelection
            ) throws {
                starts.append(mode)
            }

            func resume() {}
            func stop() {}
            func setMuted(_ muted: Bool) {}
            func setOutputEnabled(_ enabled: Bool) {}
            func setOutputSelection(_ selection: OutputSelection) -> Bool { true }
            func inputActionToken() -> String? { nil }
            func switchInput(_ selection: MicrophoneSelection, expectedToken: String) -> Bool { true }
        }

        @MainActor
        private final class Fixture {
            let model: MainViewModel
            let permissions = Permissions()
            let microphone = Microphone()
            let settings: any AudioSettingsStore
            let saved: Saved

            init() {
                var deps = ScreenshotEnvironment(
                    launch: ScreenshotLaunch(scene: .microphone, readyFileName: nil)
                ).dependencies
                settings = deps.settings
                saved = Saved(deps.saved)
                deps.saved = saved
                deps.permissions = permissions
                deps.microphone = microphone
                model = MainViewModel(dependencies: deps)
                model.scenePhaseChanged(.active)
            }

            func setOutput(_ enabled: Bool) {
                settings.update {
                    var next = $0
                    next.outputEnabled = enabled
                    return next
                }
            }
        }

        @MainActor
        func testDiscoveredConnectRequiresTheAudioChoicesFromTheAlert() throws {
            let listening = AudioPreferences()
            let silent = AudioPreferences(outputEnabled: false)
            let duplex = AudioPreferences(microphoneEnabled: true)
            let speaking = AudioPreferences(outputEnabled: false, microphoneEnabled: true)
            for (shown, changed) in [
                (listening, duplex), (duplex, listening), (silent, listening), (listening, silent),
                (speaking, duplex), (duplex, speaking),
            ] {
                let f = Fixture()
                f.permissions.recordPermission = .granted
                let saved = try ConnectionLink.parse(XCTUnwrap(f.saved.record))
                let host = DiscoveredHost(host: "192.168.1.3", port: 9844, keyHint: saved.pinHex)
                f.settings.update { _ in shown }
                f.model.derive()
                f.model.renderDiscovery(DiscoveryView(hosts: [host]))
                f.model.discoveredHostTapped(host)
                let alert = try XCTUnwrap(f.model.discoveryAlert)
                // SwiftUI may clear the binding before the Connect button action. A shortcut can
                // meanwhile change what the next connection sends or plays.
                f.settings.update { _ in changed }
                f.model.derive()
                f.model.hideDiscoveryAlert(alert)
                f.model.confirmDiscoveredConnect(alert)
                XCTAssertTrue(f.microphone.starts.isEmpty)
                XCTAssertFalse(f.model.isConnectPending)
                XCTAssertEqual(f.model.render.statusText, "Audio settings changed. Check them and try again.")
                XCTAssertEqual(f.saved.record, try saved.pairedRecord())

                // Restoring the old settings cannot make its consumed action valid again.
                f.settings.update { _ in shown }
                f.model.derive()
                f.model.confirmDiscoveredConnect(alert)
                XCTAssertTrue(f.microphone.starts.isEmpty)
                XCTAssertFalse(f.model.isConnectPending)
                f.settings.update { _ in changed }
                f.model.derive()
                f.model.discoveredHostTapped(host)
                let retry = try XCTUnwrap(f.model.discoveryAlert)
                f.model.confirmDiscoveredConnect(retry)
                XCTAssertEqual(f.microphone.starts, changed.microphoneEnabled ? [changed.connectionMode] : [])
                XCTAssertEqual(f.model.isConnectPending, !changed.microphoneEnabled)
            }
        }

        @MainActor
        func testVoiceGrantDoesNotSurviveRelockAtAnswerOrActivation() {
            for lockedAtAnswer in [true, false] {
                let f = Fixture()
                XCTAssertNil(f.model.connectSavedForVoice())
                f.model.scenePhaseChanged(.inactive)
                f.permissions.protectedDataAvailable = !lockedAtAnswer
                f.permissions.answer(true)
                XCTAssertTrue(f.microphone.starts.isEmpty)
                f.permissions.protectedDataAvailable = lockedAtAnswer
                f.model.scenePhaseChanged(.active)
                XCTAssertFalse(f.model.isConnectPending)
                XCTAssertTrue(f.microphone.starts.isEmpty)
                XCTAssertEqual(f.model.render.statusText, "Unlock your iPhone and try again.")
                f.permissions.protectedDataAvailable = true
                XCTAssertNil(f.model.connectSavedForVoice())
                XCTAssertEqual(f.microphone.starts, [.duplex])
            }
        }

        @MainActor
        func testVoiceGrantRequiresOriginalAudioDirections() {
            for output in [true, false] {
                for changedBeforeAnswer in [true, false] {
                    let f = Fixture()
                    f.setOutput(output)
                    XCTAssertNil(f.model.connectSavedForVoice())
                    f.model.scenePhaseChanged(.inactive)
                    if changedBeforeAnswer { f.setOutput(!output) }
                    f.permissions.answer(true)
                    f.setOutput(changedBeforeAnswer ? output : !output)
                    f.model.scenePhaseChanged(.active)
                    XCTAssertFalse(f.model.isConnectPending)
                    XCTAssertTrue(f.microphone.starts.isEmpty)
                    XCTAssertEqual(f.model.render.statusText, "Audio settings changed. Check them and try again.")
                }
            }
        }

        @MainActor
        func testVoiceGrantRequiresTheSameSavedComputerOnActivation() throws {
            for forget in [true, false] {
                let f = Fixture()
                XCTAssertNil(f.model.connectSavedForVoice())
                f.model.scenePhaseChanged(.inactive)
                f.permissions.answer(true)
                if forget {
                    f.saved.forget()
                } else {
                    f.saved.record = try ConnectionLink.paired(
                        host: "192.168.1.82", port: 8443, hostKey: String(repeating: "a", count: 64),
                        clientKey: ScreenshotEnvironment.clientKey
                    ).pairedRecord()
                }
                f.model.scenePhaseChanged(.active)
                XCTAssertFalse(f.model.isConnectPending)
                XCTAssertTrue(f.microphone.starts.isEmpty)
                XCTAssertEqual(
                    f.model.render.statusText, "The saved computer changed. Check your connection and try again.")
            }
        }

        @MainActor
        func testOldPermissionResponseCannotCompleteAnotherRequestAfterStop() {
            for oldGrant in [true, false] {
                let f = Fixture()
                XCTAssertNil(f.model.connectSavedForVoice())
                f.model.stopForVoice()
                XCTAssertFalse(f.model.isConnectPending)
                f.model.connectTapped()
                XCTAssertTrue(f.model.isConnectPending)
                f.permissions.answer(oldGrant)
                XCTAssertTrue(f.model.isConnectPending)
                XCTAssertTrue(f.microphone.starts.isEmpty)
                f.permissions.answer(true)
                XCTAssertEqual(f.microphone.starts, [.duplex])
            }
        }

        @MainActor
        func testBackgroundAndDenialCancelPendingVoicePermission() {
            let f = Fixture()
            XCTAssertNil(f.model.connectSavedForVoice())
            f.model.scenePhaseChanged(.background)
            f.permissions.answer(true)
            f.model.scenePhaseChanged(.active)
            XCTAssertFalse(f.model.isConnectPending)
            XCTAssertTrue(f.microphone.starts.isEmpty)

            let denied = Fixture()
            XCTAssertNil(denied.model.connectSavedForVoice())
            denied.permissions.answer(false)
            XCTAssertTrue(denied.model.render.openSettingsVisible)
            XCTAssertFalse(denied.model.isConnectPending)
            XCTAssertTrue(denied.microphone.starts.isEmpty)
        }

        @MainActor
        func testDelayedManualGrantDoesNotApplyVoiceOnlyRestrictions() {
            let f = Fixture()
            f.model.connectTapped()
            f.permissions.protectedDataAvailable = false
            f.permissions.answer(true)
            XCTAssertEqual(f.microphone.starts, [.duplex])
        }

        @MainActor
        func testOrdinaryGrantStillWaitsForActivationAndStartsOnce() {
            for voice in [true, false] {
                for mode in [StreamMode.duplex, .microphone] {
                    let f = Fixture()
                    f.setOutput(mode.hasPlayback)
                    if voice { XCTAssertNil(f.model.connectSavedForVoice()) } else { f.model.connectTapped() }
                    f.model.scenePhaseChanged(.inactive)
                    f.permissions.answer(true)
                    XCTAssertTrue(f.microphone.starts.isEmpty)
                    XCTAssertTrue(f.model.isConnectPending)
                    f.model.scenePhaseChanged(.active)
                    f.model.scenePhaseChanged(.active)
                    XCTAssertEqual(f.microphone.starts, [mode])
                    XCTAssertFalse(f.model.isConnectPending)
                }
            }
        }
    }
#endif
