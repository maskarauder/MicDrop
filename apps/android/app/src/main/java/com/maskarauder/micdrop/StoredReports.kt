package com.maskarauder.micdrop

import android.content.Context
import android.util.AtomicFile
import java.io.File
import java.io.InputStream

// A journal save can fail after Stop, leaving the previous report on disk.
// Publish only the same bounded bytes as the journal, never the displayed
// diagnostics (which include local controls). The journal has one writer.
internal class StreamReportCopies {
    private class Snapshot(val revision: Long, val text: String?)
    @Volatile private var current = Snapshot(0, null)

    fun save(text: String, persist: (ByteArray) -> Unit) {
        val bytes = boundedUTF8(text)
        current = Snapshot(current.revision + 1, clean(bytes))
        persist(bytes)
    }

    private fun clean(bytes: ByteArray) = bytes.toString(Charsets.UTF_8).takeIf { it.isNotBlank() }

    private fun boundedUTF8(text: String): ByteArray {
        val bytes = text.toByteArray(Charsets.UTF_8)
        var end = StoredReports.LIMIT
        if (bytes.size <= end) return bytes
        // If the first excluded byte continues a scalar, also drop its incomplete prefix.
        while (end > 0 && (bytes[end].toInt() and 0xC0) == 0x80) end--
        return bytes.copyOf(end)
    }

    data class Panel(val details: String, val canCopy: Boolean, val localTest: Boolean)

    // Screen-local selection. Connect and a local test supersede the old
    // report until the next journal write, even if stale UI callbacks arrive.
    inner class Selection(saved: String?) {
        private var revision = 0L
        private var showSelected = false
        // Older files can end in a partial UTF-8 character, which expands on decode.
        private var local = saved?.let { clean(boundedUTF8(it)) }
        private fun selected(snapshot: Snapshot) = if (snapshot.revision == revision) local else snapshot.text
        val text: String? get() = selected(current)

        fun reset(localTest: Boolean = false) {
            revision = current.revision
            showSelected = localTest
            local = null
        }

        fun probe(report: String) { local = clean(boundedUTF8(report)) }

        // Rebinding after a local test can replay either service's previous
        // Stop. Use the same selection as Copy until Connect resets it. A
        // stream's control history remains on screen only.
        fun panel(idleMessage: String?, endedMessage: String?, stream: String?): Panel {
            // Use one journal revision for the text, button label and enabled state.
            val snapshot = current
            val report = selected(snapshot)
            val details = if (showSelected) listOfNotNull(idleMessage, report)
                else listOfNotNull(idleMessage, endedMessage, stream)
            return Panel(details.distinct().joinToString("\n\n"), report != null,
                showSelected && snapshot.revision == revision)
        }
    }
}

// One bounded stream report and one Java crash record, private and excluded
// from backup. Neither is uploaded or used as a media/consent resume ticket.
internal object StoredReports {
    const val LIMIT = 96 * 1024
    private const val STREAM = "last-stream-report.txt"
    private const val JAVA_CRASH = "last-java-crash.txt"
    val copies = StreamReportCopies()

    @Synchronized fun saveStream(context: Context, text: String) =
        copies.save(text) { bytes -> write(context, STREAM, bytes) }
    @Synchronized fun stream(context: Context): String? = read(context, STREAM)
    @Synchronized fun saveJavaCrash(context: Context, text: String) =
        write(context, JAVA_CRASH, text.toByteArray(Charsets.UTF_8).let { if (it.size > LIMIT) it.copyOf(LIMIT) else it })
    @Synchronized fun javaCrash(context: Context): String? = read(context, JAVA_CRASH)

    private fun file(context: Context, name: String) = AtomicFile(File(context.noBackupFilesDir, name))
    private fun write(context: Context, name: String, bytes: ByteArray) {
        val target = file(context, name)
        val output = target.startWrite()
        try {
            output.write(bytes)
            target.finishWrite(output)
        } catch (error: Throwable) { target.failWrite(output); throw error }
    }
    private fun read(context: Context, name: String): String? = runCatching {
        file(context, name).openRead().use { readBounded(it, LIMIT).toString(Charsets.UTF_8) }.takeIf { it.isNotBlank() }
    }.getOrNull()

    fun readBounded(input: InputStream, limit: Int): ByteArray {
        val output = java.io.ByteArrayOutputStream()
        val buffer = ByteArray(4096)
        while (true) {
            val count = input.read(buffer)
            if (count < 0) break
            require(output.size() <= limit - count)
            output.write(buffer, 0, count)
        }
        return output.toByteArray()
    }
}
