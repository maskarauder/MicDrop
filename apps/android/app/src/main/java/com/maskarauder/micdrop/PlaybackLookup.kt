// SPDX-License-Identifier: MPL-2.0
package com.maskarauder.micdrop

import com.google.common.util.concurrent.FutureCallback
import com.google.common.util.concurrent.Futures
import com.google.common.util.concurrent.ListenableFuture
import java.util.concurrent.CancellationException
import java.util.concurrent.Executor

// Main thread only. Play, Pause and another Play can all share the same paused
// session ID. A completed lookup cannot be cancelled while its callback is queued.
internal class PlaybackLookup {
    private var current: ListenableFuture<String>? = null

    // PlaybackService cancels the underlying futures, including metadata requests.
    fun clear() { current = null }

    fun start(executor: Executor, load: () -> ListenableFuture<String>, result: (String?) -> Unit) {
        if (current != null) return
        val lookup = load()
        current = lookup
        Futures.addCallback(lookup, object : FutureCallback<String?> {
            private fun take(): Boolean {
                if (current !== lookup) return false
                current = null
                return true
            }
            override fun onSuccess(text: String?) {
                if (take()) result(text)
            }
            override fun onFailure(error: Throwable) {
                if (take() && error !is CancellationException) result(null)
            }
        }, executor)
    }
}
