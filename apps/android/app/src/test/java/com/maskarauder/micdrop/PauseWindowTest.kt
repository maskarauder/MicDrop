// SPDX-License-Identifier: MPL-2.0
package com.maskarauder.micdrop

import android.media.AudioAttributes
import org.junit.Assert.*
import org.junit.Test

class PauseWindowTest {
    private val session = SessionLifecycle().apply {
        begin("live", "host")
        update("live", SessionPhase.PLAYING)
        pause("live", automatic = true)
    }
    private val window = PauseWindow().apply { retain(1_000) }

    @Test fun focusReturnAfterAnInputSwitchRequiresMatchingUsageAndContent() {
        val voice = AudioAttributes.USAGE_VOICE_COMMUNICATION
        val media = AudioAttributes.USAGE_MEDIA
        val speech = AudioAttributes.CONTENT_TYPE_SPEECH
        val music = AudioAttributes.CONTENT_TYPE_MUSIC
        assertTrue(keepDuplexFocus(false, voice, speech, voice, speech))
        assertTrue(keepDuplexFocus(false, voice, music, voice, music))
        assertFalse(keepDuplexFocus(false, voice, speech, voice, music)) // SCO to stereo LE
        assertFalse(keepDuplexFocus(false, voice, music, media, music)) // stereo LE to phone
        assertFalse(keepDuplexFocus(false, voice, speech, media, music))
        assertFalse(keepDuplexFocus(false, null, null, media, music))
        assertFalse(keepDuplexFocus(true, voice, speech, voice, speech))
    }

    @Test fun focusAfterSleepNeedsManualPlayEvenIfTheTimerHasNotRun() {
        session.finish("live", "interrupted")
        window.retain(240_000)
        assertFalse(window.expirePlayback(session, "live", 300_999))
        assertTrue(window.expirePlayback(session, "live", 301_000))
        assertFalse(session.focusGained())
        assertEquals(SessionPhase.PAUSED, session.view.phase)
        assertEquals(PAUSED_MESSAGE, session.view.message)
        assertEquals("live", session.token)
        assertFalse(window.expirePlayback(session, "live", 301_001))
    }

    @Test fun cleanupAfterDeadlineDropsAQueuedFocusGainButKeepsTheTicket() {
        assertFalse(session.focusGained())
        assertFalse(window.expirePlayback(session, "old", 301_000))
        assertTrue(session.focusReturned)
        assertTrue(window.expirePlayback(session, "live", 301_000))
        assertFalse(session.focusReturned)
        assertEquals(SessionPhase.PAUSING, session.view.phase)
        assertTrue(session.finish("live", session.view.message))
        assertEquals(SessionPhase.PAUSED, session.view.phase)
        assertEquals("live", session.token)
    }

    @Test fun publishingTheInterruptedCardCanUseUpTheRemainingResumeTime() {
        assertFalse(session.focusGained())
        assertFalse(window.expirePlayback(session, "live", 300_999))
        assertTrue(session.finish("live", session.view.message))
        assertTrue(session.focusReturned)
        assertEquals(SessionPhase.INTERRUPTED, session.view.phase)
        // Notification and activity observers run before the queued gain is used.
        assertTrue(window.expirePlayback(session, "live", 301_000))
        assertFalse(session.focusReturned)
        assertFalse(session.focusGained())
        assertEquals(SessionPhase.PAUSED, session.view.phase)
        assertEquals("live", session.token)
    }

    @Test fun timelyCleanupKeepsTheGainAndANewPauseGetsItsOwnWindow() {
        session.focusGained()
        assertFalse(window.expirePlayback(session, "live", 300_999))
        session.finish("live", "interrupted")
        assertTrue(session.focusReturned)
        assertEquals(SessionPhase.INTERRUPTED, session.view.phase)
        window.clear()
        session.begin("new", "host")
        session.pause("new", automatic = true)
        window.retain(400_000)
        assertFalse(window.expirePlayback(session, "new", 699_999))
        assertTrue(window.expirePlayback(session, "new", 700_000))
    }

    @Test fun lateTimerCannotCancelManualPlayOrUndoStop() {
        assertTrue(session.queuePlay("live"))
        assertFalse(window.expirePlayback(session, "live", 400_000))
        assertTrue(session.playAfterPause)
        assertTrue(session.stopping("live"))
        assertFalse(window.expirePlayback(session, "live", 400_000))
        assertEquals(SessionPhase.STOPPING, session.view.phase)
    }

    @Test fun automaticPlaybackRechecksTheDeadlineAfterVerifyingTheOutput() {
        for (queued in listOf(false, true)) for (delay in 0L..2L) {
            val playback = SessionLifecycle()
            playback.begin("first", "host")
            playback.update("first", SessionPhase.PLAYING)
            assertTrue(playback.pause("first", automatic = true))
            val interruption = PauseWindow().apply { retain(1_000) }
            if (queued) assertFalse(playback.focusGained())
            assertTrue(playback.finish("first", "Paused.\nStop receipt"))
            if (!queued) assertTrue(playback.focusGained())
            assertFalse(interruption.expired(300_999))

            val now = 300_999 + delay
            val started = interruption.beginPlaybackFocusResume(playback, "next", now)
            assertEquals(delay == 0L, started)
            if (started) {
                assertEquals(SessionPhase.CONNECTING, playback.view.phase)
                assertEquals("next", playback.token)
                assertNull(interruption.remainingMs(now))
            } else {
                assertTrue(interruption.expirePlayback(playback, "first", now))
                assertEquals(SessionPhase.PAUSED, playback.view.phase)
                assertEquals("first", playback.token)
                assertEquals(PAUSED_MESSAGE + "\nStop receipt", playback.view.message)
                assertFalse(playback.focusGained())
                assertTrue(playback.begin("manual", "host"))
            }
        }
    }

    @Test fun pendingOrCancelledPlaybackCannotUseAnOldFocusGain() {
        assertFalse(session.focusGained())
        assertFalse(window.beginPlaybackFocusResume(session, "other", 2_000))
        assertTrue(session.finish("live", "interrupted"))
        window.clear()
        assertFalse(window.beginPlaybackFocusResume(session, "other", 2_001))
        assertEquals("live", session.token)
    }

    @Test fun duplexResumeNeedsAnUnexpiredPauseAfterRouteChecks() {
        for (automatic in listOf(false, true)) for (delay in 0L..2L) {
            val call = SessionLifecycle()
            call.begin("first", "host")
            call.update("first", SessionPhase.PLAYING)
            assertTrue(call.pause("first", automatic, duplex = true))
            val consent = PauseWindow().apply { retain(1_000) }
            assertTrue(call.finish("first", "paused"))
            if (automatic) assertTrue(call.focusGained())
            assertFalse(consent.expired(300_999))
            val started = consent.beginDuplexResume(call, "second", "host", 300_999 + delay)
            assertEquals(delay == 0L, started)
            if (started) {
                assertEquals("first", call.duplexResumeOrigin)
                assertEquals("second", call.token)
                assertNull(consent.remainingMs(301_000))
            } else {
                // The service must still be able to end the old session and report expiry.
                assertEquals("first", call.token)
                assertTrue(consent.expired(301_000))
                assertTrue(call.stopping("first"))
            }
        }
    }

    @Test fun aClearedPauseCannotAuthorizeAnotherDuplexResume() {
        assertTrue(session.finish("live", "interrupted"))
        window.clear()
        assertFalse(window.beginDuplexResume(session, "other", "host", 2_000))
        assertEquals("live", session.token)
    }

    @Test fun duplexResumeCannotReplaceAClosingWorkerOrUndoStop() {
        assertFalse(window.beginDuplexResume(session, "other", "host", 2_000))
        assertTrue(session.stopping("live"))
        assertFalse(window.beginDuplexResume(session, "other", "host", 2_001))
        assertTrue(session.finish("live", "stopped"))
        assertFalse(window.beginDuplexResume(session, "other", "host", 2_002))
        assertNull(session.token)
    }

    @Test fun remainingMsSupportsReschedulingOnEarlyClockWakeup() {
        assertEquals(1L, window.remainingMs(300_999))
        assertEquals(0L, window.remainingMs(301_000))
        assertEquals(0L, window.remainingMs(305_000))
        assertTrue(window.expirePlayback(session, "live", 301_000))
        assertNull(window.remainingMs(301_000))
    }
}
