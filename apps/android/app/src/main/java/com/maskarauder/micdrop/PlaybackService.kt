package com.maskarauder.micdrop

import android.content.BroadcastReceiver
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.content.pm.ServiceInfo
import android.media.AudioFocusRequest
import android.media.AudioManager
import android.os.Binder
import android.os.Build
import android.os.Handler
import android.os.IBinder
import android.os.Looper
import android.os.PowerManager
import android.os.SystemClock
import androidx.media3.common.MediaItem
import androidx.media3.common.util.UnstableApi
import androidx.media3.session.DefaultMediaNotificationProvider
import androidx.media3.session.MediaLibraryService
import androidx.media3.session.MediaSession
import androidx.media3.session.MediaSessionService
import com.google.common.util.concurrent.FutureCallback
import com.google.common.util.concurrent.Futures
import com.google.common.util.concurrent.ListenableFuture
import com.google.common.util.concurrent.SettableFuture
import java.util.UUID

internal val SessionView.playbackResumeIssue: String? get() =
    if (canSetOutput && !runningWithDevices && outputSelection.requiresReselection)
        "Paused. Choose an audio output in MicDrop before pressing Play."
    else null

internal fun SessionView.withPlaybackResumeNotice(): SessionView {
    val issue = playbackResumeIssue ?: return this
    return copy(message = message.withStopHeadline(issue), uiMessage = UiText.Res(R.string.playback_resume_choose_output))
}

internal inline fun SessionView.withPlaybackAudio(enabled: Boolean, selected: OutputSelection, pause: OutputPause?,
    recoveryMs: Int?, holds: () -> AudioHolds?): SessionView =
    // The worker can gate or verify an output before its phase reaches the main thread.
    copy(outputEnabled = enabled, outputSelection = selected, outputPause = pause, bluetoothRecoveryMs = recoveryMs,
        audioHolds = if (runningWithDevices) holds() else null)

// A pause or input replacement closes the worker. Playback also waits for
// foreground promotion before creating one. Live workers own their route checks.
internal fun SessionView.protectOnPlaybackAddition(selected: OutputSelection, added: List<OutputDevice>,
    replacingInput: Boolean = false, awaitingPromotion: Boolean = false): Boolean {
    if (!canSetOutput || !selected.temporarySpeaker) return false
    if (runningWithDevices && !(phase == SessionPhase.SWITCHING && replacingInput) &&
        !(phase == SessionPhase.CONNECTING && awaitingPromotion)) return false
    // The initial callback can repeat ports present at the speaker choice.
    val before = selected.fallbackPorts ?: return false
    return added.any { port ->
        port.sink && port.id > 0 && OutputKind.forType(port.type)?.bluetooth == true &&
            (port.id to port.type) !in before && added.count { it.id == port.id } == 1
    }
}

// An unplugged direct port cannot return by ID alone. Keep the pause ticket,
// but never carry a pending Play over to the user's next output choice.
internal fun SessionLifecycle.cancelInvalidPlaybackResume(output: OutputSelection, lookup: PlaybackLookup,
    handoff: VoiceCommandHandoff): Boolean {
    val id = token ?: return false
    if (view.copy(outputSelection = output).playbackResumeIssue == null) return false
    handoff.cancelPlaybackResume(id)
    if (view.phase != SessionPhase.PAUSED) pause(id, automatic = false)
    lookup.clear()
    return true
}

@androidx.annotation.OptIn(markerClass = [UnstableApi::class])
class PlaybackService : MediaLibraryService() {
    private val handler = Handler(Looper.getMainLooper())
    private val sessionState = SessionLifecycle(lastView)
    private val observers = mutableSetOf<(SessionView) -> Unit>()
    private val lookups = mutableSetOf<SettableFuture<String>>()
    private val playLookup = PlaybackLookup {
        if (!destroyed && sessionState.view.phase == SessionPhase.PAUSED) publish()
    }
    private var receiver: StreamReceiver? = null
    private lateinit var player: LiveMediaPlayer
    private lateinit var mediaSession: MediaLibrarySession
    private var pending: PendingConnection? = null
    private var focus: AudioFocusRequest? = null
    private var focusGeneration: String? = null
    private val interruptionWindow = PauseWindow()
    @Volatile private var wakeLock: PowerManager.WakeLock? = null
    private var noisyRegistered = false
    private var destroyed = false
    private val promotion = PlaybackPromotion(sessionState,
        pendingId = { if (destroyed) null else pending?.id },
        inForeground = { foregroundServiceType and ServiceInfo.FOREGROUND_SERVICE_TYPE_MEDIA_PLAYBACK != 0 })
    private var link: String? = null
    private var fast = true
    private var adaptiveJitterHold = false
    private var outputEnabled = true
    private var outputSelection = lastView.outputSelection
    private var outputPause: OutputPause? = null
    private var protectedDefaultSpeaker = false
    private var resumable = false
    private lateinit var audio: AudioManager
    private val saved get() = SavedConnections.get(applicationContext)
    private data class PendingConnection(val id: String, val text: String, val fast: Boolean,
        val adaptiveJitterHold: Boolean, val baseline: OutputSnapshot?, val keepFocus: Boolean,
        val reconnect: Boolean, val resume: SessionResume.Reason?)

    internal class LocalBinder(service: PlaybackService) : Binder() {
        @Volatile var service: PlaybackService? = service
            internal set
    }
    private val localBinder = LocalBinder(this)
    override fun onBind(intent: Intent?): IBinder? {
        val mediaBinder = super.onBind(intent)
        return if (intent?.action == ACTION_LOCAL_BIND) localBinder else mediaBinder
    }
    override fun onGetSession(controllerInfo: MediaSession.ControllerInfo): MediaLibrarySession? =
        if (controllerInfo.isTrusted) mediaSession else null
    internal fun observe(observer: (SessionView) -> Unit) {
        expireInterruptionIfNeeded()
        observers.add(observer); observer(shownView())
    }
    internal fun removeObserver(observer: (SessionView) -> Unit) { observers.remove(observer) }
    internal fun outputActionToken(): String? = sessionState.token.takeIf {
        !destroyed && sessionState.view.retained && sessionState.view.phase != SessionPhase.STOPPING
    }
    internal fun loadingPlay(): Boolean = !destroyed && playLookup.loadingPlay(sessionState.view)
    internal fun restoredPlaybackMatch(state: SavedConnectionView): Boolean? =
        if (destroyed) null else sessionState.restoredPlaybackMatch(state, playLookup.playQueued(sessionState),
            { PausedPlayback.ticket(this) }, { saved.connection() })

    internal fun currentViewForVoice(): SessionView {
        expireInterruptionIfNeeded()
        return playLookup.viewForVoice(shownView())
    }
    internal fun resumeFromVoice() = playFromMediaControls()
    internal fun stopFromActivity() { sessionState.token?.let { stopSession(it, StopReason.USER) } }
    internal fun pauseFromActivity() {
        if (expireInterruptionIfNeeded()) return
        sessionState.token?.let { id ->
            // Media Pause can cancel Play while an earlier voice Resume for
            // this same ticket is still waiting for the activity to bind.
            VoiceSessionBridge.handoff.cancelPlaybackResume(id)
            pauseSession(id, false, StopReason.PAUSE)
        }
    }
    internal fun setOutputEnabled(enabled: Boolean, fromWindows: Boolean = false) {
        expireInterruptionIfNeeded()
        if (destroyed || !sessionState.view.canSetOutput) return
        outputEnabled = enabled
        AppAudioSettings.update(this) { it.afterOutput(enabled, fromWindows) }
        receiver?.setOutputEnabled(enabled)
        publish()
    }
    internal fun setOutputSelection(selected: OutputSelection): Boolean {
        expireInterruptionIfNeeded()
        if (destroyed || sessionState.view.phase !in listOf(SessionPhase.PLAYING, SessionPhase.RECOVERING,
                SessionPhase.PAUSED, SessionPhase.INTERRUPTED)) return false
        val refreshed = OutputDevices.refresh(this, selected) ?: return false
        outputSelection = refreshed
        if (selected.kind == OutputKind.PHONE) {
            protectedDefaultSpeaker = false
            updateTicketProtection()
        }
        if (selected.explicit) outputPause = null
        AppAudioSettings.selectOutput(this, refreshed)
        sessionState.acceptOutputChoice()
        record("output_selected_${selected.kind.name.lowercase()}")
        receiver?.setOutputSelection(refreshed)
        publish()
        return true
    }

    private val audioDevices: (List<RemovedAudioPort>) -> Unit = ::devicesRemoved
    private fun devicesAdded(added: List<OutputDevice>) {
        val id = sessionState.token ?: return
        val awaitingPromotion = pending?.id == id && receiver == null
        if (destroyed || !sessionState.view.protectOnPlaybackAddition(outputSelection, added,
                awaitingPromotion = awaitingPromotion)) return
        rememberOutputProtection(true)
        // beginConnection has already cleared the paused ticket. Show the
        // same route check as any other pending DEFAULT start.
        if (awaitingPromotion) outputPause = OutputPause.ROUTE else updateTicketProtection()
        publish()
    }

    private fun devicesRemoved(removed: List<RemovedAudioPort>) {
        val id = sessionState.token ?: return
        if (destroyed || !sessionState.view.canSetOutput) return
        val updated = outputSelection.afterRemoval(removed)
        if (updated === outputSelection) return
        outputSelection = updated
        if (updated.temporarySpeaker) { publish(); return }
        if (sessionState.view.runningWithDevices) stopSession(id, StopReason.OUTPUT)
        else if (sessionState.cancelInvalidPlaybackResume(outputSelection, playLookup, VoiceSessionBridge.handoff)) {
            cancelInterruption()
            abandonFocus()
            if (receiver == null && link != null) completePause() else publish()
        }
    }

    override fun onCreate() {
        super.onCreate()
        VoiceSessionBridge.registerPlayback(this)
        audio = getSystemService(AudioManager::class.java)
        AudioPortWatch.observe(this, audioDevices, added = ::devicesAdded)
        outputEnabled = AppAudioSettings.load(this).outputEnabled
        outputSelection = outputSelection.afterServiceRestart(AppAudioSettings.output(this))
        // Allow cleanup a short foreground grace period after local mute. The
        // paused MediaSession/card survives this; no idle wake lock is retained.
        setForegroundServiceTimeoutMs(5000)
        setShowNotificationForIdlePlayer(SHOW_NOTIFICATION_FOR_IDLE_PLAYER_NEVER)
        val provider = DefaultMediaNotificationProvider.Builder(this)
            .setNotificationId(PausedPlayback.NOTIFICATION).setChannelId(PausedPlayback.CHANNEL)
            .setChannelName(R.string.playback_channel).build()
        provider.setSmallIcon(R.drawable.ic_playback)
        setMediaNotificationProvider(provider)
        player = LiveMediaPlayer(this, ::playFromMediaControls, ::pauseFromActivity, ::stopFromActivity)
        mediaSession = MediaLibrarySession.Builder(this, player, PlaybackLibraryCallback(this))
            .setId(UUID.randomUUID().toString())
            .setSessionActivity(PausedPlayback.open(this))
            .setMediaButtonPreferences(PlaybackLibraryCallback.buttons(this))
            .setShowPlayButtonIfPlaybackIsSuppressed(false).build()
        addSession(mediaSession)
        setListener(object : MediaSessionService.Listener {
            override fun onForegroundServiceStartNotAllowedException() {
                if (destroyed || !promotion.shouldStopAfterDenial(receiver != null)) return
                record("foreground_start_denied")
                sessionState.token?.let { stopSession(it, StopReason.FAILURE) }
            }
        })
        PausedPlayback.ticket(this)?.let {
            protectedDefaultSpeaker = it.restorePause(sessionState, outputSelection)
        }
        publish()
    }

    // No exported raw-link Connect intent. The activity uses its in-process
    // binder; external controllers are authenticated by Media3's callback.
    // Non-empty actions arriving via onStartCommand must carry this process's
    // random Media3 session URI (created by our own notification PendingIntents)
    // so third-party apps cannot inject media-button or custom-stop commands.
    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        val action = intent?.action
        val ownSessionUri = intent?.data?.let { it.scheme == "androidx" && it.lastPathSegment == mediaSession.id } == true
        if (action == null || ownSessionUri) {
            super.onStartCommand(intent, flags, startId)
        }
        return START_NOT_STICKY
    }

    override fun onUpdateNotificationAsync(session: MediaSession, startInForegroundRequired: Boolean): ListenableFuture<Void?> {
        val callback = promotion.callback(startInForegroundRequired, start = {
            val next = checkNotNull(pending)
            pending = null; handler.removeCallbacks(startTimeout)
            startTransport(next)
        }, fail = { id ->
            record("foreground_start_denied")
            finish(id, PLAYBACK_START_DENIED, true, uiMessage = UiText.Res(R.string.playback_start_denied))
        })
        val updated = super.onUpdateNotificationAsync(session, startInForegroundRequired)
        if (callback != null) Futures.addCallback(updated, callback, mainExecutor)
        return updated
    }

    internal fun connectFromActivity(text: String, fastRecovery: Boolean, baseline: OutputSnapshot?, reconnect: Boolean,
        enabledOutput: Boolean = true, selectedOutput: OutputSelection = outputSelection,
        adaptiveJitterHold: Boolean = false, discoveryRevision: Long? = null) {
        expireInterruptionIfNeeded()
        if (sessionState.view.busy) return
        outputPause = null
        if (protectedDefaultSpeaker) {
            protectedDefaultSpeaker = PausedPlayback.ticket(this)
                ?.keepsSpeakerProtection(sessionState, text, reconnect, selectedOutput) == true
        }
        record("app_connect")
        beginConnection(text, fastRecovery, baseline, false, reconnect, enabledOutput, selectedOutput,
            adaptiveJitterHold = adaptiveJitterHold, discoveryRevision = discoveryRevision)
    }

    private data class PlaybackCheck(val invitation: LanInvitation, val output: OutputSelection?, val denial: String?)

    private fun checkPlayback(text: String, selected: OutputSelection): PlaybackCheck? = try {
        val invitation = LanInvitation.parse(text)
        require(!invitation.expired())
        fun denial() = OutputPermissions.denial(selected.kind) {
            checkSelfPermission(it) == android.content.pm.PackageManager.PERMISSION_GRANTED
        }
        val before = denial()
        val output = if (before == null && !AppAudioSettings.load(this).needsOutputSelection(selected) &&
            OutputDevices.available(this, selected)) OutputDevices.refresh(this, selected) else null
        // Nearby access can lapse during a device query, even when it returns a matching port.
        val blocked = before ?: denial()
        PlaybackCheck(invitation, output.takeIf { blocked == null }, blocked)
    } catch (_: Exception) { null }

    private fun beginConnection(text: String, fastRecovery: Boolean, baseline: OutputSnapshot?, keepFocus: Boolean, reconnect: Boolean,
        enabledOutput: Boolean = outputEnabled, selectedOutput: OutputSelection = outputSelection, resume: SessionResume.Reason? = null,
        adaptiveJitterHold: Boolean = this.adaptiveJitterHold,
        discoveryRevision: Long? = if (resume != null) sessionState.view.discoveryRevision else null) {
        // A retained playback card or delayed saved-link lookup cannot compete
        // with an explicit microphone/duplex session for focus or the audio ADM.
        if (MicrophoneService.lastView.ownsSession || sessionState.view.active) return
        val id = UUID.randomUUID().toString()
        val checked = checkPlayback(text, selectedOutput)
        // Nearby access can change while paused. Keep the existing media card
        // and permission request target without queuing a start on later grant.
        if (resume != null && checked?.denial != null) {
            if (expireInterruptionIfNeeded()) return
            val pausedId = sessionState.token ?: return
            VoiceSessionBridge.handoff.cancelPlaybackResume(pausedId)
            sessionState.pause(pausedId, automatic = false)
            if (link != null) completePause() else publish()
            return
        }
        if (resume == SessionResume.Reason.FOCUS_REGAIN) {
            if (!interruptionWindow.beginPlaybackFocusResume(sessionState, id, SystemClock.elapsedRealtime())) {
                expireInterruptionIfNeeded()
                return
            }
            handler.removeCallbacks(interruptionTimeout)
            record("focus_resume")
        } else if (!sessionState.begin(id, "")) return
        link = null; resumable = false
        val invalidLink = "The connection link is unavailable or expired. Paste a current link from the desktop app."
        val invalidLinkUi = UiText.Res(R.string.playback_link_unavailable)
        if (checked == null) { finish(id, invalidLink, true, uiMessage = invalidLinkUi); return }
        try {
            val invitation = checked.invitation
            outputSelection = selectedOutput
            outputPause = if (selectedOutput.explicit) null else OutputPause.ROUTE
            outputSelection = checked.output ?: run {
                val ui = if (checked.denial != null) UiText.Res(R.string.perm_output_denied) else UiText.Res(R.string.output_reselect)
                finish(id, checked.denial ?: getString(R.string.output_reselect), true, uiMessage = ui); return
            }
            PausedPlayback.clear(this)
            link = text.trim(); fast = fastRecovery; this.adaptiveJitterHold = adaptiveJitterHold
            outputEnabled = enabledOutput
            sessionState.setDestination(id, "Computer: ${invitation.host}:${invitation.port}", discoveryRevision,
                savedPlayback = reconnect, uiDestination = UiText.Res(R.string.status_computer, invitation.host, invitation.port))
            pending = PendingConnection(id, text, fastRecovery, adaptiveJitterHold, baseline, keepFocus, reconnect, resume)
            handler.removeCallbacks(startTimeout); handler.postDelayed(startTimeout, 10000)
            publish()
            triggerNotificationUpdate()
        } catch (_: Exception) {
            finish(id, invalidLink, true, uiMessage = invalidLinkUi)
        }
    }

    private fun startTransport(connection: PendingConnection) {
        val id = connection.id
        try {
            val invitation = LanInvitation.parse(connection.text)
            require(!invitation.expired())
            if (!connection.keepFocus) {
                abandonFocus()
                val generation = UUID.randomUUID().toString()
                focusGeneration = generation
                val request = AudioFocusRequest.Builder(AudioManager.AUDIOFOCUS_GAIN)
                    .setAudioAttributes(PlaybackEnvironment.attributes())
                    .setOnAudioFocusChangeListener({ change ->
                        if (!destroyed && focusGeneration == generation) focusChanged(change)
                    }, handler).build()
                focus = request
                if (audio.requestAudioFocus(request) != AudioManager.AUDIOFOCUS_REQUEST_GRANTED) {
                    record("focus_request_denied"); finish(id, getString(R.string.focus_denied), true, uiMessage = UiText.Res(R.string.focus_denied)); return
                }
            }
            if (!noisyRegistered) {
                val filter = IntentFilter(AudioManager.ACTION_AUDIO_BECOMING_NOISY)
                if (Build.VERSION.SDK_INT >= 33) registerReceiver(noisy, filter, RECEIVER_NOT_EXPORTED) else registerReceiver(noisy, filter)
                noisyRegistered = true
            }
            if (wakeLock == null) wakeLock = getSystemService(PowerManager::class.java)
                .newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "MicDrop:playback").apply { setReferenceCounted(false) }
            handler.removeCallbacks(renewWakeLock); renewWakeLock.run()
            var remembered = false
            receiver = StreamReceiver(applicationContext, invitation, connection.fast, connection.baseline,
                { message, uiMessage -> handler.post { if (!destroyed && sessionState.update(id, message = message, uiMessage = uiMessage)) publish() } },
                { report -> handler.post { if (!destroyed && sessionState.update(id, diagnostics = report)) publish() } },
                { phase -> handler.post {
                    if (!destroyed && sessionState.update(id, phase = phase)) {
                        if (phase == SessionPhase.PLAYING && !remembered) {
                            remembered = true; resumable = invitation.version >= 2
                            saved.remember(connection.text)
                            if (resumable) saveTicket(id)
                            record("stream_playing")
                        }
                        publish()
                    }
                } },
                { end -> handler.post { if (!destroyed) finish(id, end.message, end.reason == StopReason.FAILURE, end.diagnostics, end.uiMessage, end.uiConfirmation) } }, connection.reconnect,
                adaptiveJitterHold = connection.adaptiveJitterHold,
                resume = connection.resume,
                phoneControlBinding = PhoneControlBinding(current = {
                    if (destroyed || sessionState.token != id || !sessionState.view.active ||
                        sessionState.view.phase in listOf(SessionPhase.STOPPING, SessionPhase.PAUSING)) null
                    else PhoneLiveSettings(AudioManager.STREAM_MUSIC, outputEnabled = outputEnabled,
                        output = outputSelection, outputLive = true)
                }, apply = { changes ->
                    (changes["live.output_enabled"] as? Boolean)?.let { setOutputEnabled(it, fromWindows = true); check(outputEnabled == it) }
                }, changed = { publish() }, applyOutput = { selected ->
                    // Windows never prompts: a missing Nearby devices permission rejects.
                    check(PhoneOutputControl.accepts(sessionState.view.phase, selected.kind) {
                        checkSelfPermission(it) == android.content.pm.PackageManager.PERMISSION_GRANTED
                    } && setOutputSelection(selected) && outputSelection.sameEndpoint(selected))
                }),
                initiallyOutputEnabled = outputEnabled,
                outputSelection = outputSelection,
                onOutputSelection = { selected -> handler.post {
                    if (!destroyed && sessionState.token == id && sessionState.view.active &&
                        sessionState.view.phase !in listOf(SessionPhase.STOPPING, SessionPhase.PAUSING) &&
                        outputSelection.acceptsWorkerUpdate(selected) && receiver?.matchesOutputSelection(selected) == true) {
                        val updateSavedOutput = AppAudioSettings.acceptsOutputReport(this, outputSelection, selected)
                        outputSelection = selected
                        // Do not overwrite a newer Windows choice saved for the next connection.
                        if (updateSavedOutput) AppAudioSettings.selectOutput(this, selected)
                        publish()
                    }
                } },
                protectedDefaultSpeaker = protectedDefaultSpeaker,
                onOutputState = { pause, protectedSpeaker -> handler.post {
                    if (!destroyed && sessionState.token == id && sessionState.view.active &&
                        receiver?.matchesOutputState(pause, protectedSpeaker) == true &&
                        sessionState.view.phase !in listOf(SessionPhase.STOPPING, SessionPhase.PAUSING)) {
                        outputPause = pause
                        rememberOutputProtection(protectedSpeaker)
                        if (resumable) updateTicketProtection()
                        publish()
                    }
                } },
                wakeLockHeld = { wakeLock?.isHeld ?: false }, foregroundTypes = { foregroundServiceType },
                onNetworkStatus = { message, uiNetwork -> handler.post {
                    if (!destroyed && sessionState.update(id, networkStatus = message, uiNetworkStatus = uiNetwork)) publish()
                } },
                onHostAudioState = { muted, deafened -> handler.post {
                    if (!destroyed && sessionState.update(id, hostMuted = muted, hostDeafened = deafened)) publish()
                } })
            publish(); receiver?.start()
        } catch (_: Exception) {
            finish(id, "Playback could not start. Open MicDrop and check the pairing link.", true,
                uiMessage = UiText.Res(R.string.playback_start_error))
        }
    }

    internal fun currentMediaItem(): MediaItem? = sessionState.token?.takeIf {
        MediaPresentation.of(sessionState.view.phase, sessionState.resumeOnFocus, playLookup.playQueued(sessionState)).visible
    }?.let { LiveMediaPlayer.liveItem(this, it, shownView()) }

    // Used by System UI's recent-media browser and playback resumption. Looking
    // up metadata never starts foreground work, requests focus or connects.
    internal fun resumptionItem(): ListenableFuture<MediaItem> {
        val ticket = PausedPlayback.ticket(this)
            ?: return Futures.immediateFailedFuture(IllegalStateException("No resumable connection."))
        return Futures.transform(loadSaved(ticket), { LiveMediaPlayer.liveItem(this, ticket.id) }, mainExecutor)
    }

    private fun loadSaved(ticket: ResumeTicket): ListenableFuture<String> {
        val result = SettableFuture.create<String>()
        lookups.add(result)
        lateinit var observer: (SavedConnectionView) -> Unit
        val timeout = Runnable { result.setException(IllegalStateException("Saved connection could not be loaded.")) }
        observer = observer@{ state ->
            if (state.working || result.isDone) return@observer
            // connection() can publish an expiry update. Unsubscribe first.
            saved.removeObserver(observer)
            val text = saved.connection()
            if (destroyed || PausedPlayback.ticket(this)?.id != ticket.id || text == null)
                result.setException(IllegalStateException("The saved connection expired, changed or was forgotten."))
            else if (!ticket.matches(text)) result.setException(PlaybackLinkMismatch())
            else result.set(text)
        }
        result.addListener({ saved.removeObserver(observer); handler.removeCallbacks(timeout); lookups.remove(result) }, mainExecutor)
        handler.postDelayed(timeout, 10000)
        saved.observe(observer)
        return result
    }

    internal fun playFromMediaControls() {
        if (MicrophoneService.lastView.ownsSession) return
        expireInterruptionIfNeeded()
        val id = sessionState.token ?: return
        if (outputSelection.requiresReselection) return
        record("media_play")
        if (sessionState.queuePlay(id)) {
            cancelInterruption()
            publish(); return
        }
        if (sessionState.view.phase == SessionPhase.INTERRUPTED) { resumeInterrupted(true); return }
        if (sessionState.view.phase != SessionPhase.PAUSED) return
        val ticket = PausedPlayback.ticket(this) ?: run {
            stopSession(id, StopReason.FAILURE, playbackResumeFailure()); return
        }
        playLookup.start(mainExecutor, { loadSaved(ticket) }) { text, error ->
            if (destroyed || sessionState.token != id || sessionState.view.phase != SessionPhase.PAUSED) return@start
            if (text == null) stopSession(id, StopReason.FAILURE, playbackResumeFailure(error))
            else beginConnection(text, ticket.fast, null, false, true, resume = SessionResume.Reason.MANUAL,
                adaptiveJitterHold = ticket.adaptiveJitterHold)
        }
    }

    private fun focusChanged(change: Int) {
        if (expireInterruptionIfNeeded()) return
        val id = sessionState.token ?: return
        when (change) {
            AudioManager.AUDIOFOCUS_GAIN -> {
                record("focus_gain")
                if (sessionState.focusGained()) resumeInterrupted(false) else publish()
            }
            AudioManager.AUDIOFOCUS_LOSS_TRANSIENT, AudioManager.AUDIOFOCUS_LOSS_TRANSIENT_CAN_DUCK -> {
                record(if (change == AudioManager.AUDIOFOCUS_LOSS_TRANSIENT) "focus_loss_transient" else "focus_loss_transient_can_duck")
                pauseSession(id, true, StopReason.FOCUS_TRANSIENT)
            }
            AudioManager.AUDIOFOCUS_LOSS -> { record("focus_loss_permanent"); pauseSession(id, false, StopReason.FOCUS_PERMANENT) }
        }
    }

    private fun pauseSession(id: String, automatic: Boolean, reason: StopReason) {
        if (sessionState.token != id) return
        if (sessionState.view.phase == SessionPhase.PAUSED) { cancelLookups(); return }
        if (!resumable || link == null) { stopSession(id, reason); return }
        val wasWaiting = sessionState.resumeOnFocus
        val previousPhase = sessionState.view.phase
        if (!sessionState.pause(id, automatic)) return
        record(if (automatic) "automatic_resume_armed" else "manual_pause")
        closeForResumption(reason, previousPhase)
        if (sessionState.resumeOnFocus && !wasWaiting) {
            interruptionWindow.retain(SystemClock.elapsedRealtime())
            handler.postDelayed(interruptionTimeout, interruptionWindow.limitMs)
        }
        if (!sessionState.resumeOnFocus) {
            cancelInterruption()
            abandonFocus()
        }
        publish()
        if (receiver == null) completePause()
    }

    private fun resumeInterrupted(userRequested: Boolean) {
        if (sessionState.view.phase != SessionPhase.INTERRUPTED) return
        val text = link ?: return
        // Publishing the interrupted card runs observers synchronously. A
        // queued focus gain may have expired since the worker finished.
        if (!userRequested && expireInterruptionIfNeeded()) return
        if (userRequested) {
            record("manual_resume")
            cancelInterruption()
        }
        beginConnection(text, fast, null, !userRequested, true, resume = SessionResume.resumed(userRequested),
            adaptiveJitterHold = adaptiveJitterHold)
    }

    private fun stopSession(id: String, reason: StopReason, lookupFailure: StreamEnd? = null) {
        if (!sessionState.stopping(id, reason)) return
        record("stop_${reason.wire}")
        pending = null; cancelLookups(); cancelInterruption(); handler.removeCallbacks(startTimeout)
        PausedPlayback.clear(this)
        receiver?.close(reason)
        publish()
        if (receiver == null) finish(id, lookupFailure?.message ?: reason.message, reason == StopReason.FAILURE,
            uiMessage = lookupFailure?.uiMessage ?: UiText.StopEnded(StreamMode.PLAYBACK, reason))
    }

    private fun finish(id: String, message: String, failed: Boolean = false, diagnostics: String? = null,
        uiMessage: UiText? = null, uiConfirmation: UiText? = null) {
        val pausing = sessionState.view.phase == SessionPhase.PAUSING && !failed
        // Focus may have returned in time but cleanup can outlast the window.
        // Disarm before finish chooses the next phase and appends the Stop confirmation.
        if (pausing) takeExpiredInterruption(id)
        if (!sessionState.finish(id, message, failed, diagnostics, uiMessage, uiConfirmation)) return
        receiver = null; pending = null; handler.removeCallbacks(startTimeout)
        handler.removeCallbacks(renewWakeLock)
        wakeLock?.let { if (it.isHeld) it.release() }; wakeLock = null
        record(if (failed) "stream_failed" else "stream_closed")
        if (pausing) { completePause(); return }
        releaseTransport(); link = null; resumable = false
        PausedPlayback.clear(this)
        publish(); triggerNotificationUpdate(); stopSelf()
    }

    private fun completePause() {
        if (sessionState.view.phase == SessionPhase.INTERRUPTED) {
            publish()
            if (sessionState.focusReturned) resumeInterrupted(false)
            return
        }
        if (sessionState.view.phase != SessionPhase.PAUSED) return
        val text = link ?: return
        val recovery = fast
        val jitterHold = adaptiveJitterHold
        val queued = sessionState.playAfterPause
        releaseTransport(); link = null; resumable = false
        if (queued) beginConnection(text, recovery, null, false, true, resume = SessionResume.Reason.MANUAL,
            adaptiveJitterHold = jitterHold)
        else publish() // Retain the same MediaSession, playlist and MediaStyle card.
    }

    private fun closeForResumption(reason: StopReason, previousPhase: SessionPhase) {
        val worker = receiver ?: return
        worker.close(reason) // mute locally before publishing Play
        // Read the frozen route before discarding queued callbacks. A second
        // close must preserve any newer unplug broadcast during teardown.
        if (!resumable || previousPhase == SessionPhase.PAUSING) return
        if (!outputSelection.explicit || outputSelection.temporarySpeaker)
            rememberOutputProtection(worker.protectSpeakerOnResume())
        updateTicketProtection()
    }

    private fun rememberOutputProtection(protect: Boolean) {
        outputSelection = outputSelection.forPlaybackResume(protect)
        protectedDefaultSpeaker = protect
    }

    private fun updateTicketProtection() {
        PausedPlayback.ticket(this)?.protectionUpdate(sessionState, protectedDefaultSpeaker && !outputSelection.explicit)
            ?.let { PausedPlayback.save(this, it) }
    }

    private fun saveTicket(id: String) {
        // PLAYING and the first verified route can reach the main thread in either order.
        receiver?.protectSpeakerOnResume()?.let(::rememberOutputProtection)
        link?.let {
            PausedPlayback.save(this, ResumeTicket(id, ResumeTicket.fingerprint(it), fast, adaptiveJitterHold,
                protectDefaultSpeaker = protectedDefaultSpeaker && !outputSelection.explicit))
        }
    }
    private val interruptionTimeout: Runnable = object : Runnable {
        override fun run() {
            if (expireInterruptionIfNeeded() || !sessionState.resumeOnFocus) return
            val remaining = interruptionWindow.remainingMs(SystemClock.elapsedRealtime()) ?: return
            handler.postDelayed(this, maxOf(1L, remaining))
        }
    }
    private fun cancelInterruption() {
        handler.removeCallbacks(interruptionTimeout)
        interruptionWindow.clear()
    }
    private fun takeExpiredInterruption(id: String): Boolean {
        if (!interruptionWindow.expirePlayback(sessionState, id, SystemClock.elapsedRealtime())) return false
        handler.removeCallbacks(interruptionTimeout)
        abandonFocus()
        record("focus_resume_timeout")
        return true
    }
    private fun expireInterruptionIfNeeded(): Boolean {
        val id = sessionState.token ?: return false
        if (!takeExpiredInterruption(id)) return false
        if (receiver == null) completePause() else publish()
        return true
    }
    private val startTimeout = Runnable {
        pending?.let {
            finish(it.id, "Android did not make playback ready. Open MicDrop and try Reconnect.", true,
                uiMessage = UiText.Retryable(R.string.playback_not_ready_action, R.string.playback_not_ready_no_action,
                    defaultIsReconnect = true))
        }
    }
    private fun cancelLookups() { playLookup.clear(); lookups.toList().forEach { it.cancel(false) } }
    private val noisy = object : BroadcastReceiver() {
        override fun onReceive(context: Context?, intent: Intent?) {
            expireInterruptionIfNeeded()
            if (!noisyRegistered) return
            if (intent?.action == AudioManager.ACTION_AUDIO_BECOMING_NOISY && receiver?.mediaOutputBecomingNoisy() == true) {
                record("media_output_checking")
                return
            }
            if (intent?.action == AudioManager.ACTION_AUDIO_BECOMING_NOISY && !outputSelection.explicit && sessionState.view.retained) {
                protectedDefaultSpeaker = true
                updateTicketProtection()
                receiver?.mediaOutputBecomingNoisy()
                record("default_output_waiting")
                return
            }
            if (intent?.action == AudioManager.ACTION_AUDIO_BECOMING_NOISY && outputSelection.kind == OutputKind.PHONE) return
            if (intent?.action == AudioManager.ACTION_AUDIO_BECOMING_NOISY && receiver?.outputSwitchPending() != true) {
                // A requested change is already gated and verifies its target;
                // transition noise must not cancel it as an unexpected removal.
                record("output_disconnected")
                sessionState.token?.let { stopSession(it, StopReason.OUTPUT) }
            }
        }
    }
    private val renewWakeLock = object : Runnable {
        override fun run() {
            if (destroyed || !sessionState.view.active ||
                sessionState.view.phase in listOf(SessionPhase.STOPPING, SessionPhase.PAUSING)) return
            wakeLock?.acquire(10 * 60 * 1000L)
            handler.postDelayed(this, 5 * 60 * 1000L)
        }
    }
    private fun abandonFocus() {
        focusGeneration = null
        focus?.let { audio.abandonAudioFocusRequest(it) }; focus = null
    }
    private fun releaseTransport() {
        cancelLookups(); cancelInterruption(); handler.removeCallbacks(renewWakeLock)
        wakeLock?.let { if (it.isHeld) it.release() }; wakeLock = null
        if (noisyRegistered) { unregisterReceiver(noisy); noisyRegistered = false }
        abandonFocus()
    }
    private fun record(event: String) {
        controls.addLast("${SystemClock.elapsedRealtime()} ms: $event")
        while (controls.size > 32) controls.removeFirst()
    }
    private fun shownView(): SessionView {
        val audio = sessionState.view.withPlaybackAudio(outputEnabled, outputSelection, outputPause,
            receiver?.bluetoothRecoveryMs) { receiver?.audioHolds() }
        val recent = controls.takeIf { it.isNotEmpty() }?.joinToString("\n", "Recent controls (phone uptime):\n")
        return audio.copy(diagnostics = listOfNotNull(audio.diagnostics, recent)
            .takeIf { it.isNotEmpty() }?.joinToString("\n")).withPlaybackResumeNotice()
    }
    private fun publish() {
        val view = shownView()
        lastView = view
        observers.toList().forEach { it(view) }
        player.update(view, sessionState.token, sessionState.resumeOnFocus, playLookup.playQueued(sessionState))
    }
    override fun onTaskRemoved(rootIntent: Intent?) {
        expireInterruptionIfNeeded()
        // A transient interruption still has explicit bounded playback intent.
        if (!sessionState.view.busy) super.onTaskRemoved(rootIntent)
    }
    override fun onDestroy() {
        AudioPortWatch.remove(audioDevices)
        VoiceSessionBridge.unregisterPlayback(this)
        destroyed = true
        localBinder.service = null
        if (sessionState.view.busy) sessionState.token?.let { id ->
            closeForResumption(StopReason.SERVICE, sessionState.view.phase)
            sessionState.stopping(id)
            sessionState.finish(id, "Playback service ended. Use Reconnect after your computer finishes the stream.",
                uiMessage = UiText.Retryable(R.string.playback_service_ended_action, R.string.playback_service_ended_no_action,
                    defaultIsReconnect = true))
        }
        receiver = null; pending = null; link = null
        handler.removeCallbacksAndMessages(null)
        releaseTransport(); lastView = sessionState.view.copy(outputEnabled = outputEnabled, outputSelection = outputSelection); observers.clear()
        mediaSession.release(); player.release()
        super.onDestroy()
    }
    companion object {
        internal val ACTION_LOCAL_BIND = "com.maskarauder.micdrop.LOCAL_BIND.${UUID.randomUUID()}"
        private val controls = java.util.ArrayDeque<String>()
        internal var lastView = SessionView()
            private set(value) {
                microphoneEndCards.playbackPublished(value)
                field = value
            }
    }
}
