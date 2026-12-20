package com.maskarauder.micdrop

import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test

class MicrophoneApplyOutcomeTest {
    @Test fun cancellingQueuedUnmuteRequiresOneMuteEvenWhenWindowsIsStillMuted() {
        val control = MicrophoneMuteControl(initiallyMuted = true)
        assertEquals(true, control.beginApply(appliedMuted = null))
        assertNull(control.beginApply(appliedMuted = true))

        control.request(false)
        control.request(true)
        assertFalse(shouldWaitForControlSignal(
            closed = false, networkHeld = false, microphoneReturn = true,
            appliedMuted = true, desiredMuted = control.desiredMuted, controlDirty = control.dirty,
        ))
        assertEquals(true, control.beginApply(appliedMuted = true))
        assertNull(control.beginApply(appliedMuted = true))
    }

    @Test fun cancellingDuringRouteProbeSurvivesEarlyReturnAndAllowsUnmuteAgain() {
        val control = MicrophoneMuteControl(initiallyMuted = true)
        control.request(false)
        assertEquals(false, control.beginApply(appliedMuted = true))

        // While the output switches, the phone permits Mute even during Unmute.
        val switching = MicrophoneView(SessionView(SessionPhase.SWITCHING), muted = false,
            changing = true, mode = StreamMode.DUPLEX)
        assertTrue(switching.canSetMuted(true))
        control.request(true)
        // The probe exits before sending anything to Windows.
        assertTrue(control.desiredMuted)
        assertEquals(true, control.beginApply(appliedMuted = true))
        assertFalse(control.dirty)
        control.request(false)
        assertEquals(false, control.beginApply(appliedMuted = true))
        assertNull(control.beginApply(appliedMuted = false))
    }

    @Test fun networkRetryAndVerifiedHeadsetRestoreReconcileTheCurrentPreference() {
        val control = MicrophoneMuteControl(initiallyMuted = false)
        control.retry()
        assertEquals(false, control.beginApply(appliedMuted = false))
        control.request(true)
        control.restored()
        assertNull(control.beginApply(appliedMuted = true))
        control.request(false)
        assertEquals(false, control.beginApply(appliedMuted = true))
    }

    @Test fun commitsSteadyMuteAndUnmuteWithoutPending() {
        val muted = resolveMicrophoneApplyOutcome(muted = true, desired = true, captureEnabled = false, previousApplied = false)
        assertEquals(true, muted.appliedMuted)
        assertFalse(muted.controlDirty)
        assertTrue(muted.desiredMuted)
        assertFalse(muted.pending)

        val unmuted = resolveMicrophoneApplyOutcome(muted = false, desired = false, captureEnabled = true, previousApplied = true)
        assertEquals(false, unmuted.appliedMuted)
        assertFalse(unmuted.controlDirty)
        assertFalse(unmuted.desiredMuted)
        assertFalse(unmuted.pending)
    }

    @Test fun midFlightFlipDuringUnmuteKeepsDirtyAndPendingInsteadOfCommittingOpen() {
        // User tapped Mute while setHostMicrophoneGate(false) was in flight, so the local gate stayed closed.
        val flippedToMute = resolveMicrophoneApplyOutcome(muted = false, desired = true, captureEnabled = false, previousApplied = true)
        assertEquals(true, flippedToMute.appliedMuted)
        assertTrue(flippedToMute.controlDirty)
        assertTrue(flippedToMute.desiredMuted)
        assertTrue(flippedToMute.pending)

        // Even if user flipped back to Unmute (or network hold blocked opening the gate), controlDirty stays true.
        val doubleFlipped = resolveMicrophoneApplyOutcome(muted = false, desired = false, captureEnabled = false, previousApplied = true)
        assertEquals(true, doubleFlipped.appliedMuted)
        assertTrue(doubleFlipped.controlDirty)
        assertFalse(doubleFlipped.desiredMuted)
        assertTrue(doubleFlipped.pending)
    }

    @Test fun midFlightUnmuteDuringMuteKeepsPendingUntilNextApply() {
        val outcome = resolveMicrophoneApplyOutcome(muted = true, desired = false, captureEnabled = false, previousApplied = false)
        assertEquals(true, outcome.appliedMuted)
        assertFalse(outcome.controlDirty)
        assertFalse(outcome.desiredMuted)
        assertTrue(outcome.pending)
    }

    @Test fun dirtyControlSkipsWaitEvenWhenAppliedMatchesDesired() {
        // After a mid-flight Mute cancels an in-flight Unmute, appliedMuted and desiredMuted are both true,
        // but controlDirty is true; the status loop must re-apply immediately rather than sleeping 2 seconds.
        val outcome = resolveMicrophoneApplyOutcome(muted = false, desired = true, captureEnabled = false, previousApplied = true)
        assertFalse(
            shouldWaitForControlSignal(
                closed = false,
                networkHeld = false,
                microphoneReturn = true,
                appliedMuted = outcome.appliedMuted,
                desiredMuted = outcome.desiredMuted,
                controlDirty = outcome.controlDirty,
            )
        )
        assertTrue(
            shouldWaitForControlSignal(
                closed = false,
                networkHeld = false,
                microphoneReturn = true,
                appliedMuted = true,
                desiredMuted = true,
                controlDirty = false,
            )
        )
        assertTrue(
            shouldWaitForControlSignal(
                closed = false,
                networkHeld = true,
                microphoneReturn = true,
                appliedMuted = outcome.appliedMuted,
                desiredMuted = outcome.desiredMuted,
                controlDirty = outcome.controlDirty,
            )
        )
    }
}
