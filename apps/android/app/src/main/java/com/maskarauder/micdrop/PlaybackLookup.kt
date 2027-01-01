// SPDX-License-Identifier: MPL-2.0
package com.maskarauder.micdrop

import com.google.common.util.concurrent.FutureCallback
import com.google.common.util.concurrent.Futures
import com.google.common.util.concurrent.ListenableFuture
import java.util.concurrent.CancellationException
import java.util.concurrent.Executor

// Only a successful read of a different saved connection proves a mismatch.
internal class PlaybackLinkMismatch : IllegalStateException("The saved connection expired, changed or was forgotten.")

internal fun playbackResumeFailure(error: Throwable? = null): StreamEnd =
    if (error is PlaybackLinkMismatch) StreamEnd(StopReason.FAILURE,
        "Playback could not resume. The saved connection differs from this session. " +
            "Check the computer address before reconnecting.", uiMessage = UiText.Res(R.string.playback_resume_differs))
    else StreamEnd(StopReason.FAILURE, "Playback could not resume. Check the saved connection in MicDrop.",
        uiMessage = UiText.Res(R.string.playback_resume_unavailable))

// Main thread only. Play, Pause and another Play can all share the same paused
// session ID. A completed lookup cannot be cancelled while its callback is queued.
internal class PlaybackLookup(private val changed: () -> Unit = {}) {
    private var current: ListenableFuture<String>? = null

    private fun loadingPlay(view: SessionView) = view.phase == SessionPhase.PAUSED && current != null

    // Voice Pause must cancel the same pending Play as the headset toggle.
    fun viewForVoice(view: SessionView): SessionView =
        if (loadingPlay(view)) view.copy(phase = SessionPhase.CONNECTING) else view

    // Media3 chooses Play or Pause from playWhenReady. Keep the paused ticket
    // while exposing the same buffering intent as Play during pause teardown.
    fun playQueued(session: SessionLifecycle): Boolean = session.playAfterPause || loadingPlay(session.view)

    // PlaybackService cancels the underlying futures, including metadata requests.
    fun clear() {
        if (current == null) return
        current = null
        changed()
    }

    fun start(executor: Executor, load: () -> ListenableFuture<String>, result: (String?, Throwable?) -> Unit) {
        if (current != null) return
        val lookup = load()
        current = lookup
        changed()
        Futures.addCallback(lookup, object : FutureCallback<String?> {
            private fun complete(text: String?, error: Throwable? = null) {
                if (current !== lookup) return
                current = null
                if (error !is CancellationException) result(text, error)
                changed()
            }
            override fun onSuccess(text: String?) = complete(text)
            override fun onFailure(error: Throwable) = complete(null, error)
        }, executor)
    }
}
