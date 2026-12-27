// SPDX-License-Identifier: MPL-2.0
package com.maskarauder.micdrop

// Activity-only. Keep the private payload out of the editable field and its undo history.
// Only a validated scan has a displayable target. Connect rechecks expiry before enrollment.
internal class ScannedInvitation(private val link: String, val host: String, val port: Int) {
    fun forConnect(): String = link
    fun readyToPair(idle: Boolean, idleMessage: String?): Boolean = idle && idleMessage == null
    override fun toString(): String = "Scanned invitation"
}
