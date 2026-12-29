package com.maskarauder.micdrop

import android.Manifest

internal object MicrophonePermissions {
    const val DENIED = "Microphone permission was denied."
    private const val INPUT_DENIED = "$DENIED Allow microphone access for MicDrop in Settings to change input."

    fun required(kind: MicrophoneKind): List<String> = listOf(Manifest.permission.RECORD_AUDIO) +
        if (kind.bluetooth) listOf(Manifest.permission.BLUETOOTH_CONNECT) else emptyList()

    fun missing(kind: MicrophoneKind, granted: (String) -> Boolean): List<String> = required(kind).filterNot(granted)

    fun denial(kind: MicrophoneKind, granted: (String) -> Boolean): String? = when {
        !granted(Manifest.permission.RECORD_AUDIO) -> DENIED
        kind.bluetooth && !granted(Manifest.permission.BLUETOOTH_CONNECT) ->
            MicrophoneRouteProblem.BLUETOOTH_PERMISSION.detail
        else -> null // Notification permission is optional and does not authorize capture.
    }

    // Switching inputs on a live session is not a new connection.
    fun inputDenial(kind: MicrophoneKind, granted: (String) -> Boolean): String? =
        when (val reason = denial(kind, granted)) {
            DENIED -> INPUT_DENIED
            else -> reason
        }

    // Recheck on a settings change or a return from Android Settings. Clearing
    // a resolved notice never changes the saved choices or retries capture.
    fun idleMessage(message: String?, options: AudioPreferences, granted: (String) -> Boolean): String? = when {
        message == DENIED && !options.microphoneEnabled -> null
        (message == DENIED || message == INPUT_DENIED) && granted(Manifest.permission.RECORD_AUDIO) -> null
        else -> message
    }
}
