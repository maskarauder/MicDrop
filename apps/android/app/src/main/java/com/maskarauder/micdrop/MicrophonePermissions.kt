package com.maskarauder.micdrop

import android.Manifest

// Keep only the next step, never the link or a grant. Discovery does not update
// the saved address until a successful connection. Voice Connect uses the saved computer.
internal enum class MicrophoneRetry(val instruction: String) {
    REDISCOVER("In Connection setup, tap Find computer on Wi-Fi and select your computer again."),
    CLEAR_PASTE("To use your saved computer, clear the pasted link, then tap Reconnect.");

    companion object {
        fun forTarget(requested: String, entered: String, saved: String?): MicrophoneRetry? = when {
            requested == entered.trim() || saved == null -> null
            requested != saved -> REDISCOVER
            entered.isNotBlank() -> CLEAR_PASTE
            else -> null
        }
    }

    // Never overwrite a newer warning merely because it ends with the same next step.
    fun owns(message: String?) = message == instruction || message == withReason(MicrophonePermissions.DENIED) ||
        message == withReason(MicrophonePermissions.HEADSET_DENIED) || message == withReason(MicrophonePermissions.LISTENING_STEP)

    private fun withReason(reason: String) = "${MicrophonePermissions.guidance(reason)} $instruction"

    fun guidance(options: AudioPreferences, granted: (String) -> Boolean): String {
        val reason = MicrophonePermissions.idleMessage(MicrophonePermissions.DENIED, options, granted = granted)
        return reason?.let(::withReason) ?: instruction
    }
}

// Both the result notice and the input change belong to the original session.
internal data class PendingInputChoice(val generation: String, val selection: MicrophoneSelection,
    val originalOutput: OutputSelection, val outputRemoved: Boolean = false) {
    fun matches(current: String?) = generation == current

    fun denial(mode: StreamMode, output: OutputKind, granted: (String) -> Boolean): String? =
        MicrophonePermissions.inputDenial(selection.kind, granted)
            ?: if (mode.usesMediaOutput(selection.kind)) OutputPermissions.denial(output, granted) else null
}

internal object MicrophonePermissions {
    const val DENIED = "Microphone permission was denied."
    const val HEADSET_DENIED = "Nearby devices access is needed for the selected headset microphone."
    const val LISTENING_STEP = "Both audio options are off. To listen, turn on Play desktop audio."
    internal const val INPUT_DENIED = "$DENIED Allow microphone access for MicDrop in Settings to change input."

    fun guidance(message: String): String = when (message) {
        LISTENING_STEP -> message
        HEADSET_DENIED -> "$message Allow it for MicDrop in Settings or choose the phone microphone."
        else -> "$message To listen only, turn on Play desktop audio, then turn off Send microphone. " +
            "To talk, allow microphone access for MicDrop in Settings."
    }

    fun required(kind: MicrophoneKind): List<String> = listOf(Manifest.permission.RECORD_AUDIO) +
        if (kind.bluetooth) listOf(Manifest.permission.BLUETOOTH_CONNECT) else emptyList()

    fun missing(kind: MicrophoneKind, granted: (String) -> Boolean): List<String> = required(kind).filterNot(granted)

    enum class Prompt(val title: String, val body: String) {
        MICROPHONE("Microphone permission", "Allow microphone access to continue, or Stop to cancel."),
        HEADSET("Nearby devices permission", "Allow Nearby devices access for the selected headset, or Stop to cancel."),
        BOTH("Microphone and Nearby devices", "Allow microphone and Nearby devices access, or Stop to cancel."),
        READY("Connecting", "Preparing the microphone. Tap Stop to cancel.")
    }

    fun prompt(kind: MicrophoneKind, granted: (String) -> Boolean): Prompt {
        val needed = missing(kind, granted)
        return when {
            needed.isEmpty() -> Prompt.READY
            needed.size == 2 -> Prompt.BOTH
            Manifest.permission.BLUETOOTH_CONNECT in needed -> Prompt.HEADSET
            else -> Prompt.MICROPHONE
        }
    }

    fun denial(kind: MicrophoneKind, granted: (String) -> Boolean): String? = when {
        !granted(Manifest.permission.RECORD_AUDIO) -> DENIED
        kind.bluetooth && !granted(Manifest.permission.BLUETOOTH_CONNECT) ->
            MicrophoneRouteProblem.BLUETOOTH_PERMISSION.detail
        else -> null // Notification permission is optional and does not authorize capture.
    }

    // Only a failed start can offer Connect again. Live input changes and
    // route failures use the generic headset notice without a retry action.
    fun startDenial(kind: MicrophoneKind, granted: (String) -> Boolean): String? =
        when (val reason = denial(kind, granted)) {
            MicrophoneRouteProblem.BLUETOOTH_PERMISSION.detail -> HEADSET_DENIED
            else -> reason
        }

    // Switching inputs on a live session is not a new connection.
    fun inputDenial(kind: MicrophoneKind, granted: (String) -> Boolean): String? =
        when (val reason = denial(kind, granted)) {
            DENIED -> INPUT_DENIED
            else -> reason
        }

    fun isStartGuidance(message: String?): Boolean =
        message == DENIED || message == HEADSET_DENIED || message == LISTENING_STEP

    // A device choice can resolve a route warning. Keep permission and target
    // guidance for the next render to recheck against the new device and grants.
    fun afterDeviceChoice(message: String?, retry: MicrophoneRetry?): String? =
        message?.takeIf { isStartGuidance(it) || retry?.owns(it) == true }

    // Recheck on a settings change or a return from Android Settings. Clearing
    // a resolved notice never changes the saved choices or retries capture.
    fun idleMessage(
        message: String?, options: AudioPreferences, hasTarget: Boolean = true, granted: (String) -> Boolean,
    ): String? = when {
        message == INPUT_DENIED -> message.takeUnless { granted(Manifest.permission.RECORD_AUDIO) }
        !isStartGuidance(message) -> message
        !hasTarget -> null
        options.microphoneEnabled -> startDenial(options.preferredInputKind ?: MicrophoneKind.BUILT_IN, granted)
        !options.outputEnabled -> LISTENING_STEP
        else -> null
    }
}
