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

    @Test fun mediaPlayReplacesThePasteWarningOnlyOnStartOrANewFailure() {
        val playback = SessionLifecycle()
        playback.restorePause("saved")
        val paused = playback.view
        assertFalse(paused.copy(message = "Checking saved computer").replacesInvitationWarning(paused))
        assertTrue(playback.begin("play", ""))
        val connecting = playback.view
        assertTrue(connecting.replacesInvitationWarning(paused))
        assertFalse(connecting.replacesInvitationWarning(connecting))
        assertTrue(playback.finish("play", "Choose an output", failed = true))
        val failed = playback.view
        assertTrue(failed.replacesInvitationWarning(paused))
        assertFalse(failed.replacesInvitationWarning(failed))
        assertFalse(failed.copy(failureId = null).replacesInvitationWarning(paused))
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

    @Test fun pauseAfterAFailedSaveDoesNotOfferTheOldComputerOrAnUnusablePlayTicket() {
        val session = SessionLifecycle()
        val find = "Find computer on Wi-Fi"
        val receipt = "\nWindows acknowledged Stop."
        val saved = SavedConnectionView(available = true, paired = true).saveFailed()
        assertTrue(session.begin("play", "host", discoveryRevision = 0L))
        assertTrue(session.update("play", SessionPhase.PLAYING))
        assertTrue(session.pause("play", false))
        assertTrue(session.finish("play", "Paused.$receipt"))
        val paused = session.view
        assertEquals(SessionPhase.PAUSED, paused.phase)
        assertEquals("Paused. Tap $find to listen again.$receipt",
            pausedStatus(paused.message, saved.available, paused.needsDiscovery(0L), find))
        assertEquals("Paused.$receipt", pausedStatus(paused.message, true, true, null))
        assertEquals("Paused.$receipt", pausedStatus(paused.message, false, true, find))
        assertEquals(PAUSED_RECONNECT_STATUS + receipt, pausedStatus(paused.message, true, paused.needsDiscovery(1L), find))
        assertEquals(PAUSED_MESSAGE + receipt, paused.message)
    }

    @Test fun failedSaveOfPastedPlaybackDoesNotOfferReconnectOrPlayWhilePaused() {
        val session = SessionLifecycle()
        val saved = SavedConnectionView(available = true, present = true, paired = true).saveFailed()
        val receipt = "\nWindows acknowledged Stop."
        assertTrue(session.begin("paste", ""))
        session.setDestination("paste", "computer B", savedPlayback = false)
        assertTrue(session.update("paste", SessionPhase.PLAYING))
        session.recordPlaybackSave("paste", 2L)
        assertTrue(session.pause("paste", false))
        assertTrue(session.finish("paste", "Paused.$receipt"))
        assertFalse(session.view.restoredPause)
        assertTrue(session.view.checkPausedDestination)
        assertTrue(canConnectFromIdle(true, "", saved.available, false, true))
        fun noLookup(): Nothing = error("the live session already knows its save attempt")
        fun checkSave(revision: Long, state: SavedConnectionView = saved, queued: Boolean = false) =
            session.restoredPlaybackMatch(state, queued, ::noLookup, ::noLookup, revision)
        val match = checkSave(1L)
        assertEquals(false, match)
        assertEquals("Paused. The saved connection differs from this session.$receipt",
            pausedStatus(session.view.message, reconnectOffered = true, restoredMatch = match))
        assertEquals(false, checkSave(3L))
        assertNull(checkSave(2L, queued = true))
        val first = SavedConnectionView.unpaired()
        val expired = SavedConnectionView(present = true, working = false, available = false, paired = false)
        for (unavailable in listOf(saved.copy(working = true), first.copy(working = true), first.saveFailed(), expired)) {
            val unknown = checkSave(1L, unavailable)
            assertNull(unknown)
            assertEquals("Paused.$receipt",
                pausedStatus(session.view.message, reconnectOffered = false, restoredMatch = unknown))
        }
        // Both an unexpired v2 link and a paired v3 computer support playback.
        for (paired in listOf(true, false)) {
            val committed = SavedConnectionView(available = true, present = true, paired = paired, working = false)
            assertEquals(false, checkSave(1L, committed.saveFailed()))
            assertEquals(PAUSED_RECONNECT_STATUS + receipt,
                pausedStatus(session.view.message, reconnectOffered = true, restoredMatch = checkSave(2L, committed)))
        }
        assertEquals(PAUSED_MESSAGE + receipt, session.view.message)
    }

    private fun rejoinPastedPlayback(queued: Boolean): SessionLifecycle {
        val session = SessionLifecycle()
        assertTrue(session.begin("paste", ""))
        session.setDestination("paste", "computer B", savedPlayback = false)
        assertTrue(session.update("paste", SessionPhase.PLAYING))
        session.recordPlaybackSave("paste", 2L)
        assertTrue(session.pause("paste", automatic = !queued))
        if (queued) assertTrue(session.queuePlay("paste"))
        assertTrue(session.finish("paste", "Paused."))
        if (queued) {
            assertTrue(session.playAfterPause)
            assertTrue(session.begin("resume", ""))
        } else {
            assertTrue(session.focusGained())
            val window = PauseWindow().apply { retain(100L) }
            assertTrue(window.beginPlaybackFocusResume(session, "resume", 200L))
        }
        // Both service paths reconnect using the retained link, without loading the saved computer.
        session.setDestination("resume", "computer B", savedPlayback = true)
        return session
    }

    @Test fun inMemoryPlaybackRejoinTimeoutChecksTheOriginalSave() {
        val timeout = "Android did not make playback ready. Open MicDrop and try Reconnect."
        val ui = UiText.Retryable(R.string.playback_not_ready_action, R.string.playback_not_ready_no_action,
            defaultIsReconnect = true)
        for (queued in listOf(false, true)) {
            val session = rejoinPastedPlayback(queued)
            assertTrue(session.finish("resume", timeout, failed = true, uiMessage = ui))
            assertEquals(R.string.invalid_invitation, session.view.pastedPlaybackRetry(false, 1L))
            assertFalse(endedStatus(session.view, true, 1L).contains("Reconnect"))
            assertEquals(timeout, endedStatus(session.view, true, 2L))
        }
    }

    @Test fun inMemoryPlaybackRejoinThenPauseChecksTheLatestSave() {
        for (queued in listOf(false, true)) {
            val session = rejoinPastedPlayback(queued)
            assertTrue(session.update("resume", SessionPhase.PLAYING))
            session.recordPlaybackSave("resume", 3L)
            session.recordPlaybackSave("paste", 1L)
            assertTrue(session.pause("resume", automatic = false))
            assertTrue(session.finish("resume", "Paused."))
            val saved = SavedConnectionView(available = true, present = true, paired = true, working = false)
            fun match(revision: Long) = session.restoredPlaybackMatch(saved, false, { null }, { null }, revision)
            assertEquals(false, match(1L))
            assertEquals(false, match(2L))
            assertEquals(true, match(3L))
            // A normal Reconnect after the pause really does load saved computer A.
            assertTrue(session.begin("fresh", ""))
            session.setDestination("fresh", "computer A", savedPlayback = true)
            assertEquals(true, session.view.savedPlayback)
            assertNull(session.view.playbackSaveRevision)
        }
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

    @Test fun restoredPauseOnlyPromisesPlayForTheMatchingPairedComputer() {
        val ticket = ResumeTicket("restore", ResumeTicket.fingerprint("B"), true)
        val paired = SavedConnectionView(available = true, working = false, paired = true)
        val session = SessionLifecycle()
        ticket.restorePause(session, OutputSelection())
        val message = session.view.message + "\nWindows acknowledged Stop."
        fun status(link: String) = pausedStatus(message, true,
            restoredMatch = session.restoredPlaybackMatch(paired, false, { ticket }, { link }))
        assertEquals("Paused. The saved connection differs from this session.\nWindows acknowledged Stop.", status("A"))
        assertEquals("$PAUSED_RECONNECT_STATUS\nWindows acknowledged Stop.", status("B"))
        assertEquals("Paused.\nWindows acknowledged Stop.", pausedStatus(message, false, restoredMatch = null))
        assertEquals("Paused. Tap Find to listen again.\nWindows acknowledged Stop.",
            pausedStatus(message, true, rediscover = true, findLabel = "Find", restoredMatch = false))
        val issue = "Paused. Choose an audio output in MicDrop before pressing Play."
        assertEquals(issue, pausedStatus(issue, true, restoredMatch = false))
        assertEquals(PAUSED_MESSAGE, session.view.message)
    }

    @Test fun restoredPauseSkipsPendingOrReplacedSessionsWithoutStartingALookup() {
        val ticket = ResumeTicket("restore", ResumeTicket.fingerprint("B"), true)
        val paired = SavedConnectionView(available = true, working = false, paired = true)
        val session = SessionLifecycle()
        ticket.restorePause(session, OutputSelection())
        fun unreadable(): Nothing = error("unexpected read")
        for (state in listOf(paired.copy(working = true), paired.copy(available = false), paired.copy(paired = false))) {
            assertNull(session.restoredPlaybackMatch(state, false, ::unreadable, ::unreadable))
        }
        assertNull(session.restoredPlaybackMatch(paired, true, ::unreadable, ::unreadable))
        assertNull(session.restoredPlaybackMatch(paired, false, { null }, ::unreadable))
        assertNull(session.restoredPlaybackMatch(paired, false, { ticket.copy(id = "new") }, ::unreadable))
        assertNull(session.restoredPlaybackMatch(paired, false, { ticket }, { null }))
        assertTrue(session.stopping("restore"))
        assertNull(session.restoredPlaybackMatch(paired, false, ::unreadable, ::unreadable))
        assertTrue(session.finish("restore", "Stopped."))
        assertTrue(session.begin("fresh", ""))
        assertTrue(session.pause("fresh", false))
        assertTrue(session.finish("fresh", "Paused."))
        assertNull(session.restoredPlaybackMatch(paired, false, ::unreadable, ::unreadable))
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

    @Test fun busyComputerAtANewAddressNeedsDiscoveryUntilTheSaveCommits() {
        val find = "Find computer on Wi-Fi"
        for (mode in StreamMode.entries) {
            val report = ConnectionFailure.describe(ConnectionStage.OFFER, HttpFailure(423), mode.reconnectAction)
            val ended = SessionView(SessionPhase.ENDED, report, failureId = "attempt", discoveryRevision = 2L)
            val retry = endedStatus(ended, true, 2L, find)
            assertTrue(retry.contains("4-phone limit"))
            assertTrue(retry.endsWith("then tap $find."))
            assertTrue(endedStatus(ended, true, 3L, find).endsWith("tap Reconnect."))
            assertTrue(endedStatus(ended.copy(discoveryRevision = null), true, 2L, find).endsWith("tap Reconnect."))
            // A new draft or a search already in progress supersedes the named action.
            for (shown in listOf(endedStatus(ended, false, 2L, find), endedStatus(ended, true, 2L, null))) {
                assertTrue(shown.contains("4-phone limit"))
                assertTrue(shown.endsWith("Stop a session or wait for the previous setup to finish."))
            }
            assertEquals(report, ended.message)
        }
    }

    @Test fun discoveryRetryBelongsToTheAttemptAcrossRotationAndDuplexResume() {
        val session = SessionLifecycle()
        assertTrue(session.begin("playback", ""))
        session.setDestination("playback", "host", 3L)
        assertTrue(session.finish("playback", "Ended.", true))
        assertEquals(3L, SessionLifecycle(session.view).view.discoveryRevision)
        assertTrue(session.begin("microphone", "host", discoveryRevision = 5L))
        assertTrue(session.update("microphone", phase = SessionPhase.PLAYING))
        assertTrue(session.pause("microphone", automatic = false, duplex = true))
        assertTrue(session.finish("microphone", "Paused.", false))
        assertTrue(session.begin("resume", "host", resumingDuplex = true))
        assertEquals(5L, session.view.discoveryRevision)
        assertTrue(session.finish("resume", "Ended.", true))
        assertTrue(session.begin("paste", "another computer"))
        session.setDestination("playback", "old", 3L)
        assertNull(session.view.discoveryRevision)
    }

    @Test fun playbackDestinationSurvivesTheEndCardOnlyForItsOwnAttempt() {
        val session = SessionLifecycle()
        assertTrue(session.begin("play", ""))
        session.setDestination("play", "computer A", savedPlayback = true)
        assertTrue(session.finish("play", "Output unavailable.", failed = true))
        assertEquals(true, SessionLifecycle(session.view).view.savedPlayback)
        assertTrue(session.begin("paste", ""))
        assertNull(session.view.savedPlayback)
        session.setDestination("paste", "computer B", savedPlayback = false)
        session.setDestination("play", "computer A", savedPlayback = true)
        assertTrue(session.finish("paste", "Output unavailable.", failed = true))
        assertEquals(false, session.view.savedPlayback)
        assertTrue(session.begin("duplex", "computer C"))
        assertNull(session.view.savedPlayback)
    }

    @Test fun movedDiscoveryChangesOnlyTheFinalRetryAndLeavesTheReceiptAlone() {
        val find = "Find computer on Wi-Fi"
        for (action in listOf("Connect", "Reconnect")) {
            val reason = "Studio Connect disappeared."
            val message = "$reason Tap $action after Windows finishes the session.\nWindows acknowledged Stop."
            val ended = SessionView(SessionPhase.ENDED, message, discoveryRevision = 2L)
            assertEquals("$reason Tap $find after Windows finishes the session.", endedStatus(ended, true, 2L, find))
            assertEquals(reason, endedStatus(ended, true, 2L, null))
            assertEquals(message, ended.message)
        }
        val upgrade = ConnectionFailure.describe(ConnectionStage.PAIRING, PairingKeyUpgradeRequired())
        val ended = SessionView(SessionPhase.ENDED, upgrade, failureId = "upgrade", discoveryRevision = 2L)
        assertEquals(upgrade, endedStatus(ended, true, 2L, find))
    }

    @Test fun movedPlaybackTimeoutAndServiceExitOfferTheNewAddress() {
        val find = "Find computer on Wi-Fi"
        for (reason in listOf(
            "Android did not make playback ready. Open MicDrop and try Reconnect.",
            "Playback service ended. Use Reconnect after your computer finishes the stream.",
            StopReason.SERVICE.message,
        )) {
            val ended = SessionView(SessionPhase.ENDED, reason, discoveryRevision = 0L)
            val shown = endedStatus(ended, true, 0L, find)
            assertTrue(shown, shown.contains(find))
            assertFalse(shown.contains("Reconnect"))
            assertEquals(reason.substringBefore(". ") + ".", endedStatus(ended, true, 0L, null))
            assertTrue(endedStatus(ended, true, 1L, find).contains("Reconnect"))
            assertEquals(reason, ended.message)
        }
    }

    @Test fun playbackOutputHelpNamesOnlyTheRetryForItsOwnComputer() {
        val reason = "Android did not verify the selected Bluetooth output within 5 seconds. Playback stayed silenced."
        val message = "$reason Choose an available output and Connect again."
        val receipt = "$message\nWindows acknowledged Stop."
        val ended = SessionView(SessionPhase.ENDED, receipt, failureId = "resume", savedPlayback = true)
        val neutral = "$reason Choose an available output."
        val reconnect = "$reason Choose an available output and tap Reconnect again."
        assertEquals(neutral, endedStatus(ended, false))
        assertEquals(reconnect, endedStatus(ended, true))
        assertEquals(receipt, ended.message)
        val fresh = ended.copy(savedPlayback = false)
        assertEquals(message, endedStatus(fresh, false))
        assertEquals(neutral, endedStatus(fresh, true)) // an old saved computer can still own Reconnect
        val duplex = ended.copy(savedPlayback = null)
        assertEquals(message, endedStatus(duplex, false))
        assertEquals(reconnect, endedStatus(duplex, true))
    }

    @Test fun movedPlaybackOutputHelpKeepsTheOutputStepWhenFindIsUnavailable() {
        val find = "Find computer on Wi-Fi"
        val reason = "Android could not select the requested playback device."
        val message = "$reason Choose an available output and Connect again."
        val moved = SessionView(SessionPhase.ENDED, message, discoveryRevision = 0L, savedPlayback = true)
        val neutral = "$reason Choose an available output."
        assertEquals(neutral, endedStatus(moved, false, 0L, find))
        assertEquals(neutral, endedStatus(moved, true, 0L, null))
        assertEquals("$reason Choose an available output and tap $find again.", endedStatus(moved, true, 0L, find))
        assertEquals(neutral, endedStatus(moved, false, 1L, find))
        assertEquals("$reason Choose an available output and tap Reconnect again.", endedStatus(moved, true, 1L, find))
        val unrelated = "Studio Connect disappeared. Choose an available input and tap Connect again."
        assertEquals(unrelated, endedStatus(moved.copy(message = unrelated), false, 1L, find))
    }

    @Test fun failedPastedPlaybackAsksForTheLinkEvenWhenReconnectStillPointsElsewhere() {
        val paste = "Paste the complete pairing or connection link from the desktop app, then tap Connect."
        for ((status, nextStep) in listOf(
            423 to "Stop a session or wait for the previous setup to finish.",
            500 to "Check the desktop app.",
        )) {
            // The initial /offer runs during PAIRING, before Playing can save computer B.
            val error = HttpFailure(status)
            val report = ConnectionFailure.describe(ConnectionStage.PAIRING, error)
            val failure = UiText.Failure(ConnectionFailure.classify(ConnectionStage.PAIRING, error), defaultIsReconnect = true)
            val session = SessionLifecycle()
            assertTrue(session.begin("paste", ""))
            session.setDestination("paste", "computer B", savedPlayback = false)
            assertTrue(session.finish("paste", "$report\nWindows acknowledged Stop.", failed = true, uiMessage = failure))
            val ended = SessionLifecycle(session.view).view
            assertEquals(R.string.invalid_invitation, ended.pastedPlaybackRetry(moved = false))
            for (savedA in listOf(true, false)) {
                val shown = endedStatus(ended, reconnectOffered = savedA)
                assertEquals(shown, endedStatus(ended.copy(uiMessage = null), reconnectOffered = savedA))
                assertFalse(shown, shown.contains("Reconnect"))
                assertTrue(shown, shown.startsWith(report.substringBefore('\n')))
                assertTrue(shown, shown.endsWith("$nextStep\n$paste"))
            }
            assertEquals("$report\nWindows acknowledged Stop.", ended.message)
            assertEquals(report, endedStatus(ended.copy(savedPlayback = true), reconnectOffered = true))
        }
    }

    @Test fun pastedPlaybackTimeoutAndServiceExitNeverOfferAnotherComputer() {
        val timeout = "Android did not make playback ready. Open MicDrop and try Reconnect."
        val timeoutUi = UiText.Retryable(R.string.playback_not_ready_action, R.string.playback_not_ready_no_action,
            defaultIsReconnect = true)
        for ((message, ui) in listOf(
            timeout to timeoutUi,
            StopReason.SERVICE.message to UiText.StopEnded(StreamMode.PLAYBACK, StopReason.SERVICE),
        )) {
            val ended = SessionView(SessionPhase.ENDED, "$message\nWindows acknowledged Stop.",
                failureId = if (ui == timeoutUi) "timeout" else null, savedPlayback = false, uiMessage = ui)
            for (savedA in listOf(true, false)) {
                val shown = endedStatus(ended, reconnectOffered = savedA, savedRevision = 7L)
                assertFalse(shown, shown.contains("Reconnect"))
                assertTrue(shown, shown.startsWith(message.substringBefore(". ") + "."))
                assertTrue(shown, shown.endsWith("then tap Connect."))
                assertFalse(shown, shown.contains("acknowledged"))
                assertEquals(shown, endedStatus(ended.copy(uiMessage = null), savedA, 7L))
            }
            assertEquals(R.string.invalid_invitation, ended.pastedPlaybackRetry(moved = false))
            assertEquals(message, endedStatus(ended.copy(savedPlayback = true), true, 7L))
            assertEquals("$message\nWindows acknowledged Stop.", ended.message)
        }
    }

    @Test fun reachingPlayingDoesNotSaveALegacyPlaybackLink() {
        val session = SessionLifecycle()
        assertTrue(session.begin("paste", ""))
        session.setDestination("paste", "computer B", savedPlayback = false)
        assertTrue(session.update("paste", phase = SessionPhase.PLAYING))
        session.recordPlaybackSave("paste", null)
        assertTrue(session.update("paste", phase = SessionPhase.RECOVERING))
        val error = HttpFailure(500)
        val report = ConnectionFailure.describe(ConnectionStage.PLAYBACK, error)
        val failure = UiText.Failure(ConnectionFailure.classify(ConnectionStage.PLAYBACK, error), defaultIsReconnect = true)
        assertTrue(session.finish("paste", report, failed = true, uiMessage = failure))
        assertEquals(R.string.invalid_invitation, session.view.pastedPlaybackRetry(moved = false))
        val shown = endedStatus(session.view, reconnectOffered = true, savedRevision = 7L)
        assertFalse(shown, shown.contains("Reconnect"))
        assertTrue(shown, shown.endsWith("then tap Connect."))
        assertEquals(report, session.view.message)
    }

    @Test fun onlyTheCommittedPlaybackSaveCanOfferReconnectForAPastedLink() {
        // Zero is the unchanged link from the initial read. A later write gets its own revision.
        for (operation in listOf(0L, 8L)) {
            val session = SessionLifecycle()
            assertTrue(session.begin("paste", ""))
            session.setDestination("paste", "computer B", savedPlayback = false)
            assertTrue(session.update("paste", SessionPhase.PLAYING))
            session.recordPlaybackSave("paste", operation)
            session.recordPlaybackSave("old", 7L)
            assertTrue(session.update("paste", SessionPhase.RECOVERING))
            val error = HttpFailure(500)
            val report = ConnectionFailure.describe(ConnectionStage.PLAYBACK, error)
            val ui = UiText.Failure(ConnectionFailure.classify(ConnectionStage.PLAYBACK, error), defaultIsReconnect = true)
            assertTrue(session.finish("paste", report, failed = true, diagnostics = "original", uiMessage = ui))
            val ended = SessionLifecycle(session.view).view
            assertEquals(operation, ended.playbackSaveRevision)
            // A pending or failed write leaves the old revision. A replacement can supersede it.
            for (committed in listOf(null, 7L, 9L)) {
                assertEquals(R.string.invalid_invitation, ended.pastedPlaybackRetry(false, committed))
                val shown = endedStatus(ended, true, committed)
                assertFalse(shown, shown.contains("Reconnect"))
                assertTrue(shown, shown.endsWith("then tap Connect."))
            }
            assertNull(ended.pastedPlaybackRetry(false, operation))
            assertEquals(report, endedStatus(ended, true, operation))
            assertFalse(endedStatus(ended, false, operation).contains("Reconnect"))
            assertEquals(report, ended.message)
            assertEquals("original", ended.diagnostics)
            assertTrue(session.begin("next", ""))
            assertNull(session.view.playbackSaveRevision)
        }
    }

    @Test fun unsavedPlaybackKeepsStopAndDeviceAdviceSeparateFromRetryHelp() {
        val stopped = SessionView(SessionPhase.ENDED, StopReason.USER.message, savedPlayback = false,
            uiMessage = UiText.StopEnded(StreamMode.PLAYBACK, StopReason.USER))
        assertNull(stopped.pastedPlaybackRetry(false, 7L))
        assertEquals(StopReason.USER.message, endedStatus(stopped, true, 7L))
        val output = stopped.copy(message = "Device unavailable. Choose an available output and Connect again.",
            uiMessage = UiText.Retryable(R.string.stream_output_select_failed_action,
                R.string.stream_output_select_failed_no_action, defaultIsReconnect = false, isOutputRetry = true),
            playbackSaveRevision = 8L)
        assertNull(output.pastedPlaybackRetry(false, 7L))
        assertEquals("Device unavailable. Choose an available output.", endedStatus(output, true, 7L))
        assertEquals("Device unavailable. Choose an available output and tap Reconnect again.", endedStatus(output, true, 8L))
    }

    @Test fun failedMediaPlayDoesNotOfferReconnectOverAnUnrelatedDraft() {
        // Headset Play resumes the saved computer even with a new invitation in the editor.
        val find = "Find computer on Wi-Fi"
        val busy = ConnectionFailure.describe(ConnectionStage.OFFER, HttpFailure(423), StreamMode.PLAYBACK.reconnectAction)
        val full = "$busy\nWindows acknowledged Stop."
        for (source in listOf(null, 0L)) { // ordinary reconnect or a move already committed at revision 1
            val ended = SessionView(SessionPhase.ENDED, full, failureId = "resume", discoveryRevision = source)
            val draft = endedStatus(ended, false, 1L, find)
            assertTrue(draft.contains("HTTP_423"))
            assertTrue(draft.contains("4-phone limit"))
            assertTrue(draft.endsWith("Stop a session or wait for the previous setup to finish."))
            assertFalse(draft.contains("acknowledged"))
            assertEquals(busy, endedStatus(ended, true, 1L, find))
            assertEquals(full, ended.message)
        }
    }

    @Test fun hiddenPlaybackRetryKeepsTheExpiredLinkRecovery() {
        val find = "Find computer on Wi-Fi"
        for (code in listOf(409, 410)) {
            for (action in listOf("Connect", "Reconnect")) {
                val report = ConnectionFailure.describe(ConnectionStage.OFFER, HttpFailure(code), action)
                val ended = SessionView(SessionPhase.ENDED, report, failureId = "retry", discoveryRevision = 1L)
                val guidance = report.substringBefore('\n') + "\nThe session or link has ended. " +
                    "If the link has expired, reopen the desktop app and paste a new link."
                assertEquals(guidance, endedStatus(ended, true, 1L, null))
                assertEquals(guidance, endedStatus(ended, false, 1L, find))
                assertEquals(if (action == "Connect") report else guidance, endedStatus(ended, false, 2L, find))
                assertEquals(report.replace("Use $action ", "Use $find "), endedStatus(ended, true, 1L, find))
                assertEquals(report, ended.message)
            }
        }
    }

    @Test fun hiddenReconnectSuppressesOnlyThePlaybackRetryPrompt() {
        val timeout = "Android did not make playback ready. Open MicDrop and try Reconnect."
        val ended = SessionView(SessionPhase.ENDED, timeout, discoveryRevision = 0L)
        assertEquals("Android did not make playback ready.", endedStatus(ended, false, 1L))
        assertEquals(timeout, endedStatus(ended, true, 1L))
        val fresh = "Studio Reconnect disappeared. Choose an available input and tap Connect again."
        assertEquals(fresh, endedStatus(ended.copy(message = fresh), false, 1L))
    }

    @Test fun disconnectedPlaybackServiceDoesNotAskForAHiddenButton() {
        val message = "Playback service disconnected. Wait for your computer to end the session, then use Reconnect."
        val ended = SessionView(SessionPhase.ENDED, message)
        assertEquals("Playback service disconnected. Wait for your computer to end the session.",
            endedStatus(ended, reconnectOffered = false))
        assertEquals(message, endedStatus(ended, reconnectOffered = true))
        val headphones = OutputPause.BLUETOOTH.detail
        assertEquals(headphones, endedStatus(ended.copy(message = headphones), reconnectOffered = false))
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

    @Test fun onlyLocalOutputFailuresCarryTheTestTitleAfterTheProbeHasEnded() {
        for (detail in listOf(LOCAL_OUTPUT_FAILED, LOCAL_OUTPUT_BUSY)) {
            assertEquals("Local audio test", idleFailureTitle(detail))
            assertEquals(detail, idleStatus(detail, reconnectOffered = true))
            assertEquals(StatusTone.ATTENTION, statusTone(
                local = false, pendingConnect = false, pendingPermission = false, pairing = false,
                hasSession = false, phase = SessionPhase.IDLE, idleMessage = detail))
        }
        assertTrue(LOCAL_OUTPUT_FAILED.contains("start the test again"))
        assertFalse(LOCAL_OUTPUT_FAILED.contains("Stop"))
        for (detail in listOf(null, PLAYBACK_START_FAILED, "Audio is busy. Try again after other playback stops.")) {
            assertEquals("Connection needs attention", idleFailureTitle(detail))
        }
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
