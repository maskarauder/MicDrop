// Executes Siri App Intents against the live MicDrop controllers on the main actor.
//
// Background-safe actions (Stop, Pause, Mute, Deafen) run immediately without opening the UI.
// Foreground actions (Connect, Resume, Unmute, Undeafen) wait briefly for SwiftUI scene activation
// and saved-connection Keychain loading so iOS audio activation and microphone consent run cleanly.

import Foundation
import MicDropCore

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
        var hasSavedConnection: () -> Bool
        var isConnectPending: () -> Bool
        var isScreenResumed: () -> Bool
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
    }

    private let dependencies: Dependencies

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
                sessionView: { playback.view },
                microphoneView: { microphone.view },
                loadPreferences: { preferencesStore.load() },
                updatePreferences: { change in
                    preferencesStore.update(change)
                },
                awaitSavedConnection: {
                    try? await savedStore.awaitLoaded(timeout: .seconds(5))
                },
                hasSavedConnection: {
                    savedStore.connection() != nil
                },
                isConnectPending: {
                    mainViewModel.isConnectPending
                },
                isScreenResumed: {
                    mainViewModel.isScreenResumed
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
        dependencies.expireDeadlines()
        if action == .connect || action == .resume {
            _ = await dependencies.awaitSavedConnection()
            dependencies.expireDeadlines()
        }
        let state = snapshot()
        let plan = VoiceCommandPlanner.plan(action, state: state)
        guard let effect = plan.effect else {
            return plan.outcome
        }
        if needsForegroundWait(effect, state: state) {
            let active = await waitUntilScreenResumed()
            dependencies.expireDeadlines()
            if !active && effect == .connectSaved {
                return VoiceCommandOutcome(
                    performed: false,
                    message: "Open MicDrop to finish connecting.")
            }
        }
        let refreshedState = snapshot()
        let refreshedPlan = VoiceCommandPlanner.plan(action, state: refreshedState)
        guard let finalEffect = refreshedPlan.effect else {
            return refreshedPlan.outcome
        }
        switch finalEffect {
        case .connectSaved:
            if let failure = dependencies.connectSaved() {
                return VoiceCommandOutcome(performed: false, message: failure)
            }
            return refreshedPlan.outcome
        case .resumePlayback:
            dependencies.resumePlayback()
            dependencies.refreshUI()
            return refreshedPlan.outcome
        case .resumeDuplex:
            dependencies.resumeDuplex()
            dependencies.refreshUI()
            return refreshedPlan.outcome
        case .pausePlayback:
            dependencies.pausePlayback()
            dependencies.refreshUI()
            return refreshedPlan.outcome
        case .stop:
            dependencies.stop()
            return refreshedPlan.outcome
        case .setMicrophoneMuted(let muted):
            dependencies.setMicrophoneMuted(muted)
            dependencies.refreshUI()
            return refreshedPlan.outcome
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
            return refreshedPlan.outcome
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

    private func snapshot() -> VoiceCommandState {
        VoiceCommandState(
            session: dependencies.sessionView(),
            microphone: dependencies.microphoneView(),
            preferences: dependencies.loadPreferences(),
            hasSavedConnection: dependencies.hasSavedConnection(),
            busyConnecting: dependencies.isConnectPending())
    }

    private func needsForegroundWait(_ effect: VoiceCommandEffect, state: VoiceCommandState) -> Bool {
        switch effect {
        case .connectSaved, .resumeDuplex, .resumePlayback:
            return true
        case .setMicrophoneMuted(let muted):
            return !muted
        case .setDeafened(_, let microphoneMuted):
            return microphoneMuted == false
        case .pausePlayback, .stop, .setOutputEnabled, .updatePreferences:
            return false
        }
    }

    private func waitUntilScreenResumed() async -> Bool {
        if dependencies.isScreenResumed() { return true }
        let poll = max(dependencies.pollIntervalNs, 1_000_000)
        var elapsed: UInt64 = 0
        while elapsed < dependencies.foregroundWaitDeadlineNs {
            if Task.isCancelled { return false }
            try? await Task.sleep(nanoseconds: poll)
            elapsed += poll
            if dependencies.isScreenResumed() { return true }
        }
        return dependencies.isScreenResumed()
    }
}
