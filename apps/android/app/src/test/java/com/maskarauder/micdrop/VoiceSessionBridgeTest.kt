// SPDX-License-Identifier: MPL-2.0
package com.maskarauder.micdrop

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class VoiceSessionBridgeTest {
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
