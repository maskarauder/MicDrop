// SPDX-License-Identifier: MPL-2.0
package com.maskarauder.micdrop

import org.junit.Assert.assertEquals
import org.junit.Test

class AddressEditTest {
    private val original = "192.168.1.5"
    private fun edit(host: String, port: String) = AddressEdit.check(original, 8443, host, port)

    @Test fun correctedFieldCanBeRetriedWithoutCarryingTheEarlierError() {
        for (port in listOf("", "0", "-1", "-8442", "+8442", "84a42", "84.42", "65536", "abc", "99999999999999")) {
            assertEquals(AddressEdit.InvalidPort, edit(original, port))
        }
        assertEquals(AddressEdit.Change(original, 65535), edit(original, " 65535 "))
        for (host in listOf("", "192.168.1", "10.0.0.256", "10.0.0.02", "192.0.2.1")) {
            assertEquals(AddressEdit.InvalidHost, edit(host, "1"))
        }
        assertEquals(AddressEdit.Change("10.0.0.4", 1), edit(" 10.0.0.4 ", "1"))
    }

    @Test fun unchangedEndpointDoesNotRequestStoppingOrReplacingTheSavedComputer() {
        assertEquals(AddressEdit.Unchanged, edit(" $original ", " 8443 "))
        assertEquals(AddressEdit.Change("10.0.0.4", 8443), edit("10.0.0.4", "8443"))
    }

    @Test fun aFailedWriteDoesNotClaimAudioStartedOrPromiseAnUnavailableReconnect() {
        val saved = SavedConnectionView(available = true, present = true, paired = true)
        val warning = "Could not confirm saving the connection. "
        assertEquals(saved.copy(working = false, message = warning +
            "Reconnect still uses the previous entry in this app session."), saved.saveFailed())
        assertEquals(SavedConnectionView(working = false, message = warning + "Connect again to retry."),
            SavedConnectionView().saveFailed())
    }
}
