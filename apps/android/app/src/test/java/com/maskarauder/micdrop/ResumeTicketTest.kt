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
        assertTrue(ResumeTicket("random-action-id", ticket.digest, true, adaptiveJitterHold = true).adaptiveJitterHold)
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
