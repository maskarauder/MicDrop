package com.maskarauder.micdrop

import android.Manifest
import org.junit.Assert.*
import org.junit.Test

class MicrophonePermissionsTest {
    private val microphone = Manifest.permission.RECORD_AUDIO
    private val nearby = Manifest.permission.BLUETOOTH_CONNECT

    @Test fun microphoneRetryFollowsTheAttemptInsteadOfAnUnrelatedOrExpiredPaste() {
        for (draft in listOf("", "other", "expired", "saved")) {
            assertEquals(MicrophoneRetry.REDISCOVER, MicrophoneRetry.forTarget("found", draft, "saved"))
        }
        assertEquals(MicrophoneRetry.CLEAR_PASTE, MicrophoneRetry.forTarget("saved", "expired", "saved"))
        assertNull(MicrophoneRetry.forTarget("saved", "  ", "saved"))
        assertNull(MicrophoneRetry.forTarget("saved", " saved ", "saved"))
        assertNull(MicrophoneRetry.forTarget("manual", " manual ", "saved"))
        assertNull(MicrophoneRetry.forTarget("manual", "manual", null))
    }

    @Test fun retryStepsSurviveSettingsAndListenOnlyWithoutStartingOrNamingAnotherTarget() {
        val talk = AudioPreferences(microphoneEnabled = true, preferredInputKind = MicrophoneKind.LE)
        for (retry in MicrophoneRetry.entries) {
            val denied = retry.guidance(talk) { false }
            val nearbyNeeded = retry.guidance(talk) { it == microphone }
            val silent = retry.guidance(AudioPreferences(outputEnabled = false)) { false }
            assertTrue(denied.contains("Settings"))
            assertTrue(nearbyNeeded.contains("Nearby devices"))
            assertTrue(silent.contains("turn on Play desktop audio"))
            assertEquals(retry.instruction, retry.guidance(talk) { true })
            assertEquals(retry.instruction, retry.guidance(AudioPreferences()) { false })
            for (message in listOf(denied, nearbyNeeded, silent, retry.instruction)) {
                assertTrue(retry.owns(message))
                assertFalse(message.contains("tap Connect"))
                assertEquals(retry == MicrophoneRetry.REDISCOVER, message.contains("Find computer on Wi-Fi"))
                assertEquals(retry == MicrophoneRetry.CLEAR_PASTE, message.contains("clear the pasted link, then tap Reconnect"))
            }
            assertFalse(retry.owns(PLAYBACK_START_FAILED))
            assertFalse(retry.owns("New failure. ${retry.instruction}"))
        }
    }

    @Test fun pickingADeviceKeepsTheRemainingMicrophoneStepsForTheSameComputer() {
        val talk = AudioPreferences(microphoneEnabled = true)
        fun after(message: String?, options: AudioPreferences, granted: (String) -> Boolean) =
            MicrophonePermissions.idleMessage(MicrophonePermissions.afterDeviceChoice(message, null), options, granted = granted)
        val denied = MicrophonePermissions.DENIED
        val headset = talk.copy(preferredInputKind = MicrophoneKind.SCO)
        assertEquals(denied, after(denied, talk) { false })
        val nearbyStep = after(denied, headset) { it == microphone }
        assertEquals(MicrophonePermissions.HEADSET_DENIED, nearbyStep)
        assertNull(after(nearbyStep, talk) { it == microphone })
        assertNull(after(denied, AudioPreferences()) { false })
        val silent = AudioPreferences(outputEnabled = false)
        assertEquals(MicrophonePermissions.LISTENING_STEP, after(MicrophonePermissions.LISTENING_STEP, silent) { false })
        for (retry in MicrophoneRetry.entries) {
            val reminder = retry.guidance(talk) { false }
            assertEquals(reminder, MicrophonePermissions.afterDeviceChoice(reminder, retry))
            assertNull(MicrophonePermissions.afterDeviceChoice("Other problem. " + retry.instruction, retry))
            assertNull(MicrophonePermissions.afterDeviceChoice(reminder, null))
        }
        val switchFailure = MicrophonePermissions.inputDenial(MicrophoneKind.BUILT_IN) { false }
        assertNull(MicrophonePermissions.afterDeviceChoice(switchFailure, null))
        assertNull(MicrophonePermissions.afterDeviceChoice(MicrophoneRouteProblem.UNAVAILABLE.detail, null))
    }

    @Test fun declinedMicrophoneShowsHowToListenOrAllowAccessAndNamesTheAvailableAction() {
        val denied = checkNotNull(MicrophonePermissions.denial(MicrophoneKind.BUILT_IN) { false })
        val fresh = idleStatus(denied, reconnectOffered = false)
        assertTrue(fresh, fresh.contains("turn on Play desktop audio, then turn off Send microphone"))
        assertTrue(fresh, fresh.contains("Settings"))
        assertTrue(fresh, fresh.contains("tap Connect"))
        assertEquals(fresh.replace("tap Connect", "tap Reconnect"), idleStatus(denied, reconnectOffered = true))
    }

    @Test fun denialStaysThroughTheFirstStepAndClearsOnListenOnlyOrSettingsGrant() {
        val denied = checkNotNull(MicrophonePermissions.denial(MicrophoneKind.BUILT_IN) { false })
        val micOnly = AudioPreferences(microphoneEnabled = true, outputEnabled = false)
        val both = micOnly.copy(outputEnabled = true)
        val listen = both.copy(microphoneEnabled = false)
        for (options in listOf(micOnly, both)) {
            assertEquals(denied, MicrophonePermissions.idleMessage(denied, options) { it == nearby })
            assertNull(MicrophonePermissions.idleMessage(denied, options) { it == microphone })
        }
        assertNull(MicrophonePermissions.idleMessage(denied, listen) { error("Playback needs no microphone") })
        assertNull(MicrophonePermissions.idleMessage(null, both) { error("Do not revive a cleared warning") })
    }

    @Test fun turningTheMicrophoneOffFirstKeepsTheRemainingListeningStep() {
        val denied = checkNotNull(MicrophonePermissions.denial(MicrophoneKind.BUILT_IN) { false })
        val silent = AudioPreferences(outputEnabled = false, microphoneEnabled = false)
        val hint = checkNotNull(MicrophonePermissions.idleMessage(denied, silent) { error("Mic is off") })
        for (reconnect in listOf(true, false)) {
            val text = idleStatus(hint, reconnect)
            assertTrue(text, text.contains("turn on Play desktop audio"))
            assertTrue(text, text.endsWith(if (reconnect) "tap Reconnect." else "tap Connect."))
            assertFalse(text, text.contains("denied"))
        }
        assertEquals(hint, MicrophonePermissions.idleMessage(hint, silent) { error("Mic is off") })
        assertNull(MicrophonePermissions.idleMessage(hint, silent.copy(outputEnabled = true)) { false })
        val micOnly = silent.copy(microphoneEnabled = true)
        assertEquals(denied, MicrophonePermissions.idleMessage(hint, micOnly) { false })
        assertNull(MicrophonePermissions.idleMessage(hint, micOnly) { true })
        assertNull(MicrophonePermissions.idleMessage(null, silent) { false })
    }

    @Test fun grantingOnlyMicrophoneInSettingsLeavesTheHeadsetStepUntilNearbyAccessOrListenOnly() {
        for (kind in listOf(MicrophoneKind.SCO, MicrophoneKind.LE)) {
            val options = AudioPreferences(microphoneEnabled = true, preferredInputKind = kind)
            val denied = checkNotNull(MicrophonePermissions.denial(kind) { false })
            val headset = checkNotNull(MicrophonePermissions.idleMessage(denied, options) { it == microphone })
            assertEquals(headset, MicrophonePermissions.startDenial(kind) { it == microphone })
            assertEquals(headset, MicrophonePermissions.idleMessage(headset, options) { it == microphone })
            for (reconnect in listOf(false, true)) {
                val message = idleStatus(headset, reconnect)
                assertTrue(message, message.contains("Nearby devices"))
                assertTrue(message, message.contains("Settings"))
                assertFalse(message, message.contains("Microphone permission was denied"))
                assertTrue(message, message.endsWith(if (reconnect) "tap Reconnect." else "tap Connect."))
            }
            assertNull(MicrophonePermissions.idleMessage(headset, options) { true })
            assertNull(MicrophonePermissions.idleMessage(headset,
                options.copy(preferredInputKind = MicrophoneKind.BUILT_IN)) { it == microphone })
            assertEquals(denied, MicrophonePermissions.idleMessage(headset, options) { it == nearby })
            val listen = options.copy(microphoneEnabled = false)
            assertNull(MicrophonePermissions.idleMessage(headset, listen) { error("Mic is off") })
            assertEquals(MicrophonePermissions.LISTENING_STEP,
                MicrophonePermissions.idleMessage(headset, listen.copy(outputEnabled = false)) { false })
            assertNull(MicrophonePermissions.idleMessage(headset, options, hasTarget = false) { false })
        }
    }

    @Test fun headsetPromptOnlyNamesOutstandingCapturePermissions() {
        for (kind in listOf(MicrophoneKind.SCO, MicrophoneKind.LE)) {
            val headset = MicrophonePermissions.prompt(kind) { it == microphone }
            assertTrue(headset.title.contains("Nearby devices"))
            assertTrue(headset.body.contains("Nearby devices"))
            assertFalse(headset.body.contains("Allow microphone"))
            val mic = MicrophonePermissions.prompt(kind) { it == nearby }
            assertTrue(mic.body.contains("Allow microphone"))
            assertFalse(mic.body.contains("Nearby devices"))
            val both = MicrophonePermissions.prompt(kind) { false }
            assertTrue(both.body.contains("microphone") && both.body.contains("Nearby devices"))
            val ready = MicrophonePermissions.prompt(kind) { it == microphone || it == nearby }
            assertFalse(ready.body.contains("Allow"))
        }
    }

    @Test fun clearingTheOnlyInvitationRemovesBothRetryInstructions() {
        val scan = ScannedInvitation("placeholder", "host", 8443, 5)
        assertTrue(hasConnectionTarget("", false, scan))
        scan.refresh(5_000)
        assertFalse(hasConnectionTarget("", true, scan))
        assertTrue(hasConnectionTarget("", true, null))
        assertTrue(hasConnectionTarget("pasted", false, null))
        val cleared = hasConnectionTarget(" ", false, null)
        assertFalse(cleared)
        for (message in listOf(MicrophonePermissions.DENIED, MicrophonePermissions.LISTENING_STEP)) {
            assertNull(MicrophonePermissions.idleMessage(message, AudioPreferences(microphoneEnabled = true),
                hasTarget = cleared) { error("No connection to retry") })
        }
        assertEquals(PLAYBACK_START_FAILED, MicrophonePermissions.idleMessage(
            PLAYBACK_START_FAILED, AudioPreferences(), hasTarget = false) { false })
    }

    @Test fun permissionRefreshLeavesUnrelatedFailuresAndInputSwitchInstructionsAlone() {
        for (message in listOf(PLAYBACK_START_FAILED, MicrophoneRouteProblem.BLUETOOTH_PERMISSION.detail,
            "Microphone permission was denied. Try another input.")) {
            assertEquals(message, MicrophonePermissions.idleMessage(message, AudioPreferences()) { true })
        }
        val input = checkNotNull(MicrophonePermissions.inputDenial(MicrophoneKind.LE) { false })
        assertFalse(idleStatus(input, reconnectOffered = true).contains("connect", ignoreCase = true))
        assertFalse(input.contains("Send microphone"))
        assertEquals(input, MicrophonePermissions.idleMessage(input, AudioPreferences()) { false })
        assertNull(MicrophonePermissions.idleMessage(input, AudioPreferences()) { it == microphone })
        assertEquals(MicrophoneRouteProblem.BLUETOOTH_PERMISSION.detail,
            MicrophonePermissions.inputDenial(MicrophoneKind.LE) { it == microphone })
        assertNull(MicrophonePermissions.inputDenial(MicrophoneKind.LE) { true })
    }

    @Test fun anInputPermissionResultBelongsOnlyToTheSessionThatOpenedThePrompt() {
        val session = SessionLifecycle()
        assertTrue(session.begin("first", ""))
        assertTrue(session.update("first", phase = SessionPhase.PLAYING))
        val pending = PendingInputChoice(checkNotNull(session.token), MicrophoneSelection(MicrophoneKind.SCO), OutputSelection())
        assertTrue(pending.matches(session.token))
        assertEquals(MicrophoneRouteProblem.BLUETOOTH_PERMISSION.detail,
            pending.denial(StreamMode.MICROPHONE, OutputKind.DEFAULT) { it == microphone })
        assertTrue(session.finish("first", "The selected microphone was disconnected.", failed = true))
        assertFalse(pending.matches(session.token))
        assertTrue(session.begin("second", ""))
        assertTrue(session.update("second", phase = SessionPhase.PLAYING))
        assertFalse(pending.matches(session.token))
    }

    @Test fun inputSwitchReportsMissingMicrophoneBeforeIndependentDuplexOutputPermission() {
        val pending = PendingInputChoice("first", MicrophoneSelection(), OutputSelection(OutputKind.BLUETOOTH))
        val output = pending.originalOutput.kind
        assertEquals(MicrophonePermissions.inputDenial(MicrophoneKind.BUILT_IN) { false },
            pending.denial(StreamMode.DUPLEX, output) { false })
        assertEquals(OutputPermissions.denial(output) { false },
            pending.denial(StreamMode.DUPLEX, output) { it == microphone })
        assertNull(pending.denial(StreamMode.MICROPHONE, output) { it == microphone })
        assertNull(pending.denial(StreamMode.DUPLEX, output) { true })
        val headset = pending.copy(selection = MicrophoneSelection(MicrophoneKind.SCO))
        assertNull(headset.denial(StreamMode.DUPLEX, output) { it == microphone || it == nearby })
    }

    @Test fun phoneAndDirectInputsNeverRequestNearbyDevices() {
        for (kind in listOf(MicrophoneKind.BUILT_IN, MicrophoneKind.WIRED, MicrophoneKind.USB)) {
            assertEquals(listOf(microphone), MicrophonePermissions.missing(kind) { false })
            assertTrue(MicrophonePermissions.missing(kind) { it == microphone }.isEmpty())
            assertNull(MicrophonePermissions.denial(kind) { it == microphone })
        }
    }

    @Test fun priorMicrophoneConsentStillRequiresTheHeadsetIdentityPermission() {
        for (kind in listOf(MicrophoneKind.SCO, MicrophoneKind.LE)) {
            assertEquals(listOf(nearby), MicrophonePermissions.missing(kind) { it == microphone })
            assertEquals(MicrophoneRouteProblem.BLUETOOTH_PERMISSION.detail,
                MicrophonePermissions.denial(kind) { it == microphone })
            assertEquals(listOf(microphone), MicrophonePermissions.missing(kind) { it == nearby })
        }
    }

    @Test fun bothCaptureRequirementsMustBeGrantedAndNotificationsAreOptional() {
        for (kind in listOf(MicrophoneKind.SCO, MicrophoneKind.LE)) {
            val required = setOf(microphone, nearby)
            assertEquals(required, MicrophonePermissions.missing(kind) { false }.toSet())
            assertTrue(MicrophonePermissions.missing(kind) { it in required }.isEmpty())
            assertNull(MicrophonePermissions.denial(kind) { it in required })
            assertNotNull(MicrophonePermissions.denial(kind) { it == Manifest.permission.POST_NOTIFICATIONS })
        }
    }
}
