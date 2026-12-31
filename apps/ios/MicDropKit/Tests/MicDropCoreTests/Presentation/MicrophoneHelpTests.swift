// SPDX-License-Identifier: MPL-2.0
import MicDropCore
import XCTest

final class MicrophoneHelpTests: XCTestCase {
    private let microphoneOnly =
        "Switching microphones briefly reconnects the stream. "
        + "Echo reduction requires desktop audio and a microphone in the same session."

    func testMicrophoneOnlyExplainsEchoWithoutChangingProcessingPreferences() {
        let usb = MicrophoneSelection(kind: .usb, portUID: "usb-mic")
        for selection in [MicrophoneSelection.builtIn, PresentationFixtures.wiredInput, usb] {
            for echo in [false, true] {
                let card = PresentationFixtures.derive {
                    $0.prefs = AudioPreferences(
                        outputEnabled: false, microphoneEnabled: true, preferredInputKind: selection.kind,
                        echoCancellation: echo, noiseReduction: true)
                    $0.selectedMicrophone = selection
                    $0.inputChoices = nil
                }
                XCTAssertEqual(card.inputHelp, microphoneOnly + Strings.inputHelpUncheckedSuffix)
                XCTAssertEqual(card.echoChecked, echo)
                XCTAssertFalse(card.echoEnabled)
                XCTAssertTrue(card.noiseEnabled)
                XCTAssertTrue(card.noiseChecked)
            }
        }
    }

    func testRetainedModeWinsOverNextConnectionAndTemporaryMute() {
        var input = PresentationFixtures.idle {
            $0.prefs = AudioPreferences(microphoneEnabled: true, echoCancellation: true)
            $0.selectedMicrophone = PresentationFixtures.scoInput
            $0.mic = PresentationFixtures.mic(.playing, mode: .microphone, muted: true)
        }
        XCTAssertEqual(ControlsDeriver.derive(input).inputHelp, microphoneOnly)

        input.prefs.outputEnabled = false
        input.mic = PresentationFixtures.mic(.playing, mode: .duplex)
        input.mic.session.outputEnabled = false
        XCTAssertEqual(ControlsDeriver.derive(input).inputHelp, Strings.inputHelpDefault)

        input.mic = MicrophoneView()
        input.selectedMicrophone = .builtIn
        input.session = PresentationFixtures.session(.paused)
        XCTAssertEqual(ControlsDeriver.derive(input).inputHelp, Strings.inputHelpDefault)
    }

    func testBluetoothAndDuplexKeepTheirOwnGuidance() {
        var input = PresentationFixtures.idle {
            $0.prefs = AudioPreferences(outputEnabled: false, microphoneEnabled: true)
            $0.selectedMicrophone = PresentationFixtures.scoInput
        }
        XCTAssertEqual(ControlsDeriver.derive(input).inputHelp, Strings.inputHelpSCO)
        input.selectedMicrophone = PresentationFixtures.leInput
        XCTAssertEqual(ControlsDeriver.derive(input).inputHelp, Strings.inputHelpLEStereo)
        input.prefs.leStereo = false
        XCTAssertEqual(ControlsDeriver.derive(input).inputHelp, Strings.inputHelpLEMono)
        input.selectedMicrophone = .builtIn
        input.prefs.outputEnabled = true
        let duplex = ControlsDeriver.derive(input)
        XCTAssertEqual(duplex.inputHelp, Strings.inputHelpDefault)
        XCTAssertTrue(duplex.echoEnabled)
    }
}
