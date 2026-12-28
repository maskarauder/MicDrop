package com.maskarauder.micdrop

import java.io.IOException
import java.net.SocketTimeoutException
import org.junit.Assert.*
import org.junit.Test

class RecoveryExchangeTest {
    @Test fun expiryDuringRemovalSkipsReplacementAndPreservesTimeoutOnARejectedAdd() {
        val sdp = "v=0\r\nm=audio 9 UDP/TLS/RTP/SAVPF 111\r\na=mid:0\r\na=ice-ufrag:host\r\n" +
            "a=candidate:old 1 udp 123 192.0.2.1 5000 typ host\r\n"
        val candidate = TrickleCandidate("0", 0, "host", "candidate:new 1 udp 123 192.0.2.2 5001 typ host")
        val snapshot = IceSnapshot(0, 1, 0, listOf(candidate))
        for (offset in listOf(-1L, 0L, 1L)) {
            val recovery = LanRecovery(true)
            recovery.observe(false, 100)
            val deadline = requireNotNull(recovery.deadlineMs)
            var now = deadline - 2
            val calls = mutableListOf<String>()
            val ice = ContinuousIce(sdp, false, 0)
            fun apply() = ice.accept(snapshot,
                add = { recovery.applyIceChange({ now }, {}) { calls += "add"; true } },
                remove = { recovery.applyIceChange({ now }, {}) { calls += "remove"; now = deadline + offset; true } })
            if (offset < 0) {
                apply()
                apply()
                assertEquals(listOf("remove", "add"), calls)
            } else {
                assertThrows(LanRecovery.DeadlineReached::class.java) { apply() }
                assertEquals(listOf("remove"), calls)
            }
            now = deadline - 1
            assertThrows(LanRecovery.DeadlineReached::class.java) {
                recovery.applyIceChange({ now }, {}) { now = deadline; false }
            }
        }
    }

    @Test fun stopDuringCandidateApplicationWinsOverTimeout() {
        val recovery = LanRecovery(true)
        recovery.observe(false, 100)
        var now = 100L
        var stopped = false
        val wait = SessionWorkerWait(Thread.currentThread()) { stopped }
        assertThrows(InterruptedException::class.java) {
            recovery.applyIceChange({ now }, wait::checkpoint) {
                now += recovery.limitMs
                stopped = true
                false
            }
        }
    }

    @Test fun queuedCommandKeepsTheOriginalCutoffWhileRecoveryIsActive() {
        val recovery = LanRecovery(true)
        assertNull(recovery.deadlineMs)
        recovery.observe(true, 0)
        recovery.observe(false, 100)
        val queued = recovery.deadlineMs
        recovery.networkChanged(5000)
        recovery.observe(false, 26000)
        assertEquals(30100L, queued)
        assertEquals(queued, recovery.deadlineMs)
        assertTrue(recovery.expired(requireNotNull(queued)))
    }

    @Test fun lateStatusCannotDeliverSettingsOrConfirmRecovery() {
        for (supported in listOf(false, true)) for (offset in listOf(-1L, 0L, 1L)) {
            val recovery = LanRecovery(supported)
            recovery.observe(true, 0)
            recovery.observe(false, 100)
            val deadline = 100 + recovery.limitMs
            var now = deadline - 2
            var delivered = false
            fun round() {
                val command = recovery.exchangeStatus({ now }, {}, { recovery.accepted(now) }) {
                    now = deadline + offset
                    "settings"
                }
                delivered = command == "settings"
            }
            if (offset < 0) {
                round()
                assertTrue(delivered)
                assertTrue(recovery.observe(true, now))
            } else {
                assertThrows(SocketTimeoutException::class.java) { round() }
                assertFalse(delivered)
                assertTrue(recovery.expired(now))
            }
        }
    }

    @Test fun tickingClockAtRestartBoundaryReportsTimeoutInsteadOfAnInvalidGeneration() {
        val recovery = LanRecovery(true)
        recovery.observe(true, 0)
        recovery.networkChanged(100)
        var now = 100L
        assertThrows(SocketTimeoutException::class.java) {
            recovery.exchangeStatus({ now++ }, { now = 30099 }, {
                // A real restore checks the remaining budget before doing any work.
                if (!recovery.expired(now)) recovery.accepted(now)
            }) { fail("late poll") }
        }
        assertTrue(recovery.expired(now))
    }

    @Test fun delayedCellularSignalingRestartsBeforePollingAndConfirmsBeforeDeadline() {
        val recovery = LanRecovery(true)
        recovery.observe(true, 0)
        recovery.networkChanged(1000)
        // Model the device trace: signaling usable only ~20 seconds after loss,
        // followed by a 5-second host gather and 2-second answer exchange.
        var now = 21000L
        val order = mutableListOf<String>()
        var trickleActive = true
        val connected = recovery.exchangeStatus({ now }, {
            order += "retire-trickle"; trickleActive = false
        }, {
            order += "restart"; assertTrue(recovery.pending)
            now += 7000; recovery.answer = "same peer answer"; recovery.accepted(now)
        }) {
            order += "status"; assertFalse(trickleActive); assertFalse(recovery.pending)
            now += 1800; true
        }
        assertEquals(listOf("retire-trickle", "restart", "status"), order)
        assertEquals(29800L, now)
        assertTrue(recovery.observe(connected, now))
        assertFalse(recovery.active)
        assertEquals(1L, recovery.generation)
    }

    @Test fun lostAnswerAcknowledgmentRetriesTheSameGenerationBeforeAnyStatus() {
        val recovery = LanRecovery(true)
        recovery.observe(true, 0); recovery.networkChanged(1000)
        var now = 2000L
        var begun = 0; var restores = 0; var polls = 0
        fun exchange(fail: Boolean) = recovery.exchangeStatus({ now }, { begun++ }, {
            restores++
            if (recovery.answer == null) recovery.answer = "prepared once"
            assertEquals("prepared once", recovery.answer)
            now += 8000
            if (fail) throw IOException("lost reply")
            recovery.accepted(now)
        }) { polls++; "connected" }
        assertThrows(IOException::class.java) { exchange(true) }
        assertEquals(0, polls); assertEquals(1L, recovery.generation)
        assertEquals("connected", exchange(false))
        assertEquals(1, begun); assertEquals(2, restores); assertEquals(1, polls)
        assertEquals(13000L, recovery.remaining(now))
    }

    @Test fun expiryDuringRestoreCannotAuthorizeAnotherPollOrExtendRecovery() {
        val recovery = LanRecovery(true)
        recovery.observe(true, 0); recovery.networkChanged(1000)
        var now = 29000L; var polls = 0
        assertThrows(SocketTimeoutException::class.java) {
            recovery.exchangeStatus({ now }, {}, { now = 31000; recovery.accepted(now) }) { polls++ }
        }
        assertEquals(0, polls); assertTrue(recovery.expired(now))
        assertFalse(recovery.observe(true, now))
        assertThrows(SocketTimeoutException::class.java) {
            recovery.exchangeStatus({ now }, { fail("new generation after deadline") }, {}) { polls++ }
        }
    }

    @Test fun stopAndFatalRecoveryErrorsPropagateWithoutPollingOrReplacingSession() {
        for (error in listOf(InterruptedException(), SecurityException("revoked"))) {
            val recovery = LanRecovery(true)
            recovery.observe(true, 0); recovery.networkChanged(1000)
            val caught = assertThrows(error.javaClass) {
                recovery.exchangeStatus({ 2000 }, {}, { throw error }) { fail("polled after stop/revocation") }
            }
            assertSame(error, caught); assertEquals(1L, recovery.generation)
        }
    }

    @Test fun slowAudioSuspensionCannotStartARestartPastTheDeadline() {
        val recovery = LanRecovery(true)
        recovery.observe(true, 0); recovery.networkChanged(1000)
        var now = 30000L
        assertThrows(SocketTimeoutException::class.java) {
            recovery.exchangeStatus({ now }, { now = 31000 }, { fail("late restart") }) { fail("late status") }
        }
        assertEquals(0L, recovery.generation)
    }

    @Test fun healthyStartupAndLegacyPeersKeepOrdinaryPolling() {
        for (supported in listOf(false, true)) for (established in listOf(false, true)) {
            val recovery = LanRecovery(supported)
            if (established) recovery.observe(true, 0)
            assertEquals("status", recovery.exchangeStatus({ 1000 }, { fail("unexpected restart") },
                { fail("unexpected restore") }) { "status" })
            assertEquals(0L, recovery.generation)
        }
    }
}
