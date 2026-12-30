// SPDX-License-Identifier: MPL-2.0
package com.maskarauder.micdrop

import org.junit.Assert.*
import org.junit.Test

class ScannedInvitationTest {
    private val link = requireNotNull(javaClass.classLoader?.getResourceAsStream("pairing-qr.txt"))
        .bufferedReader().use { it.readLine() }

    private fun staged(expiry: Long = 2_000_000_000L) =
        ScannedInvitation(link, "192.168.1.50", 9844, expiry)

    @Test fun rejectedScanBlocksSavedComputerUntilClearedOrReplaced() {
        val rejected = ScannedInvitation.Rejected
        assertNull(rejected.host)
        assertNull(rejected.port)
        assertNull(rejected.forConnect(0L))
        assertEquals(0L, rejected.refresh(Long.MAX_VALUE))
        assertNull(rejected.forConnect(0L))
        for (saved in listOf(true, false)) for (microphone in listOf(true, false)) {
            assertFalse(canConnectFromIdle(true, "", saved, microphone, true, scanned = rejected))
            assertTrue(canConnectFromIdle(true, "", saved, microphone, true, scanned = staged()))
            assertEquals(saved, canConnectFromIdle(true, "", saved, microphone, true))
        }
        val expired = staged(1)
        expired.refresh(1000L)
        assertNotSame(rejected, expired)
    }

    @Test fun newPlaybackFailureWinsUntilAnotherScanWithoutChangingTheConnectTarget() {
        val session = SessionLifecycle()
        session.restorePause("paused")
        val scan = staged()
        val failureAtScan = session.view.failureId
        assertFalse(session.view.failedAfterScan(failureAtScan, false, false))
        assertTrue(session.begin("play", ""))
        session.setDestination("play", "saved", savedPlayback = true)
        assertTrue(session.finish("play", "Output unavailable. Choose an available output and Connect again.", failed = true))
        val failed = session.view
        assertTrue(failed.failedAfterScan(failureAtScan, false, false))
        assertEquals("Output unavailable. Choose an available output.", endedStatus(failed, reconnectOffered = false))
        assertEquals(link, scan.forConnect(0))
        scan.refresh(Long.MAX_VALUE)
        assertTrue(failed.failedAfterScan(failureAtScan, false, false))
        assertFalse(canConnectFromIdle(true, "", true, false, true, scanned = scan))
        assertFalse(failed.failedAfterScan(failed.failureId, false, false))
        assertFalse(failed.failedAfterScan(failureAtScan, showingMicrophone = true, retired = false))
        assertFalse(failed.failedAfterScan(failureAtScan, showingMicrophone = false, retired = true))
        assertFalse(failed.copy(failureId = null).failedAfterScan(failureAtScan, false, false))
    }

    @Test fun validatedScanDoesNotNeedTheEditableFieldOrAnExistingPairing() {
        val scan = staged()
        for (saved in listOf(false, true)) {
            assertTrue(canConnectFromIdle(true, "", saved, true, false, scanned = scan))
            assertFalse(canConnectFromIdle(false, "", saved, true, true, scanned = scan))
        }
        assertFalse(canConnectFromIdle(true, "", false, true, true))
        assertFalse(canConnectFromIdle(true, "", true, true, false))
    }

    @Test fun stagedCodeStopsOfferingConnectAtItsDeadlineEvenWithASavedComputer() {
        val invitation = PairingInvitation.fromFields("192.168.1.50", 9844, "a".repeat(64), "b".repeat(43), 2_000_000_000L)
        val deadline = invitation.expiresAt * 1000
        val scan = staged(invitation.expiresAt)
        assertFalse(scan.toString().contains(link))
        assertEquals(1L, scan.refresh(deadline - 1))
        assertTrue(scan.forConnect(deadline - 1) == link)
        assertTrue(invitation.expired(now = invitation.expiresAt))
        assertEquals(0L, scan.refresh(deadline))
        assertTrue(scan.expired)
        assertNull(scan.forConnect(deadline - 1)) // A clock correction cannot restore a discarded secret.
        for (saved in listOf(false, true)) {
            assertFalse(canConnectFromIdle(true, "", saved, false, true, scanned = scan))
        }
        assertTrue(canConnectFromIdle(true, "", true, false, true))
    }

    @Test fun delayedTimerCannotLetATapUseAnExpiredCodeOrExpireItsReplacement() {
        val scan = staged(expiry = 10)
        assertNull(scan.forConnect(10_000))
        val replacement = staged(expiry = 253_402_300_799L)
        assertEquals(0L, scan.refresh(11_000))
        assertEquals(60_000L, replacement.refresh(11_000))
        assertTrue(replacement.forConnect(11_000) == link)
    }

    @Test fun expiryCanCorrectTheConnectPromptOnlyOncePerScan() {
        for (tap in listOf(false, true)) {
            val scan = staged(expiry = 10)
            assertFalse(scan.takeExpiryNotice(foreground = true, otherNotice = false))
            if (tap) assertNull(scan.forConnect(10_000)) else assertEquals(0L, scan.refresh(10_000))
            assertNull(scan.host)
            assertNull(scan.port)
            assertFalse(scan.takeExpiryNotice(foreground = false, otherNotice = false))
            assertTrue(scan.takeExpiryNotice(foreground = true, otherNotice = false))
            assertEquals(0L, scan.refresh(1))
            assertNull(scan.forConnect(11_000))
            assertFalse(scan.takeExpiryNotice(foreground = true, otherNotice = false))
        }
    }

    @Test fun rejectedOrReplacementCodesAndNewerNoticesDoNotReplayAnExpiry() {
        val expired = staged(expiry = 1)
        assertEquals(0L, expired.refresh(2_000))
        assertFalse(expired.takeExpiryNotice(foreground = true, otherNotice = true))
        assertFalse(expired.takeExpiryNotice(foreground = true, otherNotice = false))
        assertFalse(ScannedInvitation.Rejected.takeExpiryNotice(foreground = true, otherNotice = false))
        val fresh = staged()
        assertFalse(fresh.takeExpiryNotice(foreground = true, otherNotice = false))
        assertEquals(link, fresh.forConnect(2_000))
    }
}
