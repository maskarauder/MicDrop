// SPDX-License-Identifier: MPL-2.0
import MicDropCore
import XCTest

final class MicrophoneIndicatorTests: XCTestCase {
    func testSelectionAndPendingSetupNeverClaimTheMicrophoneIsOn() {
        var input = PresentationFixtures.idle { $0.prefs.microphoneEnabled = true }
        for phase in [SessionPhase.idle, .ended] {
            input.mic.session.phase = phase
            input.showingMicrophone = phase == .ended
            let ready = ControlsDeriver.derive(input)
            XCTAssertTrue(ready.micChecked)
            XCTAssertTrue(ready.micToggleEnabled)
            XCTAssertEqual(ready.quickMicLabel, "Mic · Selected")
            XCTAssertEqual(ready.microphoneStateText, "Microphone selected for the next connection")
            XCTAssertTrue(ready.microphoneSummary.hasPrefix(ready.microphoneStateText + " · "))
            XCTAssertFalse(ready.quickMicActive)
        }
        for pending in [\ControlsInput.pendingMicrophone, \.pairingIntentPending, \.pendingConnect] {
            var waiting = input
            waiting[keyPath: pending] = true
            let r = ControlsDeriver.derive(waiting)
            XCTAssertTrue(r.micChecked)
            XCTAssertFalse(r.micToggleEnabled)
            XCTAssertFalse(r.quickMicActive)
            XCTAssertEqual(r.quickMicLabel, "Mic · Pending")
            XCTAssertEqual(r.microphoneStateText, "Microphone setup pending")
        }
        input.session.phase = .paused
        let playback = ControlsDeriver.derive(input)
        XCTAssertFalse(playback.micChecked)
        XCTAssertEqual(playback.quickMicLabel, "Mic · Off")
        XCTAssertEqual(playback.microphoneStateText, "Microphone off")
    }

    func testStartingKeepsMuteAvailableAndOnlyLiveMicLightsUp() {
        for mode in [StreamMode.microphone, .duplex] {
            var input = PresentationFixtures.idle()
            input.mic = PresentationFixtures.mic(.connecting, mode: mode, changing: true)
            let starting = ControlsDeriver.derive(input)
            XCTAssertTrue(starting.micToggleEnabled)
            XCTAssertFalse(starting.quickMicActive)
            XCTAssertEqual(starting.quickMicLabel, "Mic · Starting")
            XCTAssertEqual(starting.microphoneStateText, "Microphone starting")
            input.mic.session.phase = .playing
            XCTAssertFalse(ControlsDeriver.derive(input).quickMicActive)
            input.mic.changing = false
            let live = ControlsDeriver.derive(input)
            XCTAssertTrue(live.quickMicActive)
            XCTAssertEqual(live.quickMicLabel, "Mic · On")
            XCTAssertEqual(live.microphoneStateText, "Microphone on")
            input.mic.session.networkHeld = true
            XCTAssertEqual(ControlsDeriver.derive(input).microphoneStateText, "Microphone paused")
            input.mic.muted = true
            XCTAssertEqual(ControlsDeriver.derive(input).microphoneStateText, "Microphone muted")
        }
    }
}
