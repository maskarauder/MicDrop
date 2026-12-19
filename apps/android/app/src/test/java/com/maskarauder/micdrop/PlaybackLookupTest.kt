// SPDX-License-Identifier: MPL-2.0
package com.maskarauder.micdrop

import com.google.common.util.concurrent.SettableFuture
import org.junit.Assert.*
import org.junit.Test
import java.util.concurrent.Executor

class PlaybackLookupTest {
    private val lookup = PlaybackLookup()
    private val queue = ArrayDeque<Runnable>()
    private val executor = Executor { queue.addLast(it) }
    private val results = mutableListOf<String?>()

    private fun play() = SettableFuture.create<String>().also { future ->
        lookup.start(executor, { future }) { results.add(it) }
    }

    @Test fun pauseWinsEvenWhenTheSavedConnectionAlreadyLoaded() {
        val first = play()
        first.set("old")
        lookup.clear()
        assertFalse(first.cancel(false))
        queue.removeFirst().run()
        assertTrue(results.isEmpty())
    }

    @Test fun neitherResultFromAnEarlierPlayCanConsumeALaterPlay() {
        for (failed in listOf(false, true)) {
            results.clear()
            val first = play()
            if (failed) first.setException(IllegalStateException()) else first.set("old")
            lookup.clear()
            val next = play()
            queue.removeFirst().run()
            assertTrue(results.isEmpty())
            lookup.start(executor, { error("second lookup already pending") }) { fail() }
            next.set("new")
            queue.removeFirst().run()
            assertEquals(listOf("new"), results)
        }
    }

    @Test fun cancellationIsSilentAndOnlyACurrentFailureIsReported() {
        play().cancel(false)
        queue.removeFirst().run()
        assertTrue(results.isEmpty())
        play().setException(IllegalStateException())
        queue.removeFirst().run()
        assertEquals(listOf<String?>(null), results)
        play().set("retry")
        queue.removeFirst().run()
        assertEquals(listOf(null, "retry"), results)
    }
}
