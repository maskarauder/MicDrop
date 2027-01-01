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

        // Only the initial read may finish while a voice start is waiting. An in-flight
        // write can commit a new computer or restore the old one at the same revision.
        fun startRevision(revision: Long, initialReadRevision: Long, working: Boolean): Long? =
            revision.takeUnless { working && it != initialReadRevision }

        // Only the four static shortcuts declared in shortcuts.xml are accepted without
        // a process-local AppFunctions handoff ID. Audio-enabling actions (UNMUTE,
        // UNDEAFEN, RESUME) are never accepted from unauthenticated external intents.
        fun isAllowedShortcutAction(action: VoiceCommandAction): Boolean = when (action) {
            VoiceCommandAction.CONNECT,
            VoiceCommandAction.STOP,
            VoiceCommandAction.MUTE,
            VoiceCommandAction.DEAFEN -> true
            VoiceCommandAction.PAUSE,
            VoiceCommandAction.RESUME,
            VoiceCommandAction.UNMUTE,
            VoiceCommandAction.UNDEAFEN -> false
        }
    }

    // Keep the selected target in this process. The intent only carries the action
    // and the single-use handoff ID. A late Resume must never become a new Connect.
    sealed class Target(val action: VoiceCommandAction) {
        class Saved(val start: VoiceStart) : Target(VoiceCommandAction.CONNECT)
        class Paused(val mode: StreamMode, val token: String) : Target(VoiceCommandAction.RESUME)
        class Shortcut(action: VoiceCommandAction, val revision: Long?) : Target(action)
    }

    class Command(
        val deadline: Long,
        private val now: () -> Long,
        private val target: Target,
        private val current: () -> Boolean = { true }
    ) {
        val action get() = target.action
        val dispatchBeforeBinding: Boolean
            get() = target is Target.Shortcut && when (action) {
                VoiceCommandAction.STOP, VoiceCommandAction.MUTE, VoiceCommandAction.DEAFEN -> true
                else -> false
            }
        val requiresConnectConfirmation: Boolean
            get() = target is Target.Shortcut && action == VoiceCommandAction.CONNECT

        fun expired(): Boolean = !current() || now() >= deadline

        fun matches(effect: VoiceCommandEffect, scope: OutputPermissionScope, revision: Long): Boolean {
            // Refreshing the audio routes and looking up the saved connection can use
            // the rest of the launch window after delivery or the last binding check.
            if (expired()) return false
            return when (target) {
                // Starts wait for binding. The saved computer must still be
                // the one selected when the intent arrived.
                is Target.Shortcut -> when (action) {
                    VoiceCommandAction.CONNECT, VoiceCommandAction.RESUME -> target.revision == revision
                    else -> true
                }
                is Target.Saved -> effect == VoiceCommandEffect.ConnectSaved && target.start.revision == revision
                is Target.Paused -> scope.mode == target.mode && scope.generation == target.token &&
                    when (effect) {
                        VoiceCommandEffect.ResumeDuplex -> target.mode == StreamMode.DUPLEX
                        VoiceCommandEffect.ResumePlayback -> target.mode == StreamMode.PLAYBACK
                        else -> false
                    }
            }
        }

        // An AppFunction can wait for a cold launch or service binding. Only a
        // shortcut asks the user to confirm the audio choices after that wait.
        val savedStart: VoiceStart? get() = (target as? Target.Saved)?.start
    }

    private class Launch(val id: String, val command: Command)
    private var pending: Launch? = null
    // A cold listen-only Resume can still be waiting for service binding after take().
    // Keep its ID valid only until Pause, Stop, or a newer listen-only Resume.
    private class PlaybackResume(val id: String, val token: String)
    private var playbackResume: PlaybackResume? = null
    private class Screen(val setupPending: () -> Boolean, val localOutputTest: () -> Boolean)
    private val screens = mutableMapOf<() -> Boolean, Screen>()

    fun shortcut(action: VoiceCommandAction, revision: Long?): Command =
        Command(now() + TIMEOUT_MS, now, Target.Shortcut(action, revision))

    fun begin(target: Target): String {
        val id = UUID.randomUUID().toString()
        val command = if (target is Target.Paused && target.mode == StreamMode.PLAYBACK) {
            playbackResume = PlaybackResume(id, target.token)
            Command(now() + TIMEOUT_MS, now, target) { playbackResume?.id == id }
        } else Command(now() + TIMEOUT_MS, now, target)
        pending = Launch(id, command)
        return id
    }

    fun abandon(id: String) {
        if (pending?.id == id) pending = null
        if (playbackResume?.id == id) playbackResume = null
    }

    fun cancelPlaybackResume(token: String) {
        playbackResume?.takeIf { it.token == token }?.let { abandon(it.id) }
    }

    fun take(id: String?, action: VoiceCommandAction): Command? {
        val launch = pending ?: return null
        if (launch.id != id || launch.command.action != action) return null
        pending = null
        return launch.command.takeUnless { it.expired() }
    }

    // Register from onCreate through onDestroy. Stop can arrive before onStart
    // or while the activity is paused by a permission dialog.
    fun register(cancel: () -> Boolean) = register(cancel) { false }
    fun register(cancel: () -> Boolean, localOutputTest: () -> Boolean = { false }, setupPending: () -> Boolean) {
        screens[cancel] = Screen(setupPending, localOutputTest)
    }
    fun unregister(cancel: () -> Boolean) { screens.remove(cancel) }

    // A launch can still be in transit, or an activity may be waiting for Android consent.
    // Query the current owner without cancelling the request or caching permission state.
    fun setupPending(): Boolean = pending?.command?.expired() == false || screens.values.any { it.setupPending() }
    fun localOutputTestRunning(): Boolean = screens.values.any { it.localOutputTest() }

    fun stop(): Boolean {
        var cancelled = pending?.command?.expired() == false
        pending = null
        playbackResume = null
        for (cancel in screens.keys.toList()) {
            if (cancel()) cancelled = true
        }
        return cancelled
    }
}
