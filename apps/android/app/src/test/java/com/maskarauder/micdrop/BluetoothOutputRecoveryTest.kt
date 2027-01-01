package com.maskarauder.micdrop

import android.media.AudioDeviceInfo
import org.junit.Assert.*
import org.junit.Test

class BluetoothOutputRecoveryTest {
    private val selected = OutputSelection(OutputKind.BLUETOOTH, 40,
        AudioDeviceInfo.TYPE_BLUETOOTH_A2DP, "AA:BB:CC:DD:EE:10")

    @Test fun aHoldWithoutAKnownDurationDoesNotPromiseTheDefaultWindow() {
        val view = SessionView(SessionPhase.PLAYING, outputSelection = selected,
            outputPause = OutputPause.SELECTED_BLUETOOTH)
        assertEquals("Playback paused while restoring the selected Bluetooth output.", playbackArtist(view))
    }

    @Test fun playbackDuplexAndReportUseTheSameRecoveryWindowAsTheSelectedRoute() {
        val timeout = ConnectionTimeout.BLUETOOTH_RECOVERY
        for ((ms, seconds) in listOf(timeout.minimumMs to "5", timeout.defaultMs to "20",
            60500 to "60.5", timeout.maximumMs to "120")) {
            val sessionMs = ConnectionPreferences(timeouts = mapOf(timeout to ms))[timeout]
            val route = OutputRouteChange(selected, bluetoothRecoveryMs = sessionMs.toLong())
            assertTrue(route.verified(route.ticket))
            assertTrue(route.recoverBluetooth(route.ticket, 1000))
            assertFalse(route.expired(1000L + ms - 1))
            assertTrue(route.expired(1000L + ms))

            val view = SessionView(SessionPhase.PLAYING, outputSelection = selected,
                outputPause = OutputPause.SELECTED_BLUETOOTH, bluetoothRecoveryMs = sessionMs)
            val expected = "Playback paused while restoring the selected Bluetooth output (up to $seconds seconds)."
            assertEquals(expected, OutputPause.SELECTED_BLUETOOTH.detail(sessionMs))
            assertEquals(expected, view.outputPauseDetail)
            assertEquals(expected, playbackArtist(view))
            assertEquals("Play desktop audio is off", playbackArtist(view.copy(outputEnabled = false)))
            val duplex = MicrophoneView(view.copy(phase = SessionPhase.RECOVERING), mode = StreamMode.DUPLEX)
            assertEquals(expected, duplex.session.outputPauseDetail)
            assertNull(view.copy(phase = SessionPhase.PAUSED).outputPauseDetail)
            assertNull(view.copy(outputPause = null).outputPauseDetail)
            for (other in OutputPause.entries.filter { it != OutputPause.SELECTED_BLUETOOTH })
                assertEquals(other.detail, view.copy(outputPause = other).outputPauseDetail)
        }
    }

    @Test fun mediaCardStopsAdvertisingRouteWorkAfterClosingPlayback() {
        for (phase in listOf(SessionPhase.PAUSING, SessionPhase.PAUSED, SessionPhase.INTERRUPTED,
            SessionPhase.STOPPING, SessionPhase.ENDED)) {
            val held = SessionView(phase, outputSelection = selected, outputPause = OutputPause.SELECTED_BLUETOOTH)
            assertEquals(phase.name, "Windows audio", playbackArtist(held))
            assertEquals(phase.name, "Windows audio", playbackArtist(SessionView(phase, outputPause = OutputPause.ROUTE)))
        }
        val speakerHold = SessionView(SessionPhase.PAUSED, outputPause = OutputPause.BLUETOOTH)
        assertEquals(OutputPause.BLUETOOTH.detail, playbackArtist(speakerHold))
    }

    @Test fun replacingTheMicrophonePausesAHealthyOutputUntilTheNewWorkerTakesOver() {
        val state = SessionLifecycle()
        assertTrue(state.begin("old", "host"))
        assertTrue(state.update("old", SessionPhase.PLAYING))
        fun live() = state.view.withMicrophoneAudio(true, selected, null, null,
            replacingInput = false) { AudioHolds(false, false) }
        assertFalse(live().outputPaused)
        assertTrue(state.switchRoute("old"))
        // A live output switch can still have both gates open.
        assertFalse(live().outputPaused)
        val switching = state.view.withMicrophoneAudio(true, selected, null, null,
            replacingInput = true) { error("The old receiver was closed") }
        assertEquals("Changing audio device · audio gated",
            MicrophoneView(switching, muted = false, changing = true, mode = StreamMode.DUPLEX).notificationText())
        assertTrue(switching.outputPaused)
        assertTrue(switching.outputEnabled)
        assertNull(switching.outputPauseDetail)
        assertFalse(switching.copy(outputEnabled = false).outputPaused)
    }

    @Test fun duplexResumeShowsTheNewWorkersOutputGateBeforePlaying() {
        val state = SessionLifecycle()
        assertTrue(state.begin("old", "host"))
        assertTrue(state.update("old", SessionPhase.PLAYING))
        assertTrue(state.pause("old", automatic = false, duplex = true))
        assertTrue(state.finish("old", "Paused."))
        val window = PauseWindow()
        window.retain(100L)
        assertTrue(window.beginDuplexResume(state, "new", "host", 110L))
        val gate = AudioOutputGate(held = true)
        fun shown() = state.view.withMicrophoneAudio(gate.enabled, selected, null, null,
            replacingInput = false) { AudioHolds.from(false, false, null, gate) }
        assertEquals(SessionPhase.CONNECTING, shown().phase)
        assertTrue(shown().outputPaused)
        assertFalse(shown().microphoneHeld)
        gate.request(false)
        assertFalse(shown().outputPaused)
        gate.request(true)
        assertTrue(shown().outputPaused)
        gate.verified()
        assertFalse(shown().outputPaused)
    }

    @Test fun replacingTheMicrophoneRetiresTheClosedWorkersBluetoothWait() {
        val state = SessionLifecycle()
        assertTrue(state.begin("old", "host"))
        assertTrue(state.update("old", SessionPhase.PLAYING))
        val headset = MicrophoneSelection(MicrophoneKind.SCO)
        val devices = MicrophoneDevices(headset, selected)
        assertEquals(selected, devices.outputForInputSwitch(StreamMode.DUPLEX, selected, { true }) { null })
        assertTrue(state.switchRoute("old"))
        val switching = state.view.withMicrophoneAudio(true, selected, OutputPause.SELECTED_BLUETOOTH, 60500,
            replacingInput = true) { error("The old receiver was closed") }
        assertTrue(switching.outputPaused)
        assertEquals(selected, switching.outputSelection)
        assertNull(switching.bluetoothRecoveryMs)
        assertEquals(OutputPause.ROUTE.detail, switching.outputPauseDetail)
        val mic = MicrophoneView(switching, muted = false, changing = true, mode = StreamMode.DUPLEX, input = headset)
        assertEquals("Changing audio device · audio gated", mic.notificationText())

        val speaker = state.view.withMicrophoneAudio(true, OutputSelection(), OutputPause.BLUETOOTH, 60500,
            replacingInput = true) { null }
        assertEquals(OutputPause.BLUETOOTH.detail, speaker.outputPauseDetail)
        val live = state.view.withMicrophoneAudio(true, selected, OutputPause.SELECTED_BLUETOOTH, 7500,
            replacingInput = false) { AudioHolds(false, true) }
        assertEquals(OutputPause.SELECTED_BLUETOOTH.detail(7500), live.outputPauseDetail)
        assertEquals(AudioHolds(false, true), live.audioHolds)
    }

    @Test fun closedReceiverFocusHintsDoNotCompeteWithListenAndTalkResume() {
        for (loss in listOf(OutputPause.FOCUS, OutputPause.FOCUS_MANUAL)) {
            val state = SessionLifecycle()
            assertTrue(state.begin("old", "host"))
            assertTrue(state.update("old", SessionPhase.PLAYING))
            val live = state.view.withMicrophoneAudio(true, OutputSelection(), loss, null,
                replacingInput = false) { AudioHolds(false, true) }
            assertEquals(loss.detail, live.outputPauseDetail)

            fun replacement() = state.view.withMicrophoneAudio(true, OutputSelection(), loss, null,
                replacingInput = true) { error("The old receiver was closed") }
            assertTrue(state.switchRoute("old"))
            val switching = replacement()
            val automatic = loss == OutputPause.FOCUS
            assertTrue(state.pause("old", automatic, duplex = true))
            val closing = replacement()
            assertTrue(state.finish("old", "Paused.\nPC receipt"))
            val paused = replacement()
            assertEquals(if (automatic) SessionPhase.INTERRUPTED else SessionPhase.PAUSED, paused.phase)
            assertEquals(duplexPausedMessage(automatic) + "\nPC receipt", paused.message)
            assertTrue(MicrophoneView(paused, mode = StreamMode.DUPLEX).canResume)
            assertTrue(switching.outputPaused && closing.outputPaused && paused.outputPaused)
            assertNull(paused.outputPauseDetail)
            assertNull(closing.outputPauseDetail)
            assertEquals(OutputPause.ROUTE.detail, switching.outputPauseDetail)
        }
    }

    @Test fun customRecoveryDeadlineSurvivesRebindingButDoesNotExtendNewSelectionVerification() {
        val route = OutputRouteChange(selected, bluetoothRecoveryMs = 60500)
        route.verified(route.ticket)
        route.recoverBluetooth(route.ticket, 1000)
        route.rebind(route.ticket, selected.copy(deviceId = 90))
        route.trackStarted()
        route.beginCheck(route.ticket, 40000)
        assertFalse(route.expired(61499))
        assertTrue(route.expired(61500))
        val old = route.ticket
        route.request(OutputSelection(OutputKind.PHONE, deviceType = AudioDeviceInfo.TYPE_BUILTIN_SPEAKER))
        assertFalse(route.verified(old))
        route.beginCheck(route.ticket, 62000)
        assertFalse(route.expired(66999))
        assertTrue(route.expired(67000))
    }

    @Test fun recoveryWaitsTwentySecondsAndRejectsTheOldTracksAcknowledgment() {
        val route = OutputRouteChange(selected)
        val old = route.ticket
        assertTrue(route.verified(old))
        assertTrue(route.recoverBluetooth(old, 1000))
        assertTrue(route.pending)
        assertTrue(route.recovering)
        assertFalse(route.verified(old))
        assertFalse(route.rebind(old, selected.copy(deviceId = 60)))
        assertFalse(route.expired(20999))
        assertTrue(route.expired(21000))
    }

    @Test fun repeatedEventsPortRecreationAndTrackRestartCannotExtendTheDeadline() {
        val route = OutputRouteChange(selected)
        route.verified(route.ticket)
        assertTrue(route.recoverBluetooth(route.ticket, 1000))
        assertFalse(route.recoverBluetooth(route.ticket, 9000))
        assertTrue(route.rebind(route.ticket, selected.copy(deviceId = 60, address = selected.address.lowercase())))
        route.beginCheck(route.ticket, 15000)
        route.trackStarted()
        route.beginCheck(route.ticket, 20000)
        assertTrue(route.recovering)
        assertFalse(route.expired(20999))
        assertTrue(route.expired(21000))
    }

    @Test fun rebindCannotChangeHeadsetProfileOrPhysicalIdentity() {
        val route = OutputRouteChange(selected)
        route.verified(route.ticket); route.recoverBluetooth(route.ticket, 0)
        assertFalse(route.rebind(route.ticket, selected.copy(deviceId = 60, address = "AA:BB:CC:DD:EE:20")))
        assertFalse(route.rebind(route.ticket, selected.copy(kind = OutputKind.LE,
            deviceType = AudioDeviceInfo.TYPE_BLE_HEADSET)))
        assertTrue(route.rebind(route.ticket, selected.copy(deviceId = 60)))
        assertEquals(60, route.selection.deviceId)
    }

    @Test fun successfulRecoveryPreservesUserSilenceAndAllowsANewIndependentEpisode() {
        for (enabled in listOf(false, true)) {
            val route = OutputRouteChange(selected)
            val gate = AudioOutputGate(enabled = enabled)
            route.verified(route.ticket); route.recoverBluetooth(route.ticket, 0); gate.hold()
            assertTrue(gate.muted)
            if (route.verified(route.ticket)) gate.verified()
            assertEquals(!enabled, gate.muted)
            assertFalse(route.recovering)
            assertTrue(route.recoverBluetooth(route.ticket, 30000))
            assertFalse(route.expired(49999))
            assertTrue(route.expired(50000))
        }
    }

    @Test fun stopOrANewOutputChoiceCancelsTheOriginalRecovery() {
        val route = OutputRouteChange(selected)
        route.verified(route.ticket); route.recoverBluetooth(route.ticket, 0)
        val old = route.ticket
        assertTrue(route.request(OutputSelection()))
        assertFalse(route.recovering)
        assertFalse(route.verified(old))
        assertFalse(route.rebind(old, selected.copy(deviceId = 60)))
        assertFalse(route.recoverBluetooth(route.ticket, 10000))
        assertTrue(route.verified(route.ticket))
        assertTrue(route.request(selected))
        route.recoverBluetooth(route.ticket, 10000)
        val stopped = route.ticket
        route.stop()
        assertFalse(route.verified(stopped))
        assertFalse(route.rebind(stopped, selected.copy(deviceId = 60)))
        assertFalse(route.recoverBluetooth(stopped, 30000))
        route.trackStarted()
        assertFalse(route.pending)
        assertFalse(route.recovering)
    }

    @Test fun selectedOutputRecoveryLeavesBothDuplexMicrophoneMuteChoicesUsable() {
        for (muted in listOf(false, true)) for (enabled in listOf(false, true)) {
            val view = MicrophoneView(SessionView(SessionPhase.PLAYING, outputEnabled = enabled,
                outputPause = OutputPause.SELECTED_BLUETOOTH), muted = muted, mode = StreamMode.DUPLEX)
            assertTrue(view.ownsSession)
            assertTrue(view.canSetMuted(!muted))
            assertTrue(view.canChooseInput)
            assertTrue(view.session.canSetOutput)
            assertFalse(view.canResume)
        }
    }

    @Test fun settlingClearsQueuedRecreationWithoutRenewingTheFiniteBudget() {
        val budget = OutputRestartBudget()
        budget.request(); assertTrue(budget.take(0))
        budget.request(); budget.settled(); assertFalse(budget.take(1000))
        budget.request(); assertTrue(budget.take(1000))
        budget.request(); budget.settled(); budget.request()
        assertFalse(budget.take(5000))
        budget.newRoute(); budget.request(); assertTrue(budget.take(10000))
    }
}
