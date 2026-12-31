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
}
