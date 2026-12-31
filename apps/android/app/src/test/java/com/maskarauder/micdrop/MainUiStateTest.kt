// SPDX-License-Identifier: MPL-2.0
package com.maskarauder.micdrop

import org.junit.Assert.*
import org.junit.Test

class MainUiStateTest {
    @Test fun microphoneInventoryRetryRequiresAnEnabledPicker() {
        assertEquals(R.string.microphone_inputs_retry, microphoneInputNotice(null, canChoose = true))
        assertEquals(R.string.microphone_inputs_unknown, microphoneInputNotice(null, canChoose = false))
        val phone = MicrophoneChoice(MicrophoneSelection(), "Phone")
        val le = MicrophoneChoice(MicrophoneSelection(kind = MicrophoneKind.LE), "Headset")
        for (canChoose in listOf(true, false)) {
            assertNull(microphoneInputNotice(emptyList(), canChoose))
            assertNull(microphoneInputNotice(listOf(phone), canChoose))
            assertEquals(R.string.microphone_le_available, microphoneInputNotice(listOf(phone, le), canChoose))
        }
    }

    @Test fun aConnectWarningForTheMicrophoneNeedsItsReturnOrAChangeToListening() {
        val reselect = "Choose your microphone input again before connecting."
        assertFalse(inputWarningResolved(true, StreamMode.PLAYBACK, true, MicrophonePermissions.DENIED, reselect))
        for (message in listOf(MicrophoneRouteProblem.UNAVAILABLE.detail, reselect)) {
            for (mode in StreamMode.entries) {
                assertFalse(inputWarningResolved(false, mode, true, message, reselect))
                assertFalse(inputWarningResolved(false, mode, false, message, reselect))
                assertEquals(mode == StreamMode.PLAYBACK, inputWarningResolved(true, mode, false, message, reselect))
                assertTrue(inputWarningResolved(true, mode, true, message, reselect))
            }
        }
    }

    @Test fun leInputProfileHelpRequiresAMicrophoneOnlySession() {
        val active = MicrophoneView(SessionView(SessionPhase.PLAYING, outputEnabled = false),
            muted = false, mode = StreamMode.MICROPHONE, input = MicrophoneSelection(kind = MicrophoneKind.LE))
        assertTrue(active.leMicOnly)
        assertTrue(active.copy(muted = true, input = active.input.copy(leStereo = false)).leMicOnly)
        assertFalse(active.copy(mode = StreamMode.DUPLEX).leMicOnly)
        assertFalse(active.copy(input = MicrophoneSelection(kind = MicrophoneKind.SCO)).leMicOnly)
        assertFalse(active.copy(session = SessionView(SessionPhase.ENDED)).leMicOnly)
        assertFalse(active.copy(session = SessionView()).leMicOnly)
    }

    @Test fun onlyTheOutputBlockingConnectCanRecoverOnRefresh() {
        val input = MicrophoneKind.BUILT_IN
        val listening = AudioPreferences()
        val silent = listening.copy(outputEnabled = false)
        val micOnly = silent.copy(microphoneEnabled = true)
        val duplex = listening.copy(microphoneEnabled = true)
        assertFalse(outputWarningResolved(true, listening.connectionMode, input, outputReady = false))
        assertTrue(outputWarningResolved(true, listening.connectionMode, input, outputReady = true))
        assertFalse(outputWarningResolved(true, silent.connectionMode, input, outputReady = false))
        assertTrue(outputWarningResolved(true, micOnly.connectionMode, input, outputReady = false))
        assertFalse(outputWarningResolved(true, duplex.connectionMode, input, outputReady = false))
        assertTrue(outputWarningResolved(true, duplex.connectionMode, MicrophoneKind.SCO, outputReady = false))
        for (mode in StreamMode.entries) {
            assertFalse(outputWarningResolved(false, mode, input, outputReady = true))
        }
    }

    @Test fun echoAdviceFollowsTheActiveModeBeforeTheNextConnectionPreference() {
        val micOnly = AudioPreferences(microphoneEnabled = true, outputEnabled = false, echoCancellation = true)
        val duplex = micOnly.copy(outputEnabled = true)
        for (input in listOf(MicrophoneKind.BUILT_IN, MicrophoneKind.WIRED, MicrophoneKind.USB)) {
            assertTrue(needsMicOnlyEchoHelp(null, micOnly, input))
            assertFalse(needsMicOnlyEchoHelp(null, duplex, input))
            assertTrue(needsMicOnlyEchoHelp(StreamMode.MICROPHONE, duplex, input))
            assertFalse(needsMicOnlyEchoHelp(StreamMode.DUPLEX, micOnly, input))
            assertFalse(needsMicOnlyEchoHelp(StreamMode.PLAYBACK, micOnly, input))
        }
        for (input in listOf(MicrophoneKind.SCO, MicrophoneKind.LE)) {
            assertFalse(needsMicOnlyEchoHelp(null, micOnly, input))
            assertFalse(needsMicOnlyEchoHelp(StreamMode.MICROPHONE, duplex, input))
        }
    }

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

    @Test fun desktopPageCannotInterruptAConnectionChoice() {
        val ready = ScannedInvitation("example", "192.168.1.50", 9844, 2_000_000_000L)
        val empty = DiscoveryView()
        assertTrue(canOpenDesktopPage(true, "", null, empty))
        assertFalse(canOpenDesktopPage(false, "", null, empty))
        assertFalse(canOpenDesktopPage(true, "typed", null, empty))
        assertFalse(canOpenDesktopPage(true, "", ready, empty))
        ready.refresh(2_000_000_000_000L)
        assertTrue(ready.expired)
        assertFalse(canOpenDesktopPage(true, "", ready, empty))
        assertFalse(canOpenDesktopPage(true, "", null, DiscoveryView(searching = true)))
        val host = DiscoveredHost("192.168.1.50", 9844, "ab".repeat(32))
        assertFalse(canOpenDesktopPage(true, "", null, DiscoveryView(hosts = listOf(host))))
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

    @Test fun replacingOrClearingAnInvitationRetiresOnlyThePreviousInputError() {
        val invalid = "Incomplete link"
        val expired = "Expired pairing invitation"
        fun afterEdit(message: String?) = idleMessageAfterInvitationEdit(message) { id ->
            when (id) {
                R.string.invalid_invitation -> invalid
                R.string.pairing_invitation_expired -> expired
                else -> error("Unexpected resource")
            }
        }
        for (message in listOf(null, invalid, expired, EXPIRED_CONNECTION_LINK, INVALID_PAIRING_LINK)) {
            assertNull(afterEdit(message))
        }
        for (message in listOf("Microphone permission was denied.", PLAYBACK_START_FAILED,
                "Choose your headset again.", "$expired\nReconnect still uses the previously saved computer.")) {
            assertEquals(message, afterEdit(message))
        }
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

    @Test fun stoppedMicrophoneAndExpiredDuplexNameTheEnabledRetryWithoutChangingTheReceipt() {
        val messages = listOf(
            StreamMode.MICROPHONE.endedMessage(StopReason.FOCUS) to false,
            StreamMode.DUPLEX.endedMessage(StopReason.SERVICE) to false,
            StreamMode.DUPLEX.endedMessage(StopReason.OUTPUT) to false,
            StreamMode.MICROPHONE.endedMessage(StopReason.FAILURE) to true,
            "Listen & talk pause ended after 5 minutes. Tap Connect to start again." to false,
            "Connection lost. Tap Connect after Windows finishes the session." to true,
            "Choose an available input and tap Connect again." to true,
            "The selected input could not reconnect. Check permission and the media output, then tap Connect." to true,
        )
        for ((message, failed) in messages) {
            val session = SessionLifecycle()
            val original = message + "\nWindows acknowledged Stop."
            assertTrue(session.begin("attempt", "host"))
            assertTrue(session.finish("attempt", original, failed))
            val view = session.view
            assertEquals(message.replace(" Connect", " Reconnect"), endedStatus(view, reconnectOffered = true))
            assertEquals(message, endedStatus(view, reconnectOffered = false))
            assertEquals(original, view.message)
        }
    }

    @Test fun retryFormattingLeavesOtherInstructionsAlone() {
        val messages = listOf(
            "Connect headphones before retrying.", "Open Connect settings.", "Stopped.", "Tap Connect settings.",
            "Tap Connect when ready. Check the cable first.", "Open Connections.", "Tap Reconnect when ready.",
        )
        for (message in messages) {
            val view = SessionView(SessionPhase.ENDED, message, failureId = "attempt")
            assertEquals(message, endedStatus(view, reconnectOffered = true))
        }
        val named = SessionView(SessionPhase.ENDED, "Studio Connect disappeared. Choose an available input and tap Connect again.")
        assertEquals("Studio Connect disappeared. Choose an available input and tap Reconnect again.",
            endedStatus(named, reconnectOffered = true))
    }

    @Test fun playbackStartFailureNamesTheEnabledActionAndLeavesPairingInstructionsAlone() {
        assertEquals("Android could not start playback. Keep MicDrop open and try Reconnect again.",
            idleStatus(PLAYBACK_START_FAILED, reconnectOffered = true))
        assertEquals(PLAYBACK_START_FAILED, idleStatus(PLAYBACK_START_FAILED, reconnectOffered = false))
        val pairing = "Paste the complete pairing or connection link from the desktop app, then tap Connect."
        assertEquals(pairing, idleStatus(pairing, reconnectOffered = true))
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

    @Test fun playbackCardShowsComputerDeafenUntilAudioReturnsOrTheSessionChanges() {
        val session = SessionLifecycle()
        assertTrue(session.begin("current", "host"))
        assertTrue(session.update("current", SessionPhase.PLAYING, hostMuted = true))
        assertEquals("Windows audio", playbackArtist(session.view)) // Computer Mute affects only the microphone.
        assertTrue(session.update("current", hostDeafened = true))
        assertEquals("Deafened by computer", playbackArtist(session.view))
        assertTrue(session.update("current", hostDeafened = false))
        assertEquals("Windows audio", playbackArtist(session.view))
        assertTrue(session.update("current", hostDeafened = true))
        assertTrue(session.pause("current", automatic = true))
        assertEquals("Windows audio", playbackArtist(session.view))
        assertTrue(session.finish("current", "Interrupted"))
        assertTrue(session.begin("new", "host"))
        assertFalse(session.update("current", hostDeafened = true))
        assertTrue(session.update("new", SessionPhase.PLAYING))
        assertEquals("Windows audio", playbackArtist(session.view))
    }

    @Test fun playbackCardPreservesLocalOutputGuidanceAndIgnoresInactiveDeafen() {
        val live = SessionView(SessionPhase.PLAYING, hostDeafened = true)
        for (pause in OutputPause.entries) {
            assertEquals(pause.detail, playbackArtist(live.copy(outputPause = pause)))
        }
        assertEquals("Play desktop audio is off", playbackArtist(live.copy(outputEnabled = false)))
        assertEquals("Windows audio", playbackArtist(live.copy(audioHolds = AudioHolds(false, true))))
        for (phase in SessionPhase.entries.filter { it != SessionPhase.PLAYING }) {
            assertEquals(phase.name, "Windows audio", playbackArtist(live.copy(phase = phase)))
        }
        assertEquals("Windows audio", playbackArtist(null)) // Metadata-only restoration.
    }

    @Test fun listeningCardDistinguishesThePlaybackSwitchFromPCDeafenAndPause() {
        val off = SessionView(SessionPhase.PLAYING, outputEnabled = false)
        assertEquals("Play desktop audio is off", playbackArtist(off))
        for (pause in OutputPause.entries) {
            val held = off.copy(outputPause = pause, hostDeafened = true)
            assertEquals("Play desktop audio is off", playbackArtist(held))
            assertEquals(pause.detail, playbackArtist(held.copy(outputEnabled = true)))
        }
        for (phase in SessionPhase.entries.filter { it != SessionPhase.PLAYING }) {
            assertEquals(phase.name, "Windows audio", playbackArtist(off.copy(phase = phase)))
        }
        assertEquals("Windows audio", playbackArtist(off.copy(outputEnabled = true)))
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

    @Test fun livePickerWarningWaitsForAnAcceptedChoiceFromItsOwner() {
        assertNull(LiveOutputWarning.forPicker("pick", SessionView(), MicrophoneView()))
        for (duplex in listOf(false, true)) {
            val owner = SessionLifecycle()
            assertTrue(owner.begin("first", "test"))
            assertTrue(owner.update("first", SessionPhase.PLAYING))
            fun playback(view: SessionView) = if (duplex) SessionView() else view
            fun microphone(view: SessionView) =
                if (duplex) MicrophoneView(view, mode = StreamMode.DUPLEX) else MicrophoneView()
            val speaker = owner.view.copy(outputSelection = OutputSelection.fallbackSpeaker())
            val warning = requireNotNull(LiveOutputWarning.forPicker("pick", playback(speaker), microphone(speaker)))
            fun resolved(view: SessionView) = warning.resolved(playback(view), microphone(view))
            assertFalse(resolved(speaker))
            // An automatic return to Default and host status changes cannot confirm a choice.
            assertTrue(owner.update("first", hostDeafened = true))
            assertFalse(resolved(owner.view))
            assertFalse(resolved(owner.view.copy(phase = SessionPhase.PAUSED)))
            owner.acceptOutputChoice()
            assertTrue(resolved(owner.view))
            val next = requireNotNull(LiveOutputWarning.forPicker("pick", playback(owner.view), microphone(owner.view)))
            assertFalse(next.resolved(playback(owner.view), microphone(owner.view)))
            assertTrue(owner.finish("first", "ended", failed = true))
            assertTrue(next.resolved(playback(owner.view), microphone(owner.view)))
            assertEquals("ended", owner.view.message)
        }
    }

    @Test fun whileTheScreenIsAwayOnlyAnAcceptedChoiceOrEndResolvesTheWarning() {
        for (prior in listOf(false, true)) for (corrected in listOf(false, true)) {
            val state = SessionLifecycle()
            assertTrue(state.begin("before", "test"))
            assertTrue(state.update("before", SessionPhase.PLAYING))
            if (prior) state.acceptOutputChoice()
            val first = requireNotNull(LiveOutputWarning.forPicker("pick", state.view, MicrophoneView()))
            if (corrected) state.acceptOutputChoice()
            assertTrue(state.pause("before", automatic = true))
            assertTrue(state.finish("before", "interruption"))
            assertTrue(state.begin("after", "test"))
            assertTrue(state.update("after", SessionPhase.PLAYING))
            assertEquals(corrected, first.resolved(state.view, MicrophoneView()))
            assertTrue(state.finish("after", "ended"))
            assertTrue(state.begin("new", "test"))
            assertTrue(first.resolved(state.view, MicrophoneView()))
        }
    }
}
