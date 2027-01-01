package com.maskarauder.micdrop

import android.Manifest
import android.app.Notification
import android.app.NotificationChannel
import android.app.NotificationManager
import android.app.PendingIntent
import android.app.Service
import android.content.Intent
import android.content.Context
import android.content.BroadcastReceiver
import android.content.IntentFilter
import android.content.pm.PackageManager
import android.content.pm.ServiceInfo
import android.os.Binder
import android.os.Handler
import android.os.IBinder
import android.os.Looper
import android.os.PowerManager
import android.os.Build
import android.media.AudioFocusRequest
import android.media.AudioManager
import java.util.UUID

internal data class MicrophoneView(val session: SessionView = SessionView(),
    val muted: Boolean = true, val changing: Boolean = false,
    val mode: StreamMode = StreamMode.MICROPHONE,
    val input: MicrophoneSelection = MicrophoneSelection()) {
    val ownsSession: Boolean get() = session.retained
    val canChooseInput: Boolean get() = mode.microphone && session.phase in listOf(SessionPhase.PLAYING,
        SessionPhase.RECOVERING, SessionPhase.ROUTE_RECOVERING, SessionPhase.PAUSED, SessionPhase.INTERRUPTED)
    val duplexPaused: Boolean get() = mode == StreamMode.DUPLEX &&
        session.phase in listOf(SessionPhase.PAUSING, SessionPhase.PAUSED, SessionPhase.INTERRUPTED)
    // An input switch also verifies its media route. If a USB headset
    // supplied both devices, make that output available first.
    val needsResumeOutput: Boolean get() = duplexPaused && mode.usesMediaOutput(input.kind) &&
        session.outputSelection.requiresReselection
    val resumeIssue: String? get() = when {
        !duplexPaused -> null
        needsResumeOutput -> "Listen & talk paused. Choose an audio output in MicDrop before resuming."
        input.requiresReselection -> "Listen & talk paused. Choose a microphone input in MicDrop before resuming."
        else -> null
    }
    val canResume: Boolean get() = duplexPaused && resumeIssue == null
    fun pendingResumeOutput(selected: OutputSelection, granted: (String) -> Boolean,
        refresh: (OutputSelection) -> OutputSelection?): OutputSelection? {
        if (!canResume || session.phase == SessionPhase.PAUSING || !mode.usesMediaOutput(input.kind)) return null
        return MicrophoneDevices(input, selected).outputForInputSwitch(mode, session.outputSelection, granted, refresh)
    }
    fun withResumeNotice(): MicrophoneView {
        val issue = resumeIssue ?: return this
        val ui = UiText.Res(if (needsResumeOutput) R.string.mic_resume_choose_output else R.string.mic_resume_choose_input)
        return copy(session = session.copy(message = session.message.withStopHeadline(issue), uiMessage = ui))
    }
    // A local Mute can cancel Unmute even while a network hold or host reply
    // delays capture. Unmute must still wait for a pending Mute to finish.
    fun canSetMuted(value: Boolean): Boolean = mode.microphone && value != muted && (!changing || value) &&
        (duplexPaused || session.phase in listOf(SessionPhase.PLAYING, SessionPhase.RECOVERING, SessionPhase.ROUTE_RECOVERING) ||
            (value && session.phase in listOf(SessionPhase.CONNECTING, SessionPhase.SWITCHING)))
    // Windows may unmute only capture this phone enabled in the session, while
    // permission is granted. It never grants permission or starts first capture.
    fun offersPhoneControlMute(permissionGranted: Boolean, phoneEnabledCapture: Boolean): Boolean =
        !changing && canSetMuted(!muted) && (!muted || (permissionGranted && phoneEnabledCapture))

    // A temporary hold changes the readout, never the mute preference or Resume action.
    val microphonePaused: Boolean get() = mode.microphone && !muted && (duplexPaused || session.microphoneHeld)

    fun notificationText(): String {
        resumeIssue?.let { return it }
        val listening = mode.playback && session.outputEnabled
        // Computer Deafen silences only desktop audio. The last status poll
        // cannot describe a different phase or override a local route hold.
        val playback = when {
            !listening -> null
            session.outputPaused -> "Playback paused"
            session.phase == SessionPhase.PLAYING && session.hostDeafened -> "PC audio silenced"
            else -> "Listening"
        }
        return when {
            session.phase == SessionPhase.STOPPING -> if (mode.playback) "Stopping playback and microphone" else "Stopping microphone return"
            session.phase == SessionPhase.SWITCHING && session.audioHolds == null -> "Changing audio device · audio gated"
            session.recoveringAudio -> {
                val output = if (!mode.playback) "" else if (listening) " · playback paused" else " · playback off"
                val microphone = if (muted) "microphone muted" else "microphone paused"
                "${session.phase.label}$output · $microphone"
            }
            session.phase == SessionPhase.PAUSING -> "Pausing listen & talk for phone audio"
            session.phase in listOf(SessionPhase.PAUSED, SessionPhase.INTERRUPTED) -> "Listen & talk paused · microphone stopped"
            microphonePaused -> playback?.let { "$it · microphone paused" } ?: "Microphone paused"
            changing -> if (mode.playback) "Configuring playback and microphone" else "Configuring microphone return"
            muted -> playback?.let { "$it · microphone muted" } ?: "Microphone muted"
            // Computer Mute drops the mic at the destination. Phone Mute above
            // gates the stream and may keep the local capture device open.
            session.phase == SessionPhase.PLAYING && mode.microphone && session.hostMuted ->
                "Mic sending · muted on PC" + (playback?.let { " · $it" } ?: "")
            else -> playback?.let { "$it · sending ${input.kind.label}" } ?: "Sending ${input.kind.label} to computer"
        }
    }
}

internal inline fun SessionView.withMicrophoneAudio(enabled: Boolean, selected: OutputSelection, pause: OutputPause?,
    recoveryMs: Int?, replacingInput: Boolean, holds: () -> AudioHolds?): SessionView {
    // The closed receiver can no longer restore Bluetooth or resume playback
    // independently. Keep the gate visible without overriding duplex resume advice.
    val held = if (!replacingInput) pause else when (pause) {
        OutputPause.SELECTED_BLUETOOTH, OutputPause.FOCUS, OutputPause.FOCUS_MANUAL -> OutputPause.ROUTE
        else -> pause
    }
    return copy(outputEnabled = enabled, outputSelection = selected, outputPause = held,
        bluetoothRecoveryMs = if (replacingInput) null else recoveryMs,
        audioHolds = when (phase) {
            SessionPhase.RECOVERING, SessionPhase.ROUTE_RECOVERING, SessionPhase.PLAYING -> holds()
            // An explicit output change can mask RECOVERING. Only an input replacement closes the old worker.
            SessionPhase.SWITCHING -> if (replacingInput) null else holds()
            else -> null
        })
}

private fun SessionLifecycle.retireDelayedDuplexResume(id: String, handoff: VoiceCommandHandoff) {
    handoff.cancelDuplexResume(id)
    retireDuplexResumeNotification()
}

internal fun SessionLifecycle.cancelInvalidResume(current: MicrophoneView, handoff: VoiceCommandHandoff): Boolean {
    val id = token ?: return false
    if (current.resumeIssue == null || current.session.phase != view.phase) return false
    // Reselection keeps the same token. Retire Resume on removal even if
    // a manual pause already released focus.
    retireDelayedDuplexResume(id, handoff)
    return pause(id, automatic = false, duplex = true)
}

internal fun SessionLifecycle.holdDuplexAfterNoise(inputSwitchOrigin: String?, handoff: VoiceCommandHandoff,
    stop: () -> Unit): Boolean {
    val id = token ?: return false
    // The old media listener can outlive a switch to a headset microphone.
    // An uncertain route cancels queued Play and focus return, but the old
    // worker has already closed both gates. Keep the original pause deadline.
    if (view.phase == SessionPhase.PAUSING || view.phase == SessionPhase.INTERRUPTED)
        return pauseDuplex(id, automatic = false, handoff = handoff)
    if (view.runningWithDevices && view.phase != SessionPhase.SWITCHING &&
        !(view.phase == SessionPhase.CONNECTING && inputSwitchOrigin != null))
        stop()
    return false
}

private fun SessionLifecycle.pauseDuplex(id: String, automatic: Boolean, handoff: VoiceCommandHandoff): Boolean {
    val supersedesResume = !automatic && (view.phase == SessionPhase.PAUSING || view.phase == SessionPhase.INTERRUPTED)
    if (!pause(id, automatic, duplex = true)) return false
    // Noise or permanent focus loss cancels queued Play but keeps the paused
    // token. A Resume still in transit must not reclaim focus either.
    if (supersedesResume) retireDelayedDuplexResume(id, handoff)
    return true
}

internal fun SessionLifecycle.pauseDuplexForFocus(id: String, automatic: Boolean,
    inputChange: PendingRouteChange<*>, nowMs: Long, onTimeout: Runnable, handoff: VoiceCommandHandoff): Boolean {
    if (token != id) return false
    // Focus loss may reach the main thread before a delayed timer. An expired
    // input switch must not become a fresh five-minute opportunity to resume.
    if (inputChange.matches(id) && inputChange.expired(nowMs)) {
        onTimeout.run()
        return false
    }
    if (!pauseDuplex(id, automatic, handoff)) return false
    inputChange.cancel()
    return true
}

// A separate, nonexported microphone foreground service. Media resumption never
// starts it; only a visible activity with an explicit permission/consent action
// connects. Stop/force-stop destroys capture; the saved pairing is reusable.
class MicrophoneService : Service() {
    private val handler = Handler(Looper.getMainLooper())
    private val state = SessionLifecycle()
    private val observers = mutableSetOf<(MicrophoneView) -> Unit>()
    private var receiver: StreamReceiver? = null
    @Volatile private var wakeLock: PowerManager.WakeLock? = null
    private var muted = true
    // The worker actually opened verified unmuted capture in this phone session;
    // desired-state reports during a network hold are not evidence. Input
    // switches and duplex resumes keep it. Windows may unmute only after it.
    private var phoneEnabledCapture = false
    private var sessionOptions = MicrophoneSessionOptions() // Captured at explicit Connect.
    private var outputEnabled = true
    private var outputSelection = lastView.session.outputSelection
    private var outputPause: OutputPause? = null
    private val mediaFocus = MediaOutputFocus()
    private val outputFocusPause get() = mediaFocus.pause
    private var protectedDefaultSpeaker = false
    private val usesMediaOutput get() = mode.usesMediaOutput(input.kind)
    private val followsDefaultMedia get() = usesMediaOutput && !outputSelection.explicit
    private var fastRecovery = true
    private var adaptiveJitterHold = false
    private var changing = false
    private var destroyed = false
    private var mode = StreamMode.MICROPHONE
    private var input = MicrophoneSelection()
    private val inputChange = PendingRouteChange<MicrophoneSelection>()
    private var inputChangeTimedOut = false
    private var supersededReceiver: String? = null
    private var inputSwitchActionOrigin: String? = null
    private var requestedStop: StreamEnd? = null
    private var focus: AudioFocusRequest? = null
    private var focusGeneration: String? = null
    private var retainedLink: String? = null
    private var resumable = false
    private val pauseWindow = PauseWindow()
    private var foregroundActive = false
    private var noisyRegistered = false
    private val noisy = object : BroadcastReceiver() {
        override fun onReceive(context: Context, intent: Intent) {
            if (intent.action == AudioManager.ACTION_AUDIO_BECOMING_NOISY && receiver?.mediaOutputBecomingNoisy() == true) return
            if (intent.action == AudioManager.ACTION_AUDIO_BECOMING_NOISY && followsDefaultMedia) {
                protectedDefaultSpeaker = true
                receiver?.mediaOutputBecomingNoisy()
                return
            }
            if (intent.action == AudioManager.ACTION_AUDIO_BECOMING_NOISY && usesMediaOutput) return
            if (intent.action == AudioManager.ACTION_AUDIO_BECOMING_NOISY && mode == StreamMode.DUPLEX &&
                state.holdDuplexAfterNoise(inputSwitchActionOrigin, VoiceSessionBridge.handoff) { stop(StopReason.OUTPUT) }) {
                releasePlaybackFocus()
                publish()
            }
        }
    }

    internal class LocalBinder(service: MicrophoneService) : Binder() {
        @Volatile var service: MicrophoneService? = service
            internal set
    }
    private val localBinder = LocalBinder(this)
    private val audioDevices: (List<RemovedAudioPort>) -> Unit = ::devicesRemoved
    override fun onCreate() {
        super.onCreate()
        VoiceSessionBridge.registerMicrophone(this)
        AudioPortWatch.observe(this, audioDevices, added = ::devicesAdded)
    }

    private fun devicesAdded(added: List<OutputDevice>) {
        val id = state.token ?: return
        if (destroyed || !usesMediaOutput ||
            !state.view.protectOnPlaybackAddition(outputSelection, added, replacingInput = supersededReceiver == id)) return
        // The headset can leave again before the next worker starts.
        // Retire only the temporary speaker, without requesting a resume.
        outputSelection = outputSelection.forPlaybackResume(protectDefaultSpeaker = true)
        protectedDefaultSpeaker = true
        publish()
    }

    private fun devicesRemoved(removed: List<RemovedAudioPort>) {
        if (destroyed || !state.view.retained || state.view.phase == SessionPhase.STOPPING) return
        val lostInput = input.lostPort(removed)
        val updated = if (mode.playback) outputSelection.afterRemoval(removed) else outputSelection
        if (!lostInput && updated === outputSelection) return
        outputSelection = updated
        if (!lostInput && updated.temporarySpeaker) { publish(); return }
        if (lostInput) input = input.afterRemoval(removed)
        // Stop also cancels an input switch waiting for the old worker to
        // finish. A Bluetooth microphone owns both directions, so losing an
        // unused media pin must only invalidate a future switch to that pin.
        when {
            !state.view.runningWithDevices -> {
                // A direct port cannot return by ID alone. Drop any queued
                // Play or focus return but retain the original pause deadline.
                if (state.cancelInvalidResume(currentView(), VoiceSessionBridge.handoff)) releasePlaybackFocus()
                publish()
            }
            lostInput -> {
                // An active worker supplies its own failure headline. The
                // service also cancels any replacement already in teardown.
                receiver?.stopForInputRouteChange("The selected microphone was disconnected.",
                    UiText.Res(R.string.stream_input_disconnected))
                stop(StopReason.FAILURE, MicrophoneRouteProblem.UNAVAILABLE.detail,
                    UiText.Res(R.string.mic_route_unavailable))
            }
            usesMediaOutput -> stop(StopReason.OUTPUT)
            else -> publish()
        }
    }
    override fun onBind(intent: Intent?): IBinder = localBinder
    internal fun currentViewForVoice(): MicrophoneView {
        expirePauseIfNeeded()
        return currentView()
    }
    internal fun observe(observer: (MicrophoneView) -> Unit) {
        expirePauseIfNeeded(); observers.add(observer); observer(lastView)
    }
    internal fun removeObserver(observer: (MicrophoneView) -> Unit) { observers.remove(observer) }
    internal fun outputActionToken(): String? = state.token.takeIf {
        !destroyed && state.view.retained && state.view.phase != SessionPhase.STOPPING
    }

    internal fun connectFromActivity(text: String, requestedMode: StreamMode, devices: MicrophoneDevices,
        enabledOutput: Boolean, fast: Boolean, adaptiveJitterHold: Boolean, discoveryRevision: Long? = null) {
        if (state.view.retained) return
        inputSwitchActionOrigin = null
        phoneEnabledCapture = false
        sessionOptions = MicrophoneSessionOptions.forConnect(AppAudioSettings.load(this))
        outputEnabled = enabledOutput && requestedMode.playback
        fastRecovery = fast
        this.adaptiveJitterHold = adaptiveJitterHold
        outputSelection = devices.output
        outputPause = null; mediaFocus.granted(); protectedDefaultSpeaker = false
        beginConnection(text, requestedMode, devices.input, false, false, discoveryRevision = discoveryRevision)
    }
    private fun beginConnection(text: String, requestedMode: StreamMode, requestedInput: MicrophoneSelection,
        initiallyMuted: Boolean, keepFocus: Boolean, resume: SessionResume.Reason? = null,
        discoveryRevision: Long? = if (resume != null) state.view.discoveryRevision else null) {
        require(requestedMode.microphone)
        val invitation = LanInvitation.parse(text)
        require(invitation.version == 3 && !invitation.expired())
        check(checkSelfPermission(Manifest.permission.RECORD_AUDIO) == PackageManager.PERMISSION_GRANTED)
        if (requestedInput.kind.bluetooth && !BluetoothAudioIdentity.permitted(this))
            throw MicrophoneRouteException(MicrophoneRouteProblem.BLUETOOTH_PERMISSION)
        if (!MicrophoneRouting.available(this, requestedInput))
            throw MicrophoneRouteException(MicrophoneRouteProblem.UNAVAILABLE)
        val selectedOutput = if (requestedMode.usesMediaOutput(requestedInput.kind)) {
            if (AppAudioSettings.load(this).needsOutputSelection(outputSelection))
                throw IllegalStateException("Output selection unavailable")
            // A live input change may spend several seconds closing the old peer.
            OutputPermissions.whileGranted(outputSelection.kind, { checkSelfPermission(it) == PackageManager.PERMISSION_GRANTED }) {
                OutputDevices.refresh(this, outputSelection)
            } ?: throw IllegalStateException("Output selection unavailable")
        } else outputSelection
        val id = UUID.randomUUID().toString()
        val destination = "Computer: ${invitation.host}:${invitation.port}"
        val uiDestination = UiText.Res(R.string.status_computer, invitation.host, invitation.port)
        if (resume == SessionResume.Reason.MANUAL || resume == SessionResume.Reason.FOCUS_REGAIN) {
            if (!pauseWindow.beginDuplexResume(state, id, destination, android.os.SystemClock.elapsedRealtime(), uiDestination)) {
                interruptionTimeout.run()
                return
            }
        } else {
            check(state.begin(id, destination, discoveryRevision = discoveryRevision, uiDestination = uiDestination))
        }
        outputSelection = selectedOutput
        mode = requestedMode
        input = requestedInput
        retainedLink = text; resumable = false
        muted = initiallyMuted; changing = true
        inputChangeTimedOut = false
        supersededReceiver = null
        requestedStop = null
        handler.removeCallbacks(interruptionTimeout)
        pauseWindow.clear()
        try {
            // Initial consent comes from the visible activity. Focus resumption
            // stays inside this existing foreground microphone service; no
            // restart ticket or saved consent survives Stop/process death.
            getSystemService(NotificationManager::class.java).createNotificationChannel(
                NotificationChannel(CHANNEL, getString(R.string.mic_channel_name), NotificationManager.IMPORTANCE_LOW))
            val types = ServiceInfo.FOREGROUND_SERVICE_TYPE_MICROPHONE or
                (if (mode.playback) ServiceInfo.FOREGROUND_SERVICE_TYPE_MEDIA_PLAYBACK else 0)
            if (!foregroundActive) {
                startService(Intent(this, MicrophoneService::class.java))
                startForeground(NOTIFICATION, notification(id), types)
                foregroundActive = true
            } else {
                startForeground(NOTIFICATION, notification(id), types)
            }
            if ((mode.playback || input.kind.bluetooth) && !keepFocus) {
                // Promotion precedes focus/audio on Android 15+. Duplex retains
                // its existing consent through a bounded focus interruption.
                releasePlaybackFocus()
                val generation = UUID.randomUUID().toString()
                focusGeneration = generation
                val request = AudioFocusRequest.Builder(AudioManager.AUDIOFOCUS_GAIN)
                    .setAudioAttributes(MicrophoneRouting.attributes(input)).setWillPauseWhenDucked(true)
                    .setOnAudioFocusChangeListener({ change ->
                        if (!destroyed && focusGeneration == generation) focusChanged(change)
                    }, handler).build()
                focus = request
                if (getSystemService(AudioManager::class.java).requestAudioFocus(request) != AudioManager.AUDIOFOCUS_REQUEST_GRANTED) {
                    finish(id, StreamEnd(StopReason.FAILURE, "Android did not grant audio focus. Stop other playback, keep MicDrop open and tap ${mode.reconnectAction} again.",
                        uiMessage = UiText.Retryable(R.string.mic_focus_denied_action, R.string.mic_focus_denied_no_action,
                            defaultIsReconnect = mode == StreamMode.PLAYBACK)))
                    return
                }
                mediaFocus.granted()
            }
            if (mode.playback && !input.kind.bluetooth && !noisyRegistered) {
                // Bluetooth transition/disconnect is verified by the
                // session's concrete communication/output route watchers.
                val filter = IntentFilter(AudioManager.ACTION_AUDIO_BECOMING_NOISY)
                if (Build.VERSION.SDK_INT >= 33) registerReceiver(noisy, filter, RECEIVER_NOT_EXPORTED)
                else registerReceiver(noisy, filter)
                noisyRegistered = true
            }
            wakeLock = getSystemService(PowerManager::class.java)
                .newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "MicDrop:microphone").apply { setReferenceCounted(false) }
            handler.removeCallbacks(renewWakeLock); renewWakeLock.run()
            outputPause = if (usesMediaOutput) outputFocusPause ?: (if (followsDefaultMedia) OutputPause.ROUTE else null) else null
            var remembered = false
            receiver = StreamReceiver(applicationContext, invitation, fastRecovery, null,
                { message, uiMessage -> handler.post { if (acceptReceiverUpdate(id) && state.update(id, message = message, uiMessage = uiMessage)) publish() } },
                { report -> handler.post { if (acceptReceiverUpdate(id) && state.update(id, diagnostics = report)) publish() } },
                { phase -> handler.post { if (acceptReceiverUpdate(id) && state.update(id, phase = phase)) {
                    if (phase == SessionPhase.PLAYING) {
                        inputSwitchActionOrigin = null
                        resumable = mode == StreamMode.DUPLEX
                        // A playing headset has taken both directions back. Don't advertise
                        // an earlier temporary speaker as the next media output.
                        if (mode == StreamMode.DUPLEX && input.kind.bluetooth && outputSelection.temporarySpeaker)
                            outputSelection = OutputSelection()
                        if (!remembered) { remembered = true; SavedConnections.get(applicationContext).remember(text) }
                    }
                    publish()
                } } },
                { end -> handler.post { if (!destroyed) finish(id, end) } },
                reconnect = true, mode = mode, microphoneSelection = input, initiallyMicrophoneMuted = initiallyMuted,
                adaptiveJitterHold = adaptiveJitterHold,
                resume = resume,
                phoneControlBinding = PhoneControlBinding(current = {
                    if (!acceptReceiverUpdate(id) || state.token != id || !state.view.active ||
                        state.view.phase in listOf(SessionPhase.STOPPING, SessionPhase.PAUSING)) null
                    else PhoneLiveSettings(if (input.kind.bluetooth) AudioManager.STREAM_VOICE_CALL else AudioManager.STREAM_MUSIC,
                        outputEnabled = outputEnabled.takeIf { mode.playback },
                        microphoneMuted = muted.takeIf { phoneControlMuteOffered() },
                        output = PhoneOutputControl.session(mode, outputSelection),
                        outputLive = PhoneOutputControl.live(mode, input.kind))
                }, apply = { changes ->
                    (changes["live.output_enabled"] as? Boolean)?.let { setOutputEnabled(it, fromWindows = true); check(outputEnabled == it) }
                    (changes["live.microphone_muted"] as? Boolean)?.let {
                        check(phoneControlMuteOffered()); setMuted(it, fromWindows = true); check(muted == it)
                    }
                }, changed = { publish() }, applyOutput = { selected ->
                    check(PhoneOutputControl.accepts(state.view.phase, selected.kind) { checkSelfPermission(it) == PackageManager.PERMISSION_GRANTED } &&
                        setOutputSelection(selected) && outputSelection.sameEndpoint(selected))
                }),
                initiallyOutputEnabled = outputEnabled,
                outputSelection = outputSelection,
                onOutputSelection = { selected -> handler.post {
                    if (acceptReceiverUpdate(id) && state.token == id && state.view.active &&
                        state.view.phase !in listOf(SessionPhase.STOPPING, SessionPhase.PAUSING) &&
                        outputSelection.acceptsWorkerUpdate(selected) && receiver?.matchesOutputSelection(selected) == true) {
                        val updateSavedOutput = AppAudioSettings.acceptsOutputReport(this, outputSelection, selected)
                        outputSelection = selected
                        // Do not overwrite a newer Windows choice saved for the next connection.
                        if (updateSavedOutput) AppAudioSettings.selectOutput(this, selected)
                        publish()
                    }
                } },
                protectedDefaultSpeaker = protectedDefaultSpeaker,
                initiallyOutputFocus = outputFocusPause,
                onOutputState = { pause, protectedSpeaker -> handler.post {
                    if (acceptReceiverUpdate(id) && state.token == id && state.view.active &&
                        receiver?.matchesOutputState(pause, protectedSpeaker) == true &&
                        state.view.phase !in listOf(SessionPhase.STOPPING, SessionPhase.PAUSING)) {
                        outputPause = pause; protectedDefaultSpeaker = protectedSpeaker; publish()
                    }
                } },
                microphoneProcessing = AppAudioSettings.load(this).let { MicrophoneProcessing(it.echoCancellation, it.noiseReduction) },
                keepMicrophoneActive = sessionOptions.keepMicrophoneActive,
                onMicrophoneSelection = { selected -> handler.post {
                    if (acceptReceiverUpdate(id) && state.token == id && state.view.active &&
                        state.view.phase != SessionPhase.STOPPING && !input.requiresReselection) {
                        // Keep a verified replacement port for this service's
                        // retained duplex consent, including a queued focus pause.
                        val savedInput = AppAudioSettings.input(this)
                        val updateSavedInput = savedInput.acceptsInputReport(input, selected)
                        input = selected
                        if (updateSavedInput) AppAudioSettings.selectInput(this, selected.copy(leStereo = AppAudioSettings.load(this).leStereo))
                        publish()
                    }
                } },
                wakeLockHeld = { wakeLock?.isHeld ?: false },
                foregroundTypes = { foregroundServiceType },
                onNetworkStatus = { message, uiNetwork -> handler.post {
                    if (acceptReceiverUpdate(id) && state.update(id, networkStatus = message, uiNetworkStatus = uiNetwork)) publish()
                } },
                onHostAudioState = { hostMuted, hostDeafened -> handler.post {
                    if (acceptReceiverUpdate(id) && state.update(id, hostMuted = hostMuted, hostDeafened = hostDeafened)) publish()
                } },
                onMicrophoneState = { value, pending -> handler.post {
                    if (acceptReceiverUpdate(id) && state.token == id && state.view.phase !in listOf(SessionPhase.STOPPING, SessionPhase.PAUSING) &&
                        receiver?.microphoneMuteRequested() == value) {
                        muted = value; changing = pending
                        publish()
                    }
                } },
                onMicrophoneCaptureEnabled = { handler.post {
                    if (acceptReceiverUpdate(id) && state.token == id && state.view.retained &&
                        state.view.phase !in listOf(SessionPhase.STOPPING, SessionPhase.PAUSING)) {
                        phoneEnabledCapture = true
                        publish()
                    }
                } })
            publish(); receiver?.start()
        } catch (_: Exception) {
            finish(id, StreamEnd(StopReason.FAILURE, "Microphone return could not start. Keep MicDrop open, grant microphone permission and check Android's microphone privacy setting.",
                uiMessage = UiText.Res(R.string.mic_start_failed)))
        }
    }

    private fun acceptReceiverUpdate(id: String) = !destroyed && supersededReceiver != id
    private fun phoneControlMuteOffered() = MicrophoneView(state.view, muted, changing, mode).offersPhoneControlMute(
        MicrophonePermissions.denial(input.kind) { checkSelfPermission(it) == PackageManager.PERMISSION_GRANTED } == null,
        phoneEnabledCapture)
    internal fun inputActionToken(): String? = state.token.takeIf {
        !destroyed && !expirePauseIfNeeded() && MicrophoneView(state.view, muted, changing, mode).canChooseInput
    }
    internal fun switchInputFromActivity(devices: MicrophoneDevices, expected: String): Boolean {
        val selected = devices.input
        if (inputActionToken() != expected || !MicrophoneRouting.available(this, selected) ||
            MicrophonePermissions.denial(selected.kind) { checkSelfPermission(it) == PackageManager.PERMISSION_GRANTED } != null) return false
        if (mode.usesMediaOutput(selected.kind) && AppAudioSettings.load(this).needsOutputSelection(outputSelection)) return false
        val mediaOutput = devices.outputForInputSwitch(mode, outputSelection,
            { checkSelfPermission(it) == PackageManager.PERMISSION_GRANTED }) { OutputDevices.refresh(this, it) } ?: return false
        if (selected.sameInputRoute(input)) return true
        val previous = input.kind
        if (state.view.phase in listOf(SessionPhase.PAUSED, SessionPhase.INTERRUPTED)) {
            input = selected; outputSelection = mediaOutput
        } else {
            if (!inputChange.begin(expected, selected, android.os.SystemClock.elapsedRealtime())) return false
            if (!state.switchRoute(expected)) { inputChange.cancel(); return false }
            supersededReceiver = expected; inputSwitchActionOrigin = expected
            input = selected; outputSelection = mediaOutput; changing = true
            receiver?.close(StopReason.PAUSE)
            handler.postDelayed(inputChangeTimeout, 20000)
        }
        // Read after the old gate closes. A paused session has no worker.
        // A temporary speaker override from before the headset cannot resume.
        if (outputSelection.protectSpeakerOnInputChange(mode, previous, selected.kind,
                receiver?.protectSpeakerOnResume() == true)) {
            outputSelection = outputSelection.forPlaybackResume(protectDefaultSpeaker = true)
            protectedDefaultSpeaker = true
        }
        AppAudioSettings.selectInput(this, selected)
        if (inputChange.matches(expected)) {
            // A call can start on either side of the selection. Changing the
            // microphone is not a request to take audio back from another app.
            mediaFocus.takeForInputSwitch()?.let { pause ->
                val automatic = pause == OutputPause.FOCUS
                pauseForFocus(expected, automatic, if (automatic) StopReason.FOCUS_TRANSIENT else StopReason.FOCUS_PERMANENT)
                return true
            }
        }
        publish()
        return true
    }
    private val inputChangeTimeout = Runnable {
        inputChangeTimedOut = true; inputChange.cancel()
        stop(StopReason.FAILURE)
    }
    internal fun setOutputSelection(selected: OutputSelection): Boolean {
        if (expirePauseIfNeeded() || destroyed || !mode.playback || state.view.phase !in listOf(SessionPhase.PLAYING,
                SessionPhase.RECOVERING, SessionPhase.ROUTE_RECOVERING, SessionPhase.PAUSED, SessionPhase.INTERRUPTED) ||
            (input.kind.bluetooth && selected.temporarySpeaker) ||
            OutputPermissions.denial(selected.kind) { checkSelfPermission(it) == PackageManager.PERMISSION_GRANTED } != null) return false
        val refreshed = OutputDevices.refresh(this, selected) ?: return false
        outputSelection = refreshed
        if (selected.kind == OutputKind.PHONE) protectedDefaultSpeaker = false
        AppAudioSettings.selectOutput(this, refreshed)
        state.acceptOutputChoice()
        // Bluetooth microphone playback stays on its coupled communication sink.
        // Keep the media choice for a later switch to a phone/wired/USB input.
        if (!input.kind.bluetooth) receiver?.setOutputSelection(refreshed)
        publish()
        return true
    }

    internal fun setMuted(value: Boolean, fromWindows: Boolean = false) {
        if (expirePauseIfNeeded()) return
        if (!MicrophoneView(state.view, muted, changing, mode).canSetMuted(value)) return
        muted = value
        AppAudioSettings.update(this) { it.afterMute(value, fromWindows) }
        if (state.view.phase in listOf(SessionPhase.PAUSED, SessionPhase.INTERRUPTED, SessionPhase.PAUSING)) {
            // Changing the retained preference cannot start capture while paused.
            changing = state.view.phase == SessionPhase.PAUSING
        } else { changing = true; receiver?.setMicrophoneMuted(value) }
        publish()
    }
    internal fun setOutputEnabled(enabled: Boolean, fromWindows: Boolean = false) {
        if (expirePauseIfNeeded() || destroyed || !mode.playback || !state.view.canSetOutput) return
        outputEnabled = enabled
        AppAudioSettings.update(this) { it.afterOutput(enabled, fromWindows) }
        if (enabled && outputFocusPause != null) resumeOutputFocus()
        receiver?.setOutputEnabled(enabled)
        publish()
    }
    private fun canResumeOutputFocus() = mediaFocus.canResumeFromNotification(
        outputEnabled, usesMediaOutput && state.view.runningWithDevices && receiver != null && supersededReceiver == null)

    private fun resumeOutputFocus() {
        val request = focus ?: return
        if (getSystemService(AudioManager::class.java).requestAudioFocus(request) == AudioManager.AUDIOFOCUS_REQUEST_GRANTED) {
            mediaFocus.granted(); receiver?.setOutputFocus(null)
        }
    }
    private fun focusChanged(change: Int) {
        val id = state.token ?: return
        // A live media output can pause independently. During an input
        // replacement the selected microphone describes the next worker.
        if (state.view.hasLiveMediaOutput(usesMediaOutput, receiver != null, supersededReceiver)) {
            when (change) {
                AudioManager.AUDIOFOCUS_GAIN -> if (mediaFocus.gain()) receiver?.setOutputFocus(null)
                AudioManager.AUDIOFOCUS_LOSS_TRANSIENT, AudioManager.AUDIOFOCUS_LOSS_TRANSIENT_CAN_DUCK -> {
                    // Repeated transient loss cannot re-arm a permanent loss.
                    mediaFocus.lose(true)
                    receiver?.setOutputFocus(outputFocusPause)
                }
                AudioManager.AUDIOFOCUS_LOSS -> {
                    mediaFocus.lose(false)
                    receiver?.setOutputFocus(outputFocusPause)
                    focus?.let { getSystemService(AudioManager::class.java).abandonAudioFocusRequest(it) }
                }
            }
            return
        }
        when (change) {
            AudioManager.AUDIOFOCUS_GAIN -> {
                if (mediaFocus.gain()) receiver?.setOutputFocus(null)
                else if (state.focusGained()) resumeConnection(false)
            }
            AudioManager.AUDIOFOCUS_LOSS_TRANSIENT, AudioManager.AUDIOFOCUS_LOSS_TRANSIENT_CAN_DUCK ->
                pauseForFocus(id, true, StopReason.FOCUS_TRANSIENT)
            AudioManager.AUDIOFOCUS_LOSS -> pauseForFocus(id, false, StopReason.FOCUS_PERMANENT)
        }
    }
    private fun pauseForFocus(id: String, automatic: Boolean, reason: StopReason) {
        if (mode != StreamMode.DUPLEX || !resumable || retainedLink == null) { stop(StopReason.FOCUS); return }
        if (state.view.phase == SessionPhase.PAUSED) return
        val firstPause = state.view.phase !in listOf(SessionPhase.PAUSING, SessionPhase.INTERRUPTED)
        if (!state.pauseDuplexForFocus(id, automatic, inputChange, android.os.SystemClock.elapsedRealtime(),
                inputChangeTimeout, VoiceSessionBridge.handoff)) return
        handler.removeCallbacks(inputChangeTimeout)
        changing = receiver != null
        // Immediate sample gates, then worker-owned Stop/teardown releases SCO.
        // Never create the replacement peer until the old worker has finished.
        receiver?.close(reason)
        pauseWindow.retain(android.os.SystemClock.elapsedRealtime())
        if (firstPause) handler.postDelayed(interruptionTimeout, pauseWindow.limitMs)
        if (!state.resumeOnFocus) releasePlaybackFocus()
        publish()
    }
    // Nearby consent completes Resume. Keep the original preference
    // until the resumed receiver verifies the route.
    internal fun resumeAfterOutputPermission(selected: OutputSelection): Boolean {
        if (destroyed || expirePauseIfNeeded()) return false
        val refreshed = currentView().pendingResumeOutput(selected,
            { checkSelfPermission(it) == PackageManager.PERMISSION_GRANTED }) { OutputDevices.refresh(this, it) } ?: return false
        outputSelection = refreshed
        resumeFromActivity()
        return true
    }
    internal fun resumeFromActivity() {
        if (expirePauseIfNeeded()) return
        val id = state.token ?: return
        if (!currentView().canResume) return
        if (state.queuePlay(id)) { publish(); return }
        resumeConnection(true)
    }
    private fun resumeConnection(userRequested: Boolean) {
        if (expirePauseIfNeeded()) return
        if (state.view.phase !in listOf(SessionPhase.PAUSED, SessionPhase.INTERRUPTED)) return
        if (!currentView().canResume) return
        val text = retainedLink ?: return
        try {
            val held = focus?.audioAttributes
            val needed = MicrophoneRouting.attributes(input)
            val keepFocus = keepDuplexFocus(userRequested, held?.usage, held?.contentType, needed.usage, needed.contentType)
            beginConnection(text, mode, input, muted, keepFocus, resume = SessionResume.resumed(userRequested))
        } catch (_: Exception) {
            stop(StopReason.FAILURE, "Listen & talk could not resume. Check microphone permission and the selected input, then tap Connect again.",
                UiText.Retryable(R.string.mic_resume_failed_action, R.string.mic_resume_failed_no_action, defaultIsReconnect = false))
        }
    }
    private val interruptionTimeout = Runnable {
        stop(StopReason.FOCUS, "Listen & talk pause ended after 5 minutes. Tap Connect to start again.",
            UiText.Retryable(R.string.mic_pause_expired_action, R.string.mic_pause_expired_no_action, defaultIsReconnect = false))
    }
    private fun expirePauseIfNeeded(): Boolean {
        if (!pauseWindow.expired(android.os.SystemClock.elapsedRealtime())) return false
        interruptionTimeout.run()
        return true
    }
    internal fun stopFromActivity() {
        stop(StopReason.USER)
    }
    private fun stop(reason: StopReason, message: String? = null, uiMessage: UiText? = null) {
        val id = state.token ?: return
        if (!state.stopping(id)) return
        val endUi = uiMessage ?: UiText.StopEnded(mode, reason)
        requestedStop = StreamEnd(reason, message ?: mode.endedMessage(reason), uiMessage = endUi)
        inputSwitchActionOrigin = null
        inputChange.cancel(); handler.removeCallbacks(inputChangeTimeout)
        handler.removeCallbacks(interruptionTimeout)
        pauseWindow.clear()
        retainedLink = null; resumable = false
        changing = true; muted = true
        receiver?.close(reason)
        publish()
        if (receiver == null) finish(id, StreamEnd(reason, message ?: mode.endedMessage(reason), uiMessage = endUi))
    }
    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        if (expirePauseIfNeeded()) return START_NOT_STICKY
        val id = state.token
        val requested = intent?.getStringExtra("generation")
        if (RouteActionScope.accepts(state, requested, inputSwitchActionOrigin,
                intent?.action in listOf(ACTION_STOP, ACTION_MUTE), duplexResume = intent?.action == ACTION_RESUME)) {
            when (intent?.action) {
                ACTION_STOP -> stopFromActivity()
                ACTION_MUTE -> setMuted(true)
                ACTION_UNMUTE -> if (!VoiceSessionBridge.deviceLockedCheck(this)) setMuted(false)
                ACTION_RESUME -> if (!VoiceSessionBridge.deviceLockedCheck(this)) resumeFromActivity()
                // The notification may predate a phone or desktop toggle. Only
                // retry focus, without changing the live switch or saving it.
                ACTION_RESUME_AUDIO -> if (!VoiceSessionBridge.deviceLockedCheck(this) && canResumeOutputFocus()) resumeOutputFocus()
            }
        }
        if (id == null) stopSelf()
        return START_NOT_STICKY
    }
    private fun finish(id: String, end: StreamEnd) {
        if (state.token != id) return
        // Use the same teardown time for the timeout and the replacement.
        // A second clock read can reject the new input after reporting success.
        val now = android.os.SystemClock.elapsedRealtime()
        val switchExpired = inputChangeTimedOut || (inputChange.matches(id) && inputChange.expired(now))
        val stop = if (switchExpired) StreamEnd(StopReason.FAILURE,
            "Microphone change timed out. Capture stayed stopped. Tap Connect when ready.",
            uiMessage = UiText.Retryable(R.string.mic_switch_timeout_action, R.string.mic_switch_timeout_no_action,
                defaultIsReconnect = false)) else requestedStop
        val result = end.withRequestedStop(stop)
        val nextInput = if (state.view.phase == SessionPhase.SWITCHING && result.reason != StopReason.FAILURE)
            inputChange.take(id, now) else null
        inputChange.cancel(); handler.removeCallbacks(inputChangeTimeout)
        val failed = result.reason == StopReason.FAILURE
        val pausing = state.view.phase == SessionPhase.PAUSING && !failed
        if (!state.finish(id, result.message, failed, result.diagnostics, result.uiMessage, result.uiConfirmation)) return
        receiver = null; changing = false
        handler.removeCallbacks(renewWakeLock)
        wakeLock?.let { if (it.isHeld) it.release() }; wakeLock = null
        if (nextInput != null && !failed && !destroyed) {
            releasePlaybackFocus()
            val text = retainedLink
            if (text != null) {
                // Windows sees a phone-initiated (automatic) resume, not a new Connect.
                try { beginConnection(text, mode, nextInput, muted, false, resume = SessionResume.INPUT_SWITCH); return }
                catch (_: Exception) {
                    // Old worker is gone; a failed new preflight ends without capture.
                    state.restorePause(id); state.stopping(id)
                    val failure = end.withRequestedStop(StreamEnd(StopReason.FAILURE,
                        "The selected input could not reconnect. Check permission and the media output, then tap Connect.",
                        uiMessage = UiText.Retryable(R.string.mic_switch_reconnect_failed_action,
                            R.string.mic_switch_reconnect_failed_no_action, defaultIsReconnect = false)))
                    state.finish(id, failure.message, true, failure.diagnostics, failure.uiMessage, failure.uiConfirmation)
                }
            }
        }
        if (pausing) {
            if (expirePauseIfNeeded()) return
            publish()
            if (state.playAfterPause) resumeConnection(true)
            else if (state.resumeOnFocus && state.focusReturned) resumeConnection(false)
            return
        }
        handler.removeCallbacks(interruptionTimeout)
        pauseWindow.clear()
        retainedLink = null; resumable = false; muted = true; phoneEnabledCapture = false
        outputPause = null; mediaFocus.granted(); protectedDefaultSpeaker = false
        inputSwitchActionOrigin = null
        releasePlaybackFocus()
        foregroundActive = false
        microphoneEndCards.micEnded(state.view, PlaybackService.lastView)
        publish(); stopForeground(STOP_FOREGROUND_REMOVE); stopSelf()
    }
    private fun currentView() = MicrophoneView(
        state.view.withMicrophoneAudio(outputEnabled, outputSelection, outputPause, receiver?.bluetoothRecoveryMs,
            replacingInput = supersededReceiver != null) { receiver?.audioHolds() },
        muted, changing, mode, input).withResumeNotice()
    private fun publish() {
        lastView = currentView()
        observers.toList().forEach { it(lastView) }
        state.token?.let { getSystemService(NotificationManager::class.java).notify(NOTIFICATION, notification(it)) }
    }
    private fun action(id: String, name: String, request: Int): PendingIntent = PendingIntent.getService(this, request,
        Intent(this, MicrophoneService::class.java).setAction(name)
            .setData(android.net.Uri.parse("micdrop-internal://microphone/$id/${name.substringAfterLast('.')}"))
            .putExtra("generation", id),
        PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE)
    private fun notification(id: String): Notification {
        val view = currentView()
        val text = view.localizedNotificationText(this)
        val open = PendingIntent.getActivity(this, 203, Intent(this, MainActivity::class.java),
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE)
        val builder = Notification.Builder(this, CHANNEL).setSmallIcon(R.drawable.ic_microphone)
            .setContentTitle(getString(if (mode.playback) R.string.mic_notif_title_duplex else R.string.mic_notif_title_mic))
            .setContentText(text).setStyle(Notification.BigTextStyle().bigText(text))
            .setContentIntent(open).setOngoing(true).setOnlyAlertOnce(true)
            .setCategory(Notification.CATEGORY_SERVICE)
        if (view.canSetMuted(!muted)) {
            val name = if (muted) ACTION_UNMUTE else ACTION_MUTE
            val muteAction = Notification.Action.Builder(null,
                getString(if (muted) R.string.mic_notif_action_unmute else R.string.mic_notif_action_mute),
                action(id, name, if (muted) 204 else 205))
                .apply { if (muted) setAuthenticationRequired(true) }.build()
            builder.addAction(muteAction)
        }
        if (view.canResume) {
            // action uses the generation in both the URI and the extra, so
            // FLAG_UPDATE_CURRENT cannot turn an older tap into a fresh one.
            val resume = action(state.duplexResumeGeneration(id), ACTION_RESUME, 207)
            builder.addAction(Notification.Action.Builder(null, getString(R.string.resume_listen_and_talk), resume)
                .setAuthenticationRequired(true).build())
        }
        if (canResumeOutputFocus())
            builder.addAction(Notification.Action.Builder(null, getString(R.string.mic_notif_action_resume_audio), action(id, ACTION_RESUME_AUDIO, 208))
                .setAuthenticationRequired(true).build())
        builder.addAction(Notification.Action.Builder(null, getString(R.string.stop), action(id, ACTION_STOP, 206)).build())
        return builder.build()
    }
    private val renewWakeLock = object : Runnable {
        override fun run() {
            if (destroyed || !state.view.active ||
                state.view.phase in listOf(SessionPhase.STOPPING, SessionPhase.PAUSING)) return
            wakeLock?.acquire(10 * 60 * 1000L)
            handler.postDelayed(this, 5 * 60 * 1000L)
        }
    }
    private fun releasePlaybackFocus() {
        focusGeneration = null
        focus?.let { runCatching { getSystemService(AudioManager::class.java).abandonAudioFocusRequest(it) } }; focus = null
        if (noisyRegistered) runCatching { unregisterReceiver(noisy) }
        noisyRegistered = false
    }
    override fun onDestroy() {
        AudioPortWatch.remove(audioDevices)
        VoiceSessionBridge.unregisterMicrophone(this)
        destroyed = true; localBinder.service = null; foregroundActive = false; receiver?.close(StopReason.SERVICE); receiver = null
        retainedLink = null; resumable = false
        inputChange.cancel(); handler.removeCallbacks(inputChangeTimeout)
        pauseWindow.clear()
        handler.removeCallbacks(interruptionTimeout)
        handler.removeCallbacks(renewWakeLock)
        wakeLock?.let { if (it.isHeld) it.release() }; wakeLock = null
        releasePlaybackFocus()
        if (state.view.retained) {
            lastView = MicrophoneView(SessionView(SessionPhase.ENDED,
                mode.endedMessage(StopReason.SERVICE), state.view.diagnostics, outputEnabled = outputEnabled,
                outputSelection = outputSelection, uiMessage = UiText.StopEnded(mode, StopReason.SERVICE)),
                mode = mode, input = input)
            microphoneEndCards.micEnded(lastView.session, PlaybackService.lastView)
        }
        observers.clear(); super.onDestroy()
    }
    companion object {
        private const val CHANNEL = "micdrop_microphone"
        private const val NOTIFICATION = 2002
        private const val ACTION_MUTE = "com.maskarauder.micdrop.MICROPHONE_MUTE"
        private const val ACTION_UNMUTE = "com.maskarauder.micdrop.MICROPHONE_UNMUTE"
        private const val ACTION_STOP = "com.maskarauder.micdrop.MICROPHONE_STOP"
        private const val ACTION_RESUME = "com.maskarauder.micdrop.DUPLEX_RESUME"
        private const val ACTION_RESUME_AUDIO = "com.maskarauder.micdrop.AUDIO_RESUME"
        internal var lastView = MicrophoneView()
            private set
    }
}
