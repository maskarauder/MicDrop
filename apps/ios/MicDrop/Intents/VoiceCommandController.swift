// Executes Siri App Intents against the live MicDrop controllers on the main actor.
//
// Background-safe actions (Stop, Pause, Mute, Deafen) run immediately without opening the UI.
// Foreground actions (Connect, Resume, Unmute, Undeafen) wait briefly for SwiftUI scene activation
// and saved-connection Keychain loading so iOS audio activation and microphone consent run cleanly.

import Foundation
import MicDropCore
import UIKit

@MainActor
final class VoiceCommandController {
    /// Injectable collaborators so `MicDropAppTests` can verify every command without WebRTC or UI.
    struct Dependencies {
        var expireDeadlines: () -> Void
        var sessionView: () -> SessionView
        var microphoneView: () -> MicrophoneView
        var loadPreferences: () -> AudioPreferences
        var updatePreferences: ((AudioPreferences) -> AudioPreferences) -> Void
        var awaitSavedConnection: () async -> String?
        var savedConnection: () -> String?
        var voiceStartRevision: () -> Int64?
        var sessionToken: () -> String?
        var playbackPauseRevision: () -> UInt64
        var isConnectPending: () -> Bool
        var localOutputTest: () -> VoiceCommandState.LocalOutputTest
        var isScreenResumed: () -> Bool
        var isDeviceLocked: () -> Bool = { false }
        var connectSaved: () -> String?
        var resumePlayback: () -> Void
        var resumeDuplex: () -> Void
        var pausePlayback: () -> Void
        var stop: () -> Void
        var setMicrophoneMuted: (Bool) -> Void
        var setPlaybackOutputEnabled: (Bool) -> Void
        var setMicrophoneOutputEnabled: (Bool) -> Void
        var refreshUI: () -> Void
        var foregroundWaitDeadlineNs: UInt64 = 1_500_000_000
        var pollIntervalNs: UInt64 = 50_000_000
        var now: () -> ContinuousClock.Instant = { .now }
    }

    private let dependencies: Dependencies
    private var commandGeneration: UInt64 = 0

    init(dependencies: Dependencies) {
        self.dependencies = dependencies
    }

    static func live(
        playback: PlaybackSessionController,
        microphone: MicrophoneSessionController,
        mainViewModel: MainViewModel,
        savedConnections: SavedConnectionStore? = nil,
        preferences: AudioPreferencesStore? = nil
    ) -> VoiceCommandController {
        let savedStore = savedConnections ?? SavedConnectionStore.shared
        let preferencesStore = preferences ?? AudioPreferencesStore.shared
        return VoiceCommandController(
            dependencies: Dependencies(
                expireDeadlines: {
                    _ = playback.expireInterruptionIfNeeded()
                    _ = microphone.expirePauseIfNeeded()
                },
                sessionView: { playback.commandView },
                microphoneView: { microphone.view },
                loadPreferences: { preferencesStore.load() },
                updatePreferences: { change in
                    preferencesStore.update(change)
                },
                awaitSavedConnection: {
                    try? await savedStore.awaitLoaded(timeout: .seconds(5))
                },
                savedConnection: { savedStore.connection() },
                voiceStartRevision: { savedStore.voiceStartRevision },
                sessionToken: { microphone.outputActionToken() ?? playback.outputActionToken() },
                playbackPauseRevision: { playback.pauseRevision },
                isConnectPending: {
                    mainViewModel.isConnectPending
                },
                localOutputTest: { mainViewModel.localOutputTest },
                isScreenResumed: {
                    mainViewModel.isScreenResumed
                },
                isDeviceLocked: {
                    !UIApplication.shared.isProtectedDataAvailable
                },
                connectSaved: {
                    mainViewModel.connectSavedForVoice()
                },
                resumePlayback: {
                    playback.playFromMediaControls()
                },
                resumeDuplex: {
                    microphone.resume()
                },
                pausePlayback: {
                    playback.pause()
                },
                stop: {
                    mainViewModel.stopForVoice()
                },
                setMicrophoneMuted: { muted in
                    microphone.setMuted(muted)
                },
                setPlaybackOutputEnabled: { enabled in
                    playback.setOutputEnabled(enabled)
                },
                setMicrophoneOutputEnabled: { enabled in
                    microphone.setOutputEnabled(enabled)
                },
                refreshUI: {
                    mainViewModel.derive()
                }))
    }

    /// Runs `action` against the current app state and returns the spoken confirmation.
    func perform(_ action: VoiceCommandAction) async -> VoiceCommandOutcome {
        // A newer request (even Stop while idle) supersedes a request suspended in either wait.
        commandGeneration &+= 1
        let generation = commandGeneration
        let pausedDuplex = dependencies.microphoneView().canResume
        dependencies.expireDeadlines()
        let locked = dependencies.isDeviceLocked()
        let unlockRequired = VoiceCommandOutcome(
            performed: false, message: L10n.string("voice.unlock_first", fallback: "Unlock your iPhone first."))
        switch action {
        case .connect, .resume, .unmute, .undeafen:
            if locked { return unlockRequired }
        case .stop, .pause, .mute, .deafen:
            break
        }
        // The pause timer may have slept through the deadline. If this command ends the session,
        // require a fresh request before starting the saved computer or changing idle preferences.
        if pausedDuplex, !dependencies.microphoneView().ownsSession, action != .stop, action != .pause {
            return VoiceCommandOutcome(performed: false, message: SessionLifecycle.Messages.duplexPauseExpired)
        }
        let token = dependencies.sessionToken()
        let pauseRevision = dependencies.playbackPauseRevision()
        let cancelled = VoiceCommandOutcome(
            performed: false, message: L10n.string("voice.command_cancelled", fallback: "MicDrop command cancelled."))
        var savedLink: String?
        var savedRevision: Int64?
        var requestedAudio: AudioPreferences?
        if action == .connect || action == .resume {
            // Pairing cancellation can restore an older link. Stopping and idle also share a nil token.
            // Decide requests that are already blocked before a lookup can turn either state into idle.
            let initial = snapshot()
            if initial.busyConnecting || initial.localOutputTest != .idle
                || initial.session.retained || initial.microphone.ownsSession
            {
                let current = VoiceCommandPlanner.plan(action, state: initial)
                guard current.effect != nil else { return current.outcome }
            } else {
                // An idle start may wait for the initial read, but never for a pending write
                // that can select a new computer or restore the previous one.
                guard let revision = dependencies.voiceStartRevision() else {
                    return VoiceCommandOutcome(
                        performed: false,
                        message: L10n.string(
                            "voice.setup_in_progress",
                            fallback: "MicDrop setup is in progress. Try again in a moment."))
                }
                savedRevision = revision
                requestedAudio = initial.preferences
            }
            savedLink = await dependencies.awaitSavedConnection()
            dependencies.expireDeadlines()
            guard !Task.isCancelled, generation == commandGeneration, token == dependencies.sessionToken() else {
                return cancelled
            }
        }

        let beforeActivation = snapshot()
        let plan = VoiceCommandPlanner.plan(action, state: beforeActivation)
        guard let effect = plan.effect else { return plan.outcome }
        // The same foreground action can affect a live session or preferences for the next one.
        let foregroundDeadline: ContinuousClock.Instant?
        let inactive = VoiceCommandOutcome(
            performed: false, message: L10n.string("voice.open_and_try_again", fallback: "Open MicDrop and try again."))
        switch action {
        case .connect, .resume, .unmute, .undeafen:
            let deadline = dependencies.now() + .nanoseconds(dependencies.foregroundWaitDeadlineNs)
            foregroundDeadline = deadline
            let active = await waitUntilScreenResumed(generation: generation, deadline: deadline)
            dependencies.expireDeadlines()
            guard !Task.isCancelled, generation == commandGeneration, token == dependencies.sessionToken() else {
                return cancelled
            }
            guard active, dependencies.isScreenResumed() else { return inactive }
        case .stop, .pause, .mute, .deafen:
            foregroundDeadline = nil
        }
        let refreshedState = snapshot()
        let refreshedPlan = VoiceCommandPlanner.plan(action, state: refreshedState)
        guard let finalEffect = refreshedPlan.effect else {
            return refreshedPlan.outcome
        }
        // Never redirect an old request to a different session, saved computer or idle preferences.
        guard finalEffect == effect else { return cancelled }
        // Undeafen can still plan the same two switches after a newer Mute or output-off choice.
        // A desktop edit changes the live session independently of the next connection's settings.
        if action == .undeafen {
            if case .setDeafened = finalEffect {
                let previous = beforeActivation.microphone
                let current = refreshedState.microphone
                guard previous.muted || !current.muted,
                    !previous.session.outputEnabled || current.session.outputEnabled
                else { return cancelled }
            } else if case .updatePreferences = finalEffect {
                let previous = beforeActivation.preferences
                let current = refreshedState.preferences
                guard !previous.microphoneEnabled || current.microphoneEnabled,
                    !previous.outputEnabled || current.outputEnabled
                else { return cancelled }
            }
        }
        if finalEffect == .connectSaved {
            guard let requestedAudio,
                requestedAudio.outputEnabled == refreshedState.preferences.outputEnabled,
                requestedAudio.microphoneEnabled == refreshedState.preferences.microphoneEnabled,
                let savedRevision, savedRevision == dependencies.voiceStartRevision(),
                let savedLink, savedLink == dependencies.savedConnection()
            else { return cancelled }
        }
        if let foregroundDeadline {
            guard !Task.isCancelled else { return cancelled }
            // Protected data can become unavailable while loading the saved
            // computer or waiting for the scene to activate.
            guard !dependencies.isDeviceLocked() else { return unlockRequired }
            guard dependencies.now() < foregroundDeadline else { return inactive }
        } else if case .updatePreferences = finalEffect, locked || dependencies.isDeviceLocked() {
            return unlockRequired
        }
        // A setter can expire the pause, including after Undeafen saved the output choice.
        // Speak only the known expiry reason. A closing worker may still have a different ending.
        func microphoneOutcome() -> VoiceCommandOutcome {
            guard refreshedState.microphone.canResume else { return refreshedPlan.outcome }
            let session = dependencies.microphoneView().session
            if session.phase == .ended, session.message == SessionLifecycle.Messages.duplexPauseExpired {
                return VoiceCommandOutcome(performed: false, message: SessionLifecycle.Messages.duplexPauseExpired)
            }
            return session.phase == .stopping || session.phase == .ended ? cancelled : refreshedPlan.outcome
        }
        switch finalEffect {
        case .connectSaved:
            if let failure = dependencies.connectSaved() {
                return VoiceCommandOutcome(performed: false, message: failure)
            }
            return refreshedPlan.outcome
        case .resumePlayback:
            // Keep paused or a headset Pause during either wait wins, even on the same ticket.
            guard pauseRevision == dependencies.playbackPauseRevision() else { return cancelled }
            dependencies.resumePlayback()
            dependencies.refreshUI()
            return resumeOutcome(refreshedPlan.outcome, session: dependencies.sessionView())
        case .resumeDuplex:
            dependencies.resumeDuplex()
            dependencies.refreshUI()
            return resumeOutcome(refreshedPlan.outcome, session: dependencies.microphoneView().session)
        case .pausePlayback:
            dependencies.pausePlayback()
            dependencies.refreshUI()
            // Before playback starts, Pause closes the transport without a resumable card.
            let phase = dependencies.sessionView().phase
            if phase == .stopping || phase == .ended {
                return VoiceCommandOutcome(
                    performed: false,
                    message: L10n.string(
                        "voice.stopped_open_to_reconnect",
                        fallback: "MicDrop stopped playback. Open MicDrop to reconnect."))
            }
            return refreshedPlan.outcome
        case .stop:
            dependencies.stop()
            return refreshedPlan.outcome
        case .setMicrophoneMuted(let muted):
            dependencies.setMicrophoneMuted(muted)
            dependencies.refreshUI()
            return microphoneOutcome()
        case .setOutputEnabled(let enabled):
            if refreshedState.microphone.ownsSession {
                dependencies.setMicrophoneOutputEnabled(enabled)
            } else {
                dependencies.setPlaybackOutputEnabled(enabled)
            }
            dependencies.refreshUI()
            return refreshedPlan.outcome
        case .setDeafened(let outputEnabled, let microphoneMuted):
            dependencies.setMicrophoneOutputEnabled(outputEnabled)
            if let microphoneMuted {
                dependencies.setMicrophoneMuted(microphoneMuted)
            }
            dependencies.refreshUI()
            return microphoneOutcome()
        case .updatePreferences(let outputEnabled, let microphoneEnabled):
            dependencies.updatePreferences { previous in
                var next = previous
                if let outputEnabled { next.outputEnabled = outputEnabled }
                if let microphoneEnabled { next.microphoneEnabled = microphoneEnabled }
                return next
            }
            dependencies.refreshUI()
            return refreshedPlan.outcome
        }
    }

    // Preflight can end a session synchronously. A queued Play (.pausing) or a ticket lookup
    // (.connecting in commandView) is still a valid request in progress.
    private func resumeOutcome(_ planned: VoiceCommandOutcome, session: SessionView) -> VoiceCommandOutcome {
        if session.active && session.phase != .stopping { return planned }
        // Speak only fixed guidance. A worker's status or destination can contain private details.
        let message: String
        switch session.message {
        case SessionLifecycle.Messages.duplexPauseExpired:
            message = SessionLifecycle.Messages.duplexPauseExpired
        case SessionLifecycle.Messages.duplexResumeFailed:
            message = L10n.string(
                "voice.resume_failed_mic",
                fallback: "MicDrop could not resume. Check microphone access and your audio devices.")
        case SessionLifecycle.Messages.outputReselect:
            message = L10n.string(
                "voice.resume_failed_output",
                fallback: "MicDrop could not resume. Reconnect your audio output or choose another in MicDrop.")
        default:
            message = L10n.string(
                "voice.resume_failed_generic",
                fallback: "MicDrop could not resume. Open MicDrop to check the connection.")
        }
        return VoiceCommandOutcome(performed: false, message: message)
    }

    private func snapshot() -> VoiceCommandState {
        VoiceCommandState(
            session: dependencies.sessionView(),
            microphone: dependencies.microphoneView(),
            preferences: dependencies.loadPreferences(),
            hasSavedConnection: dependencies.savedConnection() != nil,
            busyConnecting: dependencies.isConnectPending(),
            localOutputTest: dependencies.localOutputTest())
    }

    private func waitUntilScreenResumed(generation: UInt64, deadline: ContinuousClock.Instant) async -> Bool {
        let poll = Duration.nanoseconds(max(dependencies.pollIntervalNs, 1_000_000))
        while !Task.isCancelled && generation == commandGeneration {
            // A suspended app or a busy main actor can wake much later than the requested sleep.
            let active = dependencies.isScreenResumed()
            let remaining = deadline - dependencies.now()
            guard remaining > .zero else { return false }
            if active { return true }
            try? await Task.sleep(for: min(poll, remaining))
        }
        return false
    }
}
