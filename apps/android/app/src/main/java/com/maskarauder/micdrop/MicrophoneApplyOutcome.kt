package com.maskarauder.micdrop

// StreamReceiver serializes request, beginApply, takeRecoveryReport and restored with audioLock.
// Route probes and the worker's wait predicate read these fields outside it.
internal class MicrophoneMuteControl(initiallyMuted: Boolean) {
    @Volatile var desiredMuted = initiallyMuted
        private set
    @Volatile var dirty = false
        private set
    private var recoveryReported = false

    fun request(muted: Boolean) {
        desiredMuted = muted
        recoveryReported = false
        // A quick Unmute -> Mute still needs to finish the UI change and
        // tear down any probe, even when Windows was muted throughout.
        dirty = true
    }

    fun beginApply(appliedMuted: Boolean?): Boolean? {
        if (!dirty && appliedMuted == desiredMuted) return null
        // Consume only work known at the start. A request during the probe
        // or host round trip must survive completion of this apply.
        dirty = false
        return desiredMuted
    }

    // Headset recovery bypasses beginApply. Acknowledge even a quick Unmute
    // then Mute once, without clearing work that still needs a verified route.
    fun takeRecoveryReport(): Boolean? {
        if (recoveryReported) return null
        recoveryReported = true
        return desiredMuted
    }

    fun retry() { dirty = true }
    fun restored() { dirty = false; recoveryReported = false }
}

internal data class MicrophoneApplyOutcome(
    val appliedMuted: Boolean?,
    val controlDirty: Boolean,
    val desiredMuted: Boolean,
    val pending: Boolean,
)

// Commit an unmute only when the local sample gate actually opened. If the user
// flipped back to muted (or network hold intervened) while the host gate request
// was in flight, keep controlDirty = true so a subsequent flip back to unmuted
// cannot skip opening the local sample gate.
internal fun resolveMicrophoneApplyOutcome(
    muted: Boolean,
    desired: Boolean,
    captureEnabled: Boolean,
    previousApplied: Boolean?,
): MicrophoneApplyOutcome {
    if (!muted && !captureEnabled) {
        return MicrophoneApplyOutcome(
            appliedMuted = previousApplied,
            controlDirty = true,
            desiredMuted = desired,
            pending = true,
        )
    }
    return MicrophoneApplyOutcome(
        appliedMuted = muted,
        controlDirty = false,
        desiredMuted = desired,
        pending = desired != muted,
    )
}

// Match applyMicrophoneControl()'s skip condition: only sleep on controlSignal
// when appliedMuted matches desiredMuted AND no dirty control retry is pending.
internal fun shouldWaitForControlSignal(
    closed: Boolean,
    networkHeld: Boolean,
    microphoneReturn: Boolean,
    appliedMuted: Boolean?,
    desiredMuted: Boolean,
    controlDirty: Boolean,
): Boolean =
    !closed && (networkHeld || !microphoneReturn || (appliedMuted == desiredMuted && !controlDirty))
