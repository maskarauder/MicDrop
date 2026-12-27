// SPDX-License-Identifier: MPL-2.0
package com.maskarauder.micdrop

import org.junit.Assert.*
import org.junit.Test

class ScannedInvitationTest {
    @Test fun validatedScanDoesNotNeedTheEditableFieldOrAnExistingPairing() {
        for (saved in listOf(false, true)) {
            assertTrue(canConnectFromIdle(true, "", saved, true, false, scanned = true))
            assertFalse(canConnectFromIdle(false, "", saved, true, true, scanned = true))
        }
        assertFalse(canConnectFromIdle(true, "", false, true, true))
        assertFalse(canConnectFromIdle(true, "", true, true, false))
    }

    @Test fun preservesOriginalPayloadOnlyForConnectAndYieldsToCurrentErrors() {
        val link = requireNotNull(javaClass.classLoader?.getResourceAsStream("pairing-qr.txt"))
            .bufferedReader().use { it.readLine() }
        val scan = ScannedInvitation(link, "192.168.1.50", 9844)
        assertTrue(scan.forConnect() == link)
        assertFalse(scan.toString().contains(link))
        assertTrue(scan.readyToPair(idle = true, idleMessage = null))
        assertFalse(scan.readyToPair(idle = false, idleMessage = null))
        assertFalse(scan.readyToPair(idle = true, idleMessage = "Choose an output."))
    }
}
