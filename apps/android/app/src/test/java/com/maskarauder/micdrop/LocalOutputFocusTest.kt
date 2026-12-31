// SPDX-License-Identifier: MPL-2.0
package com.maskarauder.micdrop

import org.junit.Assert.*
import org.junit.Test

class LocalOutputFocusTest {
    private class Request(val lose: () -> Unit)

    @Test fun deniedFocusPreservesThePausedSessionAndRetryStopsItOnlyAfterTheGrant() {
        val playback = SessionLifecycle()
        playback.restorePause("saved")
        val paused = playback.view
        val events = mutableListOf<String>()
        var granted = false
        val focus = LocalOutputFocus(::Request, {
            events.add(if (granted) "granted" else "denied")
            granted
        }, { events.add("abandon") })
        fun start() = focus.acquire(playback.view.phase, { fail("Unexpected loss") }) {
            events.add("stop")
            assertTrue(playback.stopping("saved", StopReason.USER))
            assertTrue(playback.finish("saved", "Stopped"))
        }

        assertFalse(start())
        assertEquals(paused, playback.view)
        assertEquals("saved", playback.token)
        granted = true
        assertTrue(start())
        assertEquals(listOf("denied", "abandon", "granted", "stop"), events)
        assertEquals(SessionPhase.ENDED, playback.view.phase)
        assertNull(playback.token)
    }

    @Test fun idleTestNeverStopsPlayback() {
        for (phase in listOf(SessionPhase.IDLE, SessionPhase.ENDED)) {
            for (granted in listOf(false, true)) {
                val focus = LocalOutputFocus(::Request, { granted }, {})
                assertEquals(granted, focus.acquire(phase, { fail("Unexpected loss") }) {
                    fail("No paused session to replace")
                })
            }
        }
    }

    @Test fun delayedLossFromADeniedOrStoppedTestCannotEndTheNextTest() {
        val requests = mutableListOf<Request>()
        val abandoned = mutableListOf<Request>()
        val focus = LocalOutputFocus(::Request, {
            requests.add(it)
            requests.size > 1
        }, { abandoned.add(it) })
        var stops = 0
        fun start() = focus.acquire(SessionPhase.IDLE, { stops++; focus.release() }) {
            fail("No paused session")
        }

        assertFalse(start())
        assertTrue(start())
        focus.release()
        assertTrue(start())
        assertFalse(start())
        assertEquals(3, requests.size)
        requests[0].lose()
        requests[1].lose()
        assertEquals(0, stops)
        assertEquals(requests.take(2), abandoned)

        requests[2].lose()
        requests[2].lose()
        focus.release()
        assertEquals(1, stops)
        assertEquals(requests, abandoned)
    }
}
