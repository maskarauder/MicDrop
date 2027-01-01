package com.maskarauder.micdrop

import android.media.AudioDeviceInfo
import org.junit.Assert.*
import org.junit.Test

class MicrophoneViewTest {
    @Test fun deafenClosesBothDirectionsBeforeOneSaveAndNeverStartsAPausedWorker() {
        for (phase in listOf(SessionPhase.PLAYING, SessionPhase.RECOVERING, SessionPhase.PAUSED,
                SessionPhase.PAUSING, SessionPhase.INTERRUPTED)) {
            for (muted in listOf(false, true)) {
                val view = MicrophoneView(SessionView(phase), muted, changing = true, mode = StreamMode.DUPLEX)
                val plan = VoiceCommandPlanner.plan(VoiceCommandAction.DEAFEN, VoiceCommandState(microphone = view))
                val effect = plan.effect as VoiceCommandEffect.SetDeafened
                assertFalse(effect.outputEnabled)
                val events = mutableListOf<String>()
                view.applyDeafen(effect.microphoneMuted == true, { events.add("mute") }, { events.add("silence") }) {
                    assertEquals(!muted, it)
                    events.add("save")
                }
                val expected = when {
                    phase != SessionPhase.PLAYING && phase != SessionPhase.RECOVERING -> listOf("save")
                    muted -> listOf("silence", "save")
                    else -> listOf("mute", "silence", "save")
                }
                assertEquals(phase.name, expected, events)
            }
        }
    }

    @Test fun activeMuteClosesTheGateBeforeSavingButUnmuteStillWaitsForTheSave() {
        for (mode in listOf(StreamMode.MICROPHONE, StreamMode.DUPLEX)) {
            for (value in listOf(true, false)) {
                val view = MicrophoneView(SessionView(SessionPhase.PLAYING), muted = !value, mode = mode)
                assertTrue(view.canSetMuted(value))
                val events = mutableListOf<String>()
                view.applyMute(value, { events.add("request $it") }) { events.add("save") }
                val expected = if (value) listOf("request true", "save") else listOf("save", "request false")
                assertEquals(mode.name, expected, events)
            }
        }
    }

    @Test fun muteCancelsPendingUnmuteBeforeSavingAndPausedEditsNeverReachTheWorker() {
        for (phase in listOf(SessionPhase.CONNECTING, SessionPhase.SWITCHING, SessionPhase.RECOVERING,
                SessionPhase.ROUTE_RECOVERING, SessionPhase.PAUSING, SessionPhase.INTERRUPTED, SessionPhase.PAUSED)) {
            val pending = phase !in listOf(SessionPhase.INTERRUPTED, SessionPhase.PAUSED)
            val view = MicrophoneView(SessionView(phase), muted = false, changing = pending, mode = StreamMode.DUPLEX)
            assertTrue(view.canSetMuted(true))
            val events = mutableListOf<String>()
            view.applyMute(true, { events.add("request $it") }) { events.add("save") }
            if (phase in listOf(SessionPhase.PAUSED, SessionPhase.INTERRUPTED, SessionPhase.PAUSING)) {
                assertEquals(listOf("save"), events)
                if (!pending) view.copy(muted = true).applyMute(false, { fail() }) { events.add("save") }
                assertEquals(if (pending) 1 else 2, events.size)
            } else assertEquals(phase.name, listOf("request true", "save"), events)
        }
    }

    @Test fun computerMuteAndDeafenDescribeSeparateDirectionsWithoutChangingPhoneControls() {
        for (mode in listOf(StreamMode.MICROPHONE, StreamMode.DUPLEX)) {
            val state = SessionLifecycle()
            assertTrue(state.begin("a", "computer"))
            assertTrue(state.update("a", SessionPhase.PLAYING))
            fun status(hostMute: Boolean, deafen: Boolean): String {
                assertTrue(state.update("a", hostMuted = hostMute, hostDeafened = deafen))
                val view = MicrophoneView(state.view, muted = false, mode = mode)
                assertTrue(view.canSetMuted(true))
                assertFalse(view.canSetMuted(false))
                assertFalse(view.canResume)
                assertFalse(view.microphonePaused)
                return view.notificationText()
            }
            val duplex = mode.playback
            val live = if (duplex) "Listening · sending built-in microphone" else "Sending built-in microphone to computer"
            assertEquals(live, status(false, false))
            assertEquals("Mic sending · muted on PC" + if (duplex) " · Listening" else "", status(true, false))
            assertEquals("Mic sending · muted on PC" + if (duplex) " · PC audio silenced" else "", status(true, true))
            assertEquals(if (duplex) "PC audio silenced · sending built-in microphone" else live, status(false, true))
            assertEquals(live, status(false, false))
        }
    }

    @Test fun computerFlagsOnlyDescribeLiveDirectionsAndNeverClaimLocalMuteStoppedCapture() {
        val session = SessionView(SessionPhase.PLAYING, hostMuted = true, hostDeafened = true)
        val live = MicrophoneView(session, muted = false, mode = StreamMode.DUPLEX)
        val noOutput = live.copy(session = session.copy(outputEnabled = false))
        assertEquals("Mic sending · muted on PC", noOutput.notificationText())
        assertEquals("Microphone muted", noOutput.copy(muted = true).notificationText())
        assertEquals("Microphone muted", live.copy(mode = StreamMode.MICROPHONE, muted = true).notificationText())
        assertEquals("PC audio silenced · microphone muted", live.copy(muted = true).notificationText())
        val paused = live.copy(session = session.copy(audioHolds = AudioHolds(true, false)))
        assertEquals("PC audio silenced · microphone paused", paused.notificationText())
        val blocked = live.copy(session = session.copy(outputPause = OutputPause.FOCUS))
        assertEquals("Mic sending · muted on PC · Playback paused", blocked.notificationText())
        assertEquals("Playback paused · microphone muted", blocked.copy(muted = true).notificationText())
        assertEquals("Configuring playback and microphone", live.copy(changing = true).notificationText())

        for (phase in SessionPhase.entries.filter { it != SessionPhase.PLAYING }) {
            val view = live.copy(session = session.copy(phase = phase))
            assertEquals(phase.name, view.copy(session = SessionView(phase)).notificationText(), view.notificationText())
        }
    }

    @Test fun recoveryReportsPausedAudioWithoutChangingMuteOutputOrResumeActions() {
        for (phase in listOf(SessionPhase.RECOVERING, SessionPhase.ROUTE_RECOVERING)) {
            for (mode in listOf(StreamMode.DUPLEX, StreamMode.MICROPHONE)) {
                for (enabled in listOf(true, false)) for (muted in listOf(true, false)) {
                    val playback = mode.playback && enabled
                    val session = SessionView(phase, outputEnabled = playback)
                    val view = MicrophoneView(session, muted, mode = mode)
                    assertEquals(playback, session.outputPaused)
                    assertEquals(!muted, view.microphonePaused)
                    assertTrue(view.canSetMuted(!muted))
                    assertFalse(view.canResume)
                    val status = view.notificationText()
                    assertTrue(status.startsWith(phase.label))
                    assertTrue(status.contains(if (muted) "microphone muted" else "microphone paused"))
                    assertEquals(playback, status.contains("playback paused"))
                    assertEquals(mode.playback && !enabled, status.contains("playback off"))
                    assertFalse(status.contains("listening", ignoreCase = true))
                    assertFalse(status.contains("sending", ignoreCase = true))

                    val resumed = view.copy(session = session.copy(phase = SessionPhase.PLAYING))
                    assertFalse(resumed.microphonePaused)
                    assertFalse(resumed.session.outputPaused)
                    assertEquals(playback, resumed.session.outputEnabled)
                    assertEquals(muted, resumed.muted)
                }
            }
        }
    }

    @Test fun restoredHeadsetClearsBothHoldsBeforeTheNextStatusPoll() {
        val recovering = SessionView(SessionPhase.ROUTE_RECOVERING)
        val restored = MicrophoneView(recovering.copy(audioHolds = AudioHolds(false, false)),
            muted = false, mode = StreamMode.DUPLEX, input = MicrophoneSelection(MicrophoneKind.SCO))
        assertFalse(restored.session.outputPaused)
        assertFalse(restored.microphonePaused)
        assertEquals("Listening · sending Bluetooth SCO microphone", restored.notificationText())
        assertFalse(restored.canResume)
        assertEquals("Listening · microphone muted", restored.copy(muted = true).notificationText())
        assertTrue(restored.copy(session = recovering).microphonePaused)
    }

    @Test fun switchingPlaybackDuringNetworkRecoveryPreservesIndependentGateReadouts() {
        val switching = SessionView(SessionPhase.SWITCHING)
        fun view(holds: AudioHolds, muted: Boolean = false) =
            MicrophoneView(switching.copy(audioHolds = holds), muted, mode = StreamMode.DUPLEX)

        val held = view(AudioHolds(true, true))
        assertTrue(held.microphonePaused)
        assertTrue(held.session.outputPaused)
        assertEquals("Playback paused · microphone paused", held.notificationText())
        assertFalse(held.canResume)
        assertTrue(held.canSetMuted(true))
        assertEquals("Playback paused · microphone muted", view(AudioHolds(true, true), muted = true).notificationText())

        val outputOnly = view(AudioHolds(false, true))
        assertFalse(outputOnly.microphonePaused)
        assertTrue(outputOnly.session.outputPaused)
        assertEquals("Playback paused · sending built-in microphone", outputOnly.notificationText())
        val released = view(AudioHolds(false, false))
        assertFalse(released.session.outputPaused)
        assertEquals("Listening · sending built-in microphone", released.notificationText())

        // A microphone replacement has closed its old receiver and has no live hold snapshot.
        val replacing = MicrophoneView(switching, muted = false, changing = true, mode = StreamMode.DUPLEX)
        assertEquals("Changing audio device · audio gated", replacing.notificationText())
    }

    @Test fun outputOnlyHoldLeavesMicrophoneStatusIndependent() {
        for (hold in listOf(OutputPause.FOCUS, OutputPause.SELECTED_BLUETOOTH)) {
            val view = MicrophoneView(SessionView(SessionPhase.PLAYING, outputPause = hold),
                muted = false, mode = StreamMode.DUPLEX)
            assertTrue(view.session.outputPaused)
            assertFalse(view.microphonePaused)
            assertEquals("Playback paused · sending built-in microphone", view.notificationText())
            assertEquals("Playback paused · microphone muted", view.copy(muted = true).notificationText())
        }
    }

    @Test fun networkReleaseCanResumeListeningBeforeVerifiedMicrophoneOrHeadsetAudio() {
        for (phase in listOf(SessionPhase.RECOVERING, SessionPhase.PLAYING)) {
            for (muted in listOf(false, true)) for (headset in listOf(false, true)) {
                // suspendNetworkAudio stopped capture. The healthy status poll
                // can finish before the next worker pass applies the request.
                val gate = AudioOutputGate(held = headset)
                val holds = AudioHolds.from(sharedHold = false, desiredMuted = muted,
                    appliedMuted = true, playback = gate)
                val view = MicrophoneView(SessionView(phase, audioHolds = holds), muted,
                    mode = StreamMode.DUPLEX)
                assertEquals(!muted, view.microphonePaused)
                assertEquals(headset, view.session.outputPaused)
                assertTrue(view.canSetMuted(!muted))
                assertFalse(view.canResume)
                val text = view.notificationText()
                assertEquals(!headset, text.contains("Listening"))
                assertTrue(text.contains(if (muted) "microphone muted" else "microphone paused"))
                assertFalse(text.contains("sending"))

                gate.verified()
                val verified = AudioHolds.from(sharedHold = false, desiredMuted = muted,
                    appliedMuted = muted, playback = gate)
                val resumed = view.copy(session = view.session.copy(audioHolds = verified))
                assertFalse(resumed.microphonePaused)
                assertFalse(resumed.session.outputPaused)
                assertEquals(!muted, resumed.notificationText().contains("sending"))
            }
        }
    }

    @Test fun unpluggingARequiredPortWhilePausedRequiresAChoiceBeforeResume() {
        val type = AudioDeviceInfo.TYPE_USB_HEADSET
        val removed = listOf(RemovedAudioPort(31, type, true, true))
        val input = MicrophoneSelection(MicrophoneKind.USB, 31, type).afterRemoval(removed)
        val output = OutputSelection(OutputKind.USB, 31, type).afterRemoval(removed)
        for (phase in listOf(SessionPhase.PAUSING, SessionPhase.PAUSED, SessionPhase.INTERRUPTED)) {
            val ready = MicrophoneView(SessionView(phase), muted = false, mode = StreamMode.DUPLEX)
            val lostInput = ready.copy(input = input)
            val lostOutput = ready.copy(session = ready.session.copy(outputSelection = output))
            for ((view, device) in listOf(lostInput to "input", lostOutput to "output")) {
                assertFalse(view.canResume)
                assertTrue(view.notificationText().contains(device))
                assertTrue(view.ownsSession)
                assertTrue(view.microphonePaused)
                assertTrue(view.canSetMuted(true))
                assertEquals(phase != SessionPhase.PAUSING, view.canChooseInput)
            }
            // A headset microphone supplies its own communication output.
            assertTrue(lostOutput.copy(input = MicrophoneSelection(MicrophoneKind.SCO, 9,
                AudioDeviceInfo.TYPE_BLUETOOTH_SCO)).canResume)
            // Choosing a direct microphone also validates the output.
            val lostBoth = lostOutput.copy(input = input)
            assertTrue(lostBoth.needsResumeOutput)
            assertTrue(lostBoth.notificationText().contains("output"))
            assertFalse(lostInput.needsResumeOutput)
            assertTrue(lostInput.copy(input = MicrophoneSelection()).canResume)
        }
    }

    @Test fun voiceConnectDoesNotPromiseToResumeAnInvalidatedDuplexInput() {
        val view = MicrophoneView(SessionView(SessionPhase.PAUSED), mode = StreamMode.DUPLEX,
            input = MicrophoneSelection(MicrophoneKind.WIRED, -1, 0))
        for (action in listOf(VoiceCommandAction.CONNECT, VoiceCommandAction.RESUME)) {
            val plan = VoiceCommandPlanner.plan(action, VoiceCommandState(microphone = view, hasSavedConnection = true))
            assertNull(plan.effect)
            assertFalse(plan.outcome.performed)
            assertTrue(plan.outcome.message.contains("input"))
        }
    }

    @Test fun removalCancelsQueuedPlayAndFocusReturnWithoutDiscardingThePauseOrWindowsReceipt() {
        for (event in listOf("queued", "focus", "interrupted", "manual")) {
            val state = SessionLifecycle()
            val window = PauseWindow()
            assertTrue(state.begin("session", "host"))
            assertTrue(state.pause("session", automatic = event != "manual", duplex = true))
            window.retain(10)
            val receipt = "\nWindows acknowledged Stop."
            if (event == "queued") assertTrue(state.queuePlay("session"))
            if (event == "focus") assertFalse(state.focusGained())
            if (event == "interrupted" || event == "manual") assertTrue(state.finish("session", "Stopped." + receipt))
            val lost = MicrophoneView(state.view, mode = StreamMode.DUPLEX,
                input = MicrophoneSelection(MicrophoneKind.USB, -1, 0))
            assertFalse(state.cancelInvalidResume(lost.copy(input = MicrophoneSelection())))
            assertEquals(event != "manual", state.cancelInvalidResume(lost))
            if (state.view.phase == SessionPhase.PAUSING) assertTrue(state.finish("session", "Stopped." + receipt))
            assertFalse(state.playAfterPause || state.resumeOnFocus || state.focusReturned || state.focusGained())
            assertEquals(SessionPhase.PAUSED, state.view.phase)
            val blocked = lost.copy(session = state.view).withResumeNotice()
            assertEquals(blocked.resumeIssue + receipt, blocked.session.message)
            assertTrue(MicrophoneView(state.view, mode = StreamMode.DUPLEX).canResume)
            assertEquals(duplexPausedMessage(false) + receipt, state.view.message)
            assertFalse(window.beginDuplexResume(state, "late", "host", 10 + window.limitMs))
            assertEquals("session", state.token)
        }
    }

    @Test fun delayedCleanupAndRepeatedFocusLossCannotExtendTheResumeWindow() {
        val window = PauseWindow()
        window.retain(1_000)
        window.retain(120_000) // A repeated loss must not renew the original consent.
        assertFalse(window.expired(300_999))
        // Android may return focus after sleep before its Handler cleanup runs.
        assertTrue(window.expired(301_000))
        assertTrue(window.expired(3_600_000))
        window.clear()
        assertFalse(window.expired(3_600_000))
        window.retain(3_600_000)
        assertFalse(window.expired(3_899_999))
        assertTrue(window.expired(3_900_000))
    }

    @Test fun pausedDuplexRetainsOwnershipAndResumeButCannotStartAMicrophoneOnlySession() {
        for (phase in listOf(SessionPhase.PAUSING, SessionPhase.PAUSED, SessionPhase.INTERRUPTED)) {
            val duplex = MicrophoneView(SessionView(phase), muted = false,
                changing = phase == SessionPhase.PAUSING, mode = StreamMode.DUPLEX)
            assertTrue(duplex.ownsSession)
            assertTrue(duplex.canResume)
            assertTrue(duplex.canSetMuted(true))
            assertFalse(duplex.copy(mode = StreamMode.MICROPHONE).canResume)
            if (phase != SessionPhase.PAUSING) assertTrue(duplex.copy(muted = true).canSetMuted(false))
        }
        for (phase in listOf(SessionPhase.IDLE, SessionPhase.ENDED, SessionPhase.STOPPING, SessionPhase.CONNECTING))
            assertFalse(MicrophoneView(SessionView(phase), mode = StreamMode.DUPLEX).canResume)
    }

    @Test fun repeatedNotificationCommandsCannotGateAudioOrLeaveControlPending() {
        for (phase in listOf(SessionPhase.PLAYING, SessionPhase.RECOVERING)) {
            for (muted in listOf(true, false)) {
                val view = MicrophoneView(SessionView(phase), muted)
                assertFalse(view.canSetMuted(muted))
                assertTrue(view.canSetMuted(!muted))
                val pending = view.copy(changing = true)
                assertFalse(pending.canSetMuted(muted))
                assertFalse(pending.canSetMuted(false)) // A pending Mute still blocks Unmute.
            }
        }
    }

    @Test fun localMuteCanCancelUnmuteAcrossNetworkRecoveryBeforeCaptureOpens() {
        for (mode in listOf(StreamMode.MICROPHONE, StreamMode.DUPLEX)) {
            for (phase in listOf(SessionPhase.RECOVERING, SessionPhase.PLAYING)) {
                val control = MicrophoneMuteControl(initiallyMuted = true)
                val held = MicrophoneView(SessionView(SessionPhase.RECOVERING), muted = true, mode = mode)
                assertTrue(held.canSetMuted(false))
                control.request(false)

                // A healthy status can publish PLAYING before the worker applies Unmute.
                if (phase == SessionPhase.PLAYING) control.retry()
                val pending = held.copy(session = SessionView(phase), muted = false, changing = true)
                assertFalse(pending.offersPhoneControlMute(permissionGranted = true, phoneEnabledCapture = true))
                assertTrue("$mode $phase", pending.canSetMuted(true))
                control.request(true)
                assertFalse(pending.copy(muted = true).canSetMuted(false))

                if (phase == SessionPhase.RECOVERING) control.retry()
                assertEquals(true, control.beginApply(appliedMuted = true))
                assertNull(control.beginApply(appliedMuted = true))
            }
        }
    }

    @Test fun previousNotificationCanStillMuteItsReplacementDuringInitialRecovery() {
        val pending = MicrophoneView(SessionView(SessionPhase.RECOVERING), muted = false, changing = true)
        fun allowed(origin: String, mute: Boolean) =
            RouteActionScope.accepts("new", origin, "old", pending.session.phase, safetyOnly = mute) &&
                pending.canSetMuted(mute)
        assertTrue(allowed("old", true))
        assertTrue(allowed("new", true))
        assertFalse(allowed("unrelated", true))
        assertFalse(allowed("old", false))
    }

    @Test fun setupStopAndInactiveStatesRejectMuteActions() {
        for (phase in SessionPhase.entries.filter { it !in listOf(SessionPhase.PLAYING, SessionPhase.RECOVERING,
                SessionPhase.ROUTE_RECOVERING, SessionPhase.CONNECTING, SessionPhase.SWITCHING) }) {
            for (muted in listOf(true, false)) {
                val view = MicrophoneView(SessionView(phase), muted)
                assertFalse(view.canSetMuted(true))
                assertFalse(view.canSetMuted(false))
            }
        }
    }

    @Test fun inputChoicesRequireAnExistingNegotiatedMicrophoneAndNoOverlappingSetup() {
        for (phase in SessionPhase.entries) {
            val available = phase in listOf(SessionPhase.PLAYING, SessionPhase.RECOVERING,
                SessionPhase.ROUTE_RECOVERING, SessionPhase.PAUSED, SessionPhase.INTERRUPTED)
            val mic = MicrophoneView(SessionView(phase), mode = StreamMode.DUPLEX)
            assertEquals(available, mic.canChooseInput)
            assertFalse(mic.copy(mode = StreamMode.PLAYBACK).canChooseInput)
        }
    }

    @Test fun muteCanCancelCaptureDuringSetupAndInputReplacementButCannotStartIt() {
        for (phase in listOf(SessionPhase.CONNECTING, SessionPhase.SWITCHING)) {
            val changing = MicrophoneView(SessionView(phase), muted = false, changing = true)
            assertTrue(changing.canSetMuted(true))
            assertFalse(changing.copy(muted = true).canSetMuted(false))
            assertFalse(changing.copy(session = SessionView(SessionPhase.STOPPING)).canSetMuted(true))
        }
    }

    @Test fun windowsCanUnmuteOnlyCaptureThisPhoneEnabledWhilePermissionIsGranted() {
        for (phase in listOf(SessionPhase.PLAYING, SessionPhase.RECOVERING, SessionPhase.ROUTE_RECOVERING)) {
            val unmuted = MicrophoneView(SessionView(phase), muted = false)
            // Mute keeps its authority without either Unmute term.
            for (granted in listOf(true, false)) for (enabled in listOf(true, false))
                assertTrue("$phase", unmuted.offersPhoneControlMute(granted, enabled))
            val muted = unmuted.copy(muted = true)
            assertTrue("$phase", muted.offersPhoneControlMute(permissionGranted = true, phoneEnabledCapture = true))
            assertFalse("$phase", muted.offersPhoneControlMute(permissionGranted = false, phoneEnabledCapture = true))
            assertFalse("$phase", muted.offersPhoneControlMute(permissionGranted = true, phoneEnabledCapture = false))
            assertFalse("$phase", muted.offersPhoneControlMute(permissionGranted = false, phoneEnabledCapture = false))
            // A local change in flight hides the field in both directions.
            assertFalse("$phase", muted.copy(changing = true).offersPhoneControlMute(true, true))
            assertFalse("$phase", unmuted.copy(changing = true).offersPhoneControlMute(true, true))
            assertFalse("$phase", muted.copy(mode = StreamMode.PLAYBACK).offersPhoneControlMute(true, true))
        }
    }

    @Test fun aMuteDuringSetupNeverLetsWindowsStartTheFirstCapture() {
        val connecting = MicrophoneView(SessionView(SessionPhase.CONNECTING), muted = false, changing = true)
        assertTrue(connecting.canSetMuted(true))
        assertFalse(connecting.offersPhoneControlMute(true, false))
        // The session then reaches Playing muted with capture never opened.
        val playing = MicrophoneView(SessionView(SessionPhase.PLAYING), muted = true)
        assertTrue(playing.canSetMuted(false)) // The phone itself can still unmute.
        assertFalse(playing.offersPhoneControlMute(permissionGranted = true, phoneEnabledCapture = false))
        assertTrue(playing.offersPhoneControlMute(permissionGranted = true, phoneEnabledCapture = true))
        for (phase in listOf(SessionPhase.CONNECTING, SessionPhase.SWITCHING))
            assertFalse(MicrophoneView(SessionView(phase), muted = true).offersPhoneControlMute(true, true))
    }

    @Test fun inactiveAndStoppingSessionsOfferWindowsNoMuteField() {
        for (phase in SessionPhase.entries.filter { it !in listOf(SessionPhase.PLAYING, SessionPhase.RECOVERING,
                SessionPhase.ROUTE_RECOVERING, SessionPhase.CONNECTING, SessionPhase.SWITCHING) }) {
            for (muted in listOf(true, false))
                assertFalse("$phase", MicrophoneView(SessionView(phase), muted).offersPhoneControlMute(true, true))
        }
    }

    @Test fun muteCanOverrideAnUnmuteWhileTheHeadsetIsBeingRestored() {
        val pending = MicrophoneView(SessionView(SessionPhase.ROUTE_RECOVERING), muted = false, changing = true)
        assertTrue(pending.canSetMuted(true))
        assertFalse(pending.canSetMuted(false))
        val muted = pending.copy(muted = true)
        assertFalse(muted.canSetMuted(true))
        assertFalse(muted.canSetMuted(false))
        assertTrue(muted.copy(changing = false).canSetMuted(false))
        assertFalse(pending.copy(session = SessionView(SessionPhase.STOPPING)).canSetMuted(true))
    }
}
