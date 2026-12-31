package com.maskarauder.micdrop

import org.junit.Assert.*
import org.junit.Test

class DefaultOutputPolicyTest {
    @Test fun defaultBluetoothHandoverDoesNotRequireAnExactPortOrANewSession() {
        val policy = DefaultOutputPolicy(OutputSelection())
        policy.observe(listOf(OutputKind.BLUETOOTH))
        assertFalse(policy.held)
        for (next in listOf(OutputKind.LE, OutputKind.HEARING_AID, OutputKind.BLUETOOTH)) {
            policy.changing()
            assertTrue(policy.held)
            policy.observe(listOf(next))
            assertFalse(policy.held)
        }
    }

    @Test fun losingTheLastBluetoothOutputProtectsTheSpeakerUntilASafeRouteReturns() {
        val policy = DefaultOutputPolicy(OutputSelection())
        policy.observe(listOf(OutputKind.BLUETOOTH))
        policy.noisy()
        policy.observe(null)
        assertTrue(policy.held)
        policy.observe(listOf(OutputKind.PHONE))
        assertEquals(OutputPause.BLUETOOTH, policy.pause)
        policy.observe(listOf(OutputKind.PHONE))
        assertTrue(policy.held)
        policy.observe(listOf(OutputKind.BLUETOOTH))
        assertFalse(policy.held)
    }

    @Test fun aLateNoisyBroadcastWithNoPreviousRouteSnapshotStillProtectsTheSpeaker() {
        val policy = DefaultOutputPolicy(OutputSelection())
        policy.noisy()
        policy.observe(listOf(OutputKind.PHONE))
        assertTrue(policy.held)
        assertTrue(policy.speakerProtected)
    }

    @Test fun missingLastBluetoothOutputKeepsTheSpeakerActionThroughDelayedRouteCallbacks() {
        val policy = DefaultOutputPolicy(OutputSelection())
        policy.observe(listOf(OutputKind.BLUETOOTH))
        val inventory = BluetoothMediaInventory()
        inventory.update(emptyList()) // Both headset loss and radio shutdown remove media ports.
        for (muted in listOf(false, true)) {
            val microphone = MicrophoneView(SessionView(SessionPhase.PLAYING), muted = muted, mode = StreamMode.DUPLEX)
            for (change in listOf<() -> Unit>(policy::noisy, policy::changing, { policy.observe(null) },
                    { policy.observe(emptyList()) }, policy::unavailable)) {
                change()
                val held = microphone.copy(session = microphone.session.copy(
                    outputPause = policy.pauseForInventory(inventory.available)))
                assertEquals(OutputPause.BLUETOOTH, held.session.outputPause)
                assertTrue(held.session.canUsePhoneSpeaker)
                assertTrue(held.ownsSession)
                assertEquals(muted, held.muted)
                assertTrue(policy.held) // Offering the action does not authorize speaker audio.
                assertEquals(policy.pause, policy.pauseForInventory(true)) // A returning port still needs route verification.
                assertFalse(held.session.copy(outputEnabled = false).canUsePhoneSpeaker)
                assertFalse(held.session.copy(phase = SessionPhase.STOPPING).canUsePhoneSpeaker)
            }
        }
        policy.select(OutputSelection.fallbackSpeaker())
        assertNull(policy.pauseForInventory(false))
        assertFalse(policy.speakerProtected)
    }

    @Test fun missingBluetoothInventoryDoesNotChangeUnprotectedOrVerifiedExternalRoutes() {
        val policy = DefaultOutputPolicy(OutputSelection())
        assertEquals(OutputPause.ROUTE, policy.pauseForInventory(false)) // Starting without Bluetooth grants no new action.
        policy.unavailable()
        assertEquals(OutputPause.UNAVAILABLE, policy.pauseForInventory(false))
        policy.observe(listOf(OutputKind.PHONE))
        assertNull(policy.pauseForInventory(false))
        policy.observe(listOf(OutputKind.BLUETOOTH))
        for (safe in listOf(OutputKind.WIRED, OutputKind.USB)) {
            policy.observe(listOf(safe))
            assertNull(policy.pauseForInventory(false)) // Inventory cannot pause verified wired/USB playback.
        }
        policy.select(OutputSelection(OutputKind.BLUETOOTH))
        policy.noisy(); policy.changing(); policy.unavailable()
        assertNull(policy.pauseForInventory(false)) // Pinned Bluetooth retains its separate recovery contract.
    }

    @Test fun startingOnThePhoneIsAllowedAndAnExplicitPhoneChoiceOverridesFallbackProtection() {
        val policy = DefaultOutputPolicy(OutputSelection())
        policy.observe(listOf(OutputKind.PHONE))
        assertFalse(policy.held)
        policy.observe(listOf(OutputKind.BLUETOOTH))
        policy.observe(listOf(OutputKind.PHONE))
        assertTrue(policy.held)
        policy.select(OutputSelection.restored(OutputKind.PHONE))
        assertFalse(policy.held)
        assertFalse(policy.speakerProtected)
        policy.select(OutputSelection())
        policy.observe(listOf(OutputKind.PHONE))
        assertFalse(policy.held)
    }

    @Test fun safeWiredOutputCanResumeButAMultiDeviceRouteIncludingTheSpeakerCannot() {
        val policy = DefaultOutputPolicy(OutputSelection(), protectedSpeaker = true)
        policy.observe(listOf(OutputKind.BLUETOOTH, OutputKind.PHONE))
        assertTrue(policy.held)
        policy.observe(listOf(OutputKind.WIRED))
        assertFalse(policy.held)
        policy.observe(emptyList())
        assertTrue(policy.held)
        policy.observe(listOf(OutputKind.PHONE))
        assertTrue(policy.held)
    }

    @Test fun routeAndFocusRecoveryNeverUndoUserSilence() {
        val policy = DefaultOutputPolicy(OutputSelection())
        val gate = AudioOutputGate()
        val focus = MediaOutputFocus()
        policy.observe(listOf(OutputKind.BLUETOOTH))
        policy.noisy(); gate.request(false); focus.lose(true)
        policy.observe(listOf(OutputKind.BLUETOOTH))
        assertFalse(policy.held)
        assertTrue(gate.muted || policy.held || focus.pause != null)
        assertTrue(focus.gain())
        assertTrue(gate.muted)
        assertFalse(gate.enabled)
        gate.request(true)
        assertFalse(gate.muted || policy.held || focus.pause != null)
    }

    @Test fun pausedHeadphonesProtectTheSpeakerEvenWithoutANoisyBroadcast() {
        for (kind in listOf(OutputKind.WIRED, OutputKind.USB, OutputKind.BLUETOOTH)) {
            val previous = DefaultOutputPolicy(OutputSelection())
            previous.observe(listOf(kind))
            assertFalse(previous.held)
            previous.stop() // No route callbacks while the playback card is paused.
            previous.observe(listOf(OutputKind.PHONE))
            val resumed = DefaultOutputPolicy(OutputSelection(), previous.protectSpeakerOnResume)
            resumed.observe(listOf(OutputKind.PHONE))
            assertTrue("$kind", resumed.held)
            resumed.observe(listOf(kind))
            assertFalse("$kind", resumed.held)
            resumed.select(OutputSelection.restored(OutputKind.PHONE))
            assertFalse(resumed.held)
            assertFalse(resumed.protectSpeakerOnResume)
        }
    }

    @Test fun onlyTheLastObservedDefaultRouteCanAddWiredProtection() {
        val policy = DefaultOutputPolicy(OutputSelection())
        assertFalse(policy.protectSpeakerOnResume)
        policy.observe(listOf(OutputKind.WIRED))
        policy.changing()
        policy.observe(null)
        assertTrue(policy.protectSpeakerOnResume)
        policy.observe(listOf(OutputKind.PHONE))
        assertFalse(policy.held)
        assertFalse(policy.protectSpeakerOnResume)
        policy.observe(listOf(OutputKind.USB))
        policy.select(OutputSelection.fallbackSpeaker())
        policy.select(OutputSelection())
        assertFalse(policy.protectSpeakerOnResume)
    }

    @Test fun aFocusOrSourceReplacementRetainsTheDefaultSpeakerGuard() {
        for (kind in listOf(OutputKind.WIRED, OutputKind.USB, OutputKind.BLUETOOTH, OutputKind.LE, OutputKind.PHONE)) {
            val old = DefaultOutputPolicy(OutputSelection())
            old.observe(listOf(kind))
            // Only Bluetooth gets the noisy broadcast in this fixture. A
            // duplex input change can beat every pending route callback.
            if (kind == OutputKind.BLUETOOTH) old.noisy()
            old.stop()
            val replacement = DefaultOutputPolicy(OutputSelection(), old.protectSpeakerOnResume)
            replacement.observe(listOf(OutputKind.PHONE))
            assertEquals(kind.name, kind != OutputKind.PHONE, replacement.held)
            replacement.observe(listOf(if (kind == OutputKind.BLUETOOTH) OutputKind.LE else kind))
            assertFalse(replacement.held)
        }
    }

    @Test fun leavingAHeadsetWithoutAMediaSnapshotCannotReleaseTheSpeaker() {
        for (headset in listOf(MicrophoneKind.SCO, MicrophoneKind.LE)) {
            for (target in listOf(MicrophoneKind.BUILT_IN, MicrophoneKind.WIRED, MicrophoneKind.USB)) {
                for (prior in listOf(OutputSelection(), OutputSelection.fallbackSpeaker())) {
                    val protect = prior.protectSpeakerOnInputChange(StreamMode.DUPLEX, headset, target, false)
                    val retained = prior.forPlaybackResume(protect)
                    assertEquals(OutputSelection(), retained)
                    val policy = DefaultOutputPolicy(retained, protect)
                    policy.observe(listOf(OutputKind.PHONE))
                    assertEquals(OutputPause.BLUETOOTH, policy.pause)
                    policy.observe(listOf(OutputKind.WIRED))
                    assertFalse(policy.held)
                    policy.observe(listOf(OutputKind.PHONE))
                    assertTrue(policy.held)
                    policy.select(OutputSelection.restored(OutputKind.PHONE))
                    assertFalse(policy.held)
                }
            }
        }
    }

    @Test fun onlyAHeadsetHandoffOrWorkerSnapshotAddsProtectionToTheDefault() {
        val sco = MicrophoneKind.SCO
        val phone = MicrophoneKind.BUILT_IN
        val media = OutputSelection()
        assertFalse(media.protectSpeakerOnInputChange(StreamMode.MICROPHONE, sco, phone, false))
        assertFalse(media.protectSpeakerOnInputChange(StreamMode.DUPLEX, sco, MicrophoneKind.LE, false))
        assertFalse(media.protectSpeakerOnInputChange(StreamMode.DUPLEX, phone, MicrophoneKind.USB, false))
        assertTrue(media.protectSpeakerOnInputChange(StreamMode.DUPLEX, phone, MicrophoneKind.USB, true))
        for (kind in listOf(OutputKind.PHONE, OutputKind.WIRED, OutputKind.USB, OutputKind.BLUETOOTH, OutputKind.LE)) {
            val pin = OutputSelection(kind)
            for (snapshot in listOf(false, true)) {
                assertFalse(pin.protectSpeakerOnInputChange(StreamMode.DUPLEX, sco, phone, snapshot))
            }
        }
    }

    @Test fun switchingDuplexInputsKeepsTheWorkersLastSpeakerChoiceAcrossTeardown() {
        for (selected in listOf(OutputSelection.fallbackSpeaker(), OutputSelection.restored(OutputKind.PHONE))) {
            val route = OutputRouteChange(selected)
            val policy = DefaultOutputPolicy(selected)
            assertTrue(route.verified(route.ticket))
            if (route.returnToDefault(route.ticket, bluetoothReturned = true)) {
                policy.select(route.selection, protectSpeakerOnReturn = true)
                policy.observe(listOf(OutputKind.BLUETOOTH))
            }
            // The input change supersedes the worker before its posted selection runs.
            route.stop(); policy.stop()
            val protect = policy.protectSpeakerOnResume
            val retained = selected.forPlaybackResume(protect)
            assertEquals(selected.temporarySpeaker, protect)
            assertEquals(route.selection, retained)
            assertSame(retained, retained.forPlaybackResume(protect))

            val replacement = DefaultOutputPolicy(retained, protect)
            replacement.observe(listOf(OutputKind.BLUETOOTH))
            assertFalse(replacement.held)
            replacement.observe(listOf(OutputKind.PHONE))
            assertEquals(selected.temporarySpeaker, replacement.held)
        }
    }

    @Test fun outputPauseLeavesDuplexMicrophoneControlsUsableForBothMuteChoices() {
        for (muted in listOf(false, true)) for (enabled in listOf(false, true)) {
            val view = MicrophoneView(SessionView(SessionPhase.PLAYING, outputEnabled = enabled,
                outputPause = OutputPause.BLUETOOTH), muted = muted, mode = StreamMode.DUPLEX)
            assertTrue(view.ownsSession)
            assertTrue(view.canChooseInput)
            assertTrue(view.canSetMuted(!muted))
            assertTrue(view.session.canSetOutput)
            assertEquals(enabled, view.session.outputEnabled)
            assertFalse(view.canResume) // There is no new capture/peer to resume.
        }
    }

    @Test fun explicitExternalOutputsKeepTheirSeparateExactRouteContract() {
        val policy = DefaultOutputPolicy(OutputSelection(OutputKind.BLUETOOTH))
        policy.noisy(); policy.changing(); policy.unavailable()
        assertFalse(policy.held)
        assertNull(policy.pause)
    }

    @Test fun speakerFallbackHasALiveOverrideWithoutChangingTheMicrophoneOrAudioRequest() {
        for (muted in listOf(false, true)) {
            val policy = DefaultOutputPolicy(OutputSelection())
            policy.observe(listOf(OutputKind.BLUETOOTH))
            policy.observe(listOf(OutputKind.PHONE))
            val microphone = MicrophoneView(SessionView(SessionPhase.PLAYING,
                outputEnabled = true, outputPause = policy.pause), muted = muted, mode = StreamMode.DUPLEX)
            assertTrue(microphone.session.outputEnabled)
            assertTrue(microphone.session.outputPaused)
            assertTrue(microphone.session.canUsePhoneSpeaker)
            val speaker = OutputSelection.restored(OutputKind.PHONE)
            policy.select(speaker)
            val resumed = microphone.copy(session = microphone.session.copy(
                outputSelection = speaker, outputPause = policy.pause))
            assertTrue(resumed.ownsSession)
            assertEquals(muted, resumed.muted)
            assertEquals(StreamMode.DUPLEX, resumed.mode)
            assertTrue(resumed.session.outputEnabled)
            assertFalse(resumed.session.outputPaused)
            assertFalse(resumed.session.canUsePhoneSpeaker)
            assertTrue(resumed.session.canFollowAndroidOutput)
            policy.select(OutputSelection())
            policy.observe(listOf(OutputKind.BLUETOOTH))
            val following = resumed.copy(session = resumed.session.copy(outputSelection = OutputSelection(),
                outputPause = policy.pause))
            assertTrue(following.ownsSession)
            assertEquals(muted, following.muted)
            assertEquals(StreamMode.DUPLEX, following.mode)
            assertTrue(following.session.outputEnabled)
            assertFalse(following.session.outputPaused)
            assertFalse(following.session.canFollowAndroidOutput)
        }
    }

    @Test fun returningToAndroidOutputIsOnlyAnExplicitActionOnALiveSpeakerSession() {
        val phone = SessionView(SessionPhase.PLAYING, outputSelection = OutputSelection.restored(OutputKind.PHONE))
        for (phase in SessionPhase.entries.filter { it !in listOf(SessionPhase.PLAYING, SessionPhase.RECOVERING) })
            assertFalse(phone.copy(phase = phase).canFollowAndroidOutput)
        assertFalse(phone.copy(outputEnabled = false).canFollowAndroidOutput)
        assertFalse(phone.copy(outputSelection = OutputSelection(OutputKind.BLUETOOTH)).canFollowAndroidOutput)
        assertFalse(phone.copy(outputSelection = OutputSelection()).canFollowAndroidOutput)
        assertTrue(phone.copy(outputPause = OutputPause.ROUTE).canFollowAndroidOutput)
    }

    @Test fun aSpeakerOverrideCannotResumeSilencedPausedOrStoppedSessionsOrReplaceAPinnedOutput() {
        val held = SessionView(SessionPhase.PLAYING, outputPause = OutputPause.BLUETOOTH)
        for (phase in SessionPhase.entries.filter { it !in listOf(SessionPhase.PLAYING, SessionPhase.RECOVERING) })
            assertFalse(held.copy(phase = phase).canUsePhoneSpeaker)
        assertFalse(held.copy(outputEnabled = false).canUsePhoneSpeaker)
        assertFalse(held.copy(outputEnabled = false).outputPaused)
        assertFalse(held.copy(outputSelection = OutputSelection(OutputKind.BLUETOOTH)).canUsePhoneSpeaker)
        for (pause in OutputPause.entries.filter { it != OutputPause.BLUETOOTH })
            assertFalse(held.copy(outputPause = pause).canUsePhoneSpeaker)
        val gate = AudioOutputGate()
        gate.request(false)
        val policy = DefaultOutputPolicy(OutputSelection(), protectedSpeaker = true)
        policy.observe(listOf(OutputKind.PHONE))
        policy.select(OutputSelection.restored(OutputKind.PHONE))
        assertFalse(policy.held)
        assertTrue(gate.muted) // Selecting a speaker never grants a silenced audio request.
    }

    @Test fun stopCannotBeUndoneByALateDeviceOrRouteCallback() {
        val policy = DefaultOutputPolicy(OutputSelection())
        policy.stop()
        policy.observe(listOf(OutputKind.BLUETOOTH)); policy.changing(); policy.noisy()
        policy.select(OutputSelection.restored(OutputKind.PHONE))
        assertTrue(policy.held)
    }

    @Test fun outputRecreationIsBoundedAndOnlyANewDeviceChoiceRenewsItsBudget() {
        val budget = OutputRestartBudget()
        budget.request(); assertTrue(budget.take(0))
        budget.request(); assertFalse(budget.take(999)); assertTrue(budget.take(1000))
        repeat(100) { budget.request(); assertFalse(budget.take(10000L + it)) }
        budget.newRoute(); budget.request(); assertTrue(budget.take(20000))
        budget.stop(); budget.newRoute(); budget.request()
        assertFalse(budget.take(30000))
    }

    @Test fun resumeAudioAppliesOnlyToAManualFocusHoldWithPlaybackStillEnabled() {
        val focus = MediaOutputFocus()
        val output = AudioOutputGate()
        fun canResume(live: Boolean = true) = focus.canResumeFromNotification(output.enabled, live)
        assertFalse(canResume())
        focus.lose(true)
        assertFalse(canResume())
        focus.lose(false)
        assertTrue(canResume())
        assertFalse(canResume(live = false))
        // A phone or desktop edit can arrive while the action is still visible.
        output.request(false)
        assertFalse(canResume())
        assertTrue(output.muted)
        output.request(true)
        assertTrue(canResume())
        focus.granted()
        assertFalse(canResume())
    }

    @Test fun permanentFocusLossRequiresAnExplicitGrantEvenAfterLaterTransientCallbacks() {
        val focus = MediaOutputFocus()
        focus.lose(true); assertTrue(focus.gain()); assertNull(focus.pause)
        focus.lose(false); focus.lose(true)
        assertEquals(OutputPause.FOCUS_MANUAL, focus.pause)
        assertFalse(focus.gain())
        focus.granted(); assertNull(focus.pause)
    }
}
