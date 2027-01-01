// SPDX-License-Identifier: MPL-2.0
package com.maskarauder.micdrop

import android.content.Context
import androidx.annotation.StringRes
import java.text.DateFormat
import java.util.Date

internal fun UiText.render(context: Context): String = when (this) {
    is UiText.Res -> if (args.isEmpty()) context.getString(resId)
        else context.getString(resId, *args.map { if (it is UiText) it.render(context) else it }.toTypedArray())
    is UiText.Plain -> text
    is UiText.Lines -> parts.map { it.render(context) }.filter { it.isNotEmpty() }.joinToString("\n")
    is UiText.Failure -> AppStrings.formatFailure(
        context,
        info,
        context.getString(if (defaultIsReconnect) R.string.reconnect else R.string.connect),
    )
    is UiText.Retryable -> {
        val action = context.getString(if (defaultIsReconnect) R.string.reconnect else R.string.connect)
        context.getString(withActionRes, *(prefixArgs + action).toTypedArray())
    }
    is UiText.InputRouteStopped -> {
        val action = context.getString(if (defaultIsReconnect) R.string.reconnect else R.string.connect)
        context.getString(
            if (duplex) R.string.stream_input_stopped_duplex_action else R.string.stream_input_stopped_mic_action,
            detail.render(context),
            action,
        )
    }
    is UiText.VoiceAudioReply -> {
        val base = context.getString(baseRes)
        val suffix = notice?.let { AppStrings.renderVoiceAudioNotice(context, it) }
        if (suffix == null) base else context.getString(R.string.voice_reply_with_notice, base, suffix)
    }
    is UiText.Network -> {
        val name = context.getString(when (label) {
            "wifi" -> R.string.network_wifi
            "cellular" -> R.string.network_mobile
            "ethernet" -> R.string.network_ethernet
            "vpn" -> R.string.network_vpn
            "none" -> R.string.network_unavailable
            else -> R.string.network_checking
        })
        context.getString(if (restoring) R.string.network_status_restoring else R.string.network_status, name)
    }
    is UiText.Stage -> context.getString(R.string.stage_in_progress, stage.localizedLabel(context))
    is UiText.StopEnded -> AppStrings.renderStopEnded(
        context,
        mode,
        reason,
        context.getString(if (mode.microphone) R.string.connect else R.string.reconnect),
    )
    is UiText.SavedLegacy -> if (expired) {
        context.getString(R.string.saved_legacy_expired, host, port)
    } else {
        val locale = context.resources.configuration.locales.let { list ->
            if (!list.isEmpty) list[0] else java.util.Locale.getDefault()
        }
        val expiry = DateFormat.getDateTimeInstance(DateFormat.SHORT, DateFormat.SHORT, locale)
            .format(Date(expiresAtSeconds * 1000))
        context.getString(R.string.saved_legacy_ready, host, port, expiry)
    }
}

internal fun ConnectionStage.localizedLabel(context: Context): String = context.getString(when (this) {
    ConnectionStage.WAITING -> R.string.stage_waiting
    ConnectionStage.PAIRING -> R.string.stage_pairing
    ConnectionStage.AUDIO -> R.string.stage_audio
    ConnectionStage.CODEC -> R.string.stage_codec
    ConnectionStage.OFFER -> R.string.stage_offer
    ConnectionStage.ANSWER -> R.string.stage_answer
    ConnectionStage.ROUTES -> R.string.stage_routes
    ConnectionStage.SUBMITTING -> R.string.stage_submitting
    ConnectionStage.PLAYBACK -> R.string.stage_playback
    ConnectionStage.INPUT_ROUTE -> R.string.stage_input_route
    ConnectionStage.MICROPHONE -> R.string.stage_microphone
})

@StringRes
internal fun MicrophoneRouteProblem.detailResId(): Int = when (this) {
    MicrophoneRouteProblem.BLUETOOTH_PERMISSION -> R.string.mic_route_bluetooth_permission
    MicrophoneRouteProblem.UNAVAILABLE -> R.string.mic_route_unavailable
    MicrophoneRouteProblem.IN_USE -> R.string.mic_route_in_use
    MicrophoneRouteProblem.UNVERIFIED -> R.string.mic_route_unverified
    MicrophoneRouteProblem.LE_STEREO_UNAVAILABLE -> R.string.mic_route_le_stereo_unavailable
}

internal fun MicrophoneRouteProblem.localizedDetail(context: Context): String = context.getString(detailResId())

internal fun SessionPhase.localizedLabel(context: Context): String = context.getString(when (this) {
    SessionPhase.IDLE -> R.string.status_ready
    SessionPhase.CONNECTING -> R.string.status_connecting
    SessionPhase.PLAYING -> R.string.status_playing
    SessionPhase.RECOVERING -> R.string.status_recovering
    SessionPhase.ROUTE_RECOVERING -> R.string.status_route_recovering
    SessionPhase.PAUSING -> R.string.status_pausing
    SessionPhase.PAUSED -> R.string.status_paused
    SessionPhase.INTERRUPTED -> R.string.status_interrupted
    SessionPhase.SWITCHING -> R.string.status_switching
    SessionPhase.STOPPING -> R.string.status_stopping
    SessionPhase.ENDED -> R.string.status_stopped
})

internal fun OutputKind.localizedLabel(context: Context): String = context.getString(when (this) {
    OutputKind.DEFAULT -> R.string.output_kind_default
    OutputKind.PHONE -> R.string.output_kind_phone
    OutputKind.WIRED -> R.string.output_kind_wired
    OutputKind.USB -> R.string.output_kind_usb
    OutputKind.BLUETOOTH -> R.string.output_kind_bluetooth
    OutputKind.LE -> R.string.output_kind_le
    OutputKind.HEARING_AID -> R.string.output_kind_hearing_aid
    OutputKind.OTHER -> R.string.output_kind_other
})

internal fun MicrophoneKind.localizedLabel(context: Context): String = context.getString(when (this) {
    MicrophoneKind.BUILT_IN -> R.string.mic_kind_built_in
    MicrophoneKind.WIRED -> R.string.mic_kind_wired
    MicrophoneKind.USB -> R.string.mic_kind_usb
    MicrophoneKind.SCO -> R.string.mic_kind_sco
    MicrophoneKind.LE -> R.string.mic_kind_le
})

internal fun OutputPause.localizedDetail(context: Context, bluetoothRecoveryMs: Int?): String = when (this) {
    OutputPause.ROUTE -> context.getString(R.string.output_pause_route)
    OutputPause.BLUETOOTH -> context.getString(R.string.output_pause_bluetooth)
    OutputPause.UNAVAILABLE -> context.getString(R.string.output_pause_unavailable)
    OutputPause.SELECTED_BLUETOOTH -> if (bluetoothRecoveryMs != null) {
        context.getString(R.string.output_pause_selected_bluetooth_timed, ConnectionTimeout.seconds(bluetoothRecoveryMs))
    } else {
        context.getString(R.string.output_pause_selected_bluetooth)
    }
    OutputPause.FOCUS -> context.getString(R.string.output_pause_focus)
    OutputPause.FOCUS_MANUAL -> context.getString(R.string.output_pause_focus_manual)
}

internal fun SessionView.localizedOutputPauseDetail(context: Context): String? {
    val pause = outputPause ?: return null
    if (!runningWithDevices && (pause == OutputPause.SELECTED_BLUETOOTH || pause == OutputPause.ROUTE)) return null
    return pause.localizedDetail(context, bluetoothRecoveryMs)
}

internal fun ConnectionOrder.localizedLabel(context: Context): String = context.getString(when (this) {
    ConnectionOrder.LAN_FIRST -> R.string.conn_order_lan_first
    ConnectionOrder.RENDEZVOUS_FIRST -> R.string.conn_order_rendezvous_first
})

internal fun ConnectionSettingsGroup.localizedLabel(context: Context): String = context.getString(when (this) {
    ConnectionSettingsGroup.RECOVERY -> R.string.conn_group_recovery
    ConnectionSettingsGroup.REQUESTS -> R.string.conn_group_requests
    ConnectionSettingsGroup.WEBRTC -> R.string.conn_group_webrtc
    ConnectionSettingsGroup.AUDIO -> R.string.conn_group_audio
})

internal fun ConnectionTimeout.localizedLabel(context: Context): String = context.getString(when (this) {
    ConnectionTimeout.RECOVERY -> R.string.conn_timeout_recovery
    ConnectionTimeout.SETUP -> R.string.conn_timeout_setup
    ConnectionTimeout.BUSY_HOST -> R.string.conn_timeout_busy_host
    ConnectionTimeout.RESTART_DELAY -> R.string.conn_timeout_restart_delay
    ConnectionTimeout.RESTART_INTERVAL -> R.string.conn_timeout_restart_interval
    ConnectionTimeout.LAN_PROBE -> R.string.conn_timeout_lan_probe
    ConnectionTimeout.LAN_STATUS -> R.string.conn_timeout_lan_status
    ConnectionTimeout.LAN_REQUEST -> R.string.conn_timeout_lan_request
    ConnectionTimeout.REMOTE_REQUEST -> R.string.conn_timeout_remote_request
    ConnectionTimeout.ICE_SERVICE -> R.string.conn_timeout_ice_service
    ConnectionTimeout.LAN_STOP -> R.string.conn_timeout_lan_stop
    ConnectionTimeout.REMOTE_STOP -> R.string.conn_timeout_remote_stop
    ConnectionTimeout.INITIAL_OFFER -> R.string.conn_timeout_initial_offer
    ConnectionTimeout.CANCEL_OFFER -> R.string.conn_timeout_cancel_offer
    ConnectionTimeout.INITIAL_ICE -> R.string.conn_timeout_initial_ice
    ConnectionTimeout.INITIAL_SDP -> R.string.conn_timeout_initial_sdp
    ConnectionTimeout.RECOVERY_ICE -> R.string.conn_timeout_recovery_ice
    ConnectionTimeout.RECOVERY_OFFER -> R.string.conn_timeout_recovery_offer
    ConnectionTimeout.RECOVERY_ANSWER -> R.string.conn_timeout_recovery_answer
    ConnectionTimeout.BLUETOOTH_RECOVERY -> R.string.conn_timeout_bluetooth_recovery
})

internal fun MicrophonePermissions.Prompt.localizedTitle(context: Context): String = context.getString(when (this) {
    MicrophonePermissions.Prompt.MICROPHONE -> R.string.perm_prompt_mic_title
    MicrophonePermissions.Prompt.HEADSET -> R.string.perm_prompt_headset_title
    MicrophonePermissions.Prompt.BOTH -> R.string.perm_prompt_both_title
    MicrophonePermissions.Prompt.READY -> R.string.status_connecting
})

internal fun MicrophonePermissions.Prompt.localizedBody(context: Context): String = context.getString(when (this) {
    MicrophonePermissions.Prompt.MICROPHONE -> R.string.perm_prompt_mic_body
    MicrophonePermissions.Prompt.HEADSET -> R.string.perm_prompt_headset_body
    MicrophonePermissions.Prompt.BOTH -> R.string.perm_prompt_both_body
    MicrophonePermissions.Prompt.READY -> R.string.perm_prompt_ready_body
})

internal fun VoiceStart.localizedPrompt(context: Context): String = context.getString(when {
    microphone && output -> R.string.voice_confirm_duplex_prompt
    microphone -> R.string.voice_confirm_mic_prompt
    output -> R.string.voice_confirm_playback_prompt
    else -> R.string.voice_confirm_both_off_prompt
})

internal fun VoiceCommandOutcome.render(context: Context): String = uiMessage?.render(context) ?: message

internal fun MicrophoneView.localizedResumeIssue(context: Context): String? = when {
    !duplexPaused -> null
    needsResumeOutput -> context.getString(R.string.mic_resume_choose_output)
    input.requiresReselection -> context.getString(R.string.mic_resume_choose_input)
    else -> null
}

internal fun MicrophoneView.localizedNotificationText(context: Context): String {
    localizedResumeIssue(context)?.let { return it }
    val listening = mode.playback && session.outputEnabled
    val playback = when {
        !listening -> null
        session.outputPaused -> context.getString(R.string.mic_notif_playback_paused)
        session.phase == SessionPhase.PLAYING && session.hostDeafened -> context.getString(R.string.mic_notif_pc_silenced)
        else -> context.getString(R.string.mic_notif_listening)
    }
    return when {
        session.phase == SessionPhase.STOPPING -> context.getString(
            if (mode.playback) R.string.mic_notif_stopping_duplex else R.string.mic_notif_stopping_mic
        )
        session.phase == SessionPhase.SWITCHING && session.audioHolds == null ->
            context.getString(R.string.mic_notif_switching_gated)
        session.recoveringAudio -> {
            val micPart = context.getString(
                if (muted) R.string.mic_notif_part_mic_muted else R.string.mic_notif_part_mic_paused
            )
            if (!mode.playback) {
                context.getString(R.string.mic_notif_recovering, session.phase.localizedLabel(context), micPart)
            } else {
                val outputPart = context.getString(
                    if (listening) R.string.mic_notif_part_playback_paused else R.string.mic_notif_part_playback_off
                )
                context.getString(
                    R.string.mic_notif_recovering_duplex,
                    session.phase.localizedLabel(context),
                    outputPart,
                    micPart,
                )
            }
        }
        session.phase == SessionPhase.PAUSING -> context.getString(R.string.mic_notif_pausing_duplex)
        session.phase in listOf(SessionPhase.PAUSED, SessionPhase.INTERRUPTED) ->
            context.getString(R.string.mic_notif_paused_duplex)
        microphonePaused -> if (playback != null) {
            context.getString(R.string.mic_notif_playback_and_mic_paused, playback)
        } else {
            context.getString(R.string.mic_notif_mic_paused)
        }
        changing -> context.getString(
            if (mode.playback) R.string.mic_notif_configuring_duplex else R.string.mic_notif_configuring_mic
        )
        muted -> if (playback != null) {
            context.getString(R.string.mic_notif_playback_and_mic_muted, playback)
        } else {
            context.getString(R.string.mic_notif_mic_muted)
        }
        session.phase == SessionPhase.PLAYING && mode.microphone && session.hostMuted ->
            if (playback != null) context.getString(R.string.mic_notif_host_muted_duplex, playback)
            else context.getString(R.string.mic_notif_host_muted)
        else -> {
            val inputLabel = input.kind.localizedLabel(context)
            if (playback != null) context.getString(R.string.mic_notif_sending_duplex, playback, inputLabel)
            else context.getString(R.string.mic_notif_sending_mic, inputLabel)
        }
    }
}

internal object AppStrings {
    fun spokenApproval(context: Context, id: String): String =
        context.getString(R.string.pairing_pending, id.toList().joinToString(" "))

    fun resolveRetryAction(
        context: Context,
        defaultIsReconnect: Boolean,
        isOutputRetry: Boolean,
        savedPlayback: Boolean?,
        reconnectOffered: Boolean,
        moved: Boolean,
        findLabel: String?,
    ): String? {
        val action = when {
            !reconnectOffered -> null
            moved -> findLabel
            else -> context.getString(R.string.reconnect)
        }
        if (isOutputRetry) {
            val matchingRetry = when {
                moved -> action != null
                savedPlayback == null -> true
                else -> savedPlayback == reconnectOffered
            }
            if (!matchingRetry) return null
        }
        return action ?: if (!moved && !defaultIsReconnect) context.getString(R.string.connect) else null
    }

    fun formatFailure(context: Context, info: FailureInfo, retryAction: String?): String {
        val label = when (info.label) {
            FailureLabel.CONNECTION_CONTROL -> context.getString(R.string.stage_connection_control)
            FailureLabel.SECURE_SIGNALING -> context.getString(R.string.stage_secure_signaling)
            FailureLabel.STAGE -> info.stage.localizedLabel(context)
        }
        val headline = context.getString(R.string.failure_headline, label, info.code)
        val detail = when (info.reason) {
            FailureReason.SIGNALING_UNAVAILABLE -> if (retryAction != null) {
                context.getString(R.string.failure_signaling_unavailable_action, retryAction)
            } else {
                context.getString(R.string.failure_signaling_unavailable_no_action)
            }
            FailureReason.MICROPHONE_ROUTE -> (info.micProblem ?: MicrophoneRouteProblem.UNVERIFIED).localizedDetail(context)
            FailureReason.PAIRING_KEY_UPDATE -> context.getString(R.string.failure_pairing_key_update)
            FailureReason.HTTP_401 -> context.getString(R.string.failure_http_401)
            FailureReason.HTTP_403 -> context.getString(R.string.failure_http_403)
            FailureReason.ENDED_LINK -> if (retryAction != null) {
                context.getString(R.string.failure_ended_link_action, retryAction)
            } else {
                context.getString(R.string.failure_ended_link_no_action)
            }
            FailureReason.BUSY_SESSION -> if (retryAction != null) {
                context.getString(R.string.failure_busy_session_action, retryAction)
            } else {
                context.getString(R.string.failure_busy_session_no_action)
            }
            FailureReason.HTTP_400 -> context.getString(R.string.failure_http_400)
            FailureReason.HTTP_BUSY -> context.getString(R.string.failure_http_busy)
            FailureReason.HTTP_OTHER -> if (retryAction != null) {
                context.getString(R.string.failure_http_other_action, retryAction)
            } else {
                context.getString(R.string.failure_http_other_no_action)
            }
            FailureReason.CERTIFICATE_TIME -> context.getString(R.string.failure_cert_time)
            FailureReason.ICE_CLOCK -> context.getString(R.string.failure_ice_clock)
            FailureReason.TLS_IDENTITY -> context.getString(R.string.failure_tls_identity)
            FailureReason.TLS_CONNECTION -> context.getString(R.string.failure_tls_connection)
            FailureReason.SIGNALING_ENDED -> context.getString(R.string.failure_signaling_ended)
            FailureReason.HOST_UNREACHABLE -> context.getString(R.string.failure_host_unreachable)
            FailureReason.TIMEOUT_PAIRING -> context.getString(R.string.failure_timeout_pairing)
            FailureReason.TIMEOUT_STAGE -> context.getString(R.string.failure_timeout_stage)
            FailureReason.NATIVE_LOAD -> context.getString(R.string.failure_native_load)
            FailureReason.NETWORK_IO -> context.getString(R.string.failure_network_io)
            FailureReason.SETUP_FAILED -> context.getString(R.string.failure_setup_failed)
        }
        return "$headline\n$detail"
    }

    fun renderStopEnded(context: Context, mode: StreamMode, reason: StopReason, retryAction: String?): String = when (reason) {
        StopReason.USER -> context.getString(R.string.stop_user)
        StopReason.PAUSE -> context.getString(R.string.stop_pause)
        StopReason.FOCUS_TRANSIENT -> context.getString(R.string.stop_focus_transient)
        StopReason.FOCUS_PERMANENT -> context.getString(R.string.stop_focus_permanent)
        StopReason.FOCUS -> if (retryAction != null) context.getString(R.string.stop_focus_action, retryAction)
            else context.getString(R.string.stop_focus_no_action)
        StopReason.OUTPUT -> if (!mode.microphone) context.getString(R.string.stop_output)
            else if (retryAction != null) context.getString(R.string.stop_output_mic_action, retryAction)
            else context.getString(R.string.stop_output_mic_no_action)
        StopReason.SERVICE -> if (!mode.microphone) {
            if (retryAction != null) context.getString(R.string.stop_service_action, retryAction)
            else context.getString(R.string.stop_service_no_action)
        } else {
            if (retryAction != null) context.getString(R.string.stop_service_mic_action, retryAction)
            else context.getString(R.string.stop_service_mic_no_action)
        }
        StopReason.FAILURE -> if (retryAction != null) context.getString(R.string.stop_failure_action, retryAction)
            else context.getString(R.string.stop_failure_no_action)
    }

    fun hostAudioNotice(
        context: Context,
        hostMuted: Boolean,
        hostDeafened: Boolean,
        playbackActive: Boolean,
        microphoneActive: Boolean,
    ): String? {
        val muted = hostMuted && microphoneActive
        val deafened = hostDeafened && playbackActive
        return when {
            muted && deafened -> context.getString(R.string.host_muted_and_deafened)
            muted -> context.getString(R.string.host_muted)
            deafened -> context.getString(R.string.host_deafened)
            else -> null
        }
    }

    fun hostStatusLine(context: Context, current: SessionView, mode: StreamMode, ready: Boolean): String? {
        if (!current.active) return null
        val notice = hostAudioNotice(
            context,
            current.hostMuted,
            current.hostDeafened,
            playbackActive = mode.playback && current.outputEnabled,
            microphoneActive = mode.microphone,
        ) ?: return null
        if (!ready || !mode.playback || current.phase != SessionPhase.PLAYING ||
            !current.outputEnabled || current.outputPaused || !current.hostDeafened) return notice
        return context.getString(R.string.host_deafened_hint, notice)
    }

    fun localizedPlaybackArtist(context: Context, view: SessionView?): String {
        if (view?.playbackResumeIssue != null) return context.getString(R.string.playback_resume_choose_output)
        if (view?.phase == SessionPhase.PLAYING && !view.outputEnabled) return context.getString(R.string.media_desktop_audio_off)
        view?.localizedOutputPauseDetail(context)?.let { return it }
        if (view != null && view.phase == SessionPhase.PLAYING && !view.outputPaused) {
            hostAudioNotice(context, view.hostMuted, view.hostDeafened,
                playbackActive = view.outputEnabled, microphoneActive = false)?.let { return it }
        }
        return context.getString(R.string.media_default_artist)
    }

    fun renderVoiceAudioNotice(context: Context, notice: VoiceAudioNotice): String? = when (notice) {
        is VoiceAudioNotice.Phase -> context.getString(when (notice.phase) {
            SessionPhase.IDLE -> R.string.voice_notice_phase_idle
            SessionPhase.CONNECTING -> R.string.voice_notice_phase_connecting
            SessionPhase.PLAYING -> return null
            SessionPhase.RECOVERING -> R.string.voice_notice_phase_recovering
            SessionPhase.ROUTE_RECOVERING -> R.string.voice_notice_phase_route_recovering
            SessionPhase.PAUSING -> R.string.voice_notice_phase_pausing
            SessionPhase.PAUSED -> R.string.voice_notice_phase_paused
            SessionPhase.INTERRUPTED -> R.string.voice_notice_phase_interrupted
            SessionPhase.SWITCHING -> R.string.voice_notice_phase_switching
            SessionPhase.STOPPING -> R.string.voice_notice_phase_stopping
            SessionPhase.ENDED -> R.string.voice_notice_phase_ended
        })
        VoiceAudioNotice.PlaybackAndMicPaused -> context.getString(R.string.voice_notice_playback_and_mic_paused)
        VoiceAudioNotice.PlaybackPaused -> context.getString(R.string.voice_notice_playback_paused)
        VoiceAudioNotice.MicPaused -> context.getString(R.string.voice_notice_mic_paused)
        is VoiceAudioNotice.Host -> hostAudioNotice(context, notice.muted, notice.deafened,
            playbackActive = true, microphoneActive = true)?.let { context.getString(R.string.voice_notice_host, it) }
    }

    fun renderSavedMessage(context: Context, state: SavedConnectionView): String {
        state.uiMessage?.let { return it.render(context) }
        return when (state.message) {
            "" -> ""
            SavedConnectionView.LOADING_MESSAGE -> context.getString(R.string.saved_loading)
            SavedConnectionView.SAVE_FAILED_PREV_MESSAGE -> context.getString(R.string.saved_save_failed_prev)
            SavedConnectionView.SAVE_FAILED_RETRY_MESSAGE -> context.getString(R.string.saved_save_failed_retry)
            else -> state.message
        }
    }

    fun renderSavedSummary(context: Context, state: SavedConnectionView): String =
        renderSavedMessage(context, state).lineSequence().firstOrNull().orEmpty()
            .ifEmpty { context.getString(R.string.status_not_paired) }

    fun renderDiscoveryMessage(context: Context, view: DiscoveryView): String =
        view.uiMessage?.render(context) ?: view.message

    fun idleFailureTitle(context: Context, detail: String?): String = when (detail) {
        LOCAL_OUTPUT_BUSY, LOCAL_OUTPUT_FAILED -> context.getString(R.string.status_local_audio_test)
        else -> context.getString(R.string.status_connection_attention)
    }

    fun renderIdleMessage(
        context: Context,
        message: String,
        reconnectOffered: Boolean,
        savedState: SavedConnectionView,
    ): String {
        val pairingFailure = savedState.pairingFailure
        if (pairingFailure != null && pairingFailure.detail == message && pairingFailure.uiDetail != null) {
            return pairingFailure.uiDetail.render(context)
        }
        val action = context.getString(if (reconnectOffered) R.string.reconnect else R.string.connect)
        return when (message) {
            EXPIRED_CONNECTION_LINK -> context.getString(R.string.expired_connection_link)
            INVALID_PAIRING_LINK -> context.getString(R.string.invalid_pairing_link)
            PLAYBACK_START_FAILED -> context.getString(R.string.playback_start_failed_action, action)
            LOCAL_OUTPUT_BUSY -> context.getString(R.string.local_output_busy)
            LOCAL_OUTPUT_FAILED -> context.getString(R.string.local_output_failed_detail)
            LOCAL_OUTPUT_STOPPED -> context.getString(R.string.local_output_stopped)
            MicrophonePermissions.DENIED -> context.getString(R.string.perm_mic_denied_guidance_action, action)
            MicrophonePermissions.HEADSET_DENIED -> context.getString(R.string.perm_headset_denied_guidance_action, action)
            MicrophonePermissions.LISTENING_STEP -> context.getString(R.string.perm_listening_step_action, action)
            MicrophonePermissions.INPUT_DENIED -> context.getString(R.string.perm_mic_input_denied)
            OutputPermissions.DENIED -> context.getString(R.string.perm_output_denied)
            VoiceStart.REFUSAL_LOCKED -> context.getString(R.string.voice_unlock_first)
            VoiceStart.REFUSAL_SAVED_CHANGED -> context.getString(R.string.voice_saved_changed)
            VoiceStart.REFUSAL_AUDIO_CHANGED -> context.getString(R.string.voice_audio_settings_changed)
            else -> {
                MicrophoneRouteProblem.entries.firstOrNull { it.detail == message }
                    ?.let { return it.localizedDetail(context) }
                renderMicrophoneRetry(context, message)?.let { return it }
                message
            }
        }
    }

    private fun renderMicrophoneRetry(context: Context, message: String): String? {
        for (retry in MicrophoneRetry.entries) {
            val step = context.getString(when (retry) {
                MicrophoneRetry.REDISCOVER -> R.string.perm_retry_rediscover
                MicrophoneRetry.CLEAR_PASTE -> R.string.perm_retry_clear_paste
            })
            if (message == retry.instruction) return step
            val reasons = listOf(
                MicrophonePermissions.DENIED to R.string.perm_mic_denied_guidance,
                MicrophonePermissions.HEADSET_DENIED to R.string.perm_headset_denied_guidance,
                MicrophonePermissions.LISTENING_STEP to R.string.perm_listening_step,
            )
            for ((reason, resId) in reasons) {
                if (message == "${MicrophonePermissions.guidance(reason)} ${retry.instruction}") {
                    return context.getString(R.string.voice_reply_with_notice, context.getString(resId), step)
                }
            }
        }
        return null
    }

    fun renderDestination(context: Context, current: SessionView): String =
        current.uiDestination?.render(context) ?: current.destination

    fun renderNetworkStatus(context: Context, current: SessionView): String =
        current.uiNetworkStatus?.render(context) ?: current.networkStatus

    fun renderActiveMessage(
        context: Context,
        current: SessionView,
        reconnectOffered: Boolean,
        rediscover: Boolean = false,
        findLabel: String? = null,
        restoredMatch: Boolean? = true,
    ): String? {
        val raw = current.message.takeUnless { it.contains(" snapshot:") } ?: return null
        val confirmation = current.uiConfirmation?.render(context)
        val rawSuffix = if (confirmation == null) raw.substringAfter('\n', "") else ""
        val headline = if (raw.startsWith(PAUSED_MESSAGE)) {
            when {
                rediscover && reconnectOffered && findLabel != null ->
                    context.getString(R.string.session_paused_find, findLabel)
                rediscover -> context.getString(R.string.session_paused_plain)
                restoredMatch == null -> context.getString(R.string.session_paused_plain)
                !restoredMatch -> context.getString(R.string.session_paused_differs)
                current.phase == SessionPhase.PAUSED && current.outputSelection.kind.bluetooth &&
                    OutputPermissions.denial(current.outputSelection.kind) {
                        context.checkSelfPermission(it) == android.content.pm.PackageManager.PERMISSION_GRANTED
                    } != null -> context.getString(R.string.perm_output_denied)
                reconnectOffered -> context.getString(
                    R.string.session_paused_reconnect,
                    context.getString(R.string.reconnect),
                )
                else -> context.getString(R.string.session_paused_play)
            }
        } else {
            current.uiMessage?.render(context) ?: raw.substringBefore('\n')
        }
        val suffix = confirmation ?: rawSuffix
        return if (suffix.isEmpty()) headline else "$headline\n$suffix"
    }

    fun renderEndedStatus(
        context: Context,
        current: SessionView,
        reconnectOffered: Boolean,
        savedRevision: Long? = null,
        findLabel: String? = null,
    ): String {
        if (current.message.contains(" snapshot:")) return context.getString(R.string.stop_user)
        current.failedPlayFindLabel(savedRevision, reconnectOffered, findLabel)?.let {
            return context.getString(R.string.stop_failure_action, it)
        }
        val moved = current.needsDiscovery(savedRevision)
        return when (val ui = current.uiMessage) {
            null -> endedStatus(current, reconnectOffered, savedRevision, findLabel)
            is UiText.Failure -> {
                val retryAction = if (ui.info.reason == FailureReason.PAIRING_KEY_UPDATE) {
                    context.getString(R.string.connect)
                } else {
                    resolveRetryAction(context, ui.defaultIsReconnect, false, current.savedPlayback,
                        reconnectOffered, moved, findLabel)
                }
                formatFailure(context, ui.info, retryAction)
            }
            is UiText.Retryable -> {
                val retryAction = resolveRetryAction(context, ui.defaultIsReconnect, ui.isOutputRetry,
                    current.savedPlayback, reconnectOffered, moved, findLabel)
                if (retryAction != null) {
                    context.getString(ui.withActionRes, *(ui.prefixArgs + retryAction).toTypedArray())
                } else {
                    context.getString(ui.withoutActionRes, *ui.prefixArgs.toTypedArray())
                }
            }
            is UiText.InputRouteStopped -> {
                val retryAction = resolveRetryAction(context, ui.defaultIsReconnect, false, current.savedPlayback,
                    reconnectOffered, moved, findLabel)
                val detailText = ui.detail.render(context)
                when {
                    ui.duplex && retryAction != null ->
                        context.getString(R.string.stream_input_stopped_duplex_action, detailText, retryAction)
                    ui.duplex -> context.getString(R.string.stream_input_stopped_duplex_no_action, detailText)
                    retryAction != null ->
                        context.getString(R.string.stream_input_stopped_mic_action, detailText, retryAction)
                    else -> context.getString(R.string.stream_input_stopped_mic_no_action, detailText)
                }
            }
            is UiText.StopEnded -> {
                val retryAction = resolveRetryAction(context, !ui.mode.microphone, false, current.savedPlayback,
                    reconnectOffered, moved, findLabel)
                renderStopEnded(context, ui.mode, ui.reason, retryAction)
            }
            else -> ui.render(context)
        }
    }
}
