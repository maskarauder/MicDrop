// SPDX-License-Identifier: MPL-2.0
package com.maskarauder.micdrop

import androidx.annotation.StringRes

// Context-free localized text descriptors carried alongside canonical English
// strings. Value equality keeps TalkBack live-region deduplication working.
internal sealed interface UiText {
    data class Res(@StringRes val resId: Int, val args: List<Any> = emptyList()) : UiText {
        constructor(@StringRes resId: Int, vararg args: Any) : this(resId, args.toList())
    }

    data class Plain(val text: String) : UiText

    data class Lines(val parts: List<UiText>) : UiText {
        constructor(vararg parts: UiText) : this(parts.toList())
    }

    data class Failure(val info: FailureInfo, val defaultIsReconnect: Boolean) : UiText

    data class Retryable(
        @StringRes val withActionRes: Int,
        @StringRes val withoutActionRes: Int,
        val defaultIsReconnect: Boolean,
        val isOutputRetry: Boolean = false,
        val prefixArgs: List<Any> = emptyList(),
    ) : UiText

    data class InputRouteStopped(
        val detail: UiText,
        val duplex: Boolean,
        val defaultIsReconnect: Boolean,
    ) : UiText

    data class VoiceAudioReply(
        @StringRes val baseRes: Int,
        val notice: VoiceAudioNotice?,
    ) : UiText

    data class Network(val label: String, val restoring: Boolean) : UiText

    data class Stage(val stage: ConnectionStage) : UiText

    data class StopEnded(val mode: StreamMode, val reason: StopReason) : UiText

    data class SavedLegacy(
        val host: String,
        val port: Int,
        val expiresAtSeconds: Long,
        val expired: Boolean,
    ) : UiText
}

internal sealed interface VoiceAudioNotice {
    data class Phase(val phase: SessionPhase) : VoiceAudioNotice
    data object PlaybackAndMicPaused : VoiceAudioNotice
    data object PlaybackPaused : VoiceAudioNotice
    data object MicPaused : VoiceAudioNotice
    data class Host(val muted: Boolean, val deafened: Boolean) : VoiceAudioNotice
}
