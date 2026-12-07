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
