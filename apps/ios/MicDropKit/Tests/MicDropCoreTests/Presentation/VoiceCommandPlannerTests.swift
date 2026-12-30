import MicDropCore
import XCTest

final class VoiceCommandPlannerTests: XCTestCase {
    private func playingPlayback(outputEnabled: Bool = true) -> SessionView {
        SessionView(phase: .playing, outputEnabled: outputEnabled)
    }

    private func pausedPlayback(outputEnabled: Bool = true) -> SessionView {
        SessionView(phase: .paused, outputEnabled: outputEnabled)
    }

    private func liveDuplex(
        phase: SessionPhase = .playing,
        muted: Bool = false,
        changing: Bool = false,
        outputEnabled: Bool = true
    ) -> MicrophoneView {
        MicrophoneView(
            session: SessionView(phase: phase, outputEnabled: outputEnabled),
            muted: muted,
            changing: changing,
            mode: .duplex)
    }

    private func liveMicOnly(
        phase: SessionPhase = .playing,
        muted: Bool = false,
        changing: Bool = false
    ) -> MicrophoneView {
        MicrophoneView(
            session: SessionView(phase: phase, outputEnabled: false),
            muted: muted,
            changing: changing,
            mode: .microphone)
    }

    // MARK: - Connect & Resume

    func testConnectIdleWithSavedLinkStartsConnection() {
        let plan = VoiceCommandPlanner.plan(.connect, state: VoiceCommandState(hasSavedConnection: true))
        XCTAssertEqual(plan.effect, .connectSaved)
        XCTAssertTrue(plan.outcome.performed)
    }

    func testConnectIdleWithoutSavedLinkFailsPolitely() {
        let plan = VoiceCommandPlanner.plan(.connect, state: VoiceCommandState(hasSavedConnection: false))
        XCTAssertNil(plan.effect)
        XCTAssertFalse(plan.outcome.performed)
        XCTAssertTrue(plan.outcome.message.contains("pair"))
    }

    func testConnectAndResumePausedPlaybackResumePlayback() {
        let state = VoiceCommandState(session: pausedPlayback(), hasSavedConnection: true)
        XCTAssertEqual(VoiceCommandPlanner.plan(.connect, state: state).effect, .resumePlayback)
        XCTAssertEqual(VoiceCommandPlanner.plan(.resume, state: state).effect, .resumePlayback)
    }

    func testConnectAndResumePausedDuplexResumeDuplex() {
        let state = VoiceCommandState(microphone: liveDuplex(phase: .paused), hasSavedConnection: true)
        XCTAssertEqual(VoiceCommandPlanner.plan(.connect, state: state).effect, .resumeDuplex)
        XCTAssertEqual(VoiceCommandPlanner.plan(.resume, state: state).effect, .resumeDuplex)
    }

    func testConnectAndResumeReportTheCurrentTransitionWithoutStartingAudio() {
        let responses: [(SessionPhase, String)] = [
            (.connecting, "MicDrop is already connecting."),
            (.switching, "MicDrop is changing audio devices."),
            (.recovering, "MicDrop is restoring the connection."),
            (.routeRecovering, "MicDrop is restoring the audio device."),
            (.playing, "MicDrop is already connected."),
        ]
        for (phase, message) in responses {
            let states = [
                VoiceCommandState(session: SessionView(phase: phase)),
                VoiceCommandState(microphone: liveDuplex(phase: phase)),
                VoiceCommandState(microphone: liveMicOnly(phase: phase)),
            ]
            for state in states {
                for action in [VoiceCommandAction.connect, .resume] {
                    let plan = VoiceCommandPlanner.plan(action, state: state)
                    XCTAssertNil(plan.effect)
                    XCTAssertTrue(plan.outcome.performed)
                    XCTAssertEqual(plan.outcome.message, message)
                }
            }
        }
    }

    func testConnectWhileAlreadyPlayingIsNoOp() {
        let state = VoiceCommandState(session: playingPlayback(), hasSavedConnection: true)
        let plan = VoiceCommandPlanner.plan(.connect, state: state)
        XCTAssertNil(plan.effect)
        XCTAssertTrue(plan.outcome.performed)
        XCTAssertTrue(plan.outcome.message.contains("already connected"))
    }

    func testResumeWhileIdleConnectsSavedComputer() {
        let plan = VoiceCommandPlanner.plan(.resume, state: VoiceCommandState(hasSavedConnection: true))
        XCTAssertEqual(plan.effect, .connectSaved)
        XCTAssertTrue(plan.outcome.performed)
    }

    func testConnectWhileStoppingAsksToRetry() {
        let state = VoiceCommandState(session: SessionView(phase: .stopping), hasSavedConnection: true)
        let plan = VoiceCommandPlanner.plan(.connect, state: state)
        XCTAssertNil(plan.effect)
        XCTAssertFalse(plan.outcome.performed)
    }

    func testPendingSetupTakesPrecedenceOverSavedAndPausedConnections() {
        let states = [
            VoiceCommandState(busyConnecting: true),
            VoiceCommandState(hasSavedConnection: true, busyConnecting: true),
            VoiceCommandState(session: pausedPlayback(), busyConnecting: true),
            VoiceCommandState(microphone: liveDuplex(phase: .paused), busyConnecting: true),
        ]
        for state in states {
            for action in [VoiceCommandAction.connect, .resume, .unmute, .undeafen] {
                let plan = VoiceCommandPlanner.plan(action, state: state)
                XCTAssertNil(plan.effect)
                XCTAssertFalse(plan.outcome.performed)
                XCTAssertTrue(plan.outcome.message.contains("setup"))
            }
            XCTAssertEqual(VoiceCommandPlanner.plan(.stop, state: state).effect, .stop)
        }
        let pending = VoiceCommandState(preferences: AudioPreferences(microphoneEnabled: true), busyConnecting: true)
        XCTAssertEqual(
            VoiceCommandPlanner.plan(.mute, state: pending).effect,
            .updatePreferences(outputEnabled: nil, microphoneEnabled: false))
        XCTAssertEqual(
            VoiceCommandPlanner.plan(.deafen, state: pending).effect,
            .updatePreferences(outputEnabled: false, microphoneEnabled: false))
    }

    // MARK: - Pause & Stop

    func testPausePlayingPlaybackPauses() {
        let state = VoiceCommandState(session: playingPlayback())
        let plan = VoiceCommandPlanner.plan(.pause, state: state)
        XCTAssertEqual(plan.effect, .pausePlayback)
        XCTAssertTrue(plan.outcome.performed)
    }

    func testPauseAlreadyPausedIsNoOp() {
        let state = VoiceCommandState(session: pausedPlayback())
        let plan = VoiceCommandPlanner.plan(.pause, state: state)
        XCTAssertNil(plan.effect)
        XCTAssertTrue(plan.outcome.performed)
    }

    func testPauseDuringDuplexExplainsListenOnlyLimit() {
        let state = VoiceCommandState(microphone: liveDuplex())
        let plan = VoiceCommandPlanner.plan(.pause, state: state)
        XCTAssertNil(plan.effect)
        XCTAssertFalse(plan.outcome.performed)
        XCTAssertTrue(plan.outcome.message.contains("listen-only"))
    }

    func testPauseWhileIdleReportsNotConnected() {
        let plan = VoiceCommandPlanner.plan(.pause, state: VoiceCommandState())
        XCTAssertNil(plan.effect)
        XCTAssertFalse(plan.outcome.performed)
    }

    func testStopActiveOrPausedSessionStops() {
        XCTAssertEqual(
            VoiceCommandPlanner.plan(.stop, state: VoiceCommandState(session: playingPlayback())).effect, .stop)
        XCTAssertEqual(
            VoiceCommandPlanner.plan(.stop, state: VoiceCommandState(session: pausedPlayback())).effect, .stop)
        XCTAssertEqual(
            VoiceCommandPlanner.plan(.stop, state: VoiceCommandState(microphone: liveDuplex())).effect, .stop)
        XCTAssertEqual(
            VoiceCommandPlanner.plan(.stop, state: VoiceCommandState(busyConnecting: true)).effect, .stop)
    }

    func testStopWhileIdleIsNoOp() {
        let plan = VoiceCommandPlanner.plan(.stop, state: VoiceCommandState())
        XCTAssertNil(plan.effect)
        XCTAssertTrue(plan.outcome.performed)
    }

    func testLocalOutputTestBlocksStartsUntilReleasedWithoutChangingPreferenceCommands() {
        let idle = VoiceCommandState(hasSavedConnection: true)
        for phase in [VoiceCommandState.LocalOutputTest.running, .stopping] {
            var state = idle
            state.localOutputTest = phase
            for action in [VoiceCommandAction.connect, .resume] {
                let plan = VoiceCommandPlanner.plan(action, state: state)
                XCTAssertNil(plan.effect)
                XCTAssertFalse(plan.outcome.performed)
            }
            let stop = VoiceCommandPlanner.plan(.stop, state: state)
            XCTAssertEqual(stop.effect, phase == .running ? .stop : nil)
            XCTAssertTrue(stop.outcome.performed)
            for action in [VoiceCommandAction.mute, .unmute, .deafen, .undeafen] {
                let expected = VoiceCommandPlanner.plan(action, state: idle)
                XCTAssertEqual(VoiceCommandPlanner.plan(action, state: state), expected)
            }
        }
    }

    // MARK: - Mute & Unmute

    func testMuteAndUnmuteLiveDuplex() {
        let unmutedState = VoiceCommandState(microphone: liveDuplex(muted: false))
        XCTAssertEqual(VoiceCommandPlanner.plan(.mute, state: unmutedState).effect, .setMicrophoneMuted(true))
        XCTAssertNil(VoiceCommandPlanner.plan(.unmute, state: unmutedState).effect)

        let mutedState = VoiceCommandState(microphone: liveDuplex(muted: true))
        XCTAssertNil(VoiceCommandPlanner.plan(.mute, state: mutedState).effect)
        XCTAssertEqual(VoiceCommandPlanner.plan(.unmute, state: mutedState).effect, .setMicrophoneMuted(false))
    }

    func testUnmuteDuringListenOnlySessionExplainsReconnect() {
        let state = VoiceCommandState(session: playingPlayback())
        let plan = VoiceCommandPlanner.plan(.unmute, state: state)
        XCTAssertNil(plan.effect)
        XCTAssertFalse(plan.outcome.performed)
        XCTAssertTrue(plan.outcome.message.contains("without a microphone"))
    }

    func testMuteAndUnmuteWhileIdleUpdatePreferences() {
        let idleEnabled = VoiceCommandState(
            preferences: AudioPreferences(outputEnabled: true, microphoneEnabled: true))
        XCTAssertEqual(
            VoiceCommandPlanner.plan(.mute, state: idleEnabled).effect,
            .updatePreferences(outputEnabled: nil, microphoneEnabled: false))

        let idleDisabled = VoiceCommandState(
            preferences: AudioPreferences(outputEnabled: true, microphoneEnabled: false))
        XCTAssertEqual(
            VoiceCommandPlanner.plan(.unmute, state: idleDisabled).effect,
            .updatePreferences(outputEnabled: nil, microphoneEnabled: true))
    }

    // MARK: - Discord-style Deafen & Undeafen

    func testEnablingAudioDoesNotPromiseToResumeAHeldSession() {
        for phase in [
            SessionPhase.pausing, .paused, .interrupted, .connecting, .switching, .recovering, .routeRecovering,
        ] {
            for enabled in [true, false] {
                let state = VoiceCommandState(session: SessionView(phase: phase, outputEnabled: enabled))
                let plan = VoiceCommandPlanner.plan(.undeafen, state: state)
                XCTAssertEqual(plan.effect, enabled ? nil : .setOutputEnabled(true))
                XCTAssertTrue(plan.outcome.performed)
                XCTAssertTrue(
                    plan.outcome.message.lowercased().contains(phase.label.lowercased()), plan.outcome.message)
                XCTAssertFalse(plan.outcome.message.contains("active"))
            }
        }
    }

    func testPausedDuplexReportsThePauseForBothCommandsAndPartialChanges() {
        for muted in [true, false] {
            let state = VoiceCommandState(microphone: liveDuplex(phase: .paused, muted: muted, outputEnabled: !muted))
            let unmute = VoiceCommandPlanner.plan(.unmute, state: state)
            let undeafen = VoiceCommandPlanner.plan(.undeafen, state: state)
            XCTAssertEqual(unmute.effect, muted ? .setMicrophoneMuted(false) : nil)
            XCTAssertEqual(undeafen.effect, muted ? .setDeafened(outputEnabled: true, microphoneMuted: false) : nil)
            for plan in [unmute, undeafen] {
                XCTAssertTrue(plan.outcome.performed)
                XCTAssertTrue(plan.outcome.message.lowercased().contains("paused"))
                XCTAssertFalse(plan.outcome.message.contains("active"))
            }
        }
        let changing = VoiceCommandState(
            microphone: liveDuplex(phase: .pausing, muted: true, changing: true, outputEnabled: false))
        let partial = VoiceCommandPlanner.plan(.undeafen, state: changing)
        XCTAssertEqual(partial.effect, .setDeafened(outputEnabled: true, microphoneMuted: nil))
        XCTAssertFalse(partial.outcome.performed)
        XCTAssertTrue(partial.outcome.message.lowercased().contains("pausing"))
        XCTAssertTrue(partial.outcome.message.contains("Try Unmute"))
        XCTAssertFalse(partial.outcome.message.contains("Restored"))
    }

    func testAudioRepliesAccountForOnlyTheRelevantRouteAndHostControls() {
        let route = SessionView(phase: .playing, outputEnabled: false, outputPause: .bluetooth)
        let output = VoiceCommandPlanner.plan(.undeafen, state: VoiceCommandState(session: route))
        XCTAssertTrue(output.outcome.message.contains("Playback is paused"))
        let host = SessionView(phase: .playing, outputEnabled: false, hostMuted: true, hostDeafened: true)
        let duplex = VoiceCommandState(microphone: MicrophoneView(session: host, muted: true, mode: .duplex))
        let unmute = VoiceCommandPlanner.plan(.unmute, state: duplex)
        XCTAssertTrue(unmute.outcome.message.contains("Muted by computer"))
        let both = VoiceCommandPlanner.plan(.undeafen, state: duplex)
        XCTAssertTrue(both.outcome.message.contains("Muted and deafened by computer"))
        let playback = VoiceCommandPlanner.plan(.undeafen, state: VoiceCommandState(session: host))
        XCTAssertTrue(playback.outcome.message.contains("Deafened by computer"))
        var mic = liveDuplex()
        mic.microphoneRecoveryPending = true
        let held = VoiceCommandPlanner.plan(.unmute, state: VoiceCommandState(microphone: mic))
        XCTAssertTrue(held.outcome.message.contains("Microphone is paused"))
        mic.input = MicrophoneSelection(kind: .sco)
        let shared = VoiceCommandPlanner.plan(.undeafen, state: VoiceCommandState(microphone: mic))
        XCTAssertTrue(shared.outcome.message.contains("Playback and microphone are paused"))
    }

    func testDeafenAndUndeafenLiveDuplexAffectBothAudioAndMic() {
        let activeDuplex = VoiceCommandState(microphone: liveDuplex(muted: false, outputEnabled: true))
        let deafenPlan = VoiceCommandPlanner.plan(.deafen, state: activeDuplex)
        XCTAssertEqual(deafenPlan.effect, .setDeafened(outputEnabled: false, microphoneMuted: true))
        XCTAssertTrue(deafenPlan.outcome.performed)

        let deafenedDuplex = VoiceCommandState(microphone: liveDuplex(muted: true, outputEnabled: false))
        XCTAssertNil(VoiceCommandPlanner.plan(.deafen, state: deafenedDuplex).effect)

        let undeafenPlan = VoiceCommandPlanner.plan(.undeafen, state: deafenedDuplex)
        XCTAssertEqual(undeafenPlan.effect, .setDeafened(outputEnabled: true, microphoneMuted: false))
        XCTAssertTrue(undeafenPlan.outcome.performed)
    }

    func testUndeafenDuplexWhenMicIsChangingStillRestoresOutput() {
        let changingDuplex = VoiceCommandState(
            microphone: liveDuplex(muted: true, changing: true, outputEnabled: false))
        let plan = VoiceCommandPlanner.plan(.undeafen, state: changingDuplex)
        XCTAssertEqual(plan.effect, .setDeafened(outputEnabled: true, microphoneMuted: nil))
        XCTAssertFalse(plan.outcome.performed)
        XCTAssertTrue(plan.outcome.message.contains("Enabled desktop audio"))
        XCTAssertTrue(plan.outcome.message.contains("Try Unmute"))
    }

    func testDeafenAndUndeafenPlaybackOnlyToggleOutput() {
        let audible = VoiceCommandState(session: playingPlayback(outputEnabled: true))
        XCTAssertEqual(VoiceCommandPlanner.plan(.deafen, state: audible).effect, .setOutputEnabled(false))

        let silenced = VoiceCommandState(session: playingPlayback(outputEnabled: false))
        XCTAssertNil(VoiceCommandPlanner.plan(.deafen, state: silenced).effect)
        XCTAssertEqual(VoiceCommandPlanner.plan(.undeafen, state: silenced).effect, .setOutputEnabled(true))
    }

    func testDeafenAndUndeafenMicOnlyToggleMicrophone() {
        let liveMic = VoiceCommandState(microphone: liveMicOnly(muted: false))
        XCTAssertEqual(VoiceCommandPlanner.plan(.deafen, state: liveMic).effect, .setMicrophoneMuted(true))

        let mutedMic = VoiceCommandState(microphone: liveMicOnly(muted: true))
        XCTAssertEqual(VoiceCommandPlanner.plan(.undeafen, state: mutedMic).effect, .setMicrophoneMuted(false))
    }

    func testDeafenAndUndeafenWhileIdleUpdateBothPreferences() {
        let idleDefault = VoiceCommandState(
            preferences: AudioPreferences(outputEnabled: true, microphoneEnabled: true))
        XCTAssertEqual(
            VoiceCommandPlanner.plan(.deafen, state: idleDefault).effect,
            .updatePreferences(outputEnabled: false, microphoneEnabled: false))

        let idleDeafened = VoiceCommandState(
            preferences: AudioPreferences(outputEnabled: false, microphoneEnabled: false))
        XCTAssertNil(VoiceCommandPlanner.plan(.deafen, state: idleDeafened).effect)
        XCTAssertEqual(
            VoiceCommandPlanner.plan(.undeafen, state: idleDeafened).effect,
            .updatePreferences(outputEnabled: true, microphoneEnabled: true))
    }
}
