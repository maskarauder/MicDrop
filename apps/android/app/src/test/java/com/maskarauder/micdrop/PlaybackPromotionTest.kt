// SPDX-License-Identifier: MPL-2.0
package com.maskarauder.micdrop

import org.junit.Assert.*
import org.junit.Test

class PlaybackPromotionTest {
    private val session = SessionLifecycle()
    private var pending: String? = null
    private var foreground = false
    private val starts = mutableListOf<String>()
    private val promotion = PlaybackPromotion(session, { pending }, { foreground })

    private fun connect(id: String) {
        assertTrue(session.begin(id, "host"))
        pending = id
    }

    private fun update(required: Boolean = true) = promotion.callback(required, start = {
        starts.add(checkNotNull(pending))
        pending = null
    }, fail = { id ->
        assertTrue(session.finish(id, PLAYBACK_START_DENIED, failed = true))
        pending = null
    })

    @Test fun oldNotificationResultsCannotStartOrEndARetry() {
        connect("old")
        val success = checkNotNull(update())
        val failure = checkNotNull(update())
        assertTrue(session.stopping("old"))
        pending = null
        assertTrue(session.finish("old", "Stopped"))
        assertNull(update())

        connect("retry")
        foreground = true
        success.onSuccess(null)
        failure.onFailure(IllegalStateException())
        assertTrue(starts.isEmpty())
        assertEquals("retry", pending)
        assertEquals("retry", session.token)
        checkNotNull(update()).onSuccess(null)
        assertEquals(listOf("retry"), starts)
    }

    @Test fun onlyAnActualPromotionStartsAudioAndOnlyOnce() {
        connect("first")
        assertNull(update(required = false))
        checkNotNull(update()).onSuccess(null)
        assertTrue(starts.isEmpty())
        assertEquals("first", pending)
        val success = checkNotNull(update())
        val duplicate = checkNotNull(update())
        val lateFailure = checkNotNull(update())
        foreground = true
        success.onSuccess(null)
        duplicate.onSuccess(null)
        lateFailure.onFailure(IllegalStateException())
        assertEquals(listOf("first"), starts)
        assertEquals("first", session.token)
    }

    @Test fun deniedAttemptEndsButTheUntaggedListenerCannotStopItsReplacement() {
        connect("denied")
        checkNotNull(update()).onFailure(IllegalStateException())
        assertEquals(SessionPhase.ENDED, session.view.phase)
        assertFalse(MediaPresentation.of(session.view.phase, false, false).visible)
        assertEquals("Android could not start background playback. Open MicDrop and connect again.", session.view.message)
        connect("retry")
        assertFalse(promotion.shouldStopAfterDenial(hasReceiver = false))
        foreground = true
        checkNotNull(update()).onSuccess(null)
        assertTrue(session.update("retry", SessionPhase.PLAYING))
        assertFalse(promotion.shouldStopAfterDenial(hasReceiver = true))
        foreground = false
        assertTrue(promotion.shouldStopAfterDenial(hasReceiver = true))
        assertTrue(session.pause("retry", false))
        assertFalse(promotion.shouldStopAfterDenial(hasReceiver = true))
    }

    @Test fun stopAndClearedPendingStateRejectBothCallbacks() {
        for (stop in listOf(true, false)) {
            val id = if (stop) "stop" else "destroy"
            connect(id)
            val success = checkNotNull(update())
            val failure = checkNotNull(update())
            if (stop) assertTrue(session.stopping(id)) else pending = null
            foreground = true
            success.onSuccess(null)
            failure.onFailure(IllegalStateException())
            assertTrue(starts.isEmpty())
            assertEquals(id, session.token)
            assertTrue(session.finish(id, "Ended"))
        }
    }
}
