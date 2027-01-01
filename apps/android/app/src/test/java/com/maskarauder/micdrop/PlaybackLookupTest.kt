// SPDX-License-Identifier: MPL-2.0
package com.maskarauder.micdrop

import android.media.AudioDeviceInfo
import com.google.common.util.concurrent.SettableFuture
import org.junit.Assert.*
import org.junit.Test
import java.util.concurrent.Executor

class PlaybackLookupTest {
    private val lookup = PlaybackLookup()
    private val queue = ArrayDeque<Runnable>()
    private val executor = Executor { queue.addLast(it) }
    private val results = mutableListOf<String?>()

    private fun play() = SettableFuture.create<String>().also { future ->
        lookup.start(executor, { future }) { results.add(it) }
    }

    private val usb = OutputSelection(OutputKind.USB, 7, AudioDeviceInfo.TYPE_USB_HEADSET)
    private val unplugged = usb.afterRemoval(listOf(RemovedAudioPort(7, usb.deviceType, source = false, sink = true)))

    @Test fun noisyEventDuringDirectOutputTeardownKeepsTheTicketButRequiresManualPlay() {
        val wire = OutputSelection(OutputKind.WIRED, 5, AudioDeviceInfo.TYPE_WIRED_HEADPHONES)
        for (choice in listOf(usb, wire)) for (order in listOf("queued", "removal first", "interrupted")) {
            val session = SessionLifecycle()
            val handoff = VoiceCommandHandoff { 0L }
            val receipt = "\nYour computer confirmed the stream ended."
            assertTrue(session.begin("saved", "host"))
            assertTrue(session.update("saved", SessionPhase.PLAYING))
            assertTrue(session.pause("saved", automatic = order != "queued"))
            if (order == "queued") assertTrue(session.queuePlay("saved"))
            if (order == "interrupted") assertTrue(session.finish("saved", "Stopped." + receipt))
            val lost = choice.afterRemoval(listOf(RemovedAudioPort(choice.deviceId, choice.deviceType, false, true)))
            val removalFirst = order == "removal first"
            if (removalFirst) assertTrue(session.cancelInvalidPlaybackResume(lost, lookup, handoff))

            val action = session.view.noisyPlaybackAction(if (removalFirst) lost else choice, switching = false)
            assertEquals("${choice.kind}/$order", NoisyPlaybackAction.PAUSE, action)
            assertTrue(session.pause("saved", automatic = false))
            assertFalse(lookup.playQueued(session) || session.focusGained())
            if (!removalFirst) assertTrue(session.cancelInvalidPlaybackResume(lost, lookup, handoff))
            if (order != "interrupted") assertTrue(session.finish("saved", "Stopped." + receipt))
            assertEquals(SessionPhase.PAUSED, session.view.phase)
            assertEquals("saved", session.token)
            val shown = session.view.copy(outputSelection = lost).withPlaybackResumeNotice()
            assertEquals(playbackArtist(shown) + receipt, shown.message)
            assertTrue(session.stopping("saved", StopReason.USER))
        }
    }

    @Test fun noisyFallbackPreservesLiveStopSpeakerProtectionAndBluetoothPolicy() {
        for (phase in listOf(SessionPhase.CONNECTING, SessionPhase.PLAYING, SessionPhase.RECOVERING)) {
            val live = SessionView(phase)
            assertEquals(NoisyPlaybackAction.STOP, live.noisyPlaybackAction(usb, switching = false))
            assertEquals(NoisyPlaybackAction.IGNORE, live.noisyPlaybackAction(usb, switching = true))
        }
        for (phase in listOf(SessionPhase.PAUSING, SessionPhase.INTERRUPTED)) {
            val paused = SessionView(phase)
            assertEquals(NoisyPlaybackAction.PROTECT_DEFAULT, paused.noisyPlaybackAction(OutputSelection(), false))
            assertEquals(NoisyPlaybackAction.IGNORE, paused.noisyPlaybackAction(OutputSelection.restored(OutputKind.PHONE), false))
            for (kind in OutputKind.entries.filter { it.bluetooth })
                assertEquals(NoisyPlaybackAction.STOP, paused.noisyPlaybackAction(OutputSelection(kind), false))
        }
    }

    @Test fun unplugCancelsPlayOrFocusReturnWithoutLosingThePauseOrWindowsReceipt() {
        for (event in listOf("queued", "focus", "interrupted", "lookup")) {
            val session = SessionLifecycle()
            val handoff = VoiceCommandHandoff { 0L }
            val receipt = "\nWindows acknowledged Stop."
            assertTrue(session.begin("saved", "host"))
            assertTrue(session.pause("saved", automatic = event != "lookup"))
            if (event == "queued") assertTrue(session.queuePlay("saved"))
            if (event == "focus") assertFalse(session.focusGained())
            if (event == "interrupted" || event == "lookup") assertTrue(session.finish("saved", "Stopped." + receipt))
            if (event == "lookup") assertTrue(play().set("stale"))
            val id = handoff.begin(VoiceCommandHandoff.Target.Paused(StreamMode.PLAYBACK, "saved"))
            val voice = requireNotNull(handoff.take(id, VoiceCommandAction.RESUME))
            assertFalse(session.cancelInvalidPlaybackResume(usb, lookup, handoff))
            assertFalse(voice.expired())
            assertTrue(session.cancelInvalidPlaybackResume(unplugged, lookup, handoff))
            if (event == "lookup") queue.removeFirst().run()
            assertTrue(results.isEmpty())
            assertTrue(voice.expired())
            if (session.view.phase == SessionPhase.PAUSING) assertTrue(session.finish("saved", "Stopped." + receipt))
            assertFalse(lookup.playQueued(session) || session.resumeOnFocus || session.focusReturned || session.focusGained())
            assertEquals(SessionPhase.PAUSED, session.view.phase)
            assertEquals("saved", session.token)
            val shown = session.view.copy(outputSelection = unplugged).withPlaybackResumeNotice()
            assertEquals(playbackArtist(shown) + receipt, shown.message)
            assertEquals(PAUSED_MESSAGE + receipt, session.view.copy(outputSelection = usb).withPlaybackResumeNotice().message)
        }
    }

    @Test fun voiceAndMediaWaitForAChoiceAfterTheSelectedOutputIsUnplugged() {
        for (phase in listOf(SessionPhase.PAUSING, SessionPhase.INTERRUPTED, SessionPhase.PAUSED)) {
            val paused = SessionView(phase, outputSelection = unplugged)
            for (action in listOf(VoiceCommandAction.CONNECT, VoiceCommandAction.RESUME)) {
                val voice = VoiceCommandPlanner.plan(action, VoiceCommandState(session = paused, hasSavedConnection = true))
                assertNull(voice.effect)
                assertFalse(voice.outcome.performed)
                assertTrue(voice.outcome.message.contains("output"))
                assertEquals(voice.outcome.message, playbackArtist(paused))
                val ready = paused.copy(outputSelection = usb)
                assertEquals(VoiceCommandEffect.ResumePlayback,
                    VoiceCommandPlanner.plan(action, VoiceCommandState(session = ready)).effect)
            }
        }
    }

    @Test fun shortcutConfirmationRechecksTheOutputEvenIfThePauseTicketHasNotChanged() {
        val paused = SessionView(SessionPhase.PAUSED, outputSelection = usb)
        val plan = VoiceCommandPlanner.plan(VoiceCommandAction.CONNECT, VoiceCommandState(session = paused))
        assertEquals(VoiceCommandEffect.ResumePlayback, plan.effect)
        val expected = OutputPermissionScope(StreamMode.PLAYBACK, "paused")
        val lost = paused.copy(outputSelection = unplugged)
        assertEquals(playbackArtist(lost), lost.playbackConfirmationIssue(expected, expected))
        assertTrue(lost.playbackConfirmationIssue(expected, expected.copy(generation = "new"))!!.contains("changed"))
        assertNull(paused.playbackConfirmationIssue(expected, expected))
    }

    @Test fun secondMediaToggleCancelsPlayBeforeOrAfterTheLinkLoads() {
        for (alreadyLoaded in listOf(false, true)) {
            val session = SessionLifecycle().apply { restorePause("saved") }
            val paused = MediaPresentation(true, false, false, false)
            var card = paused
            lateinit var control: PlaybackLookup
            control = PlaybackLookup {
                card = MediaPresentation.of(session.view.phase, session.resumeOnFocus, control.playQueued(session))
            }
            val attempts = mutableListOf<String?>()
            val first = SettableFuture.create<String>()
            fun toggle(link: SettableFuture<String>) {
                // Two separate media button presses. Media3 dispatches from playWhenReady.
                if (card.playWhenReady) control.clear()
                else control.start(executor, { link }) { text ->
                    attempts.add(text)
                    if (text != null) session.begin("next", "host")
                }
            }
            toggle(first)
            if (alreadyLoaded) first.set("stale")
            assertEquals(MediaPresentation(true, true, true, false), card)
            toggle(first)
            assertEquals(paused, card)
            assertEquals("saved", session.token)
            assertEquals(SessionPhase.PAUSED, session.view.phase)
            if (!alreadyLoaded) first.set("stale")
            queue.removeFirst().run()
            assertTrue(attempts.isEmpty())

            val retry = SettableFuture.create<String>()
            toggle(retry)
            retry.set("retry")
            queue.removeFirst().run()
            assertEquals(listOf("retry"), attempts)
            assertEquals(SessionPhase.CONNECTING, session.view.phase)
            assertFalse(control.playQueued(session))
        }
    }

    @Test fun voicePauseCancelsMediaPlayBeforeOrAfterTheLinkLoads() {
        for (alreadyLoaded in listOf(false, true)) {
            val session = SessionLifecycle().apply { restorePause("saved") }
            fun plan(action: VoiceCommandAction) =
                VoiceCommandPlanner.plan(action, VoiceCommandState(session = lookup.viewForVoice(session.view)))

            val first = play()
            if (alreadyLoaded) first.set("stale")
            val resume = plan(VoiceCommandAction.RESUME)
            val pause = plan(VoiceCommandAction.PAUSE)
            if (pause.effect == VoiceCommandEffect.PausePlayback) lookup.clear()
            if (!alreadyLoaded) first.set("stale")
            queue.removeFirst().run()
            assertTrue("Voice Pause must prevent a late reconnect", results.isEmpty())
            assertNull(resume.effect)
            assertEquals("MicDrop is already connecting.", resume.outcome.message)
            assertEquals(VoiceCommandEffect.PausePlayback, pause.effect)
            assertEquals("saved", session.token)
            assertEquals(SessionPhase.PAUSED, session.view.phase)
            assertEquals(pause.outcome, pause.afterPause(lookup.viewForVoice(session.view).phase))
            assertNull(plan(VoiceCommandAction.PAUSE).effect)
            assertEquals(VoiceCommandEffect.ResumePlayback, plan(VoiceCommandAction.RESUME).effect)
        }
    }

    @Test fun voicePauseConfirmsOnlyAnActualPauseWhenBothAttemptsLookLikeConnecting() {
        val connecting = SessionLifecycle().apply { begin("new", "host") }
        val command = VoiceCommandPlanner.plan(VoiceCommandAction.PAUSE, VoiceCommandState(session = connecting.view))
        assertEquals(VoiceCommandEffect.PausePlayback, command.effect)
        assertTrue(connecting.stopping("new", StopReason.PAUSE))
        assertFalse(command.afterPause(connecting.view.phase).performed)
        assertTrue(connecting.finish("new", StopReason.PAUSE.message))
        val stopped = command.afterPause(connecting.view.phase)
        assertFalse(stopped.performed)
        assertTrue(stopped.message.contains("stop playback"))
        assertEquals(command.outcome, command.afterPause(SessionPhase.PAUSING))
        assertEquals(command.outcome, command.afterPause(SessionPhase.PAUSED))
    }

    @Test fun pauseWinsEvenWhenTheSavedConnectionAlreadyLoaded() {
        val first = play()
        first.set("old")
        lookup.clear()
        assertFalse(first.cancel(false))
        queue.removeFirst().run()
        assertTrue(results.isEmpty())
    }

    @Test fun neitherResultFromAnEarlierPlayCanConsumeALaterPlay() {
        for (failed in listOf(false, true)) {
            results.clear()
            val first = play()
            if (failed) first.setException(IllegalStateException()) else first.set("old")
            lookup.clear()
            val next = play()
            queue.removeFirst().run()
            assertTrue(results.isEmpty())
            lookup.start(executor, { error("second lookup already pending") }) { fail() }
            next.set("new")
            queue.removeFirst().run()
            assertEquals(listOf("new"), results)
        }
    }

    @Test fun cancellationIsSilentAndOnlyACurrentFailureIsReported() {
        play().cancel(false)
        queue.removeFirst().run()
        assertTrue(results.isEmpty())
        play().setException(IllegalStateException())
        queue.removeFirst().run()
        assertEquals(listOf<String?>(null), results)
        play().set("retry")
        queue.removeFirst().run()
        assertEquals(listOf(null, "retry"), results)
    }
}
