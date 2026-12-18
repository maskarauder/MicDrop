// SPDX-License-Identifier: MPL-2.0
package com.maskarauder.micdrop

import com.google.common.util.concurrent.FutureCallback

internal const val PLAYBACK_START_DENIED =
    "Android could not start background playback. Open MicDrop and connect again."

// All calls run on the main thread. Capture only the attempt ID, never the pairing link.
internal class PlaybackPromotion(
    private val session: SessionLifecycle,
    private val pendingId: () -> String?,
    private val inForeground: () -> Boolean,
) {
    fun callback(required: Boolean, start: () -> Unit, fail: (String) -> Unit): FutureCallback<Void?>? {
        if (!required) return null
        val id = pendingId() ?: return null
        return object : FutureCallback<Void?> {
            private fun current() = id == pendingId() && id == session.token &&
                session.view.phase == SessionPhase.CONNECTING

            override fun onSuccess(result: Void?) {
                // A notification removal can also complete successfully. Keep waiting for
                // promotion or the existing start timeout before requesting audio focus.
                if (current() && inForeground()) start()
            }

            override fun onFailure(error: Throwable) {
                if (current()) fail(id)
            }
        }
    }

    // Media3 also posts a denial without an attempt ID. Pending attempts have their own
    // callbacks. Only stop a running worker if it actually lost foreground service status.
    fun shouldStopAfterDenial(hasReceiver: Boolean): Boolean =
        hasReceiver && session.view.active && session.view.phase != SessionPhase.PAUSING &&
            session.view.phase != SessionPhase.STOPPING && !inForeground()
}
