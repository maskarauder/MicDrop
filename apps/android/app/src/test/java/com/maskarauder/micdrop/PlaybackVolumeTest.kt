// SPDX-License-Identifier: MPL-2.0
package com.maskarauder.micdrop

import org.junit.Assert.*
import org.junit.Test

class PlaybackVolumeTest {
    private val voice = PlaybackVolume.Level(0, 1, 5, 3, false)
    private val media = PlaybackVolume.Level(3, 0, 15, 6, false)

    @Test fun changingStreamOrScaleCancelsTheWholeDragEvenWhenItSwitchesBack() {
        for (changed in listOf(media, voice.copy(stream = 3), voice.copy(maximum = 8), voice.copy(minimum = 0))) {
            val slider = PlaybackVolume()
            assertTrue(slider.display(voice, true))
            slider.startTouch()
            assertTrue(slider.canSet(voice, 4))
            assertTrue(slider.display(changed, true))
            assertFalse(slider.canSet(changed, 4))
            slider.display(voice, true)
            assertFalse(slider.canSet(voice, 4))
            slider.finishTouch()
            assertTrue(slider.canSet(voice, 4)) // keyboard or accessibility
        }
    }

    @Test fun disabledOrUnavailableReadCannotReopenAnOldGesture() {
        for (level in listOf(null, voice.copy(value = 0), voice.copy(value = 6),
                voice.copy(maximum = 0), voice.copy(fixed = true), voice.copy(minimum = 3, maximum = 3))) {
            val slider = PlaybackVolume()
            slider.display(voice, true)
            slider.startTouch()
            assertFalse(slider.canSet(level, 3))
            assertFalse(slider.display(level, true))
            assertTrue(slider.display(voice, true))
            assertFalse(slider.canSet(voice, 3))
            slider.finishTouch()
            assertTrue(slider.canSet(voice, 3))
        }
    }

    @Test fun aReadBetweenDrawsMustMatchTheDisplayedControls() {
        val slider = PlaybackVolume()
        assertFalse(slider.canSet(media, 5))
        slider.display(media, true)
        assertFalse(slider.canSet(voice, 5))
        assertFalse(slider.canSet(media.copy(maximum = 10), 5))
        assertFalse(slider.canSet(media.copy(fixed = true), 5))
        assertFalse(slider.canSet(media, -1))
        assertFalse(slider.canSet(media, 16))
        assertTrue(slider.canSet(media, 0))
        assertTrue(slider.canSet(media, 15))
        slider.startTouch()
        slider.display(media.copy(value = 8), true)
        assertTrue(slider.canSet(media, 4))
        slider.display(media, false)
        assertFalse(slider.canSet(media, 4))
        slider.display(media, true)
        assertFalse(slider.canSet(media, 4))
        slider.finishTouch()
        slider.startTouch()
        assertTrue(slider.canSet(media, 4))
        slider.interruptTouch()
        assertFalse(slider.canSet(media, 4))
    }
}
