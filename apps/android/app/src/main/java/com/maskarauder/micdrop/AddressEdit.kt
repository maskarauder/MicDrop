// SPDX-License-Identifier: MPL-2.0
package com.maskarauder.micdrop

/** Only a validated change may discard the listener's paused session. */
internal sealed interface AddressEdit {
    data object InvalidPort : AddressEdit
    data object InvalidHost : AddressEdit
    data object Unchanged : AddressEdit
    data class Change(val host: String, val port: Int) : AddressEdit

    companion object {
        fun check(originalHost: String, originalPort: Int, hostText: String, portText: String): AddressEdit {
            val port = portText.trim().toIntOrNull()?.takeIf { it in 1..65535 } ?: return InvalidPort
            val host = hostText.trim()
            try {
                LanInvitation.validateEndpoint(host, port)
            } catch (_: IllegalArgumentException) {
                return InvalidHost
            }
            return if (host == originalHost && port == originalPort) Unchanged else Change(host, port)
        }
    }
}
