package com.maskarauder.micdrop

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class VoiceCommandTest {
    @Test
    fun idleVoiceCommandsCannotAddAudioWhilePairingOrWaitingForConsent() {
        val pending = VoiceCommandState(busyConnecting = true)
        for (action in listOf(VoiceCommandAction.UNMUTE, VoiceCommandAction.UNDEAFEN)) {
            val blocked = VoiceCommandPlanner.plan(action, pending)
            assertNull(blocked.effect)
            assertFalse(blocked.outcome.performed)
            assertEquals("MicDrop setup is in progress. Try again in a moment.", blocked.outcome.message)
            assertTrue(VoiceCommandPlanner.plan(action, pending.copy(busyConnecting = false)).outcome.performed)
            for (phase in listOf(SessionPhase.PAUSED, SessionPhase.PLAYING)) {
                val retained = pending.copy(microphone = liveDuplex(phase, muted = true))
                assertEquals(VoiceCommandPlanner.plan(action, retained.copy(busyConnecting = false)),
                    VoiceCommandPlanner.plan(action, retained))
            }
        }
        val sending = pending.copy(preferences = AudioPreferences(microphoneEnabled = true))
        assertEquals(VoiceCommandEffect.UpdatePreferences(null, false),
            VoiceCommandPlanner.plan(VoiceCommandAction.MUTE, sending).effect)
        assertEquals(VoiceCommandEffect.UpdatePreferences(false, false),
            VoiceCommandPlanner.plan(VoiceCommandAction.DEAFEN, sending).effect)
        assertEquals(VoiceCommandEffect.Stop, VoiceCommandPlanner.plan(VoiceCommandAction.STOP, pending).effect)
    }

    @Test
    fun shortcutConfirmationAndPermissionWaitsKeepBothAudioChoices() {
        val choices = listOf(true, false)
        for (mic in choices) for (listen in choices) {
            val prefs = AudioPreferences(outputEnabled = listen, microphoneEnabled = mic)
            val expected = VoiceStart(7, prefs)
            val prompt = expected.prompt()
            assertEquals(!mic && !listen, prompt.contains("both off"))
            assertEquals(mic, prompt.contains("phone microphone"))
            for (nextMic in choices) for (nextListen in choices) {
                val next = prefs.copy(outputEnabled = nextListen, microphoneEnabled = nextMic)
                assertEquals(next == prefs, expected.refusal(7, next, locked = false) == null)
                assertEquals("Unlock your phone first.", expected.refusal(7, next, locked = true))
                assertTrue(expected.refusal(8, next, locked = false) != null)
            }
            assertNull(expected.refusal(7, prefs.copy(fastRecovery = !prefs.fastRecovery), locked = false))
        }
    }

    @Test
    fun checkTheFinalEffectIfThePhoneLocksWhileTheCommandIsWaiting() {
        for (effect in listOf(
            VoiceCommandEffect.ConnectSaved,
            VoiceCommandEffect.ResumePlayback,
            VoiceCommandEffect.ResumeDuplex,
            VoiceCommandEffect.SetMicrophoneMuted(false),
            VoiceCommandEffect.SetOutputEnabled(true),
            VoiceCommandEffect.SetDeafened(true, true),
            VoiceCommandEffect.SetDeafened(false, false),
            VoiceCommandEffect.UpdatePreferences(false, false),
            VoiceCommandEffect.UpdatePreferences(true, null),
        )) assertTrue("$effect", VoiceCommandPlanner.requiresUnlock(effect))
        for (effect in listOf(
            VoiceCommandEffect.Stop,
            VoiceCommandEffect.PausePlayback,
            VoiceCommandEffect.SetMicrophoneMuted(true),
            VoiceCommandEffect.SetOutputEnabled(false),
            VoiceCommandEffect.SetDeafened(false, true),
            VoiceCommandEffect.SetDeafened(false, null),
        )) assertFalse("$effect", VoiceCommandPlanner.requiresUnlock(effect))
    }

    private fun playingPlayback(outputEnabled: Boolean = true) =
        SessionView(phase = SessionPhase.PLAYING, outputEnabled = outputEnabled)

    private fun pausedPlayback(outputEnabled: Boolean = true) =
        SessionView(phase = SessionPhase.PAUSED, outputEnabled = outputEnabled)

    private fun liveDuplex(
        phase: SessionPhase = SessionPhase.PLAYING,
        muted: Boolean = false,
        changing: Boolean = false,
        outputEnabled: Boolean = true
    ) = MicrophoneView(
        session = SessionView(phase = phase, outputEnabled = outputEnabled),
        muted = muted,
        changing = changing,
        mode = StreamMode.DUPLEX
    )

    private fun liveMicOnly(
        phase: SessionPhase = SessionPhase.PLAYING,
        muted: Boolean = false,
        changing: Boolean = false
    ) = MicrophoneView(
        session = SessionView(phase = phase, outputEnabled = false),
        muted = muted,
        changing = changing,
        mode = StreamMode.MICROPHONE
    )

    @Test
    fun playbackResumeConfirmsAQueuedPlayOrLookupButNotAnImmediateRefusal() {
        val state = SessionLifecycle()
        assertTrue(state.begin("held", "host"))
        assertTrue(state.update("held", SessionPhase.PLAYING))
        assertTrue(state.pause("held", automatic = true))
        assertTrue(state.queuePlay("held"))
        assertNull(state.view.playbackResumeFailureReply())
        val paused = state.view.copy(phase = SessionPhase.PAUSED)
        val wait = UiText.Res(R.string.voice_notice_phase_paused)
        assertEquals(wait, paused.playbackResumeFailureReply()?.uiMessage)
        assertEquals(wait, paused.copy(phase = SessionPhase.INTERRUPTED).playbackResumeFailureReply()?.uiMessage)
        assertNull(paused.copy(phase = SessionPhase.CONNECTING).playbackResumeFailureReply())
        assertNull(paused.copy(phase = SessionPhase.PLAYING).playbackResumeFailureReply())
        val unavailable = UiText.Res(R.string.voice_session_unavailable)
        for (view in listOf(null, paused.copy(phase = SessionPhase.STOPPING), paused.copy(phase = SessionPhase.ENDED))) {
            val reply = requireNotNull(view.playbackResumeFailureReply())
            assertFalse(reply.performed)
            assertEquals(unavailable, reply.uiMessage)
        }
    }

    @Test
    fun duplexResumeConfirmsQueuedPlayAndAcceptedStartsButNotExpiredAttempts() {
        for (elapsed in listOf(299_999L, 300_000L)) {
            val state = SessionLifecycle()
            val window = PauseWindow().apply { retain(1_000L) }
            assertTrue(state.begin("held", "host"))
            assertTrue(state.update("held", SessionPhase.PLAYING))
            assertTrue(state.pause("held", automatic = false, duplex = true))
            assertTrue(state.queuePlay("held"))
            assertNull(state.view.duplexResumeFailure())
            assertTrue(state.finish("held", "Paused."))
            if (window.beginDuplexResume(state, "resumed", "host", 1_000L + elapsed)) {
                assertEquals(299_999L, elapsed)
                assertNull(state.view.duplexResumeFailure())
                assertTrue(state.update("resumed", SessionPhase.PLAYING))
                assertNull(state.view.duplexResumeFailure())
            } else {
                assertEquals(300_000L, elapsed)
                assertTrue(state.stopping("held"))
                assertEquals(UiText.Res(R.string.voice_session_unavailable), state.view.duplexResumeFailure()?.uiMessage)
                val expiry = UiText.Retryable(R.string.mic_pause_expired_action, R.string.mic_pause_expired_no_action, false)
                assertTrue(state.finish("held", "Expired.", uiMessage = expiry))
                assertEquals(UiText.Res(R.string.mic_pause_expired_no_action), state.view.duplexResumeFailure()?.uiMessage)
                val failed = state.view.copy(uiMessage = UiText.Res(R.string.mic_start_failed))
                assertEquals(UiText.Res(R.string.voice_session_unavailable), failed.duplexResumeFailure()?.uiMessage)
            }
        }
    }

    @Test
    fun aDuplexAudioReplyBelongsToThePauseThatAcceptedTheChange() {
        val expiry = UiText.Retryable(R.string.mic_pause_expired_action, R.string.mic_pause_expired_no_action, false)
        val ended = SessionView(SessionPhase.ENDED, uiMessage = expiry)
        for (phase in listOf(SessionPhase.PAUSED, SessionPhase.INTERRUPTED)) {
            val mic = liveDuplex(phase, muted = true, outputEnabled = false)
            val plan = VoiceCommandPlanner.plan(VoiceCommandAction.UNDEAFEN, VoiceCommandState(microphone = mic))
            assertEquals(VoiceCommandEffect.SetDeafened(true, false), plan.effect)
            assertTrue(plan.outcome.performed)
            assertEquals(plan.outcome, plan.afterAudioChange("held", "held") { error("still retained") })
            assertEquals(plan.outcome, plan.afterAudioChange(null, null) { error("no paused owner") })
            val expired = plan.afterAudioChange("held", null) { ended }
            assertFalse(expired.performed)
            assertEquals(UiText.Res(R.string.mic_pause_expired_no_action), expired.uiMessage)
            for (other in listOf(
                plan.afterAudioChange("held", "new") { error("different session") },
                plan.afterAudioChange("held", null) { SessionView(SessionPhase.STOPPING) },
                plan.afterAudioChange("held", null) { ended.copy(uiMessage = UiText.StopEnded(StreamMode.DUPLEX, StopReason.USER)) }
            )) {
                assertFalse(other.performed)
                assertEquals(UiText.Res(R.string.voice_session_unavailable), other.uiMessage)
            }
        }
    }

    @Test
    fun parserAcceptsExpectedVoiceSynonymsAndRejectsUntrustedPayloads() {
        assertEquals(VoiceCommandAction.CONNECT, VoiceCommandParser.parse("connect"))
        assertEquals(VoiceCommandAction.CONNECT, VoiceCommandParser.parse("  Start MicDrop! "))
        assertEquals(VoiceCommandAction.STOP, VoiceCommandParser.parse("disconnect"))
        assertEquals(VoiceCommandAction.PAUSE, VoiceCommandParser.parse("Pause playback"))
        assertEquals(VoiceCommandAction.RESUME, VoiceCommandParser.parse("resume"))
        assertEquals(VoiceCommandAction.MUTE, VoiceCommandParser.parse("Mute microphone"))
        assertEquals(VoiceCommandAction.UNMUTE, VoiceCommandParser.parse("unmute mic"))
        assertEquals(VoiceCommandAction.DEAFEN, VoiceCommandParser.parse("Deafen MicDrop"))
        assertEquals(VoiceCommandAction.UNDEAFEN, VoiceCommandParser.parse("undeafen"))

        assertNull(VoiceCommandParser.parse(null))
        assertNull(VoiceCommandParser.parse(""))
        assertNull(VoiceCommandParser.parse("micdrop-pair://192.168.1.2:9844#secret"))
        assertNull(VoiceCommandParser.parse("https://example.com/connect"))
        assertNull(VoiceCommandParser.parse("connect " + "a".repeat(80)))
        assertNull(VoiceCommandParser.parse("forget"))
    }

    @Test
    fun connectAndResumeHandleIdlePausedAndActiveStates() {
        val idleSaved = VoiceCommandState(hasSavedConnection = true)
        assertEquals(VoiceCommandEffect.ConnectSaved, VoiceCommandPlanner.plan(VoiceCommandAction.CONNECT, idleSaved).effect)
        assertEquals(VoiceCommandEffect.ConnectSaved, VoiceCommandPlanner.plan(VoiceCommandAction.RESUME, idleSaved).effect)

        val idleUnsaved = VoiceCommandState(hasSavedConnection = false)
        val unsavedPlan = VoiceCommandPlanner.plan(VoiceCommandAction.CONNECT, idleUnsaved)
        assertNull(unsavedPlan.effect)
        assertFalse(unsavedPlan.outcome.performed)

        val pausedPlay = VoiceCommandState(session = pausedPlayback(), hasSavedConnection = true)
        assertEquals(VoiceCommandEffect.ResumePlayback, VoiceCommandPlanner.plan(VoiceCommandAction.CONNECT, pausedPlay).effect)
        assertEquals(VoiceCommandEffect.ResumePlayback, VoiceCommandPlanner.plan(VoiceCommandAction.RESUME, pausedPlay).effect)

        val pausedDuplex = VoiceCommandState(microphone = liveDuplex(phase = SessionPhase.PAUSED), hasSavedConnection = true)
        assertEquals(VoiceCommandEffect.ResumeDuplex, VoiceCommandPlanner.plan(VoiceCommandAction.CONNECT, pausedDuplex).effect)
        assertEquals(VoiceCommandEffect.ResumeDuplex, VoiceCommandPlanner.plan(VoiceCommandAction.RESUME, pausedDuplex).effect)

        val alreadyPlaying = VoiceCommandState(session = playingPlayback(), hasSavedConnection = true)
        val playingPlan = VoiceCommandPlanner.plan(VoiceCommandAction.CONNECT, alreadyPlaying)
        assertNull(playingPlan.effect)
        assertTrue(playingPlan.outcome.performed)
    }

    @Test
    fun connectAndResumeReportTheCurrentTransitionWithoutStartingAudio() {
        val responses = listOf(
            SessionPhase.CONNECTING to "MicDrop is already connecting.",
            SessionPhase.SWITCHING to "MicDrop is changing audio devices.",
            SessionPhase.RECOVERING to "MicDrop is restoring the connection.",
            SessionPhase.ROUTE_RECOVERING to "MicDrop is restoring the audio device.",
            SessionPhase.PLAYING to "MicDrop is already connected."
        )
        for ((phase, message) in responses) {
            val states = listOf(
                VoiceCommandState(session = SessionView(phase = phase)),
                VoiceCommandState(microphone = liveDuplex(phase = phase)),
                VoiceCommandState(microphone = liveMicOnly(phase = phase))
            )
            for (state in states) {
                for (action in listOf(VoiceCommandAction.CONNECT, VoiceCommandAction.RESUME)) {
                    val plan = VoiceCommandPlanner.plan(action, state)
                    assertNull(plan.effect)
                    assertTrue(plan.outcome.performed)
                    assertEquals(message, plan.outcome.message)
                }
            }
        }
    }

    @Test
    fun pauseIsListenOnlyAndExplainsDuplexLimit() {
        assertEquals(
            VoiceCommandEffect.PausePlayback,
            VoiceCommandPlanner.plan(VoiceCommandAction.PAUSE, VoiceCommandState(session = playingPlayback())).effect
        )
        assertNull(
            VoiceCommandPlanner.plan(VoiceCommandAction.PAUSE, VoiceCommandState(session = pausedPlayback())).effect
        )
        val duplexPlan = VoiceCommandPlanner.plan(VoiceCommandAction.PAUSE, VoiceCommandState(microphone = liveDuplex()))
        assertNull(duplexPlan.effect)
        assertFalse(duplexPlan.outcome.performed)
        assertTrue(duplexPlan.outcome.message.contains("listen-only"))

        val idlePlan = VoiceCommandPlanner.plan(VoiceCommandAction.PAUSE, VoiceCommandState())
        assertNull(idlePlan.effect)
        assertFalse(idlePlan.outcome.performed)
    }

    @Test
    fun stopCoversActivePausedAndPendingStates() {
        assertEquals(VoiceCommandEffect.Stop, VoiceCommandPlanner.plan(VoiceCommandAction.STOP, VoiceCommandState(session = playingPlayback())).effect)
        assertEquals(VoiceCommandEffect.Stop, VoiceCommandPlanner.plan(VoiceCommandAction.STOP, VoiceCommandState(session = pausedPlayback())).effect)
        assertEquals(VoiceCommandEffect.Stop, VoiceCommandPlanner.plan(VoiceCommandAction.STOP, VoiceCommandState(microphone = liveDuplex())).effect)
        assertEquals(VoiceCommandEffect.Stop, VoiceCommandPlanner.plan(VoiceCommandAction.STOP, VoiceCommandState(busyConnecting = true)).effect)
        assertNull(VoiceCommandPlanner.plan(VoiceCommandAction.STOP, VoiceCommandState()).effect)
    }

    @Test
    fun muteAndUnmuteRespectSessionModeAndIdlePreferences() {
        val unmutedDuplex = VoiceCommandState(microphone = liveDuplex(muted = false))
        assertEquals(VoiceCommandEffect.SetMicrophoneMuted(true), VoiceCommandPlanner.plan(VoiceCommandAction.MUTE, unmutedDuplex).effect)
        assertNull(VoiceCommandPlanner.plan(VoiceCommandAction.UNMUTE, unmutedDuplex).effect)

        val mutedDuplex = VoiceCommandState(microphone = liveDuplex(muted = true))
        assertNull(VoiceCommandPlanner.plan(VoiceCommandAction.MUTE, mutedDuplex).effect)
        assertEquals(VoiceCommandEffect.SetMicrophoneMuted(false), VoiceCommandPlanner.plan(VoiceCommandAction.UNMUTE, mutedDuplex).effect)

        val listenOnly = VoiceCommandState(session = playingPlayback())
        assertTrue(VoiceCommandPlanner.plan(VoiceCommandAction.MUTE, listenOnly).outcome.performed)
        val listenOnlyUnmute = VoiceCommandPlanner.plan(VoiceCommandAction.UNMUTE, listenOnly)
        assertNull(listenOnlyUnmute.effect)
        assertFalse(listenOnlyUnmute.outcome.performed)

        val idleOn = VoiceCommandState(preferences = AudioPreferences(outputEnabled = true, microphoneEnabled = true))
        assertEquals(
            VoiceCommandEffect.UpdatePreferences(outputEnabled = null, microphoneEnabled = false),
            VoiceCommandPlanner.plan(VoiceCommandAction.MUTE, idleOn).effect
        )
        val idleOff = VoiceCommandState(preferences = AudioPreferences(outputEnabled = true, microphoneEnabled = false))
        assertEquals(
            VoiceCommandEffect.UpdatePreferences(outputEnabled = null, microphoneEnabled = true),
            VoiceCommandPlanner.plan(VoiceCommandAction.UNMUTE, idleOff).effect
        )
    }

    @Test
    fun enablingAudioDoesNotPromiseToResumeAHeldSession() {
        for (phase in listOf(SessionPhase.PAUSING, SessionPhase.PAUSED, SessionPhase.INTERRUPTED,
            SessionPhase.CONNECTING, SessionPhase.SWITCHING, SessionPhase.RECOVERING,
            SessionPhase.ROUTE_RECOVERING)) {
            for (enabled in listOf(true, false)) {
                val state = VoiceCommandState(session = SessionView(phase = phase, outputEnabled = enabled))
                val plan = VoiceCommandPlanner.plan(VoiceCommandAction.UNDEAFEN, state)
                assertEquals(if (enabled) null else VoiceCommandEffect.SetOutputEnabled(true), plan.effect)
                assertTrue(plan.outcome.performed)
                assertTrue(plan.outcome.message, plan.outcome.message.contains(phase.label, ignoreCase = true))
                assertFalse(plan.outcome.message.contains("active"))
            }
        }
    }

    @Test
    fun pausedDuplexReportsThePauseForBothCommandsAndPartialChanges() {
        for (muted in listOf(true, false)) {
            val state = VoiceCommandState(microphone = liveDuplex(SessionPhase.PAUSED, muted, outputEnabled = !muted))
            val unmute = VoiceCommandPlanner.plan(VoiceCommandAction.UNMUTE, state)
            val undeafen = VoiceCommandPlanner.plan(VoiceCommandAction.UNDEAFEN, state)
            assertEquals(if (muted) VoiceCommandEffect.SetMicrophoneMuted(false) else null, unmute.effect)
            assertEquals(if (muted) VoiceCommandEffect.SetDeafened(true, false) else null, undeafen.effect)
            for (plan in listOf(unmute, undeafen)) {
                assertTrue(plan.outcome.performed)
                assertTrue(plan.outcome.message.contains("paused", ignoreCase = true))
                assertFalse(plan.outcome.message.contains("active"))
            }
        }
        val changing = VoiceCommandState(microphone = liveDuplex(SessionPhase.PAUSING, true, true, false))
        val partial = VoiceCommandPlanner.plan(VoiceCommandAction.UNDEAFEN, changing)
        assertEquals(VoiceCommandEffect.SetDeafened(true, null), partial.effect)
        assertFalse(partial.outcome.performed)
        assertTrue(partial.outcome.message.contains("pausing", ignoreCase = true))
        assertTrue(partial.outcome.message.contains("Try Unmute"))
        assertFalse(partial.outcome.message.contains("Restored"))
    }

    @Test
    fun undeafenDistinguishesUserSilenceFromAReceiverHold() {
        val gate = AudioOutputGate()
        gate.request(false)
        fun plan(hostMuted: Boolean = false, hostDeafened: Boolean = false,
            shared: Boolean = false, changing: Boolean = false): VoiceCommandPlan {
            val holds = AudioHolds.from(sharedHold = shared, desiredMuted = true,
                appliedMuted = true, playback = gate)
            val session = playingPlayback(gate.enabled).copy(audioHolds = holds,
                hostMuted = hostMuted, hostDeafened = hostDeafened)
            val mic = liveDuplex(muted = true, changing = changing).copy(session = session)
            return VoiceCommandPlanner.plan(VoiceCommandAction.UNDEAFEN, VoiceCommandState(microphone = mic))
        }

        val enabled = "Enabled desktop audio and microphone on this phone."
        assertEquals(enabled, plan().outcome.message)
        assertEquals(VoiceCommandEffect.SetDeafened(true, false), plan().effect)
        assertEquals("$enabled Muted by computer.", plan(hostMuted = true).outcome.message)
        assertEquals("$enabled Deafened by computer.", plan(hostDeafened = true).outcome.message)
        assertEquals("$enabled Muted and deafened by computer.", plan(true, true).outcome.message)
        val partial = plan(hostMuted = true, hostDeafened = true, changing = true)
        assertFalse(partial.outcome.performed)
        assertEquals(VoiceCommandEffect.SetDeafened(true, null), partial.effect)
        assertTrue(partial.outcome.message.endsWith("Deafened by computer."))
        assertTrue(plan(shared = true).outcome.message.contains("Playback and microphone are paused"))
        gate.hold()
        assertTrue(plan().outcome.message.contains("Playback is paused"))
        gate.verified()
        assertTrue(gate.muted)
        assertEquals(enabled, plan().outcome.message)
        gate.stop()
        gate.verified()
        assertTrue(plan().outcome.message.contains("Playback is paused"))
    }

    @Test
    fun audioRepliesAccountForOnlyTheRelevantRouteAndHostControls() {
        val route = playingPlayback(false).copy(outputPause = OutputPause.BLUETOOTH)
        val output = VoiceCommandPlanner.plan(VoiceCommandAction.UNDEAFEN, VoiceCommandState(session = route))
        assertTrue(output.outcome.message.contains("Playback is paused"))
        val host = playingPlayback(false).copy(hostMuted = true, hostDeafened = true)
        val duplex = VoiceCommandState(microphone = liveDuplex(muted = true).copy(session = host))
        val unmute = VoiceCommandPlanner.plan(VoiceCommandAction.UNMUTE, duplex)
        assertTrue(unmute.outcome.message.contains("Muted by computer"))
        val both = VoiceCommandPlanner.plan(VoiceCommandAction.UNDEAFEN, duplex)
        assertTrue(both.outcome.message.contains("Muted and deafened by computer"))
        val playback = VoiceCommandPlanner.plan(VoiceCommandAction.UNDEAFEN, VoiceCommandState(session = host))
        assertTrue(playback.outcome.message.contains("Deafened by computer"))
        val micHold = playingPlayback().copy(audioHolds = AudioHolds(microphone = true, output = false))
        val mic = VoiceCommandState(microphone = liveDuplex().copy(session = micHold))
        val held = VoiceCommandPlanner.plan(VoiceCommandAction.UNMUTE, mic)
        assertTrue(held.outcome.message.contains("Microphone is paused"))
        val sharedHold = playingPlayback().copy(audioHolds = AudioHolds(microphone = true, output = true))
        val headset = VoiceCommandState(microphone = liveDuplex().copy(session = sharedHold))
        val shared = VoiceCommandPlanner.plan(VoiceCommandAction.UNDEAFEN, headset)
        assertTrue(shared.outcome.message.contains("Playback and microphone are paused"))
    }

    @Test
    fun discordStyleDeafenAndUndeafenAffectBothDesktopAudioAndMic() {
        val activeDuplex = VoiceCommandState(microphone = liveDuplex(muted = false, outputEnabled = true))
        val deafen = VoiceCommandPlanner.plan(VoiceCommandAction.DEAFEN, activeDuplex)
        assertEquals(VoiceCommandEffect.SetDeafened(outputEnabled = false, microphoneMuted = true), deafen.effect)
        assertTrue(deafen.outcome.performed)

        val deafenedDuplex = VoiceCommandState(microphone = liveDuplex(muted = true, outputEnabled = false))
        assertNull(VoiceCommandPlanner.plan(VoiceCommandAction.DEAFEN, deafenedDuplex).effect)
        val undeafen = VoiceCommandPlanner.plan(VoiceCommandAction.UNDEAFEN, deafenedDuplex)
        assertEquals(VoiceCommandEffect.SetDeafened(outputEnabled = true, microphoneMuted = false), undeafen.effect)
        assertTrue(undeafen.outcome.performed)

        val changingDuplex = VoiceCommandState(microphone = liveDuplex(muted = true, changing = true, outputEnabled = false))
        val partialUndeafen = VoiceCommandPlanner.plan(VoiceCommandAction.UNDEAFEN, changingDuplex)
        assertEquals(VoiceCommandEffect.SetDeafened(outputEnabled = true, microphoneMuted = null), partialUndeafen.effect)
        assertFalse(partialUndeafen.outcome.performed)

        val playbackAudible = VoiceCommandState(session = playingPlayback(outputEnabled = true))
        assertEquals(VoiceCommandEffect.SetOutputEnabled(false), VoiceCommandPlanner.plan(VoiceCommandAction.DEAFEN, playbackAudible).effect)
        val playbackSilenced = VoiceCommandState(session = playingPlayback(outputEnabled = false))
        assertEquals(VoiceCommandEffect.SetOutputEnabled(true), VoiceCommandPlanner.plan(VoiceCommandAction.UNDEAFEN, playbackSilenced).effect)

        val micOnlyLive = VoiceCommandState(microphone = liveMicOnly(muted = false))
        assertEquals(VoiceCommandEffect.SetMicrophoneMuted(true), VoiceCommandPlanner.plan(VoiceCommandAction.DEAFEN, micOnlyLive).effect)
        val micOnlyMuted = VoiceCommandState(microphone = liveMicOnly(muted = true))
        assertEquals(VoiceCommandEffect.SetMicrophoneMuted(false), VoiceCommandPlanner.plan(VoiceCommandAction.UNDEAFEN, micOnlyMuted).effect)

        val idleActive = VoiceCommandState(preferences = AudioPreferences(outputEnabled = true, microphoneEnabled = true))
        assertEquals(
            VoiceCommandEffect.UpdatePreferences(outputEnabled = false, microphoneEnabled = false),
            VoiceCommandPlanner.plan(VoiceCommandAction.DEAFEN, idleActive).effect
        )
        val idleDeafened = VoiceCommandState(preferences = AudioPreferences(outputEnabled = false, microphoneEnabled = false))
        assertEquals(
            VoiceCommandEffect.UpdatePreferences(outputEnabled = true, microphoneEnabled = true),
            VoiceCommandPlanner.plan(VoiceCommandAction.UNDEAFEN, idleDeafened).effect
        )
    }

    @Test
    fun pairingInProgressReportsSetupAndNeverPromptsForInvitation() {
        val states = listOf(
            VoiceCommandState(hasSavedConnection = false, busyConnecting = true),
            VoiceCommandState(hasSavedConnection = true, busyConnecting = true),
            VoiceCommandState(session = pausedPlayback(), busyConnecting = true),
            VoiceCommandState(microphone = liveDuplex(phase = SessionPhase.PAUSED), busyConnecting = true)
        )
        for (state in states) {
            for (action in listOf(VoiceCommandAction.CONNECT, VoiceCommandAction.RESUME)) {
                val plan = VoiceCommandPlanner.plan(action, state)
                assertNull(plan.effect)
                assertFalse(plan.outcome.performed)
                assertTrue(plan.outcome.message.contains("setup"))
                assertFalse(VoiceCommandPlanner.shouldPromptForInvitation(action, state, plan))
            }
            val stopPlan = VoiceCommandPlanner.plan(VoiceCommandAction.STOP, state)
            assertEquals(VoiceCommandEffect.Stop, stopPlan.effect)
            assertFalse(VoiceCommandPlanner.shouldPromptForInvitation(VoiceCommandAction.STOP, state, stopPlan))
        }

        val idleUnsaved = VoiceCommandState(hasSavedConnection = false, busyConnecting = false)
        val unsavedPlan = VoiceCommandPlanner.plan(VoiceCommandAction.CONNECT, idleUnsaved)
        assertTrue(VoiceCommandPlanner.shouldPromptForInvitation(VoiceCommandAction.CONNECT, idleUnsaved, unsavedPlan))
    }

    @Test
    fun unlockPolicyProtectsAudioEnablingCommandsWhileKeepingEmergencyControlsAvailable() {
        assertTrue(VoiceCommandPlanner.requiresUnlock(VoiceCommandAction.CONNECT))
        assertTrue(VoiceCommandPlanner.requiresUnlock(VoiceCommandAction.RESUME))
        assertTrue(VoiceCommandPlanner.requiresUnlock(VoiceCommandAction.UNMUTE))
        assertTrue(VoiceCommandPlanner.requiresUnlock(VoiceCommandAction.UNDEAFEN))

        assertFalse(VoiceCommandPlanner.requiresUnlock(VoiceCommandAction.STOP))
        assertFalse(VoiceCommandPlanner.requiresUnlock(VoiceCommandAction.PAUSE))
        assertFalse(VoiceCommandPlanner.requiresUnlock(VoiceCommandAction.MUTE))
        assertFalse(VoiceCommandPlanner.requiresUnlock(VoiceCommandAction.DEAFEN))
    }
}
