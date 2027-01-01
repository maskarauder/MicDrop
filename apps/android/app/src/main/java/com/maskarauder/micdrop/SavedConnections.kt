package com.maskarauder.micdrop

import android.content.Context
import android.os.Handler
import android.os.Looper
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.AtomicFile
import java.io.File
import java.net.URI
import java.io.FileNotFoundException
import java.security.KeyStore
import java.text.DateFormat
import java.util.Date
import java.util.concurrent.Executors
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey

internal data class SavedConnectionView(val message: String = LOADING_MESSAGE,
    val available: Boolean = false, val present: Boolean = false, val working: Boolean = true,
    val pairing: Boolean = false, val paired: Boolean = false, val needsForget: Boolean = false,
    val pairingFailure: PairingFailure? = null, val pairingSuccessId: Long = 0,
    val uiMessage: UiText? = null, val pendingRequestId: String? = null) {
    // Keep the connection description separate. Reconnect may still target the old computer.
    data class PairingFailure(val id: Long, val detail: String, val uiDetail: UiText? = null)

    companion object {
        internal const val LOADING_MESSAGE = "Loading saved connection…"
        internal const val SAVE_FAILED_PREV_MESSAGE =
            "Could not confirm saving the connection. Reconnect still uses the previous entry in this app session."
        internal const val SAVE_FAILED_RETRY_MESSAGE =
            "Could not confirm saving the connection. Connect again to retry."

        // The status card already explains scanning and pasting. Keep the detail row for saved
        // computers, progress and errors so both pairing actions fit on the first screen.
        fun unpaired(present: Boolean = false) = SavedConnectionView("", present = present, working = false)
    }

    fun failedPairing(id: Long, reason: String, uiReason: UiText? = null): SavedConnectionView {
        val detail = if (available) "$reason\nReconnect still uses the previously saved computer." else reason
        val ui = uiReason?.let { r ->
            if (available) UiText.Res(R.string.saved_pair_failed_prev, r) else r
        }
        return copy(pairingFailure = PairingFailure(id, detail, ui), pairingSuccessId = 0, pendingRequestId = null)
    }

    fun idleMessageAfter(previous: SavedConnectionView, current: String?): String? = when {
        pairing -> null
        pairingFailure?.id == previous.pairingFailure?.id -> current
        pairingFailure != null -> pairingFailure.detail
        current == previous.pairingFailure?.detail -> null
        else -> current
    }

    // This write may come from listening, microphone capture, or just editing the address.
    fun saveFailed(): SavedConnectionView {
        val next = if (available) SAVE_FAILED_PREV_MESSAGE else SAVE_FAILED_RETRY_MESSAGE
        return copy(message = next, working = false, uiMessage = null, pendingRequestId = null)
    }

    // The first line identifies the computer Reconnect will use. Only decorate
    // a restored, usable connection, never the pending approval or its request ID.
    fun cancelledPairing(notice: String, uiNotice: UiText? = null): SavedConnectionView = copy(
        message = if (available) "$message\n$notice" else notice,
        pairingFailure = null, pairingSuccessId = 0,
        uiMessage = uiNotice?.let { n ->
            if (available) UiText.Lines(uiMessage ?: UiText.Plain(message), n) else n
        } ?: uiMessage,
        pendingRequestId = null,
    )
}

// Enrollment has no stream report. Reconnect, if offered, still uses the
// previous computer. Playback also uses the PAIRING stage, so keep this local.
internal fun enrollmentRecovery(error: Throwable): UiText {
    if (error is HttpFailure && error.status in listOf(409, 410)) return UiText.Res(R.string.pairing_window_ended)
    val info = ConnectionFailure.classify(ConnectionStage.PAIRING, error)
    val failure = UiText.Failure(info, defaultIsReconnect = false)
    if (error is PairingKeyUpgradeRequired) return failure
    val detail = when (info.reason) {
        FailureReason.HTTP_400 -> R.string.pairing_request_rejected
        FailureReason.TLS_CONNECTION, FailureReason.SIGNALING_UNAVAILABLE,
        FailureReason.SIGNALING_ENDED -> R.string.pairing_check_network
        FailureReason.BUSY_SESSION -> R.string.failure_busy_session_no_action
        FailureReason.ENDED_LINK -> R.string.failure_ended_link_no_action
        FailureReason.HTTP_OTHER -> R.string.failure_http_other_no_action
        else -> null
    }
    val explanation = if (detail == null) failure else {
        val label = when (info.label) {
            FailureLabel.CONNECTION_CONTROL -> R.string.stage_connection_control
            FailureLabel.SECURE_SIGNALING -> R.string.stage_secure_signaling
            FailureLabel.STAGE -> R.string.stage_pairing
        }
        UiText.Lines(UiText.Res(R.string.failure_headline, UiText.Res(label), info.code), UiText.Res(detail))
    }
    return UiText.Lines(explanation, UiText.Res(R.string.pairing_not_saved))
}

// A save started at Playing can finish after a new failure. Snapshot both
// services before the write, because either cached view can return on rotation.
internal class SavedDestinationStatus(playback: SessionView, microphone: SessionView) {
    private val failures = setOfNotNull(playback.failureId, microphone.failureId)

    fun retired(current: SessionView): Boolean =
        current.phase == SessionPhase.ENDED && current.failureId in failures
}

// One process-wide queue serializes Keystore and AtomicFile operations. UI state
// and observer callbacks stay on main; no Activity or service is retained by IO.
internal class SavedConnections private constructor(context: Context) {
    private val applicationContext = context.applicationContext
    private val file = AtomicFile(File(context.noBackupFilesDir, "last-connection.bin"))
    private val worker = Executors.newSingleThreadExecutor()
    private val main = Handler(Looper.getMainLooper())
    private val observers = mutableSetOf<(SavedConnectionView) -> Unit>()
    private var link: String? = null
    private var revision = 0L
    // A write in progress or a failed save leaves Reconnect pointing at the old computer.
    var committedRevision = 0L
        private set
    private var view = SavedConnectionView()
    private var pairingAttempt: PairingAttempt? = null
    private var previousDestination: SavedDestinationStatus? = null

    private fun beforeWrite() = SavedDestinationStatus(PlaybackService.lastView, MicrophoneService.lastView.session)
    fun retired(current: SessionView) = previousDestination?.retired(current) == true

    private val initialReadRevision = load()

    fun observe(observer: (SavedConnectionView) -> Unit) { observers.add(observer); observer(view) }
    fun removeObserver(observer: (SavedConnectionView) -> Unit) { observers.remove(observer) }

    fun isWorkingForVoice(): Boolean = view.working

    fun isPairingForVoice(): Boolean = view.pairing

    // Completing the initial read preserves this revision. Pair, Forget or a
    // different saved connection invalidate a foreground voice request.
    fun revisionForVoice(): Long = revision

    fun revisionForVoiceStart(): Long? =
        VoiceCommandHandoff.startRevision(revision, initialReadRevision, view.working)

    fun connection(): String? {
        if (view.working) return null
        val saved = link ?: return null
        if (LanInvitation.parse(saved).expired()) {
            publish(savedView(saved)); return null
        }
        return saved
    }

    private fun publish(next: SavedConnectionView, replaced: SavedDestinationStatus? = null) {
        if (replaced != null) {
            previousDestination = replaced
            committedRevision = revision
        }
        view = next
        observers.toList().forEach { it(next) }
    }

    private fun savedView(text: String): SavedConnectionView {
        val invitation = LanInvitation.parse(text)
        if (invitation.version == 3) {
            val remoteHost = invitation.remote?.let { URI(it.url).host }
            val ui = if (remoteHost != null) UiText.Res(R.string.saved_paired_remote, remoteHost)
                else UiText.Res(R.string.saved_paired_lan, invitation.host, invitation.port)
            return SavedConnectionView(
                "Paired computer: ${remoteHost?.let { "remote via $it" } ?: "${invitation.host}:${invitation.port}"}\nSaved for this phone. Ready to connect.",
                available = true, present = true, working = false, paired = true, uiMessage = ui)
        }
        val expiry = DateFormat.getDateTimeInstance(DateFormat.SHORT, DateFormat.SHORT)
            .format(Date(invitation.expiresAt * 1000))
        val expired = invitation.expired()
        return SavedConnectionView("Saved computer: ${invitation.host}:${invitation.port}\n" +
            if (expired) "Link expired. Paste a new link from the desktop app." else "Link expires $expiry. Ready to connect.",
            available = !expired, present = true, working = false,
            uiMessage = UiText.SavedLegacy(invitation.host, invitation.port, invitation.expiresAt, expired))
    }

    private fun keyStore() = KeyStore.getInstance("AndroidKeyStore").apply { load(null) }
    private fun key(create: Boolean): SecretKey {
        val existing = keyStore().getKey(ALIAS, null)
        if (existing is SecretKey) return existing
        check(create)
        return KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, "AndroidKeyStore").apply {
            init(KeyGenParameterSpec.Builder(ALIAS, KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
                .setKeySize(256).setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE).build())
        }.generateKey()
    }

    private fun readLink(): String {
        val bytes = file.openRead().use { input ->
            val buffer = ByteArray(ConnectionEnvelope.MAX_BYTES + 1)
            var count = 0
            while (count < buffer.size) {
                val read = input.read(buffer, count, buffer.size - count)
                if (read < 0) break
                count += read
            }
            buffer.copyOf(count)
        }
        return ConnectionEnvelope.open(bytes, key(false))
    }

    private fun load(): Long {
        val operation = ++revision
        worker.execute {
            var loaded: String? = null
            val result = try {
                loaded = readLink() // openRead also performs AtomicFile recovery.
                validateSaved(loaded)
                savedView(loaded)
            } catch (_: FileNotFoundException) {
                loaded = null
                if (file.baseFile.exists()) SavedConnectionView("Saved connection could not be read. Tap Forget and connect again.",
                    present = true, working = false, needsForget = true, uiMessage = UiText.Res(R.string.saved_unreadable))
                else SavedConnectionView.unpaired(present = try { AndroidIdentity.exists() } catch (_: Exception) { true })
            } catch (_: PairingKeyUpgradeRequired) {
                loaded = null
                SavedConnectionView("Phone pairing key needs updating. Tap Forget saved connection, then connect with a new pairing invitation from the desktop app.",
                    present = true, working = false, needsForget = true, uiMessage = UiText.Res(R.string.saved_key_upgrade))
            } catch (_: Exception) {
                loaded = null
                SavedConnectionView("Saved connection or phone identity could not be read. Tap Forget before pairing again.",
                    present = true, working = false, needsForget = true, uiMessage = UiText.Res(R.string.saved_identity_unreadable))
            }
            val saved = loaded
            main.post { if (operation == revision) { link = saved; publish(result) } }
        }
        return operation
    }

    // A new connection attempt owns its status, even if it fails before playback starts.
    fun dismissPairingFailure() {
        if (view.pairingFailure != null) publish(view.copy(pairingFailure = null))
    }

    // Save a stream only after it first reaches Playing, or a validated address edit.
    // The returned revision owns Reconnect only once it matches committedRevision.
    // Legacy v1 links are intentionally unsaved.
    fun remember(text: String): Long? {
        if (LanInvitation.parse(text).version < 2 || pairingAttempt != null) return null
        val normalized = text.trim()
        if (link == normalized && !view.working) {
            dismissPairingFailure()
            return committedRevision
        }
        val operation = ++revision
        val previous = beforeWrite()
        publish(view.copy(working = true, pairingFailure = null))
        worker.execute {
            val saved = try {
                writeLink(normalized)
                true
            } catch (_: Exception) { false }
            main.post {
                if (operation != revision) return@post
                if (saved) { link = normalized; publish(savedView(normalized), previous) }
                else publish(view.saveFailed())
            }
        }
        return operation
    }

    fun forget() {
        pairingAttempt?.cancel(); pairingAttempt = null
        val operation = ++revision
        val previous = beforeWrite()
        link = null
        publish(SavedConnectionView("Forgetting saved connection…", uiMessage = UiText.Res(R.string.saved_forgetting)))
        worker.execute {
            val removed = try {
                keyStore().deleteEntry(ALIAS)
                AndroidIdentity.forget()
                RemoteIce.clear()
                file.delete()
                check(!file.baseFile.exists())
                true
            } catch (_: Exception) { false }
            main.post {
                if (operation != revision) return@post
                publish(SavedConnectionView(if (removed) applicationContext.getString(R.string.connection_forgotten)
                    else "Could not confirm removal. Tap Forget again.", present = !removed, working = false,
                    uiMessage = UiText.Res(if (removed) R.string.connection_forgotten else R.string.saved_forget_failed)),
                    previous.takeIf { removed })
            }
        }
    }

    private fun validateSaved(text: String) {
        val connection = LanInvitation.parse(text)
        require(connection.version >= 2)
        if (connection.version == 3) AndroidIdentity.manager(connection.clientKey)
    }

    private fun writeLink(text: String) {
        validateSaved(text)
        val bytes = ConnectionEnvelope.seal(text, key(true))
        val stream = file.startWrite()
        try { stream.write(bytes); file.finishWrite(stream) }
        catch (error: Exception) { file.failWrite(stream); throw error }
        // AtomicFile may report sync/rename failures only through logcat.
        check(readLink() == text)
    }

    fun pair(text: String, label: String): Long? {
        if (view.working) return null
        if (view.needsForget) {
            publish(view.failedPairing(++revision,
                "The saved connection or identity is unreadable. Tap Forget before pairing again.",
                UiText.Res(R.string.saved_pair_unreadable)))
            return null
        }
        val invitation = PairingInvitation.parse(text)
        require(!invitation.expired())
        val previous = link
        val previousStatus = beforeWrite()
        val operation = ++revision
        val attempt = PairingAttempt(); pairingAttempt = attempt
        publish(view.copy(message = "Connecting securely to your computer for pairing…", working = true, pairing = true,
            pairingFailure = null, pairingSuccessId = 0, uiMessage = UiText.Res(R.string.pairing_connecting), pendingRequestId = null))
        worker.execute {
            var record: String? = null
            var failed = false
            var message = applicationContext.getString(R.string.pairing_cancelled)
            var uiReason: UiText = UiText.Res(R.string.pairing_cancelled)
            try {
                attempt.check()
                previous?.let { validateSaved(it) } // Missing paired keys require explicit Forget, never silent replacement.
                val identity = AndroidIdentity.ensure()
                val connection = PairingClient.enrollWithProgress(applicationContext, invitation, identity, label, attempt) { update -> main.post {
                    val (progress, uiProgress, requestId) = when (update) {
                        is PairingProgress.Pending -> Triple(
                            PairingClient.pendingText(update.requestId),
                            UiText.Res(R.string.pairing_pending, update.requestId),
                            update.requestId,
                        )
                        PairingProgress.Retrying -> Triple(
                            "Waiting for your computer. Pairing will retry within the approval window.",
                            UiText.Res(R.string.pairing_retrying),
                            null,
                        )
                    }
                    // Identical polls must not rebind the text a screen reader is reading.
                    if (operation == revision && pairingAttempt === attempt && !attempt.cancelled.get() &&
                        (view.message != progress || view.uiMessage != uiProgress || view.pendingRequestId != requestId))
                        publish(view.copy(message = progress, uiMessage = uiProgress, pendingRequestId = requestId))
                } }
                attempt.check()
                val value = connection.pairedRecord()
                writeLink(value)
                record = value
            } catch (_: InterruptedException) {
                Thread.interrupted()
            } catch (error: Exception) {
                failed = true
                uiReason = enrollmentRecovery(error)
                message = uiReason.render(applicationContext)
            } finally { attempt.thread = null }
            val completed = record
            main.post {
                if (operation != revision) return@post
                pairingAttempt = null
                if (completed != null) {
                    link = completed
                    publish(savedView(completed).copy(pairingSuccessId = if (!attempt.cancelled.get()) operation else 0),
                        previousStatus)
                } else {
                    val restored = previous?.let { savedView(it) } ?: SavedConnectionView.unpaired(present = true)
                    if (failed && !attempt.cancelled.get()) publish(restored.failedPairing(operation, message, uiReason))
                    else publish(restored.cancelledPairing(applicationContext.getString(R.string.pairing_cancelled),
                        UiText.Res(R.string.pairing_cancelled)))
                }
            }
        }
        return operation
    }

    fun cancelPairing() {
        val attempt = pairingAttempt ?: return
        attempt.cancel()
        publish(view.copy(message = "Cancelling pairing…", uiMessage = UiText.Res(R.string.pairing_cancelling), pendingRequestId = null))
    }

    fun updateAddress(host: String, port: Int) {
        val previous = connection() ?: return
        val current = LanInvitation.parse(previous)
        require(current.version == 3)
        remember(LanInvitation.paired(host, port, PublicIdentity.hex(current.fingerprint), current.clientKey, current.remote).pairedRecord())
    }

    companion object {
        private const val ALIAS = "micdrop.saved-connection.v1"
        @Volatile private var instance: SavedConnections? = null
        fun get(context: Context): SavedConnections = instance ?: synchronized(this) {
            instance ?: SavedConnections(context.applicationContext).also { instance = it }
        }
    }
}
