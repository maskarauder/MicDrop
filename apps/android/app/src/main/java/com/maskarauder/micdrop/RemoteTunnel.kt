package com.maskarauder.micdrop

import java.io.Closeable
import java.io.IOException
import java.net.InetAddress
import java.net.Socket
import java.net.URI
import java.nio.ByteBuffer
import java.util.concurrent.ArrayBlockingQueue
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicReference
import javax.net.SocketFactory
import javax.net.ssl.SSLParameters
import javax.net.ssl.SSLSocket
import javax.net.ssl.SSLSocketFactory
import org.java_websocket.WebSocketImpl
import org.java_websocket.client.WebSocketClient
import org.java_websocket.drafts.Draft
import org.java_websocket.drafts.Draft_6455
import org.java_websocket.enums.Opcode
import org.java_websocket.exceptions.InvalidHandshakeException
import org.java_websocket.exceptions.LimitExceededException
import org.java_websocket.framing.Framedata
import org.java_websocket.handshake.Handshakedata
import org.java_websocket.handshake.ServerHandshake
import org.java_websocket.protocols.Protocol

internal class RemoteTunnel(remote: RemoteConnection, private val checkpoint: () -> Unit,
    private val outerFactory: SocketFactory = SSLSocketFactory.getDefault(),
    connectTimeout: Int = 8000,
    private val onOpen: () -> Unit = {}) : Closeable {
    private val stopped = AtomicBoolean(false)
    private val closing = AtomicBoolean(false)
    private val ownedSocket = AtomicReference<Socket?>()
    private val queue = ArrayBlockingQueue<ByteBuffer>(8)
    @Volatile private var ready = false
    private val failed = AtomicReference<IOException?>(null)
    private var current = ByteBuffer.allocate(0)
    internal class BoundedDraft(private val onLimitExceeded: () -> Unit = {}) :
        Draft_6455(emptyList(), listOf(Protocol(PROTOCOL)), 65536) {
        private var fragmentedBytes = 0
        private var fragmentedFrames = 0
        private var exceeded = false
        override fun copyInstance(): Draft = BoundedDraft(onLimitExceeded)
        override fun reset() {
            fragmentedBytes = 0
            fragmentedFrames = 0
            exceeded = false
            super.reset()
        }
        override fun translateHandshake(buffer: ByteBuffer): Handshakedata {
            if (buffer.remaining() > 8192) throw InvalidHandshakeException("Upgrade headers too large")
            return super.translateHandshake(buffer)
        }
        override fun processFrame(webSocketImpl: WebSocketImpl, frame: Framedata) {
            val op = frame.opcode
            if (op == Opcode.TEXT || op == Opcode.BINARY || op == Opcode.CONTINUOUS) {
                val size = frame.payloadData?.remaining() ?: 0
                if (exceeded || size > 65536 || fragmentedBytes + size > 65536 || (!frame.isFin && fragmentedFrames >= 64)) {
                    exceeded = true
                    onLimitExceeded()
                    throw LimitExceededException(65536)
                }
                if (frame.isFin) {
                    fragmentedBytes = 0
                    fragmentedFrames = 0
                } else {
                    fragmentedBytes += size
                    fragmentedFrames += 1
                }
            }
            super.processFrame(webSocketImpl, frame)
        }
    }
    private val client = object : WebSocketClient(
        URI(remote.url.trimEnd('/').replaceFirst("https://", "wss://") + "/v1/tunnel"),
        BoundedDraft { abort() }, mapOf("Authorization" to "Bearer ${remote.token}"), connectTimeout) {
        override fun onSetSSLParameters(parameters: SSLParameters) {
            super.onSetSSLParameters(parameters) // Normal outer hostname/CA verification.
            parameters.protocols = arrayOf("TLSv1.3")
            // Java-WebSocket 1.6.1 otherwise starts its reader and writer with
            // TLS still lazy. A writer's certificate failure can close the
            // reader before onError publishes that failure. Complete TLS on
            // the connect thread: its catch publishes onError before onClose,
            // and no WebSocket writer exists yet. Cancellation still owns and
            // closes this socket; the request deadline remains authoritative.
            val socket = ownedSocket.get() as? SSLSocket
                ?: throw javax.net.ssl.SSLException("TLS socket unavailable")
            socket.sslParameters = parameters
            socket.startHandshake()
        }
        override fun onOpen(handshake: ServerHandshake) {
            if (protocol?.providedProtocol != PROTOCOL) abort() else this@RemoteTunnel.onOpen()
        }
        override fun onMessage(text: String) {
            if (ready || text != "$PROTOCOL ready") abort() else ready = true
        }
        override fun onMessage(bytes: ByteBuffer) {
            if (!ready || !bytes.hasRemaining() || bytes.remaining() > 65536) {
                abort()
                return
            }
            deliverIncomingBinary(bytes)
        }
        override fun onClose(code: Int, reason: String, remote: Boolean) { stopped.set(true) }
        override fun onError(error: Exception) {
            recordTransportError(error)
        }
    }.apply {
        isDaemon = true
        connectionLostTimeout = 0
        // Own the socket before connect/handshake starts, so cancellation works
        // even before Java-WebSocket has opened its writer thread.
        setSocketFactory(object : SocketFactory() {
            override fun createSocket(): Socket {
                val created = outerFactory.createSocket()
                ownedSocket.set(created)
                if (stopped.get()) { created.close(); throw IOException("Request cancelled") }
                created.soTimeout = 45000
                return created
            }
            override fun createSocket(h: String, p: Int): Socket = throw UnsupportedOperationException()
            override fun createSocket(h: String, p: Int, l: InetAddress, lp: Int): Socket = throw UnsupportedOperationException()
            override fun createSocket(h: InetAddress, p: Int): Socket = throw UnsupportedOperationException()
            override fun createSocket(h: InetAddress, p: Int, l: InetAddress, lp: Int): Socket = throw UnsupportedOperationException()
        })
    }
    private fun check() {
        checkpoint()
        // onError publishes the cause before stopped. Read stopped first so
        // observing that publication cannot lose its TLS cause to a stale read.
        val ended = stopped.get()
        failed.get()?.let { throw it }
        if (ended) throw IOException("Rendezvous stream closed")
    }
    fun connect() {
        check(); client.connect()
        while (!ready) { check(); Thread.sleep(10) }
        check()
    }
    fun read(bytes: ByteArray, offset: Int, count: Int): Int {
        while (!current.hasRemaining()) {
            checkpoint()
            val ended = stopped.get()
            failed.get()?.let { throw it }
            val next = queue.poll(100, TimeUnit.MILLISECONDS)
            if (next != null) current = next else if (ended) return -1
        }
        val n = minOf(count, current.remaining()); current.get(bytes, offset, n); return n
    }
    fun write(bytes: ByteArray) {
        var offset = 0
        while (offset < bytes.size) {
            check()
            val end = minOf(offset + 16384, bytes.size)
            try { client.send(bytes.copyOfRange(offset, end)) }
            catch (_: org.java_websocket.exceptions.WebsocketNotConnectedException) {
                check() // Prefer an already-published TLS failure over generic transport closure.
                throw IOException("Rendezvous transport closed")
            }
            offset = end
            while (client.hasBufferedData()) { check(); Thread.sleep(5) }
        }
    }
    internal fun recordFailure(error: IOException) {
        while (true) {
            val current = failed.get()
            if (current == null) {
                if (failed.compareAndSet(null, error)) return
            } else if (error is SignalingTlsFailure && current !is SignalingTlsFailure) {
                if (failed.compareAndSet(current, error)) return
            } else {
                return
            }
        }
    }
    internal fun recordTransportError(error: Exception) {
        // Keep certificate errors distinguishable without relaying a URL,
        // token, server-supplied reason or dependency diagnostic string.
        val failure = if (generateSequence<Throwable>(error) { it.cause }.take(8).any {
                it is javax.net.ssl.SSLException || it is java.security.cert.CertificateException })
            SignalingTlsFailure.wrap(error, TlsLayer.RENDEZVOUS)
            else SignalingIoFailure(signalingIoProblem(error))
        recordFailure(failure)
        stopped.set(true)
    }
    private fun abort() {
        recordFailure(IOException("Invalid rendezvous stream"))
        close()
    }
    internal fun deliverIncomingBinary(bytes: ByteBuffer) {
        if (!enqueueIncoming(bytes) && !stopped.get() && !closing.get()) {
            abort()
        }
    }
    internal fun enqueueIncoming(bytes: ByteBuffer): Boolean {
        while (!stopped.get() && !closing.get()) {
            try {
                if (queue.offer(bytes, 100, TimeUnit.MILLISECONDS)) {
                    if (stopped.get() || closing.get()) {
                        queue.clear()
                        return false
                    }
                    return true
                }
            } catch (_: InterruptedException) {
                Thread.currentThread().interrupt()
                return false
            }
        }
        return false
    }
    override fun close() {
        stopped.set(true)
        if (!closing.compareAndSet(false, true)) return
        queue.clear()
        runCatching { ownedSocket.get()?.close() }
        runCatching { client.closeConnection(1000, "") }
    }
    companion object { private const val PROTOCOL = "micdrop-tls-v1" }
}
