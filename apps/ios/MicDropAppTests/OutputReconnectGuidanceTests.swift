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
        private final class Duplex: MicrophoneSessionControlling {
            var view: MicrophoneView
            var switched: [MicrophoneSelection] = []
            var observer: ((MicrophoneView) -> Void)?

            init(output: OutputSelection) {
                view = MicrophoneView(
                    session: SessionView(phase: .playing, outputSelection: output), muted: false, mode: .duplex,
                    input: MicrophoneSelection(kind: .sco, portUID: "headset"))
            }

            func observe(_ observer: @escaping (MicrophoneView) -> Void) -> ObservationToken {
                self.observer = observer
                observer(view)
                return ObservationToken {}
            }

            func connect(
                text: String, mode: StreamMode, input: MicrophoneSelection, outputEnabled: Bool,
                fastRecovery: Bool, outputSelection: OutputSelection
            ) throws { XCTFail("A microphone choice must not start another Connect") }

            func resume() { XCTFail() }
            func expirePauseIfNeeded() -> Bool { false }
            func stop() { XCTFail() }
            func setMuted(_ muted: Bool) { XCTFail() }
            func setOutputEnabled(_ enabled: Bool) { XCTFail() }
            func setOutputSelection(_ selection: OutputSelection) -> Bool {
                view.session.outputSelection = selection
                observer?(view)
                return true
            }
            func inputActionToken() -> String? { "headset" }
            func switchInput(_ selection: MicrophoneSelection, expectedToken: String) -> Bool {
                XCTAssertEqual(expectedToken, "headset")
                switched.append(selection)
                return true
            }
        }

        @MainActor
        private func headsetScreen(_ mic: Duplex, routes: Routes, saved: OutputKind) -> MainViewModel {
            var deps = ScreenshotEnvironment(
                launch: ScreenshotLaunch(scene: .connectedOutput, readyFileName: nil)
            ).dependencies
            deps.microphone = mic
            deps.outputs = routes
            deps.settings.update {
                var next = $0
                next.preferredInputKind = .sco
                next.preferredOutputKind = saved
                return next
            }
            let model = MainViewModel(dependencies: deps)
            model.scenePhaseChanged(.active)
            return model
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
        func testFailedResumeOutputWarningRetiresOnlyAfterTheRouteIsResolved() throws {
            for chooseAnother in [false, true] {
                let routes = Routes()
                let original = routes.devices
                let pin = try XCTUnwrap(routes.choices().first { $0.selection.explicit }?.selection)
                let mic = Duplex(output: pin)
                mic.view.input = .builtIn
                mic.view.session.phase = .paused
                var deps = ScreenshotEnvironment(
                    launch: ScreenshotLaunch(scene: .microphone, readyFileName: nil)
                ).dependencies
                deps.microphone = mic
                deps.outputs = routes
                deps.subscribeAudioEvents = { callback in
                    routes.notify = callback
                    return ObservationToken {}
                }
                deps.settings.update { _ in AudioPreferences(microphoneEnabled: true, preferredOutputKind: .wired) }
                let model = MainViewModel(dependencies: deps, toasts: ToastCenter(announce: { _ in }))
                model.scenePhaseChanged(.active)
                if !chooseAnother { routes.devices = [] }
                mic.view.session = SessionView(
                    phase: .ended, message: Strings.outputReselect, failureId: "first", outputSelection: pin)
                mic.observer?(mic.view)
                model.derive()
                XCTAssertEqual(model.render.statusText, Strings.outputReselect)
                routes.devices = [RouteOutput(portType: RouteOutput.PortType.headphones, uid: "other")]
                XCTAssertEqual(model.render.statusText, Strings.outputReselect)
                if chooseAnother {
                    model.chooseOutput(try XCTUnwrap(routes.choices().first { $0.selection.explicit }))
                } else {
                    routes.devices = original
                }
                mic.observer?(mic.view)
                XCTAssertFalse(model.render.outputDeviceLabel.hasSuffix(Strings.unavailableSuffix))
                XCTAssertEqual(model.render.statusTitle, Strings.statusReady)
                XCTAssertFalse(model.render.statusText.contains(Strings.outputReselect))
                XCTAssertTrue(model.render.diagnosticsText.contains(Strings.outputReselect))
                XCTAssertTrue(model.render.connectEnabled)

                // A fresh failure must be shown even if the route came back before the first render.
                mic.view.session.failureId = "next"
                mic.observer?(mic.view)
                model.derive()
                XCTAssertEqual(model.render.statusText, Strings.outputReselect)
                mic.view.session.message = "Unrelated failure"
                mic.view.session.failureId = "unrelated"
                mic.observer?(mic.view)
                routes.devices = []
                routes.devices = original
                XCTAssertEqual(model.render.statusText, "Unrelated failure")
            }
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

        @MainActor
        func testOnlyTheBuiltInMicCanUseTheSavedSpeakerWhileTheHeadsetOwnsTheRoute() throws {
            let routes = Routes()
            routes.devices = [RouteOutput(portType: RouteOutput.PortType.bluetoothHFP, uid: "headset")]
            let speaker = OutputSelection.restored(.phone)
            XCTAssertNil(routes.refresh(speaker))
            for saved in [OutputKind.phone, .default] {
                let mic = Duplex(output: speaker)
                let model = headsetScreen(mic, routes: routes, saved: saved)
                let expected =
                    saved == .phone
                    ? Strings.nextMediaOutput("iPhone speaker (with built-in mic)") : Strings.chooseOutput
                XCTAssertEqual(model.render.outputDeviceLabel, expected)
                for kind in [MicrophoneKind.wired, .usb] {
                    let input = MicrophoneSelection(kind: kind, portUID: "external")
                    model.chooseMicrophone(MicrophoneChoice(selection: input, title: kind.label))
                    XCTAssertTrue(mic.switched.isEmpty)
                    XCTAssertEqual(model.render.statusText, Strings.outputReselect)
                }
                model.microphoneInputTapped()
                let builtIn = try XCTUnwrap(model.inputChoicesDialog?.first { $0.selection.kind == .builtIn })
                model.chooseMicrophone(builtIn)
                XCTAssertEqual(mic.switched, saved == .phone ? [.builtIn] : [])
                XCTAssertEqual(mic.view.session.outputSelection, speaker)
            }
        }

        @MainActor
        func testMutedDuplexStillUsesItsOwnOutputPlanWhilePausedOrInterrupted() {
            // Local Mute saved playback-only for the next Connect. Resume remains duplex.
            let prefs = AudioPreferences(preferredInputKind: .usb, preferredOutputKind: .phone)
            XCTAssertEqual(prefs.connectionMode, .playback)
            let headset = MicrophoneSelection(kind: .sco, portUID: "headset")
            for phase in [SessionPhase.paused, .interrupted] {
                var mic = MicrophoneView(session: SessionView(phase: phase), muted: true, mode: .duplex, input: headset)
                let current = OutputChoices.inactivePinContext(input: nil, microphone: mic, preferences: prefs)
                XCTAssertEqual(current.input, .sco)
                XCTAssertFalse(OutputChoices.speakerPinnable(context: current))
                let switching = OutputChoices.inactivePinContext(input: .builtIn, microphone: mic, preferences: prefs)
                XCTAssertEqual(switching.plan?.streamMode, .duplex)
                XCTAssertTrue(OutputChoices.speakerPinnable(context: switching))
                mic.input = .builtIn
                let resuming = OutputChoices.inactivePinContext(input: nil, microphone: mic, preferences: prefs)
                XCTAssertEqual(resuming, switching)
                for kind in [MicrophoneKind.wired, .usb] {
                    let external = MicrophoneSelection(kind: kind, portUID: "external")
                    let context = OutputChoices.inactivePinContext(input: external, microphone: mic, preferences: prefs)
                    XCTAssertFalse(OutputChoices.speakerPinnable(context: context))
                }
            }
            let ended = MicrophoneView(session: SessionView(phase: .ended), mode: .duplex, input: .builtIn)
            let idle = OutputChoices.inactivePinContext(input: nil, microphone: ended, preferences: prefs)
            XCTAssertEqual(idle.input, .usb)
            XCTAssertEqual(idle.plan?.streamMode, .playback)
            XCTAssertFalse(OutputChoices.speakerPinnable(context: idle))
            let micOnly = MicrophoneView(session: SessionView(phase: .playing), mode: .microphone, input: .builtIn)
            XCTAssertEqual(OutputChoices.inactivePinContext(input: nil, microphone: micOnly, preferences: prefs), idle)
        }

        @MainActor
        func testAnOldTemporarySpeakerNeedsANewChoiceWhenLeavingTheHeadset() throws {
            let routes = Routes()
            routes.devices = [RouteOutput(portType: RouteOutput.PortType.builtInSpeaker, uid: "phone")]
            let mic = Duplex(output: .fallbackSpeaker())
            let model = headsetScreen(mic, routes: routes, saved: .default)
            XCTAssertEqual(model.render.outputDeviceLabel, Strings.chooseOutput)
            model.microphoneInputTapped()
            let builtIn = try XCTUnwrap(model.inputChoicesDialog?.first { $0.selection.kind == .builtIn })
            model.chooseMicrophone(builtIn)
            XCTAssertTrue(mic.switched.isEmpty)
            XCTAssertTrue(model.render.statusText.contains(OutputKind.default.label))
            XCTAssertEqual(model.render.outputDeviceLabel, Strings.chooseOutput)
            model.outputDeviceTapped()
            model.chooseOutput(try XCTUnwrap(model.outputChoicesDialog?.first { !$0.selection.explicit }))
            XCTAssertEqual(model.render.outputDeviceLabel, Strings.nextMediaOutput(OutputKind.default.label))
            XCTAssertFalse(model.render.statusText.contains("earlier speaker choice"))
            model.chooseMicrophone(builtIn)
            XCTAssertEqual(mic.switched, [.builtIn])
            XCTAssertEqual(mic.view.session.outputSelection, .default)
        }
    }
#endif
