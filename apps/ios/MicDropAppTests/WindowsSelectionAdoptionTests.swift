// SPDX-License-Identifier: MPL-2.0
#if DEBUG
    import Foundation
    import MicDropCore
    import XCTest

    @testable import MicDrop

    final class WindowsSelectionAdoptionTests: XCTestCase {
        private typealias Fixture = PhoneControlFixture

        @MainActor
        private final class Playback: PlaybackSessionControlling {
            var view = SessionView()
            var observer: ((SessionView) -> Void)?
            var starts: [OutputSelection] = []

            func observe(_ callback: @escaping (SessionView) -> Void) -> ObservationToken {
                observer = callback
                callback(view)
                return ObservationToken {}
            }

            func connect(
                text: String, fastRecovery: Bool, baseline: OutputSnapshot?, reconnect: Bool,
                outputEnabled: Bool, outputSelection: OutputSelection
            ) throws {
                starts.append(outputSelection)
                view = SessionView(phase: .playing, outputSelection: outputSelection)
                observer?(view)
            }

            func pause() {}
            func stop() {
                view.phase = .ended
                observer?(view)
            }
            func setOutputEnabled(_ enabled: Bool) {}
            func setOutputSelection(_ selection: OutputSelection) -> Bool { false }
        }

        @MainActor
        func testWindowsInputAloneKeepsThePlaybackOutputThroughStopAndReconnect() throws {
            for output in [Fixture.wiredOutput, .fallbackSpeaker()] {
                let fixture = try Fixture(self)
                let playback = Playback()
                var deps = ScreenshotEnvironment(
                    launch: ScreenshotLaunch(scene: .diagnostics, readyFileName: nil)
                ).dependencies
                deps.settings = fixture.audio
                deps.playback = playback
                let model = MainViewModel(dependencies: deps)
                model.scenePhaseChanged(.active)
                model.chooseOutput(OutputChoice(selection: output, title: output.kind.label))
                model.connectTapped()
                let label = model.render.outputDeviceLabel
                let before = model.render.inputButtonLabel
                fixture.live.value = PhoneLiveSettings(outputEnabled: true, output: output, outputAppliesLive: true)
                let adapter = fixture.adapter()
                let snapshot = adapter.current()
                let input = try XCTUnwrap(snapshot.settings.first { $0.key == PhoneControlKeys.input })
                let usb = try XCTUnwrap(input.choices.first { $0.label.hasPrefix("USB microphone") })
                adapter.receiveOnMain(Fixture.command(1, base: snapshot.revision, [(input.key, .string(usb.value))]))
                XCTAssertEqual(adapter.acknowledgment?.status, .applied)
                playback.observer?(playback.view)
                XCTAssertEqual(model.render.inputButtonLabel, before)
                model.stopTapped()
                XCTAssertEqual(model.render.outputDeviceLabel, label)
                XCTAssertTrue(model.render.inputButtonLabel.contains(MicrophoneKind.usb.label))
                XCTAssertEqual(playback.starts, [output])
                model.connectTapped()
                XCTAssertEqual(playback.starts, [output, output])
                XCTAssertEqual(AudioPreferencesStore(directory: fixture.directory).restoredOutputSelection(), .default)
            }
        }

        @MainActor
        func testOutputOnlyDoesNotReplaceAWiredInputWithTheBuiltInMic() throws {
            let fixture = try Fixture(self)
            let store = fixture.audio
            let wired = try XCTUnwrap(MicrophoneSelection(port: Fixture.wiredPort))
            store.rememberInput(wired)
            fixture.live.value = Fixture.microphoneOnly
            fixture.route.value = [Fixture.bluetooth]
            let adapter = fixture.adapter()
            let snapshot = adapter.current()
            let output = try XCTUnwrap(snapshot.settings.first { $0.key == PhoneControlKeys.output })
            let pin = try XCTUnwrap(output.choices.first { $0.value != output.value.stringValue })
            adapter.receiveOnMain(Fixture.command(1, base: snapshot.revision, [(output.key, .string(pin.value))]))
            XCTAssertEqual(adapter.acknowledgment?.status, .applied)
            XCTAssertNil(MainViewModel.windowsSelectionAdoption(idle: false, adopted: 0, settings: store))
            let change = try XCTUnwrap(MainViewModel.windowsSelectionAdoption(idle: true, adopted: 0, settings: store))
            XCTAssertEqual(change.output, Fixture.bluetoothPin)
            XCTAssertNil(change.microphone)
        }

        @MainActor
        func testNewerLocalChoiceWinsWhileTheOtherWindowsEditIsStillPending() throws {
            let store = try Fixture(self).audio
            let usb = try XCTUnwrap(MicrophoneSelection(port: Fixture.usbPort))
            try store.saveForNextConnection(.init(input: usb, output: Fixture.bluetoothPin))
            try store.saveForNextConnection(.init(input: usb))
            store.rememberOutput(.fallbackSpeaker())
            let change = try XCTUnwrap(MainViewModel.windowsSelectionAdoption(idle: true, adopted: 0, settings: store))
            XCTAssertNil(change.output)
            XCTAssertEqual(change.microphone, usb)
            let previous = change.generation
            try store.saveForNextConnection(.init(output: Fixture.bluetoothPin))
            try store.saveForNextConnection(.init(input: .builtIn))
            store.rememberInput(try XCTUnwrap(MicrophoneSelection(port: Fixture.wiredPort)))
            let next = try XCTUnwrap(
                MainViewModel.windowsSelectionAdoption(idle: true, adopted: previous, settings: store))
            XCTAssertEqual(next.output, Fixture.bluetoothPin)
            XCTAssertNil(next.microphone)
        }

        @MainActor
        func testFailedSecondWriteCannotAddAnOutputToAnEarlierMicEdit() throws {
            let fixture = try Fixture(self)
            let store = fixture.audio
            try store.saveForNextConnection(.init(input: .builtIn))
            let url = fixture.directory.appendingPathComponent(AudioPreferences.fileName)
            try FileManager.default.removeItem(at: url)
            try FileManager.default.createDirectory(at: url, withIntermediateDirectories: false)
            XCTAssertThrowsError(try store.saveForNextConnection(.init(output: Fixture.bluetoothPin)))
            let change = try XCTUnwrap(MainViewModel.windowsSelectionAdoption(idle: true, adopted: 0, settings: store))
            XCTAssertEqual(change.generation, 1)
            XCTAssertNil(change.output)
            XCTAssertEqual(change.microphone, .builtIn)
        }
    }
#endif
