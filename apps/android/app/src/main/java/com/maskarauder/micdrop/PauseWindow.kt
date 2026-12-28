// SPDX-License-Identifier: MPL-2.0
package com.maskarauder.micdrop

// Each service keeps its own deadline. Handler uptime stops in deep sleep, so
// controls and callbacks also check elapsedRealtime before resuming.
internal class PauseWindow(val limitMs: Long = 5 * 60 * 1000L) {
    private var deadlineMs: Long? = null
    fun retain(nowMs: Long) { if (deadlineMs == null) deadlineMs = nowMs + limitMs }
    fun expired(nowMs: Long): Boolean = deadlineMs?.let { nowMs >= it } ?: false
    fun remainingMs(nowMs: Long): Long? = deadlineMs?.let { (it - nowMs).coerceAtLeast(0L) }
    fun clear() { deadlineMs = null }

    // Permission and route queries can consume the rest of the pause. Keep the
    // old token on expiry so the service can close it and report the timeout.
    fun beginDuplexResume(session: SessionLifecycle, id: String, destination: String, nowMs: Long): Boolean {
        if (deadlineMs == null || expired(nowMs)) return false
        if (session.view.phase != SessionPhase.PAUSED && session.view.phase != SessionPhase.INTERRUPTED) return false
        if (!session.begin(id, destination, resumingDuplex = true)) return false
        clear()
        return true
    }

    // Playback keeps a manual Play ticket. Duplex instead ends the session
    // when its microphone consent expires, even for an explicit Resume.
    fun expirePlayback(session: SessionLifecycle, id: String, nowMs: Long): Boolean {
        if (!session.resumeOnFocus || !expired(nowMs) || !session.pause(id, automatic = false)) return false
        clear()
        return true
    }
}
