package com.maskarauder.micdrop

import java.io.IOException
import java.lang.reflect.Proxy
import java.net.SocketException
import java.nio.ByteBuffer
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import javax.net.ssl.SSLProtocolException
import org.java_websocket.WebSocketImpl
import org.java_websocket.WebSocketListener
import org.java_websocket.exceptions.LimitExceededException
import org.java_websocket.framing.BinaryFrame
import org.java_websocket.framing.ContinuousFrame
import org.junit.Assert.assertArrayEquals
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertThrows
import org.junit.Assert.assertTrue
import org.junit.Test

class RemoteTunnelDraftTest {
    private fun newSocket(draft: RemoteTunnel.BoundedDraft): WebSocketImpl {
        val listener = Proxy.newProxyInstance(
            WebSocketListener::class.java.classLoader,
            arrayOf(WebSocketListener::class.java),
        ) { _, _, _ -> null } as WebSocketListener
        return WebSocketImpl(listener, draft)
    }

    private fun binary(size: Int, fin: Boolean) = BinaryFrame().apply {
        setPayload(ByteBuffer.allocate(size))
        isFin = fin
    }

    private fun continuation(size: Int, fin: Boolean) = ContinuousFrame().apply {
        setPayload(ByteBuffer.allocate(size))
        isFin = fin
    }

    @Test fun rejectsFragmentedFramesExceedingCumulativeByteLimit() {
        var aborted = 0
        val draft = RemoteTunnel.BoundedDraft { aborted += 1 }
        val socket = newSocket(draft)
        draft.processFrame(socket, binary(40_000, fin = false))
        assertThrows(LimitExceededException::class.java) {
            draft.processFrame(socket, continuation(30_000, fin = false))
        }
        assertEquals(1, aborted)
        // Limit breach stays sticky until reset() so later frames cannot slip through.
        assertThrows(LimitExceededException::class.java) {
            draft.processFrame(socket, continuation(1, fin = true))
        }
        assertEquals(2, aborted)
        draft.reset()
        // Completing the open continuous frame confirms exceeded cleared on reset(),
        // and copyInstance() starts clean for a fresh connection.
        draft.processFrame(socket, continuation(16, fin = true))
        val fresh = draft.copyInstance() as RemoteTunnel.BoundedDraft
        fresh.processFrame(newSocket(fresh), binary(16, fin = true))
    }

    @Test fun rejectsExcessiveContinuationFragments() {
        val draft = RemoteTunnel.BoundedDraft()
        val socket = newSocket(draft)
        draft.processFrame(socket, binary(1, fin = false))
        repeat(63) {
            draft.processFrame(socket, continuation(0, fin = false))
        }
        assertThrows(LimitExceededException::class.java) {
            draft.processFrame(socket, continuation(0, fin = false))
        }
    }

    @Test fun acceptsBoundedFragmentedMessagesAndResetsAfterFin() {
        val draft = RemoteTunnel.BoundedDraft()
        val socket = newSocket(draft)
        repeat(3) {
            draft.processFrame(socket, binary(32_768, fin = false))
            draft.processFrame(socket, continuation(32_768, fin = true))
        }
    }

    @Test fun enqueueIncomingAppliesBackpressureAcrossMoreThanEightFrames() {
        val tunnel = RemoteTunnel(RemoteConnection("https://relay.example.test", "A".repeat(43), false), checkpoint = {})
        val frameCount = 20
        val allEnqueued = AtomicBoolean(true)
        val producerDone = CountDownLatch(1)
        val producer = Thread {
            try {
                for (i in 0 until frameCount) {
                    val payload = ByteArray(1024) { i.toByte() }
                    if (!tunnel.enqueueIncoming(ByteBuffer.wrap(payload))) {
                        allEnqueued.set(false)
                        break
                    }
                }
            } finally {
                producerDone.countDown()
            }
        }
        producer.start()

        val received = ByteArray(1024)
        for (i in 0 until frameCount) {
            var offset = 0
            while (offset < received.size) {
                val n = tunnel.read(received, offset, received.size - offset)
                assertTrue("unexpected EOF at frame $i", n > 0)
                offset += n
            }
            assertArrayEquals(ByteArray(1024) { i.toByte() }, received)
        }
        assertTrue(producerDone.await(3, TimeUnit.SECONDS))
        assertTrue(allEnqueued.get())
        tunnel.close()
    }

    @Test fun closeUnblocksFullIncomingQueue() {
        val tunnel = RemoteTunnel(RemoteConnection("https://relay.example.test", "A".repeat(43), false), checkpoint = {})
        repeat(8) {
            assertTrue(tunnel.enqueueIncoming(ByteBuffer.wrap(byteArrayOf(it.toByte()))))
        }
        val started = CountDownLatch(1)
        val result = AtomicBoolean(true)
        val blocked = Thread {
            started.countDown()
            result.set(tunnel.enqueueIncoming(ByteBuffer.wrap(byteArrayOf(9))))
        }
        blocked.start()
        assertTrue(started.await(2, TimeUnit.SECONDS))
        Thread.sleep(50)
        tunnel.close()
        blocked.join(2000)
        assertFalse("enqueueIncoming stayed blocked after close()", blocked.isAlive)
        assertFalse(result.get())
    }

    @Test fun interruptedIncomingDeliveryAbortsTunnelFailClosed() {
        val tunnel = RemoteTunnel(RemoteConnection("https://relay.example.test", "A".repeat(43), false), checkpoint = {})
        repeat(8) {
            assertTrue(tunnel.enqueueIncoming(ByteBuffer.wrap(byteArrayOf(it.toByte()))))
        }
        val worker = Thread {
            Thread.currentThread().interrupt()
            tunnel.deliverIncomingBinary(ByteBuffer.wrap(byteArrayOf(9)))
        }
        worker.start()
        worker.join(2000)
        assertFalse("deliverIncomingBinary stayed blocked on interrupted thread", worker.isAlive)
        val error = assertThrows(IOException::class.java) {
            tunnel.read(ByteArray(16), 0, 16)
        }
        assertTrue(error.message?.contains("Invalid rendezvous stream") == true)
    }

    @Test fun secondarySocketErrorDoesNotOverwriteSignalingTlsFailure() {
        val tunnel = RemoteTunnel(RemoteConnection("https://relay.example.test", "A".repeat(43), false), checkpoint = {})
        tunnel.recordTransportError(SSLProtocolException("bad record mac"))
        tunnel.recordTransportError(SocketException("Socket closed"))
        val error = assertThrows(SignalingTlsFailure::class.java) {
            tunnel.read(ByteArray(16), 0, 16)
        }
        assertEquals(TlsLayer.RENDEZVOUS, error.layer)
        assertEquals(TlsProblem.PROTOCOL, error.problem)
    }

    @Test fun tlsErrorUpgradesEarlierGenericSocketFailure() {
        val tunnel = RemoteTunnel(RemoteConnection("https://relay.example.test", "A".repeat(43), false), checkpoint = {})
        tunnel.recordTransportError(SocketException("Socket closed"))
        tunnel.recordTransportError(SSLProtocolException("bad record mac"))
        val error = assertThrows(SignalingTlsFailure::class.java) {
            tunnel.read(ByteArray(16), 0, 16)
        }
        assertEquals(TlsLayer.RENDEZVOUS, error.layer)
        assertEquals(TlsProblem.PROTOCOL, error.problem)
    }

    @Test fun secondarySocketErrorDoesNotOverwriteProtocolAbort() {
        val tunnel = RemoteTunnel(RemoteConnection("https://relay.example.test", "A".repeat(43), false), checkpoint = {})
        repeat(8) {
            assertTrue(tunnel.enqueueIncoming(ByteBuffer.wrap(byteArrayOf(it.toByte()))))
        }
        val worker = Thread {
            Thread.currentThread().interrupt()
            tunnel.deliverIncomingBinary(ByteBuffer.wrap(byteArrayOf(9)))
        }
        worker.start()
        worker.join(2000)
        assertFalse("deliverIncomingBinary stayed blocked on interrupted thread", worker.isAlive)
        tunnel.recordTransportError(SocketException("Socket closed"))
        val error = assertThrows(IOException::class.java) {
            tunnel.read(ByteArray(16), 0, 16)
        }
        assertFalse("secondary socket close must not overwrite protocol abort", error is SignalingIoFailure)
        assertTrue(error.message?.contains("Invalid rendezvous stream") == true)
    }
}
