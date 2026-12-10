package com.maskarauder.micdrop

import java.lang.reflect.Proxy
import java.nio.ByteBuffer
import org.java_websocket.WebSocketImpl
import org.java_websocket.WebSocketListener
import org.java_websocket.exceptions.LimitExceededException
import org.java_websocket.framing.BinaryFrame
import org.java_websocket.framing.ContinuousFrame
import org.junit.Assert.assertThrows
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
        val draft = RemoteTunnel.BoundedDraft()
        val socket = newSocket(draft)
        draft.processFrame(socket, binary(40_000, fin = false))
        assertThrows(LimitExceededException::class.java) {
            draft.processFrame(socket, continuation(30_000, fin = false))
        }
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
}
