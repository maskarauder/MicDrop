// SPDX-License-Identifier: MPL-2.0
package com.maskarauder.micdrop

import java.io.IOException
import org.junit.Assert.*
import org.junit.Test

class StreamReportCopyTest {
    @Test fun failedTerminalSaveSupersedesPeriodicReportEvenAfterActivityRecreation() {
        val copies = StreamReportCopies()
        var saved: String? = null
        var fail = false
        val journal = StopReportJournal("synthetic") { text ->
            copies.save(text) {
                if (fail) throw IOException("synthetic storage unavailable")
                saved = it.decodeToString()
            }
        }
        journal.snapshot("periodic")
        val screen = copies.Selection(saved)
        assertEquals(saved, screen.text)
        fail = true
        journal.snapshot("terminal")
        journal.completed()
        assertTrue(saved!!.contains("periodic"))
        assertEquals(journal.text(), screen.text)
        assertEquals(journal.text(), copies.Selection(saved).text)
        assertEquals(saved, StreamReportCopies().Selection(saved).text) // cold launch
        fail = false
        journal.snapshot("next write succeeds")
        assertEquals(journal.text(), screen.text)
        assertEquals(saved, screen.text)
    }

    @Test fun localProbeAndConnectClearStaleCopiesUntilAnotherJournalWrite() {
        val copies = StreamReportCopies()
        val screen = copies.Selection("last saved")
        assertEquals("last saved", screen.text)
        screen.reset()
        assertNull(screen.text)
        screen.probe("local test")
        assertEquals("local test", screen.text)
        screen.reset()
        assertNull(screen.text)
        copies.save("playing") {}
        assertEquals("playing", screen.text)
        assertEquals("playing", copies.Selection(null).text)
        copies.save("stopped") {}
        screen.probe("late probe")
        assertEquals("stopped", screen.text)
        screen.reset()
        assertNull(screen.text)
        copies.save("stopped") {} // same text, new journal write
        assertEquals("stopped", screen.text)
        copies.save("  ") {}
        assertNull(screen.text)
    }

    @Test fun clipboardAndDiskHaveTheSameByteCapWithoutPartialScalars() {
        val copies = StreamReportCopies()
        val limit = StoredReports.LIMIT
        for (width in 1..4) {
            val prefix = "x".repeat(limit - width)
            val text = prefix + "🌐more"
            val expected = if (width == 4) prefix + "🌐" else prefix
            val screen = copies.Selection(text)
            screen.reset()
            screen.probe(text)
            assertEquals(expected, screen.text)
            copies.save(text) { bytes -> assertArrayEquals(expected.encodeToByteArray(), bytes) }
            assertEquals(expected, screen.text)
        }
        val oldFile = ("x".repeat(limit - 1) + "🌐").encodeToByteArray().copyOf(limit)
        assertEquals("x".repeat(limit - 1), StreamReportCopies().Selection(oldFile.decodeToString()).text)
    }
}
