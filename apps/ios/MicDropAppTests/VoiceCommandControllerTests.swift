import AppIntents
import Foundation
import MicDropCore
import XCTest

@testable import MicDrop

@MainActor
final class VoiceCommandControllerTests: XCTestCase {
    @MainActor
    private final class Harness {
        var session = SessionView()
        var microphone = MicrophoneView()
        var preferences = AudioPreferences()
        var savedLink: String? = "micdrop-pair://saved"
        var connectPending = false
        var screenResumed = true
        var connectFailure: String?
        var actions: [String] = []

        func makeController() -> VoiceCommandController {
            VoiceCommandController(
                dependencies: VoiceCommandController.Dependencies(
                    expireDeadlines: { self.actions.append("expire") },
                    sessionView: { self.session },
                    microphoneView: { self.microphone },
                    loadPreferences: { self.preferences },
                    updatePreferences: { change in
                        self.preferences = change(self.preferences)
                        self.actions.append(
                            "prefs(out=\(self.preferences.outputEnabled),mic=\(self.preferences.microphoneEnabled))")
                    },
                    awaitSavedConnection: {
                        self.actions.append("awaitSaved")
                        return self.savedLink
                    },
                    hasSavedConnection: { self.savedLink != nil },
                    isConnectPending: { self.connectPending },
                    isScreenResumed: { self.screenResumed },
                    connectSaved: {
                        self.actions.append("connectSaved")
                        return self.connectFailure
                    },
                    resumePlayback: { self.actions.append("resumePlayback") },
                    resumeDuplex: { self.actions.append("resumeDuplex") },
                    pausePlayback: { self.actions.append("pausePlayback") },
                    stop: { self.actions.append("stop") },
                    setMicrophoneMuted: { muted in
                        self.actions.append("micMuted(\(muted))")
                        self.microphone.muted = muted
                    },
                    setPlaybackOutputEnabled: { enabled in
                        self.actions.append("playbackOut(\(enabled))")
                        self.session.outputEnabled = enabled
                    },
                    setMicrophoneOutputEnabled: { enabled in
                        self.actions.append("micOut(\(enabled))")
                        self.microphone.session.outputEnabled = enabled
                    },
                    refreshUI: { self.actions.append("refresh") },
                    foregroundWaitDeadlineNs: 100_000_000,
                    pollIntervalNs: 10_000_000))
        }
    }

    func testConnectAwaitsSavedStoreAndTriggersConnectSaved() async {
        let harness = Harness()
        let controller = harness.makeController()

        let outcome = await controller.perform(.connect)
        XCTAssertTrue(outcome.performed)
        XCTAssertTrue(harness.actions.contains("awaitSaved"))
        XCTAssertTrue(harness.actions.contains("connectSaved"))
    }

    func testConnectSurfacesImmediateForegroundFailure() async {
        let harness = Harness()
        harness.connectFailure = "Choose a microphone before connecting."
        let controller = harness.makeController()

        let outcome = await controller.perform(.connect)
        XCTAssertFalse(outcome.performed)
        XCTAssertEqual(outcome.message, "Choose a microphone before connecting.")
    }

    func testConnectTimesOutCleanlyWhenForegroundNeverResumes() async {
        let harness = Harness()
        harness.screenResumed = false
        let controller = harness.makeController()

        let outcome = await controller.perform(.connect)
        XCTAssertFalse(outcome.performed)
        XCTAssertFalse(harness.actions.contains("connectSaved"))
    }

    func testDeafenAndUndeafenDuplexToggleBothOutputAndMicrophone() async {
        let harness = Harness()
        harness.microphone = MicrophoneView(
            session: SessionView(phase: .playing, outputEnabled: true),
            muted: false,
            changing: false,
            mode: .duplex)
        let controller = harness.makeController()

        let deafen = await controller.perform(.deafen)
        XCTAssertTrue(deafen.performed)
        XCTAssertTrue(harness.actions.contains("micOut(false)"))
        XCTAssertTrue(harness.actions.contains("micMuted(true)"))
        XCTAssertFalse(harness.microphone.session.outputEnabled)
        XCTAssertTrue(harness.microphone.muted)

        harness.actions.removeAll()
        let undeafen = await controller.perform(.undeafen)
        XCTAssertTrue(undeafen.performed)
        XCTAssertTrue(harness.actions.contains("micOut(true)"))
        XCTAssertTrue(harness.actions.contains("micMuted(false)"))
        XCTAssertTrue(harness.microphone.session.outputEnabled)
        XCTAssertFalse(harness.microphone.muted)
    }

    func testBackgroundSafeCommandsRunEvenWhenScreenNotResumed() async {
        let harness = Harness()
        harness.screenResumed = false
        harness.session = SessionView(phase: .playing, outputEnabled: true)
        let controller = harness.makeController()

        let pause = await controller.perform(.pause)
        XCTAssertTrue(pause.performed)
        XCTAssertTrue(harness.actions.contains("pausePlayback"))

        harness.actions.removeAll()
        let stop = await controller.perform(.stop)
        XCTAssertTrue(stop.performed)
        XCTAssertTrue(harness.actions.contains("stop"))
    }

    func testIdleDeafenAndUndeafenUpdatePreferences() async {
        let harness = Harness()
        harness.preferences = AudioPreferences(outputEnabled: true, microphoneEnabled: true)
        let controller = harness.makeController()

        let deafen = await controller.perform(.deafen)
        XCTAssertTrue(deafen.performed)
        XCTAssertFalse(harness.preferences.outputEnabled)
        XCTAssertFalse(harness.preferences.microphoneEnabled)

        let undeafen = await controller.perform(.undeafen)
        XCTAssertTrue(undeafen.performed)
        XCTAssertTrue(harness.preferences.outputEnabled)
        XCTAssertTrue(harness.preferences.microphoneEnabled)
    }

    func testAppShortcutsProviderStaysWithinAppleTenShortcutLimit() {
        let shortcuts = MicDropAppShortcuts.appShortcuts
        XCTAssertEqual(shortcuts.count, 8)
        XCTAssertLessThanOrEqual(shortcuts.count, 10)
    }
}
