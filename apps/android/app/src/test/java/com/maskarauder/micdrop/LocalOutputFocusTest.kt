// SPDX-License-Identifier: MPL-2.0
package com.maskarauder.micdrop

import org.junit.Assert.*
import org.junit.Test

class LocalOutputFocusTest {
    @Test fun deniedFocusPreservesThePausedSessionAndRetryStopsItOnlyAfterTheGrant() {
        val playback = SessionLifecycle()
        playback.restorePause("saved")
        val paused = playback.view
        val events = mutableListOf<String>()
        fun start(granted: Boolean) = requestLocalOutputFocus(playback.view.phase, {
            events.add(if (granted) "granted" else "denied")
            granted
        }) {
            events.add("stop")
            assertTrue(playback.stopping("saved", StopReason.USER))
            assertTrue(playback.finish("saved", "Stopped"))
        }

        assertFalse(start(false))
        assertEquals(paused, playback.view)
        assertEquals("saved", playback.token)
        assertTrue(start(true))
        assertEquals(listOf("denied", "granted", "stop"), events)
        assertEquals(SessionPhase.ENDED, playback.view.phase)
        assertNull(playback.token)
    }

    @Test fun idleTestNeverStopsPlayback() {
        for (phase in listOf(SessionPhase.IDLE, SessionPhase.ENDED)) {
            for (granted in listOf(false, true)) {
                assertEquals(granted, requestLocalOutputFocus(phase, { granted }) {
                    fail("No paused session to replace")
                })
            }
        }
    }
}
