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
