package com.maskarauder.micdrop

import org.junit.Assert.*
import org.junit.Test

class AudioOutputGateTest {
    @Test fun playbackShowsTheActualGateBeforeAndAfterTheSwitchingCallback() {
        val gate = AudioOutputGate()
        val selected = OutputSelection(OutputKind.PHONE)
        fun shown(phase: SessionPhase) = SessionView(phase, hostDeafened = true)
            .withPlaybackAudio(gate.enabled, selected, null, 7500) { AudioHolds.from(false, true, null, gate) }
        gate.hold()
        assertTrue(shown(SessionPhase.CONNECTING).outputPaused)
        val held = shown(SessionPhase.PLAYING)
        assertTrue(held.outputPaused)
        assertEquals("Windows audio", playbackArtist(held))
        assertTrue(shown(SessionPhase.SWITCHING).outputPaused)
        gate.request(false)
        assertFalse(shown(SessionPhase.PLAYING).outputPaused)
        assertEquals("Play desktop audio is off", playbackArtist(shown(SessionPhase.PLAYING)))
        gate.request(true)
        assertTrue(shown(SessionPhase.SWITCHING).outputPaused)
        gate.verified()
        assertFalse(shown(SessionPhase.SWITCHING).outputPaused)
        assertFalse(shown(SessionPhase.PLAYING).outputPaused)
    }

    @Test fun mediaCardBuffersDuringAPlayingHoldWithoutChangingPlayIntent() {
        val live = SessionView(SessionPhase.PLAYING, audioHolds = AudioHolds(false, true))
        fun card(view: SessionView) = MediaPresentation.of(view, false, false)
        assertEquals(MediaPresentation(true, true, true, false), card(live))
        assertFalse(card(live.copy(outputEnabled = false)).buffering)
        assertFalse(card(live.copy(audioHolds = AudioHolds(false, false))).buffering)
        assertTrue(card(live.copy(audioHolds = null, outputPause = OutputPause.BLUETOOTH)).buffering)
        assertTrue(card(live.copy(phase = SessionPhase.SWITCHING, audioHolds = null)).buffering)
        assertFalse(card(live.copy(phase = SessionPhase.PAUSING)).buffering)
        val pausing = live.copy(phase = SessionPhase.PAUSING, audioHolds = null)
        assertFalse(card(pausing).buffering)
        assertTrue(MediaPresentation.of(pausing, true, false).suppressed)
        assertTrue(MediaPresentation.of(pausing, false, true).buffering)
        assertTrue(card(pausing.copy(outputPause = OutputPause.ROUTE)).buffering)
    }

    @Test fun networkAndRouteHoldsDoNotOutliveTheWorker() {
        fun shown(phase: SessionPhase, network: Boolean, pause: OutputPause? = null) =
            SessionView(phase).withPlaybackAudio(true, OutputSelection(), pause, 7500) {
                AudioHolds.from(network, true, null, AudioOutputGate())
            }
        assertTrue(shown(SessionPhase.PLAYING, true).outputPaused)
        assertFalse(shown(SessionPhase.RECOVERING, false).outputPaused)
        assertTrue(SessionView(SessionPhase.RECOVERING).withPlaybackAudio(
            true, OutputSelection(), null, null) { null }.outputPaused)
        val route = shown(SessionPhase.PLAYING, false, OutputPause.SELECTED_BLUETOOTH)
        assertTrue(route.outputPaused)
        assertEquals(OutputPause.SELECTED_BLUETOOTH.detail(7500), route.outputPauseDetail)
        for (phase in SessionPhase.entries.filterNot { SessionView(it).runningWithDevices }) {
            val closed = SessionView(phase).withPlaybackAudio(true, OutputSelection(), null, null) {
                error("A closing session must not read the old worker")
            }
            assertNull(closed.audioHolds)
        }
    }

    @Test fun silenceIsNotAHoldAndVerificationNeverClearsStop() {
        for (enabled in listOf(false, true)) {
            val gate = AudioOutputGate(enabled, held = true)
            assertTrue(gate.playbackHeld)
            gate.verified()
            assertFalse(gate.playbackHeld)
            assertEquals(!enabled, gate.muted)
            gate.request(!enabled)
            assertFalse(gate.playbackHeld)
            assertEquals(enabled, gate.muted)
            gate.stop()
            gate.verified()
            assertTrue(gate.playbackHeld)
            assertTrue(gate.muted)
        }
    }

    @Test fun silenceCanBeSetBeforeTheOutputModuleExists() {
        val gate = AudioOutputGate(enabled = false)
        assertTrue(gate.muted)
        gate.request(true)
        assertFalse(gate.muted)
        gate.request(false)
        assertTrue(gate.muted)
    }

    @Test fun verifiedRouteRecoveryDoesNotOverrideUserSilence() {
        val gate = AudioOutputGate()
        gate.hold()
        gate.request(true)
        assertTrue(gate.muted) // Enabling audio cannot bypass route verification.
        gate.request(false)
        gate.verified()
        assertTrue(gate.muted)
        gate.hold(); gate.verified()
        assertTrue(gate.muted)
        gate.request(true)
        assertFalse(gate.muted)
    }

    @Test fun outputOffSurvivesRouteVerificationDuringThePreferenceUpdate() {
        for (fromWindows in listOf(false, true)) {
            val gate = AudioOutputGate(held = true)
            val preferences = AudioPreferences(microphoneEnabled = true)
            var written: Map<String, Any?>? = null
            val store = AudioSettingsStore({
                // The worker can finish verifying a route while the service reads settings.
                gate.verified()
                assertTrue("fromWindows=$fromWindows", gate.muted)
                preferences.fields()
            }) { written = it }
            applyOutputSetting(false, gate::request) { store.update { it.afterOutput(false, fromWindows) } }
            assertTrue(gate.muted)
            val expected = if (fromWindows) preferences else preferences.copy(outputEnabled = false)
            assertEquals(expected.fields(), written)
        }
    }

    @Test fun outputOnWaitsForTheUpdateAndStillHonorsRouteHolds() {
        val gate = AudioOutputGate(enabled = false, held = true)
        var updated = false
        applyOutputSetting(true, gate::request) {
            assertFalse(gate.enabled)
            updated = true
        }
        assertTrue(updated)
        assertTrue(gate.enabled)
        assertTrue(gate.muted)
        gate.verified()
        assertFalse(gate.muted)
    }

    @Test fun aFreshFocusResumeCanKeepBothItsInitialHoldAndSilence() {
        val previous = AudioOutputGate()
        previous.request(false)
        val resumed = AudioOutputGate(previous.enabled, held = true)
        assertTrue(resumed.muted)
        resumed.verified()
        assertTrue(resumed.muted)
        resumed.request(true)
        assertFalse(resumed.muted)
    }

    @Test fun stopWinsOverLateVerificationAndEnableRequests() {
        for (enabled in listOf(true, false)) {
            val gate = AudioOutputGate(enabled, held = true)
            gate.stop()
            gate.verified(); gate.request(true)
            assertTrue(gate.muted)
            gate.hold(); gate.verified()
            assertTrue(gate.muted)
        }
    }

    @Test fun onlyRetainedSessionsAcceptOutputChanges() {
        for (phase in SessionPhase.entries) {
            val allowed = phase !in listOf(SessionPhase.IDLE, SessionPhase.ENDED, SessionPhase.STOPPING)
            assertEquals(allowed, SessionView(phase).canSetOutput)
        }
    }
}
