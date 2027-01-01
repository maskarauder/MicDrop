package com.maskarauder.micdrop

import java.io.IOException
import java.net.ConnectException
import java.net.NoRouteToHostException
import java.net.SocketTimeoutException
import java.security.cert.CertificateExpiredException
import java.security.cert.CertificateNotYetValidException
import java.util.concurrent.TimeoutException
import javax.net.ssl.SSLException

internal enum class ConnectionStage(val label: String) {
    WAITING("Waiting for the previous session to stop"),
    PAIRING("Connecting securely to computer"),
    AUDIO("Initializing Android audio"),
    CODEC("Selecting Opus"),
    OFFER("Applying the computer offer"),
    ANSWER("Creating the stereo answer"),
    ROUTES("Gathering local network routes"),
    SUBMITTING("Sending the answer to computer"),
    PLAYBACK("Receiving audio"),
    INPUT_ROUTE("Selecting microphone input"),
    MICROPHONE("Sending phone microphone")
}

internal class HttpFailure(val status: Int) : IOException()
// The server's STUN / TURN configuration with nothing wrong except an expiry outside the window this phone's
// clock accepts. It replaces a failed require(), so it stays an IllegalArgumentException: not retried, and
// session_exception to the computer. Only describe() tells it apart.
internal class IceClockFailure : IllegalArgumentException()
internal class PairingKeyUpgradeRequired : java.security.GeneralSecurityException()
// These error types stay platform-independent with the shared failure mapper,
// which is also compiled by the isolated pairing contract APK.
internal enum class MicrophoneRouteProblem(val detail: String) {
    BLUETOOTH_PERMISSION("Allow Nearby devices permission for MicDrop to identify and recover your selected headset. You can still use the phone or a wired microphone without it."),
    UNAVAILABLE("The selected microphone is unavailable. Tap Microphone input, choose a connected input and start again."),
    IN_USE("Android is already in a call or communication mode. End that session before selecting a Bluetooth microphone."),
    UNVERIFIED("Android could not verify the selected microphone route. Check the headset connection, choose an available input and start again."),
    LE_STEREO_UNAVAILABLE("Android could not provide verified stereo output on the selected LE Audio headset. Turn off LE Audio stereo playback to try mono compatibility, or choose the phone microphone for media playback.")
}
internal class MicrophoneRouteException(val problem: MicrophoneRouteProblem) : Exception()

internal enum class FailureLabel { STAGE, CONNECTION_CONTROL, SECURE_SIGNALING }

internal enum class FailureReason {
    SIGNALING_UNAVAILABLE,
    MICROPHONE_ROUTE,
    PAIRING_KEY_UPDATE,
    HTTP_401,
    HTTP_403,
    ENDED_LINK,
    BUSY_SESSION,
    HTTP_400,
    HTTP_BUSY,
    HTTP_OTHER,
    CERTIFICATE_TIME,
    ICE_CLOCK,
    TLS_IDENTITY,
    TLS_CONNECTION,
    SIGNALING_ENDED,
    HOST_UNREACHABLE,
    TIMEOUT_PAIRING,
    TIMEOUT_STAGE,
    NATIVE_LOAD,
    NETWORK_IO,
    SETUP_FAILED,
}

internal data class FailureInfo(
    val stage: ConnectionStage,
    val label: FailureLabel,
    val code: String,
    val reason: FailureReason,
    val micProblem: MicrophoneRouteProblem? = null,
)

internal object ConnectionFailure {
    fun retryableStatus(error: Throwable, establishedSession: Boolean = false): Boolean {
        val causes = generateSequence(error) { it.cause }.take(8).toList()
        if (causes.any { it is OfferFallbackRequired || it is InterruptedException }) return false
        if (causes.any { it is SSLException || it is java.security.cert.CertificateException }) return false
        val http = causes.filterIsInstance<HttpFailure>().firstOrNull()
        if (http != null) return http.status in listOf(429, 500, 502, 503, 504)
        // Exhausting both routes ends initial setup. An established session may
        // retry its idempotent control operations within its original deadline,
        // even before Android publishes a default-network change.
        if (causes.any { it is SignalingRoutesUnavailable }) return establishedSession
        return causes.any { it is IOException }
    }

    private fun endedLink(action: String?) = "The session or link has ended. " +
        if (action == null) "If the link has expired, reopen the desktop app and paste a new link."
        else "Use $action if the link is still valid; otherwise reopen the desktop app and paste a new link."

    private fun busySession(action: String?) =
        "This phone may still have an active session, or the computer has reached its 4-phone limit. " +
            "Stop a session or wait for the previous setup to finish" + if (action == null) "." else ", then tap $action."

    // Only shorten our own generated instructions. The report keeps the original text.
    fun recoveryWithoutRetry(detail: String, action: String): String? = when (detail) {
        endedLink(action) -> endedLink(null)
        busySession(action) -> busySession(null)
        else -> null
    }

    fun classify(stage: ConnectionStage, error: Throwable): FailureInfo {
        // Inspect types only. Exception messages may contain URLs, SDP, or
        // credentials, so neither the UI nor logcat receives those messages.
        val causes = generateSequence(error) { it.cause }.take(8).toList()
        val http = causes.filterIsInstance<HttpFailure>().firstOrNull()
        val tls = causes.filterIsInstance<SignalingTlsFailure>().firstOrNull()
        val label = if (causes.any { it is SignalingRoutesUnavailable }) FailureLabel.CONNECTION_CONTROL
            else if (tls != null || causes.any { it is SSLException || it is SignalingStreamEnded }) FailureLabel.SECURE_SIGNALING
            else FailureLabel.STAGE
        return when {
            causes.any { it is SignalingRoutesUnavailable } ->
                FailureInfo(stage, label, "SIGNALING_UNAVAILABLE", FailureReason.SIGNALING_UNAVAILABLE)
            causes.any { it is MicrophoneRouteException } ->
                FailureInfo(stage, label, "MICROPHONE_ROUTE", FailureReason.MICROPHONE_ROUTE,
                    causes.filterIsInstance<MicrophoneRouteException>().first().problem)
            stage == ConnectionStage.INPUT_ROUTE ->
                FailureInfo(stage, label, "MICROPHONE_ROUTE", FailureReason.MICROPHONE_ROUTE, MicrophoneRouteProblem.UNVERIFIED)
            causes.any { it is PairingKeyUpgradeRequired } || tls?.problem == TlsProblem.KEY_UPDATE ->
                FailureInfo(stage, label, "PAIRING_KEY_UPDATE", FailureReason.PAIRING_KEY_UPDATE)
            http != null -> {
                val reason = when (http.status) {
                    401 -> FailureReason.HTTP_401
                    403 -> FailureReason.HTTP_403
                    409, 410 -> FailureReason.ENDED_LINK
                    423 -> FailureReason.BUSY_SESSION
                    400 -> FailureReason.HTTP_400
                    429, 503 -> FailureReason.HTTP_BUSY
                    else -> FailureReason.HTTP_OTHER
                }
                FailureInfo(stage, label, "HTTP_${http.status}", reason)
            }
            causes.any { it is CertificateExpiredException || it is CertificateNotYetValidException } || tls?.problem == TlsProblem.CERTIFICATE_TIME ->
                FailureInfo(stage, label, "CERTIFICATE_TIME", FailureReason.CERTIFICATE_TIME)
            causes.any { it is IceClockFailure } ->
                FailureInfo(stage, label, "ICE_CONFIGURATION_CLOCK", FailureReason.ICE_CLOCK)
            tls?.problem == TlsProblem.IDENTITY || causes.any { it is java.security.cert.CertificateException || it is javax.net.ssl.SSLPeerUnverifiedException } ->
                FailureInfo(stage, label, "TLS_IDENTITY", FailureReason.TLS_IDENTITY)
            causes.any { it is SSLException } ->
                FailureInfo(stage, label, "TLS_CONNECTION", FailureReason.TLS_CONNECTION)
            causes.any { it is SignalingStreamEnded } ->
                FailureInfo(stage, label, "NETWORK_IO", FailureReason.SIGNALING_ENDED)
            causes.any { it is ConnectException || it is NoRouteToHostException } ->
                FailureInfo(stage, label, "HOST_UNREACHABLE", FailureReason.HOST_UNREACHABLE)
            causes.any { it is SocketTimeoutException || it is TimeoutException } ->
                FailureInfo(stage, label, "TIMEOUT", if (stage == ConnectionStage.PAIRING) FailureReason.TIMEOUT_PAIRING else FailureReason.TIMEOUT_STAGE)
            causes.any { it is LinkageError } ->
                FailureInfo(stage, label, "NATIVE_LOAD", FailureReason.NATIVE_LOAD)
            causes.any { it is IOException } ->
                FailureInfo(stage, label, "NETWORK_IO", FailureReason.NETWORK_IO)
            else -> FailureInfo(stage, label, "SETUP_FAILED", FailureReason.SETUP_FAILED)
        }
    }

    fun describe(stage: ConnectionStage, error: Throwable, reconnectAction: String = "Reconnect"): String {
        val info = classify(stage, error)
        val detail = when (info.reason) {
            FailureReason.SIGNALING_UNAVAILABLE ->
                "The control request could not complete through rendezvous or direct LAN. Copy the session report, then tap $reconnectAction."
            FailureReason.MICROPHONE_ROUTE -> (info.micProblem ?: MicrophoneRouteProblem.UNVERIFIED).detail
            FailureReason.PAIRING_KEY_UPDATE ->
                "This phone identity was created by an older build without TLS signing support. Tap Forget saved connection, then paste a new pairing invitation from the desktop app and tap Connect."
            FailureReason.HTTP_401 -> "The connection link was rejected. Paste a new invitation from the running desktop app."
            FailureReason.HTTP_403 -> "This phone is not approved on your computer, or its pairing was revoked. In the desktop app, open Phones → Pair a phone and pair again."
            FailureReason.ENDED_LINK -> endedLink(reconnectAction)
            FailureReason.BUSY_SESSION -> busySession(reconnectAction)
            FailureReason.HTTP_400 -> "Your computer rejected a connection request. Copy the session report and check that both apps are up to date."
            FailureReason.HTTP_BUSY -> "Your computer is busy. Wait briefly, then try connecting again."
            FailureReason.HTTP_OTHER -> "Your computer could not complete this request. Check the desktop app, then try $reconnectAction."
            FailureReason.CERTIFICATE_TIME -> "A secure connection certificate is outside its validity period. Check device clocks and the server certificate, then try connecting again."
            FailureReason.ICE_CLOCK -> "The STUN / TURN configuration from the rendezvous server is outside the time window this phone accepts. Check the date and time on this phone and on the server, then try connecting again."
            FailureReason.TLS_IDENTITY -> "The secure connection identity could not be verified. Check the saved connection and server certificate before trying again."
            FailureReason.TLS_CONNECTION -> "The secure signaling connection failed. Copy the last stream report for details, then try reconnecting."
            FailureReason.SIGNALING_ENDED -> "The secure signaling connection was interrupted. Check network access and try reconnecting."
            FailureReason.HOST_UNREACHABLE -> "Cannot reach your computer. Check the displayed IP, the running desktop app, Wi-Fi, and your firewall rules."
            FailureReason.TIMEOUT_PAIRING -> "Your computer did not respond in time. Check its IP, Wi-Fi/client isolation, and firewall, then try connecting again."
            FailureReason.TIMEOUT_STAGE -> "This connection stage timed out. Check the desktop app and try connecting again."
            FailureReason.NATIVE_LOAD -> "The native audio library could not load. Reinstall the latest Android arm64 APK."
            FailureReason.NETWORK_IO -> "The network connection stopped. Check the desktop app and network access, then try connecting again."
            FailureReason.SETUP_FAILED -> "Audio connection setup failed. Report this stage and code, and the desktop app status, without the invitation."
        }
        val label = when (info.label) {
            FailureLabel.CONNECTION_CONTROL -> "Connection control"
            FailureLabel.SECURE_SIGNALING -> "Secure signaling"
            FailureLabel.STAGE -> info.stage.label
        }
        return "$label failed [${info.code}].\n$detail"
    }
}
