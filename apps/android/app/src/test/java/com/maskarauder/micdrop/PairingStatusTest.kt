// SPDX-License-Identifier: MPL-2.0
package com.maskarauder.micdrop

import org.junit.Assert.*
import org.junit.Test

class PairingStatusTest {
    private val empty = SavedConnectionView.unpaired()
    private val approval = empty.copy(message = PairingClient.pendingText("0123456789ab"), working = true, pairing = true)
    private val reason = "Pairing ended. Open Phones → Pair a phone."

    @Test fun enrollmentKeepsTheStageAndCodeButDoesNotRecommendAStreamReportOrReconnect() {
        val previous = empty.copy(available = true, present = true, paired = true)
        for ((error, label, detail) in listOf(
            Triple(HttpFailure(400), R.string.stage_pairing, R.string.pairing_request_rejected),
            Triple(javax.net.ssl.SSLException("private"), R.string.stage_secure_signaling, R.string.pairing_check_network),
            Triple(SignalingRoutesUnavailable(), R.string.stage_connection_control, R.string.pairing_check_network),
            Triple(SignalingStreamEnded(), R.string.stage_secure_signaling, R.string.pairing_check_network),
            Triple(HttpFailure(423), R.string.stage_pairing, R.string.failure_busy_session_no_action),
            Triple(HttpFailure(500), R.string.stage_pairing, R.string.failure_http_other_no_action),
            Triple(Exception(HttpFailure(410)), R.string.stage_pairing, R.string.failure_ended_link_no_action),
        )) {
            val info = ConnectionFailure.classify(ConnectionStage.PAIRING, error)
            val headline = UiText.Res(R.string.failure_headline, UiText.Res(label), info.code)
            val expected = UiText.Lines(UiText.Lines(headline, UiText.Res(detail)), UiText.Res(R.string.pairing_not_saved))
            val advice = enrollmentRecovery(error)
            assertEquals(expected, empty.failedPairing(7, info.code, advice).pairingFailure?.uiDetail)
            assertEquals(UiText.Res(R.string.saved_pair_failed_prev, expected),
                previous.failedPairing(7, info.code, advice).pairingFailure?.uiDetail)
        }
    }

    @Test fun closedPairingWindowAndIdentityUpgradeKeepTheirSpecificInstructions() {
        for (status in listOf(409, 410)) {
            assertEquals(UiText.Res(R.string.pairing_window_ended), enrollmentRecovery(HttpFailure(status)))
        }
        val upgrade = enrollmentRecovery(PairingKeyUpgradeRequired()) as UiText.Failure
        assertEquals(FailureReason.PAIRING_KEY_UPDATE, upgrade.info.reason)
    }

    @Test fun unpairedKeepsIdentityStateWithoutRepeatingTheScanPrompt() {
        for (present in listOf(false, true)) {
            val state = SavedConnectionView.unpaired(present)
            assertEquals(present, state.present)
            assertFalse(state.available || state.paired || state.working)
            assertTrue(state.message.isEmpty())
            assertEquals(reason, state.failedPairing(7, reason).pairingFailure?.detail)
        }
    }

    @Test fun failedFirstPairingShowsRecoveryEvenAfterRotationWithoutCopyingTheRequestId() {
        val failed = empty.failedPairing(7, reason)
        val detail = failed.idleMessageAfter(approval, "Earlier error")
        assertEquals(reason, detail)
        assertEquals(reason, failed.idleMessageAfter(SavedConnectionView(), null))
        assertEquals(StatusTone.ATTENTION, statusTone(false, false, false, false, false, SessionPhase.ENDED, detail))
        assertFalse(failed.available)
        assertFalse(canConnectFromIdle(true, "", failed.available, false, true))
        assertTrue(shouldEmphasizeScanAction(failed.available, ""))
    }

    @Test fun changedDestinationRetiresOnlyEndedFailuresFromBeforeTheSave() {
        val playback = SessionView(SessionPhase.ENDED, "A failed", diagnostics = "Report", failureId = "listen")
        val mic = playback.copy(failureId = "talk")
        val previous = SavedDestinationStatus(playback, mic)
        assertTrue(previous.retired(playback))
        assertTrue(previous.retired(mic.copy(diagnostics = "Later report")))
        assertFalse(previous.retired(playback.copy(failureId = "new")))
        assertFalse(previous.retired(playback.copy(failureId = null)))
        assertFalse(previous.retired(mic.copy(phase = SessionPhase.PAUSED)))
        assertFalse(SavedDestinationStatus(SessionView(), SessionView()).retired(playback))
    }

    @Test fun rotationKeepsOnlyTheDisplayedMicFailureUntilEitherSessionChanges() {
        val playback = SessionView(SessionPhase.ENDED, "A failed", failureId = "listen")
        val previous = SavedDestinationStatus(playback, SessionView())
        val mic = SessionView(SessionPhase.ENDED, "B failed", failureId = "talk")
        val shown = MicrophoneEndCard(mic, playback)
        assertTrue(previous.retired(playback))
        assertFalse(previous.retired(mic))
        assertTrue(shown.matches(mic.copy(diagnostics = "Later report"), playback.copy()))
        assertFalse(shown.matches(mic.copy(failureId = "other"), playback))
        assertFalse(shown.matches(mic.copy(failureId = null), playback))
        assertFalse(shown.matches(mic, playback.copy(failureId = "new")))
        assertFalse(shown.matches(mic, playback.copy(failureId = null)))
        for (phase in listOf(SessionPhase.CONNECTING, SessionPhase.PLAYING, SessionPhase.PAUSED)) {
            assertFalse(shown.matches(mic, playback.copy(phase = phase)))
            assertFalse(shown.matches(mic.copy(phase = phase), playback))
        }
        val idle = SessionView()
        val stopped = SessionView(SessionPhase.ENDED, "Stopped.")
        assertTrue(MicrophoneEndCard(mic, idle).matches(mic, idle))
        assertFalse(MicrophoneEndCard(mic, idle).matches(mic, stopped))
        assertTrue(MicrophoneEndCard(stopped, playback).matches(stopped, playback))
        assertFalse(MicrophoneEndCard(stopped, playback).matches(mic, playback))
        assertFalse(MicrophoneEndCard(stopped, playback).matches(stopped, stopped))
    }

    @Test fun detachedMicEndSurvivesEitherServiceBindingFirst() {
        val playback = SessionView(SessionPhase.ENDED, "Older playback", failureId = "old")
        for (failed in listOf(false, true)) {
            val state = SessionLifecycle()
            assertTrue(state.begin("mic", ""))
            val message = if (failed) "Microphone disconnected." else "Stopped.\nReceipt"
            assertTrue(state.finish("mic", message, failed))
            val mic = state.view
            val cards = MicrophoneEndCard.Handoff()
            assertFalse(cards.matches(mic, playback))
            cards.micEnded(mic, playback) // No screen was observing when the service stopped.
            assertTrue(cards.matches(mic, playback))
            cards.playbackPublished(playback.copy(diagnostics = "Updated report"))
            assertTrue(cards.matches(mic.copy(), playback))
            assertFalse(cards.matches(mic, playback.copy(failureId = "new")))
            cards.clear() // Explicit playback Connect before the first service update.
            assertFalse(cards.matches(mic, playback))
        }
    }

    @Test fun newerPlaybackWinsEvenWhenBothPlaybackStopsLookIdentical() {
        val stopped = SessionView(SessionPhase.ENDED, "Stopped.")
        val mic = stopped.copy(message = "Lost microphone.", failureId = "mic")
        val cards = MicrophoneEndCard.Handoff()
        cards.micEnded(mic, stopped)
        assertTrue(cards.matches(mic, stopped))
        cards.playbackPublished(SessionView(SessionPhase.CONNECTING))
        cards.playbackPublished(stopped.copy())
        assertFalse(cards.matches(mic, stopped))
        cards.micEnded(mic, stopped)
        cards.playbackPublished(stopped.copy(failureId = "later"))
        assertFalse(cards.matches(mic, stopped))
    }

    @Test fun failedReplacementIdentifiesWhatReconnectWillUseWithoutStartingIt() {
        val saved = SavedConnectionView("Paired computer: 192.0.2.10:8443", true, true, false, paired = true,
            pairingSuccessId = 3)
        val failed = saved.failedPairing(7, reason)
        assertEquals("$reason\nReconnect still uses the previously saved computer.",
            failed.idleMessageAfter(approval, null))
        assertEquals(saved.message, failed.message)
        assertTrue(failed.available && failed.paired)
        assertEquals(0L, failed.pairingSuccessId)
        val intent = PairingConnectIntent().apply { begin(7) }
        assertFalse(intent.take(failed.pairingSuccessId, failed.working, failed.available, true))
        assertFalse(intent.pending)
    }

    @Test fun retryCancellationForgetAndLaterErrorsDoNotReplayTheFailure() {
        val failed = empty.failedPairing(7, reason)
        assertNull(approval.idleMessageAfter(failed, reason))
        assertNull(empty.copy(message = "Cancelled").idleMessageAfter(approval, null))
        assertNull(empty.idleMessageAfter(failed, reason))
        assertNull(SavedConnectionView().idleMessageAfter(failed, reason))
        assertEquals("Newer", failed.idleMessageAfter(failed, "Newer"))
        assertEquals("Newer", empty.idleMessageAfter(failed, "Newer"))
        assertEquals(reason, empty.failedPairing(8, reason).idleMessageAfter(failed, "Newer"))
    }

    @Test fun cancellingReplacementKeepsReconnectTargetWithoutStartingAudio() {
        val target = "Paired computer: 192.0.2.10:8443"
        val notice = "Pairing cancelled."
        val saved = SavedConnectionView("$target\nSaved for this phone.", available = true, present = true,
            working = false, paired = true, pairingSuccessId = 3)
        val restored = saved.cancelledPairing(notice)
        assertEquals(target, restored.message.lineSequence().first())
        assertTrue(restored.message.endsWith(notice))
        assertTrue(restored.available && restored.paired && !restored.working)
        assertEquals(0L, restored.pairingSuccessId)
        assertNull(restored.pairingFailure)
        val intent = PairingConnectIntent().apply { begin(7) }
        assertFalse(intent.take(restored.pairingSuccessId, restored.working, restored.available, true))
        assertFalse(intent.pending)
        val first = empty.cancelledPairing(notice)
        assertEquals(notice, first.message)
        assertFalse(first.available)

        val legacy = saved.copy(message = "Saved computer: 192.0.2.10:8443\nLink expires later.", paired = false)
        assertEquals(legacy.message + "\n" + notice, legacy.cancelledPairing(notice).message)
    }
}
