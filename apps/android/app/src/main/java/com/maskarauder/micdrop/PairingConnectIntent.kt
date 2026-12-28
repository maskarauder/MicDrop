package com.maskarauder.micdrop

// A visible Connect action may continue its own approved and durably saved
// pairing once. Loading an old pairing, scanning or observing service state
// never creates this intent. It is not persisted/replayed after backgrounding.
internal class PairingConnectIntent {
    private var operation: Long? = null
    private val seen = mutableSetOf<String>()
    private var queued: Approval? = null
    val pending get() = operation != null
    fun begin(id: Long?) {
        cancel()
        operation = id?.takeIf { it > 0 }
    }
    fun cancel() {
        operation = null
        seen.clear()
        queued = null
    }

    // A retry may replace the pending text and then return the same request.
    // Keep the ID for this visible Connect only, never in saved state or reports.
    class Approval(val id: String)
    fun approval(id: String?, foreground: Boolean): Approval? {
        if (queued?.id != id || !foreground) queued = null
        if (!pending || !foreground || id == null || !seen.add(id)) return null
        return Approval(id).also { queued = it }
    }

    fun takeApproval(action: Approval): Boolean {
        if (queued !== action) return false
        queued = null
        return true
    }

    fun take(successId: Long, working: Boolean, available: Boolean, visibleReady: Boolean): Boolean {
        val expected = operation ?: return false
        if (working) return false
        if (successId != expected || !available) { cancel(); return false }
        if (!visibleReady) return false
        cancel()
        return true
    }
}

// Only the exact validated pending message can request attention. Never use
// a digit sequence from an invitation, a failure or a saved address.
internal fun approvalId(message: String): String? {
    val id = message.substringAfter("\nRequest ID: ", "").substringBefore('\n')
    return id.takeIf { it.length == 12 && it.all { c -> c in '0'..'9' || c in 'a'..'f' } &&
        message == PairingClient.pendingText(it) }
}

internal fun spokenApproval(id: String) = PairingClient.pendingText(id.toList().joinToString(" "))
