package com.maskarauder.micdrop

import android.Manifest

internal object OutputPermissions {
    internal const val DENIED = "Allow Nearby devices permission to identify and restore your selected Bluetooth output. Android media output still works without it."

    fun required(kind: OutputKind): List<String> =
        if (kind.bluetooth) listOf(Manifest.permission.BLUETOOTH_CONNECT, Manifest.permission.BLUETOOTH_SCAN) else emptyList()
    fun missing(kind: OutputKind, granted: (String) -> Boolean): List<String> = required(kind).filterNot(granted)
    fun denial(kind: OutputKind, granted: (String) -> Boolean): String? =
        if (missing(kind, granted).isEmpty()) null else DENIED

    // A port or paired-device lookup can outlast Nearby devices permission.
    fun <T : Any> whileGranted(kind: OutputKind, granted: (String) -> Boolean, lookup: () -> T?): T? {
        if (denial(kind, granted) != null) return null
        return lookup()?.takeIf { denial(kind, granted) == null }
    }

    // A failed refresh can also mean that permission was revoked during
    // the lookup. Keep the reason for Resume without retrying a failed read.
    class Unavailable(val denial: String? = null) : IllegalStateException("Output selection unavailable")

    fun requireOutput(selection: OutputSelection, saved: AudioPreferences, granted: (String) -> Boolean,
        refresh: (OutputSelection) -> OutputSelection?): OutputSelection {
        if (saved.needsOutputSelection(selection)) throw Unavailable()
        denial(selection.kind, granted)?.let { throw Unavailable(it) }
        val result = refresh(selection)
        denial(selection.kind, granted)?.let { throw Unavailable(it) }
        return result ?: throw Unavailable()
    }

    // A rejected picker choice might not be the selected output. All Bluetooth
    // media profiles require both permissions, including after a Settings visit.
    fun denialResolved(message: String?, granted: (String) -> Boolean): Boolean =
        message == DENIED && missing(OutputKind.BLUETOOTH, granted).isEmpty()
}

// A visible output choice/Connect may wait for consent, but cannot apply to a
// different service generation. Stop/backgrounding also clears the pending UI
// action. Playback-only permission actions never authorize microphone capture.
internal data class OutputPermissionScope(val mode: StreamMode?, val generation: String?) {
    fun matches(current: OutputPermissionScope) = this == current

    // Declining an optional picker choice leaves the original output and connection
    // target unchanged. Use a headset notice alone if the card still has a start step.
    fun denialMessage(denial: String, pickerOnly: Boolean, message: String?, retry: MicrophoneRetry?): String? =
        if (mode == null && pickerOnly && MicrophonePermissions.afterDeviceChoice(message, retry) != null) null
        else denial
}

// Hold the original directions and PC revision across pairing and both
// permission prompts. Never keep the link, an Activity or a device identity.
internal class ConnectionConsent(revision: Long, shown: AudioPreferences, voice: VoiceStart? = null,
    val discoveryRevision: Long? = null) {
    private val expected = voice ?: VoiceStart(revision, shown)
    private val fromVoice = voice != null

    fun refusal(revision: Long, current: AudioPreferences, locked: Boolean): String? =
        expected.refusal(revision, current, fromVoice && locked)
}
