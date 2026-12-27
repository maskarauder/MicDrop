// SPDX-License-Identifier: MPL-2.0
package com.maskarauder.micdrop

internal enum class StatusTone {
    READY,
    CONNECTED,
    ATTENTION,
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

internal fun shouldEmphasizeScanAction(
    savedAvailable: Boolean,
    entered: String,
): Boolean = !savedAvailable && entered.isBlank()

internal fun canConnectFromIdle(
    idle: Boolean,
    entered: String,
    savedAvailable: Boolean,
    microphoneEnabled: Boolean,
    microphoneReady: Boolean,
): Boolean = idle &&
    (entered.isNotEmpty() || savedAvailable) &&
    (!microphoneEnabled || PairingInvitation.isPairingLink(entered) || microphoneReady)

internal const val RECONNECT_LABEL = "Reconnect"
internal const val PAUSED_RECONNECT_STATUS = "Paused. Tap $RECONNECT_LABEL here or Play in the media controls."

// A paused playback session says that Play reconnects. Play is a media control; in the app the action
// that reconnects is the Reconnect button, so the status names it while that button is offered. Lines
// after the first, such as the computer's acknowledgement, are kept.
internal fun pausedStatus(message: String, reconnectOffered: Boolean): String =
    if (reconnectOffered && message.startsWith(PAUSED_MESSAGE)) PAUSED_RECONNECT_STATUS + message.removePrefix(PAUSED_MESSAGE)
    else message

// ConnectionFailure.describe emits a fixed headline and one recovery line. Only that pair
// belongs on the status card. Stop acknowledgements and reports stay in Diagnostics.
internal fun endedStatus(current: SessionView, reconnectOffered: Boolean): String {
    if (current.message.contains(" snapshot:")) return "Stopped."
    val lines = current.message.lineSequence().iterator()
    val headline = lines.next()
    if (current.failureId == null || !headline.endsWith("].") || !headline.contains(" failed [") || !lines.hasNext())
        return headline
    val detail = lines.next()
    // A saved link offers Reconnect even after a microphone or duplex failure. A new
    // invitation (including the identity upgrade instructions) still requires Connect.
    val shown = if (reconnectOffered && !headline.endsWith("[PAIRING_KEY_UPDATE]."))
        detail.replace(" Connect ", " $RECONNECT_LABEL ").replace(" Connect.", " $RECONNECT_LABEL.")
    else detail
    return "$headline\n$shown"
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
