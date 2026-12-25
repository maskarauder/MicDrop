package com.maskarauder.micdrop

import org.junit.Assert.*
import org.junit.Test

class PhoneLiveApplyTest {
    @Test fun aRefusedOutputSwitchLeavesVolumeAndOtherLiveKeysAlone() {
        val events = mutableListOf<String>()
        try {
            PhoneLiveApply.apply(
                switchOutput = { events += "output"; throw IllegalStateException("refused") },
                stillAvailable = { events += "available" },
                applyVolume = { events += "volume"; 3 },
                restoreVolume = { events += "restore:$it" },
                applyOtherLive = { events += "live" },
            )
            fail("refused switch applied")
        } catch (error: IllegalStateException) {
            assertEquals("refused", error.message)
        }
        assertEquals(listOf("output"), events)
    }

    @Test fun anAcceptedSwitchAppliesVolumeThenOtherLiveKeys() {
        val events = mutableListOf<String>()
        PhoneLiveApply.apply(
            switchOutput = { events += "output" },
            stillAvailable = { events += "available" },
            applyVolume = { events += "volume"; 3 },
            restoreVolume = { events += "restore:$it" },
            applyOtherLive = { events += "live" },
        )
        assertEquals(listOf("output", "available", "volume", "live", "available"), events)
    }

    @Test fun aSessionThatEndsAfterTheSwitchDoesNotChangeVolume() {
        val events = mutableListOf<String>()
        var available = true
        try {
            PhoneLiveApply.apply(
                switchOutput = { events += "output"; available = false },
                stillAvailable = { events += "available"; check(available) },
                applyVolume = { events += "volume"; 3 },
                restoreVolume = { events += "restore:$it" },
                applyOtherLive = { events += "live" },
            )
            fail("ended session applied")
        } catch (_: IllegalStateException) {
        }
        assertEquals(listOf("output", "available"), events)
    }

    @Test fun aLaterLiveFailureRestoresTheAppliedVolume() {
        val events = mutableListOf<String>()
        try {
            PhoneLiveApply.apply(
                switchOutput = { events += "output" },
                stillAvailable = { events += "available" },
                applyVolume = { events += "volume"; 3 },
                restoreVolume = { events += "restore:$it" },
                applyOtherLive = { events += "live"; throw IllegalStateException("live refused") },
            )
            fail("failed live apply kept the new volume")
        } catch (error: IllegalStateException) {
            assertEquals("live refused", error.message)
        }
        assertEquals(listOf("output", "available", "volume", "live", "restore:3"), events)
    }

    @Test fun aSessionEndingAfterLiveApplyRestoresTheAppliedVolume() {
        val events = mutableListOf<String>()
        var available = true
        try {
            PhoneLiveApply.apply(
                switchOutput = { events += "output" },
                stillAvailable = { events += "available"; check(available) },
                applyVolume = { events += "volume"; 3 },
                restoreVolume = { events += "restore:$it" },
                applyOtherLive = { events += "live"; available = false },
            )
            fail("ended session kept the new volume")
        } catch (_: IllegalStateException) {
        }
        assertEquals(listOf("output", "available", "volume", "live", "available", "restore:3"), events)
    }

    @Test fun aVolumeOnlyCommandStillAppliesWithoutAnOutputSwitch() {
        val events = mutableListOf<String>()
        PhoneLiveApply.apply(
            switchOutput = null,
            stillAvailable = { events += "available" },
            applyVolume = { events += "volume"; 3 },
            restoreVolume = { events += "restore:$it" },
            applyOtherLive = { events += "live" },
        )
        assertEquals(listOf("available", "volume", "live", "available"), events)
    }
}
