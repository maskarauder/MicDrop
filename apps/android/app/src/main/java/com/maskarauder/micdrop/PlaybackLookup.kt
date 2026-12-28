// SPDX-License-Identifier: MPL-2.0
package com.maskarauder.micdrop

import com.google.common.util.concurrent.FutureCallback
import com.google.common.util.concurrent.Futures
import com.google.common.util.concurrent.ListenableFuture
import java.util.concurrent.CancellationException
import java.util.concurrent.Executor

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

    fun start(executor: Executor, load: () -> ListenableFuture<String>, result: (String?) -> Unit) {
        if (current != null) return
        val lookup = load()
        current = lookup
        changed()
        Futures.addCallback(lookup, object : FutureCallback<String?> {
            private fun complete(text: String?, cancelled: Boolean = false) {
                if (current !== lookup) return
                current = null
                if (!cancelled) result(text)
                changed()
            }
            override fun onSuccess(text: String?) = complete(text)
            override fun onFailure(error: Throwable) = complete(null, error is CancellationException)
        }, executor)
    }
}
