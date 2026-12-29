package com.maskarauder.micdrop

import org.junit.Assert.*
import org.junit.Test

class PairingConnectIntentTest {
    private val first = "012345abcdef"
    private val second = "fedcba987654"

    @Test fun requestRequiresAnExactPendingMessageAndSpellsEveryCharacter() {
        val pending = PairingClient.pendingText(first)
        assertEquals(first, approvalId(pending))
        assertEquals(PairingClient.pendingText("0 1 2 3 4 5 a b c d e f"), spokenApproval(first))
        assertEquals(PairingClient.pendingText("0 0 1 1 2 2 3 3 4 4 5 5"), spokenApproval("001122334455"))
        for (id in listOf("", first.drop(1), first + "0", first.uppercase(), "g12345abcdef", "٠12345abcdef"))
            assertNull(approvalId(PairingClient.pendingText(id)))
        for (message in listOf("Request ID: $first", "Error: $pending", "$pending\n", "Pairing will retry.", ""))
            assertNull(approvalId(message))
    }

    @Test fun repeatedPollsAndRetryDoNotTakeAttentionFromTheUser() {
        val intent = PairingConnectIntent()
        intent.begin(1)
        val firstAction = requireNotNull(intent.approval(first, true))
        assertNull(intent.approval(first, true))
        assertTrue(intent.takeApproval(firstAction))
        assertFalse(intent.takeApproval(firstAction))
        assertNull(intent.approval(null, true))
        assertNull(intent.approval(first, true))
        assertTrue(intent.takeApproval(requireNotNull(intent.approval(second, true))))
        assertNull(intent.approval(first, true))
        assertTrue(intent.pending)
    }

    @Test fun queuedApprovalBelongsToOneRequestAndVisibleAction() {
        val intent = PairingConnectIntent()
        assertNull(intent.approval(first, true)) // Existing snapshot after rotation.
        intent.begin(2)
        val old = requireNotNull(intent.approval(first, true))
        val fresh = requireNotNull(intent.approval(second, true))
        assertFalse(intent.takeApproval(old))
        intent.approval(null, true) // A retry message replaced the ID before layout.
        assertFalse(intent.takeApproval(fresh))
        assertNull(intent.approval(second, true))
        intent.begin(3)
        val queued = requireNotNull(intent.approval(first, true))
        intent.cancel()
        assertNull(intent.approval(second, true))
        intent.begin(4)
        val current = requireNotNull(intent.approval(first, true))
        assertFalse(intent.takeApproval(queued))
        assertTrue(intent.takeApproval(current))
    }

    @Test fun transientPauseDefersOnlyNewRequestsAndStopPreventsReplay() {
        val intent = PairingConnectIntent()
        intent.begin(5)
        val beforePause = requireNotNull(intent.approval(first, true))
        assertNull(intent.approval(null, false))
        assertFalse(intent.takeApproval(beforePause))
        assertNull(intent.approval(first, true))
        assertNull(intent.approval(second, false))
        assertTrue(intent.takeApproval(requireNotNull(intent.approval(second, true))))
        assertNull(intent.approval(second, true))
        intent.begin(6)
        assertNull(intent.approval(second, false))
        intent.cancel() // Activity stopped, including rotation.
        assertNull(intent.approval(second, true))
        intent.begin(7)
        val beforeSave = requireNotNull(intent.approval(first, true))
        assertTrue(intent.take(7, false, true, true))
        assertFalse(intent.takeApproval(beforeSave))
    }

    @Test fun onlyItsOwnSavedApprovalContinuesExactlyOnce() {
        val intent = PairingConnectIntent()
        assertFalse(intent.take(12, false, true, true)) // Loading/scanning has no intent.
        intent.begin(12)
        assertFalse(intent.take(12, true, true, true)) // Save not yet confirmed.
        assertTrue(intent.take(12, false, true, true))
        assertFalse(intent.take(12, false, true, true)) // Replayed observer/service callback.
    }
    @Test fun backgroundStopCancelForgetOrNewActionPreventLateApproval() {
        for (action in listOf("background", "stop", "cancel", "forget")) {
            val intent = PairingConnectIntent()
            intent.begin(12); intent.cancel()
            assertFalse(action, intent.take(12, false, true, true))
        }
        val intent = PairingConnectIntent()
        intent.begin(12); intent.begin(13)
        assertFalse(intent.take(12, true, true, true))
        assertTrue(intent.take(13, false, true, true))
    }
    @Test fun rejectedExpiredCancelledAndUnsavedPairingNeverContinue() {
        for ((success, available) in listOf(0L to true, 11L to true, 12L to false)) {
            val intent = PairingConnectIntent()
            intent.begin(12)
            assertFalse(intent.take(success, false, available, true))
            assertFalse(intent.pending)
        }
        val intent = PairingConnectIntent()
        intent.begin(null)
        assertFalse(intent.take(12, false, true, true))
    }
    @Test fun approvalWaitsForVisibleBoundServicesAndDoesNotRememberAudioChoices() {
        val intent = PairingConnectIntent()
        intent.begin(12)
        assertFalse(intent.take(12, false, true, false))
        assertTrue(intent.pending)
        // The caller reads current AudioPreferences and uses the ordinary
        // Connect/permission path after taking this one-shot operation.
        assertTrue(intent.take(12, false, true, true))
    }
}
