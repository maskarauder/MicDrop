// SPDX-License-Identifier: MPL-2.0
package com.maskarauder.micdrop

import java.net.URL
import java.security.cert.Certificate
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import javax.net.ssl.HttpsURLConnection
import org.junit.Assert.*
import org.junit.Test

class PairingClientTest {
    private var elapsed = 100L
    private var wall = 10_000L
    private val attempt = PairingAttempt()

    private fun window(expiresAt: Long = 11L) = PairingWindow(expiresAt, attempt, { elapsed }, { wall })
    private fun expired(block: () -> Unit) {
        assertEquals(410, assertThrows(HttpFailure::class.java) { block() }.status)
    }

    @Test fun probeAndWaitUseTheLastFractionOfASecond() {
        wall = 10_970L
        val window = window()
        assertEquals(30, window.remaining(1500))
        elapsed += 29
        assertEquals(1, window.remaining(3000))
        assertEquals("approved", window.poll(null) { assertEquals(1, it); "approved" })
        elapsed++
        expired { window.poll(null) { fail("must not start a new poll") } }
    }

    @Test fun editsToTheWallClockCannotRenewTheInvitationOrTheFiveMinuteCap() {
        val short = window()
        val long = window(1000)
        assertEquals(300_000, long.remaining())
        wall -= 9000
        elapsed += 1000
        expired { short.remaining() }
        elapsed += 299_000
        expired { long.remaining() }
    }

    @Test fun wallClockExpiryDuringAnExchangeAlsoEndsTheWindow() {
        val window = window()
        expired { window.poll(null) { wall = 11_000; "approved" } }
    }

    @Test fun lanAndRemoteFallbackShareOneBudgetIncludingTheLastRead() {
        val window = window(31)
        window.poll(null) { assertEquals(15_000, it) }
        window.poll(Lan()) { assertEquals(5000, it); elapsed += 9000 }
        assertEquals(3000, window.remaining(3000))
        elapsed += 3000
        expired { window.poll(null) { assertEquals(9000, it); elapsed += it; "approved" } }
    }

    @Test fun lateLanApprovalsAndPendingRepliesAreDiscardedEvenIfReadsSucceed() {
        for (state in listOf("pending", "approved")) {
            val window = window()
            expired {
                window.poll(Lan()) { timeout ->
                    assertEquals(1000, timeout)
                    // Connect and two reads each fit their own timeout.
                    repeat(3) { elapsed += 400 }
                    state
                }
            }
        }
    }

    @Test fun blockedLanPollGetsDisconnectedAndCannotReturnLateSuccess() {
        wall = 10_980
        val window = window()
        val lan = Lan()
        expired {
            window.poll(lan) {
                assertTrue(lan.disconnected.await(5, TimeUnit.SECONDS))
                elapsed += 20
                "approved"
            }
        }
    }

    @Test fun cancellationWinsWhenALateReplyArrives() {
        val window = window()
        assertThrows(InterruptedException::class.java) {
            window.poll(null) { attempt.cancel(); elapsed += 1000; "approved" }
        }
    }

    private class Lan : HttpsURLConnection(URL("https://192.0.2.1/pair")) {
        val disconnected = CountDownLatch(1)
        override fun disconnect() = disconnected.countDown()
        override fun usingProxy() = false
        override fun connect() = fail("no network in this test")
        override fun getCipherSuite() = ""
        override fun getLocalCertificates(): Array<Certificate>? = null
        override fun getServerCertificates() = emptyArray<Certificate>()
    }
}
