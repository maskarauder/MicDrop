// SPDX-License-Identifier: MPL-2.0
package com.maskarauder.micdrop

import org.junit.Assert.*
import org.junit.Test

class PlaybackBufferPolicyTest {
    @Test fun adaptiveJitterHoldFieldTrialsAreOptInAndWellFormed() {
        assertNull(PlaybackBufferPolicy.webrtcFieldTrials(false))
        val enabled = requireNotNull(PlaybackBufferPolicy.webrtcFieldTrials(true))
        assertTrue(enabled.startsWith("WebRTC-Audio-NetEqDelayManagerConfig/"))
        assertTrue(enabled.endsWith("/"))
        assertTrue(enabled.contains("quantile:0.99"))
        assertTrue(enabled.contains("forget_factor:0.996"))
        assertTrue(enabled.contains("resample_interval_ms:500"))
    }

    @Test fun focusRegainSettleDelayAppliesOnlyToAutomaticBluetoothMediaResume() {
        val btExplicit = OutputSelection(kind = OutputKind.BLUETOOTH, deviceId = 7)
        val leExplicit = OutputSelection(kind = OutputKind.LE, deviceId = 8)
        val speakerExplicit = OutputSelection(kind = OutputKind.PHONE, deviceId = 1)
        val wiredExplicit = OutputSelection(kind = OutputKind.WIRED, deviceId = 2)
        val defaultRoute = OutputSelection()

        // Explicit Bluetooth / LE media outputs settle on FOCUS_REGAIN.
        assertEquals(
            PlaybackBufferPolicy.FOCUS_REGAIN_BLUETOOTH_SETTLE_MS,
            PlaybackBufferPolicy.focusRegainSettleDelayMs(
                SessionResume.Reason.FOCUS_REGAIN, StreamMode.PLAYBACK, true, btExplicit, false
            ),
        )
        assertEquals(
            PlaybackBufferPolicy.FOCUS_REGAIN_BLUETOOTH_SETTLE_MS,
            PlaybackBufferPolicy.focusRegainSettleDelayMs(
                SessionResume.Reason.FOCUS_REGAIN, StreamMode.DUPLEX, true, leExplicit, false
            ),
        )
        // Default output settles on FOCUS_REGAIN only when Bluetooth is the predicted route.
        assertEquals(
            PlaybackBufferPolicy.FOCUS_REGAIN_BLUETOOTH_SETTLE_MS,
            PlaybackBufferPolicy.focusRegainSettleDelayMs(
                SessionResume.Reason.FOCUS_REGAIN, StreamMode.PLAYBACK, true, defaultRoute, true
            ),
        )
        assertEquals(
            0L,
            PlaybackBufferPolicy.focusRegainSettleDelayMs(
                SessionResume.Reason.FOCUS_REGAIN, StreamMode.PLAYBACK, true, defaultRoute, false
            ),
        )
        // Explicit non-Bluetooth outputs never wait even if Bluetooth is also attached.
        assertEquals(
            0L,
            PlaybackBufferPolicy.focusRegainSettleDelayMs(
                SessionResume.Reason.FOCUS_REGAIN, StreamMode.PLAYBACK, true, speakerExplicit, true
            ),
        )
        assertEquals(
            0L,
            PlaybackBufferPolicy.focusRegainSettleDelayMs(
                SessionResume.Reason.FOCUS_REGAIN, StreamMode.PLAYBACK, true, wiredExplicit, true
            ),
        )
        // Non-FOCUS_REGAIN connects/resumes never wait.
        for (reason in listOf(null, SessionResume.Reason.MANUAL, SessionResume.Reason.AUTOMATIC)) {
            assertEquals(
                0L,
                PlaybackBufferPolicy.focusRegainSettleDelayMs(
                    reason, StreamMode.PLAYBACK, true, btExplicit, true
                ),
            )
        }
        // Microphone-only or Bluetooth-headset-mic duplex (which runs its own SCO/LE prepare) never waits here.
        assertEquals(
            0L,
            PlaybackBufferPolicy.focusRegainSettleDelayMs(
                SessionResume.Reason.FOCUS_REGAIN, StreamMode.MICROPHONE, false, btExplicit, true
            ),
        )
        assertEquals(
            0L,
            PlaybackBufferPolicy.focusRegainSettleDelayMs(
                SessionResume.Reason.FOCUS_REGAIN, StreamMode.DUPLEX, false, btExplicit, true
            ),
        )
    }
}
