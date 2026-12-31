package com.maskarauder.micdrop

internal enum class OutputPause(val detail: String) {
    ROUTE("Playback paused while Android changes the media output."),
    BLUETOOTH("Playback paused to avoid the phone speaker. Reconnect headphones or another audio output, or choose phone speaker explicitly."),
    UNAVAILABLE("Playback paused because Android audio output is unavailable. Reconnect an output or choose it again."),
    SELECTED_BLUETOOTH("Playback paused while restoring the selected Bluetooth output."),
    FOCUS("Playback paused for another app. The microphone keeps its current setting."),
    FOCUS_MANUAL("Playback paused after another app took audio focus. Toggle Play desktop audio off and on to resume.");

    fun detail(bluetoothRecoveryMs: Int?): String =
        if (this == SELECTED_BLUETOOTH && bluetoothRecoveryMs != null)
            detail.removeSuffix(".") + " (up to ${ConnectionTimeout.seconds(bluetoothRecoveryMs)} seconds)."
        else detail
}

// A duplex Bluetooth mic owns both directions. Its worker has no media route
// to snapshot, even when the headset was the last place the user heard audio.
internal fun OutputSelection.protectSpeakerOnInputChange(mode: StreamMode, previous: MicrophoneKind,
    next: MicrophoneKind, workerProtected: Boolean): Boolean =
    mode == StreamMode.DUPLEX && (!explicit || temporarySpeaker) &&
        (workerProtected || (previous.bluetooth && !next.bluetooth))

// Worker and route callbacks serialize this with the receiver's audio lock.
// This hold never changes user silence, microphone consent/mute, or the peer.
internal class DefaultOutputPolicy(initial: OutputSelection, protectedSpeaker: Boolean = false) {
    private var followsDefault = !initial.explicit
    private var protectSpeaker = protectedSpeaker
    private var lastRouteWasWired = false
    private var stopped = false
    var pause: OutputPause? = if (followsDefault) OutputPause.ROUTE else null
        private set
    val speakerProtected get() = followsDefault && protectSpeaker
    // The paused service has no device observer. Carry the last actual headphone route across
    // that gap without changing live Android routing or treating connected ports as active.
    val protectSpeakerOnResume get() = followsDefault && (protectSpeaker || lastRouteWasWired)
    val held get() = stopped || pause != null

    // Only playback has a restorable media card. A wired route can change
    // what that card must remember without changing the live speaker gate.
    fun protectionForService(mode: StreamMode): Boolean =
        if (mode == StreamMode.PLAYBACK) protectSpeakerOnResume else speakerProtected

    // Radio shutdown can leave Android's track/prediction unavailable while
    // the last Bluetooth media port has already disappeared. Inventory only
    // explains this existing hold; it never verifies a route or releases audio.
    fun pauseForInventory(bluetoothAvailable: Boolean): OutputPause? =
        if (speakerProtected && !bluetoothAvailable &&
            (pause == OutputPause.ROUTE || pause == OutputPause.UNAVAILABLE)) OutputPause.BLUETOOTH else pause

    fun select(selection: OutputSelection, protectSpeakerOnReturn: Boolean = false) {
        if (stopped) return
        followsDefault = !selection.explicit
        if (!followsDefault) lastRouteWasWired = false
        // Choosing phone speaker is an explicit override. Switching back to
        // default later starts a fresh routing choice, without storing ports.
        if (selection.kind == OutputKind.PHONE) protectSpeaker = false
        if (followsDefault && protectSpeakerOnReturn) protectSpeaker = true
        pause = if (followsDefault) OutputPause.ROUTE else null
    }
    fun changing() { if (!stopped && followsDefault) pause = OutputPause.ROUTE }
    fun noisy() {
        if (!stopped && followsDefault) { protectSpeaker = true; pause = OutputPause.ROUTE }
    }
    fun unavailable() { if (!stopped && followsDefault) pause = OutputPause.UNAVAILABLE }
    fun observe(kinds: List<OutputKind>?) {
        if (stopped || !followsDefault) return
        if (kinds.isNullOrEmpty()) { pause = OutputPause.ROUTE; return }
        lastRouteWasWired = OutputKind.PHONE !in kinds && kinds.any { it == OutputKind.WIRED || it == OutputKind.USB }
        if (kinds.any { it.bluetooth }) protectSpeaker = true
        pause = if (protectSpeaker && OutputKind.PHONE in kinds) OutputPause.BLUETOOTH else null
    }
    fun stop() { stopped = true }
}

// Android may invalidate its AudioTrack during a Bluetooth handover. Recreate
// playout only, on the existing peer/worker, with a finite budget per device
// change. A broken output cannot trap the heartbeat in an endless retry loop.
internal class OutputRestartBudget(private val maximum: Int = 2, private val intervalMs: Long = 1000) {
    private var attempts = 0
    private var nextAt = 0L
    private var requested = false
    private var stopped = false
    fun newRoute() { if (!stopped) { attempts = 0; nextAt = 0; requested = false } }
    fun request() { if (!stopped && attempts < maximum) requested = true }
    fun settled() { requested = false }
    fun take(nowMs: Long): Boolean {
        if (stopped || !requested || attempts >= maximum || nowMs < nextAt) return false
        requested = false; attempts++; nextAt = nowMs + intervalMs
        return true
    }
    fun stop() { stopped = true; requested = false }
}

internal class MediaOutputFocus {
    var pause: OutputPause? = null
        private set
    // The old worker can no longer hold playback once it closes. Transfer
    // its interruption to the duplex session until focus or the user returns.
    fun takeForInputSwitch(): OutputPause? = pause.also { pause = null }
    fun lose(automatic: Boolean) {
        if (!automatic) pause = OutputPause.FOCUS_MANUAL
        else if (pause != OutputPause.FOCUS_MANUAL) pause = OutputPause.FOCUS
    }
    fun gain(): Boolean {
        if (pause != OutputPause.FOCUS) return false
        pause = null
        return true
    }
    fun granted() { pause = null }
    fun canResumeFromNotification(outputEnabled: Boolean, hasLiveOutput: Boolean): Boolean =
        pause == OutputPause.FOCUS_MANUAL && outputEnabled && hasLiveOutput
}
