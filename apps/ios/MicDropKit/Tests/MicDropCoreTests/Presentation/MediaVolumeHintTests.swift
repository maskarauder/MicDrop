// SPDX-License-Identifier: MPL-2.0

import XCTest

@testable import MicDropCore

final class MediaVolumeHintTests: XCTestCase {
    private let hint = "Media volume is at zero. Press Volume Up on your phone."

    func testSliderNameFollowsTheVolumeStreamWithoutRepeatingItsValue() {
        var input = PresentationFixtures.idle { $0.volumePercent = 0 }
        input.mic = PresentationFixtures.mic(.playing, mode: .duplex, input: PresentationFixtures.scoInput)
        XCTAssertEqual(ControlsDeriver.derive(input).volumeAccessibilityLabel, "Headset voice volume")
        input.volumePercent = 74
        XCTAssertEqual(ControlsDeriver.derive(input).volumeAccessibilityLabel, "Headset voice volume")

        input.mic = PresentationFixtures.mic(.playing, mode: .duplex, input: PresentationFixtures.wiredInput)
        XCTAssertEqual(ControlsDeriver.derive(input).volumeAccessibilityLabel, "Media volume")
        input.volumePercent = nil
        let unavailable = ControlsDeriver.derive(input)
        XCTAssertFalse(unavailable.volumeEnabled)
        XCTAssertEqual(unavailable.volumeAccessibilityLabel, "Playback volume")
    }

    func testZeroVolumeExplainsSilentPlaybackWithoutChangingTheListenChoice() {
        var input = PresentationFixtures.idle()
        input.session = PresentationFixtures.session(.playing, networkStatus: "Network: Wi-Fi")
        let connected = PresentationFixtures.destination + "\nNetwork: Wi-Fi"
        for level: Int? in [nil, 0, 1, 75, 0, nil] {
            input.volumePercent = level
            let card = ControlsDeriver.derive(input)
            XCTAssertEqual(card.statusTitle, "Connected")
            XCTAssertEqual(card.statusTone, .connected)
            XCTAssertEqual(card.quickListenLabel, "Listen · On")
            XCTAssertEqual(card.volumeLabel, level.map { "Media volume · \($0)%" } ?? "Playback volume")
            XCTAssertEqual(card.statusText, level == 0 ? connected + "\n" + hint : connected)
        }
    }

    func testOnlyDuplexWithIndependentMediaPlaybackGetsTheHint() {
        var input = PresentationFixtures.idle { $0.volumePercent = 0 }
        input.mic = PresentationFixtures.mic(.playing)
        XCTAssertFalse(ControlsDeriver.derive(input).statusText.contains(hint))
        input.mic = PresentationFixtures.mic(.playing, mode: .duplex, input: PresentationFixtures.scoInput)
        let headset = ControlsDeriver.derive(input)
        XCTAssertEqual(headset.volumeLabel, "Headset voice volume · 0%")
        XCTAssertFalse(headset.statusText.contains(hint))
        input.mic = PresentationFixtures.mic(.playing, mode: .duplex, input: PresentationFixtures.wiredInput)
        input.mic.session.hostMuted = true
        XCTAssertEqual(
            ControlsDeriver.derive(input).statusText,
            PresentationFixtures.destination + "\n" + hint + "\nMuted by computer")
        input.mic.session.hostDeafened = true
        XCTAssertFalse(ControlsDeriver.derive(input).statusText.contains(hint))
    }

    func testComputerDeafenNamesTheDesktopActionAndFollowsLivePlayback() {
        var input = PresentationFixtures.idle { $0.volumePercent = 0 }
        let action = "To hear the computer, select this phone in the desktop app and click Undeafen."
        input.session = PresentationFixtures.session(.playing)
        input.session.hostDeafened = true
        let card = ControlsDeriver.derive(input)
        XCTAssertEqual(card.quickListenLabel, "Listen · On")
        XCTAssertEqual(card.statusText, PresentationFixtures.destination + "\nDeafened by computer\n" + action)
        XCTAssertFalse(card.diagnosticsText.contains(action))
        input.session.hostDeafened = false
        XCTAssertEqual(ControlsDeriver.derive(input).statusText, PresentationFixtures.destination + "\n" + hint)

        input.mic = PresentationFixtures.mic(.playing, mode: .duplex)
        input.mic.session.hostMuted = true
        input.mic.session.hostDeafened = true
        XCTAssertTrue(ControlsDeriver.derive(input).statusText.hasSuffix("Muted and deafened by computer\n" + action))
        input.mic.session.hostDeafened = false
        XCTAssertFalse(ControlsDeriver.derive(input).statusText.contains(action))
        input.mic = PresentationFixtures.mic(.playing)
        input.mic.session.hostDeafened = true
        XCTAssertFalse(ControlsDeriver.derive(input).statusText.contains(action))
    }

    func testUndeafenHintWaitsForLocalPlaybackToBeReady() {
        var input = PresentationFixtures.idle()
        func check() { XCTAssertFalse(ControlsDeriver.derive(input).statusText.contains("Undeafen")) }
        for phase in [
            SessionPhase.idle, .connecting, .switching, .recovering, .routeRecovering, .pausing, .paused,
            .interrupted, .stopping, .ended,
        ] {
            input.session = PresentationFixtures.session(phase)
            input.session.hostDeafened = true
            check()
        }
        input.session = PresentationFixtures.session(.playing, outputPause: .bluetooth)
        input.session.hostDeafened = true
        check()
        input.session.outputPause = nil
        input.session.networkHeld = true
        check()
        input.session.networkHeld = false
        input.session.outputEnabled = false
        check()
        input.session.outputEnabled = true
        input.idleMessage = "Choose an output."
        check()
        input.idleMessage = nil
        input.pendingInputChoice = true
        check()
        input.pendingInputChoice = false
        input.playbackAvailable = false
        check()
    }

    func testVolumeNeverCompetesWithAPauseOrSetupProblem() {
        var input = PresentationFixtures.idle { $0.volumePercent = 0 }
        for phase in [
            SessionPhase.idle, .connecting, .switching, .recovering, .routeRecovering, .pausing, .paused,
            .interrupted, .stopping, .ended,
        ] {
            input.session = PresentationFixtures.session(phase)
            XCTAssertFalse(ControlsDeriver.derive(input).statusText.contains(hint))
        }
        input.session = PresentationFixtures.session(.playing, outputPause: .bluetooth)
        XCTAssertFalse(ControlsDeriver.derive(input).statusText.contains(hint))
        input.session.outputPause = nil
        input.session.networkHeld = true
        XCTAssertFalse(ControlsDeriver.derive(input).statusText.contains(hint))
        input.session.networkHeld = false
        input.session.outputEnabled = false
        XCTAssertFalse(ControlsDeriver.derive(input).statusText.contains(hint))
        input.session.outputEnabled = true
        input.idleMessage = "Choose an output."
        XCTAssertFalse(ControlsDeriver.derive(input).statusText.contains(hint))
        input.idleMessage = nil
        input.pendingInputChoice = true
        XCTAssertFalse(ControlsDeriver.derive(input).statusText.contains(hint))
        input.pendingInputChoice = false
        input.playbackAvailable = false
        XCTAssertFalse(ControlsDeriver.derive(input).statusText.contains(hint))
    }
}
