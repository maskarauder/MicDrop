// SPDX-License-Identifier: MPL-2.0
package com.maskarauder.micdrop

import java.util.UUID

// AppFunctions and activity callbacks run on the main thread. A foreground launch
// can be delivered after Stop or process recreation. Only its issuing process may
// consume it once, with the original deadline. Ordinary launcher shortcuts have
// no handoff ID and still go through the foreground command parser.
internal class VoiceCommandHandoff(private val now: () -> Long) {
    companion object {
        const val EXTRA_ID = "com.maskarauder.micdrop.extra.VOICE_HANDOFF"
        const val TIMEOUT_MS = 5_000L
    }

    private data class Launch(val id: String, val action: VoiceCommandAction, val deadline: Long)
    private var pending: Launch? = null
    private val cancellations = mutableSetOf<() -> Boolean>()

    fun begin(action: VoiceCommandAction): String {
        val launch = Launch(UUID.randomUUID().toString(), action, now() + TIMEOUT_MS)
        pending = launch
        return launch.id
    }

    fun abandon(id: String) {
        if (pending?.id == id) pending = null
    }

    fun takeDeadline(id: String?, action: VoiceCommandAction): Long? {
        val launch = pending ?: return null
        if (launch.id != id || launch.action != action) return null
        pending = null
        return launch.deadline.takeIf { now() < it }
    }

    // Register from onCreate through onDestroy. Stop can arrive before onStart
    // or while the activity is paused by a permission dialog.
    fun register(cancel: () -> Boolean) { cancellations.add(cancel) }
    fun unregister(cancel: () -> Boolean) { cancellations.remove(cancel) }

    fun stop(): Boolean {
        var cancelled = pending?.let { now() < it.deadline } == true
        pending = null
        for (cancel in cancellations.toList()) {
            if (cancel()) cancelled = true
        }
        return cancelled
    }
}
