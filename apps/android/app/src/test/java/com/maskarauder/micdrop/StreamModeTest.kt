package com.maskarauder.micdrop

import org.junit.Assert.*
import org.junit.Test

class StreamModeTest {
    @Test fun independentMediaOutputDependsOnCaptureRoutingRatherThanTheOutputChoice() {
        for (kind in MicrophoneKind.entries) {
            assertTrue(StreamMode.PLAYBACK.usesMediaOutput(kind))
            assertFalse(StreamMode.MICROPHONE.usesMediaOutput(kind))
            assertEquals(!kind.bluetooth, StreamMode.DUPLEX.usesMediaOutput(kind))
        }
    }

    @Test fun missingHostMicrophoneHasBothRecoveryPathsOnlyOnAnOffer() {
        for (mode in listOf(StreamMode.MICROPHONE, StreamMode.DUPLEX)) {
            val failure = requireNotNull(mode.offerFailure(409))
            assertEquals(SessionFailure.HOST_MICROPHONE_GATE, failure.code)
            assertTrue(failure.message.contains("Play desktop audio"))
            assertTrue(failure.message.contains("turn off Send microphone"))
            assertTrue(failure.message.contains("Audio → Phone microphone destination"))
            assertFalse(failure.message.contains("--"))
            assertFalse(failure.message.contains('\n'))
        }
        assertNull(StreamMode.PLAYBACK.offerFailure(409))
        assertNull(StreamMode.microphoneControlFailure(409))
        assertFalse(StreamMode.MODE_NOT_CONFIRMED_MESSAGE.contains("cable"))
    }

    @Test fun offerFailuresLeaveBusyRetryAndOtherHttpHandlingAlone() {
        val duplex = requireNotNull(StreamMode.DUPLEX.offerFailure(400))
        assertEquals(SessionFailure.MODE_NOT_CONFIRMED, duplex.code)
        assertFalse(duplex.message.contains("Listen + send microphone"))
        assertNull(StreamMode.MICROPHONE.offerFailure(400))
        assertNull(StreamMode.PLAYBACK.offerFailure(400))
        for (mode in StreamMode.entries) {
            for (status in listOf(401, 403, 410, 423, 500)) assertNull(mode.offerFailure(status))
        }
        assertTrue(requireNotNull(StreamMode.microphoneControlFailure(410)).contains("host is running"))
        assertTrue(requireNotNull(StreamMode.microphoneControlFailure(500)).contains("Phone microphone destination"))
        assertNull(StreamMode.microphoneControlFailure(403))
    }

    @Test fun mediaPlaybackNeverRequestsMicrophoneOrDuplex() {
        for (version in 1..3) assertEquals(mapOf("version" to version), StreamMode.PLAYBACK.offerFields(version))
        assertFalse(StreamMode.PLAYBACK.microphone)
        assertTrue(StreamMode.PLAYBACK.playback)
        assertTrue(StreamMode.PLAYBACK.acceptsOffer(0, 0, "")) // legacy host
        assertFalse(StreamMode.PLAYBACK.acceptsOffer(1, 1, "duplex"))
    }

    @Test fun microphoneModesRequirePairedProtocolAndExactConfirmation() {
        assertEquals(mapOf("version" to 3, "microphone_return_version" to 1), StreamMode.MICROPHONE.offerFields(3))
        assertEquals(mapOf("version" to 3, "microphone_return_version" to 1, "duplex_version" to 1), StreamMode.DUPLEX.offerFields(3))
        for (mode in listOf(StreamMode.MICROPHONE, StreamMode.DUPLEX)) {
            for (version in 1..2) {
                try { mode.offerFields(version); fail("legacy microphone offer") } catch (_: IllegalArgumentException) { }
            }
        }
        assertTrue(StreamMode.DUPLEX.acceptsOffer(1, 1, "duplex"))
        for (wrong in listOf(Triple(1, 0, "phone_microphone"), Triple(0, 0, "desktop_playback"),
                Triple(0, 1, "duplex"), Triple(1, 2, "duplex"), Triple(1, 1, "phone_microphone")))
            assertFalse(StreamMode.DUPLEX.acceptsOffer(wrong.first, wrong.second, wrong.third))
        assertTrue(StreamMode.MICROPHONE.acceptsOffer(1, 0, "phone_microphone"))
        assertFalse(StreamMode.MICROPHONE.acceptsOffer(1, 1, "duplex"))
    }
}
