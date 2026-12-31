package com.maskarauder.micdrop

import java.util.Locale

internal enum class VoiceCommandAction {
    CONNECT,
    STOP,
    PAUSE,
    RESUME,
    MUTE,
    UNMUTE,
    DEAFEN,
    UNDEAFEN
}

internal data class VoiceCommandOutcome(val performed: Boolean, val message: String)

internal data class VoiceCommandState(
    val session: SessionView = SessionView(),
    val microphone: MicrophoneView = MicrophoneView(),
    val preferences: AudioPreferences = AudioPreferences(),
    val hasSavedConnection: Boolean = false,
    val busyConnecting: Boolean = false,
    val localOutputTest: Boolean = false
)

internal sealed interface VoiceCommandEffect {
    data object ConnectSaved : VoiceCommandEffect
    data object ResumePlayback : VoiceCommandEffect
    data object ResumeDuplex : VoiceCommandEffect
    data object PausePlayback : VoiceCommandEffect
    data object Stop : VoiceCommandEffect
    data class SetMicrophoneMuted(val muted: Boolean) : VoiceCommandEffect
    data class SetOutputEnabled(val enabled: Boolean) : VoiceCommandEffect
    data class SetDeafened(val outputEnabled: Boolean, val microphoneMuted: Boolean?) : VoiceCommandEffect
    data class UpdatePreferences(val outputEnabled: Boolean?, val microphoneEnabled: Boolean?) : VoiceCommandEffect
}

internal data class VoiceCommandPlan(val effect: VoiceCommandEffect?, val outcome: VoiceCommandOutcome) {
    // A pending Play lookup and a new connection both present as Connecting.
    // Pause cancels the lookup back to Paused, but can end a new attempt.
    fun afterPause(phase: SessionPhase?): VoiceCommandOutcome = when (phase) {
        SessionPhase.PAUSING, SessionPhase.PAUSED -> outcome
        SessionPhase.STOPPING, SessionPhase.ENDED ->
            VoiceCommandOutcome(false, "MicDrop had to stop playback. Open MicDrop to connect again.")
        else -> VoiceCommandOutcome(false, "MicDrop could not pause this session.")
    }
}

// A shortcut confirmation or permission dialog can outlive the settings it showed.
// Never carry the saved connection itself in this snapshot.
internal data class VoiceStart(val revision: Long, val output: Boolean, val microphone: Boolean) {
    constructor(revision: Long, preferences: AudioPreferences) :
        this(revision, preferences.outputEnabled, preferences.microphoneEnabled)

    fun prompt(): String = when {
        microphone && output -> "Connect to your saved computer with desktop audio and phone microphone?"
        microphone -> "Connect to your saved computer and send your phone microphone?"
        output -> "Connect to your saved computer to listen to desktop audio?"
        else -> "Connect to your saved computer with desktop audio and microphone both off?"
    }

    fun refusal(currentRevision: Long, current: AudioPreferences, locked: Boolean): String? = when {
        locked -> "Unlock your phone first."
        revision != currentRevision -> "The saved computer changed. Try again."
        output != current.outputEnabled || microphone != current.microphoneEnabled ->
            "Audio settings changed. Check your choices and try again."
        else -> null
    }
}

internal object VoiceCommand {
    const val ACTION_VOICE_COMMAND = "com.maskarauder.micdrop.VOICE_COMMAND"
    const val EXTRA_VOICE_COMMAND = "com.maskarauder.micdrop.extra.VOICE_COMMAND"
    const val EXTRA_VOICE_FEATURE = "com.maskarauder.micdrop.extra.VOICE_FEATURE"
}

// Strict allowlist parser for shortcuts.xml and Assistant OPEN_APP_FEATURE parameters.
// Never accepts invitation links, host addresses, or arbitrary mode/setting payloads.
internal object VoiceCommandParser {
    private const val MAX_LENGTH = 64
    private val whitespace = Regex("\\s+")
    private val punctuation = Regex("[^a-z0-9 ]")

    fun parse(raw: String?): VoiceCommandAction? {
        if (raw.isNullOrBlank() || raw.length > MAX_LENGTH) return null
        val normalized = raw
            .lowercase(Locale.US)
            .replace(punctuation, " ")
            .replace(whitespace, " ")
            .trim()
        return when (normalized) {
            "connect", "start", "connect micdrop", "start micdrop",
            "connect mic drop", "start mic drop" -> VoiceCommandAction.CONNECT
            "stop", "disconnect", "stop micdrop", "disconnect micdrop",
            "stop mic drop", "disconnect mic drop" -> VoiceCommandAction.STOP
            "pause", "pause playback", "pause micdrop", "pause mic drop" -> VoiceCommandAction.PAUSE
            "resume", "resume playback", "resume micdrop", "resume mic drop" -> VoiceCommandAction.RESUME
            "mute", "mute mic", "mute microphone", "mute micdrop", "mute mic drop",
            "mute microphone in micdrop" -> VoiceCommandAction.MUTE
            "unmute", "unmute mic", "unmute microphone", "unmute micdrop", "unmute mic drop",
            "unmute microphone in micdrop" -> VoiceCommandAction.UNMUTE
            "deafen", "deafen micdrop", "deafen mic drop" -> VoiceCommandAction.DEAFEN
            "undeafen", "undeafen micdrop", "undeafen mic drop" -> VoiceCommandAction.UNDEAFEN
            else -> null
        }
    }
}

// Unplugging a selected output keeps the pause ticket but invalidates Play while the shortcut dialog is open.
internal fun SessionView.playbackConfirmationIssue(expected: OutputPermissionScope, current: OutputPermissionScope): String? =
    if (!expected.matches(current)) "The MicDrop session or saved computer changed. Try again." else playbackResumeIssue

// Pure planner shared by Android AppFunctions and foreground shortcut execution.
// Mirrors iOS VoiceCommandPlanner: Deafen/Undeafen follow Discord semantics (both desktop
// audio and microphone), and Pause stays listen-only.
internal object VoiceCommandPlanner {
    const val LOCAL_TEST_BUSY = "Stop the local output test before connecting."

    // Commands that start or re-enable audio/microphone capture always require an unlocked device.
    fun requiresUnlock(action: VoiceCommandAction): Boolean = when (action) {
        VoiceCommandAction.CONNECT,
        VoiceCommandAction.RESUME,
        VoiceCommandAction.UNMUTE,
        VoiceCommandAction.UNDEAFEN -> true
        VoiceCommandAction.STOP,
        VoiceCommandAction.PAUSE,
        VoiceCommandAction.MUTE,
        VoiceCommandAction.DEAFEN -> false
    }

    // A command may have waited for the saved PC or a foreground activity.
    // Check the actual operation again, including changes to the next session.
    fun requiresUnlock(effect: VoiceCommandEffect): Boolean = when (effect) {
        VoiceCommandEffect.ConnectSaved, VoiceCommandEffect.ResumePlayback,
        VoiceCommandEffect.ResumeDuplex, is VoiceCommandEffect.UpdatePreferences -> true
        is VoiceCommandEffect.SetMicrophoneMuted -> !effect.muted
        is VoiceCommandEffect.SetOutputEnabled -> effect.enabled
        is VoiceCommandEffect.SetDeafened -> effect.outputEnabled || effect.microphoneMuted == false
        VoiceCommandEffect.Stop, VoiceCommandEffect.PausePlayback -> false
    }

    fun plan(action: VoiceCommandAction, state: VoiceCommandState): VoiceCommandPlan {
        // A pending pairing or grant must not acquire a new audio direction
        // from an idle command. Mute, Deafen and retained controls still work.
        if (state.busyConnecting && !state.session.retained && !state.microphone.ownsSession &&
            (action == VoiceCommandAction.UNMUTE || action == VoiceCommandAction.UNDEAFEN))
            return VoiceCommandPlan(null, VoiceCommandOutcome(false, "MicDrop setup is in progress. Try again in a moment."))
        return planCommand(action, state)
    }

    private fun planCommand(action: VoiceCommandAction, state: VoiceCommandState): VoiceCommandPlan = when (action) {
        VoiceCommandAction.CONNECT, VoiceCommandAction.RESUME -> planConnect(state)
        VoiceCommandAction.PAUSE -> planPause(state)
        VoiceCommandAction.STOP -> planStop(state)
        VoiceCommandAction.MUTE -> planMute(state)
        VoiceCommandAction.UNMUTE -> planUnmute(state)
        VoiceCommandAction.DEAFEN -> planDeafen(state)
        VoiceCommandAction.UNDEAFEN -> planUndeafen(state)
    }

    // Only expand the invitation prompt when Connect/Resume truly has no saved computer
    // and no pairing or setup flow is already in flight.
    fun shouldPromptForInvitation(
        action: VoiceCommandAction,
        state: VoiceCommandState,
        plan: VoiceCommandPlan
    ): Boolean = plan.effect == null &&
        action in listOf(VoiceCommandAction.CONNECT, VoiceCommandAction.RESUME) &&
        !state.hasSavedConnection && !state.busyConnecting && !state.localOutputTest &&
        !state.session.retained && !state.microphone.ownsSession

    private fun planConnect(state: VoiceCommandState): VoiceCommandPlan {
        if (state.localOutputTest) return VoiceCommandPlan(null, VoiceCommandOutcome(false, LOCAL_TEST_BUSY))
        if (state.busyConnecting) {
            return VoiceCommandPlan(
                null,
                VoiceCommandOutcome(false, "MicDrop setup is in progress. Try again in a moment.")
            )
        }
        state.microphone.resumeIssue?.let { return VoiceCommandPlan(null, VoiceCommandOutcome(false, it)) }
        if (state.microphone.canResume) {
            return VoiceCommandPlan(
                VoiceCommandEffect.ResumeDuplex,
                VoiceCommandOutcome(true, "Resuming MicDrop.")
            )
        }
        if (!state.microphone.ownsSession && state.session.retained &&
            state.session.phase in listOf(SessionPhase.PAUSED, SessionPhase.INTERRUPTED, SessionPhase.PAUSING)
        ) {
            state.session.playbackResumeIssue?.let { return VoiceCommandPlan(null, VoiceCommandOutcome(false, it)) }
            return VoiceCommandPlan(
                VoiceCommandEffect.ResumePlayback,
                VoiceCommandOutcome(true, "Resuming MicDrop.")
            )
        }
        val activePhase = if (state.microphone.ownsSession) state.microphone.session.phase else state.session.phase
        if (state.microphone.ownsSession || state.session.busy) {
            if (activePhase == SessionPhase.STOPPING) {
                return VoiceCommandPlan(
                    null,
                    VoiceCommandOutcome(false, "MicDrop is stopping. Try again in a moment.")
                )
            }
            val message = when (activePhase) {
                SessionPhase.CONNECTING -> "MicDrop is already connecting."
                SessionPhase.SWITCHING -> "MicDrop is changing audio devices."
                SessionPhase.RECOVERING -> "MicDrop is restoring the connection."
                SessionPhase.ROUTE_RECOVERING -> "MicDrop is restoring the audio device."
                else -> "MicDrop is already connected."
            }
            return VoiceCommandPlan(null, VoiceCommandOutcome(true, message))
        }
        if (!state.hasSavedConnection) {
            return VoiceCommandPlan(
                null,
                VoiceCommandOutcome(false, "No paired computer is saved yet. Open MicDrop and pair with your computer first.")
            )
        }
        return VoiceCommandPlan(VoiceCommandEffect.ConnectSaved, VoiceCommandOutcome(true, "Connecting MicDrop."))
    }

    private fun planPause(state: VoiceCommandState): VoiceCommandPlan {
        if (state.microphone.ownsSession) {
            return VoiceCommandPlan(
                null,
                VoiceCommandOutcome(false, "Pause is only available in listen-only mode. Say Mute, Deafen, or Stop MicDrop instead.")
            )
        }
        if (!state.session.retained) {
            return VoiceCommandPlan(null, VoiceCommandOutcome(false, "MicDrop is not connected."))
        }
        if (state.session.phase == SessionPhase.PAUSED) {
            return VoiceCommandPlan(null, VoiceCommandOutcome(true, "MicDrop is already paused."))
        }
        if (state.session.phase == SessionPhase.STOPPING) {
            return VoiceCommandPlan(null, VoiceCommandOutcome(false, "MicDrop is stopping."))
        }
        return VoiceCommandPlan(VoiceCommandEffect.PausePlayback, VoiceCommandOutcome(true, "Paused MicDrop."))
    }

    private fun planStop(state: VoiceCommandState): VoiceCommandPlan {
        if (state.microphone.ownsSession || state.session.retained || state.busyConnecting || state.localOutputTest) {
            val activePhase = if (state.microphone.ownsSession) state.microphone.session.phase else state.session.phase
            if (activePhase == SessionPhase.STOPPING) {
                return VoiceCommandPlan(null, VoiceCommandOutcome(true, "MicDrop is already stopping."))
            }
            return VoiceCommandPlan(VoiceCommandEffect.Stop, VoiceCommandOutcome(true, "Stopped MicDrop."))
        }
        return VoiceCommandPlan(null, VoiceCommandOutcome(true, "MicDrop is already stopped."))
    }

    private fun planMute(state: VoiceCommandState): VoiceCommandPlan {
        if (state.microphone.ownsSession) {
            if (state.microphone.muted) {
                return VoiceCommandPlan(null, VoiceCommandOutcome(true, "MicDrop microphone is already muted."))
            }
            if (state.microphone.canSetMuted(true)) {
                return VoiceCommandPlan(
                    VoiceCommandEffect.SetMicrophoneMuted(true),
                    VoiceCommandOutcome(true, "Muted MicDrop microphone.")
                )
            }
            return VoiceCommandPlan(null, VoiceCommandOutcome(false, "MicDrop microphone cannot be muted right now."))
        }
        if (state.session.retained) {
            return VoiceCommandPlan(
                null,
                VoiceCommandOutcome(true, "MicDrop is in listen-only mode, so your microphone is already off.")
            )
        }
        if (!state.preferences.microphoneEnabled) {
            return VoiceCommandPlan(
                null,
                VoiceCommandOutcome(true, "MicDrop microphone is already muted for the next connection.")
            )
        }
        return VoiceCommandPlan(
            VoiceCommandEffect.UpdatePreferences(outputEnabled = null, microphoneEnabled = false),
            VoiceCommandOutcome(true, "Muted MicDrop microphone for the next connection.")
        )
    }

    // A phone setting can change without starting audio. Check the requested directions
    // after enabling output, since outputPaused hides holds while output is off.
    private fun VoiceCommandState.audioReply(
        mode: StreamMode, message: String, performed: Boolean = true
    ): VoiceCommandOutcome {
        val view = if (microphone.ownsSession) microphone.session else session
        val playbackHeld = mode.playback && view.copy(outputEnabled = true).outputPaused
        val micHeld = mode.microphone && view.microphoneHeld
        val notice = when {
            view.phase != SessionPhase.PLAYING -> "MicDrop is ${view.phase.label.lowercase(Locale.US)}"
            playbackHeld && micHeld -> "Playback and microphone are paused"
            playbackHeld -> "Playback is paused"
            micHeld -> "Microphone is paused"
            else -> hostAudioNotice(view.hostMuted, view.hostDeafened, mode.playback, mode.microphone)
        }
        return VoiceCommandOutcome(performed, if (notice == null) message else "$message $notice.")
    }

    private fun planUnmute(state: VoiceCommandState): VoiceCommandPlan {
        if (state.microphone.ownsSession) {
            if (!state.microphone.muted) {
                return VoiceCommandPlan(null,
                    state.audioReply(StreamMode.MICROPHONE, "Microphone is already unmuted on this phone."))
            }
            if (state.microphone.canSetMuted(false)) {
                return VoiceCommandPlan(
                    VoiceCommandEffect.SetMicrophoneMuted(false),
                    state.audioReply(StreamMode.MICROPHONE, "Unmuted the microphone on this phone.")
                )
            }
            return VoiceCommandPlan(null, VoiceCommandOutcome(false, "MicDrop microphone cannot be unmuted right now."))
        }
        if (state.session.retained) {
            return VoiceCommandPlan(
                null,
                VoiceCommandOutcome(
                    false,
                    "This session started without a microphone. Stop MicDrop, unmute, and connect again to talk."
                )
            )
        }
        if (state.preferences.microphoneEnabled) {
            return VoiceCommandPlan(
                null,
                VoiceCommandOutcome(true, "Send microphone is already enabled for the next connection.")
            )
        }
        return VoiceCommandPlan(
            VoiceCommandEffect.UpdatePreferences(outputEnabled = null, microphoneEnabled = true),
            VoiceCommandOutcome(true, "Enabled MicDrop microphone for the next connection.")
        )
    }

    private fun planDeafen(state: VoiceCommandState): VoiceCommandPlan {
        if (state.microphone.ownsSession) {
            if (state.microphone.mode == StreamMode.DUPLEX) {
                val canOutput = state.microphone.session.canSetOutput
                val needsOutputOff = state.microphone.session.outputEnabled
                val needsMicMute = !state.microphone.muted
                if (!needsOutputOff && !needsMicMute) {
                    return VoiceCommandPlan(null, VoiceCommandOutcome(true, "MicDrop is already deafened."))
                }
                val muteArg = if (needsMicMute && state.microphone.canSetMuted(true)) true else null
                if (canOutput && (needsOutputOff || muteArg != null)) {
                    val partial = needsMicMute && muteArg == null
                    val message = if (partial) {
                        "Silenced desktop audio, but microphone could not be muted right now."
                    } else {
                        "Deafened MicDrop. Desktop audio is silenced and your microphone is muted."
                    }
                    return VoiceCommandPlan(
                        VoiceCommandEffect.SetDeafened(outputEnabled = false, microphoneMuted = muteArg),
                        VoiceCommandOutcome(!partial, message)
                    )
                }
                if (muteArg != null) {
                    return VoiceCommandPlan(
                        VoiceCommandEffect.SetMicrophoneMuted(muteArg),
                        VoiceCommandOutcome(true, "Muted MicDrop microphone.")
                    )
                }
                return VoiceCommandPlan(null, VoiceCommandOutcome(false, "MicDrop cannot be deafened right now."))
            }
            if (state.microphone.muted) {
                return VoiceCommandPlan(
                    null,
                    VoiceCommandOutcome(true, "MicDrop microphone is already muted. Desktop audio is off in this session.")
                )
            }
            if (state.microphone.canSetMuted(true)) {
                return VoiceCommandPlan(
                    VoiceCommandEffect.SetMicrophoneMuted(true),
                    VoiceCommandOutcome(true, "Muted MicDrop microphone. Desktop audio is off in this session.")
                )
            }
            return VoiceCommandPlan(null, VoiceCommandOutcome(false, "MicDrop microphone cannot be muted right now."))
        }
        if (state.session.retained) {
            if (!state.session.outputEnabled) {
                return VoiceCommandPlan(null, VoiceCommandOutcome(true, "MicDrop is already deafened."))
            }
            if (state.session.canSetOutput) {
                return VoiceCommandPlan(
                    VoiceCommandEffect.SetOutputEnabled(false),
                    VoiceCommandOutcome(true, "Deafened MicDrop. Desktop audio is silenced.")
                )
            }
            return VoiceCommandPlan(null, VoiceCommandOutcome(false, "MicDrop cannot be deafened right now."))
        }
        if (!state.preferences.outputEnabled && !state.preferences.microphoneEnabled) {
            return VoiceCommandPlan(
                null,
                VoiceCommandOutcome(true, "MicDrop is already deafened for the next connection.")
            )
        }
        return VoiceCommandPlan(
            VoiceCommandEffect.UpdatePreferences(outputEnabled = false, microphoneEnabled = false),
            VoiceCommandOutcome(true, "Deafened MicDrop for the next connection.")
        )
    }

    private fun planUndeafen(state: VoiceCommandState): VoiceCommandPlan {
        if (state.microphone.ownsSession) {
            if (state.microphone.mode == StreamMode.DUPLEX) {
                val canOutput = state.microphone.session.canSetOutput
                val needsOutputOn = !state.microphone.session.outputEnabled
                val needsMicUnmute = state.microphone.muted
                if (!needsOutputOn && !needsMicUnmute) {
                    return VoiceCommandPlan(null,
                        state.audioReply(StreamMode.DUPLEX, "MicDrop is already undeafened on this phone."))
                }
                val muteArg = if (needsMicUnmute && state.microphone.canSetMuted(false)) false else null
                if (canOutput && (needsOutputOn || muteArg != null)) {
                    val partial = needsMicUnmute && muteArg == null
                    val outcome = if (partial) {
                        state.audioReply(StreamMode.PLAYBACK,
                            "Enabled desktop audio. Microphone is still updating. Try Unmute in a moment.", performed = false)
                    } else {
                        state.audioReply(StreamMode.DUPLEX, "Enabled desktop audio and microphone on this phone.")
                    }
                    return VoiceCommandPlan(
                        VoiceCommandEffect.SetDeafened(outputEnabled = true, microphoneMuted = muteArg),
                        outcome
                    )
                }
                if (muteArg != null) {
                    return VoiceCommandPlan(
                        VoiceCommandEffect.SetMicrophoneMuted(muteArg),
                        state.audioReply(StreamMode.MICROPHONE, "Unmuted the microphone on this phone.")
                    )
                }
                return VoiceCommandPlan(null, VoiceCommandOutcome(false, "MicDrop cannot be undeafened right now."))
            }
            if (!state.microphone.muted) {
                return VoiceCommandPlan(
                    null,
                    state.audioReply(
                        StreamMode.MICROPHONE,
                        "Microphone is already unmuted on this phone. Reconnect with Play desktop audio enabled to hear computer audio."
                    )
                )
            }
            if (state.microphone.canSetMuted(false)) {
                return VoiceCommandPlan(
                    VoiceCommandEffect.SetMicrophoneMuted(false),
                    state.audioReply(
                        StreamMode.MICROPHONE,
                        "Unmuted the microphone on this phone. Reconnect with Play desktop audio enabled to hear computer audio."
                    )
                )
            }
            return VoiceCommandPlan(null, VoiceCommandOutcome(false, "MicDrop microphone cannot be unmuted right now."))
        }
        if (state.session.retained) {
            if (state.session.outputEnabled) {
                return VoiceCommandPlan(null,
                    state.audioReply(StreamMode.PLAYBACK, "Desktop audio is already enabled on this phone."))
            }
            if (state.session.canSetOutput) {
                return VoiceCommandPlan(
                    VoiceCommandEffect.SetOutputEnabled(true),
                    state.audioReply(StreamMode.PLAYBACK, "Enabled desktop audio on this phone.")
                )
            }
            return VoiceCommandPlan(null, VoiceCommandOutcome(false, "MicDrop cannot be undeafened right now."))
        }
        if (state.preferences.outputEnabled && state.preferences.microphoneEnabled) {
            return VoiceCommandPlan(
                null,
                VoiceCommandOutcome(true, "Desktop audio and microphone are already enabled for the next connection.")
            )
        }
        return VoiceCommandPlan(
            VoiceCommandEffect.UpdatePreferences(outputEnabled = true, microphoneEnabled = true),
            VoiceCommandOutcome(true, "Undeafened MicDrop. Desktop audio and microphone are enabled for the next connection.")
        )
    }
}
