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
            var view = MicrophoneView() { didSet { observer?(view) } }
            private var observer: ((MicrophoneView) -> Void)?
            var starts: [StreamMode] = []

            func observe(_ observer: @escaping (MicrophoneView) -> Void) -> ObservationToken {
                self.observer = observer
                observer(view)
                return ObservationToken { [weak self] in self?.observer = nil }
            }

            func connect(
                text: String, mode: StreamMode, input: MicrophoneSelection, outputEnabled: Bool,
                fastRecovery: Bool, outputSelection: OutputSelection
            ) throws {
                starts.append(mode)
            }

            func resume() {}
            func expirePauseIfNeeded() -> Bool { false }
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

            init(scene: ScreenshotScene = .microphone) {
                var deps = ScreenshotEnvironment(
                    launch: ScreenshotLaunch(scene: scene, readyFileName: nil)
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
        func testDiscoveredFailureAfterPermissionGrantDoesNotSuggestTheSavedAddress() throws {
            let f = Fixture()
            let saved = try ConnectionLink.parse(XCTUnwrap(f.saved.record))
            let host = DiscoveredHost(host: "192.168.1.3", port: 9844, keyHint: saved.pinHex)
            f.model.renderDiscovery(DiscoveryView(hosts: [host]))
            f.model.discoveredHostTapped(host)
            f.model.confirmDiscoveredConnect(try XCTUnwrap(f.model.discoveryAlert))
            f.model.scenePhaseChanged(.inactive)
            f.permissions.answer(true)
            f.model.scenePhaseChanged(.active)
            XCTAssertEqual(f.microphone.starts.count, 1)
            f.microphone.view = MicrophoneView(session: SessionView(phase: .connecting))
            let report = ConnectionFailure.describe(stage: .pairing, error: HTTPFailure(423), action: Strings.connect)
            f.microphone.view = MicrophoneView(session: SessionView(phase: .ended, message: report, failureId: "one"))
            XCTAssertTrue(f.model.render.statusText.contains(Strings.findWindows))
            XCTAssertFalse(f.model.render.statusText.contains("tap Reconnect"))
            XCTAssertTrue(f.model.render.diagnosticsText.contains(report))
            XCTAssertEqual(f.microphone.starts.count, 1)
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
        func testPreviouslyDeniedVoiceRequestNamesTheAvailableButton() throws {
            for pasted in [false, true] {
                let f = Fixture()
                if pasted { f.model.invitationChanged(try XCTUnwrap(f.saved.record)) }
                f.permissions.recordPermission = .denied
                let failure = try XCTUnwrap(f.model.connectSavedForVoice())
                XCTAssertTrue(failure.hasSuffix("Then tap \(pasted ? Strings.connect : Strings.reconnect)."))
                XCTAssertEqual(failure, f.model.render.statusText)
                XCTAssertTrue(f.model.render.openSettingsVisible)
                XCTAssertFalse(f.model.isConnectPending)
                XCTAssertTrue(f.microphone.starts.isEmpty)
            }
        }

        @MainActor
        func testDeviceChoicesKeepMicrophoneRecoveryStepsAndTheIntendedComputer() throws {
            enum Target: CaseIterable { case saved, discovered, savedWithDraft }
            for target in Target.allCases {
                for chooseInput in [false, true] {
                    let f = Fixture()
                    let saved = try ConnectionLink.parse(XCTUnwrap(f.saved.record))
                    switch target {
                    case .saved:
                        f.model.connectTapped()
                    case .discovered:
                        let host = DiscoveredHost(host: "192.168.1.3", port: 9844, keyHint: saved.pinHex)
                        f.model.renderDiscovery(DiscoveryView(hosts: [host]))
                        f.model.discoveredHostTapped(host)
                        f.model.confirmDiscoveredConnect(try XCTUnwrap(f.model.discoveryAlert))
                    case .savedWithDraft:
                        f.model.invitationChanged("another computer")
                        XCTAssertNil(f.model.connectSavedForVoice())
                    }
                    f.permissions.answer(false)
                    func pickDevice() throws {
                        let message = f.model.render.statusText
                        if chooseInput {
                            f.model.microphoneInputTapped()
                            f.model.chooseMicrophone(try XCTUnwrap(f.model.inputChoicesDialog?.first))
                        } else {
                            f.model.outputDeviceTapped()
                            f.model.chooseOutput(try XCTUnwrap(f.model.outputChoicesDialog?.first))
                        }
                        XCTAssertEqual(f.model.render.statusText, message, "\(target), input \(chooseInput)")
                    }
                    try pickDevice()
                    XCTAssertTrue(f.model.render.openSettingsVisible)
                    f.model.changeOutput(false)
                    f.model.changeMicrophone(false)
                    XCTAssertTrue(f.model.render.statusText.contains(MicrophonePermissions.listeningGuidance))
                    try pickDevice()
                    XCTAssertFalse(f.model.render.openSettingsVisible)
                    f.model.changeOutput(true)
                    try pickDevice()
                    switch target {
                    case .saved: XCTAssertEqual(f.model.render.statusTone, .ready)
                    case .discovered: XCTAssertTrue(f.model.render.statusText.contains(Strings.findWindows))
                    case .savedWithDraft: XCTAssertTrue(f.model.render.statusText.contains("clear the pasted link"))
                    }
                    XCTAssertFalse(f.model.isConnectPending)
                    XCTAssertTrue(f.microphone.starts.isEmpty)
                }
            }
        }

        @MainActor
        func testDenialOnANewlyFoundAddressDoesNotOfferTheOldAddressOrAPastedLink() throws {
            for pasted in [true, false] {
                for grantedInSettings in [true, false] {
                    let f = Fixture()
                    let saved = try ConnectionLink.parse(XCTUnwrap(f.saved.record))
                    let host = DiscoveredHost(host: "192.168.1.3", port: 9844, keyHint: saved.pinHex)
                    let found = try host.connection(for: saved)
                    XCTAssertNotEqual(found.endpoint, saved.endpoint)
                    if pasted { f.model.invitationChanged(try saved.pairedRecord()) }
                    // The LAN row was confirmed. A failed start clears discovery without saving its address.
                    f.model.connect(try found.pairedRecord(), reconnect: true)
                    f.model.scenePhaseChanged(.inactive)
                    f.permissions.answer(false)
                    f.model.scenePhaseChanged(.active)
                    XCTAssertTrue(f.model.render.openSettingsVisible)
                    XCTAssertTrue(f.model.render.statusText.contains(Strings.findWindows))
                    XCTAssertFalse(f.model.render.statusText.contains("tap \(f.model.render.connectLabel)"))
                    XCTAssertFalse(f.model.render.statusText.contains("192.168."))
                    if grantedInSettings {
                        f.model.scenePhaseChanged(.background)
                        f.permissions.recordPermission = .granted
                        f.model.scenePhaseChanged(.active)
                    } else {
                        f.model.changeOutput(false)
                        f.model.changeMicrophone(false)
                        XCTAssertTrue(f.model.render.statusText.contains(Strings.enableAudio))
                        XCTAssertTrue(f.model.render.statusText.contains(Strings.findWindows))
                        f.model.changeOutput(true)
                    }
                    XCTAssertTrue(f.model.render.statusText.contains(Strings.findWindows))
                    XCTAssertTrue(f.model.render.discoveryEnabled)
                    XCTAssertFalse(f.model.render.openSettingsVisible)
                    XCTAssertFalse(f.model.isConnectPending)
                    XCTAssertTrue(f.microphone.starts.isEmpty)
                    XCTAssertEqual(f.saved.record, try saved.pairedRecord())
                    if grantedInSettings {
                        XCTAssertTrue(f.model.invitationText.isEmpty)
                    }
                    f.model.invitationChanged(pasted && !grantedInSettings ? "" : try saved.pairedRecord())
                    XCTAssertFalse(f.model.render.statusText.contains(Strings.findWindows))
                }
            }
        }

        @MainActor
        func testNewPermissionOrLinkFailureReplacesDiscoveryAdvice() throws {
            let f = Fixture()
            let saved = try ConnectionLink.parse(XCTUnwrap(f.saved.record))
            let host = DiscoveredHost(host: "192.168.1.3", port: 9844, keyHint: saved.pinHex)
            let found = try host.connection(for: saved).pairedRecord()
            f.model.connect(found, reconnect: true)
            f.model.scenePhaseChanged(.inactive)
            f.permissions.answer(true)
            f.permissions.recordPermission = .denied
            f.model.scenePhaseChanged(.active)
            XCTAssertTrue(f.model.render.statusText.contains(Strings.findWindows))
            f.model.connectTapped()
            XCTAssertTrue(f.model.render.statusText.hasSuffix("Then tap \(Strings.reconnect)."))
            XCTAssertTrue(f.model.render.openSettingsVisible)
            f.model.connect(found, reconnect: true)
            XCTAssertTrue(f.model.render.statusText.contains(Strings.findWindows))
            f.model.invitationChanged("unfinished")
            f.model.connectTapped()
            XCTAssertEqual(f.model.render.statusText, Strings.invalidInvitation)
            XCTAssertFalse(f.model.render.openSettingsVisible)
            XCTAssertFalse(f.model.isConnectPending)
            XCTAssertTrue(f.microphone.starts.isEmpty)
        }

        @MainActor
        func testVoiceDenialWithADifferentPastedLinkExplainsHowToRetryTheSavedComputer() throws {
            let f = Fixture()
            let saved = try ConnectionLink.parse(XCTUnwrap(f.saved.record))
            let other = saved.withEndpoint(try LANEndpoint(host: "10.0.0.7", port: 7777))
            let pasted = try other.pairedRecord()
            f.model.invitationChanged(pasted)
            f.permissions.recordPermission = .denied
            let reply = try XCTUnwrap(f.model.connectSavedForVoice())
            XCTAssertEqual(reply, f.model.render.statusText)
            XCTAssertTrue(reply.contains("clear the pasted link"))
            XCTAssertTrue(reply.contains(Strings.reconnect))
            XCTAssertFalse(reply.contains("tap \(Strings.connect)"))
            XCTAssertFalse(reply.contains("10.0.0.7"))
            XCTAssertEqual(f.model.invitationText, pasted)
            XCTAssertTrue(f.model.render.openSettingsVisible)
            f.model.changeMicrophone(false)
            XCTAssertTrue(f.model.render.statusText.contains("clear the pasted link"))
            XCTAssertFalse(f.model.render.openSettingsVisible)
            XCTAssertFalse(f.model.isConnectPending)
            XCTAssertTrue(f.microphone.starts.isEmpty)
            f.model.invitationChanged("")
            XCTAssertFalse(f.model.render.statusText.contains("clear the pasted link"))
            XCTAssertEqual(f.model.render.connectLabel, Strings.reconnect)
            XCTAssertTrue(f.model.render.connectEnabled)
            f.model.changeMicrophone(true)
            f.model.invitationChanged(pasted)
            XCTAssertNotNil(f.model.connectSavedForVoice())
            f.model.invitationChanged("")
            XCTAssertTrue(f.model.render.statusText.hasSuffix("Then tap \(Strings.reconnect)."))
            XCTAssertTrue(f.model.render.openSettingsVisible)
        }

        @MainActor
        func testDecliningMicrophoneStillOffersListeningWithoutOpeningSettings() {
            for voice in [true, false] {
                let f = Fixture()
                f.setOutput(false)
                if voice { XCTAssertNil(f.model.connectSavedForVoice()) } else { f.model.connectTapped() }
                f.permissions.answer(false)
                XCTAssertTrue(f.model.render.openSettingsVisible)
                let steps = "turn on \(Strings.enableAudio), then turn off \(Strings.enableMicrophone)"
                XCTAssertTrue(f.model.render.statusText.contains(steps))
                XCTAssertTrue(f.model.render.statusText.contains("tap Reconnect"))

                f.model.changeOutput(true)
                XCTAssertTrue(f.model.render.openSettingsVisible)
                XCTAssertTrue(f.model.render.statusText.contains(steps))
                f.model.changeMicrophone(false)
                XCTAssertFalse(f.model.render.openSettingsVisible)
                XCTAssertEqual(f.model.render.statusText, ControlsDeriver.firstLine(f.saved.view.message))
                XCTAssertEqual(f.model.render.statusTone, .ready)
                XCTAssertFalse(f.model.render.micChecked)
                XCTAssertFalse(f.model.isConnectPending)
                XCTAssertTrue(f.model.render.connectEnabled)
                // The screenshot playback fake intentionally leaves a listening request pending.
                f.model.connectTapped()
                XCTAssertTrue(f.model.isConnectPending)
                XCTAssertTrue(f.microphone.starts.isEmpty)
            }
        }

        @MainActor
        func testTurningOffMicrophoneFirstKeepsTheRemainingListeningStep() throws {
            for pasted in [false, true] {
                let f = Fixture()
                f.setOutput(false)
                if pasted { f.model.invitationChanged(try XCTUnwrap(f.saved.record)) }
                f.model.connectTapped()
                f.permissions.answer(false)
                f.model.changeMicrophone(false)
                let action = pasted ? Strings.connect : Strings.reconnect
                XCTAssertEqual(f.model.render.connectLabel, action)
                XCTAssertEqual(
                    f.model.render.statusText,
                    "Both switches are off. To listen, turn on \(Strings.enableAudio), then tap \(action).")
                XCTAssertFalse(f.model.render.openSettingsVisible)
                XCTAssertFalse(f.model.render.micChecked)
                XCTAssertFalse(f.model.render.outputChecked)
                XCTAssertFalse(f.model.isConnectPending)
                XCTAssertTrue(f.model.render.connectEnabled)

                f.model.changeOutput(true)
                XCTAssertEqual(f.model.render.statusText, ControlsDeriver.firstLine(f.saved.view.message))
                XCTAssertEqual(f.model.render.statusTone, .ready)
                XCTAssertFalse(f.model.isConnectPending)
                XCTAssertTrue(f.microphone.starts.isEmpty)
                f.model.connectTapped()
                XCTAssertTrue(f.model.isConnectPending)
                XCTAssertTrue(f.microphone.starts.isEmpty)
            }
        }

        @MainActor
        func testRemovingOnlyLinkClearsBothMicrophoneDenialAndRemainingListeningStep() throws {
            let invitation = try XCTUnwrap(Fixture().saved.record)
            for keepMicrophone in [false, true] {
                let f = Fixture(scene: .connection)
                f.model.invitationChanged(invitation)
                f.model.changeMicrophone(true)
                f.model.changeOutput(false)
                f.model.connectTapped()
                f.permissions.answer(false)
                if !keepMicrophone { f.model.changeMicrophone(false) }
                XCTAssertTrue(f.model.render.statusText.contains("tap Connect"))
                XCTAssertEqual(f.model.render.openSettingsVisible, keepMicrophone)
                f.model.invitationChanged(" ")
                XCTAssertFalse(f.model.render.connectEnabled)
                XCTAssertFalse(f.model.render.openSettingsVisible)
                XCTAssertEqual(f.model.render.statusText, Strings.statusNotPaired)
                XCTAssertEqual(f.model.render.micChecked, keepMicrophone)
                XCTAssertFalse(f.model.isConnectPending)
                XCTAssertTrue(f.microphone.starts.isEmpty)
            }
        }

        @MainActor
        func testClearingPastedLinkAfterDenialKeepsSavedReconnectAvailable() throws {
            let f = Fixture()
            f.model.invitationChanged(try XCTUnwrap(f.saved.record))
            f.model.connectTapped()
            f.permissions.answer(false)
            XCTAssertTrue(f.model.render.statusText.contains("tap Connect"))
            f.model.invitationChanged("")
            XCTAssertEqual(f.model.render.connectLabel, Strings.reconnect)
            XCTAssertTrue(f.model.render.connectEnabled)
            XCTAssertTrue(f.model.render.statusText.contains("tap Reconnect"))
            XCTAssertTrue(f.model.render.openSettingsVisible)
            XCTAssertFalse(f.model.isConnectPending)
            XCTAssertTrue(f.microphone.starts.isEmpty)
        }

        @MainActor
        func testSilentConnectRemainsAnExplicitChoiceWithOrWithoutADenial() {
            for declined in [false, true] {
                let f = Fixture()
                f.setOutput(false)
                if declined {
                    XCTAssertNil(f.model.connectSavedForVoice())
                    f.permissions.answer(false)
                }
                f.model.changeMicrophone(false)
                if !declined {
                    XCTAssertEqual(f.model.render.statusText, ControlsDeriver.firstLine(f.saved.view.message))
                }
                XCTAssertFalse(f.model.isConnectPending)
                f.model.connectTapped()
                XCTAssertTrue(f.model.isConnectPending)
                XCTAssertFalse(f.settings.load().outputEnabled)
                XCTAssertFalse(f.settings.load().microphoneEnabled)
                XCTAssertTrue(f.microphone.starts.isEmpty)
            }
        }

        @MainActor
        func testRemainingListeningStepTracksMicrophoneReselectionAndSettingsGrant() {
            let f = Fixture()
            f.setOutput(false)
            f.model.connectTapped()
            f.permissions.answer(false)
            let denial = f.model.render.statusText
            f.model.changeMicrophone(false)
            f.model.changeMicrophone(true)
            XCTAssertTrue(f.model.render.openSettingsVisible)
            XCTAssertEqual(f.model.render.statusText, denial)

            f.model.changeMicrophone(false)
            f.model.scenePhaseChanged(.background)
            f.permissions.recordPermission = .granted
            f.model.scenePhaseChanged(.active)
            XCTAssertEqual(f.model.render.statusText, ControlsDeriver.firstLine(f.saved.view.message))
            XCTAssertFalse(f.model.render.openSettingsVisible)
            XCTAssertFalse(f.model.render.micChecked)
            XCTAssertFalse(f.model.render.outputChecked)
            XCTAssertFalse(f.model.isConnectPending)
            XCTAssertTrue(f.microphone.starts.isEmpty)
        }

        @MainActor
        func testReturningFromSettingsRefreshesDenialWithoutStartingCapture() {
            let f = Fixture()
            f.model.connectTapped()
            f.permissions.answer(false)
            f.model.scenePhaseChanged(.background)
            f.model.scenePhaseChanged(.active)
            XCTAssertTrue(f.model.render.openSettingsVisible)
            f.model.scenePhaseChanged(.background)
            f.permissions.recordPermission = .granted
            f.model.scenePhaseChanged(.active)
            XCTAssertFalse(f.model.render.openSettingsVisible)
            XCTAssertEqual(f.model.render.statusText, ControlsDeriver.firstLine(f.saved.view.message))
            XCTAssertTrue(f.model.render.micChecked)
            XCTAssertTrue(f.microphone.starts.isEmpty)
            XCTAssertFalse(f.model.isConnectPending)
            f.model.connectTapped()
            XCTAssertEqual(f.microphone.starts, [.duplex])
        }

        @MainActor
        func testTurningOffMicrophoneKeepsOtherConnectionFailures() {
            let f = Fixture()
            f.model.invitationChanged("invalid")
            f.model.connectTapped()
            XCTAssertEqual(f.model.render.statusText, Strings.invalidInvitation)
            f.model.changeMicrophone(false)
            XCTAssertEqual(f.model.render.statusText, Strings.invalidInvitation)
            XCTAssertEqual(f.model.render.statusTone, .attention)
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
