package com.maskarauder.micdrop

import android.os.SystemClock
import java.io.IOException
import java.net.URL
import java.util.Base64
import java.util.Timer
import java.util.concurrent.atomic.AtomicBoolean
import javax.net.ssl.HttpsURLConnection
import javax.net.ssl.SSLException
import kotlin.concurrent.schedule
import org.json.JSONObject

internal data class PairingInvitation(val host: String, val port: Int, val pin: String,
    val secret: String, val expiresAt: Long, val remote: RemoteConnection? = null) {
    fun connection(clientKey: String) = LanInvitation.paired(host, port, pin, clientKey).copy(remote = remote)
    fun expired(now: Long = System.currentTimeMillis() / 1000) = now >= expiresAt
    companion object {
        private const val PREFIX = "micdrop://pair/v1/"
        fun isPairingLink(value: String): Boolean = runCatching {
            (RemoteConnection.unwrap(value)?.second ?: value.trim()).startsWith(PREFIX, ignoreCase = true)
        }.getOrDefault(false)
        fun parse(value: String): PairingInvitation {
            val text = value.trim()
            RemoteConnection.unwrap(text)?.let { (remote, inner) -> return parse(inner).copy(remote = remote) }
            require(text.length <= 4096 && isPairingLink(text))
            // Only the routing prefix is case-insensitive. Base64url payloads
            // are case-sensitive and must never be normalized.
            val raw = Base64.getUrlDecoder().decode(text.substring(PREFIX.length))
            require(raw.size <= 2048)
            val json = JSONObject(String(raw, Charsets.UTF_8))
            require(json.length() == 5 && json.get("port") is Int)
            val expiry = json.get("expires_at")
            require(expiry is Long || expiry is Int)
            return fromFields(json.getString("host"), json.getInt("port"), json.getString("host_key"),
                json.getString("secret"), (expiry as Number).toLong())
        }
        fun fromFields(host: String, port: Int, pin: String, secret: String, expiresAt: Long): PairingInvitation {
            LanInvitation.validateEndpoint(host, port); LanInvitation.pinBytes(pin)
            require(secret.matches(Regex("[A-Za-z0-9_-]{43}")) && expiresAt in 1..253402300799L)
            return PairingInvitation(host, port, pin, secret, expiresAt)
        }
    }
}

internal class PairingAttempt {
    val cancelled = AtomicBoolean(false)
    @Volatile var remoteRequest: RemoteHttp? = null
    @Volatile var request: HttpsURLConnection? = null
    @Volatile var thread: Thread? = null
    @Volatile var localProbe: LocalProbe? = null
    fun cancel() {
        if (!cancelled.compareAndSet(false, true)) return
        thread?.interrupt()
        remoteRequest?.cancel()
        localProbe?.close()
        val active = request
        if (active != null) Thread({ runCatching { active.disconnect() } }, "MicDrop-pair-cancel").start()
    }
    fun check() { if (cancelled.get()) throw InterruptedException() }
}

// All probes, polls and retries share one window. Moving the wall clock back
// cannot renew the initial budget, and moving it forward can end a poll early.
internal class PairingWindow(expiresAt: Long, private val attempt: PairingAttempt,
    private val elapsedMs: () -> Long = SystemClock::elapsedRealtime,
    private val wallMs: () -> Long = { System.currentTimeMillis() }) {
    private val expiresMs = expiresAt * 1000L
    private val deadline = elapsedMs() + (expiresMs - wallMs()).coerceIn(0L, 300_000L)

    fun remaining(capMs: Int = 300_000): Int {
        attempt.check()
        val left = minOf(deadline - elapsedMs(), expiresMs - wallMs())
        if (left <= 0) throw HttpFailure(410)
        return minOf(left, capMs.toLong()).toInt()
    }

    fun <T> poll(lan: HttpsURLConnection?, exchange: (timeoutMs: Int) -> T): T {
        val left = remaining()
        // RemoteHttp has its own whole-request timeout. On LAN, connect and
        // each read get separate timeouts, so also close this poll at expiry.
        val timer = if (lan != null) Timer("MicDrop-pair-window", true) else null
        try {
            if (lan != null) timer?.schedule(left.toLong()) { runCatching { lan.disconnect() } }
            val reply = exchange(remaining(if (lan == null) 15_000 else 5_000))
            remaining() // A late reply can still race or outlive disconnect().
            return reply
        } finally { timer?.cancel() }
    }
}

internal sealed interface PairingProgress {
    data class Pending(val requestId: String) : PairingProgress
    data object Retrying : PairingProgress
}

internal object PairingClient {
    // Not a resource: the pairing contract APK compiles this file without app resources.
    fun pendingText(id: String) =
        "Waiting for approval on your computer.\nRequest ID: $id\nIn the desktop app, open Phones, check that this request ID matches, then select Approve."

    fun enroll(context: android.content.Context, invitation: PairingInvitation, key: String, label: String, attempt: PairingAttempt,
               progress: (String) -> Unit): LanInvitation =
        enrollWithProgress(context, invitation, key, label, attempt) { update ->
            progress(when (update) {
                is PairingProgress.Pending -> pendingText(update.requestId)
                PairingProgress.Retrying -> "Waiting for your computer. Pairing will retry within the approval window."
            })
        }

    fun enrollWithProgress(context: android.content.Context, invitation: PairingInvitation, key: String, label: String, attempt: PairingAttempt,
                           progress: (PairingProgress) -> Unit): LanInvitation {
        val window = PairingWindow(invitation.expiresAt, attempt)
        window.remaining()
        val connection = invitation.connection(key)
        val tlsContext = connection.tlsContext()
        val tls = connection.socketFactory(tlsContext)
        val body = JSONObject().put("version", 1).put("secret", invitation.secret).put("label", label)
            .toString().toByteArray(Charsets.UTF_8)
        attempt.thread = Thread.currentThread()
        val lan = LanNetwork(context, connection.host) { }
        var direct = connection.remote == null || try {
            LocalProbe(connection, lan.socket()).use { probe ->
                attempt.localProbe = probe
                probe.reachable(window.remaining(1500))
            }
        } catch (_: IOException) { false }
        finally { attempt.localProbe = null }
        while (true) {
            window.remaining()
            var request: HttpsURLConnection? = null
            var fallbackNow = false
            try {
                if (direct) request = lan.open(URL("https://${connection.host}:${connection.port}/pair")) as HttpsURLConnection
                attempt.request = request
                val reply = window.poll(request) { timeout ->
                    if (request != null) {
                        request.sslSocketFactory = tls // Keep default hostname/IP verification.
                        post(request, body, timeout, window)
                    } else {
                        RemoteHttp(connection, timeout, tlsContext = tlsContext).use { remote ->
                            attempt.remoteRequest = remote
                            window.remaining()
                            remote.request("/pair", "", JSONObject(String(body, Charsets.UTF_8)))
                        }
                    }
                }
                require(reply.length() == 3 && reply.getInt("version") == 1)
                when (reply.getString("state")) {
                    "approved" -> { attempt.check(); return connection }
                    "pending" -> {
                        val id = reply.getString("request_id")
                        require(id.matches(Regex("[0-9a-f]{12}")))
                        progress(PairingProgress.Pending(id))
                    }
                    else -> throw IllegalArgumentException("Unsupported pairing response")
                }
            } catch (error: IOException) {
                window.remaining()
                // Polling is idempotent for this key and invitation. Never retry
                // a pin failure, rejection, or wrong protocol as legacy playback.
                if (error is SSLException || error is HttpFailure && error.status !in listOf(429, 503)) throw error
                if (direct && connection.remote != null) { direct = false; fallbackNow = true }
                progress(PairingProgress.Retrying)
            } finally { request?.disconnect(); attempt.request = null; attempt.remoteRequest = null }
            if (fallbackNow) continue // Enrollment receipts are idempotent for this phone and secret.
            Thread.sleep(window.remaining(3000).toLong())
        }
    }

    private fun post(request: HttpsURLConnection, body: ByteArray, timeout: Int, window: PairingWindow): JSONObject {
        request.instanceFollowRedirects = false; request.useCaches = false
        request.connectTimeout = timeout; request.readTimeout = timeout
        request.requestMethod = "POST"; request.doOutput = true
        request.setRequestProperty("Content-Type", "application/json")
        request.setFixedLengthStreamingMode(body.size)
        request.outputStream.use { window.remaining(); it.write(body) }
        window.remaining()
        val status = request.responseCode
        window.remaining()
        if (status != 200) throw HttpFailure(status)
        val bytes = request.inputStream.use { input ->
            val buffer = ByteArray(1025)
            var count = 0
            while (count < buffer.size) {
                window.remaining()
                val read = input.read(buffer, count, buffer.size - count)
                if (read < 0) break
                count += read
            }
            buffer.copyOf(count)
        }
        window.remaining()
        require(bytes.size <= 1024)
        return JSONObject(String(bytes, Charsets.UTF_8))
    }
}
