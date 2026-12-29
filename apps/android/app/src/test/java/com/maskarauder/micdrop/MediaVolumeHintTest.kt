// SPDX-License-Identifier: MPL-2.0
package com.maskarauder.micdrop

import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class MediaVolumeHintTest {
    private val playing = SessionView(phase = SessionPhase.PLAYING)
    private val hint = "Media volume is at zero. Press Volume Up on your phone."

    @Test fun onlyAnAdjustableMediaStreamAtZeroGetsAnAction() {
        var checks = 0
        for (level in listOf(null, 0, 1, 8, 0, -1, null)) {
            assertEquals(if (level == 0) hint else null,
                mediaVolumeHint(playing, StreamMode.PLAYBACK, ready = true, mediaStream = true, volume = level) {
                    checks++
                    true
                })
        }
        assertEquals(2, checks)
        assertNull(mediaVolumeHint(playing, StreamMode.PLAYBACK, true, true, 0) { false })
        assertNull(mediaVolumeHint(playing, StreamMode.PLAYBACK, true, true, 0) { error("unavailable") })
    }

    @Test fun duplexCanPlayIndependentlyOfTheMicButNeverSuggestRaisingCallVolume() {
        assertEquals(hint, mediaVolumeHint(playing.copy(hostMuted = true), StreamMode.DUPLEX, true, true, 0) { true })
        assertNull(mediaVolumeHint(playing, StreamMode.DUPLEX, true, false, 0) { true })
        assertNull(mediaVolumeHint(playing, StreamMode.MICROPHONE, true, true, 0) { true })
    }

    @Test fun onlyOfferUndeafenForLiveDesktopAudioHeldByTheComputer() {
        val desktop = playing.copy(hostDeafened = true)
        val action = "To hear the computer, select this phone in the desktop app and click Undeafen."
        assertEquals("Deafened by computer\n$action", hostStatusLine(desktop, StreamMode.PLAYBACK, true))
        assertEquals("Muted and deafened by computer\n$action",
            hostStatusLine(desktop.copy(hostMuted = true), StreamMode.DUPLEX, true))
        assertEquals("Muted by computer", hostStatusLine(playing.copy(hostMuted = true), StreamMode.DUPLEX, true))
        assertNull(hostStatusLine(playing, StreamMode.PLAYBACK, true))
        assertNull(hostStatusLine(desktop, StreamMode.MICROPHONE, true))
        assertNull(hostStatusLine(desktop.copy(outputEnabled = false), StreamMode.PLAYBACK, true))
        assertEquals("Deafened by computer", hostStatusLine(desktop, StreamMode.PLAYBACK, false))
        for (held in listOf(desktop.copy(outputPause = OutputPause.BLUETOOTH),
            desktop.copy(audioHolds = AudioHolds(microphone = false, output = true))) +
            SessionPhase.entries.filterNot { it == SessionPhase.PLAYING }.map { desktop.copy(phase = it) }) {
            assertEquals(if (held.active) "Deafened by computer" else null,
                hostStatusLine(held, StreamMode.PLAYBACK, true))
        }
        // Shared report and media metadata remain compact.
        assertEquals("Deafened by computer", playbackArtist(desktop))
        assertEquals("Deafened by computer", hostAudioNotice(false, true, true, false))
    }

    @Test fun noVolumePromptDuringPausesRecoveryOrSetupProblems() {
        fun check(view: SessionView = playing, ready: Boolean = true) {
            assertNull(mediaVolumeHint(view, StreamMode.PLAYBACK, ready, true, 0) { true })
        }
        SessionPhase.entries.filterNot { it == SessionPhase.PLAYING }.forEach { check(playing.copy(phase = it)) }
        check(playing.copy(hostDeafened = true))
        check(playing.copy(outputEnabled = false))
        check(playing.copy(outputPause = OutputPause.BLUETOOTH))
        check(playing.copy(audioHolds = AudioHolds(microphone = false, output = true)))
        check(ready = false)
    }
}
