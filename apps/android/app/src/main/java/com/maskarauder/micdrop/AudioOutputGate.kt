package com.maskarauder.micdrop

internal inline fun applyOutputSetting(enabled: Boolean, request: (Boolean) -> Unit, update: () -> Unit) {
    // A worker can verify a new track during the settings update. Close its
    // gate first. Enabling still waits for preferences and any focus request.
    if (!enabled) request(false)
    update()
    if (enabled) request(true)
}

// StreamReceiver serializes this with its native audio lock. User silence is
// independent of a temporary route hold; verification cannot undo that silence.
internal class AudioOutputGate(enabled: Boolean = true, held: Boolean = false) {
    var enabled = enabled
        private set
    private var held = held
    private var stopped = false
    // A user can restore playback while this gate is muted by choice.
    // Only a hold or Stop still blocks output after that request.
    val playbackHeld get() = stopped || held
    val muted get() = playbackHeld || !enabled

    fun request(value: Boolean) { if (!stopped) enabled = value }
    fun hold() { held = true }
    fun verified() { held = false }
    fun stop() { stopped = true }
}
