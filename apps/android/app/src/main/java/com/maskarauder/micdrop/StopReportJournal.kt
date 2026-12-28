package com.maskarauder.micdrop

// Keep live controls and signaling out of the reusable measurements. A new
// host status or Stop can arrive before the next WebRTC stats sample.
internal fun streamReportText(snapshot: String, mode: StreamMode, outputEnabled: Boolean,
    hostMuted: Boolean, hostDeafened: Boolean, signaling: String, hasAudioSnapshot: Boolean = true): String {
    val output = if (hasAudioSnapshot) "App audio output: ${if (outputEnabled) "enabled" else "silenced"}" else null
    val notice = hostAudioNotice(hostMuted, hostDeafened,
        playbackActive = mode.playback && outputEnabled, microphoneActive = mode.microphone)
    return listOfNotNull(snapshot, output, notice, signaling).joinToString("\n")
}

// Written by the session owner before each teardown boundary. Persistence is
// best effort; failure must not prevent local gates, Stop, or media destruction.
internal class StopReportJournal(private val header: String, private val save: (String) -> Unit) {
    private var snapshot = "No periodic stream snapshot was collected."
    private var point = "session_start"
    private var complete = false

    fun snapshot(value: String) {
        if (value.isNotBlank()) snapshot = value.take(48 * 1024)
        persist()
    }

    // A plain Stop can succeed even after Windows rejects the optional report.
    // Put its receipt before the bounded measurements and never include response text.
    fun terminalSnapshot(value: String, hasToken: Boolean, pendingCancellation: Boolean, acknowledged: Boolean?) {
        val outcome = when {
            !hasToken && !pendingCancellation -> "not sent (no session token)"
            acknowledged == null -> "unknown"
            !hasToken -> if (acknowledged) "pending offer cancelled" else "pending offer cancellation not confirmed"
            acknowledged -> "acknowledged"
            else -> "not confirmed"
        }
        snapshot("Windows Stop: $outcome\n$value")
    }

    fun checkpoint(value: String) {
        point = value
        persist()
    }

    fun completed() { complete = true; checkpoint("worker_complete") }

    fun text(): String = "$header\nLast recorded session step: $point\n" +
        "Worker cleanup: ${if (complete) "completed" else "not confirmed complete"}\n\n$snapshot"

    private fun persist() { try { save(text()) } catch (_: Exception) { } }
}
