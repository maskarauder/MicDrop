package com.maskarauder.micdrop

import android.content.Context
import android.content.Intent

// Process-local main-thread registry so privileged Android AppFunctions can control
// live PlaybackService and MicrophoneService instances without exported receivers.
internal object VoiceSessionBridge {
    private var playbackService: PlaybackService? = null
    private var microphoneService: MicrophoneService? = null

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

    fun executeFromAppFunction(context: Context, action: VoiceCommandAction): VoiceCommandOutcome {
        val appContext = context.applicationContext ?: context
        val playback = playbackService
        val microphone = microphoneService
        val session = playback?.currentViewForVoice() ?: restoredPausedSession(appContext)
        val micView = microphone?.currentViewForVoice() ?: MicrophoneView()
        val preferences = AppAudioSettings.load(appContext)
        val saved = SavedConnections.get(appContext)
        // If SavedConnections is still finishing its cold-start disk/keystore load, allow
        // foreground handoff so MainActivity waits for load completion before connecting.
        val hasSavedOrLoading = saved.connection() != null || saved.isWorkingForVoice()

        val state = VoiceCommandState(
            session = session,
            microphone = micView,
            preferences = preferences,
            hasSavedConnection = hasSavedOrLoading,
            busyConnecting = false
        )
        val plan = VoiceCommandPlanner.plan(action, state)
        val effect = plan.effect ?: return plan.outcome
        return when (effect) {
            VoiceCommandEffect.ConnectSaved -> launchForegroundCommand(appContext, VoiceCommandAction.CONNECT)
            VoiceCommandEffect.ResumeDuplex -> launchForegroundCommand(appContext, VoiceCommandAction.RESUME)
            VoiceCommandEffect.ResumePlayback -> {
                if (playback != null) {
                    playback.resumeFromVoice()
                    plan.outcome
                } else {
                    launchForegroundCommand(appContext, VoiceCommandAction.RESUME)
                }
            }
            VoiceCommandEffect.PausePlayback -> {
                if (playback != null) {
                    playback.pauseFromActivity()
                    plan.outcome
                } else {
                    VoiceCommandOutcome(false, "MicDrop is not connected.")
                }
            }
            VoiceCommandEffect.Stop -> {
                when {
                    micView.ownsSession && microphone != null -> microphone.stopFromActivity()
                    playback != null && session.retained -> playback.stopFromActivity()
                    else -> PausedPlayback.clear(appContext)
                }
                plan.outcome
            }
            is VoiceCommandEffect.SetMicrophoneMuted -> {
                if (microphone != null) {
                    microphone.setMuted(effect.muted)
                    plan.outcome
                } else {
                    VoiceCommandOutcome(false, "MicDrop microphone session is not active.")
                }
            }
            is VoiceCommandEffect.SetOutputEnabled -> {
                when {
                    micView.ownsSession && microphone != null -> microphone.setOutputEnabled(effect.enabled)
                    playback != null -> playback.setOutputEnabled(effect.enabled)
                    else -> return VoiceCommandOutcome(false, "MicDrop playback session is not active.")
                }
                plan.outcome
            }
            is VoiceCommandEffect.SetDeafened -> {
                if (microphone != null) {
                    microphone.setOutputEnabled(effect.outputEnabled)
                    effect.microphoneMuted?.let { microphone.setMuted(it) }
                    plan.outcome
                } else {
                    VoiceCommandOutcome(false, "MicDrop session is not active.")
                }
            }
            is VoiceCommandEffect.UpdatePreferences -> {
                AppAudioSettings.update(appContext) { previous ->
                    previous.copy(
                        outputEnabled = effect.outputEnabled ?: previous.outputEnabled,
                        microphoneEnabled = effect.microphoneEnabled ?: previous.microphoneEnabled
                    )
                }
                plan.outcome
            }
        }
    }

    private fun restoredPausedSession(context: Context): SessionView {
        val ticket = PausedPlayback.ticket(context) ?: return SessionView()
        val lifecycle = SessionLifecycle()
        ticket.restorePause(lifecycle, AppAudioSettings.output(context))
        return lifecycle.view.copy(outputEnabled = AppAudioSettings.load(context).outputEnabled)
    }

    private fun launchForegroundCommand(context: Context, action: VoiceCommandAction): VoiceCommandOutcome {
        val intent = Intent(context, MainActivity::class.java)
            .setAction(VoiceCommand.ACTION_VOICE_COMMAND)
            .putExtra(VoiceCommand.EXTRA_VOICE_COMMAND, action.name)
            .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_SINGLE_TOP)
        return try {
            context.startActivity(intent)
            val label = if (action == VoiceCommandAction.RESUME) "Resuming MicDrop." else "Opening MicDrop to connect."
            VoiceCommandOutcome(true, label)
        } catch (_: RuntimeException) {
            VoiceCommandOutcome(false, "Open MicDrop to connect.")
        }
    }
}
