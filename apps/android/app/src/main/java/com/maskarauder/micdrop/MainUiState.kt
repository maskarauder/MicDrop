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
): StatusTone = when {
    local || pendingConnect || pendingPermission || pairing -> StatusTone.READY
    hasSession && idleMessage != null -> StatusTone.ATTENTION
    hasSession && phase == SessionPhase.PLAYING -> StatusTone.CONNECTED
    hasSession -> StatusTone.READY
    idleMessage != null -> StatusTone.ATTENTION
    else -> StatusTone.READY
}
