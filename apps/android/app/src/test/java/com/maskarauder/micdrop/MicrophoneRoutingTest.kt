package com.maskarauder.micdrop

import android.media.AudioManager
import org.junit.Assert.*
import org.junit.Test

class MicrophoneRoutingTest {
    @Test fun matchingHeadsetCannotBorrowAnotherAppsCommunicationRoute() {
        fun activate(owned: Boolean) = MicrophoneRouting.activateBluetoothRoute(
            ownsCommunication = owned,
            routeMatches = true,
            currentMode = AudioManager.MODE_IN_COMMUNICATION,
            claimOwnership = { error("unexpected ownership change") },
            setMode = { error("unexpected mode change") },
            selectDevice = { error("unexpected device selection") },
        )
        val rejected = assertThrows(MicrophoneRouteException::class.java) { activate(false) }
        assertEquals(MicrophoneRouteProblem.IN_USE, rejected.problem)
        activate(true) // Unmute on our own active headset needs no new request.
    }

    @Test fun staleHeadsetMatchStillChecksCurrentMode() {
        val requests = mutableListOf<String>()
        fun activate(mode: Int) = MicrophoneRouting.activateBluetoothRoute(
            ownsCommunication = true,
            routeMatches = true,
            currentMode = mode,
            claimOwnership = {},
            setMode = { assertEquals(AudioManager.MODE_IN_COMMUNICATION, it); requests.add("mode") },
            selectDevice = { requests.add("device"); true },
        )
        val rejected = assertThrows(MicrophoneRouteException::class.java) { activate(AudioManager.MODE_IN_CALL) }
        assertEquals(MicrophoneRouteProblem.IN_USE, rejected.problem)
        assertTrue(requests.isEmpty())
        activate(AudioManager.MODE_NORMAL) // Android idled the route while the microphone was muted.
        assertEquals(listOf("mode", "device"), requests)
    }

    @Test fun bluetoothActivationRejectsActiveCallOrForeignCommunicationModeWithoutMutatingAudioMode() {
        val foreignModes = listOf(
            AudioManager.MODE_IN_CALL,
            AudioManager.MODE_RINGTONE,
            AudioManager.MODE_CALL_SCREENING,
            AudioManager.MODE_IN_COMMUNICATION,
        )
        for (mode in foreignModes) {
            var claimed = false
            var modeChanged = false
            var selected = false
            val error = assertThrows(MicrophoneRouteException::class.java) {
                MicrophoneRouting.activateBluetoothRoute(
                    ownsCommunication = false,
                    currentMode = mode,
                    claimOwnership = { claimed = true },
                    setMode = { modeChanged = true },
                    selectDevice = { selected = true; true },
                )
            }
            assertEquals(MicrophoneRouteProblem.IN_USE, error.problem)
            assertFalse(claimed)
            assertFalse(modeChanged)
            assertFalse(selected)
        }

        for (mode in listOf(AudioManager.MODE_IN_CALL, AudioManager.MODE_RINGTONE, AudioManager.MODE_CALL_SCREENING)) {
            var modeChanged = false
            var selected = false
            val error = assertThrows(MicrophoneRouteException::class.java) {
                MicrophoneRouting.activateBluetoothRoute(
                    ownsCommunication = true,
                    currentMode = mode,
                    claimOwnership = {},
                    setMode = { modeChanged = true },
                    selectDevice = { selected = true; true },
                )
            }
            assertEquals(MicrophoneRouteProblem.IN_USE, error.problem)
            assertFalse(modeChanged)
            assertFalse(selected)
        }
    }

    @Test fun bluetoothActivationTranslatesVanishedDeviceIllegalArgumentExceptionToUnverified() {
        var claimed = false
        val setModes = mutableListOf<Int>()
        val error = assertThrows(MicrophoneRouteException::class.java) {
            MicrophoneRouting.activateBluetoothRoute(
                ownsCommunication = false,
                currentMode = AudioManager.MODE_NORMAL,
                claimOwnership = { claimed = true },
                setMode = { setModes.add(it) },
                selectDevice = { throw IllegalArgumentException("Device disappeared") },
            )
        }
        assertEquals(MicrophoneRouteProblem.UNVERIFIED, error.problem)
        assertTrue(claimed)
        assertEquals(listOf(AudioManager.MODE_IN_COMMUNICATION), setModes)
        assertEquals(SessionFailure.INPUT_UNVERIFIED, SessionFailure.from(error))
    }

    @Test fun bluetoothActivationHandlesNormalAndOwnedCommunicationModes() {
        var claimed = false
        val modes = mutableListOf<Int>()
        MicrophoneRouting.activateBluetoothRoute(
            ownsCommunication = false,
            currentMode = AudioManager.MODE_NORMAL,
            claimOwnership = { claimed = true },
            setMode = { modes.add(it) },
            selectDevice = { true },
        )
        assertTrue(claimed)
        assertEquals(listOf(AudioManager.MODE_IN_COMMUNICATION), modes)

        modes.clear()
        MicrophoneRouting.activateBluetoothRoute(
            ownsCommunication = true,
            currentMode = AudioManager.MODE_IN_COMMUNICATION,
            claimOwnership = {},
            setMode = { modes.add(it) },
            selectDevice = { true },
        )
        assertTrue(modes.isEmpty())

        val rejected = assertThrows(MicrophoneRouteException::class.java) {
            MicrophoneRouting.activateBluetoothRoute(
                ownsCommunication = true,
                currentMode = AudioManager.MODE_NORMAL,
                claimOwnership = {},
                setMode = { modes.add(it) },
                selectDevice = { false },
            )
        }
        assertEquals(MicrophoneRouteProblem.UNVERIFIED, rejected.problem)
        assertEquals(listOf(AudioManager.MODE_IN_COMMUNICATION), modes)
    }
}
