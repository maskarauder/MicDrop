// SPDX-License-Identifier: MPL-2.0
package com.maskarauder.micdrop

// The activity switches between media and headset voice volume. Neither a
// redraw nor a delayed touch-up may redirect a gesture to the new stream.
internal class PlaybackVolume {
    data class Level(val stream: Int, val minimum: Int, val maximum: Int, val value: Int, val fixed: Boolean) {
        val valid get() = minimum >= 0 && value in minimum..maximum
        val adjustable get() = valid && !fixed && minimum < maximum
        fun sameScale(other: Level?) = other != null && stream == other.stream &&
            minimum == other.minimum && maximum == other.maximum
    }

    private var shown: Level? = null
    private var touching = false
    private var interrupted = false

    fun display(level: Level?, allowed: Boolean): Boolean {
        val next = level?.takeIf { allowed && it.adjustable }
        if (next == null || !next.sameScale(shown)) interruptTouch()
        shown = next
        return next != null
    }

    fun startTouch() {
        touching = true
        interrupted = shown == null
    }

    fun interruptTouch() { if (touching) interrupted = true }
    fun finishTouch() { touching = false; interrupted = false }

    // Keyboard and accessibility adjustments do not start a touch gesture.
    // Recheck the actual range before a write, even between UI refreshes.
    fun canSet(level: Level?, requested: Int): Boolean {
        if (level == null || !level.adjustable || !level.sameScale(shown)) {
            interruptTouch()
            return false
        }
        return !interrupted && requested in level.minimum..level.maximum
    }
}
