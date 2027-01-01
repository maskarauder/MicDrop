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

internal data class VoiceCommandOutcome(val performed: Boolean, val message: String, val uiMessage: UiText? = null)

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
    // A retained setter can end the pause, including between the two halves of Undeafen.
    // Read the receipt only if we lost the owner. A finished write need not restart a timer check.
    fun afterAudioChange(expectedPause: String?, current: String?, terminal: () -> SessionView?): VoiceCommandOutcome {
        if (expectedPause == null || expectedPause == current) return outcome
        return unavailableDuplexReply(if (current == null) terminal() else null)
    }

    // A pending Play lookup and a new connection both present as Connecting.
    // Pause cancels the lookup back to Paused, but can end a new attempt.
    fun afterPause(phase: SessionPhase?): VoiceCommandOutcome = when (phase) {
        SessionPhase.PAUSING, SessionPhase.PAUSED -> outcome
        SessionPhase.STOPPING, SessionPhase.ENDED ->
            VoiceCommandOutcome(false, "MicDrop had to stop playback. Open MicDrop to connect again.",
                UiText.Res(R.string.voice_had_to_stop))
        else -> VoiceCommandOutcome(false, "MicDrop could not pause this session.",
            UiText.Res(R.string.voice_could_not_pause))
    }
}

internal fun unavailableDuplexReply(ended: SessionView? = null): VoiceCommandOutcome {
    if (ended?.phase == SessionPhase.ENDED &&
        (ended.uiMessage as? UiText.Retryable)?.withoutActionRes == R.string.mic_pause_expired_no_action)
        return VoiceCommandOutcome(false, "Listen & talk pause ended after 5 minutes.",
            UiText.Res(R.string.mic_pause_expired_no_action))
    return sessionUnavailableReply()
}

private fun sessionUnavailableReply() = VoiceCommandOutcome(false, "This MicDrop session is no longer available.",
    UiText.Res(R.string.voice_session_unavailable))

// The service presents an in-flight saved lookup as Connecting. An immediate
// refusal can instead leave the media card paused or end the session.
internal fun SessionView?.playbackResumeFailureReply(): VoiceCommandOutcome? = when (this?.phase) {
    SessionPhase.PAUSING, SessionPhase.CONNECTING, SessionPhase.PLAYING -> null
    SessionPhase.PAUSED, SessionPhase.INTERRUPTED ->
        VoiceCommandOutcome(false, "MicDrop is paused.", UiText.Res(R.string.voice_notice_phase_paused))
    else -> sessionUnavailableReply()
}

// Resume either queues Play during teardown or starts a new worker with a new token.
internal fun SessionView.duplexResumeFailure(): VoiceCommandOutcome? = when (phase) {
    SessionPhase.PAUSING, SessionPhase.CONNECTING, SessionPhase.PLAYING -> null
    else -> unavailableDuplexReply(this)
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
        locked -> REFUSAL_LOCKED
        revision != currentRevision -> REFUSAL_SAVED_CHANGED
        output != current.outputEnabled || microphone != current.microphoneEnabled -> REFUSAL_AUDIO_CHANGED
        else -> null
    }

    companion object {
        internal const val REFUSAL_LOCKED = "Unlock your phone first."
        internal const val REFUSAL_SAVED_CHANGED = "The saved computer changed. Try again."
        internal const val REFUSAL_AUDIO_CHANGED = "Audio settings changed. Check your choices and try again."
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
    private val punctuation = Regex("[^\\p{L}\\p{Nd} ]")

    fun parse(raw: String?): VoiceCommandAction? {
        if (raw.isNullOrBlank() || raw.length > MAX_LENGTH) return null
        val normalized = raw
            .lowercase(Locale.ROOT)
            .replace(punctuation, " ")
            .replace(whitespace, " ")
            .trim()
        return when (normalized) {
            "connect", "start", "connect micdrop", "start micdrop",
            "connect mic drop", "start mic drop",
            "conectar", "iniciar", "conectar micdrop", "iniciar micdrop",
            "conectar mic drop", "iniciar mic drop",
            "verbinden", "starten", "micdrop verbinden", "micdrop starten",
            "mic drop verbinden", "mic drop starten",
            "接続", "開始", "micdropに接続", "micdropを開始",
            "micdrop 接続", "micdrop 開始" -> VoiceCommandAction.CONNECT
            "stop", "disconnect", "stop micdrop", "disconnect micdrop",
            "stop mic drop", "disconnect mic drop",
            "detener", "desconectar", "detener micdrop", "desconectar micdrop",
            "detener mic drop", "desconectar mic drop",
            "stoppen", "trennen", "micdrop stoppen", "micdrop trennen",
            "mic drop stoppen", "mic drop trennen",
            "停止", "切断", "micdropを停止", "micdropを切断",
            "micdrop 停止", "micdrop 切断" -> VoiceCommandAction.STOP
            "pause", "pause playback", "pause micdrop", "pause mic drop",
            "pausar", "pausar reproducción", "pausar micdrop", "pausar mic drop",
            "pausieren", "wiedergabe pausieren", "micdrop pausieren", "mic drop pausieren",
            "一時停止", "再生を一時停止", "micdropを一時停止" -> VoiceCommandAction.PAUSE
            "resume", "resume playback", "resume micdrop", "resume mic drop",
            "reanudar", "reanudar reproducción", "reanudar micdrop", "reanudar mic drop",
            "fortsetzen", "wiedergabe fortsetzen", "micdrop fortsetzen", "mic drop fortsetzen",
            "再開", "再生を再開", "micdropを再開" -> VoiceCommandAction.RESUME
            "mute", "mute mic", "mute microphone", "mute micdrop", "mute mic drop",
            "mute microphone in micdrop",
            "silenciar", "silenciar micro", "silenciar micrófono", "silenciar micdrop",
            "silenciar mic drop", "silenciar micrófono en micdrop",
            "stummschalten", "mikrofon stummschalten", "micdrop stummschalten", "mic drop stummschalten",
            "ミュート", "マイクをミュート", "micdropをミュート", "micdrop ミュート" -> VoiceCommandAction.MUTE
            "unmute", "unmute mic", "unmute microphone", "unmute micdrop", "unmute mic drop",
            "unmute microphone in micdrop",
            "activar micro", "activar micrófono", "desilenciar", "desilenciar micrófono",
            "activar micrófono en micdrop",
            "stummschaltung aufheben", "mikrofon aktivieren", "mikrofon stummschaltung aufheben",
            "micdrop mikrofon aktivieren",
            "ミュート解除", "マイクのミュート解除", "マイクのミュートを解除", "micdropのミュート解除" -> VoiceCommandAction.UNMUTE
            "deafen", "deafen micdrop", "deafen mic drop",
            "ensordecer", "ensordecer micdrop", "ensordecer mic drop",
            "taub schalten", "micdrop taub schalten", "mic drop taub schalten",
            "消音", "micdropを消音", "micdrop 消音" -> VoiceCommandAction.DEAFEN
            "undeafen", "undeafen micdrop", "undeafen mic drop",
            "dejar de ensordecer", "quitar ensordecimiento", "reactivar audio", "reactivar audio en micdrop",
            "taubschaltung aufheben", "ton wiederherstellen", "micdrop ton wiederherstellen",
            "消音解除", "消音を解除", "micdropの消音解除", "micdropの消音を解除" -> VoiceCommandAction.UNDEAFEN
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
            return VoiceCommandPlan(null, VoiceCommandOutcome(false, "MicDrop setup is in progress. Try again in a moment.",
                UiText.Res(R.string.voice_setup_in_progress)))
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
        if (state.localOutputTest) return VoiceCommandPlan(null,
            VoiceCommandOutcome(false, LOCAL_TEST_BUSY, UiText.Res(R.string.voice_local_test_busy)))
        if (state.busyConnecting) {
            return VoiceCommandPlan(
                null,
                VoiceCommandOutcome(false, "MicDrop setup is in progress. Try again in a moment.",
                    UiText.Res(R.string.voice_setup_in_progress))
            )
        }
        state.microphone.resumeIssue?.let {
            val res = if (state.microphone.needsResumeOutput) R.string.mic_resume_choose_output else R.string.mic_resume_choose_input
            return VoiceCommandPlan(null, VoiceCommandOutcome(false, it, UiText.Res(res)))
        }
        if (state.microphone.canResume) {
            return VoiceCommandPlan(
                VoiceCommandEffect.ResumeDuplex,
                VoiceCommandOutcome(true, "Resuming MicDrop.", UiText.Res(R.string.voice_resuming))
            )
        }
        if (!state.microphone.ownsSession && state.session.retained &&
            state.session.phase in listOf(SessionPhase.PAUSED, SessionPhase.INTERRUPTED, SessionPhase.PAUSING)
        ) {
            state.session.playbackResumeIssue?.let {
                return VoiceCommandPlan(null, VoiceCommandOutcome(false, it, UiText.Res(R.string.playback_resume_choose_output)))
            }
            return VoiceCommandPlan(
                VoiceCommandEffect.ResumePlayback,
                VoiceCommandOutcome(true, "Resuming MicDrop.", UiText.Res(R.string.voice_resuming))
            )
        }
        val activePhase = if (state.microphone.ownsSession) state.microphone.session.phase else state.session.phase
        if (state.microphone.ownsSession || state.session.busy) {
            if (activePhase == SessionPhase.STOPPING) {
                return VoiceCommandPlan(
                    null,
                    VoiceCommandOutcome(false, "MicDrop is stopping. Try again in a moment.",
                        UiText.Res(R.string.voice_stopping_wait))
                )
            }
            val (message, resId) = when (activePhase) {
                SessionPhase.CONNECTING -> "MicDrop is already connecting." to R.string.voice_already_connecting
                SessionPhase.SWITCHING -> "MicDrop is changing audio devices." to R.string.voice_changing_devices
                SessionPhase.RECOVERING -> "MicDrop is restoring the connection." to R.string.voice_restoring_connection
                SessionPhase.ROUTE_RECOVERING -> "MicDrop is restoring the audio device." to R.string.voice_restoring_device
                else -> "MicDrop is already connected." to R.string.voice_already_connected
            }
            return VoiceCommandPlan(null, VoiceCommandOutcome(true, message, UiText.Res(resId)))
        }
        if (!state.hasSavedConnection) {
            return VoiceCommandPlan(
                null,
                VoiceCommandOutcome(false, "No paired computer is saved yet. Open MicDrop and pair with your computer first.",
                    UiText.Res(R.string.voice_no_paired))
            )
        }
        return VoiceCommandPlan(VoiceCommandEffect.ConnectSaved,
            VoiceCommandOutcome(true, "Connecting MicDrop.", UiText.Res(R.string.voice_connecting)))
    }

    private fun planPause(state: VoiceCommandState): VoiceCommandPlan {
        if (state.microphone.ownsSession) {
            return VoiceCommandPlan(
                null,
                VoiceCommandOutcome(false, "Pause is only available in listen-only mode. Say Mute, Deafen, or Stop MicDrop instead.",
                    UiText.Res(R.string.voice_pause_listen_only))
            )
        }
        if (!state.session.retained) {
            return VoiceCommandPlan(null, VoiceCommandOutcome(false, "MicDrop is not connected.",
                UiText.Res(R.string.voice_not_connected)))
        }
        if (state.session.phase == SessionPhase.PAUSED) {
            return VoiceCommandPlan(null, VoiceCommandOutcome(true, "MicDrop is already paused.",
                UiText.Res(R.string.voice_already_paused)))
        }
        if (state.session.phase == SessionPhase.STOPPING) {
            return VoiceCommandPlan(null, VoiceCommandOutcome(false, "MicDrop is stopping.",
                UiText.Res(R.string.voice_stopping)))
        }
        return VoiceCommandPlan(VoiceCommandEffect.PausePlayback,
            VoiceCommandOutcome(true, "Paused MicDrop.", UiText.Res(R.string.voice_paused)))
    }

    private fun planStop(state: VoiceCommandState): VoiceCommandPlan {
        if (state.microphone.ownsSession || state.session.retained || state.busyConnecting || state.localOutputTest) {
            val activePhase = if (state.microphone.ownsSession) state.microphone.session.phase else state.session.phase
            if (activePhase == SessionPhase.STOPPING) {
                return VoiceCommandPlan(null, VoiceCommandOutcome(true, "MicDrop is already stopping.",
                    UiText.Res(R.string.voice_already_stopping)))
            }
            return VoiceCommandPlan(VoiceCommandEffect.Stop,
                VoiceCommandOutcome(true, "Stopped MicDrop.", UiText.Res(R.string.voice_stopped)))
        }
        return VoiceCommandPlan(null, VoiceCommandOutcome(true, "MicDrop is already stopped.",
            UiText.Res(R.string.voice_already_stopped)))
    }

    private fun planMute(state: VoiceCommandState): VoiceCommandPlan {
        if (state.microphone.ownsSession) {
            if (state.microphone.muted) {
                return VoiceCommandPlan(null, VoiceCommandOutcome(true, "MicDrop microphone is already muted.",
                    UiText.Res(R.string.voice_mic_already_muted)))
            }
            if (state.microphone.canSetMuted(true)) {
                return VoiceCommandPlan(
                    VoiceCommandEffect.SetMicrophoneMuted(true),
                    VoiceCommandOutcome(true, "Muted MicDrop microphone.", UiText.Res(R.string.voice_mic_muted))
                )
            }
            return VoiceCommandPlan(null, VoiceCommandOutcome(false, "MicDrop microphone cannot be muted right now.",
                UiText.Res(R.string.voice_mic_cannot_mute)))
        }
        if (state.session.retained) {
            return VoiceCommandPlan(
                null,
                VoiceCommandOutcome(true, "MicDrop is in listen-only mode, so your microphone is already off.",
                    UiText.Res(R.string.voice_mic_listen_only_off))
            )
        }
        if (!state.preferences.microphoneEnabled) {
            return VoiceCommandPlan(
                null,
                VoiceCommandOutcome(true, "MicDrop microphone is already muted for the next connection.",
                    UiText.Res(R.string.voice_mic_already_muted_next))
            )
        }
        return VoiceCommandPlan(
            VoiceCommandEffect.UpdatePreferences(outputEnabled = null, microphoneEnabled = false),
            VoiceCommandOutcome(true, "Muted MicDrop microphone for the next connection.",
                UiText.Res(R.string.voice_mic_muted_next))
        )
    }

    // A phone setting can change without starting audio. Check the requested directions
    // after enabling output, since outputPaused hides holds while output is off.
    private fun VoiceCommandState.audioReply(
        mode: StreamMode, message: String, baseRes: Int, performed: Boolean = true
    ): VoiceCommandOutcome {
        val view = if (microphone.ownsSession) microphone.session else session
        val playbackHeld = mode.playback && view.copy(outputEnabled = true).outputPaused
        val micHeld = mode.microphone && view.microphoneHeld
        val hostMuted = view.hostMuted && mode.microphone
        val hostDeafened = view.hostDeafened && mode.playback
        val notice = when {
            view.phase != SessionPhase.PLAYING -> "MicDrop is ${view.phase.label.lowercase(Locale.US)}"
            playbackHeld && micHeld -> "Playback and microphone are paused"
            playbackHeld -> "Playback is paused"
            micHeld -> "Microphone is paused"
            else -> hostAudioNotice(view.hostMuted, view.hostDeafened, mode.playback, mode.microphone)
        }
        val uiNotice = when {
            view.phase != SessionPhase.PLAYING -> VoiceAudioNotice.Phase(view.phase)
            playbackHeld && micHeld -> VoiceAudioNotice.PlaybackAndMicPaused
            playbackHeld -> VoiceAudioNotice.PlaybackPaused
            micHeld -> VoiceAudioNotice.MicPaused
            hostMuted || hostDeafened -> VoiceAudioNotice.Host(hostMuted, hostDeafened)
            else -> null
        }
        return VoiceCommandOutcome(performed, if (notice == null) message else "$message $notice.",
            UiText.VoiceAudioReply(baseRes, uiNotice))
    }

    private fun planUnmute(state: VoiceCommandState): VoiceCommandPlan {
        if (state.microphone.ownsSession) {
            if (!state.microphone.muted) {
                return VoiceCommandPlan(null,
                    state.audioReply(StreamMode.MICROPHONE, "Microphone is already unmuted on this phone.",
                        R.string.voice_mic_already_unmuted))
            }
            if (state.microphone.canSetMuted(false)) {
                return VoiceCommandPlan(
                    VoiceCommandEffect.SetMicrophoneMuted(false),
                    state.audioReply(StreamMode.MICROPHONE, "Unmuted the microphone on this phone.",
                        R.string.voice_mic_unmuted)
                )
            }
            return VoiceCommandPlan(null, VoiceCommandOutcome(false, "MicDrop microphone cannot be unmuted right now.",
                UiText.Res(R.string.voice_mic_cannot_unmute)))
        }
        if (state.session.retained) {
            return VoiceCommandPlan(
                null,
                VoiceCommandOutcome(
                    false,
                    "This session started without a microphone. Stop MicDrop, unmute, and connect again to talk.",
                    UiText.Res(R.string.voice_mic_no_mic_session)
                )
            )
        }
        if (state.preferences.microphoneEnabled) {
            return VoiceCommandPlan(
                null,
                VoiceCommandOutcome(true, "Send microphone is already enabled for the next connection.",
                    UiText.Res(R.string.voice_mic_already_enabled_next))
            )
        }
        return VoiceCommandPlan(
            VoiceCommandEffect.UpdatePreferences(outputEnabled = null, microphoneEnabled = true),
            VoiceCommandOutcome(true, "Enabled MicDrop microphone for the next connection.",
                UiText.Res(R.string.voice_mic_enabled_next))
        )
    }

    private fun planDeafen(state: VoiceCommandState): VoiceCommandPlan {
        if (state.microphone.ownsSession) {
            if (state.microphone.mode == StreamMode.DUPLEX) {
                val canOutput = state.microphone.session.canSetOutput
                val needsOutputOff = state.microphone.session.outputEnabled
                val needsMicMute = !state.microphone.muted
                if (!needsOutputOff && !needsMicMute) {
                    return VoiceCommandPlan(null, VoiceCommandOutcome(true, "MicDrop is already deafened.",
                        UiText.Res(R.string.voice_already_deafened)))
                }
                val muteArg = if (needsMicMute && state.microphone.canSetMuted(true)) true else null
                if (canOutput && (needsOutputOff || muteArg != null)) {
                    val partial = needsMicMute && muteArg == null
                    val message = if (partial) {
                        "Silenced desktop audio, but microphone could not be muted right now."
                    } else {
                        "Deafened MicDrop. Desktop audio is silenced and your microphone is muted."
                    }
                    val uiRes = if (partial) R.string.voice_deafened_partial else R.string.voice_deafened_duplex
                    return VoiceCommandPlan(
                        VoiceCommandEffect.SetDeafened(outputEnabled = false, microphoneMuted = muteArg),
                        VoiceCommandOutcome(!partial, message, UiText.Res(uiRes))
                    )
                }
                if (muteArg != null) {
                    return VoiceCommandPlan(
                        VoiceCommandEffect.SetMicrophoneMuted(muteArg),
                        VoiceCommandOutcome(true, "Muted MicDrop microphone.", UiText.Res(R.string.voice_mic_muted))
                    )
                }
                return VoiceCommandPlan(null, VoiceCommandOutcome(false, "MicDrop cannot be deafened right now.",
                    UiText.Res(R.string.voice_cannot_deafen)))
            }
            if (state.microphone.muted) {
                return VoiceCommandPlan(
                    null,
                    VoiceCommandOutcome(true, "MicDrop microphone is already muted. Desktop audio is off in this session.",
                        UiText.Res(R.string.voice_mic_already_muted_no_audio))
                )
            }
            if (state.microphone.canSetMuted(true)) {
                return VoiceCommandPlan(
                    VoiceCommandEffect.SetMicrophoneMuted(true),
                    VoiceCommandOutcome(true, "Muted MicDrop microphone. Desktop audio is off in this session.",
                        UiText.Res(R.string.voice_mic_muted_no_audio))
                )
            }
            return VoiceCommandPlan(null, VoiceCommandOutcome(false, "MicDrop microphone cannot be muted right now.",
                UiText.Res(R.string.voice_mic_cannot_mute)))
        }
        if (state.session.retained) {
            if (!state.session.outputEnabled) {
                return VoiceCommandPlan(null, VoiceCommandOutcome(true, "MicDrop is already deafened.",
                    UiText.Res(R.string.voice_already_deafened)))
            }
            if (state.session.canSetOutput) {
                return VoiceCommandPlan(
                    VoiceCommandEffect.SetOutputEnabled(false),
                    VoiceCommandOutcome(true, "Deafened MicDrop. Desktop audio is silenced.",
                        UiText.Res(R.string.voice_deafened_playback))
                )
            }
            return VoiceCommandPlan(null, VoiceCommandOutcome(false, "MicDrop cannot be deafened right now.",
                UiText.Res(R.string.voice_cannot_deafen)))
        }
        if (!state.preferences.outputEnabled && !state.preferences.microphoneEnabled) {
            return VoiceCommandPlan(
                null,
                VoiceCommandOutcome(true, "MicDrop is already deafened for the next connection.",
                    UiText.Res(R.string.voice_already_deafened_next))
            )
        }
        return VoiceCommandPlan(
            VoiceCommandEffect.UpdatePreferences(outputEnabled = false, microphoneEnabled = false),
            VoiceCommandOutcome(true, "Deafened MicDrop for the next connection.",
                UiText.Res(R.string.voice_deafened_next))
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
                        state.audioReply(StreamMode.DUPLEX, "MicDrop is already undeafened on this phone.",
                            R.string.voice_already_undeafened))
                }
                val muteArg = if (needsMicUnmute && state.microphone.canSetMuted(false)) false else null
                if (canOutput && (needsOutputOn || muteArg != null)) {
                    val partial = needsMicUnmute && muteArg == null
                    val outcome = if (partial) {
                        state.audioReply(StreamMode.PLAYBACK,
                            "Enabled desktop audio. Microphone is still updating. Try Unmute in a moment.",
                            R.string.voice_undeafened_partial, performed = false)
                    } else {
                        state.audioReply(StreamMode.DUPLEX, "Enabled desktop audio and microphone on this phone.",
                            R.string.voice_undeafened_duplex)
                    }
                    return VoiceCommandPlan(
                        VoiceCommandEffect.SetDeafened(outputEnabled = true, microphoneMuted = muteArg),
                        outcome
                    )
                }
                if (muteArg != null) {
                    return VoiceCommandPlan(
                        VoiceCommandEffect.SetMicrophoneMuted(muteArg),
                        state.audioReply(StreamMode.MICROPHONE, "Unmuted the microphone on this phone.",
                            R.string.voice_mic_unmuted)
                    )
                }
                return VoiceCommandPlan(null, VoiceCommandOutcome(false, "MicDrop cannot be undeafened right now.",
                    UiText.Res(R.string.voice_cannot_undeafen)))
            }
            if (!state.microphone.muted) {
                return VoiceCommandPlan(
                    null,
                    state.audioReply(
                        StreamMode.MICROPHONE,
                        "Microphone is already unmuted on this phone. Reconnect with Play desktop audio enabled to hear computer audio.",
                        R.string.voice_mic_already_unmuted_reconnect
                    )
                )
            }
            if (state.microphone.canSetMuted(false)) {
                return VoiceCommandPlan(
                    VoiceCommandEffect.SetMicrophoneMuted(false),
                    state.audioReply(
                        StreamMode.MICROPHONE,
                        "Unmuted the microphone on this phone. Reconnect with Play desktop audio enabled to hear computer audio.",
                        R.string.voice_mic_unmuted_reconnect
                    )
                )
            }
            return VoiceCommandPlan(null, VoiceCommandOutcome(false, "MicDrop microphone cannot be unmuted right now.",
                UiText.Res(R.string.voice_mic_cannot_unmute)))
        }
        if (state.session.retained) {
            if (state.session.outputEnabled) {
                return VoiceCommandPlan(null,
                    state.audioReply(StreamMode.PLAYBACK, "Desktop audio is already enabled on this phone.",
                        R.string.voice_audio_already_enabled))
            }
            if (state.session.canSetOutput) {
                return VoiceCommandPlan(
                    VoiceCommandEffect.SetOutputEnabled(true),
                    state.audioReply(StreamMode.PLAYBACK, "Enabled desktop audio on this phone.",
                        R.string.voice_audio_enabled)
                )
            }
            return VoiceCommandPlan(null, VoiceCommandOutcome(false, "MicDrop cannot be undeafened right now.",
                UiText.Res(R.string.voice_cannot_undeafen)))
        }
        if (state.preferences.outputEnabled && state.preferences.microphoneEnabled) {
            return VoiceCommandPlan(
                null,
                VoiceCommandOutcome(true, "Desktop audio and microphone are already enabled for the next connection.",
                    UiText.Res(R.string.voice_both_already_enabled_next))
            )
        }
        return VoiceCommandPlan(
            VoiceCommandEffect.UpdatePreferences(outputEnabled = true, microphoneEnabled = true),
            VoiceCommandOutcome(true, "Undeafened MicDrop. Desktop audio and microphone are enabled for the next connection.",
                UiText.Res(R.string.voice_undeafened_next))
        )
    }
}
