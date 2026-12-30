// Platform-neutral voice command planner for Siri App Intents and Shortcuts.
//
// Maps voice actions against the current playback/microphone/preferences snapshot into a single
// concrete effect and spoken response. Deafen/Undeafen follow Discord semantics (both desktop audio
// and microphone); Pause stays listen-only to match MicDrop's session lifecycle.

import Foundation

/// Supported voice commands exposed to Siri, Shortcuts, and Android assistants.
public enum VoiceCommandAction: String, CaseIterable, Equatable, Sendable {
    /// Connects to the saved paired computer, or resumes if paused.
    case connect
    /// Stops the active or paused session.
    case stop
    /// Pauses an active listen-only playback session.
    case pause
    /// Resumes a paused session, or connects to the saved computer when idle.
    case resume
    /// Mutes the microphone (or disables microphone for the next connection when idle).
    case mute
    /// Unmutes the microphone (or enables microphone for the next connection when idle).
    case unmute
    /// Silences desktop audio and mutes the microphone (Discord-style).
    case deafen
    /// Restores desktop audio and unmutes the microphone (Discord-style).
    case undeafen
}

/// Result returned to the voice assistant after planning or executing a command.
public struct VoiceCommandOutcome: Equatable, Sendable {
    /// Whether the requested state was reached or already satisfied.
    public let performed: Bool
    /// Concise spoken and displayed confirmation message.
    public let message: String

    /// Creates a voice command outcome.
    public init(performed: Bool, message: String) {
        self.performed = performed
        self.message = message
    }
}

/// Snapshot of app state evaluated by ``VoiceCommandPlanner``.
public struct VoiceCommandState: Equatable, Sendable {
    /// Published playback session view.
    public var session: SessionView
    /// Published microphone/duplex session view.
    public var microphone: MicrophoneView
    /// Persisted audio preferences for idle updates.
    public var preferences: AudioPreferences
    /// Whether a non-expired saved connection link is available.
    public var hasSavedConnection: Bool
    /// Whether the UI already has an in-flight connect, permission, or pairing request.
    public var busyConnecting: Bool
    /// A local test holds the same audio permit as a streaming session until teardown finishes.
    public enum LocalOutputTest: Equatable, Sendable {
        case idle, running, stopping
    }
    public var localOutputTest: LocalOutputTest

    /// Creates a state snapshot for planning a voice command.
    public init(
        session: SessionView = SessionView(),
        microphone: MicrophoneView = MicrophoneView(),
        preferences: AudioPreferences = AudioPreferences(),
        hasSavedConnection: Bool = false,
        busyConnecting: Bool = false,
        localOutputTest: LocalOutputTest = .idle
    ) {
        self.session = session
        self.microphone = microphone
        self.preferences = preferences
        self.hasSavedConnection = hasSavedConnection
        self.busyConnecting = busyConnecting
        self.localOutputTest = localOutputTest
    }
}

/// Concrete side effect selected by ``VoiceCommandPlanner``.
public enum VoiceCommandEffect: Equatable, Sendable {
    /// Starts a new connection using the saved computer link and current preferences.
    case connectSaved
    /// Resumes a paused or interrupted listen-only playback session.
    case resumePlayback
    /// Resumes a paused or interrupted duplex session.
    case resumeDuplex
    /// Pauses an active listen-only playback session.
    case pausePlayback
    /// Stops the active or paused session and cancels pending setup flows.
    case stop
    /// Updates the live microphone mute state (`true` = muted, `false` = unmuted).
    case setMicrophoneMuted(Bool)
    /// Updates the desktop audio output setting. An enabled output may still be paused.
    case setOutputEnabled(Bool)
    /// Updates desktop audio output and optionally microphone mute on a live duplex session.
    case setDeafened(outputEnabled: Bool, microphoneMuted: Bool?)
    /// Updates persisted idle preferences for the next connection.
    case updatePreferences(outputEnabled: Bool?, microphoneEnabled: Bool?)
}

/// Planned action pairing an optional side effect with the assistant response.
public struct VoiceCommandPlan: Equatable, Sendable {
    /// Side effect to perform, or `nil` for no-ops and rejections.
    public let effect: VoiceCommandEffect?
    /// Spoken and displayed response for the user.
    public let outcome: VoiceCommandOutcome

    /// Creates a voice command plan.
    public init(effect: VoiceCommandEffect?, outcome: VoiceCommandOutcome) {
        self.effect = effect
        self.outcome = outcome
    }
}

/// Pure planner translating voice commands and app state into effects and spoken responses.
public enum VoiceCommandPlanner {
    /// Computes the effect and spoken response for `action` given `state`.
    public static func plan(_ action: VoiceCommandAction, state: VoiceCommandState) -> VoiceCommandPlan {
        // Pairing approval continues the original Connect using the latest preferences.
        // An Unmute or Undeafen during setup could add a mic to a listen-only request.
        if state.busyConnecting, [.connect, .resume, .unmute, .undeafen].contains(action) {
            return VoiceCommandPlan(
                effect: nil,
                outcome: VoiceCommandOutcome(
                    performed: false, message: "MicDrop setup is in progress. Try again in a moment."))
        }
        switch action {
        case .connect, .resume:
            return planConnect(state)
        case .pause:
            return planPause(state)
        case .stop:
            return planStop(state)
        case .mute:
            return planMute(state)
        case .unmute:
            return planUnmute(state)
        case .deafen:
            return planDeafen(state)
        case .undeafen:
            return planUndeafen(state)
        }
    }

    private static func planConnect(_ state: VoiceCommandState) -> VoiceCommandPlan {
        if state.localOutputTest != .idle {
            let message =
                state.localOutputTest == .running
                ? "Stop the local output test before connecting."
                : "The local output test is stopping. Try again in a moment."
            return VoiceCommandPlan(effect: nil, outcome: VoiceCommandOutcome(performed: false, message: message))
        }
        if state.microphone.canResume {
            return VoiceCommandPlan(
                effect: .resumeDuplex,
                outcome: VoiceCommandOutcome(performed: true, message: "Resuming MicDrop."))
        }
        if !state.microphone.ownsSession, state.session.retained,
            state.session.phase == .paused || state.session.phase == .interrupted || state.session.phase == .pausing
        {
            return VoiceCommandPlan(
                effect: .resumePlayback,
                outcome: VoiceCommandOutcome(performed: true, message: "Resuming MicDrop."))
        }
        let activePhase = state.microphone.ownsSession ? state.microphone.session.phase : state.session.phase
        if state.microphone.ownsSession || state.session.busy {
            if activePhase == .stopping {
                return VoiceCommandPlan(
                    effect: nil,
                    outcome: VoiceCommandOutcome(
                        performed: false, message: "MicDrop is stopping. Try again in a moment."))
            }
            let message: String
            switch activePhase {
            case .connecting: message = "MicDrop is already connecting."
            case .switching: message = "MicDrop is changing audio devices."
            case .recovering: message = "MicDrop is restoring the connection."
            case .routeRecovering: message = "MicDrop is restoring the audio device."
            default: message = "MicDrop is already connected."
            }
            return VoiceCommandPlan(effect: nil, outcome: VoiceCommandOutcome(performed: true, message: message))
        }
        if !state.hasSavedConnection {
            return VoiceCommandPlan(
                effect: nil,
                outcome: VoiceCommandOutcome(
                    performed: false,
                    message: "No paired computer is saved yet. Open MicDrop and pair with your computer first."))
        }
        return VoiceCommandPlan(
            effect: .connectSaved,
            outcome: VoiceCommandOutcome(performed: true, message: "Connecting MicDrop."))
    }

    private static func planPause(_ state: VoiceCommandState) -> VoiceCommandPlan {
        if state.microphone.ownsSession {
            return VoiceCommandPlan(
                effect: nil,
                outcome: VoiceCommandOutcome(
                    performed: false,
                    message: "Pause is only available in listen-only mode. Say Mute, Deafen, or Stop MicDrop instead."))
        }
        if !state.session.retained {
            return VoiceCommandPlan(
                effect: nil,
                outcome: VoiceCommandOutcome(performed: false, message: "MicDrop is not connected."))
        }
        if state.session.phase == .paused {
            return VoiceCommandPlan(
                effect: nil,
                outcome: VoiceCommandOutcome(performed: true, message: "MicDrop is already paused."))
        }
        if state.session.phase == .stopping {
            return VoiceCommandPlan(
                effect: nil,
                outcome: VoiceCommandOutcome(performed: false, message: "MicDrop is stopping."))
        }
        return VoiceCommandPlan(
            effect: .pausePlayback,
            outcome: VoiceCommandOutcome(performed: true, message: "Paused MicDrop."))
    }

    private static func planStop(_ state: VoiceCommandState) -> VoiceCommandPlan {
        if state.microphone.ownsSession || state.session.retained || state.busyConnecting {
            let activePhase = state.microphone.ownsSession ? state.microphone.session.phase : state.session.phase
            if activePhase == .stopping {
                return VoiceCommandPlan(
                    effect: nil,
                    outcome: VoiceCommandOutcome(performed: true, message: "MicDrop is already stopping."))
            }
            return VoiceCommandPlan(
                effect: .stop,
                outcome: VoiceCommandOutcome(performed: true, message: "Stopped MicDrop."))
        }
        if state.localOutputTest != .idle {
            let running = state.localOutputTest == .running
            return VoiceCommandPlan(
                effect: running ? .stop : nil,
                outcome: VoiceCommandOutcome(
                    performed: true,
                    message: running ? "Stopped the local output test." : "The local output test is already stopping."))
        }
        return VoiceCommandPlan(
            effect: nil,
            outcome: VoiceCommandOutcome(performed: true, message: "MicDrop is already stopped."))
    }

    private static func planMute(_ state: VoiceCommandState) -> VoiceCommandPlan {
        if state.microphone.ownsSession {
            if state.microphone.muted {
                return VoiceCommandPlan(
                    effect: nil,
                    outcome: VoiceCommandOutcome(performed: true, message: "MicDrop microphone is already muted."))
            }
            if state.microphone.canSetMuted(true) {
                return VoiceCommandPlan(
                    effect: .setMicrophoneMuted(true),
                    outcome: VoiceCommandOutcome(performed: true, message: "Muted MicDrop microphone."))
            }
            return VoiceCommandPlan(
                effect: nil,
                outcome: VoiceCommandOutcome(
                    performed: false, message: "MicDrop microphone cannot be muted right now."))
        }
        if state.session.retained {
            return VoiceCommandPlan(
                effect: nil,
                outcome: VoiceCommandOutcome(
                    performed: true, message: "MicDrop is in listen-only mode, so your microphone is already off."))
        }
        if !state.preferences.microphoneEnabled {
            return VoiceCommandPlan(
                effect: nil,
                outcome: VoiceCommandOutcome(
                    performed: true, message: "MicDrop microphone is already muted for the next connection."))
        }
        return VoiceCommandPlan(
            effect: .updatePreferences(outputEnabled: nil, microphoneEnabled: false),
            outcome: VoiceCommandOutcome(performed: true, message: "Muted MicDrop microphone for the next connection."))
    }

    // A phone setting can change without starting audio. Check the requested directions
    // after enabling output, since outputPaused hides holds while output is off.
    private static func audioReply(
        _ state: VoiceCommandState, _ mode: StreamMode, _ message: String, performed: Bool = true
    ) -> VoiceCommandOutcome {
        var view = state.microphone.ownsSession ? state.microphone.session : state.session
        view.outputEnabled = true
        let playbackHeld =
            mode.hasPlayback && (view.outputPaused || (state.microphone.ownsSession && state.microphone.playbackHeld))
        let micHeld = mode.hasMicrophone && state.microphone.microphoneHeld
        let notice: String?
        if view.phase != .playing {
            notice = "MicDrop is \(view.phase.label.lowercased())"
        } else if playbackHeld && micHeld {
            notice = "Playback and microphone are paused"
        } else if playbackHeld {
            notice = "Playback is paused"
        } else if micHeld {
            notice = "Microphone is paused"
        } else {
            notice = ControlsDeriver.hostAudioNotice(
                hostMuted: view.hostMuted, hostDeafened: view.hostDeafened,
                playbackActive: mode.hasPlayback, microphoneActive: mode.hasMicrophone)
        }
        return VoiceCommandOutcome(performed: performed, message: message + (notice.map { " \($0)." } ?? ""))
    }

    private static func planUnmute(_ state: VoiceCommandState) -> VoiceCommandPlan {
        if state.microphone.ownsSession {
            if !state.microphone.muted {
                return VoiceCommandPlan(
                    effect: nil,
                    outcome: audioReply(state, .microphone, "Microphone is already unmuted on this phone."))
            }
            if state.microphone.canSetMuted(false) {
                return VoiceCommandPlan(
                    effect: .setMicrophoneMuted(false),
                    outcome: audioReply(state, .microphone, "Unmuted the microphone on this phone."))
            }
            return VoiceCommandPlan(
                effect: nil,
                outcome: VoiceCommandOutcome(
                    performed: false, message: "MicDrop microphone cannot be unmuted right now."))
        }
        if state.session.retained {
            return VoiceCommandPlan(
                effect: nil,
                outcome: VoiceCommandOutcome(
                    performed: false,
                    message:
                        "This session started without a microphone. "
                        + "Stop MicDrop, unmute, and connect again to talk."))
        }
        if state.preferences.microphoneEnabled {
            return VoiceCommandPlan(
                effect: nil,
                outcome: VoiceCommandOutcome(
                    performed: true, message: "Send microphone is already enabled for the next connection."))
        }
        return VoiceCommandPlan(
            effect: .updatePreferences(outputEnabled: nil, microphoneEnabled: true),
            outcome: VoiceCommandOutcome(
                performed: true, message: "Enabled MicDrop microphone for the next connection."))
    }

    private static func planDeafen(_ state: VoiceCommandState) -> VoiceCommandPlan {
        if state.microphone.ownsSession {
            if state.microphone.mode == .duplex {
                let canOutput = state.microphone.session.canSetOutput
                let needsOutputOff = state.microphone.session.outputEnabled
                let needsMicMute = !state.microphone.muted
                if !needsOutputOff && !needsMicMute {
                    return VoiceCommandPlan(
                        effect: nil,
                        outcome: VoiceCommandOutcome(performed: true, message: "MicDrop is already deafened."))
                }
                let muteArg: Bool? = needsMicMute && state.microphone.canSetMuted(true) ? true : nil
                if canOutput && (needsOutputOff || muteArg != nil) {
                    let message =
                        needsMicMute && muteArg == nil
                        ? "Silenced desktop audio, but microphone could not be muted right now."
                        : "Deafened MicDrop. Desktop audio is silenced and your microphone is muted."
                    return VoiceCommandPlan(
                        effect: .setDeafened(outputEnabled: false, microphoneMuted: muteArg),
                        outcome: VoiceCommandOutcome(performed: !(needsMicMute && muteArg == nil), message: message))
                }
                if let muteArg {
                    return VoiceCommandPlan(
                        effect: .setMicrophoneMuted(muteArg),
                        outcome: VoiceCommandOutcome(performed: true, message: "Muted MicDrop microphone."))
                }
                return VoiceCommandPlan(
                    effect: nil,
                    outcome: VoiceCommandOutcome(performed: false, message: "MicDrop cannot be deafened right now."))
            }
            if state.microphone.muted {
                return VoiceCommandPlan(
                    effect: nil,
                    outcome: VoiceCommandOutcome(
                        performed: true,
                        message: "MicDrop microphone is already muted. Desktop audio is off in this session."))
            }
            if state.microphone.canSetMuted(true) {
                return VoiceCommandPlan(
                    effect: .setMicrophoneMuted(true),
                    outcome: VoiceCommandOutcome(
                        performed: true,
                        message: "Muted MicDrop microphone. Desktop audio is off in this session."))
            }
            return VoiceCommandPlan(
                effect: nil,
                outcome: VoiceCommandOutcome(
                    performed: false, message: "MicDrop microphone cannot be muted right now."))
        }
        if state.session.retained {
            if !state.session.outputEnabled {
                return VoiceCommandPlan(
                    effect: nil,
                    outcome: VoiceCommandOutcome(performed: true, message: "MicDrop is already deafened."))
            }
            if state.session.canSetOutput {
                return VoiceCommandPlan(
                    effect: .setOutputEnabled(false),
                    outcome: VoiceCommandOutcome(
                        performed: true, message: "Deafened MicDrop. Desktop audio is silenced."))
            }
            return VoiceCommandPlan(
                effect: nil,
                outcome: VoiceCommandOutcome(performed: false, message: "MicDrop cannot be deafened right now."))
        }
        if !state.preferences.outputEnabled && !state.preferences.microphoneEnabled {
            return VoiceCommandPlan(
                effect: nil,
                outcome: VoiceCommandOutcome(
                    performed: true, message: "MicDrop is already deafened for the next connection."))
        }
        return VoiceCommandPlan(
            effect: .updatePreferences(outputEnabled: false, microphoneEnabled: false),
            outcome: VoiceCommandOutcome(performed: true, message: "Deafened MicDrop for the next connection."))
    }

    private static func planUndeafen(_ state: VoiceCommandState) -> VoiceCommandPlan {
        if state.microphone.ownsSession {
            if state.microphone.mode == .duplex {
                let canOutput = state.microphone.session.canSetOutput
                let needsOutputOn = !state.microphone.session.outputEnabled
                let needsMicUnmute = state.microphone.muted
                if !needsOutputOn && !needsMicUnmute {
                    return VoiceCommandPlan(
                        effect: nil,
                        outcome: audioReply(state, .duplex, "MicDrop is already undeafened on this phone."))
                }
                let muteArg: Bool? = needsMicUnmute && state.microphone.canSetMuted(false) ? false : nil
                if canOutput && (needsOutputOn || muteArg != nil) {
                    let partial = needsMicUnmute && muteArg == nil
                    let outcome =
                        partial
                        ? audioReply(
                            state, .playback,
                            "Enabled desktop audio. Microphone is still updating. Try Unmute in a moment.",
                            performed: false)
                        : audioReply(state, .duplex, "Enabled desktop audio and microphone on this phone.")
                    return VoiceCommandPlan(
                        effect: .setDeafened(outputEnabled: true, microphoneMuted: muteArg),
                        outcome: outcome)
                }
                if let muteArg {
                    return VoiceCommandPlan(
                        effect: .setMicrophoneMuted(muteArg),
                        outcome: audioReply(state, .microphone, "Unmuted the microphone on this phone."))
                }
                return VoiceCommandPlan(
                    effect: nil,
                    outcome: VoiceCommandOutcome(performed: false, message: "MicDrop cannot be undeafened right now."))
            }
            if !state.microphone.muted {
                return VoiceCommandPlan(
                    effect: nil,
                    outcome: audioReply(
                        state, .microphone,
                        "Microphone is already unmuted on this phone. "
                            + "Reconnect with Play desktop audio enabled to hear computer audio."))
            }
            if state.microphone.canSetMuted(false) {
                return VoiceCommandPlan(
                    effect: .setMicrophoneMuted(false),
                    outcome: audioReply(
                        state, .microphone,
                        "Unmuted the microphone on this phone. "
                            + "Reconnect with Play desktop audio enabled to hear computer audio."))
            }
            return VoiceCommandPlan(
                effect: nil,
                outcome: VoiceCommandOutcome(
                    performed: false, message: "MicDrop microphone cannot be unmuted right now."))
        }
        if state.session.retained {
            if state.session.outputEnabled {
                return VoiceCommandPlan(
                    effect: nil,
                    outcome: audioReply(state, .playback, "Desktop audio is already enabled on this phone."))
            }
            if state.session.canSetOutput {
                return VoiceCommandPlan(
                    effect: .setOutputEnabled(true),
                    outcome: audioReply(state, .playback, "Enabled desktop audio on this phone."))
            }
            return VoiceCommandPlan(
                effect: nil,
                outcome: VoiceCommandOutcome(performed: false, message: "MicDrop cannot be undeafened right now."))
        }
        if state.preferences.outputEnabled && state.preferences.microphoneEnabled {
            return VoiceCommandPlan(
                effect: nil,
                outcome: VoiceCommandOutcome(
                    performed: true,
                    message: "Desktop audio and microphone are already enabled for the next connection."))
        }
        return VoiceCommandPlan(
            effect: .updatePreferences(outputEnabled: true, microphoneEnabled: true),
            outcome: VoiceCommandOutcome(
                performed: true,
                message: "Undeafened MicDrop. Desktop audio and microphone are enabled for the next connection."))
    }
}
