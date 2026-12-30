// SPDX-License-Identifier: MPL-2.0
package com.maskarauder.micdrop

// Activity-only. Keep the private payload out of the editable field and its undo history.
// A timeout or rejected QR must not turn Connect into Reconnect to a saved computer.
internal class ScannedInvitation private constructor(private var code: Code?) {
    private class Code(val link: String, val host: String, val port: Int, val expiresAt: Long)

    constructor(link: String, host: String, port: Int, expiresAt: Long) : this(Code(link, host, port, expiresAt))

    companion object {
        // Only the marker survives a rejected scan. It never receives the scanned contents.
        val Rejected = ScannedInvitation(null)
    }

    val host get() = code?.host
    val port get() = code?.port
    // The Connect gate treats either reason for a missing link as spent.
    val expired: Boolean get() = code == null
    private var expiryNotice = false

    // Wall-clock Unix seconds on the wire. Recheck after early wakes and clock changes.
    // Even the largest validated expiry (year 9999) fits in milliseconds.
    fun refresh(nowMillis: Long): Long {
        val current = code ?: return 0
        val remaining = current.expiresAt * 1000 - nowMillis
        if (remaining <= 0) {
            code = null
            expiryNotice = true
        }
        return remaining.coerceIn(0, 60_000)
    }

    // A dialog can cover the activity when the timer fires. Keep only the
    // notice with this scan so clearing or replacing it also drops the notice.
    fun takeExpiryNotice(foreground: Boolean, otherNotice: Boolean): Boolean {
        if (!expiryNotice || !foreground) return false
        expiryNotice = false
        return !otherNotice
    }

    fun forConnect(nowMillis: Long): String? {
        refresh(nowMillis)
        return code?.link
    }

    override fun toString(): String = "Scanned invitation"
}

// Headset Play can retry saved playback without consuming the staged scan.
// Keep only the newer failure on the status card. The scan still owns Connect.
internal fun SessionView.failedAfterScan(failureAtScan: String?, showingMicrophone: Boolean, retired: Boolean) =
    !showingMicrophone && !retired && phase == SessionPhase.ENDED && failureId != null && failureId != failureAtScan
