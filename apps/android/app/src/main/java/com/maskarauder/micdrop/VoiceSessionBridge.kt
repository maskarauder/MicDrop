package com.maskarauder.micdrop

import android.app.KeyguardManager
import android.content.Context
import android.content.Intent

// Process-local main-thread registry so privileged Android AppFunctions can control
// live PlaybackService and MicrophoneService instances without exported receivers.
internal object VoiceSessionBridge {
    val handoff = VoiceCommandHandoff { android.os.SystemClock.elapsedRealtime() }
    internal var deviceLockedCheck: (Context) -> Boolean = { context ->
        val keyguard = context.getSystemService(KeyguardManager::class.java)
        keyguard != null && (keyguard.isDeviceLocked || keyguard.isKeyguardLocked)
    }
    private var playbackService: PlaybackService? = null
    private var microphoneService: MicrophoneService? = null

    fun blockedByLock(context: Context, effect: VoiceCommandEffect): Boolean =
        VoiceCommandPlanner.requiresUnlock(effect) && deviceLockedCheck(context)

    fun registerPlayback(service: PlaybackService) {
        playbackService = service
    }

    fun unregisterPlayback(service: PlaybackService) {
        if (playbackService === service) playbackService = null
    }

    fun registerMicrophone(service: MicrophoneService) {
        microphoneService = service
    }

    fun unregisterMicrophone(service: MicrophoneService) {
        if (microphoneService === service) microphoneService = null
    }

    internal fun planForSession(
        action: VoiceCommandAction, state: VoiceCommandState, restoredPlayback: Boolean, locked: Boolean,
        hadMicrophoneSession: Boolean = false
    ): VoiceCommandPlan {
        // If this command ended the duplex pause, only a new request can use the
        // saved computer or change idle preferences. Stop and Pause keep their normal scope.
        if (hadMicrophoneSession && state.microphone.mode == StreamMode.DUPLEX &&
            state.microphone.session.phase == SessionPhase.ENDED &&
            action != VoiceCommandAction.STOP && action != VoiceCommandAction.PAUSE
        ) {
            return VoiceCommandPlan(null, VoiceCommandOutcome(false, "Listen & talk pause ended after 5 minutes.",
                UiText.Res(R.string.mic_pause_expired_no_action)))
        }
        // AppFunctions can run while a permission or confirmation dialog covers MainActivity.
        // Stop has already cancelled the pending setup before taking its snapshot.
        val current = state.copy(
            busyConnecting = state.busyConnecting || (action != VoiceCommandAction.STOP && handoff.setupPending()),
            localOutputTest = state.localOutputTest || handoff.localOutputTestRunning()
        )
        val requested = VoiceCommandPlanner.plan(action, current)
        val effect = requested.effect
        // A paused card can outlive PlaybackService. Its next onCreate reads the
        // saved output choice. Keep the ticket, speaker protection and mic choice.
        val plan = if (restoredPlayback && state.session.phase == SessionPhase.PAUSED &&
            !state.microphone.ownsSession && effect is VoiceCommandEffect.SetOutputEnabled
        ) {
            val setting = if (effect.enabled) "enabled" else "disabled"
            val uiRes = if (effect.enabled) R.string.voice_audio_enabled_paused else R.string.voice_audio_disabled_paused
            VoiceCommandPlan(
                VoiceCommandEffect.UpdatePreferences(outputEnabled = effect.enabled, microphoneEnabled = null),
                VoiceCommandOutcome(true, "Desktop audio is $setting. MicDrop is paused.", UiText.Res(uiRes))
            )
        } else requested
        if (locked && plan.effect is VoiceCommandEffect.UpdatePreferences) {
            return VoiceCommandPlan(null, VoiceCommandOutcome(false, "Unlock your phone first.",
                UiText.Res(R.string.voice_unlock_first)))
        }
        return plan
    }

    // A cold Stop may have no service yet. Discard only the paused ticket, never the saved computer.
    internal fun stopRetainedSession(state: VoiceCommandState, stopPlayback: (() -> Unit)?,
        stopMicrophone: (() -> Unit)?, clearTicket: () -> Unit) {
        when {
            state.microphone.ownsSession && stopMicrophone != null -> stopMicrophone()
            state.session.retained -> if (stopPlayback != null) stopPlayback() else clearTicket()
        }
    }

    fun executeFromAppFunction(context: Context, action: VoiceCommandAction): VoiceCommandOutcome {
        val appContext = context.applicationContext ?: context
        val locked = deviceLockedCheck(appContext)
        if (locked && VoiceCommandPlanner.requiresUnlock(action)) {
            return unlockRequired()
        }
        // Cancel setup before reading service state. A permission or pairing callback
        // may be ready even when there is no service-owned session to stop yet.
        var cancelledSetup = action == VoiceCommandAction.STOP && handoff.stop()
        val playback = playbackService
        val microphone = microphoneService
        val ticket = if (playback == null) PausedPlayback.ticket(appContext) else null
        val session = playback?.currentViewForVoice() ?: restoredPausedSession(appContext, ticket)
        // The view read checks elapsed time and can finish a pause before its delayed timer runs.
        val microphoneToken = microphone?.outputActionToken()
        val micView = microphone?.currentViewForVoice() ?: MicrophoneView()
        if (action == VoiceCommandAction.PAUSE && !micView.ownsSession) {
            (playback?.outputActionToken() ?: ticket?.id)?.let(handoff::cancelPlaybackResume)
        }
        val preferences = AppAudioSettings.load(appContext)
        val saved = SavedConnections.get(appContext)
        val pairing = saved.isPairingForVoice()
        if (action == VoiceCommandAction.STOP && pairing) {
            saved.cancelPairing()
            cancelledSetup = true
        }
        // If SavedConnections is still finishing its cold-start disk/keystore load, allow
        // foreground handoff so MainActivity waits for load completion before connecting.
        val hasSavedOrLoading = saved.connection() != null || (saved.isWorkingForVoice() && !pairing)

        val state = VoiceCommandState(
            session = session,
            microphone = micView,
            preferences = preferences,
            hasSavedConnection = hasSavedOrLoading,
            busyConnecting = cancelledSetup || (action != VoiceCommandAction.STOP && pairing)
        )
        val plan = planForSession(action, state, restoredPlayback = ticket != null, locked = locked,
            hadMicrophoneSession = microphoneToken != null)
        val effect = plan.effect ?: return plan.outcome
        val result = when (effect) {
            VoiceCommandEffect.ConnectSaved -> {
                val revision = saved.revisionForVoiceStart()
                    ?: return VoiceCommandOutcome(false, "MicDrop setup is in progress. Try again in a moment.",
                        UiText.Res(R.string.voice_setup_in_progress))
                launchForegroundCommand(appContext, VoiceCommandHandoff.Target.Saved(VoiceStart(revision, preferences)))
            }
            VoiceCommandEffect.ResumeDuplex -> {
                val token = microphoneToken ?: return unavailableDuplexReply()
                launchForegroundCommand(appContext, VoiceCommandHandoff.Target.Paused(StreamMode.DUPLEX, token))
            }
            VoiceCommandEffect.ResumePlayback -> {
                if (playback != null) {
                    if (blockedByLock(appContext, effect)) return unlockRequired()
                    playback.resumeFromVoice()
                    playback.currentViewForVoice().playbackResumeFailureReply() ?: plan.outcome
                } else {
                    val token = ticket?.id
                        ?: return VoiceCommandOutcome(false, "This MicDrop session is no longer available.",
                            UiText.Res(R.string.voice_session_unavailable))
                    launchForegroundCommand(appContext, VoiceCommandHandoff.Target.Paused(StreamMode.PLAYBACK, token))
                }
            }
            VoiceCommandEffect.PausePlayback -> {
                if (playback != null) {
                    playback.pauseFromActivity()
                    plan.afterPause(playback.currentViewForVoice().phase)
                } else {
                    VoiceCommandOutcome(false, "MicDrop is not connected.", UiText.Res(R.string.voice_not_connected))
                }
            }
            VoiceCommandEffect.Stop -> {
                stopRetainedSession(state, playback?.let { it::stopFromActivity },
                    microphone?.let { it::stopFromActivity }) { PausedPlayback.clear(appContext) }
                plan.outcome
            }
            is VoiceCommandEffect.SetMicrophoneMuted -> {
                if (microphone != null) {
                    if (blockedByLock(appContext, effect)) return unlockRequired()
                    microphone.setMuted(effect.muted)
                    plan.outcome
                } else {
                    VoiceCommandOutcome(false, "MicDrop microphone session is not active.",
                        UiText.Res(R.string.voice_mic_session_not_active))
                }
            }
            is VoiceCommandEffect.SetOutputEnabled -> {
                if (blockedByLock(appContext, effect)) return unlockRequired()
                when {
                    micView.ownsSession && microphone != null -> microphone.setOutputEnabled(effect.enabled)
                    playback != null -> playback.setOutputEnabled(effect.enabled)
                    else -> return VoiceCommandOutcome(false, "MicDrop playback session is not active.",
                        UiText.Res(R.string.voice_playback_session_not_active))
                }
                plan.outcome
            }
            is VoiceCommandEffect.SetDeafened -> {
                if (microphone != null) {
                    if (blockedByLock(appContext, effect)) return unlockRequired()
                    microphone.setOutputEnabled(effect.outputEnabled)
                    effect.microphoneMuted?.let { microphone.setMuted(it) }
                    plan.outcome
                } else {
                    VoiceCommandOutcome(false, "MicDrop session is not active.",
                        UiText.Res(R.string.voice_session_not_active))
                }
            }
            is VoiceCommandEffect.UpdatePreferences -> {
                if (blockedByLock(appContext, effect)) return unlockRequired()
                AppAudioSettings.update(appContext) { previous ->
                    previous.copy(
                        outputEnabled = effect.outputEnabled ?: previous.outputEnabled,
                        microphoneEnabled = effect.microphoneEnabled ?: previous.microphoneEnabled
                    )
                }
                plan.outcome
            }
        }
        if (micView.duplexPaused && (effect is VoiceCommandEffect.SetMicrophoneMuted ||
                effect is VoiceCommandEffect.SetDeafened)) {
            return plan.afterAudioChange(microphoneToken, microphoneService?.outputActionToken()) {
                if (microphoneService === microphone) microphone?.currentViewForVoice()?.session else null
            }
        }
        return result
    }

    private fun restoredPausedSession(context: Context, ticket: ResumeTicket?): SessionView {
        if (ticket == null) return SessionView()
        val lifecycle = SessionLifecycle()
        val output = AppAudioSettings.output(context)
        ticket.restorePause(lifecycle, output)
        return lifecycle.view.copy(outputEnabled = AppAudioSettings.load(context).outputEnabled, outputSelection = output)
    }

    private fun unlockRequired() = VoiceCommandOutcome(false, "Unlock your phone first.",
        UiText.Res(R.string.voice_unlock_first))

    private fun launchForegroundCommand(context: Context, target: VoiceCommandHandoff.Target): VoiceCommandOutcome {
        val action = target.action
        if (deviceLockedCheck(context)) return unlockRequired()
        if (target is VoiceCommandHandoff.Target.Paused && target.mode == StreamMode.DUPLEX) {
            // Planning and the lock check can use the last millisecond of the pause.
            val owner = microphoneService ?: return unavailableDuplexReply()
            if (owner.outputActionToken() != target.token) return unavailableDuplexReply()
            val latest = owner.currentViewForVoice()
            if (!latest.canResume) return unavailableDuplexReply(latest.session)
        }
        val id = handoff.begin(target)
        val intent = Intent(context, MainActivity::class.java)
            .putExtra(VoiceCommandHandoff.EXTRA_ID, id)
            .setAction(VoiceCommand.ACTION_VOICE_COMMAND)
            .putExtra(VoiceCommand.EXTRA_VOICE_COMMAND, action.name)
            .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_SINGLE_TOP)
        return try {
            context.startActivity(intent)
            val label = if (action == VoiceCommandAction.RESUME) "Resuming MicDrop." else "Opening MicDrop to connect."
            val uiRes = if (action == VoiceCommandAction.RESUME) R.string.voice_resuming else R.string.voice_opening_to_connect
            VoiceCommandOutcome(true, label, UiText.Res(uiRes))
        } catch (_: RuntimeException) {
            handoff.abandon(id)
            VoiceCommandOutcome(false, "Open MicDrop to connect.", UiText.Res(R.string.voice_open_to_connect))
        }
    }
}
