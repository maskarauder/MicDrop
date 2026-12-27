package com.maskarauder.micdrop

import org.junit.Assert.*
import org.junit.Test

class ResumeTicketTest {
    @Test fun aControlCannotResumeAReplacedConnection() {
        val link = "micdrop://v2/original-opaque-credential"
        val ticket = ResumeTicket("random-action-id", ResumeTicket.fingerprint(link), true)
        assertTrue(ticket.matches("  $link\n"))
        assertFalse(ticket.matches("micdrop://v2/different-credential"))
        assertEquals(64, ticket.digest.length)
        assertFalse(ticket.digest.contains("credential"))
        assertFalse(ticket.adaptiveJitterHold)
        assertFalse(ticket.protectDefaultSpeaker)
        assertTrue(ResumeTicket("random-action-id", ticket.digest, true, adaptiveJitterHold = true).adaptiveJitterHold)
    }

    @Test fun restoringAPausedCardKeepsTheSpeakerHoldWithoutStartingPlayback() {
        val ticket = ResumeTicket("paused", ResumeTicket.fingerprint("saved"), true, protectDefaultSpeaker = true)
        val session = SessionLifecycle()
        val held = ticket.restorePause(session, OutputSelection())
        assertEquals(SessionPhase.PAUSED, session.view.phase)
        assertFalse(session.view.active)
        assertFalse(session.resumeOnFocus)
        assertTrue(ticket.keepsSpeakerProtection(session, "saved", true, OutputSelection()))
        val policy = DefaultOutputPolicy(OutputSelection(), held)
        policy.observe(listOf(OutputKind.PHONE))
        assertTrue(policy.held)
        policy.observe(listOf(OutputKind.WIRED))
        assertFalse(policy.held)
        assertFalse(ticket.copy(protectDefaultSpeaker = false).restorePause(SessionLifecycle(), OutputSelection()))
        assertFalse(ticket.restorePause(SessionLifecycle(), OutputSelection.restored(OutputKind.PHONE)))
        assertTrue(session.begin("live", "Computer"))
        assertFalse(ticket.restorePause(session, OutputSelection()))
        assertEquals("live", session.token)
    }

    @Test fun restoredCardProtectsHeadphonesBeforeTeardownFinishesAndWhileFocusIsLost() {
        val ticket = ResumeTicket("playing", ResumeTicket.fingerprint("saved"), false, adaptiveJitterHold = true)
        for (automatic in listOf(false, true)) {
            val session = SessionLifecycle()
            assertTrue(session.begin(ticket.id, "Computer"))
            assertTrue(session.update(ticket.id, SessionPhase.PLAYING))
            assertTrue(session.pause(ticket.id, automatic))
            assertEquals(SessionPhase.PAUSING, session.view.phase)
            for (finished in listOf(false, true)) {
                if (finished) {
                    assertTrue(session.finish(ticket.id, "Waiting"))
                    assertEquals(if (automatic) SessionPhase.INTERRUPTED else SessionPhase.PAUSED, session.view.phase)
                }
                val updated = checkNotNull(ticket.protectionUpdate(session, true))
                assertEquals(ticket.copy(protectDefaultSpeaker = true), updated)
                assertNull(updated.protectionUpdate(session, true))
                assertEquals(ticket, updated.protectionUpdate(session, false))
                val restored = SessionLifecycle()
                val policy = DefaultOutputPolicy(OutputSelection(), updated.restorePause(restored, OutputSelection()))
                assertEquals(SessionPhase.PAUSED, restored.view.phase)
                assertFalse(restored.resumeOnFocus)
                policy.observe(listOf(OutputKind.PHONE))
                assertTrue(policy.held)
                policy.observe(listOf(OutputKind.USB))
                assertFalse(policy.held)
            }
        }
    }

    @Test fun lateProtectionChangesCannotRewriteAnUnrelatedOrStoppedCard() {
        val ticket = ResumeTicket("current", ResumeTicket.fingerprint("saved"), true)
        val session = SessionLifecycle()
        assertTrue(session.begin(ticket.id, "Computer"))
        assertTrue(session.update(ticket.id, SessionPhase.PLAYING))
        assertNull(ticket.protectionUpdate(session, true))
        assertTrue(session.pause(ticket.id, true))
        assertNull(ticket.copy(id = "replacement").protectionUpdate(session, true))
        assertTrue(session.stopping(ticket.id))
        assertNull(ticket.protectionUpdate(session, true))
        assertTrue(session.finish(ticket.id, "Stopped"))
        assertNull(ticket.protectionUpdate(session, true))
    }

    @Test fun speakerProtectionOnlyFollowsThePausedDefaultOutputBackToItsSavedLink() {
        val link = "micdrop://v2/saved-link"
        val ticket = ResumeTicket("paused", ResumeTicket.fingerprint(link), true)
        val session = SessionLifecycle().apply { restorePause(ticket.id) }
        fun keep(text: String = link, reconnect: Boolean = true, output: OutputSelection = OutputSelection()) =
            ticket.keepsSpeakerProtection(session, text, reconnect, output)
        assertTrue(keep("  $link\n"))
        assertFalse(keep("micdrop://v2/different-link"))
        assertFalse(keep(reconnect = false))
        assertFalse(keep(output = OutputSelection.restored(OutputKind.PHONE)))
        assertFalse(keep(output = OutputSelection.fallbackSpeaker()))
        assertFalse(keep(output = OutputSelection(OutputKind.WIRED)))
        session.restorePause("another")
        assertFalse(keep())
        session.restorePause(ticket.id)
        session.stopping(ticket.id)
        assertFalse(keep())
    }

    @Test fun onlyAnExplicitBusyRejectionCanBeRetriedForFiveSeconds() {
        val retry = BusyOfferRetry(true, 1000)
        assertTrue(retry.allow(423, 1000)); assertTrue(retry.allow(423, 5999))
        assertFalse(retry.allow(423, 6000)); assertFalse(retry.allow(423, 999))
        for (status in listOf(200, 400, 401, 403, 410, 429, 500, 503)) assertFalse(retry.allow(status, 2000))
        assertFalse(BusyOfferRetry(false, 1000).allow(423, 2000))
    }
}
