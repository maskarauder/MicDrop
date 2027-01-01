// SPDX-License-Identifier: MPL-2.0
package com.maskarauder.micdrop

// A duplex interruption can outlive the user's choice of microphone.
// Manual Resume always requests focus again, even on the same route.
internal fun keepDuplexFocus(userRequested: Boolean, heldUsage: Int?, heldContent: Int?,
    usage: Int, content: Int): Boolean =
    !userRequested && heldUsage == usage && heldContent == content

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
    fun beginDuplexResume(session: SessionLifecycle, id: String, destination: String, nowMs: Long,
        uiDestination: UiText? = null): Boolean {
        if (deadlineMs == null || expired(nowMs)) return false
        if (session.view.phase != SessionPhase.PAUSED && session.view.phase != SessionPhase.INTERRUPTED) return false
        if (!session.begin(id, destination, resumingDuplex = true, uiDestination = uiDestination)) return false
        clear()
        return true
    }

    // Check after the route lookup and before replacing the interrupted token.
    // On timeout the service still needs that token to publish the paused card.
    fun beginPlaybackFocusResume(session: SessionLifecycle, id: String, nowMs: Long): Boolean {
        if (deadlineMs == null || expired(nowMs) || session.view.phase != SessionPhase.INTERRUPTED ||
            !session.resumeOnFocus || !session.focusReturned) return false
        if (!session.begin(id, "")) return false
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
