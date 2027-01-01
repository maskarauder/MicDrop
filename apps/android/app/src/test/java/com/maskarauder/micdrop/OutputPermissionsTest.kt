package com.maskarauder.micdrop

import android.Manifest
import org.junit.Assert.*
import org.junit.Test

class OutputPermissionsTest {
    @Test fun aDelayedGrantKeepsTheOriginalComputerAndBothDirections() {
        for (listen in listOf(true, false)) for (mic in listOf(true, false)) {
            val shown = AudioPreferences(outputEnabled = listen, microphoneEnabled = mic)
            val consent = ConnectionConsent(4, shown)
            assertNull(consent.refusal(4, shown.copy(fastRecovery = false, noiseReduction = true), locked = false))
            assertNotNull(consent.refusal(4, shown.copy(microphoneEnabled = !mic), locked = false))
            assertNotNull(consent.refusal(4, shown.copy(outputEnabled = !listen), locked = false))
            assertNotNull(consent.refusal(5, shown, locked = false))
            val voice = ConnectionConsent(4, shown, VoiceStart(4, shown))
            assertEquals("Unlock your phone first.", voice.refusal(4, shown, locked = true))
            assertNull(consent.refusal(4, shown, locked = true))
        }
    }

    @Test fun outputPreflightSeparatesNearbyDenialFromAChangedOrMissingRoute() {
        val chosen = OutputSelection(OutputKind.BLUETOOTH, 8)
        val saved = AudioPreferences(preferredOutputKind = chosen.kind)
        var granted = false
        fun checkRoute(prefs: AudioPreferences = saved, lookup: () -> OutputSelection?) =
            OutputPermissions.requireOutput(chosen, prefs, { granted }) { lookup() }
        fun unavailable(block: () -> Unit) =
            assertThrows(OutputPermissions.Unavailable::class.java) { block() }.denial

        assertEquals(OutputPermissions.DENIED, unavailable { checkRoute { error("permission required") } })
        for (result in listOf(chosen, null)) {
            granted = true
            assertEquals(OutputPermissions.DENIED, unavailable { checkRoute { granted = false; result } })
        }
        granted = true
        assertNull(unavailable { checkRoute(AudioPreferences()) { error("selection changed") } })
        assertNull(unavailable { checkRoute { null } })
        val refreshed = chosen.copy(deviceId = 9)
        assertSame(refreshed, checkRoute { refreshed })
    }

    @Test fun eachExplicitBluetoothProfileRequestsOnlyNearbyDevices() {
        for (kind in listOf(OutputKind.BLUETOOTH, OutputKind.LE, OutputKind.HEARING_AID)) {
            assertEquals(listOf(Manifest.permission.BLUETOOTH_CONNECT, Manifest.permission.BLUETOOTH_SCAN), OutputPermissions.required(kind))
            assertEquals(OutputPermissions.required(kind), OutputPermissions.missing(kind) { false })
            assertNotNull(OutputPermissions.denial(kind) { false })
        }
    }

    @Test fun listeningCanIdentifyBluetoothWithoutMicrophoneConsent() {
        val grants = setOf(Manifest.permission.BLUETOOTH_CONNECT, Manifest.permission.BLUETOOTH_SCAN)
        for (kind in listOf(OutputKind.BLUETOOTH, OutputKind.LE, OutputKind.HEARING_AID)) {
            assertTrue(OutputPermissions.missing(kind, grants::contains).isEmpty())
            assertNull(OutputPermissions.denial(kind, grants::contains))
            assertFalse(OutputPermissions.required(kind).contains(Manifest.permission.RECORD_AUDIO))
            assertFalse(OutputPermissions.required(kind).contains(Manifest.permission.ACCESS_FINE_LOCATION))
            assertEquals(listOf(Manifest.permission.BLUETOOTH_SCAN), OutputPermissions.missing(kind) {
                it == Manifest.permission.BLUETOOTH_CONNECT
            })
            // A later permission revocation is checked even after earlier consent.
            assertNotNull(OutputPermissions.denial(kind) { false })
        }
    }

    @Test fun defaultPhoneAndOtherNonBluetoothOutputsNeedNoNearbyPermission() {
        for (kind in listOf(OutputKind.DEFAULT, OutputKind.PHONE, OutputKind.WIRED, OutputKind.USB, OutputKind.OTHER)) {
            assertTrue(OutputPermissions.required(kind).isEmpty())
            assertNull(OutputPermissions.denial(kind) { false })
        }
    }

    @Test fun decliningNearbyInTheIdleOutputPickerKeepsTheUnresolvedStartStep() {
        val idle = OutputPermissionScope(null, null)
        val active = OutputPermissionScope(StreamMode.PLAYBACK, "playing")
        val denial = requireNotNull(OutputPermissions.denial(OutputKind.BLUETOOTH) { false })
        val mic = MicrophonePermissions.DENIED
        for (retry in MicrophoneRetry.entries) {
            val guidance = retry.guidance(AudioPreferences(microphoneEnabled = true)) { false }
            assertNull(idle.denialMessage(denial, true, guidance, retry))
            assertEquals(denial, idle.denialMessage(denial, true, guidance, null))
            assertEquals(denial, idle.denialMessage(denial, true, "Other problem. " + retry.instruction, retry))
        }
        for (step in listOf(mic, MicrophonePermissions.HEADSET_DENIED, MicrophonePermissions.LISTENING_STEP)) {
            assertNull(idle.denialMessage(denial, true, step, null))
            assertEquals(denial, idle.denialMessage(denial, false, step, null))
            assertEquals(denial, active.denialMessage(denial, true, step, null))
        }
        assertEquals(denial, idle.denialMessage(denial, true, null, null))
    }

    @Test fun returningFromSettingsOnlyClearsTheResolvedOutputDenial() {
        for (kind in listOf(OutputKind.BLUETOOTH, OutputKind.LE, OutputKind.HEARING_AID)) {
            val warning = requireNotNull(OutputPermissions.denial(kind) { false })
            assertFalse(OutputPermissions.denialResolved(warning) { false })
            assertFalse(OutputPermissions.denialResolved(warning) { it == Manifest.permission.BLUETOOTH_CONNECT })
            assertFalse(OutputPermissions.denialResolved(warning) { it == Manifest.permission.BLUETOOTH_SCAN })
            assertTrue(OutputPermissions.denialResolved(warning) { true })
        }
        assertFalse(OutputPermissions.denialResolved("Choose another output.") { true })
        assertFalse(OutputPermissions.denialResolved(null) { true })
    }

    @Test fun consentCannotAuthorizeAnotherSessionOrMicrophoneMode() {
        val listening = OutputPermissionScope(StreamMode.PLAYBACK, "original-generation")
        assertTrue(listening.matches(listening.copy()))
        assertFalse(listening.matches(OutputPermissionScope(StreamMode.PLAYBACK, "new-generation")))
        assertFalse(listening.matches(OutputPermissionScope(StreamMode.DUPLEX, "original-generation")))
        assertFalse(listening.matches(OutputPermissionScope(null, null)))
        val idle = OutputPermissionScope(null, null)
        assertTrue(idle.matches(OutputPermissionScope(null, null)))
        assertFalse(idle.matches(listening))
    }
}
