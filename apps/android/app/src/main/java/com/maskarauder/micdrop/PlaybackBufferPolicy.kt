// SPDX-License-Identifier: MPL-2.0
package com.maskarauder.micdrop

// Pure playback buffer & focus-resume timing policy (Context-free for JVM unit tests).
internal object PlaybackBufferPolicy {
    // Per-PeerConnectionFactory WebRTC NetEq DelayManager field trial.
    // On a clean link (packets arriving on time), the 99th percentile stays at
    // NetEq's normal 20-40 ms target (+0 ms added delay). After a jitter spike,
    // forget_factor=0.996 per 500 ms holds the elevated buffer (~80 ms) for ~60 s
    // after one spike (~2 min on repeated spikes) instead of WebRTC's ~8 s default,
    // breaking repeated sawtooth glitches before relaxing back down once quiet.
    const val ADAPTIVE_JITTER_HOLD_FIELD_TRIALS =
        "WebRTC-Audio-NetEqDelayManagerConfig/quantile:0.99,forget_factor:0.996,resample_interval_ms:500/"

    // Brief post-call settle delay after AUDIOFOCUS_GAIN (and after foreground
    // service promotion) so Bluetooth finishes its HFP/SCO -> A2DP handoff before
    // /offer allocates a host session and opens AudioTrack. Adds 0 ms audio latency.
    const val FOCUS_REGAIN_BLUETOOTH_SETTLE_MS = 750L

    fun webrtcFieldTrials(adaptiveJitterHold: Boolean): String? =
        ADAPTIVE_JITTER_HOLD_FIELD_TRIALS.takeIf { adaptiveJitterHold }

    fun focusRegainSettleDelayMs(
        resume: SessionResume.Reason?,
        mode: StreamMode,
        usesMediaOutput: Boolean,
        outputSelection: OutputSelection,
        expectedBluetoothRoute: Boolean,
    ): Long {
        if (resume != SessionResume.Reason.FOCUS_REGAIN) return 0L
        if (!mode.playback || !usesMediaOutput) return 0L
        val bluetoothOutput = outputSelection.kind.bluetooth || (!outputSelection.explicit && expectedBluetoothRoute)
        return if (bluetoothOutput) FOCUS_REGAIN_BLUETOOTH_SETTLE_MS else 0L
    }
}
