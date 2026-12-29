// SPDX-License-Identifier: MPL-2.0
#if DEBUG
    import MicDropCore
    import XCTest

    @testable import MicDrop

    final class OutputReconnectGuidanceTests: XCTestCase {
        @MainActor
        private final class Routes: OutputRouteProviding {
            var notify: (@MainActor (MainViewAudioEvent) -> Void)?
            var devices = [RouteOutput(portType: RouteOutput.PortType.headphones, uid: "original")] {
                didSet { notify?(.routeChanged(oldDeviceUnavailable: devices.isEmpty)) }
            }

            func choices() -> [OutputChoice] {
                OutputChoice.list(route: devices.map { ($0, "") }, speakerPinnable: false)
            }

            func refresh(_ selection: OutputSelection) -> OutputSelection? {
                selection.refresh(devices, speakerPinnable: false)
            }

            func available(_ selection: OutputSelection) -> Bool {
                selection.available(in: devices, speakerPinnable: false)
            }
        }

        @MainActor
        private func screen(
            _ routes: Routes, pin: Bool = true, configure: (inout AudioPreferences) -> Void = { _ in }
        ) throws -> MainViewModel {
            var deps = ScreenshotEnvironment(
                launch: ScreenshotLaunch(scene: .microphone, readyFileName: nil)
            ).dependencies
            deps.outputs = routes
            deps.subscribeAudioEvents = { callback in
                routes.notify = callback
                return ObservationToken {}
            }
            deps.settings.update {
                var next = $0
                // The screenshot store doesn't persist the kind when a device is picked.
                if pin { next.preferredOutputKind = .wired }
                configure(&next)
                return next
            }
            let model = MainViewModel(dependencies: deps)
            model.scenePhaseChanged(.active)
            if pin {
                model.chooseOutput(try XCTUnwrap(routes.choices().first { $0.selection.explicit }))
            }
            return model
        }

        @MainActor
        func testReconnectWarningRetiresOnlyWhenTheSameHeadphonesReturn() throws {
            let routes = Routes()
            let original = routes.devices
            let model = try screen(routes)
            model.changeMicrophone(false)
            routes.devices = []
            model.connectTapped()
            XCTAssertEqual(model.render.statusText, Strings.outputReselect)
            routes.devices = [RouteOutput(portType: RouteOutput.PortType.headphones, uid: "other")]
            XCTAssertEqual(model.render.statusText, Strings.outputReselect)
            XCTAssertTrue(model.render.outputDeviceLabel.hasSuffix(Strings.unavailableSuffix))
            routes.devices = original
            XCTAssertFalse(model.render.outputDeviceLabel.hasSuffix(Strings.unavailableSuffix))
            XCTAssertEqual(model.render.statusTitle, Strings.statusReady)
            XCTAssertFalse(model.isConnectPending)
            XCTAssertTrue(model.render.connectEnabled)
            XCTAssertEqual(model.render.connectLabel, Strings.reconnect)
        }

        @MainActor
        func testMicOnlyBypassesTheWarningButSilentPlaybackStillRequiresThePin() throws {
            let routes = Routes()
            let model = try screen(routes)
            routes.devices = []
            XCTAssertEqual(model.connectSavedForVoice(), Strings.outputReselect)
            model.changeMicrophone(false)
            model.changeOutput(false)
            XCTAssertEqual(model.render.statusText, Strings.outputReselect)
            model.changeMicrophone(true)
            XCTAssertEqual(model.render.statusTitle, Strings.statusReady)
            XCTAssertTrue(model.render.outputDeviceLabel.hasSuffix(Strings.unavailableSuffix))
            XCTAssertTrue(model.render.connectEnabled)
            XCTAssertFalse(model.isConnectPending)
            model.changeOutput(true)
            model.connectTapped()
            XCTAssertEqual(model.render.statusText, Strings.outputReselect)
        }

        @MainActor
        func testAvailableDefaultDoesNotResolveMissingPinsOrAnInputError() throws {
            let routes = Routes()
            let model = try screen(routes, pin: false) {
                $0.preferredOutputKind = .wired
                $0.preferredInputKind = .wired
            }
            model.connectTapped()
            routes.devices = []
            XCTAssertTrue(model.render.outputNeedsSelection)
            XCTAssertEqual(model.render.statusText, Strings.outputReselect)
            model.changeOutput(false)
            model.connectTapped()
            routes.devices = [RouteOutput(portType: RouteOutput.PortType.headphones, uid: "other")]
            XCTAssertEqual(model.render.statusText, Strings.microphoneReselect)
        }

        @MainActor
        func testFailedNewChoiceStillWarnsWhenPreviousOutputIsAvailable() throws {
            let routes = Routes()
            let model = try screen(routes, pin: false)
            model.outputDeviceTapped()
            let wired = try XCTUnwrap(model.outputChoicesDialog?.first { $0.selection.explicit })
            routes.devices = []
            model.chooseOutput(wired)
            model.changeOutput(false)
            XCTAssertEqual(model.render.statusText, Strings.outputReselect)
        }
    }
#endif
