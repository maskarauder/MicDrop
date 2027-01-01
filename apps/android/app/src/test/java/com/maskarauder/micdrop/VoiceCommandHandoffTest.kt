// SPDX-License-Identifier: MPL-2.0
package com.maskarauder.micdrop

import org.junit.Assert.*
import org.junit.Test

class VoiceCommandHandoffTest {
    private var now = 10L
    private val handoff = VoiceCommandHandoff { now }
    private val connect = VoiceCommandAction.CONNECT
    private val resume = VoiceCommandAction.RESUME
    private val saved = VoiceCommandHandoff.Target.Saved(VoiceStart(3L, AudioPreferences()))
    private val paused = VoiceCommandHandoff.Target.Paused(StreamMode.DUPLEX, "paused")
    private val idle = OutputPermissionScope(null, null)

    @Test fun pendingSetupFollowsDeliveryExpiryAndActivityReplacement() {
        val id = handoff.begin(saved)
        assertTrue(handoff.setupPending())
        assertNotNull(handoff.take(id, connect))
        assertFalse(handoff.setupPending())
        val cancelOld = { false }
        val cancelNew = { false }
        handoff.register(cancelOld) { false }
        handoff.register(cancelNew) { true }
        assertTrue(handoff.setupPending())
        handoff.unregister(cancelOld)
        assertTrue(handoff.setupPending())
        handoff.unregister(cancelNew)
        assertFalse(handoff.setupPending())
        handoff.begin(paused)
        now += VoiceCommandHandoff.TIMEOUT_MS
        assertFalse(handoff.setupPending())
        handoff.begin(saved)
        assertTrue(handoff.stop())
        assertFalse(handoff.setupPending())
    }

    @Test fun stopBeforeDeliveryCannotReopenTheSession() {
        for (target in listOf(saved, paused)) {
            val id = handoff.begin(target)
            assertTrue(handoff.stop())
            assertNull(handoff.take(id, target.action))
            assertFalse(handoff.stop())
        }
    }

    @Test fun pauseCancelsOnlyMatchingListenOnlyResumeBeforeDeliveryOrWhileBinding() {
        val target = VoiceCommandHandoff.Target.Paused(StreamMode.PLAYBACK, "paused")
        val scope = OutputPermissionScope(StreamMode.PLAYBACK, "paused")
        val effect = VoiceCommandEffect.ResumePlayback
        val pending = handoff.begin(target)
        handoff.cancelPlaybackResume("paused")
        assertNull(handoff.take(pending, resume))

        val delivered = handoff.take(handoff.begin(target), resume)!!
        handoff.cancelPlaybackResume("other")
        assertTrue(delivered.matches(effect, scope, 0L))
        handoff.cancelPlaybackResume("paused")
        assertFalse(delivered.matches(effect, scope, 0L))
        val retry = handoff.take(handoff.begin(target), resume)!!
        assertTrue(retry.matches(effect, scope, 0L))
        assertFalse(delivered.matches(effect, scope, 0L))

        handoff.register { error("Pause must not cancel other setup") }
        for (other in listOf(paused, saved)) {
            val id = handoff.begin(other)
            handoff.cancelPlaybackResume("paused")
            assertNotNull(handoff.take(id, other.action))
        }
    }

    @Test fun lateResumeCannotOutliveItsReplacementOrStop() {
        val target = VoiceCommandHandoff.Target.Paused(StreamMode.PLAYBACK, "paused")
        val original = handoff.take(handoff.begin(target), resume)!!
        val latest = handoff.take(handoff.begin(target), resume)!!
        assertTrue(original.expired())
        assertFalse(latest.expired())
        handoff.stop()
        assertTrue(latest.expired())
    }

    @Test fun cancellingADeliveredDuplexResumeKeepsTheSamePauseAvailableForAFreshRequest() {
        val scope = OutputPermissionScope(StreamMode.DUPLEX, paused.token)
        val id = handoff.begin(paused)
        val waitingForBinding = requireNotNull(handoff.take(id, resume))
        assertTrue(waitingForBinding.matches(VoiceCommandEffect.ResumeDuplex, scope, 3L))
        // A route interruption can require a fresh Resume without replacing the session.
        handoff.abandon(id)
        assertFalse(waitingForBinding.matches(VoiceCommandEffect.ResumeDuplex, scope, 3L))
        val retry = requireNotNull(handoff.take(handoff.begin(paused), resume))
        handoff.abandon(id)
        handoff.cancelPlaybackResume(paused.token)
        assertTrue(retry.matches(VoiceCommandEffect.ResumeDuplex, scope, 3L))
        assertTrue(waitingForBinding.expired())
    }

    @Test fun stopRetiresADuplexResumeWaitingForBinding() {
        val delivered = requireNotNull(handoff.take(handoff.begin(paused), resume))
        handoff.stop()
        assertTrue(delivered.expired())
    }

    @Test fun duplexHoldLeavesPlaybackAndANewerSavedLaunchAlone() {
        val playback = VoiceCommandHandoff.Target.Paused(StreamMode.PLAYBACK, paused.token)
        val play = requireNotNull(handoff.take(handoff.begin(playback), resume))
        val duplex = requireNotNull(handoff.take(handoff.begin(paused), resume))
        val next = handoff.begin(saved)
        handoff.cancelDuplexResume(paused.token)
        assertTrue(duplex.expired())
        assertFalse(play.expired())
        assertNotNull(handoff.take(next, connect))
    }

    @Test fun delayedDeliveryConsumesOnlyTheRemainingTimeOnce() {
        val id = handoff.begin(saved)
        now += 4_999
        assertEquals(5_010L, handoff.take(id, connect)?.deadline)
        assertNull(handoff.take(id, connect))
        val expired = handoff.begin(paused)
        now += 5_000
        assertNull(handoff.take(expired, resume))
    }

    @Test fun refreshCanExhaustTheLastMillisecondAfterDelivery() {
        val start = handoff.take(handoff.begin(saved), connect)!!
        val restart = handoff.take(handoff.begin(paused), resume)!!
        val scope = OutputPermissionScope(StreamMode.DUPLEX, "paused")
        now += 4_999
        assertTrue(start.matches(VoiceCommandEffect.ConnectSaved, idle, 3L))
        assertTrue(restart.matches(VoiceCommandEffect.ResumeDuplex, scope, 3L))
        now++
        assertFalse(start.matches(VoiceCommandEffect.ConnectSaved, idle, 3L))
        assertFalse(restart.matches(VoiceCommandEffect.ResumeDuplex, scope, 3L))
    }

    @Test fun onlyTheCurrentLaunchAndActionMatchInTheIssuingProcess() {
        val stale = handoff.begin(saved)
        val current = handoff.begin(paused)
        handoff.abandon(stale)
        assertNull(handoff.take(stale, connect))
        assertNull(handoff.take(current, connect))
        assertNull(handoff.take(null, resume))
        assertNull(VoiceCommandHandoff { now }.take(current, resume))
        assertNotNull(handoff.take(current, resume))
        val failed = handoff.begin(saved)
        handoff.abandon(failed)
        assertNull(handoff.take(failed, connect))
    }

    @Test fun stopCancelsDeliveredCommandAndPermissionEvenWithAnOutstandingLaunch() {
        val id = handoff.begin(saved)
        var queued = handoff.take(id, connect)
        var permission = true
        val cancelQueue = {
            val hadWork = queued != null
            queued = null
            hadWork
        }
        val cancelPermission = {
            val hadWork = permission
            permission = false
            hadWork
        }
        handoff.register(cancelQueue)
        handoff.register(cancelPermission)
        val later = handoff.begin(paused)
        assertTrue(handoff.stop())
        assertNull(queued)
        assertFalse(permission)
        assertNull(handoff.take(later, resume))
        assertFalse(handoff.stop())
        handoff.unregister(cancelPermission)
        permission = true
        assertFalse(handoff.stop())
        assertTrue(permission)
    }

    @Test fun stopDuringPermissionCountsAsWorkWithoutAnActiveService() {
        val cancel = { true }
        handoff.register(cancel)
        val state = VoiceCommandState(busyConnecting = handoff.stop())
        val plan = VoiceCommandPlanner.plan(VoiceCommandAction.STOP, state)
        assertEquals(VoiceCommandEffect.Stop, plan.effect)
        handoff.unregister(cancel)
        assertFalse(handoff.stop())
    }

    @Test fun stopOrExpiryWhileWaitingForBindingCannotRedirectResumeToConnect() {
        val command = handoff.take(handoff.begin(paused), resume)!!
        assertFalse(command.matches(VoiceCommandEffect.ConnectSaved, idle, 3L))
        assertFalse(command.matches(VoiceCommandEffect.ResumeDuplex, OutputPermissionScope(StreamMode.DUPLEX, null), 3L))
    }

    @Test fun resumeOnlyAppliesToTheOriginalPauseAndMode() {
        for (mode in listOf(StreamMode.PLAYBACK, StreamMode.DUPLEX)) {
            val target = VoiceCommandHandoff.Target.Paused(mode, "original")
            val command = handoff.take(handoff.begin(target), resume)!!
            val effect = if (mode == StreamMode.PLAYBACK) VoiceCommandEffect.ResumePlayback else VoiceCommandEffect.ResumeDuplex
            val other = if (mode == StreamMode.PLAYBACK) StreamMode.DUPLEX else StreamMode.PLAYBACK
            assertTrue(command.matches(effect, OutputPermissionScope(mode, "original"), 3L))
            assertFalse(command.matches(effect, OutputPermissionScope(mode, "replacement"), 3L))
            assertFalse(command.matches(effect, OutputPermissionScope(other, "original"), 3L))
            assertFalse(command.matches(VoiceCommandEffect.ConnectSaved, idle, 3L))
        }
    }

    @Test fun appFunctionRetainsTheAudioChoicesFromBeforeActivityLaunch() {
        val listenOnly = AudioPreferences(microphoneEnabled = false, outputEnabled = true)
        val expected = VoiceStart(3L, listenOnly)
        val command = handoff.take(handoff.begin(VoiceCommandHandoff.Target.Saved(expected)), connect)!!
        val start = requireNotNull(command.savedStart)
        assertNull(start.refusal(3L, listenOnly, false))
        assertNotNull(start.refusal(3L, listenOnly.copy(microphoneEnabled = true), false))
        assertNotNull(start.refusal(3L, listenOnly.copy(outputEnabled = false), false))
        assertNull(handoff.shortcut(connect, 3L).savedStart)
    }

    @Test fun savedConnectCannotFollowNewComputerOrPausedSession() {
        val command = handoff.take(handoff.begin(saved), connect)!!
        assertTrue(command.matches(VoiceCommandEffect.ConnectSaved, idle, 3L))
        assertFalse(command.matches(VoiceCommandEffect.ConnectSaved, idle, 4L))
        val scope = OutputPermissionScope(StreamMode.DUPLEX, "new")
        assertFalse(command.matches(VoiceCommandEffect.ResumeDuplex, scope, 3L))
    }

    @Test fun onlyTheInitialReadCanFinishAfterAVoiceStart() {
        val cold = VoiceCommandHandoff.startRevision(1L, initialReadRevision = 1L, working = true)
        assertEquals(1L, cold)
        assertTrue(handoff.shortcut(connect, cold).matches(VoiceCommandEffect.ConnectSaved, idle, 1L))
        assertNull(VoiceCommandHandoff.startRevision(3L, initialReadRevision = 1L, working = true))
        assertEquals(3L, VoiceCommandHandoff.startRevision(3L, initialReadRevision = 1L, working = false))
    }

    @Test fun launcherStartCannotFollowAChangedSavedComputerWhileBinding() {
        for (action in listOf(connect, resume)) {
            val command = handoff.shortcut(action, revision = 3L)
            val plan = VoiceCommandPlanner.plan(action, VoiceCommandState(hasSavedConnection = true))
            assertEquals(VoiceCommandEffect.ConnectSaved, plan.effect)
            assertTrue(command.matches(plan.effect!!, idle, 3L))
            assertFalse(command.matches(plan.effect, idle, 4L))
        }
    }

    @Test fun launcherStartDuringPairingCannotUseTheLinkRestoredOnCancellation() {
        for (action in listOf(connect, resume)) {
            val mutation = VoiceCommandHandoff.startRevision(3L, initialReadRevision = 1L, working = true)
            val command = handoff.shortcut(action, mutation)
            val plan = VoiceCommandPlanner.plan(action, VoiceCommandState(hasSavedConnection = true))
            assertFalse(command.matches(plan.effect!!, idle, 3L))
            val scope = OutputPermissionScope(StreamMode.DUPLEX, "paused")
            assertFalse(command.matches(VoiceCommandEffect.ResumeDuplex, scope, 3L))
        }
    }

    @Test fun pendingPairingDoesNotBlockProtectiveShortcuts() {
        val stop = handoff.shortcut(VoiceCommandAction.STOP, revision = null)
        assertTrue(stop.matches(VoiceCommandEffect.Stop, idle, 4L))
        val mute = handoff.shortcut(VoiceCommandAction.MUTE, revision = null)
        assertTrue(mute.matches(VoiceCommandEffect.SetMicrophoneMuted(true), idle, 4L))
        val deafen = handoff.shortcut(VoiceCommandAction.DEAFEN, revision = null)
        assertTrue(deafen.matches(VoiceCommandEffect.SetDeafened(false, true), idle, 4L))
    }

    @Test fun launcherShortcutStillPlansAgainstTheCurrentSession() {
        val command = handoff.shortcut(connect, revision = 4L)
        val scope = OutputPermissionScope(StreamMode.PLAYBACK, "new")
        assertTrue(command.matches(VoiceCommandEffect.ResumePlayback, scope, 4L))
        now += VoiceCommandHandoff.TIMEOUT_MS
        assertFalse(command.matches(VoiceCommandEffect.ResumePlayback, scope, 4L))
    }

    @Test fun unauthenticatedShortcutsOnlyAllowStaticActionsAndConfirmConnect() {
        assertTrue(VoiceCommandHandoff.isAllowedShortcutAction(VoiceCommandAction.CONNECT))
        assertTrue(VoiceCommandHandoff.isAllowedShortcutAction(VoiceCommandAction.STOP))
        assertTrue(VoiceCommandHandoff.isAllowedShortcutAction(VoiceCommandAction.MUTE))
        assertTrue(VoiceCommandHandoff.isAllowedShortcutAction(VoiceCommandAction.DEAFEN))
        assertFalse(VoiceCommandHandoff.isAllowedShortcutAction(VoiceCommandAction.PAUSE))
        assertFalse(VoiceCommandHandoff.isAllowedShortcutAction(VoiceCommandAction.RESUME))
        assertFalse(VoiceCommandHandoff.isAllowedShortcutAction(VoiceCommandAction.UNMUTE))
        assertFalse(VoiceCommandHandoff.isAllowedShortcutAction(VoiceCommandAction.UNDEAFEN))

        assertTrue(handoff.shortcut(VoiceCommandAction.CONNECT, revision = 4L).requiresConnectConfirmation)
        assertFalse(handoff.shortcut(VoiceCommandAction.STOP, revision = null).requiresConnectConfirmation)
        assertFalse(handoff.shortcut(VoiceCommandAction.MUTE, revision = null).requiresConnectConfirmation)
        assertFalse(handoff.shortcut(VoiceCommandAction.DEAFEN, revision = null).requiresConnectConfirmation)
        assertFalse(handoff.take(handoff.begin(saved), connect)!!.requiresConnectConfirmation)
        assertFalse(handoff.take(handoff.begin(paused), resume)!!.requiresConnectConfirmation)
    }
}
