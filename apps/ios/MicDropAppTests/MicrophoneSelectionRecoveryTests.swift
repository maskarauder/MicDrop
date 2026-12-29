// SPDX-License-Identifier: MPL-2.0
#if DEBUG
    import Foundation
    import MicDropCore
    import XCTest

    @testable import MicDrop

    final class MicrophoneSelectionRecoveryTests: XCTestCase {
        @MainActor
        private final class Ports {
            let phone = AudioPortDescriptor(uid: "phone", type: MicrophoneKind.PortType.builtInMic, isInput: true)
            let first: AudioPortDescriptor
            let second: AudioPortDescriptor
            var bluetoothVisible = true
            var notify: (@MainActor (MainViewAudioEvent) -> Void)?
            var list: [AudioPortDescriptor] {
                didSet { notify?(.routeChanged(oldDeviceUnavailable: oldValue.count > list.count)) }
            }

            init(type: String = MicrophoneKind.PortType.bluetoothHFP) {
                first = AudioPortDescriptor(uid: "first", type: type, isInput: true, name: "Headset")
                second = AudioPortDescriptor(uid: "second", type: type, isInput: true, name: "Headset")
                list = [phone, first, second]
            }

            var inventory: MicrophoneInventory {
                MicrophoneInventory(
                    sources: .init(
                        currentInputs: { self.list },
                        currentCategoryListsBluetooth: { self.bluetoothVisible },
                        idleInputs: { self.bluetoothVisible ? self.list : nil }))
            }
        }

        @MainActor
        private func screen(_ ports: Ports) throws -> (MainViewModel, URL) {
            let directory = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
            try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
            addTeardownBlock { try? FileManager.default.removeItem(at: directory) }
            let store = AudioPreferencesStore(directory: directory)
            store.update {
                var next = $0
                next.microphoneEnabled = true
                return next
            }
            store.rememberInput(try XCTUnwrap(MicrophoneSelection(port: ports.first)))
            var deps = ScreenshotEnvironment(
                launch: ScreenshotLaunch(scene: .microphone, readyFileName: nil)
            ).dependencies
            deps.settings = store
            deps.inputs = ports.inventory
            deps.subscribeAudioEvents = { callback in
                ports.notify = callback
                return ObservationToken {}
            }
            let model = MainViewModel(dependencies: deps)
            model.scenePhaseChanged(.active)
            return (model, directory)
        }

        @MainActor
        func testDisconnectedMenuEntryCannotReplaceTheWorkingPinEvenAfterRelaunch() throws {
            for type in [MicrophoneKind.PortType.bluetoothHFP, MicrophoneKind.PortType.usbAudio] {
                let ports = Ports(type: type)
                let (model, directory) = try screen(ports)
                let previousLabel = model.render.inputButtonLabel
                model.microphoneInputTapped()
                let second = try XCTUnwrap(model.inputChoicesDialog?.first { $0.selection.portUID == ports.second.uid })
                ports.list = [ports.phone, ports.first]
                model.chooseMicrophone(second)
                XCTAssertEqual(model.render.inputButtonLabel, previousLabel)
                XCTAssertTrue(model.toasts.current?.text.contains("Microphone not changed") == true)
                XCTAssertEqual(
                    AudioPreferencesStore(directory: directory).restoredMicrophoneSelection(),
                    MicrophoneSelection(port: ports.first))
                XCTAssertFalse(model.isConnectPending)
            }
        }

        @MainActor
        func testReorderedMenuStillSavesTheChosenPortWhenTheNamesMatch() throws {
            let ports = Ports()
            let (model, directory) = try screen(ports)
            model.microphoneInputTapped()
            let second = try XCTUnwrap(model.inputChoicesDialog?.first { $0.selection.portUID == ports.second.uid })
            ports.list = [ports.phone, ports.second, ports.first]
            model.chooseMicrophone(second)
            XCTAssertEqual(AudioPreferencesStore(directory: directory).restoredMicrophoneSelection(), second.selection)
            XCTAssertNil(model.toasts.current)
            XCTAssertFalse(model.isConnectPending)
        }

        @MainActor
        func testHiddenBluetoothAndBuiltInMenuChoicesRemainSelectable() throws {
            let ports = Ports()
            let (model, directory) = try screen(ports)
            model.microphoneInputTapped()
            let second = try XCTUnwrap(model.inputChoicesDialog?.first { $0.selection.portUID == ports.second.uid })
            ports.bluetoothVisible = false
            ports.list = []
            model.chooseMicrophone(second)
            XCTAssertEqual(AudioPreferencesStore(directory: directory).restoredMicrophoneSelection(), second.selection)
            model.microphoneInputTapped()
            let phone = try XCTUnwrap(model.inputChoicesDialog?.first { $0.selection.kind == .builtIn })
            model.chooseMicrophone(phone)
            XCTAssertEqual(AudioPreferencesStore(directory: directory).restoredMicrophoneSelection(), .builtIn)
            XCTAssertFalse(model.isConnectPending)
        }

        @MainActor
        func testOnlyThePinnedInputResolvesTheReconnectWarning() throws {
            let ports = Ports()
            let (model, _) = try screen(ports)
            ports.list = [ports.phone]
            model.connectTapped()
            let warning = MicrophoneRouteProblem.unavailable.detail
            XCTAssertEqual(model.render.statusText, warning)
            ports.bluetoothVisible = false
            ports.list = [ports.phone]
            XCTAssertEqual(model.render.statusText, warning)
            ports.bluetoothVisible = true
            ports.list = [ports.phone, ports.second]
            XCTAssertEqual(model.render.statusText, warning)
            ports.list = [ports.phone, ports.first, ports.first]
            XCTAssertEqual(model.render.statusText, warning)
            ports.list = [ports.phone, ports.second, ports.first]
            XCTAssertEqual(model.render.statusTitle, Strings.statusReady)
            XCTAssertTrue(model.render.connectEnabled)
            XCTAssertFalse(model.isConnectPending)
        }

        @MainActor
        func testListeningOnlyClearsTheMicWarningWithoutConnecting() throws {
            let ports = Ports()
            let (model, _) = try screen(ports)
            ports.list = [ports.phone]
            XCTAssertEqual(model.connectSavedForVoice(), MicrophoneRouteProblem.unavailable.detail)
            model.changeMicrophone(false)
            XCTAssertEqual(model.render.statusTitle, Strings.statusReady)
            XCTAssertTrue(model.render.inputButtonLabel.hasSuffix(Strings.unavailableSuffix))
            XCTAssertFalse(model.isConnectPending)
            model.changeMicrophone(true)
            model.connectTapped()
            XCTAssertEqual(model.render.statusText, MicrophoneRouteProblem.unavailable.detail)
        }
    }
#endif
