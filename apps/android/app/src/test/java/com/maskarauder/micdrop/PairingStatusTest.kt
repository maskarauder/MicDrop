// SPDX-License-Identifier: MPL-2.0
package com.maskarauder.micdrop

import org.junit.Assert.*
import org.junit.Test

class PairingStatusTest {
    private val empty = SavedConnectionView.unpaired()
    private val approval = empty.copy(message = PairingClient.pendingText("0123456789ab"), working = true, pairing = true)
    private val reason = "Pairing ended. Open Phones → Pair a phone."

    @Test fun unpairedKeepsIdentityStateWithoutRepeatingTheScanPrompt() {
        for (present in listOf(false, true)) {
            val state = SavedConnectionView.unpaired(present)
            assertEquals(present, state.present)
            assertFalse(state.available || state.paired || state.working)
            assertTrue(state.message.isEmpty())
            assertEquals(reason, state.failedPairing(7, reason).pairingFailure?.detail)
        }
    }

    @Test fun failedFirstPairingShowsRecoveryEvenAfterRotationWithoutCopyingTheRequestId() {
        val failed = empty.failedPairing(7, reason)
        val detail = failed.idleMessageAfter(approval, "Earlier error")
        assertEquals(reason, detail)
        assertEquals(reason, failed.idleMessageAfter(SavedConnectionView(), null))
        assertEquals(StatusTone.ATTENTION, statusTone(false, false, false, false, false, SessionPhase.ENDED, detail))
        assertFalse(failed.available)
        assertFalse(canConnectFromIdle(true, "", failed.available, false, true))
        assertTrue(shouldEmphasizeScanAction(failed.available, ""))
    }

    @Test fun failedReplacementIdentifiesWhatReconnectWillUseWithoutStartingIt() {
        val saved = SavedConnectionView("Paired computer: 192.0.2.10:8443", true, true, false, paired = true,
            pairingSuccessId = 3)
        val failed = saved.failedPairing(7, reason)
        assertEquals("$reason\nReconnect still uses the previously saved computer.",
            failed.idleMessageAfter(approval, null))
        assertEquals(saved.message, failed.message)
        assertTrue(failed.available && failed.paired)
        assertEquals(0L, failed.pairingSuccessId)
        val intent = PairingConnectIntent().apply { begin(7) }
        assertFalse(intent.take(failed.pairingSuccessId, failed.working, failed.available, true))
        assertFalse(intent.pending)
    }

    @Test fun retryCancellationForgetAndLaterErrorsDoNotReplayTheFailure() {
        val failed = empty.failedPairing(7, reason)
        assertNull(approval.idleMessageAfter(failed, reason))
        assertNull(empty.copy(message = "Cancelled").idleMessageAfter(approval, null))
        assertNull(empty.idleMessageAfter(failed, reason))
        assertNull(SavedConnectionView().idleMessageAfter(failed, reason))
        assertEquals("Newer", failed.idleMessageAfter(failed, "Newer"))
        assertEquals("Newer", empty.idleMessageAfter(failed, "Newer"))
        assertEquals(reason, empty.failedPairing(8, reason).idleMessageAfter(failed, "Newer"))
    }
}
