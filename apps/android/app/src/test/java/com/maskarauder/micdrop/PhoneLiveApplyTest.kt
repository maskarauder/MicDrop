package com.maskarauder.micdrop

import org.junit.Assert.*
import org.junit.Test

class PhoneLiveApplyTest {
    @Test fun playbackMayUseUpTheLastMillisecondBeforeUnmute() {
        val recovery = LanRecovery(false)
        recovery.observe(false, 0)
        for (delay in listOf(0L, 1L, 2L)) {
            val events = mutableListOf<String>()
            var now = 9999L
            val binding = PhoneControlBinding(
                current = { PhoneLiveSettings(3, outputEnabled = false, microphoneMuted = true) },
                apply = { changes ->
                    if ("live.output_enabled" in changes) { events += "playback"; now += delay }
                    if ("live.microphone_muted" in changes) events += "unmute"
                },
                changed = {},
            )
            val changes = mapOf("live.microphone_muted" to false, "live.output_enabled" to true)
            fun requireSession(): PhoneLiveSettings {
                check(!recovery.expired(now))
                return checkNotNull(binding.current())
            }
            val command = {
                PhoneLiveApply.apply(
                    switchOutput = null, stillAvailable = { requireSession() },
                    applyVolume = { 3 }, restoreVolume = { events += "restore:$it" },
                    applyOtherLive = { binding.applyToggles(changes, ::requireSession) },
                )
            }
            if (delay == 0L) {
                command()
                assertEquals(listOf("playback", "unmute"), events)
            } else {
                assertThrows(IllegalStateException::class.java) { command() }
                assertEquals(listOf("playback", "restore:3"), events)
            }
        }
    }

    @Test fun unavailableMuteRejectsBothTogglesBeforePlaybackOrOnlyTheRemainingEdit() {
        for (initiallyAvailable in listOf(false, true)) {
            var available = initiallyAvailable
            val applied = mutableListOf<String>()
            val binding = PhoneControlBinding(
                current = { PhoneLiveSettings(3, outputEnabled = false, microphoneMuted = true.takeIf { available }) },
                apply = { applied.addAll(it.keys); available = false },
                changed = {},
            )
            val changes = mapOf("live.microphone_muted" to false, "live.output_enabled" to true)
            assertThrows(IllegalStateException::class.java) {
                binding.applyToggles(changes) { checkNotNull(binding.current()) }
            }
            assertEquals(if (initiallyAvailable) listOf("live.output_enabled") else emptyList<String>(), applied)
        }
    }

    @Test fun aVolumeServiceFailureAfterTheWriteRestoresOnlyTheRequestedLevel() {
        for (failSetter in listOf(false, true)) {
            var level = 3
            var failOnce = true
            val writes = mutableListOf<Int>()
            val failure = IllegalStateException("audio service unavailable")
            val change = PhoneVolumeChange(8, { 0..15 }, {
                if (!failSetter && level == 8 && failOnce) { failOnce = false; throw failure }
                level
            }, {
                writes += it
                level = it
                if (failSetter && failOnce) { failOnce = false; throw failure }
            })
            assertSame(failure, assertThrows(IllegalStateException::class.java) {
                PhoneLiveApply.apply(null, {}, { change.apply {} }, change::restore, { fail("live edit applied") })
            })
            assertEquals(listOf(8, 3), writes)
            assertEquals(3, level)
        }
    }

    @Test fun aLocalVolumeChangeOrNewRangeTakesPriorityOverRollback() {
        for (newRange in listOf(false, true)) {
            var level = 3
            var range = 0..15
            val writes = mutableListOf<Int>()
            val change = PhoneVolumeChange(8, { range }, { level }, { writes += it; level = it })
            assertThrows(IllegalStateException::class.java) {
                PhoneLiveApply.apply(null, {}, { change.apply {} }, change::restore, {
                    if (newRange) range = 1..10 else level = 6
                    error("session ended")
                })
            }
            assertEquals(listOf(8), writes)
            assertEquals(if (newRange) 8 else 6, level)
        }
    }

    @Test fun aReadbackFailureDoesNotCauseABlindWriteOrHideTheFirstError() {
        for (canReadAgain in listOf(false, true)) {
            val writes = mutableListOf<Int>()
            val failure = IllegalStateException("readback failed")
            var reads = 0
            val change = PhoneVolumeChange(8, { 0..15 }, {
                when (++reads) {
                    1 -> 3
                    2 -> throw failure
                    else -> if (canReadAgain) 8 else error("still unavailable")
                }
            }, {
                writes += it
                if (it == 3) throw SecurityException("restore refused")
            })
            assertSame(failure, assertThrows(IllegalStateException::class.java) { change.apply {} })
            assertEquals(if (canReadAgain) listOf(8, 3) else listOf(8), writes)
        }
    }

    @Test fun outOfRangeLevelsAreRejectedBeforeAnyWrite() {
        for ((current, requested) in listOf(0 to 3, 3 to 8)) {
            val change = PhoneVolumeChange(requested, { 1..5 }, { current }, { fail("unexpected write") })
            assertThrows(IllegalStateException::class.java) { change.apply {} }
        }
    }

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
        assertEquals(listOf("output", "available", "volume", "available", "live", "available"), events)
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

    @Test fun expiryDuringVolumeChangeRestoresVolumeWithoutApplyingOtherLiveKeys() {
        val recovery = LanRecovery(false)
        recovery.observe(false, 0)
        var now = 9999L
        val events = mutableListOf<String>()
        assertThrows(IllegalStateException::class.java) {
            PhoneLiveApply.apply(
                switchOutput = null,
                stillAvailable = { check(!recovery.expired(now)) },
                applyVolume = { events += "volume"; now++; 3 },
                restoreVolume = { events += "restore:$it" },
                applyOtherLive = { events += "live" },
            )
        }
        assertEquals(listOf("volume", "restore:3"), events)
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
        assertEquals(listOf("output", "available", "volume", "available", "live", "restore:3"), events)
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
        assertEquals(listOf("output", "available", "volume", "available", "live", "available", "restore:3"), events)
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
        assertEquals(listOf("available", "volume", "available", "live", "available"), events)
    }
}
