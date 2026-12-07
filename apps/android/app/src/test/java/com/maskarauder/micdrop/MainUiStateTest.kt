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
