// SPDX-License-Identifier: MPL-2.0
package com.maskarauder.micdrop

import org.junit.Assert.*
import org.junit.Test

class MainUiStateTest {
    @Test fun connectionSummaryHidesWhileExpandedAndOtherSectionsKeepTheirs() {
        assertFalse(shouldShowSectionSummary("No saved connection. Scan a QR code or paste a pairing link.", expanded = true, hideWhenExpanded = true))
        assertTrue(shouldShowSectionSummary("No saved connection. Scan a QR code or paste a pairing link.", expanded = false, hideWhenExpanded = true))
        assertFalse(shouldShowSectionSummary("   ", expanded = false, hideWhenExpanded = true))

        assertTrue(shouldShowSectionSummary("Recovery window: 30 s · Connection and computer controls", expanded = true, hideWhenExpanded = false))
        assertTrue(shouldShowSectionSummary("MicDrop 0.1.0 · Reports and notices", expanded = true, hideWhenExpanded = false))
        assertTrue(shouldShowSectionSummary("MicDrop 0.1.0 · Reports and notices", expanded = false, hideWhenExpanded = false))
        assertFalse(shouldShowSectionSummary("", expanded = true, hideWhenExpanded = false))
    }

    @Test fun pairedConnectionAutoCollapsesUnlessRestoredOrUserToggled() {
        assertTrue(shouldAutoCollapseConnection(savedPaired = true, userToggledConnection = false, hasRestoredState = false))
        assertFalse(shouldAutoCollapseConnection(savedPaired = false, userToggledConnection = false, hasRestoredState = false))
        assertFalse(shouldAutoCollapseConnection(savedPaired = true, userToggledConnection = true, hasRestoredState = false))
        assertFalse(shouldAutoCollapseConnection(savedPaired = true, userToggledConnection = false, hasRestoredState = true))
    }

    @Test fun scanActionIsPrimaryOnlyWhenUnpairedAndEmpty() {
        assertTrue(shouldEmphasizeScanAction(savedAvailable = false, entered = ""))
        assertTrue(shouldEmphasizeScanAction(savedAvailable = false, entered = "   "))
        assertFalse(shouldEmphasizeScanAction(savedAvailable = true, entered = ""))
        assertFalse(shouldEmphasizeScanAction(savedAvailable = false, entered = "micdrop://pair/v1/example"))
    }

    @Test fun connectRequiresInvitationOrSavedConnectionWhenIdle() {
        assertFalse(canConnectFromIdle(idle = true, entered = "", savedAvailable = false, microphoneEnabled = false, microphoneReady = true))
        assertTrue(canConnectFromIdle(idle = true, entered = "", savedAvailable = true, microphoneEnabled = false, microphoneReady = true))
        assertTrue(canConnectFromIdle(idle = true, entered = "micdrop://pair/...", savedAvailable = false, microphoneEnabled = false, microphoneReady = false))
        assertFalse(canConnectFromIdle(idle = false, entered = "micdrop://pair/...", savedAvailable = true, microphoneEnabled = false, microphoneReady = true))

        assertFalse(canConnectFromIdle(idle = true, entered = "", savedAvailable = true, microphoneEnabled = true, microphoneReady = false))
        assertTrue(canConnectFromIdle(idle = true, entered = "", savedAvailable = true, microphoneEnabled = true, microphoneReady = true))
        assertTrue(canConnectFromIdle(idle = true, entered = "micdrop://pair/v1/example", savedAvailable = false, microphoneEnabled = true, microphoneReady = false))
    }

    @Test fun pausedStatusNamesReconnectOnlyWhileThatButtonIsOffered() {
        val paused = "Paused. Play reconnects to live audio."
        val acknowledged = "\nWindows acknowledged Stop."
        val hint = "Paused. Tap Reconnect here or Play in the media controls."
        assertEquals(paused, PAUSED_MESSAGE)
        assertEquals(hint, PAUSED_RECONNECT_STATUS)

        assertEquals(hint + acknowledged, pausedStatus(paused + acknowledged, reconnectOffered = true))
        assertEquals(hint, pausedStatus(paused, reconnectOffered = true))
        // Connect for a pasted invitation, Connecting…, Resume listen & talk, or a disabled button.
        assertEquals(paused + acknowledged, pausedStatus(paused + acknowledged, reconnectOffered = false))

        val interrupted = "Interrupted. Will resume when Android returns audio focus (up to 5 minutes)."
        assertEquals(interrupted, pausedStatus(interrupted, reconnectOffered = true))
        assertEquals("Stopped.", pausedStatus("Stopped.", reconnectOffered = true))
    }

    @Test fun aManualOrRestoredPauseUsesTheTextTheStatusRuleLooksFor() {
        val manual = SessionLifecycle()
        manual.begin("first", "host")
        manual.update("first", SessionPhase.PLAYING)
        assertTrue(manual.pause("first", false))
        assertEquals(PAUSED_MESSAGE, manual.view.message)

        val restored = SessionLifecycle()
        restored.restorePause("ticket")
        assertEquals(SessionPhase.PAUSED, restored.view.phase)
        assertEquals(PAUSED_MESSAGE, restored.view.message)
    }

    @Test fun failedSessionShowsTheActionWithoutTheReceiptOrDiagnostics() {
        val receipt = "\nWindows acknowledged Stop."
        val errors = listOf(HttpFailure(403), HttpFailure(423), java.net.ConnectException("private-url"))
        for (error in errors) {
            val described = ConnectionFailure.describe(ConnectionStage.PLAYBACK, error)
            val full = described + receipt
            val session = SessionLifecycle()
            assertTrue(session.begin("attempt", "host"))
            assertTrue(session.finish("attempt", full, failed = true, diagnostics = "Report only"))
            val view = session.view
            assertEquals(described, endedStatus(view, reconnectOffered = true))
            assertFalse(endedStatus(view, reconnectOffered = true).contains("private-url"))
            assertEquals(full, view.message)
            assertEquals("Report only", view.diagnostics)
            assertEquals(StatusTone.ATTENTION, statusTone(local = false, pendingConnect = false,
                pendingPermission = false, pairing = false, hasSession = false,
                phase = view.phase, idleMessage = null, failed = view.failureId != null))
        }
    }

    @Test fun failedDuplexNamesTheAvailableReconnectActionAndPreservesTheReport() {
        val described = ConnectionFailure.describe(ConnectionStage.OFFER, HttpFailure(423), StreamMode.DUPLEX.reconnectAction)
        val view = SessionView(SessionPhase.ENDED, described, failureId = "call")
        val shown = endedStatus(view, reconnectOffered = true)
        assertTrue(shown.contains("4-phone limit"))
        assertTrue(shown.contains("tap $RECONNECT_LABEL."))
        assertEquals(described, endedStatus(view, reconnectOffered = false))
        assertEquals(described, view.message)
    }

    @Test fun identityUpgradeKeepsTheFreshInvitationAction() {
        val upgrade = ConnectionFailure.describe(ConnectionStage.PAIRING, PairingKeyUpgradeRequired())
        val view = SessionView(SessionPhase.ENDED, upgrade, failureId = "call")
        assertEquals(upgrade, endedStatus(view, reconnectOffered = true))
        assertTrue(upgrade.endsWith("tap Connect."))
    }

    @Test fun ordinaryStopsAndOtherMessagesStayCompact() {
        val stopped = SessionView(SessionPhase.ENDED, "Stopped.\nWindows acknowledged Stop.")
        assertEquals("Stopped.", endedStatus(stopped, reconnectOffered = true))
        val other = stopped.copy(message = "Connection ended.\nReport only", failureId = "attempt")
        assertEquals("Connection ended.", endedStatus(other, reconnectOffered = true))
        assertEquals("Stopped.", endedStatus(other.copy(message = "Audio snapshot:\nReport only"), reconnectOffered = true))
        val message = ConnectionFailure.describe(ConnectionStage.OFFER, HttpFailure(403))
        assertEquals(message.substringBefore('\n'), endedStatus(stopped.copy(message = message), reconnectOffered = true))
    }

    @Test fun hostAudioNoticeReflectsActiveDirectionsOnly() {
        assertNull(hostAudioNotice(hostMuted = false, hostDeafened = false, playbackActive = true, microphoneActive = true))
        assertNull(hostAudioNotice(hostMuted = true, hostDeafened = false, playbackActive = true, microphoneActive = false))
        assertNull(hostAudioNotice(hostMuted = false, hostDeafened = true, playbackActive = false, microphoneActive = true))
        assertEquals("Muted by computer", hostAudioNotice(hostMuted = true, hostDeafened = false, playbackActive = true, microphoneActive = true))
        assertEquals("Deafened by computer", hostAudioNotice(hostMuted = false, hostDeafened = true, playbackActive = true, microphoneActive = false))
        assertEquals("Muted and deafened by computer", hostAudioNotice(hostMuted = true, hostDeafened = true, playbackActive = true, microphoneActive = true))
    }

    @Test fun statusToneDifferentiatesReadyConnectedAndAttention() {
        assertEquals(StatusTone.READY, statusTone(
            local = false, pendingConnect = false, pendingPermission = false, pairing = false,
            hasSession = false, phase = SessionPhase.IDLE, idleMessage = null))
        assertEquals(StatusTone.READY, statusTone(
            local = false, pendingConnect = false, pendingPermission = false, pairing = false,
            hasSession = false, phase = SessionPhase.ENDED, idleMessage = null))
        assertEquals(StatusTone.CONNECTED, statusTone(
            local = false, pendingConnect = false, pendingPermission = false, pairing = false,
            hasSession = true, phase = SessionPhase.PLAYING, idleMessage = null))
        assertEquals(StatusTone.ATTENTION, statusTone(
            local = false, pendingConnect = false, pendingPermission = false, pairing = false,
            hasSession = false, phase = SessionPhase.IDLE, idleMessage = "Connection failed."))
        assertEquals(StatusTone.ATTENTION, statusTone(
            local = false, pendingConnect = false, pendingPermission = false, pairing = false,
            hasSession = true, phase = SessionPhase.PLAYING, idleMessage = "Select another output."))
        assertEquals(StatusTone.READY, statusTone(
            local = true, pendingConnect = false, pendingPermission = false, pairing = false,
            hasSession = false, phase = SessionPhase.IDLE, idleMessage = "stale"))
        assertEquals(StatusTone.READY, statusTone(
            local = false, pendingConnect = true, pendingPermission = false, pairing = false,
            hasSession = false, phase = SessionPhase.IDLE, idleMessage = "stale"))
        assertEquals(StatusTone.READY, statusTone(
            local = false, pendingConnect = false, pendingPermission = true, pairing = false,
            hasSession = false, phase = SessionPhase.IDLE, idleMessage = "stale"))
        assertEquals(StatusTone.READY, statusTone(
            local = false, pendingConnect = false, pendingPermission = false, pairing = true,
            hasSession = false, phase = SessionPhase.IDLE, idleMessage = "stale"))
        assertEquals(StatusTone.READY, statusTone(
            local = false, pendingConnect = false, pendingPermission = false, pairing = false,
            hasSession = true, phase = SessionPhase.PAUSED, idleMessage = null))
    }
}
