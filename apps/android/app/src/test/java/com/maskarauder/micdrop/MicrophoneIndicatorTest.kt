// SPDX-License-Identifier: MPL-2.0
package com.maskarauder.micdrop

import org.junit.Assert.assertEquals
import org.junit.Test

class MicrophoneIndicatorTest {
    @Test fun savedChoiceAndPendingPermissionAreNotLiveCapture() {
        for (phase in listOf(SessionPhase.IDLE, SessionPhase.ENDED)) {
            val idle = MicrophoneView(SessionView(phase))
            assertEquals(MicIndicator.OFF, microphoneIndicator(false, false, idle))
            assertEquals(MicIndicator.OFF, microphoneIndicator(false, true, idle))
            assertEquals(MicIndicator.SELECTED, microphoneIndicator(true, false, idle))
            assertEquals(MicIndicator.PENDING, microphoneIndicator(true, true, idle))
        }
    }

    @Test fun retainedSessionAndHoldsOverrideThePreference() {
        for (mode in listOf(StreamMode.MICROPHONE, StreamMode.DUPLEX)) {
            val starting = MicrophoneView(SessionView(SessionPhase.CONNECTING), muted = false, changing = true, mode = mode)
            val live = starting.copy(session = SessionView(SessionPhase.PLAYING), changing = false)
            assertEquals(MicIndicator.STARTING, microphoneIndicator(true, false, starting))
            assertEquals(MicIndicator.STARTING, microphoneIndicator(true, false, live.copy(changing = true)))
            assertEquals(MicIndicator.ON, microphoneIndicator(true, false, live))
            val held = live.copy(session = SessionView(SessionPhase.RECOVERING))
            assertEquals(MicIndicator.PAUSED, microphoneIndicator(true, false, held))
            assertEquals(MicIndicator.MUTED, microphoneIndicator(false, false, held.copy(muted = true)))
        }
        val paused = MicrophoneView(SessionView(SessionPhase.PAUSED), muted = false, mode = StreamMode.DUPLEX)
        assertEquals(MicIndicator.PAUSED, microphoneIndicator(true, true, paused))
    }
}
