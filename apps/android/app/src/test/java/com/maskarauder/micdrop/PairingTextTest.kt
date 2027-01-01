package com.maskarauder.micdrop

import java.io.File
import javax.xml.parsers.DocumentBuilderFactory
import org.junit.Assert.*
import org.junit.Test
import org.w3c.dom.Element

class PairingTextTest {
    // Gradle runs unit tests in the module directory; the second path covers apps/android.
    private fun file(path: String) = requireNotNull(listOf(path, "app/$path").map(::File).firstOrNull { it.exists() }) { path }

    private fun resources(suffix: String = ""): Map<String, String> {
        val strings = DocumentBuilderFactory.newInstance().newDocumentBuilder()
            .parse(file("src/main/res/values$suffix/strings.xml")).getElementsByTagName("string")
        return (0 until strings.length).map { strings.item(it) as Element }.associate { it.getAttribute("name") to it.textContent }
    }

    private val consoleWording = listOf("console", "Enter pair", "enter: approve", "use devices")
        .map { Regex("\\b$it\\b", RegexOption.IGNORE_CASE) }

    @Test fun firstPairingRecoveryDoesNotAskForAReportThatCannotBeCopied() {
        val screen = StreamReportCopies().Selection(null)
        for ((suffix, report) in listOf("" to "report", "-es" to "informe", "-de" to "Bericht", "-ja" to "レポート")) {
            val strings = resources(suffix)
            for (key in listOf("pairing_request_rejected", "pairing_check_network", "failure_busy_session_no_action",
                "failure_ended_link_no_action", "failure_http_other_no_action")) {
                val detail = strings.getValue(key) + "\n" + strings.getValue("pairing_not_saved")
                val failure = SavedConnectionView.unpaired().failedPairing(7, detail)
                val panel = screen.panel(failure.pairingFailure?.detail, null, null)
                assertFalse(panel.canCopy)
                assertFalse(panel.details, panel.details.contains(report, ignoreCase = true))
                assertFalse(panel.details, panel.details.contains(strings.getValue("reconnect"), ignoreCase = true))
            }
        }
    }

    @Test fun cameraFallbackGivesAPrivatePathToConnectWithoutScanningAgain() {
        val instructions = resources().getValue("scan_paste_steps")
        for (step in listOf("Copy pairing link", "privately", "paste", "tap Connect", "request IDs match")) {
            assertTrue(instructions, instructions.contains(step))
        }
    }

    @Test fun pairingInstructionsUseTheDesktopAppsPhonesPage() {
        val strings = resources()
        assertEquals("Scan the code from Phones → Pair a phone on your computer. Use Back to paste a link.",
            strings["scan_prompt"])
        assertEquals("That pairing invitation expired. In the desktop app, open Phones → Pair a phone for a new one.",
            strings["pairing_invitation_expired"])
        assertEquals("Pairing ended, was rejected, or another phone is pending. In the desktop app, open Phones → Pair a phone for a new invitation.",
            strings["pairing_window_ended"])
        assertEquals("Pairing was not saved. Your computer may already have approved this phone; retry the same invitation while it is valid, or select Pair a phone in the desktop app for a new one.",
            strings["pairing_not_saved"])
        assertEquals("Pairing cancelled. To undo an approval, open Phones → Remove phone on the computer that showed the pairing request.",
            strings["pairing_cancelled"])
        assertEquals("Saved connection and phone identity forgotten. Your computer may still list this phone; remove it in the desktop app under Phones → Remove phone.",
            strings["connection_forgotten"])
        assertEquals("Waiting for approval on your computer.\nRequest ID: 0123456789ab\nIn the desktop app, open Phones, check that this request ID matches, then select Approve.",
            PairingClient.pendingText("0123456789ab"))
        assertEquals("On your computer, open Phones → Pair a phone. Scan here and tap Connect. Approve only if the request IDs match.",
            strings["connection_help"])
        assertEquals("Need the free desktop app? maskarauder.com/micdrop", strings["desktop_app_link"])
        assertEquals("Scan a pairing QR code or paste a link first.", strings["invitation_required"])
    }

    @Test fun findingAnUnknownComputerStillRequiresApprovalWithMatchingIds() {
        val message = resources().getValue("discovery_pair_first")
        assertTrue(message.contains("does not pair it automatically"))
        assertTrue(message.contains("Phones → Pair a phone"))
        assertTrue(message.contains("Approve only if the request IDs match"))
    }

    @Test fun noShippedPairingTextSendsUsersToTheConsole() {
        val texts = resources().values + PairingClient.pendingText("0123456789ab") +
            listOf(401, 403, 409, 410).map { ConnectionFailure.describe(ConnectionStage.PAIRING, HttpFailure(it)) }
        for (text in texts) for (wording in consoleWording) assertFalse(text, wording.containsMatchIn(text))
    }

    @Test fun shippedSourcesNoLongerQuoteConsolePairingCommands() {
        // Non-pairing failures may still mention the console, so sources are checked only for its pairing commands.
        for (source in listOf("src/main/java", "src/debug/java").flatMap { path -> file(path).walk().filter { it.extension == "kt" }.toList() }) {
            val text = source.readText()
            for (wording in consoleWording.drop(1)) assertFalse(source.name, wording.containsMatchIn(text))
        }
    }
}
