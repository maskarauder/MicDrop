// SPDX-License-Identifier: MPL-2.0
package com.maskarauder.micdrop

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class VoiceSessionBridgeTest {
    @Test fun stopBeforeBindingCancelsSetupAndRetiresTheRestorableCard() {
        val handoff = VoiceCommandHandoff { 0L }
        val paused = ResumeTicket("retained", "unused", true)
        var ticket: ResumeTicket? = paused
        val target = VoiceCommandHandoff.Target.Paused(StreamMode.PLAYBACK, paused.id)
        val resume = requireNotNull(handoff.take(handoff.begin(target), target.action))
        var pending = true
        handoff.register { pending = false; true }
        val cancelled = handoff.stop()
        assertFalse(pending)
        assertTrue(resume.expired())
        val previous = SessionLifecycle()
        paused.restorePause(previous, OutputSelection())
        val state = VoiceCommandState(session = previous.view, busyConnecting = cancelled)
        val plan = VoiceSessionBridge.planForSession(VoiceCommandAction.STOP, state, restoredPlayback = true, locked = true)
        assertEquals(VoiceCommandEffect.Stop, plan.effect)
        VoiceSessionBridge.stopRetainedSession(state, null, null) { ticket = null }
        val next = SessionLifecycle(previous.view)
        ticket?.restorePause(next, OutputSelection())
        assertFalse(next.view.retained)
        assertNull(next.token)
    }

    @Test fun stopTargetsOnlyTheRegisteredOwnerAndLeavesIdleSetupAlone() {
        fun stop(state: VoiceCommandState): List<String> {
            val calls = mutableListOf<String>()
            VoiceSessionBridge.stopRetainedSession(state, { calls.add("playback") }, { calls.add("microphone") }) {
                calls.add("ticket")
            }
            return calls
        }
        assertEquals(listOf("playback"), stop(paused(true)))
        val mic = MicrophoneView(session = SessionView(SessionPhase.PLAYING))
        assertEquals(listOf("microphone"), stop(VoiceCommandState(microphone = mic)))
        assertTrue(stop(VoiceCommandState(busyConnecting = true)).isEmpty())
    }

    private fun paused(output: Boolean) = VoiceCommandState(
        session = SessionView(phase = SessionPhase.PAUSED, outputEnabled = output),
        preferences = AudioPreferences(outputEnabled = output, microphoneEnabled = true)
    )

    @Test
    fun restoredPlaybackChangesOnlyTheOutputSettingWithoutResuming() {
        for (enable in listOf(false, true)) {
            val action = if (enable) VoiceCommandAction.UNDEAFEN else VoiceCommandAction.DEAFEN
            val plan = VoiceSessionBridge.planForSession(action, paused(!enable), restoredPlayback = true, locked = false)
            assertEquals(VoiceCommandEffect.UpdatePreferences(enable, null), plan.effect)
            assertTrue(plan.outcome.performed)
            assertTrue(plan.outcome.message.contains("paused"))
            val same = VoiceSessionBridge.planForSession(action, paused(enable), restoredPlayback = true, locked = false)
            assertNull(same.effect)
            assertTrue(same.outcome.performed)
        }
    }

    @Test
    fun lockedPhoneRejectsSavedChangesButCanStillDeafenLivePlayback() {
        val deafen = VoiceCommandAction.DEAFEN
        for (state in listOf(VoiceCommandState(), paused(true))) {
            val plan = VoiceSessionBridge.planForSession(deafen, state, restoredPlayback = state.session.retained, locked = true)
            assertNull(plan.effect)
            assertFalse(plan.outcome.performed)
            assertTrue(plan.outcome.message.contains("Unlock"))
        }
        val live = VoiceSessionBridge.planForSession(deafen, paused(true), restoredPlayback = false, locked = true)
        assertEquals(VoiceCommandEffect.SetOutputEnabled(false), live.effect)
        assertTrue(live.outcome.performed)
    }

    @Test
    fun restoringATicketDoesNotRerouteMicOrPlaybackControls() {
        val state = paused(true)
        fun restored(action: VoiceCommandAction, snapshot: VoiceCommandState = state) =
            VoiceSessionBridge.planForSession(action, snapshot, restoredPlayback = true, locked = false)
        assertEquals(VoiceCommandEffect.Stop, restored(VoiceCommandAction.STOP).effect)
        assertEquals(VoiceCommandEffect.ResumePlayback, restored(VoiceCommandAction.RESUME).effect)
        assertNull(restored(VoiceCommandAction.MUTE).effect)
        assertFalse(restored(VoiceCommandAction.UNMUTE).outcome.performed)
        val duplex = state.copy(microphone = MicrophoneView(
            session = SessionView(phase = SessionPhase.PLAYING), mode = StreamMode.DUPLEX, muted = false))
        assertEquals(VoiceCommandEffect.SetDeafened(false, true), restored(VoiceCommandAction.DEAFEN, duplex).effect)
    }

    @Test fun expiringDuplexOnEntryCannotRedirectACommandToIdle() {
        val ended = MicrophoneView(SessionView(SessionPhase.ENDED), mode = StreamMode.DUPLEX)
        for (action in listOf(VoiceCommandAction.CONNECT, VoiceCommandAction.RESUME, VoiceCommandAction.MUTE,
            VoiceCommandAction.UNMUTE, VoiceCommandAction.DEAFEN, VoiceCommandAction.UNDEAFEN)) {
            val enabled = action != VoiceCommandAction.UNMUTE && action != VoiceCommandAction.UNDEAFEN
            val state = VoiceCommandState(microphone = ended, hasSavedConnection = true,
                preferences = AudioPreferences(outputEnabled = enabled, microphoneEnabled = enabled))
            val expired = VoiceSessionBridge.planForSession(action, state, restoredPlayback = false, locked = false,
                hadMicrophoneSession = true)
            assertNull(action.name, expired.effect)
            assertFalse(action.name, expired.outcome.performed)
            assertEquals(UiText.Res(R.string.mic_pause_expired_no_action), expired.outcome.uiMessage)

            // After the session ends, a new request can use the saved computer or next-session settings.
            val fresh = VoiceSessionBridge.planForSession(action, state, restoredPlayback = false, locked = false)
            assertTrue(action.name, fresh.outcome.performed)
            if (action == VoiceCommandAction.CONNECT || action == VoiceCommandAction.RESUME) {
                assertEquals(VoiceCommandEffect.ConnectSaved, fresh.effect)
            } else {
                assertTrue(action.name, fresh.effect is VoiceCommandEffect.UpdatePreferences)
            }
        }
    }

    @Test fun checkingTheDuplexDeadlinePreservesRetainedAndStoppingCommands() {
        fun request(action: VoiceCommandAction, phase: SessionPhase, pending: Boolean = false) =
            VoiceSessionBridge.planForSession(action, VoiceCommandState(
                microphone = MicrophoneView(SessionView(phase), mode = StreamMode.DUPLEX),
                hasSavedConnection = true, busyConnecting = pending
            ), restoredPlayback = false, locked = false, hadMicrophoneSession = true)
        for (phase in listOf(SessionPhase.INTERRUPTED, SessionPhase.PAUSED, SessionPhase.PAUSING)) {
            assertEquals(VoiceCommandEffect.ResumeDuplex, request(VoiceCommandAction.RESUME, phase).effect)
        }
        val stopping = request(VoiceCommandAction.CONNECT, SessionPhase.STOPPING)
        assertNull(stopping.effect)
        assertEquals(UiText.Res(R.string.voice_stopping_wait), stopping.outcome.uiMessage)
        assertEquals(VoiceCommandEffect.Stop, request(VoiceCommandAction.STOP, SessionPhase.ENDED, pending = true).effect)
        assertEquals(UiText.Res(R.string.voice_not_connected),
            request(VoiceCommandAction.PAUSE, SessionPhase.ENDED).outcome.uiMessage)
    }

    @Test fun localOutputTestBlocksOnlyStartsUntilStoppedOrUnregistered() {
        val handoff = VoiceSessionBridge.handoff
        val idle = VoiceCommandState(hasSavedConnection = true, preferences = AudioPreferences(
            outputEnabled = false, microphoneEnabled = false))
        fun request(action: VoiceCommandAction) =
            VoiceSessionBridge.planForSession(action, idle, restoredPlayback = false, locked = false)
        var running = false
        val cancel = { running.also { running = false } }
        handoff.register(cancel, localOutputTest = { running }) { false }
        try {
            assertEquals(VoiceCommandEffect.ConnectSaved, request(VoiceCommandAction.CONNECT).effect)
            running = true
            for (action in listOf(VoiceCommandAction.CONNECT, VoiceCommandAction.RESUME)) {
                val blocked = request(action)
                assertFalse(blocked.outcome.performed)
                assertNull(blocked.effect)
                assertTrue(blocked.outcome.message.contains("local output test"))
                val noComputer = idle.copy(hasSavedConnection = false, localOutputTest = true)
                assertEquals(blocked, VoiceCommandPlanner.plan(action, noComputer))
                assertFalse(VoiceCommandPlanner.shouldPromptForInvitation(action, noComputer, blocked))
            }
            assertEquals(VoiceCommandEffect.UpdatePreferences(null, true), request(VoiceCommandAction.UNMUTE).effect)
            assertEquals(VoiceCommandEffect.UpdatePreferences(true, true), request(VoiceCommandAction.UNDEAFEN).effect)
            assertEquals(VoiceCommandEffect.Stop, request(VoiceCommandAction.STOP).effect)
            assertTrue(handoff.stop())
            assertFalse(running)
            assertEquals(VoiceCommandEffect.ConnectSaved, request(VoiceCommandAction.RESUME).effect)
            running = true
        } finally {
            handoff.unregister(cancel)
        }
        assertEquals(VoiceCommandEffect.ConnectSaved, request(VoiceCommandAction.CONNECT).effect)
    }

    @Test fun pendingScreenConsentReachesAppFunctionsEvenWithNoServiceSession() {
        val idle = VoiceCommandState(hasSavedConnection = true, preferences = AudioPreferences(
            outputEnabled = false, microphoneEnabled = false))
        fun request(action: VoiceCommandAction, state: VoiceCommandState = idle) =
            VoiceSessionBridge.planForSession(action, state, restoredPlayback = false, locked = false)
        val handoff = VoiceSessionBridge.handoff
        var waiting = true
        val cancel = { error("Checking consent must leave the dialog open") }
        handoff.register(cancel) { waiting }
        try {
            for (action in listOf(VoiceCommandAction.CONNECT, VoiceCommandAction.RESUME,
                VoiceCommandAction.UNMUTE, VoiceCommandAction.UNDEAFEN)) {
                val refused = request(action)
                assertNull(refused.effect)
                assertFalse(refused.outcome.performed)
                assertTrue(refused.outcome.message.contains("setup"))
            }
            val sending = idle.copy(preferences = AudioPreferences(microphoneEnabled = true))
            assertEquals(VoiceCommandEffect.UpdatePreferences(null, false), request(VoiceCommandAction.MUTE, sending).effect)
            assertEquals(VoiceCommandEffect.UpdatePreferences(false, false), request(VoiceCommandAction.DEAFEN, sending).effect)
            assertEquals(VoiceCommandEffect.SetOutputEnabled(true), request(VoiceCommandAction.UNDEAFEN, paused(false)).effect)
            waiting = false
            assertEquals(VoiceCommandEffect.ConnectSaved, request(VoiceCommandAction.CONNECT).effect)
            waiting = true
        } finally {
            handoff.unregister(cancel)
        }
        assertEquals(VoiceCommandEffect.UpdatePreferences(null, true), request(VoiceCommandAction.UNMUTE).effect)
    }
}
