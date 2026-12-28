package com.maskarauder.micdrop

import java.net.InetAddress
import java.net.Socket
import javax.net.ssl.HandshakeCompletedListener
import javax.net.ssl.SSLSession
import javax.net.ssl.SSLSocket
import javax.net.ssl.SSLSocketFactory
import org.junit.Assert.*
import org.junit.Test

class RemoteIceTest {
    private val now = 1_000L

    @Test fun clockCorrectionCannotExtendTheOriginalIceLifetime() {
        val entry = CachedIceLifetime(1_180, now, startedMs = 1_000, receivedMs = 7_000)
        assertTrue(entry.usable(1_119, 126_999))
        assertFalse(entry.usable(1_120, 126_999))
        assertFalse(entry.usable(1_060, 127_000))
        assertFalse(entry.usable(519, 30_000))
    }

    @Test fun slowClockStillReservesOneMinuteOfTheServerLifetime() {
        val entry = CachedIceLifetime(1_660, now, startedMs = 1_000, receivedMs = 7_000)
        assertTrue(entry.usable(1_533, 540_999))
        assertFalse(entry.usable(1_534, 541_000))
    }

    @Test fun acceptsAnExpiryFrom61To660SecondsAhead() {
        for (expiry in listOf(1_061L, 1_600L, 1_660L)) for (turnMissing in listOf(false, true))
            assertNull(iceExpiryFault(expiry, now, turnMissing))
    }

    @Test fun putsAnExpiryOutsideTheWindowDownToTheClock() {
        // One second outside either bound, and anything further.
        for (expiry in listOf(1L, 1_060L, 1_661L, Long.MAX_VALUE))
            assertTrue(iceExpiryFault(expiry, now, turnMissing = false) is IceClockFailure)
    }

    @Test fun keepsThePlainFailureWhenTheClockIsNotTheOnlyProblem() {
        // Zero or less is no time at all. Forced relay without TURN is unusable whatever the clocks say.
        for (fault in listOf(iceExpiryFault(0L, now, false), iceExpiryFault(-1L, now, false),
            iceExpiryFault(Long.MIN_VALUE, now, false), iceExpiryFault(1_060L, now, true), iceExpiryFault(1_661L, now, true))) {
            assertNotNull(fault); assertFalse(fault is IceClockFailure)
        }
    }

    @Test fun tls13SocketFactoryRestrictsEnabledProtocolsToTls13() {
        var capturedProtocols: Array<String>? = null
        val stubSocket = object : SSLSocket() {
            override fun getSupportedCipherSuites() = emptyArray<String>()
            override fun getEnabledCipherSuites() = emptyArray<String>()
            override fun setEnabledCipherSuites(suites: Array<String>?) {}
            override fun getSupportedProtocols() = arrayOf("TLSv1.2", "TLSv1.3")
            override fun getEnabledProtocols() = capturedProtocols ?: arrayOf("TLSv1.2", "TLSv1.3")
            override fun setEnabledProtocols(protocols: Array<String>?) {
                capturedProtocols = protocols?.copyOf()
            }
            override fun getSession(): SSLSession = throw UnsupportedOperationException()
            override fun addHandshakeCompletedListener(listener: HandshakeCompletedListener?) {}
            override fun removeHandshakeCompletedListener(listener: HandshakeCompletedListener?) {}
            override fun startHandshake() {}
            override fun setUseClientMode(mode: Boolean) {}
            override fun getUseClientMode() = true
            override fun setNeedClientAuth(need: Boolean) {}
            override fun getNeedClientAuth() = false
            override fun setWantClientAuth(want: Boolean) {}
            override fun getWantClientAuth() = false
            override fun setEnableSessionCreation(flag: Boolean) {}
            override fun getEnableSessionCreation() = true
        }
        val delegate = object : SSLSocketFactory() {
            override fun getDefaultCipherSuites() = emptyArray<String>()
            override fun getSupportedCipherSuites() = emptyArray<String>()
            override fun createSocket(): Socket = stubSocket
            override fun createSocket(s: Socket?, host: String?, port: Int, autoClose: Boolean): Socket = stubSocket
            override fun createSocket(host: String?, port: Int): Socket = stubSocket
            override fun createSocket(host: String?, port: Int, localHost: InetAddress?, localPort: Int): Socket = stubSocket
            override fun createSocket(host: InetAddress?, port: Int): Socket = stubSocket
            override fun createSocket(address: InetAddress?, port: Int, localAddress: InetAddress?, localPort: Int): Socket = stubSocket
        }
        val factory = Tls13SocketFactory(delegate)
        val socket = factory.createSocket() as SSLSocket
        assertArrayEquals(arrayOf("TLSv1.3"), socket.enabledProtocols)
    }
}
