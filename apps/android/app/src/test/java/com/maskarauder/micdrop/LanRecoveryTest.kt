package com.maskarauder.micdrop

import org.junit.Assert.*
import org.junit.Test

class LanRecoveryTest {
    @Test fun interruptedStartupNeverRenegotiatesOrStartsANewSession() {
        val recovery = LanRecovery(true)
        recovery.observe(false, 0)
        assertFalse(recovery.restartDue(2000))
        assertTrue(recovery.expired(30000))
    }
    @Test fun failedSignalingReusesOneGenerationAndCannotExtendTheDeadline() {
        val recovery = LanRecovery(true)
        recovery.observe(true, 0); recovery.observe(false, 100)
        assertFalse(recovery.restartDue(1099))
        recovery.begin(1100)
        val prepared = "synthetic answer"
        recovery.answer = prepared
        recovery.observe(false, 20000)
        assertEquals(1, recovery.generation)
        assertEquals(prepared, recovery.answer)
        assertFalse(recovery.restartDue(21000))
        assertEquals(9100, recovery.remaining(21000))
        assertTrue(recovery.expired(30100))
        assertFalse(recovery.observe(true, 30100))
        assertTrue(recovery.active)
    }
    @Test fun atMostTwoRestartAttemptsBelongToTheSameRecoveryWindow() {
        val recovery = LanRecovery(true)
        recovery.observe(true, 0); recovery.observe(false, 100)
        recovery.begin(1100); recovery.accepted(1200)
        assertFalse(recovery.restartDue(9099))
        recovery.begin(9100); recovery.accepted(9200)
        assertFalse(recovery.restartDue(20000))
        assertEquals(2, recovery.generation)
        assertTrue(recovery.expired(30100))
    }
    @Test fun confirmedRecoveryAllowsANewEpisodeWithoutReusingGenerations() {
        val recovery = LanRecovery(true)
        recovery.observe(true, 0); recovery.observe(false, 100)
        recovery.begin(1100); recovery.accepted(1200)
        assertTrue(recovery.observe(true, 2000))
        assertFalse(recovery.active)
        recovery.observe(false, 5000); recovery.begin(6500)
        assertEquals(2, recovery.generation)
        assertEquals(28500, recovery.remaining(6500))
    }
    @Test fun olderHostsKeepTheirTenSecondRecoveryWindow() {
        val recovery = LanRecovery(false)
        recovery.observe(true, 0); recovery.observe(false, 100)
        assertFalse(recovery.restartDue(2000))
        assertFalse(recovery.expired(10099))
        assertTrue(recovery.expired(10100))
    }
    @Test fun onlyLiteralPrivateIPv4HostsUseLanSignaling() {
        for (host in listOf("10.4.5.6", "172.16.0.1", "172.31.255.254", "192.168.4.2", "169.254.2.3"))
            assertNotNull(host, LanAddress.bytes(host))
        for (host in listOf("172.15.0.1", "172.32.0.1", "192.169.0.1", "8.8.8.8", "host.example", "::1", "10.2.3", "10.2.3.256"))
            assertNull(host, LanAddress.bytes(host))
    }
    @Test fun networkChangedAfterExhaustedRestartsDoesNotPreventSettling() {
        for (maxRestarts in listOf(1, 2)) {
            val recovery = LanRecovery(true, maxRestarts = maxRestarts)
            recovery.observe(true, 0)
            recovery.observe(false, 100)
            var t = 1100L
            repeat(maxRestarts) {
                recovery.begin(t)
                recovery.accepted(t + 100)
                t += 8000L
            }
            recovery.networkChanged(t)
            assertFalse(recovery.restartRequested)
            assertTrue(recovery.observe(true, t + 500))
            assertFalse(recovery.active)
        }
    }
    @Test fun networkChangedWhenCooldownExceedsDeadlineDoesNotPreventSettling() {
        val r1 = LanRecovery(true, limitMs = 30000L, restartIntervalMs = 8000L, maxRestarts = 2)
        r1.observe(true, 0)
        r1.observe(false, 1000) // deadline = 31000
        r1.begin(23500) // next attempt earliest = 31500 > 31000
        r1.accepted(23600)
        r1.networkChanged(24000)
        assertFalse(r1.restartRequested)
        assertTrue(r1.observe(true, 24500))
        assertFalse(r1.active)

        val r2 = LanRecovery(true, limitMs = 30000L, restartIntervalMs = 8000L, maxRestarts = 2)
        r2.observe(true, 0)
        r2.observe(false, 1000) // deadline = 31000
        r2.begin(18000)
        r2.networkChanged(20000)
        assertTrue(r2.restartRequested)
        r2.accepted(26500) // 26500 + 5000 = 31500 > 31000
        assertFalse(r2.restartRequested)
        assertTrue(r2.observe(true, 27000))
        assertFalse(r2.active)
    }
}
