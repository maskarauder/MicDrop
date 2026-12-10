package com.maskarauder.micdrop

import org.junit.Assert.*
import org.junit.Test

class RemoteIceTest {
    private val now = 1_000L

    @Test fun acceptsAnExpiryFrom61To660SecondsAhead() {
        for (expiry in listOf(1_061L, 1_600L, 1_660L)) for (turnMissing in listOf(false, true))
            assertNull(iceExpiryFault(expiry, now, turnMissing))
    }

    @Test fun putsAnExpiryOutsideTheWindowDownToTheClock() {
        // One second outside either bound, and anything further.
        for (expiry in listOf(1L, 1_060L, 1_661L, Long.MAX_VALUE))
            assertTrue(iceExpiryFault(expiry, now, turnMissing = false) is IceClockFailure)
    }

    @Test fun keepsThePlainFailureWhenTheClockIsNotTheOnlyProblem() {
        // Zero or less is no time at all. Forced relay without TURN is unusable whatever the clocks say.
        for (fault in listOf(iceExpiryFault(0L, now, false), iceExpiryFault(-1L, now, false),
            iceExpiryFault(Long.MIN_VALUE, now, false), iceExpiryFault(1_060L, now, true), iceExpiryFault(1_661L, now, true))) {
            assertNotNull(fault); assertFalse(fault is IceClockFailure)
        }
    }
}
