// SPDX-License-Identifier: MPL-2.0
package com.maskarauder.micdrop

internal enum class MicIndicator(val labelRes: Int, val stateRes: Int) {
    OFF(R.string.quick_mic_off, R.string.microphone_off),
    SELECTED(R.string.quick_mic_selected, R.string.microphone_selected),
    PENDING(R.string.quick_mic_pending, R.string.microphone_pending),
    STARTING(R.string.quick_mic_starting, R.string.microphone_starting),
    ON(R.string.quick_mic_on, R.string.microphone_on),
    MUTED(R.string.quick_mic_muted, R.string.microphone_muted),
    PAUSED(R.string.quick_mic_paused, R.string.microphone_paused),
}

// A checked preference survives Stop and can precede permission. Keep the choice separate from capture.
internal fun microphoneIndicator(checked: Boolean, setupPending: Boolean, mic: MicrophoneView): MicIndicator = when {
    !checked -> if (mic.ownsSession) MicIndicator.MUTED else MicIndicator.OFF
    !mic.ownsSession -> if (setupPending) MicIndicator.PENDING else MicIndicator.SELECTED
    mic.microphonePaused -> MicIndicator.PAUSED
    mic.session.phase == SessionPhase.CONNECTING || mic.changing -> MicIndicator.STARTING
    else -> MicIndicator.ON
}

// Muting desktop audio during duplex leaves playback available. Only a
// microphone-only session selects the LE input profile without playout.
internal val MicrophoneView.leMicOnly: Boolean get() =
    ownsSession && mode == StreamMode.MICROPHONE && input.kind == MicrophoneKind.LE

// Both services cache a last view. Restore the microphone card only while
// both still match. A clean Stop also supersedes an older playback failure.
internal class MicrophoneEndCard(mic: SessionView, playback: SessionView) {
    private val failure = mic.failureId
    private val playbackFailure = playback.failureId
    private val playbackPhase = playback.phase

    private fun samePlayback(playback: SessionView) =
        !playback.retained && playback.phase == playbackPhase && playback.failureId == playbackFailure

    fun matches(mic: SessionView, playback: SessionView): Boolean =
        mic.phase == SessionPhase.ENDED && mic.failureId == failure && samePlayback(playback)

    // Main thread, process only. Remember an actual service end, never a replay
    // on bind. Playback can start and stop with the same headline while detached.
    class Handoff {
        private var card: MicrophoneEndCard? = null
        fun micEnded(mic: SessionView, playback: SessionView) {
            card = if (mic.phase == SessionPhase.ENDED && !playback.retained) MicrophoneEndCard(mic, playback) else null
        }
        fun playbackPublished(playback: SessionView) {
            if (card?.samePlayback(playback) == false) clear()
        }
        fun matches(mic: SessionView, playback: SessionView) = card?.matches(mic, playback) == true
        fun clear() { card = null }
    }
}

internal val microphoneEndCards = MicrophoneEndCard.Handoff()

internal enum class StatusTone {
    READY,
    CONNECTED,
    ATTENTION,
}

// Keep a rejected live pick until the owner accepts another choice or ends.
// Use the published views so a correction made while the screen is away counts too.
internal class LiveOutputWarning private constructor(val message: String, private val microphone: Boolean,
    private val revision: Long) {
    fun resolved(playback: SessionView, mic: MicrophoneView): Boolean {
        val current = if (microphone) mic.session else playback
        return !current.retained || current.outputChoiceRevision != revision
    }

    companion object {
        fun forPicker(message: String, playback: SessionView, mic: MicrophoneView): LiveOutputWarning? = when {
            mic.ownsSession -> LiveOutputWarning(message, true, mic.session.outputChoiceRevision)
            playback.retained -> LiveOutputWarning(message, false, playback.outputChoiceRevision)
            else -> null
        }
    }
}

// Only a failed Connect describes the saved output. A picker can reject a
// different device even while the current output is still available.
internal fun outputWarningResolved(
    blockedConnect: Boolean,
    mode: StreamMode,
    input: MicrophoneKind,
    outputReady: Boolean,
): Boolean = blockedConnect && (outputReady || !mode.usesMediaOutput(input))

internal fun microphoneInputNotice(choices: List<MicrophoneChoice>?, canChoose: Boolean): Int? = when {
    choices == null -> if (canChoose) R.string.microphone_inputs_retry else R.string.microphone_inputs_unknown
    choices.any { it.selection.kind == MicrophoneKind.LE } -> R.string.microphone_le_available
    else -> null
}

internal fun inputWarningResolved(
    blockedConnect: Boolean,
    mode: StreamMode,
    inputReady: Boolean,
    message: String?,
    reselectMessage: String,
): Boolean = blockedConnect && (inputReady || !mode.microphone) &&
    (message == MicrophoneRouteProblem.UNAVAILABLE.detail || message == reselectMessage)

// Muting desktop audio during duplex does not turn it into a microphone-only session.
internal fun needsMicOnlyEchoHelp(mode: StreamMode?, preferences: AudioPreferences, input: MicrophoneKind) =
    !input.bluetooth && (mode ?: preferences.connectionMode) == StreamMode.MICROPHONE

// Only advise raising the phone's media volume when nothing else is holding playback.
internal fun mediaVolumeHint(
    current: SessionView,
    mode: StreamMode,
    ready: Boolean,
    mediaStream: Boolean,
    volume: Int?,
    confirmAdjustableZero: () -> Boolean,
): String? {
    if (!ready || !mediaStream || volume != 0 || !mode.playback || current.phase != SessionPhase.PLAYING ||
        !current.outputEnabled || current.outputPaused || current.hostDeafened) return null
    val confirmed = try { confirmAdjustableZero() } catch (_: RuntimeException) { false }
    return if (confirmed) "Media volume is at zero. Press Volume Up on your phone." else null
}

internal fun shouldShowSectionSummary(
    summaryText: CharSequence,
    expanded: Boolean,
    hideWhenExpanded: Boolean,
): Boolean = summaryText.isNotBlank() && !(hideWhenExpanded && expanded)

internal fun shouldAutoCollapseConnection(
    savedPaired: Boolean,
    userToggledConnection: Boolean,
    hasRestoredState: Boolean,
): Boolean = savedPaired && !userToggledConnection && !hasRestoredState

// Opening a browser or sharing may clear a scan, a manual entry or discovery results.
internal fun canOpenDesktopPage(
    idle: Boolean,
    entered: String,
    scan: ScannedInvitation?,
    discovery: DiscoveryView,
): Boolean = idle && scan == null && entered.isEmpty() &&
    !discovery.searching && discovery.hosts.isEmpty()

internal fun shouldEmphasizeScanAction(
    savedAvailable: Boolean,
    entered: String,
): Boolean = !savedAvailable && entered.isBlank()

// An expired scan still owns the next tap. Never fall back to a different saved computer.
internal fun hasConnectionTarget(entered: String, savedAvailable: Boolean, scanned: ScannedInvitation?): Boolean =
    scanned?.let { !it.expired } ?: (entered.isNotBlank() || savedAvailable)

internal fun canConnectFromIdle(
    idle: Boolean,
    entered: String,
    savedAvailable: Boolean,
    microphoneEnabled: Boolean,
    microphoneReady: Boolean,
    scanned: ScannedInvitation? = null,
): Boolean {
    if (!idle || !hasConnectionTarget(entered, savedAvailable, scanned)) return false
    return scanned != null || !microphoneEnabled || PairingInvitation.isPairingLink(entered) || microphoneReady
}

internal const val RECONNECT_LABEL = "Reconnect"
internal const val PAUSED_RECONNECT_STATUS = "Paused. Tap $RECONNECT_LABEL here or Play in the media controls."

internal const val EXPIRED_CONNECTION_LINK = "That connection link expired. Reopen the desktop app and paste a new link."
internal const val INVALID_PAIRING_LINK = "Paste the pairing invitation from the MicDrop desktop app."

// Media Play uses the saved computer without editing a rejected paste. A lookup
// can be cancelled while still paused. A failed preflight can skip Connecting.
internal fun SessionView.replacesInvitationWarning(previous: SessionView): Boolean =
    (phase == SessionPhase.CONNECTING && previous.phase != phase) ||
        (failureId != null && failureId != previous.failureId)

// Only the four immediate validation messages describe the previous field contents.
// A pairing result, permission denial or device warning still applies after an edit.
internal fun idleMessageAfterInvitationEdit(message: String?, string: (Int) -> String): String? = when (message) {
    null, EXPIRED_CONNECTION_LINK, INVALID_PAIRING_LINK,
    string(R.string.invalid_invitation), string(R.string.pairing_invitation_expired) -> null
    else -> message
}

// A manual pause drops the in-memory link. Play and Reconnect then both
// depend on the saved computer, even if the service has never restarted.
internal val SessionView.checkPausedDestination: Boolean get() = restoredPause || savedPlayback == false

internal fun SessionLifecycle.restoredPlaybackMatch(saved: SavedConnectionView, queued: Boolean,
    ticket: () -> ResumeTicket?, connection: () -> String?, savedRevision: Long? = null): Boolean? {
    if (!view.checkPausedDestination || view.phase != SessionPhase.PAUSED || queued ||
        saved.working || !saved.available) return null
    if (!view.restoredPause) return view.savedPlaybackAt(savedRevision)
    // A restored card and the paired computer are loaded independently.
    if (!saved.paired) return null
    val current = ticket()?.takeIf { it.id == token } ?: return null
    return connection()?.let { current.matches(it) }
}

// A paused playback session says that Play reconnects. Play is a media control; in the app the action
// that reconnects is the Reconnect button, so the status names it while that button is offered. Lines
// after the first, such as the computer's acknowledgement, are kept.
internal fun pausedStatus(message: String, reconnectOffered: Boolean,
    rediscover: Boolean = false, findLabel: String? = null, restoredMatch: Boolean? = true): String {
    if (!message.startsWith(PAUSED_MESSAGE)) return message
    val prompt = when {
        rediscover && reconnectOffered && findLabel != null -> "Paused. Tap $findLabel to listen again."
        rediscover -> "Paused."
        restoredMatch == null -> "Paused."
        !restoredMatch -> "Paused. The saved connection differs from this session."
        reconnectOffered -> PAUSED_RECONNECT_STATUS
        else -> return message
    }
    return prompt + message.removePrefix(PAUSED_MESSAGE)
}

internal fun SessionView.needsDiscovery(savedRevision: Long?) =
    discoveryRevision != null && discoveryRevision == savedRevision

internal const val PLAYBACK_START_FAILED = "Android could not start playback. Keep MicDrop open and try Connect again."

// A new invitation still requires Connect even if another link is saved.
internal fun idleStatus(message: String, reconnectOffered: Boolean): String = when {
    MicrophonePermissions.isStartGuidance(message) -> {
        val action = if (reconnectOffered) RECONNECT_LABEL else "Connect"
        "${MicrophonePermissions.guidance(message)} Then tap $action."
    }
    reconnectOffered && message == PLAYBACK_START_FAILED -> message.replace(" Connect ", " $RECONNECT_LABEL ")
    else -> message
}

// Single-line exits can also carry a retry prompt, even when a normal stop
// has no failure ID. Only relabel the final instruction, leaving device names alone.
private const val DISCONNECT_RETRY = ", then use Reconnect."
private const val OUTPUT_RETRY = " Choose an available output and Connect again."
private val retryPrompts = listOf(
    " Tap Connect when ready.",
    " Tap Connect to start again.",
    " Tap Connect after Windows finishes the session.",
    " Tap Reconnect after Windows finishes the session.",
    " tap Connect again.",
    " then tap Connect.",
    " try Reconnect.",
    DISCONNECT_RETRY,
    " Use Reconnect when ready.",
    " Use Reconnect after your computer finishes the stream.",
    OUTPUT_RETRY,
)

private val retryAction = Regex(""" (Connect|Reconnect)(?=[ .])""")

// A pasted link is cleared at Connect. Playing queues a save, but Reconnect can
// still belong to a different computer if the write is pending or failed.
internal fun SessionView.savedPlaybackAt(savedRevision: Long?): Boolean? =
    if (savedPlayback == false) playbackSaveRevision != null && playbackSaveRevision == savedRevision else savedPlayback

internal fun SessionView.pastedPlaybackRetry(moved: Boolean, savedRevision: Long? = null, legacyDetail: String? = null): Int? {
    if (moved || savedPlaybackAt(savedRevision) != false) return null
    val suggestsRetry = when (val ui = uiMessage) {
        is UiText.Failure -> when (ui.info.reason) {
            FailureReason.BUSY_SESSION, FailureReason.ENDED_LINK, FailureReason.HTTP_OTHER,
            FailureReason.SIGNALING_UNAVAILABLE, FailureReason.HTTP_BUSY -> true
            else -> false
        }
        is UiText.Retryable -> ui.defaultIsReconnect
        is UiText.StopEnded -> ui.reason in listOf(StopReason.FOCUS, StopReason.SERVICE, StopReason.FAILURE)
        null -> legacyDetail?.contains(" $RECONNECT_LABEL") == true
        else -> false
    }
    return R.string.invalid_invitation.takeIf { suggestsRetry }
}

// A draft or a running search replaces the retry button. Keep the reason on the
// card without asking the user to tap a missing button. Diagnostics stays intact.
private fun retryLine(line: String, action: String?, moved: Boolean, headline: Boolean): String {
    val prompt = if (headline) {
        retryPrompts.firstOrNull { line.endsWith(it) } ?: return line
    } else line
    val button = retryAction.find(prompt)?.groupValues?.get(1) ?: return line
    if (action == null) {
        // Media Play can resume a saved computer behind another invitation. Its
        // Reconnect is hidden, but Connect still applies to a fresh invitation.
        if (!moved && button != RECONNECT_LABEL) return line
        if (prompt == DISCONNECT_RETRY) return line.removeSuffix(prompt) + "."
        if (!headline) ConnectionFailure.recoveryWithoutRetry(line, button)?.let { return it }
        val split = line.lastIndexOf(". ")
        return if (split >= 0) line.take(split + 1) else ""
    }
    val instruction = prompt.replace("output and Connect again.", "output and tap Connect again.")
    return line.removeSuffix(prompt) + retryAction.replace(instruction) { " $action" }
}

// ConnectionFailure.describe emits a fixed headline and one recovery line. Only that pair
// belongs on the status card. Stop acknowledgements and reports stay in Diagnostics.
internal fun endedStatus(current: SessionView, reconnectOffered: Boolean,
    savedRevision: Long? = null, findLabel: String? = null): String {
    if (current.message.contains(" snapshot:")) return "Stopped."
    val lines = current.message.lineSequence().iterator()
    val headline = lines.next()
    val moved = current.needsDiscovery(savedRevision)
    val detail = if (current.failureId != null && headline.endsWith("].") && headline.contains(" failed [") && lines.hasNext())
        lines.next() else null
    val paste = current.pastedPlaybackRetry(moved, savedRevision, detail ?: retryPrompts.firstOrNull { headline.endsWith(it) })
    val pasteHelp = "Paste the complete pairing or connection link from the desktop app, then tap Connect."
    val action = when {
        !reconnectOffered || paste != null -> null
        moved -> findLabel
        else -> RECONNECT_LABEL
    }
    if (headline.endsWith(OUTPUT_RETRY)) {
        // Media Play can run behind a new draft. Conversely a fresh attempt can
        // fail before the old saved computer is replaced. Keep the output step.
        val savedPlayback = current.savedPlaybackAt(savedRevision)
        val matchingRetry = when {
            moved -> action != null
            savedPlayback == null -> true
            else -> savedPlayback == reconnectOffered
        }
        if (!matchingRetry) return headline.removeSuffix(OUTPUT_RETRY) + " Choose an available output."
    }
    if (detail == null) {
        val shown = retryLine(headline, action, moved, headline = true).ifEmpty { "Stopped." }
        return if (paste == null) shown else "$shown\n$pasteHelp"
    }
    if (paste != null) {
        val guidance = ConnectionFailure.recoveryWithoutRetry(detail, RECONNECT_LABEL)
            ?: detail.replace(", then try Reconnect.", ".").replace(", then tap Reconnect.", ".")
        return "$headline\n$guidance\n$pasteHelp"
    }
    // A saved link offers Reconnect even after a microphone or duplex failure. A new
    // invitation (including the identity upgrade instructions) still requires Connect.
    val shown = if (!headline.endsWith("[PAIRING_KEY_UPDATE]."))
        retryLine(detail, action, moved, headline = false)
    else detail
    return if (shown.isEmpty()) headline else "$headline\n$shown"
}

internal fun hostAudioNotice(
    hostMuted: Boolean,
    hostDeafened: Boolean,
    playbackActive: Boolean,
    microphoneActive: Boolean,
): String? {
    val muted = hostMuted && microphoneActive
    val deafened = hostDeafened && playbackActive
    return when {
        muted && deafened -> "Muted and deafened by computer"
        muted -> "Muted by computer"
        deafened -> "Deafened by computer"
        else -> null
    }
}

// Only the in-app card has space for the next step. Leave the report and media item unchanged.
internal fun hostStatusLine(current: SessionView, mode: StreamMode, ready: Boolean): String? {
    if (!current.active) return null
    val notice = hostAudioNotice(current.hostMuted, current.hostDeafened,
        playbackActive = mode.playback && current.outputEnabled,
        microphoneActive = mode.microphone) ?: return null
    if (!ready || !mode.playback || current.phase != SessionPhase.PLAYING ||
        !current.outputEnabled || current.outputPaused || !current.hostDeafened) return notice
    return "$notice\nTo hear the computer, select this phone in the desktop app and click Undeafen."
}

// Listen-only Media3 metadata. A cached computer flag must not describe a
// paused, reconnecting or restored card, or override local route guidance.
internal fun playbackArtist(view: SessionView?): String {
    view?.playbackResumeIssue?.let { return it }
    // The switch can be turned off on either device. A route change or PC
    // Undeafen cannot restore sound until the switch is turned on again.
    if (view?.phase == SessionPhase.PLAYING && !view.outputEnabled) return "Play desktop audio is off"
    view?.outputPauseDetail?.let { return it }
    if (view != null && view.phase == SessionPhase.PLAYING && !view.outputPaused) {
        hostAudioNotice(view.hostMuted, view.hostDeafened,
            playbackActive = view.outputEnabled, microphoneActive = false)?.let { return it }
    }
    return "Windows audio"
}

internal const val LOCAL_OUTPUT_BUSY =
    "Local output test could not start. Audio is busy. Try again after other playback stops."
internal const val LOCAL_OUTPUT_FAILED =
    "Local output test failed. Check your phone’s audio output, then start the test again."

// A stream can also lose audio focus. Only the local test's own notices use this title.
internal fun idleFailureTitle(detail: String?): String = when (detail) {
    LOCAL_OUTPUT_BUSY, LOCAL_OUTPUT_FAILED -> "Local audio test"
    else -> "Connection needs attention"
}

internal fun statusTone(
    local: Boolean,
    pendingConnect: Boolean,
    pendingPermission: Boolean,
    pairing: Boolean,
    hasSession: Boolean,
    phase: SessionPhase,
    idleMessage: String?,
    failed: Boolean = false,
): StatusTone = when {
    local || pendingConnect || pendingPermission || pairing -> StatusTone.READY
    hasSession && idleMessage != null -> StatusTone.ATTENTION
    hasSession && phase == SessionPhase.PLAYING -> StatusTone.CONNECTED
    hasSession -> StatusTone.READY
    idleMessage != null || (phase == SessionPhase.ENDED && failed) -> StatusTone.ATTENTION
    else -> StatusTone.READY
}
