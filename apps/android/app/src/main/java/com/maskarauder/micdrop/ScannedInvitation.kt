// SPDX-License-Identifier: MPL-2.0
package com.maskarauder.micdrop

// Activity-only. Keep the private payload out of the editable field and its undo history.
// Keep the expired state until the user clears, edits or rescans. A timeout must never
// turn a pending Connect tap into Reconnect to a different, previously saved computer.
internal class ScannedInvitation(
    link: String,
    val host: String,
    val port: Int,
    private val expiresAt: Long,
) {
    private var link: String? = link
    val expired: Boolean get() = link == null

    // Wall-clock Unix seconds on the wire. Recheck after early wakes and clock changes.
    // Even the largest validated expiry (year 9999) fits in milliseconds.
    fun refresh(nowMillis: Long): Long {
        if (expired) return 0
        val remaining = expiresAt * 1000 - nowMillis
        if (remaining <= 0) link = null
        return remaining.coerceIn(0, 60_000)
    }

    fun forConnect(nowMillis: Long): String? {
        refresh(nowMillis)
        return link
    }

    override fun toString(): String = "Scanned invitation"
}
