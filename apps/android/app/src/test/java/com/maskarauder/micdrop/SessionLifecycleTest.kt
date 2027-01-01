package com.maskarauder.micdrop

import org.junit.Assert.*
import org.junit.Test

class SessionLifecycleTest {
    @Test fun removingTheSelectedPortMustStopPendingSetupAndSwitchesButKeepAGatedPauseEditable() {
        val running = setOf(SessionPhase.CONNECTING, SessionPhase.PLAYING, SessionPhase.RECOVERING,
            SessionPhase.ROUTE_RECOVERING, SessionPhase.SWITCHING)
        for (phase in SessionPhase.entries) {
            assertEquals(phase.name, phase in running, SessionView(phase).runningWithDevices)
        }
        val state = SessionLifecycle()
        assertTrue(state.begin("a", "host"))
        assertTrue(state.update("a", SessionPhase.PLAYING))
        assertTrue(state.switchRoute("a"))
        assertTrue(state.view.runningWithDevices)
        assertTrue(state.stopping("a"))
        assertFalse(state.view.runningWithDevices)
        assertFalse(state.queuePlay("a"))
        assertFalse(state.focusGained())
    }

    @Test fun pausedOutputKeepsTheUsersEnableChoiceAndDoesNotRequireARouteHold() {
        for (phase in SessionPhase.entries) {
            val view = SessionView(phase)
            val paused = phase in listOf(SessionPhase.PAUSING, SessionPhase.PAUSED, SessionPhase.INTERRUPTED,
                SessionPhase.RECOVERING, SessionPhase.ROUTE_RECOVERING)
            assertEquals(phase.name, paused, view.outputPaused)
            assertTrue(view.outputEnabled)
            assertFalse(view.copy(outputEnabled = false).outputPaused)
        }
        val held = SessionView(SessionPhase.PLAYING, outputPause = OutputPause.BLUETOOTH)
        assertTrue(held.outputPaused)
        assertFalse(held.copy(outputEnabled = false).outputPaused)
    }

    @Test fun permanentLossNamesDuplexResumeEvenAfterTheWorkerHasFinished() {
        for (lossFirst in listOf(false, true)) {
            val session = SessionLifecycle()
            session.begin("call", "host")
            session.update("call", SessionPhase.PLAYING)
            assertTrue(session.pause("call", automatic = true, duplex = true))
            if (lossFirst) assertTrue(session.pause("call", automatic = false, duplex = true))
            assertTrue(session.finish("call", duplexPausedMessage(session.resumeOnFocus)))
            if (!lossFirst) assertTrue(session.pause("call", automatic = false, duplex = true))
            assertEquals(SessionPhase.PAUSED, session.view.phase)
            assertTrue(session.view.message.contains("Tap Resume listen & talk"))
            assertFalse(session.view.message.contains("Play reconnects"))
            assertFalse(session.focusGained())
        }
    }

    @Test fun pauseKeepsWindowsFeedbackWhetherFocusLossWinsOrFollowsCleanup() {
        val receipts = listOf("", "\nWindows acknowledged Stop.",
            "\nStopped locally; Windows Stop was not confirmed. Its watchdog will end the session.")
        for (duplex in listOf(false, true)) for (receipt in receipts) for (lossFirst in listOf(false, true)) {
            val session = SessionLifecycle()
            session.begin("call", "host")
            session.update("call", SessionPhase.PLAYING, "Live\nOld status")
            assertTrue(session.pause("call", automatic = true, duplex = duplex))
            val waiting = session.view.message
            assertFalse(waiting.contains("Old status"))
            if (lossFirst) assertTrue(session.pause("call", automatic = false, duplex = duplex))
            assertTrue(session.finish("call", StopReason.FOCUS_TRANSIENT.message + receipt, diagnostics = "report"))
            if (!lossFirst) {
                assertEquals(waiting + receipt, session.view.message)
                assertTrue(session.pause("call", automatic = true, duplex = duplex))
                assertEquals(waiting + receipt, session.view.message)
                assertTrue(session.pause("call", automatic = false, duplex = duplex))
            }
            assertEquals(SessionPhase.PAUSED, session.view.phase)
            assertFalse(session.focusGained())
            assertEquals("report", session.view.diagnostics)
            val expected = if (duplex) duplexPausedMessage(false) else PAUSED_RECONNECT_STATUS
            assertEquals(expected + receipt, pausedStatus(session.view.message, reconnectOffered = true))
        }
    }

    @Test fun playbackTimeoutKeepsRetryWarningUntilANewConnectionStarts() {
        val session = SessionLifecycle()
        val window = PauseWindow()
        val warning = "\nStopped locally; Windows Stop was not confirmed. Connect will retry it."
        session.begin("listen", "host")
        window.retain(0)
        assertTrue(session.pause("listen", automatic = true))
        val waiting = session.view.message
        assertTrue(session.finish("listen", waiting + warning))
        assertTrue(window.expirePlayback(session, "listen", window.limitMs))
        assertEquals(PAUSED_MESSAGE + warning, session.view.message)
        assertTrue(session.begin("fresh", "host"))
        assertFalse(session.view.message.contains(warning))
        assertFalse(session.finish("listen", waiting + warning))
    }

    @Test fun lateNetworkNoticeCannotReviveStopOrOverwriteANewSession() {
        val session = SessionLifecycle()
        session.begin("first", "host")
        session.update("first", SessionPhase.RECOVERING, networkStatus = "Network: Mobile data")
        session.stopping("first")
        assertFalse(session.update("first", SessionPhase.PLAYING, networkStatus = "Network: Wi-Fi"))
        session.finish("first", "Stopped")
        session.begin("second", "host")
        assertEquals("", session.view.networkStatus)
        assertFalse(session.update("first", networkStatus = "stale"))
    }
    @Test fun duplexResumeWaitsForTeardownAndStopCancelsAQueuedResume() {
        val session = SessionLifecycle()
        session.begin("duplex", "host")
        session.update("duplex", SessionPhase.PLAYING)
        assertTrue(session.pause("duplex", true))
        assertFalse(session.focusGained()) // Gain before native teardown must wait.
        assertTrue(session.focusReturned)
        assertFalse(session.begin("premature", "host"))
        assertTrue(session.queuePlay("duplex"))
        assertTrue(session.stopping("duplex"))
        assertFalse(session.playAfterPause)
        assertFalse(session.focusGained())
        assertTrue(session.finish("duplex", "Stopped"))
        assertNull(session.token)
        assertFalse(session.view.retained)
    }

    @Test fun duplexStopPreservesTheWorkerReceiptAndAFailureThatWonTheCloseRace() {
        val requested = StreamEnd(StopReason.USER, StopReason.USER.message)
        val receipt = "\nWindows acknowledged Stop."
        for (reason in listOf(StopReason.FOCUS_TRANSIENT, StopReason.PAUSE, StopReason.FAILURE)) {
            val session = SessionLifecycle()
            session.begin("call", "host")
            session.update("call", SessionPhase.PLAYING)
            if (reason == StopReason.PAUSE) assertTrue(session.switchRoute("call"))
            else assertTrue(session.pause("call", automatic = true, duplex = true))
            assertTrue(session.stopping("call"))

            val failed = reason == StopReason.FAILURE
            val headline = if (failed) "Audio route failed." else StreamMode.DUPLEX.endedMessage(reason)
            val worker = StreamEnd(reason, headline + receipt, "worker report")
            val result = worker.withRequestedStop(requested)
            assertEquals(if (failed) reason else StopReason.USER, result.reason)
            assertTrue(session.finish("call", result.message, result.reason == StopReason.FAILURE, result.diagnostics))
            assertEquals((if (failed) headline else requested.message) + receipt, session.view.message)
            assertEquals(if (failed) "call" else null, session.view.failureId)
            assertEquals("worker report", session.view.diagnostics)
            assertEquals(SessionPhase.ENDED, session.view.phase)
            assertFalse(session.view.retained)
            assertFalse(session.focusGained())
        }
    }

    @Test fun permanentLossOrFailureCannotAutomaticallyRestartDuplexAfterTemporaryLoss() {
        val session = SessionLifecycle()
        session.begin("duplex", "host")
        session.update("duplex", SessionPhase.PLAYING)
        session.pause("duplex", true)
        session.pause("duplex", false)
        assertFalse(session.focusGained())
        assertTrue(session.finish("duplex", "Paused"))
        assertEquals(SessionPhase.PAUSED, session.view.phase)
        assertFalse(session.resumeOnFocus)
        assertTrue(session.stopping("duplex"))
        assertTrue(session.finish("duplex", "Expired"))
        assertFalse(session.focusGained())

        session.begin("next", "host")
        session.update("next", SessionPhase.PLAYING)
        session.pause("next", true)
        assertTrue(session.finish("next", "Failed", failed = true))
        assertFalse(session.focusGained())
        assertNull(session.token)
    }

    @Test fun restoringAHeadsetKeepsTheSessionOwnedAndStopRejectsLateSuccess() {
        val session = SessionLifecycle()
        assertTrue(session.begin("headset", "host"))
        assertTrue(session.update("headset", SessionPhase.ROUTE_RECOVERING))
        assertTrue(session.view.active)
        assertFalse(session.begin("replacement", "other host"))
        assertTrue(session.stopping("headset"))
        assertFalse(session.update("headset", SessionPhase.PLAYING, message = "late route acknowledgment"))
        assertTrue(session.finish("headset", "Stopped."))
        assertEquals(SessionPhase.ENDED, session.view.phase)
        assertNull(session.token)
    }

    @Test fun finalCopyReportIsRetainedAfterStopAndRejectsAnOldWorker() {
        val session = SessionLifecycle()
        session.begin("first", "host"); session.update("first", diagnostics = "periodic")
        session.stopping("first")
        assertFalse(session.update("first", diagnostics = "late periodic"))
        assertTrue(session.finish("first", "stopped", diagnostics = "terminal: peer_failed"))
        assertEquals("terminal: peer_failed", session.view.diagnostics)
        session.begin("second", "host")
        assertFalse(session.finish("first", "old", diagnostics = "old terminal"))
        assertNull(session.view.diagnostics)
    }

    @Test fun playDuringManualPauseWaitsForCleanupAndCannotOverlapPeers() {
        val session = SessionLifecycle()
        session.begin("s", "host"); session.update("s", SessionPhase.PLAYING)
        session.pause("s", false)
        assertFalse(session.queuePlay("stale"))
        assertTrue(session.queuePlay("s"))
        assertTrue(session.queuePlay("s"))
        assertFalse(session.begin("overlap", "host"))
        session.finish("s", "closed")
        assertEquals(SessionPhase.PAUSED, session.view.phase)
        assertTrue(session.playAfterPause)
        assertTrue(session.begin("next", "host"))
        assertFalse(session.playAfterPause)
        assertFalse(session.finish("s", "late callback"))
    }

    @Test fun pauseStopAndFailureEachCancelQueuedPlay() {
        for (cancel in listOf("pause", "stop", "failure")) {
            val session = SessionLifecycle()
            session.begin("s", "host"); session.pause("s", false); session.queuePlay("s")
            when (cancel) {
                "pause" -> session.pause("s", false)
                "stop" -> session.stopping("s")
                else -> session.finish("s", "failed", failed = true)
            }
            assertFalse("Queued Play survived $cancel", session.playAfterPause)
            assertFalse(session.focusGained())
        }
    }

    @Test fun explicitPlayDuringInterruptedCleanupReplacesAutomaticIntent() {
        val session = SessionLifecycle()
        session.begin("s", "host"); session.pause("s", true); session.focusGained()
        session.queuePlay("s")
        assertFalse(session.resumeOnFocus)
        assertFalse(session.focusReturned)
        session.finish("s", "closed")
        assertEquals(SessionPhase.PAUSED, session.view.phase)
        assertTrue(session.playAfterPause)
    }

    @Test fun blockedPlayAfterCleanupCanReturnToManualPauseWithTheSameCardAndReceipt() {
        for (queued in listOf(true, false)) {
            val session = SessionLifecycle()
            assertTrue(session.begin("card", "host"))
            assertTrue(session.pause("card", automatic = true))
            if (queued) assertTrue(session.queuePlay("card")) else assertFalse(session.focusGained())
            val receipt = "\nYour computer confirmed the stream ended."
            assertTrue(session.finish("card", "Stopped.$receipt"))
            // Output permission is checked after teardown, before replacing this session.
            assertFalse(session.pause("stale", automatic = false))
            assertTrue(session.pause("card", automatic = false))
            assertEquals("card", session.token)
            assertEquals(PAUSED_MESSAGE + receipt, session.view.message)
            assertFalse(session.focusGained() || session.resumeOnFocus || session.focusReturned || session.playAfterPause)
            assertEquals(MediaPresentation(true, false, false, false),
                MediaPresentation.of(session.view, session.resumeOnFocus, session.playAfterPause))
            assertFalse(session.pause("card", automatic = true))
            assertTrue(session.begin("retry", "host"))
        }
    }

    @Test fun mediaCardShowsPlayBeforeCleanupAndKeepsTransientIntentCancellable() {
        for (phase in listOf(SessionPhase.PAUSING, SessionPhase.PAUSED)) {
            assertEquals(MediaPresentation(true, false, false, false), MediaPresentation.of(phase, false, false))
        }
        assertEquals(MediaPresentation(true, true, true, false), MediaPresentation.of(SessionPhase.PAUSING, false, true))
        for (phase in listOf(SessionPhase.PAUSING, SessionPhase.INTERRUPTED)) {
            assertEquals(MediaPresentation(true, true, false, true), MediaPresentation.of(phase, true, false))
        }
        for (phase in listOf(SessionPhase.IDLE, SessionPhase.STOPPING, SessionPhase.ENDED)) {
            assertEquals(MediaPresentation(false, false, false, false), MediaPresentation.of(phase, false, false))
        }
    }

    @Test fun preciseReasonsFallBackForPreviouslyReleasedHosts() {
        assertEquals("user_stop", StopReason.PAUSE.wireFor(1))
        assertEquals("user_pause", StopReason.PAUSE.wireFor(2))
        for (reason in listOf(StopReason.FOCUS_TRANSIENT, StopReason.FOCUS_PERMANENT)) {
            assertEquals("focus_loss", reason.wireFor(1))
            assertEquals(reason.wire, reason.wireFor(2))
        }
        assertEquals("output_lost", StopReason.OUTPUT.wireFor(1))
    }

    @Test fun transientGainDuringTeardownWaitsForNativeRelease() {
        val session = SessionLifecycle()
        session.begin("first", "host"); session.update("first", SessionPhase.PLAYING, diagnostics = "report")
        assertTrue(session.pause("first", true))
        assertFalse(session.focusGained())
        assertTrue(session.focusReturned)
        assertFalse(session.begin("too soon", "host"))
        assertFalse(session.update("first", SessionPhase.PLAYING))
        assertTrue(session.finish("first", "paused"))
        assertEquals(SessionPhase.INTERRUPTED, session.view.phase)
        assertEquals("report", session.view.diagnostics)
        assertTrue(session.focusReturned)
        assertTrue(session.begin("second", "host"))
        assertFalse(session.resumeOnFocus)
        assertFalse(session.finish("first", "late end"))
    }

    @Test fun anotherLossCancelsGainReceivedDuringTeardown() {
        val session = SessionLifecycle()
        session.begin("s", "host"); session.pause("s", true); session.focusGained()
        session.pause("s", true); session.finish("s", "paused")
        assertFalse(session.focusReturned)
        assertTrue(session.resumeOnFocus)
        assertTrue(session.focusGained())
    }

    @Test fun terminalWorkerFailureWinsOverAConcurrentPauseAndQueuedGain() {
        val session = SessionLifecycle()
        session.begin("s", "host"); session.pause("s", true); session.focusGained()
        session.finish("s", "Authentication failed", failed = true)
        assertEquals(SessionPhase.ENDED, session.view.phase)
        assertEquals("Authentication failed", session.view.message)
        assertFalse(session.focusGained())
        assertNull(session.token)
    }

    @Test fun explicitPauseAndPermanentLossCancelAutomaticResume() {
        for (gainBeforePause in listOf(false, true)) {
            val session = SessionLifecycle()
            session.begin("s", "host"); session.pause("s", true)
            if (gainBeforePause) session.focusGained()
            assertTrue(session.pause("s", false))
            assertFalse(session.focusGained())
            // A delayed transient-loss callback cannot re-arm it.
            session.pause("s", true)
            session.finish("s", "paused")
            assertEquals(SessionPhase.PAUSED, session.view.phase)
            assertFalse(session.resumeOnFocus)
            assertFalse(session.view.busy)
            assertTrue(session.view.retained)
        }
    }

    @Test fun timeoutOrKeepPausedReleasesTheInterruptionState() {
        val session = SessionLifecycle()
        session.begin("s", "host"); session.pause("s", true); session.finish("s", "paused")
        assertTrue(session.view.busy)
        session.pause("s", false)
        assertEquals(SessionPhase.PAUSED, session.view.phase)
        assertFalse(session.focusGained())
    }

    @Test fun stopOrOutputLossWinsAtEveryPauseStage() {
        for (complete in listOf(false, true)) {
            val session = SessionLifecycle()
            session.begin("s", "host"); session.pause("s", true)
            if (complete) session.finish("s", "paused")
            assertTrue(session.stopping("s"))
            assertFalse(session.focusGained())
            assertFalse(session.pause("s", true))
            session.finish("s", "stopped")
            assertEquals(SessionPhase.ENDED, session.view.phase)
            assertNull(session.token)
        }
    }

    @Test fun pauseOrFocusLossBeforePlaybackCanResumeReportsAStop() {
        val receipt = "\nWindows acknowledged Stop."
        for (reason in listOf(StopReason.PAUSE, StopReason.FOCUS_TRANSIENT, StopReason.FOCUS_PERMANENT)) {
            val session = SessionLifecycle()
            session.begin("first", "host")
            assertTrue(session.stopping("first", reason))
            val worker = StreamMode.PLAYBACK.endedMessage(reason) + receipt
            assertTrue(session.finish("first", worker, diagnostics = "report"))
            assertEquals(SessionPhase.ENDED, session.view.phase)
            assertNull(session.token)
            assertNull(session.view.failureId)
            assertEquals("report", session.view.diagnostics)
            assertTrue(session.view.message.endsWith(receipt))
            val headline = endedStatus(session.view, reconnectOffered = false)
            assertEquals(if (reason == StopReason.PAUSE) "Stopped. Playback could not be paused."
                else "Stopped after audio focus changed.", headline)
            assertEquals(headline, endedStatus(session.view, reconnectOffered = true))

            session.begin("next", "host")
            assertTrue(session.stopping("next", reason))
            assertTrue(session.finish("next", "Worker failure", failed = true))
            assertEquals("Worker failure", session.view.message)
            assertEquals("next", session.view.failureId)
        }
    }

    @Test fun stopDuringPauseKeepsTheWorkersConfirmationWithoutOfferingPlay() {
        for (pause in listOf(StopReason.PAUSE, StopReason.FOCUS_TRANSIENT, StopReason.FOCUS_PERMANENT)) {
            for (confirmation in listOf("", "\nWindows acknowledged Stop.", "\nStopped locally. Windows Stop was not confirmed.")) {
                val session = SessionLifecycle()
                session.begin("live", "host")
                session.update("live", SessionPhase.PLAYING)
                assertTrue(session.pause("live", automatic = pause == StopReason.FOCUS_TRANSIENT))
                assertTrue(session.stopping("live", StopReason.USER))
                assertFalse(session.stopping("live", StopReason.OUTPUT))

                // The receiver closed for Pause before the later Stop arrived.
                val message = StreamMode.PLAYBACK.endedMessage(pause) + confirmation
                assertTrue(session.finish("live", message, diagnostics = "worker report"))
                assertEquals(SessionPhase.ENDED, session.view.phase)
                assertEquals(StopReason.USER.message + confirmation, session.view.message)
                assertEquals("worker report", session.view.diagnostics)
                assertFalse(session.view.retained)
                assertNull(session.token)
            }
        }
    }

    @Test fun stopDuringPauseCannotMaskAWorkerFailureOrAffectTheNextSession() {
        val session = SessionLifecycle()
        session.begin("old", "host")
        session.pause("old", automatic = true)
        assertTrue(session.stopping("old", StopReason.USER))
        assertTrue(session.finish("old", "Connection failed.", failed = true))
        assertEquals("Connection failed.", session.view.message)
        assertEquals("old", session.view.failureId)

        session.begin("new", "host")
        assertTrue(session.finish("new", StopReason.OUTPUT.message))
        assertEquals(StopReason.OUTPUT.message, session.view.message)
    }

    @Test fun restoredPausedStateStaysSilentAndOldActionsCannotStopNewPlayback() {
        val session = SessionLifecycle()
        session.restorePause("paused")
        assertEquals(SessionPhase.PAUSED, session.view.phase)
        assertFalse(session.focusGained())
        assertFalse(session.update("paused", SessionPhase.PLAYING))
        session.begin("new", "host")
        assertFalse(session.stopping("paused"))
        session.restorePause("stale")
        assertEquals("new", session.token)
    }

    @Test fun stopCannotBeUndoneByLateWorkerCallbacks() {
        val session = SessionLifecycle()
        assertTrue(session.begin("first", "host"))
        assertFalse(session.begin("duplicate", "other"))
        assertTrue(session.update("first", SessionPhase.PLAYING, diagnostics = "last report"))
        assertTrue(session.stopping("first"))
        assertFalse(session.stopping("first"))
        assertFalse(session.update("first", SessionPhase.PLAYING, message = "late success"))
        assertEquals(SessionPhase.STOPPING, session.view.phase)
        assertTrue(session.finish("first", "Windows acknowledged Stop."))
        assertFalse(session.view.active)
        assertEquals("last report", session.view.diagnostics)
        assertNull(session.token)
    }

    @Test fun oldControlsAndCallbacksCannotAffectNextSession() {
        val session = SessionLifecycle()
        session.begin("old", "host"); session.finish("old", "ended")
        assertTrue(session.begin("new", "host"))
        assertFalse(session.stopping("old"))
        assertFalse(session.finish("old", "late end"))
        assertFalse(session.update("old", SessionPhase.PLAYING, diagnostics = "old report"))
        assertEquals(SessionPhase.CONNECTING, session.view.phase)
        assertNull(session.view.diagnostics)
    }

    @Test fun pausedStatusKeepsTheStreamReceiptWithOrWithoutReconnect() {
        val session = SessionLifecycle()
        assertTrue(session.begin("listen", "host"))
        assertTrue(session.update("listen", SessionPhase.PLAYING))
        assertTrue(session.pause("listen", automatic = false))
        val suffix = SessionShutdown.confirmationSuffix(hasToken = true, pendingCancellation = false,
            acknowledged = true, retryRecorded = true)
        assertTrue(session.finish("listen", StopReason.PAUSE.message + suffix))
        assertEquals(SessionPhase.PAUSED, session.view.phase)
        val receipt = "\nYour computer confirmed the stream ended."
        assertEquals(PAUSED_MESSAGE + receipt, pausedStatus(session.view.message, reconnectOffered = false))
        assertEquals(PAUSED_RECONNECT_STATUS + receipt, pausedStatus(session.view.message, reconnectOffered = true))
    }

    @Test fun streamAndPendingConnectionReceiptsDescribeOnlyWhatWasConfirmed() {
        fun stream(confirmed: Boolean, retry: Boolean) = SessionShutdown.confirmationSuffix(
            hasToken = true, pendingCancellation = false, acknowledged = confirmed, retryRecorded = retry)
        fun attempt(pending: Boolean, confirmed: Boolean) = SessionShutdown.confirmationSuffix(
            hasToken = false, pendingCancellation = pending, acknowledged = confirmed, retryRecorded = false)

        assertEquals("\nYour computer confirmed the stream ended.", stream(confirmed = true, retry = false))
        assertEquals("\nThe stream ended on this phone. Your computer did not confirm. " +
            "MicDrop can retry if you reconnect to the same computer soon.",
            stream(confirmed = false, retry = true))
        assertEquals("\nThe stream ended on this phone. Your computer did not confirm. Any remaining session will time out.",
            stream(confirmed = false, retry = false))
        assertEquals("\nYour computer confirmed the connection attempt was canceled.", attempt(pending = true, confirmed = true))
        assertEquals("\nThe connection attempt ended on this phone. Your computer did not confirm.",
            attempt(pending = true, confirmed = false))
        assertEquals("", attempt(pending = false, confirmed = false))
    }

    @Test fun notifyPrecedesMediaDestructionAndFailureStillReleases() {
        val events = mutableListOf<String>()
        assertTrue(SessionShutdown.complete({ events.add("stop"); true }, { events.add("dispose") }))
        assertEquals(listOf("stop", "dispose"), events)
        events.clear()
        assertFalse(SessionShutdown.complete({ events.add("unreachable"); throw java.io.IOException() }, { events.add("dispose") }))
        assertEquals(listOf("unreachable", "dispose"), events)
    }
}
