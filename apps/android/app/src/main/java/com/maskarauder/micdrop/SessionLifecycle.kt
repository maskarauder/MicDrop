package com.maskarauder.micdrop

// Shown for a manual or restored pause. Play is the media control that resumes it.
internal const val PAUSED_MESSAGE = "Paused. Play reconnects to live audio."

internal fun duplexPausedMessage(automatic: Boolean): String =
    "Listen & talk paused for phone audio. " + if (automatic) "Will resume when focus returns (up to 5 minutes)."
    else "Tap Resume listen & talk when ready (within 5 minutes)."

internal enum class SessionPhase(val label: String) {
    IDLE("Ready"), CONNECTING("Connecting"), PLAYING("Playing"),
    RECOVERING("Recovering connection"), ROUTE_RECOVERING("Restoring selected headset"), PAUSING("Pausing"), PAUSED("Paused"),
    INTERRUPTED("Waiting for audio focus"), SWITCHING("Changing audio device"), STOPPING("Stopping"), ENDED("Stopped")
}

internal enum class StopReason(val wire: String, val message: String) {
    USER("user_stop", "Stopped."),
    PAUSE("user_pause", "Paused."),
    FOCUS("focus_loss", "Stopped after audio focus changed. Use Reconnect when ready."),
    FOCUS_TRANSIENT("focus_loss_transient", "Temporarily interrupted by audio focus."),
    FOCUS_PERMANENT("focus_loss_permanent", "Another app took audio focus. Tap Play to resume."),
    OUTPUT("output_lost", "Stopped because the audio output was disconnected. Choose an output and reconnect."),
    SERVICE("service_stopped", "Playback service stopped. Use Reconnect when ready."),
    FAILURE("connection_failed", "Connection ended. Use Reconnect when ready.");

    fun wireFor(lifecycleVersion: Int): String = if (lifecycleVersion >= 2) wire else when (this) {
        PAUSE -> USER.wire
        FOCUS_TRANSIENT, FOCUS_PERMANENT -> FOCUS.wire
        else -> wire
    }
}

// StreamReceiver appends the computer's confirmation after the first line.
internal fun String.withStopHeadline(headline: String): String {
    val feedback = substringAfter('\n', "")
    return if (feedback.isEmpty()) headline else "$headline\n$feedback"
}

internal data class StreamEnd(val reason: StopReason, val message: String, val diagnostics: String? = null,
    val uiMessage: UiText? = null, val uiConfirmation: UiText? = null) {
    // A worker failure can win the close race before the service sees its
    // callback. Otherwise use the requested stop and keep the worker's receipt.
    fun withRequestedStop(stop: StreamEnd?): StreamEnd {
        if (stop == null || reason == StopReason.FAILURE) return this
        return copy(reason = stop.reason, message = message.withStopHeadline(stop.message),
            uiMessage = stop.uiMessage ?: uiMessage)
    }
}

// A network hold can end before the microphone worker re-verifies capture.
// A shared headset stays silent through that check. Independent playback can resume.
internal data class AudioHolds(val microphone: Boolean, val output: Boolean) {
    companion object {
        fun from(sharedHold: Boolean, desiredMuted: Boolean, appliedMuted: Boolean?, playback: AudioOutputGate?) =
            AudioHolds(microphone = sharedHold || (!desiredMuted && appliedMuted == true),
                output = sharedHold || playback?.playbackHeld == true)
    }
}

internal data class SessionView(val phase: SessionPhase = SessionPhase.IDLE,
    val message: String = "Ready. Choose your output in Android’s media controls.",
    val diagnostics: String? = null, val destination: String = "", val failureId: String? = null,
    val discoveryRevision: Long? = null,
    // Playback retry advice only. No playback destination was set for microphone or duplex.
    val savedPlayback: Boolean? = null,
    val restoredPause: Boolean = false,
    val outputEnabled: Boolean = true, val outputSelection: OutputSelection = OutputSelection(),
    val outputPause: OutputPause? = null, val networkStatus: String = "",
    val outputChoiceRevision: Long = 0,
    val hostMuted: Boolean = false, val hostDeafened: Boolean = false,
    val audioHolds: AudioHolds? = null, val bluetoothRecoveryMs: Int? = null,
    val uiMessage: UiText? = null, val uiDestination: UiText? = null,
    val uiNetworkStatus: UiText? = null, val uiConfirmation: UiText? = null,
    val playbackSaveRevision: Long? = null) {
    val active: Boolean get() = phase in listOf(SessionPhase.CONNECTING, SessionPhase.PLAYING,
        SessionPhase.RECOVERING, SessionPhase.ROUTE_RECOVERING, SessionPhase.SWITCHING, SessionPhase.PAUSING, SessionPhase.STOPPING)
    val busy: Boolean get() = active || phase == SessionPhase.INTERRUPTED
    val retained: Boolean get() = busy || phase == SessionPhase.PAUSED
    val canSetOutput: Boolean get() = retained && phase != SessionPhase.STOPPING
    // Pausing already closed the worker's gates. Keep the card available
    // for a fresh choice, but disallow reuse during setup and replacement.
    val runningWithDevices: Boolean get() = active && phase != SessionPhase.PAUSING && phase != SessionPhase.STOPPING
    // The worker can open either gate before or after the queued phase update.
    // Without a live snapshot, keep the recovery phase's conservative readout.
    private val recovering get() = phase == SessionPhase.RECOVERING || phase == SessionPhase.ROUTE_RECOVERING
    val microphoneHeld: Boolean get() = audioHolds?.microphone ?: recovering
    private val outputHeld: Boolean get() = audioHolds?.output ?: recovering
    val recoveringAudio: Boolean get() = recovering && microphoneHeld && outputHeld
    val outputPaused: Boolean get() = outputEnabled && (outputPause != null || outputHeld ||
        phase == SessionPhase.PAUSING || phase == SessionPhase.PAUSED || phase == SessionPhase.INTERRUPTED)
    val outputPauseDetail: String? get() {
        val pause = outputPause ?: return null
        // Closing the worker ends route checks. Keep any speaker protection warning on the paused card.
        if (!runningWithDevices && (pause == OutputPause.SELECTED_BLUETOOTH || pause == OutputPause.ROUTE)) return null
        return pause.detail(bluetoothRecoveryMs)
    }
    // Speaker fallback is a temporary hold, not a change to the user's audio
    // request. Only an explicit choice on a live default-output session may
    // override it; a stale button cannot resume a stopped or paused session.
    val canUsePhoneSpeaker: Boolean get() = outputEnabled && !outputSelection.explicit &&
        outputPause == OutputPause.BLUETOOTH && phase in listOf(SessionPhase.PLAYING, SessionPhase.RECOVERING)
    val canFollowAndroidOutput: Boolean get() = outputEnabled && outputSelection.kind == OutputKind.PHONE &&
        phase in listOf(SessionPhase.PLAYING, SessionPhase.RECOVERING)
}

// Main-thread state shared by the service, activity and notification controls.
// A per-session nonce rejects delayed callbacks and old notification actions.
internal class SessionLifecycle(initial: SessionView = SessionView()) {
    // Voice Stop can clear the ticket while PlaybackService is gone. Its cached
    // view has no control token. Only restorePause can make it resumable again.
    var view = if (initial.phase == SessionPhase.PAUSED) {
        initial.copy(phase = SessionPhase.ENDED, message = initial.message.withStopHeadline(StopReason.USER.message),
            uiMessage = UiText.Res(R.string.stop_user))
    } else initial
        private set(next) {
            // A replacement after focus returns creates a new view. Keep the
            // last accepted choice until another one or a terminal result.
            field = when {
                next.phase == SessionPhase.ENDED && field.retained ->
                    next.copy(outputChoiceRevision = field.outputChoiceRevision + 1)
                next.phase == SessionPhase.CONNECTING && !field.active && field.outputChoiceRevision != 0L ->
                    next.copy(outputChoiceRevision = field.outputChoiceRevision)
                else -> next
            }
        }
    var token: String? = null
        private set
    // A notification from an interrupted duplex session can still have a
    // Mute or Stop in flight when the replacement starts with a new token.
    var duplexResumeOrigin: String? = null
        private set
    var resumeOnFocus = false
        private set
    var focusReturned = false
        private set
    var playAfterPause = false
        private set
    private var stopHeadline: String? = null
    private var stopUiHeadline: UiText? = null
    fun begin(id: String, destination: String, resumingDuplex: Boolean = false, discoveryRevision: Long? = null,
        uiDestination: UiText? = null): Boolean {
        if (view.active) return false
        duplexResumeOrigin = token.takeIf { resumingDuplex &&
            (view.phase == SessionPhase.PAUSED || view.phase == SessionPhase.INTERRUPTED) }
        // Focus recovery and Play queued during teardown reuse the in-memory link.
        // Their transport reconnect flag says nothing about whether the paste was saved.
        val retainedPaste = view.takeIf { !resumingDuplex && it.savedPlayback == false &&
            (it.phase == SessionPhase.INTERRUPTED || playAfterPause) }
        resumeOnFocus = false; focusReturned = false; playAfterPause = false
        token = id; view = SessionView(SessionPhase.CONNECTING, "Connecting securely to your computer…", destination = destination,
            discoveryRevision = if (resumingDuplex) view.discoveryRevision else discoveryRevision,
            savedPlayback = retainedPaste?.savedPlayback, playbackSaveRevision = retainedPaste?.playbackSaveRevision,
            uiMessage = UiText.Res(R.string.session_connecting_securely), uiDestination = uiDestination)
        return true
    }
    fun update(id: String, phase: SessionPhase? = null, message: String? = null, diagnostics: String? = null,
        networkStatus: String? = null, hostMuted: Boolean? = null, hostDeafened: Boolean? = null,
        uiMessage: UiText? = null, uiNetworkStatus: UiText? = null): Boolean {
        if (token != id || !view.active || view.phase in listOf(SessionPhase.STOPPING, SessionPhase.PAUSING)) return false
        if (phase == SessionPhase.PLAYING) duplexResumeOrigin = null
        view = view.copy(phase = phase ?: view.phase, message = message ?: view.message,
            diagnostics = diagnostics ?: view.diagnostics, networkStatus = networkStatus ?: view.networkStatus,
            hostMuted = hostMuted ?: view.hostMuted, hostDeafened = hostDeafened ?: view.hostDeafened,
            uiMessage = if (message != null) uiMessage else view.uiMessage,
            uiNetworkStatus = if (networkStatus != null) uiNetworkStatus else view.uiNetworkStatus)
        return true
    }
    fun setDestination(id: String, destination: String, discoveryRevision: Long? = null, savedPlayback: Boolean? = null,
        uiDestination: UiText? = null) {
        if (token == id) view = view.copy(destination = destination, discoveryRevision = discoveryRevision,
            savedPlayback = view.savedPlayback ?: savedPlayback, uiDestination = uiDestination)
    }
    fun recordPlaybackSave(id: String, revision: Long?) {
        if (token == id && view.phase == SessionPhase.PLAYING && view.savedPlayback == false)
            view = view.copy(playbackSaveRevision = revision)
    }
    // An accepted choice can repeat the same endpoint. Automatic route changes,
    // including the return from a temporary speaker to Default, are not choices.
    fun acceptOutputChoice() {
        view = view.copy(outputChoiceRevision = view.outputChoiceRevision + 1)
    }
    fun switchRoute(id: String): Boolean {
        if (token != id || view.phase !in listOf(SessionPhase.PLAYING, SessionPhase.RECOVERING, SessionPhase.ROUTE_RECOVERING)) return false
        resumeOnFocus = false; focusReturned = false; playAfterPause = false
        view = view.copy(phase = SessionPhase.SWITCHING, message = "Changing microphone. Finishing the current stream before reconnecting…",
            uiMessage = UiText.Res(R.string.session_switching_mic))
        return true
    }
    fun stopping(id: String, reason: StopReason? = null): Boolean {
        if (token != id || !view.retained || view.phase == SessionPhase.STOPPING) return false
        duplexResumeOrigin = null
        // Before playback becomes resumable, a pause or focus loss ends the
        // attempt. Keep the close reason. Play is gone and any saved computer
        // may be different from the one we were trying to reach.
        stopHeadline = when (reason) {
            StopReason.PAUSE -> "Stopped. Playback could not be paused."
            StopReason.FOCUS_TRANSIENT, StopReason.FOCUS_PERMANENT -> "Stopped after audio focus changed."
            else -> reason?.message?.takeIf { view.phase == SessionPhase.PAUSING }
        }
        stopUiHeadline = when (reason) {
            StopReason.PAUSE -> UiText.Res(R.string.session_stopped_no_pause)
            StopReason.FOCUS_TRANSIENT, StopReason.FOCUS_PERMANENT -> UiText.Res(R.string.session_stopped_focus)
            else -> reason?.takeIf { view.phase == SessionPhase.PAUSING }?.let { UiText.StopEnded(StreamMode.PLAYBACK, it) }
        }
        resumeOnFocus = false; focusReturned = false; playAfterPause = false
        view = view.copy(phase = SessionPhase.STOPPING, message = "Stopping locally and notifying your computer…",
            uiMessage = UiText.Res(R.string.session_stopping_notifying))
        return true
    }
    fun finish(id: String, message: String, failed: Boolean = false, diagnostics: String? = null,
        uiMessage: UiText? = null, uiConfirmation: UiText? = null): Boolean {
        if (token != id || !view.active) return false
        duplexResumeOrigin = null
        view = view.copy(diagnostics = diagnostics ?: view.diagnostics, hostMuted = false, hostDeafened = false)
        if (view.phase == SessionPhase.PAUSING && !failed) {
            // Both services pass the worker's result. Keep the latest local
            // resume instructions and the worker's receipt.
            view = view.copy(phase = if (resumeOnFocus) SessionPhase.INTERRUPTED else SessionPhase.PAUSED,
                message = message.withStopHeadline(view.message), uiConfirmation = uiConfirmation)
        } else {
            // Playback may already have sent Pause to Windows. A later Stop
            // revokes Play, but keep the worker's confirmation or failure.
            val headline = stopHeadline
            val uiHeadline = stopUiHeadline
            stopHeadline = null
            stopUiHeadline = null
            val result = if (failed || headline == null) message else message.withStopHeadline(headline)
            val uiResult = if (failed || uiHeadline == null) uiMessage else uiHeadline
            view = view.copy(phase = SessionPhase.ENDED, message = result, failureId = if (failed) id else null,
                uiMessage = uiResult, uiConfirmation = uiConfirmation)
            token = null; resumeOnFocus = false; focusReturned = false; playAfterPause = false
        }
        return true
    }

    fun pause(id: String, automatic: Boolean, duplex: Boolean = false): Boolean {
        if (token != id || !view.busy || view.phase == SessionPhase.STOPPING) return false
        playAfterPause = false
        // Repeated loss cannot re-arm resume after a user Pause/permanent loss.
        if (view.phase != SessionPhase.PAUSING && view.phase != SessionPhase.INTERRUPTED) {
            resumeOnFocus = automatic; focusReturned = false
        } else if (!automatic) { resumeOnFocus = false; focusReturned = false }
        else { focusReturned = false }
        val hint = if (duplex) duplexPausedMessage(resumeOnFocus)
            else if (resumeOnFocus) "Interrupted. Will resume when Android returns audio focus (up to 5 minutes)."
            else PAUSED_MESSAGE
        val uiHint = UiText.Res(when {
            duplex && resumeOnFocus -> R.string.session_duplex_paused_auto
            duplex -> R.string.session_duplex_paused_manual
            resumeOnFocus -> R.string.session_interrupted_auto
            else -> R.string.session_paused_play
        })
        // Only an already interrupted session has received the worker's result.
        val finished = view.phase == SessionPhase.INTERRUPTED
        view = view.copy(phase = if (!finished) SessionPhase.PAUSING else if (automatic) SessionPhase.INTERRUPTED else SessionPhase.PAUSED,
            message = if (finished) view.message.withStopHeadline(hint) else hint,
            uiMessage = uiHint,
            uiConfirmation = if (finished) view.uiConfirmation else null)
        return true
    }

    // Gain may arrive while /stop or native disposal is still running. Defer
    // reconnect until finish so two peers never share the audio module.
    fun focusGained(): Boolean {
        if (!resumeOnFocus) return false
        focusReturned = true
        return view.phase == SessionPhase.INTERRUPTED
    }

    fun restorePause(id: String) {
        if (view.busy) return
        token = id; resumeOnFocus = false; focusReturned = false; playAfterPause = false
        view = view.copy(phase = SessionPhase.PAUSED, message = PAUSED_MESSAGE, failureId = null, restoredPause = true,
            uiMessage = UiText.Res(R.string.session_paused_play), uiConfirmation = null)
    }

    fun queuePlay(id: String): Boolean {
        if (token != id || view.phase != SessionPhase.PAUSING) return false
        playAfterPause = true; resumeOnFocus = false; focusReturned = false
        view = view.copy(message = "Play requested. Finishing the previous stream before reconnecting…",
            uiMessage = UiText.Res(R.string.session_play_requested))
        return true
    }
}

// Presentation changes at local mute, independently of slow network/JNI cleanup.
internal data class MediaPresentation(val visible: Boolean, val playWhenReady: Boolean,
    val buffering: Boolean, val suppressed: Boolean) {
    companion object {
        fun of(view: SessionView, automatic: Boolean, queued: Boolean): MediaPresentation {
            val base = of(view.phase, automatic, queued)
            // Pausing also sets outputPaused. Only a live worker hold or a route
            // pause should add buffering to the phase's normal media controls.
            val held = view.outputPause != null || (view.runningWithDevices && view.audioHolds?.output == true)
            return if (view.active && view.outputEnabled && held) base.copy(buffering = true) else base
        }

        fun of(phase: SessionPhase, automatic: Boolean, queued: Boolean): MediaPresentation {
            val visible = phase !in listOf(SessionPhase.IDLE, SessionPhase.ENDED, SessionPhase.STOPPING)
            val interrupted = automatic && phase in listOf(SessionPhase.PAUSING, SessionPhase.INTERRUPTED)
            val playing = phase in listOf(SessionPhase.CONNECTING, SessionPhase.PLAYING, SessionPhase.RECOVERING,
                SessionPhase.ROUTE_RECOVERING, SessionPhase.SWITCHING) || interrupted || queued
            return MediaPresentation(visible, visible && playing,
                phase in listOf(SessionPhase.CONNECTING, SessionPhase.RECOVERING, SessionPhase.ROUTE_RECOVERING, SessionPhase.SWITCHING) || queued, interrupted)
        }
    }
}

internal object SessionShutdown {
    // Pause and Stop both close a stream. The headline describes the user's action.
    fun confirmationSuffix(hasToken: Boolean, pendingCancellation: Boolean,
        acknowledged: Boolean, retryRecorded: Boolean): String = when {
        !hasToken && !pendingCancellation -> ""
        !hasToken && acknowledged -> "\nYour computer confirmed the connection attempt was canceled."
        !hasToken -> "\nThe connection attempt ended on this phone. Your computer did not confirm."
        acknowledged -> "\nYour computer confirmed the stream ended."
        retryRecorded -> "\nThe stream ended on this phone. Your computer did not confirm. " +
            "MicDrop can retry if you reconnect to the same computer soon."
        else -> "\nThe stream ended on this phone. Your computer did not confirm. Any remaining session will time out."
    }

    fun confirmationUi(hasToken: Boolean, pendingCancellation: Boolean,
        acknowledged: Boolean, retryRecorded: Boolean): UiText? = when {
        !hasToken && !pendingCancellation -> null
        !hasToken && acknowledged -> UiText.Res(R.string.stop_confirm_cancel_ack)
        !hasToken -> UiText.Res(R.string.stop_confirm_cancel_unconfirmed)
        acknowledged -> UiText.Res(R.string.stop_confirm_stream_ack)
        retryRecorded -> UiText.Res(R.string.stop_confirm_stream_retry)
        else -> UiText.Res(R.string.stop_confirm_stream_timeout)
    }

    // A LAN-only Stop has no fallback route. Keep the offer cancellation policy.
    fun localLimitMs(total: Int, path: String, remote: Boolean, lanStop: Int): Int =
        if (path == "/stop" && !remote) total else minOf(total, lanStop * 3 / 4)

    fun remainingMs(total: Int, requested: Int, started: Long, now: Long): Int {
        val remaining = total - (now - started).coerceAtLeast(0)
        if (remaining <= 0) throw java.net.SocketTimeoutException("Control request deadline reached")
        return minOf(requested.toLong(), remaining).toInt()
    }

    // The plain Stop after a diagnostics rejection shares the first request's
    // start time. Every transport and probe deducts time from that same budget.
    fun <T> sendStop(hasDiagnostics: Boolean, now: () -> Long, send: (plain: Boolean, started: Long) -> T): T {
        val started = now()
        return try {
            send(false, started)
        } catch (error: HttpFailure) {
            if (!hasDiagnostics || error.status !in listOf(400, 413, 422)) throw error
            send(true, started)
        }
    }

    // Caller has already muted local output. Remote notification must precede
    // peer destruction so a normal Stop does not race the host's ICE watchdog.
    fun complete(notifyRemote: () -> Boolean, releaseMedia: (Boolean) -> Unit): Boolean {
        var acknowledged = false
        try { acknowledged = notifyRemote() } catch (_: Exception) { }
        finally { releaseMedia(acknowledged) }
        return acknowledged
    }
}
