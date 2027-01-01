package com.maskarauder.micdrop

import org.junit.Assert.*
import org.junit.Test

class PendingRouteChangeTest {
    private val handoff = VoiceCommandHandoff { 120L }

    @Test fun permanentFocusLossRejectsResumeSentDuringTransientHeadsetInterruption() {
        for (workerClosed in listOf(false, true)) for (delivered in listOf(false, true)) {
            val state = SessionLifecycle()
            val change = PendingRouteChange<String>()
            val headset = MicrophoneSelection(MicrophoneKind.SCO, 40, android.media.AudioDeviceInfo.TYPE_BLUETOOTH_SCO)
            fun loseFocus(id: String, automatic: Boolean) =
                state.pauseDuplexForFocus(id, automatic, change, 110L, Runnable { fail() }, handoff)
            fun acceptsResume(generation: String) = RouteActionScope.accepts(state, generation, null,
                safetyOnly = false, duplexResume = true)
            assertTrue(state.begin("mic", "host"))
            assertTrue(state.update("mic", SessionPhase.PLAYING))
            assertTrue(loseFocus("mic", true))
            if (workerClosed) assertTrue(state.finish("mic", "Closed."))

            // Both a notification tap and an activity launch can arrive after a second focus callback.
            assertTrue(MicrophoneView(state.view, muted = false, mode = StreamMode.DUPLEX, input = headset).canResume)
            val sent = state.duplexResumeGeneration("mic")
            val target = VoiceCommandHandoff.Target.Paused(StreamMode.DUPLEX, "mic")
            val launch = handoff.begin(target)
            val waiting = if (delivered) requireNotNull(handoff.take(launch, target.action)) else null
            assertFalse(loseFocus("stale", false))
            assertTrue(acceptsResume(sent))
            if (waiting == null) assertTrue(handoff.setupPending()) else assertFalse(waiting.expired())
            assertTrue(loseFocus("mic", false))
            if (!workerClosed) assertTrue(state.finish("mic", "Closed."))
            assertEquals(SessionPhase.PAUSED, state.view.phase)
            assertFalse(state.focusGained() || state.playAfterPause)
            assertFalse("An earlier Resume can still reclaim focus", acceptsResume(sent))
            assertTrue(acceptsResume(state.duplexResumeGeneration("mic")))
            assertTrue(RouteActionScope.accepts(state, "mic", null, safetyOnly = true))
            val scope = OutputPermissionScope(target.mode, state.token)
            if (waiting == null) assertNull(handoff.take(launch, target.action))
            else assertFalse(waiting.matches(VoiceCommandEffect.ResumeDuplex, scope, 0L))
            val fresh = requireNotNull(handoff.take(handoff.begin(target), target.action))
            assertTrue(fresh.matches(VoiceCommandEffect.ResumeDuplex, scope, 0L))
        }
    }

    @Test fun noiseRetiresOnlyTheEarlierDuplexResumeNotification() {
        for (workerClosed in listOf(false, true)) {
            val state = SessionLifecycle()
            val change = PendingRouteChange<String>()
            assertTrue(state.begin("old", "host"))
            assertTrue(state.update("old", SessionPhase.PLAYING))
            assertTrue(change.begin("old", "headset", 100L))
            assertTrue(state.switchRoute("old"))
            assertTrue(state.pauseDuplexForFocus("old", true, change, 110L, Runnable { fail() }, handoff))
            if (workerClosed) assertTrue(state.finish("old", "Closed."))

            // The notification's generation identifies both its PendingIntent
            // and the command delivered to the service on a later main-loop turn.
            fun resumeGeneration() = state.duplexResumeGeneration(requireNotNull(state.token))
            fun acceptsResume(requested: String) = RouteActionScope.accepts(state, requested, "old",
                safetyOnly = false, duplexResume = true)
            val stopOrMute = requireNotNull(state.token)
            val sent = resumeGeneration()
            assertTrue(acceptsResume(sent))
            assertTrue(state.holdDuplexAfterNoise("old", handoff) { fail() })
            assertEquals(stopOrMute, state.token)
            assertTrue(RouteActionScope.accepts(state, stopOrMute, "old", safetyOnly = true))
            assertFalse("A delayed notification could still resume after noise", acceptsResume(sent))

            val fresh = resumeGeneration()
            assertNotEquals(sent, fresh)
            if (!workerClosed) assertTrue(state.finish("old", "Closed."))
            assertFalse(state.holdDuplexAfterNoise("old", handoff) { fail() })
            assertEquals(fresh, resumeGeneration())
            assertTrue(acceptsResume(fresh))
            assertFalse(acceptsResume(sent))
            assertFalse(state.playAfterPause || state.resumeOnFocus)
        }
    }

    @Test fun lateOutputNoiseCancelsDuplexVoiceResumeInTransitOrWaitingForBinding() {
        for (workerClosed in listOf(false, true)) for (delivered in listOf(false, true)) {
            val state = SessionLifecycle()
            val change = PendingRouteChange<MicrophoneSelection>()
            val headset = MicrophoneSelection(MicrophoneKind.SCO, 40, android.media.AudioDeviceInfo.TYPE_BLUETOOTH_SCO)
            val window = PauseWindow()
            assertTrue(state.begin("old", "host"))
            assertTrue(state.update("old", SessionPhase.PLAYING))
            assertTrue(change.begin("old", headset, 100L))
            assertTrue(state.switchRoute("old"))
            assertTrue(state.pauseDuplexForFocus("old", true, change, 110L, Runnable { fail() }, handoff))
            window.retain(110L)
            if (workerClosed) assertTrue(state.finish("old", "Closed."))

            val target = VoiceCommandHandoff.Target.Paused(StreamMode.DUPLEX, "old")
            fun plan() = VoiceCommandPlanner.plan(target.action, VoiceCommandState(
                microphone = MicrophoneView(state.view, muted = false, mode = target.mode, input = headset)))
            assertEquals(VoiceCommandEffect.ResumeDuplex, plan().effect)
            val id = handoff.begin(target)
            val waiting = if (delivered) requireNotNull(handoff.take(id, target.action)) else null
            handoff.cancelDuplexResume("other")
            if (waiting == null) assertTrue(handoff.setupPending()) else assertFalse(waiting.expired())

            assertTrue(state.holdDuplexAfterNoise("old", handoff) { fail() })
            if (!workerClosed) assertTrue(state.finish("old", "Closed."))
            assertEquals(SessionPhase.PAUSED, state.view.phase)
            assertFalse(state.focusGained() || state.playAfterPause)
            val scope = OutputPermissionScope(target.mode, state.token)
            val resume = requireNotNull(plan().effect)
            assertEquals(VoiceCommandEffect.ResumeDuplex, resume)
            if (waiting == null) assertNull(handoff.take(id, target.action))
            else assertFalse(waiting.matches(resume, scope, 0L))

            val fresh = requireNotNull(handoff.take(handoff.begin(target), target.action))
            assertTrue(fresh.matches(resume, scope, 0L))
            assertTrue(window.beginDuplexResume(state, "new", "host", 150L))
            assertTrue(RouteActionScope.accepts(state, "old", "old", safetyOnly = true))
            assertTrue(state.stopping("new"))
        }
    }

    @Test fun noisyDuringInterruptedHeadsetSwitchRequiresFreshResumeWithinOriginalDeadline() {
        for (event in listOf("queued", "gain", "interrupted")) {
            val state = SessionLifecycle()
            val change = PendingRouteChange<String>()
            val window = PauseWindow()
            val receipt = "\nWindows acknowledged Stop."
            assertTrue(state.begin("old", "host"))
            assertTrue(state.update("old", SessionPhase.PLAYING))
            assertTrue(change.begin("old", "headset", 100))
            assertTrue(state.switchRoute("old"))
            assertTrue(state.pauseDuplexForFocus("old", true, change, 110, Runnable { fail() }, handoff))
            window.retain(110)
            when (event) {
                "queued" -> assertTrue(state.queuePlay("old"))
                "gain" -> assertFalse(state.focusGained())
                "interrupted" -> assertTrue(state.finish("old", "Closed.$receipt"))
            }
            assertTrue(state.holdDuplexAfterNoise("old", handoff) { fail("A paused handoff is not a live output") })
            if (event != "interrupted") assertTrue(state.finish("old", "Closed.$receipt"))
            assertFalse(state.playAfterPause || state.resumeOnFocus || state.focusReturned || state.focusGained())
            assertEquals(SessionPhase.PAUSED, state.view.phase)
            assertEquals(duplexPausedMessage(false) + receipt, state.view.message)
            assertFalse(state.holdDuplexAfterNoise("old", handoff) { fail("Already paused") })
            assertFalse(window.beginDuplexResume(state, "late", "host", 110 + window.limitMs))
            assertEquals("old", state.token)
        }
    }

    @Test fun noisyKeepsTheExistingLiveAndReplacingHeadsetGuards() {
        val state = SessionLifecycle()
        var stops = 0
        fun noisy(origin: String?) = state.holdDuplexAfterNoise(origin, handoff) { stops++ }
        assertTrue(state.begin("call", "host"))
        assertFalse(noisy("old"))
        assertEquals(0, stops)
        assertFalse(noisy(null))
        assertTrue(state.update("call", SessionPhase.PLAYING))
        assertFalse(noisy(null))
        assertEquals(2, stops)
        assertTrue(state.switchRoute("call"))
        assertFalse(noisy("call"))
        assertEquals(2, stops)
    }

    @Test fun onlyALiveOutputCanPauseWithoutInterruptingTheMicrophone() {
        val switching = SessionView(phase = SessionPhase.SWITCHING)
        for (kind in MicrophoneKind.entries) {
            val media = StreamMode.DUPLEX.usesMediaOutput(kind)
            // The selected input already describes the replacement. The old
            // receiver is still present but has closed both audio gates.
            assertFalse(switching.hasLiveMediaOutput(media, hasReceiver = true, supersededReceiver = "old"))
            assertFalse(switching.hasLiveMediaOutput(media, hasReceiver = false, supersededReceiver = null))
            assertEquals(!kind.bluetooth, switching.hasLiveMediaOutput(media, true, null))
        }
        for (phase in listOf(SessionPhase.PAUSING, SessionPhase.STOPPING, SessionPhase.INTERRUPTED)) {
            assertFalse(SessionView(phase).hasLiveMediaOutput(true, true, null))
        }
    }

    @Test fun anExistingPlaybackInterruptionMovesToTheReplacementOnlyOnce() {
        for (automatic in listOf(true, false)) {
            val focus = MediaOutputFocus()
            assertNull(focus.takeForInputSwitch())
            focus.lose(automatic)
            focus.lose(true)
            assertEquals(if (automatic) OutputPause.FOCUS else OutputPause.FOCUS_MANUAL, focus.takeForInputSwitch())
            assertNull(focus.takeForInputSwitch())
            assertFalse(focus.gain())
        }
    }

    @Test fun aReplacementRequiresTheOldWorkerAndCannotConsumeAnotherGeneration() {
        val change = PendingRouteChange<MicrophoneSelection>()
        val target = MicrophoneSelection(MicrophoneKind.SCO, 40)
        assertTrue(change.begin("old", target, 1000))
        assertFalse(change.begin("other", MicrophoneSelection(), 1001))
        assertNull(change.take("other", 2000))
        assertEquals(target, change.take("old", 2000))
        assertNull(change.take("old", 2001))
    }

    @Test fun stopFocusCancellationAndDelayedCleanupCannotStartAReplacement() {
        val change = PendingRouteChange<String>(20000)
        change.begin("old", "target", 1000)
        change.cancel()
        assertNull(change.take("old", 1001))
        assertTrue(change.begin("new", "next", 2000))
        assertNull(change.take("old", 2001))
        assertFalse(change.expired(21999))
        assertTrue(change.expired(22000))
        assertNull(change.take("new", 3600000))
    }

    @Test fun interruptionCannotTurnAnExpiredInputSwitchIntoADuplexResume() {
        for (delay in listOf(19_999L, 20_000L, 20_001L)) for (automatic in listOf(false, true)) {
            val session = SessionLifecycle()
            val change = PendingRouteChange<String>()
            assertTrue(session.begin("old", "host"))
            assertTrue(session.update("old", SessionPhase.PLAYING))
            assertTrue(change.begin("old", "headset", 1000))
            assertTrue(session.switchRoute("old"))
            val timeout = Runnable {
                change.cancel()
                assertTrue(session.stopping("old"))
            }
            assertFalse(session.pauseDuplexForFocus("stale", automatic, change, 21_001, timeout, handoff))
            assertTrue(change.matches("old"))
            val timely = delay < 20_000
            assertEquals(timely, session.pauseDuplexForFocus("old", automatic, change, 1000 + delay, timeout, handoff))
            assertFalse(change.matches("old"))
            assertEquals(if (timely) SessionPhase.PAUSING else SessionPhase.STOPPING, session.view.phase)
            if (automatic) assertFalse(session.focusGained())
            else assertEquals(timely, session.queuePlay("old"))
            assertTrue(session.finish("old", "closed", failed = !timely))
            assertEquals(timely, session.focusReturned || session.playAfterPause)
            assertEquals(timely, session.view.retained)
        }
    }

    @Test fun inputCleanupCommitsOnceAtTheDeadlineAndKeepsTheWorkerResult() {
        val suffix = "\nStopped locally; Windows Stop was not confirmed. Its watchdog will end the session."
        val failure = StreamEnd(StopReason.FAILURE, "USB input failed.\nChoose another microphone.$suffix", "report")
        val paused = StreamEnd(StopReason.PAUSE, "Paused.$suffix", "report")
        for (now in listOf(20_999L, 21_000L, 21_001L)) {
            val change = PendingRouteChange<String>()
            assertTrue(change.begin("old", "next", 1000))
            val expired = change.expired(now)
            assertEquals(now >= 21_000, expired)
            assertEquals(if (expired) null else "next", change.take("old", now))
            assertNull(change.take("old", now))
            val timeout = StreamEnd(StopReason.FAILURE, "Microphone change timed out.")
            assertEquals(failure, failure.withRequestedStop(timeout))
            assertEquals(StreamEnd(StopReason.FAILURE, timeout.message + suffix, "report"),
                paused.withRequestedStop(timeout))
        }
    }

    @Test fun stopAndOldCallbacksCannotReviveASwitchedLifecycle() {
        val life = SessionLifecycle()
        life.begin("old", "synthetic host")
        life.update("old", phase = SessionPhase.PLAYING)
        assertTrue(life.switchRoute("old"))
        assertFalse(life.switchRoute("old"))
        assertFalse(life.switchRoute("different"))
        assertTrue(life.view.busy)
        assertTrue(MediaPresentation.of(life.view.phase, false, false).buffering)
        assertTrue(life.stopping("old"))
        assertFalse(life.switchRoute("old"))
        assertFalse(life.update("old", phase = SessionPhase.PLAYING))
        assertTrue(life.finish("old", "Stopped"))
        assertTrue(life.begin("new", "synthetic host"))
        assertFalse(life.finish("old", "old completion"))
        assertFalse(life.update("old", phase = SessionPhase.PLAYING))
    }

    @Test fun aPreviousNotificationCanOnlyStopOrMuteItsOwnInFlightReplacement() {
        // A new worker may reach network/headset recovery before its first
        // Playing callback clears the replacement's notification scope.
        for (phase in listOf(SessionPhase.SWITCHING, SessionPhase.CONNECTING,
                SessionPhase.RECOVERING, SessionPhase.ROUTE_RECOVERING)) {
            assertTrue(RouteActionScope.accepts("new", "old", "old", phase, true))
            assertFalse(RouteActionScope.accepts("new", "old", "old", phase, false))
            assertFalse(RouteActionScope.accepts("new", "unrelated", "old", phase, true))
        }
        assertFalse(RouteActionScope.accepts("new", "old", "old", SessionPhase.PLAYING, true))
        assertFalse(RouteActionScope.accepts("new", "old", null, SessionPhase.CONNECTING, true))
        assertFalse(RouteActionScope.accepts(null, "old", "old", SessionPhase.CONNECTING, true))
        assertTrue(RouteActionScope.accepts("new", "new", null, SessionPhase.PLAYING, false))
    }

    @Test fun pausedDuplexActionsFollowOnlyTheirOwnResumeUntilItsFirstPlayingUpdate() {
        for (resume in listOf("focus", "earlyFocus", "queued", "manual")) {
            val session = SessionLifecycle()
            session.begin("call", "host")
            session.update("call", SessionPhase.PLAYING)
            assertTrue(session.pause("call", automatic = resume != "manual", duplex = true))
            if (resume == "earlyFocus") assertFalse(session.focusGained())
            if (resume == "queued") assertTrue(session.queuePlay("call"))
            assertTrue(session.finish("call", "paused"))
            if (resume == "focus") assertTrue(session.focusGained())
            assertTrue(session.begin("replacement", "host", resumingDuplex = true))
            fun accepts(requested: String, safetyOnly: Boolean) = RouteActionScope.accepts(
                session, requested, inputSwitchOrigin = null, safetyOnly = safetyOnly)
            assertFalse(session.update("call", SessionPhase.PLAYING))
            for (phase in listOf(SessionPhase.CONNECTING, SessionPhase.RECOVERING, SessionPhase.ROUTE_RECOVERING)) {
                assertTrue(session.update("replacement", phase))
                assertTrue(accepts("call", true))
                assertFalse(accepts("call", false))
                assertFalse(accepts("unrelated", true))
            }
            assertTrue(session.update("replacement", SessionPhase.PLAYING))
            assertTrue(session.update("replacement", SessionPhase.RECOVERING))
            assertFalse(accepts("call", true))
            assertTrue(accepts("replacement", false))
        }
    }

    @Test fun aNewInputSwitchKeepsOnlyItsImmediatePredecessor() {
        val session = SessionLifecycle()
        session.begin("call", "host")
        session.update("call", SessionPhase.PLAYING)
        session.pause("call", automatic = false, duplex = true)
        session.finish("call", "paused")
        session.begin("retry", "host", resumingDuplex = true)
        session.update("retry", SessionPhase.RECOVERING)
        assertTrue(session.switchRoute("retry"))
        assertFalse(RouteActionScope.accepts(session, "call", "retry", safetyOnly = true))
        session.finish("retry", "switch")
        session.begin("new input", "host", resumingDuplex = true)
        assertFalse(RouteActionScope.accepts(session, "call", "retry", safetyOnly = true))
        assertTrue(RouteActionScope.accepts(session, "retry", "retry", safetyOnly = true))
        assertFalse(RouteActionScope.accepts(session, "retry", "retry", safetyOnly = false))
    }

    @Test fun stoppedFailedAndFreshConnectionsNeverInheritDuplexActions() {
        for (stop in listOf(true, false)) {
            val session = SessionLifecycle()
            session.begin("call", "host")
            session.update("call", SessionPhase.PLAYING)
            session.pause("call", automatic = false, duplex = true)
            session.finish("call", "paused")
            session.begin("retry", "host", resumingDuplex = true)
            assertEquals("call", session.duplexResumeOrigin)
            if (stop) {
                assertTrue(session.stopping("retry"))
                assertNull(session.duplexResumeOrigin)
            }
            assertTrue(session.finish("retry", "ended", failed = !stop))
            assertNull(session.duplexResumeOrigin)
            session.begin("new", "host")
            assertNull(session.duplexResumeOrigin)
        }
        val playback = SessionLifecycle()
        playback.restorePause("saved")
        playback.begin("new", "host")
        assertNull(playback.duplexResumeOrigin)
    }
}
