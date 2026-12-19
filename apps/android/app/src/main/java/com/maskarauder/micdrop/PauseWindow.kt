// SPDX-License-Identifier: MPL-2.0
package com.maskarauder.micdrop

// Each service keeps its own deadline. Handler uptime stops in deep sleep, so
// controls and callbacks also check elapsedRealtime before resuming.
internal class PauseWindow(val limitMs: Long = 5 * 60 * 1000L) {
    private var deadlineMs: Long? = null
    fun retain(nowMs: Long) { if (deadlineMs == null) deadlineMs = nowMs + limitMs }
    fun expired(nowMs: Long): Boolean = deadlineMs?.let { nowMs >= it } ?: false
    fun clear() { deadlineMs = null }

    // Playback keeps a manual Play ticket. Duplex instead ends the session
    // when its microphone consent expires, even for an explicit Resume.
    fun expirePlayback(session: SessionLifecycle, id: String, nowMs: Long): Boolean {
        if (!session.resumeOnFocus || !expired(nowMs) || !session.pause(id, automatic = false)) return false
        clear()
        return true
    }
}
