#if DEBUG
    import MicDropCore
    import XCTest

    @testable import MicDrop

    final class ScreenshotFixtureTests: XCTestCase {
        func testParseArgumentsAndEnvironment() {
            XCTAssertNil(ScreenshotLaunch.parse(arguments: ["MicDrop"], environment: [:]))
            XCTAssertNil(
                ScreenshotLaunch.parse(
                    arguments: ["MicDrop", "--micdrop-screenshot-scene", "unknown"],
                    environment: [:]))

            let fromArgs = ScreenshotLaunch.parse(
                arguments: [
                    "MicDrop",
                    "--micdrop-screenshot-scene", "connected_output",
                    "--micdrop-screenshot-ready", "/tmp/nested/ready.txt",
                ],
                environment: [:])
            XCTAssertEqual(
                fromArgs,
                ScreenshotLaunch(scene: .connectedOutput, readyFileName: "ready.txt"))

            let fromEnv = ScreenshotLaunch.parse(
                arguments: ["MicDrop"],
                environment: [
                    "MICDROP_SCREENSHOT_SCENE": "diagnostics",
                    "MICDROP_SCREENSHOT_READY": "diag-ready.txt",
                ])
            XCTAssertEqual(
                fromEnv,
                ScreenshotLaunch(scene: .diagnostics, readyFileName: "diag-ready.txt"))
        }

        @MainActor
        func testAllScreenshotScenesDeriveExpectedStates() {
            let connection = ScreenshotEnvironment(
                launch: ScreenshotLaunch(scene: .connection, readyFileName: nil),
                revision: "abcdef123456",
                versionName: "0.1.0")
            connection.activateIfNeeded()
            XCTAssertEqual(connection.mainViewModel.render.statusTitle, Strings.statusReady)
            XCTAssertEqual(connection.mainViewModel.render.statusTone, .ready)
            let setup = connection.mainViewModel.render
            XCTAssertEqual(setup.statusText, Strings.statusNotPaired)
            XCTAssertTrue(setup.savedMessage.isEmpty)
            XCTAssertEqual(setup.connectionSummary, Strings.statusNotPaired)
            XCTAssertFalse(setup.savedPaired)
            XCTAssertEqual(setup.connectLabel, Strings.connect)
            XCTAssertFalse(setup.connectEnabled)
            XCTAssertFalse(setup.addressVisible)
            XCTAssertTrue(setup.scanEnabled)
            XCTAssertTrue(setup.emphasizeScanAction)
            XCTAssertEqual(setup.quickListenLabel, Strings.quickListenOn)
            XCTAssertEqual(setup.quickMicLabel, Strings.quickMicOff)
            XCTAssertFalse(setup.micChecked)
            XCTAssertTrue(setup.discoveryRows.isEmpty)

            let connected = ScreenshotEnvironment(
                launch: ScreenshotLaunch(scene: .connectedOutput, readyFileName: nil),
                revision: "abcdef123456",
                versionName: "0.1.0")
            connected.activateIfNeeded()
            XCTAssertEqual(connected.mainViewModel.render.statusTitle, Strings.statusConnected)
            XCTAssertEqual(connected.mainViewModel.render.statusTone, .connected)
            XCTAssertTrue(connected.mainViewModel.render.statusText.contains("Computer: 192.168.1.42:8443"))
            XCTAssertTrue(connected.mainViewModel.render.statusText.contains("Network: Wi-Fi"))
            XCTAssertTrue(connected.mainViewModel.render.savedPaired)
            XCTAssertEqual(connected.mainViewModel.render.quickListenLabel, Strings.quickListenOn)
            XCTAssertEqual(connected.mainViewModel.render.quickMicLabel, Strings.quickMicOn)
            XCTAssertTrue(connected.mainViewModel.render.outputChecked)
            XCTAssertEqual(connected.mainViewModel.render.volumeLabel, "Media volume · 75%")
            XCTAssertTrue(connected.mainViewModel.render.stopEnabled)

            let microphone = ScreenshotEnvironment(
                launch: ScreenshotLaunch(scene: .microphone, readyFileName: nil),
                revision: "abcdef123456",
                versionName: "0.1.0")
            microphone.activateIfNeeded()
            XCTAssertEqual(microphone.mainViewModel.render.statusTitle, Strings.statusReady)
            XCTAssertEqual(microphone.mainViewModel.render.statusTone, .ready)
            XCTAssertTrue(microphone.mainViewModel.render.micChecked)
            XCTAssertEqual(microphone.mainViewModel.render.quickMicLabel, Strings.quickMicSelected)
            XCTAssertFalse(microphone.mainViewModel.render.quickMicActive)
            XCTAssertEqual(
                microphone.mainViewModel.render.inputButtonLabel,
                Strings.selectedMicrophone(MicrophoneChoice.builtInTitle))
            XCTAssertTrue(microphone.mainViewModel.render.echoChecked)
            XCTAssertTrue(microphone.mainViewModel.render.noiseChecked)

            let diagnostics = ScreenshotEnvironment(
                launch: ScreenshotLaunch(scene: .diagnostics, readyFileName: nil),
                revision: "abcdef123456",
                versionName: "0.1.0")
            diagnostics.activateIfNeeded()
            XCTAssertEqual(diagnostics.mainViewModel.render.statusTitle, Strings.statusLocalTest)
            XCTAssertEqual(diagnostics.mainViewModel.render.statusTone, .ready)
            XCTAssertEqual(diagnostics.mainViewModel.render.statusText, Strings.statusProbeRunning)
            XCTAssertTrue(diagnostics.mainViewModel.render.clickVisible)
            XCTAssertTrue(diagnostics.mainViewModel.render.clickEnabled)
            XCTAssertTrue(diagnostics.mainViewModel.render.copyEnabled)
            XCTAssertTrue(diagnostics.mainViewModel.render.stopEnabled)
            XCTAssertTrue(
                diagnostics.mainViewModel.render.diagnosticsText.contains("Actual iOS audio route: phone speaker"))
            XCTAssertTrue(diagnostics.mainViewModel.render.diagnosticsText.contains("Reported output latency: 12.0 ms"))
            XCTAssertFalse(diagnostics.mainViewModel.render.diagnosticsText.contains("Output underruns: 0"))
            XCTAssertEqual(diagnostics.mainViewModel.render.diagnosticsSummary, "MicDrop 0.1.0 · Reports and notices")
        }
    }
#endif
