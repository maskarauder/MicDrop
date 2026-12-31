package com.maskarauder.micdrop

import org.junit.Assert.*
import org.junit.Test
import java.io.File
import java.nio.file.Files

class StopReportJournalTest {
    @Test fun stopReceiptSurvivesAnInterruptedCleanupAndARejectedDiagnosticUpload() {
        val rejected = "Windows terminal diagnostics: rejected; retained in Android copy report"
        for (success in listOf(true, false)) {
            val records = mutableListOf<String>()
            val journal = StopReportJournal("synthetic") { records.add(it) }
            fun save(ack: Boolean?) = journal.terminalSnapshot(rejected, true, false, ack)
            save(null)
            journal.checkpoint("windows_stop")
            assertTrue(records.last().contains("Windows Stop: unknown"))
            val expected = if (success) "Windows Stop: acknowledged" else "Windows Stop: not confirmed"
            val result = SessionShutdown.complete({
                if (!success) throw java.io.IOException("private response text")
                true
            }, { confirmed ->
                save(confirmed)
                journal.checkpoint("peer_dispose")
                assertTrue(records.last().contains(expected))
                assertTrue(records.last().contains("Worker cleanup: not confirmed complete"))
            })
            assertEquals(success, result)
            save(result)
            journal.completed()
            assertEquals(listOf(expected), journal.text().lines().filter { it.startsWith("Windows Stop:") })
            assertTrue(records.last().contains(rejected))
            assertFalse(records.last().contains("private response text"))
            assertEquals(journal.text(), records.last())
        }
    }

    @Test fun pendingOffersAndSkippedRequestsAreNotAcknowledgedSessionStops() {
        val journal = StopReportJournal("synthetic") {}
        journal.snapshot("Measurements")
        assertFalse(journal.text().contains("Windows Stop:"))
        journal.terminalSnapshot("Measurements", false, false, false)
        assertTrue(journal.text().contains("Windows Stop: not sent (no session token)"))
        journal.terminalSnapshot("Measurements", false, true, false)
        assertTrue(journal.text().contains("Windows Stop: pending offer cancellation not confirmed"))
        journal.terminalSnapshot("x".repeat(50 * 1024), false, true, true)
        assertTrue(journal.text().contains("Windows Stop: pending offer cancelled"))
        assertFalse(journal.text().contains("Windows Stop: acknowledged"))
        assertEquals(48 * 1024, journal.text().substringAfter("\n\n").length)
    }

    @Test fun desktopOverridesFollowTheActiveAudioDirections() {
        fun notices(mode: StreamMode, output: Boolean = true, muted: Boolean = true, deafened: Boolean = true) =
            streamReportText("measurements", mode, output, muted, deafened, "signaling")
                .lines().filter { it.endsWith("by computer") }

        assertEquals(listOf("Deafened by computer"), notices(StreamMode.PLAYBACK))
        assertEquals(listOf("Muted by computer"), notices(StreamMode.MICROPHONE, output = false))
        assertEquals(listOf("Muted and deafened by computer"), notices(StreamMode.DUPLEX))
        assertEquals(listOf("Muted by computer"), notices(StreamMode.DUPLEX, output = false))
        assertTrue(notices(StreamMode.PLAYBACK, output = false).isEmpty())
        assertTrue(notices(StreamMode.PLAYBACK, deafened = false).isEmpty())
        assertTrue(notices(StreamMode.MICROPHONE, muted = false).isEmpty())
    }

    @Test fun stopCanRefreshOverridesAndSignalingWithoutAnotherStatsSample() {
        val measurements = "Host microphone gate: muted\nMuted capture option: true · Capture retained while muted: true"
        val preferences = ConnectionPreferences()
        val settings = preferences.text(preferences.negotiated(false, 0, 0, 0, 0))
        val journal = StopReportJournal("duplex") {}
        fun report(muted: Boolean, deafened: Boolean, route: String) = streamReportText(
            measurements, StreamMode.DUPLEX, true, muted, deafened, "LAN signaling route: $route\n$settings")

        journal.snapshot(report(true, true, "initial"))
        assertTrue(journal.text().contains("Muted and deafened by computer"))
        journal.snapshot(report(false, true, "changed"))
        assertEquals(listOf("Deafened by computer"), journal.text().lines().filter { it.endsWith("by computer") })
        journal.snapshot(report(false, false, "last"))
        journal.completed()
        val final = journal.text()
        assertFalse(final.contains("by computer"))
        assertTrue(final.contains(measurements))
        assertEquals(listOf("LAN signaling route: last"), final.lines().filter { it.startsWith("LAN signaling route:") })
        for (line in settings.lines()) assertEquals(1, final.lines().count { it == line })
    }

    @Test fun aLateOutputSwitchUpdatesTheSettingButRetainsTheLastMeasurement() {
        val text = streamReportText("Desktop playback: running", StreamMode.DUPLEX, outputEnabled = false,
            hostMuted = true, hostDeafened = true, signaling = "signaling")
        assertEquals(listOf("Desktop playback: running", "App audio output: silenced", "Muted by computer", "signaling"),
            text.lines())
        val early = streamReportText("Media recovery: not negotiated", StreamMode.PLAYBACK, true,
            false, false, "signaling", hasAudioSnapshot = false)
        assertFalse(early.contains("App audio output:"))
    }

    @Test fun stopAfterAChangeKeepsSampledOutputSeparateFromTheUnverifiedRequest() {
        val route = OutputRouteChange(OutputSelection(OutputKind.BLUETOOTH))
        assertTrue(route.recoverBluetooth(route.ticket, 1_000))
        val earlier = listOf(OutputPause.SELECTED_BLUETOOTH.detail,
            "App output selection: Bluetooth media output · restoring selected output",
            "Selected output identity: original port only · Nearby devices permission: granted")
        val snapshot = (listOf("Desktop playback: running") + earlier + listOf(
            "Output recovery: playout recreations requested=0", "System Bluetooth route: original route identified",
            "System Bluetooth media routes visible: 3 (does not establish microphone support)")).joinToString("\n")
        assertTrue(route.request(OutputSelection(OutputKind.PHONE)))
        assertTrue(route.pending)
        route.stop() // Clears pending without verifying the new choice.
        val latest = "Output recovery: playout recreations requested=1"
        val expected = listOf("Desktop playback: running") + earlier.map { "At last sample: $it" } +
            listOf("Output requested at stop: phone speaker", latest)
        val text = terminalOutputText(snapshot, route.selection.kind, latest)
        assertEquals(expected, text.lines())
        assertEquals(text, terminalOutputText(text, route.selection.kind, latest))
        val early = terminalOutputText("", OutputKind.DEFAULT, latest)
        assertFalse(early.contains("At last sample:"))
        assertTrue(early.contains("Output requested at stop: Android media output"))
    }

    @Test fun bluetoothVisibilityIsReplacedAlongWithTheRestOfTheRouteAtStop() {
        fun recovery(count: Int) = "Output recovery: playout recreations requested=0\n" +
            "System Bluetooth route: identity unavailable\n" +
            "System Bluetooth media routes visible: $count (does not establish microphone support)"
        val text = terminalOutputText("Measurements\n" + recovery(2), OutputKind.LE, recovery(1))
        assertEquals(listOf("System Bluetooth media routes visible: 1 (does not establish microphone support)"),
            text.lines().filter { it.startsWith("System Bluetooth media routes visible:") })
        assertTrue(text.endsWith(recovery(1)))
    }

    @Test fun nativeFailureLeavesTheLastPreCleanupCheckpointReadableAfterRecreation() {
        val directory = Files.createTempDirectory("synthetic-stop-report").toFile()
        val file = File(directory, "report")
        try {
            val journal = StopReportJournal("synthetic microphone session") { file.writeText(it) }
            journal.snapshot("terminal diagnostics collected")
            journal.checkpoint("windows_stop")
            journal.checkpoint("peer_dispose")
            try { throw AssertionError("synthetic native boundary") } catch (_: AssertionError) { }
            val recovered = file.readText() // A new reader, with no in-memory report.
            assertTrue(recovered.contains("terminal diagnostics collected"))
            assertTrue(recovered.contains("Last recorded session step: peer_dispose"))
            assertTrue(recovered.contains("Worker cleanup: not confirmed complete"))
            assertFalse(recovered.contains("worker_complete"))
        } finally { directory.deleteRecursively() }
    }

    @Test fun completionIsExplicitAndPersistenceFailureCannotBlockCleanup() {
        val records = mutableListOf<String>()
        val journal = StopReportJournal("synthetic") {
            records.add(it)
            throw java.io.IOException("synthetic full disk")
        }
        journal.snapshot("status"); journal.checkpoint("factory_dispose"); journal.completed()
        assertTrue(journal.text().contains("Worker cleanup: completed"))
        assertTrue(records[1].contains("not confirmed complete"))
        assertTrue(records.last().contains("worker_complete"))
    }
}
