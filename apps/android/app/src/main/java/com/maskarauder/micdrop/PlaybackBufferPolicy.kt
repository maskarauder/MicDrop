// SPDX-License-Identifier: MPL-2.0
package com.maskarauder.micdrop

// Pure playback buffer & focus-resume timing policy (Context-free for JVM unit tests).
internal object PlaybackBufferPolicy {
    // Per-PeerConnectionFactory WebRTC NetEq DelayManager field trial.
    // NetEq estimates the 99th percentile of recent delay peaks and gives
    // older samples more weight. Whether a spike raises the target and how
    // long it stays elevated depend on the stream's delay history.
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
