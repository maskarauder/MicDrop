package com.maskarauder.micdrop

import android.media.AudioManager
import org.junit.Assert.*
import org.junit.Test

class MicrophoneRoutingTest {
    @Test fun releasedHeadsetWaitsForNormalModeWithoutSpendingReselections() {
        val request = HeadsetModeRequest()
        val recovery = HeadsetRecovery().also { it.request(1000) }
        request.claim()
        var releases = 0
        repeat(2) { request.releaseForRecovery(AudioManager.MODE_IN_COMMUNICATION) { releases++ } }
        assertEquals(1, releases)
        assertFalse(request.owned)
        assertTrue(request.canRequest(AudioManager.MODE_NORMAL)) // The original SCO profile may now be requested.
        assertFalse(request.canRequest(AudioManager.MODE_IN_COMMUNICATION))

        // The selected headset is present but we no longer have a mode request.
        for (now in 1500L..19000L step 500) {
            assertTrue(recovery.canReselect(now))
            assertFalse(request.restore(AudioManager.MODE_IN_COMMUNICATION, true, recovery, now) {
                error("replaced another communication request")
            })
        }
        assertFalse(request.owned)
        assertEquals(2000L, recovery.remaining(19000))
        var acquired = 0
        assertTrue(request.restore(AudioManager.MODE_NORMAL, true, recovery, 19000) { acquired++ })
        assertEquals(1, acquired)
        assertTrue(request.owned)
        assertFalse(recovery.canReselect(19499))
        for (now in listOf(19500L, 20000L))
            assertTrue(request.restore(AudioManager.MODE_IN_COMMUNICATION, true, recovery, now) { error("already active") })
        assertFalse(recovery.canReselect(20500))
        assertEquals(500L, recovery.remaining(20500))
    }

    @Test fun aReleasedRouteCannotBeReacquiredOnStopExpiryOrAnUnscheduledProbe() {
        for (reason in listOf("stop", "expiry", "probe")) {
            val request = HeadsetModeRequest().apply { claim(); releaseForRecovery(AudioManager.MODE_NORMAL) {} }
            val recovery = HeadsetRecovery().also { it.request(1000) }
            assertTrue(recovery.canReselect(1001))
            if (reason == "stop") recovery.cancel()
            val now = if (reason == "expiry") 21000L else 1002L
            assertFalse(request.restore(AudioManager.MODE_NORMAL, reason != "probe", recovery, now) {
                error("late mode request")
            })
            assertFalse(request.owned)
            assertFalse(request.canRequest(AudioManager.MODE_IN_COMMUNICATION))
        }
    }

    @Test fun recoveryRejectsCallsAndReassertsOnlyAnOwnedIdledProbe() {
        val request = HeadsetModeRequest()
        val recovery = HeadsetRecovery().also { it.request(1000) }
        assertFalse(request.canRequest(AudioManager.MODE_NORMAL))
        request.claim()
        var changes = 0
        assertTrue(request.restore(AudioManager.MODE_NORMAL, false, recovery, 1000) { changes++ })
        assertEquals(1, changes)
        for (released in listOf(false, true)) {
            if (released) request.releaseForRecovery(AudioManager.MODE_IN_COMMUNICATION) {}
            assertFalse(request.canRequest(AudioManager.MODE_IN_CALL))
            val inUse = assertThrows(MicrophoneRouteException::class.java) {
                request.restore(AudioManager.MODE_IN_CALL, true, recovery, 1001) { error("changed call mode") }
            }
            assertEquals(MicrophoneRouteProblem.IN_USE, inUse.problem)
            assertTrue(recovery.canReselect(1001))
        }
        request.reset()
        assertFalse(request.canRequest(AudioManager.MODE_NORMAL))
    }

    @Test fun failedReleaseOrReacquisitionLeavesAnOwnedRequestForTeardown() {
        val request = HeadsetModeRequest().apply { claim() }
        assertThrows(IllegalStateException::class.java) {
            request.releaseForRecovery(AudioManager.MODE_NORMAL) { error("release failed") }
        }
        assertTrue(request.owned)
        request.releaseForRecovery(AudioManager.MODE_NORMAL) {}
        assertFalse(request.owned)
        val recovery = HeadsetRecovery().also { it.request(1000) }
        assertThrows(IllegalStateException::class.java) {
            request.restore(AudioManager.MODE_NORMAL, true, recovery, 1001) { error("mode request failed") }
        }
        assertTrue(request.owned)
    }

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
