package com.maskarauder.micdrop

// Only a visible activity can select a microphone mode. Media resumption keeps
// the default playback mode, and a fresh offer must confirm the exact direction.
internal enum class StreamMode(val microphone: Boolean, val playback: Boolean, val direction: String) {
    PLAYBACK(false, true, "desktop_playback"),
    MICROPHONE(true, false, "phone_microphone"),
    DUPLEX(true, true, "duplex");

    // Phone/wired/USB microphone capture is independent of media playback.
    // A Bluetooth microphone instead owns a coupled communication route.
    fun usesMediaOutput(input: MicrophoneKind): Boolean = playback && (!microphone || !input.bluetooth)

    val reconnectAction: String get() = when (this) {
        PLAYBACK -> "Reconnect"
        MICROPHONE, DUPLEX -> "Connect"
    }

    fun endedMessage(reason: StopReason): String {
        if (!microphone) return reason.message
        val detail = when (reason) {
            StopReason.FOCUS -> "Stopped after audio focus changed."
            StopReason.OUTPUT -> "Stopped because the audio output was disconnected. Choose an output."
            StopReason.SERVICE -> "Microphone service stopped."
            StopReason.FAILURE -> "Connection ended."
            else -> return reason.message
        }
        return "$detail Tap $reconnectAction when ready."
    }

    // Only an /offer rejection warrants setup advice. A /microphone 409 can be a temporary recovery hold.
    fun offerFailure(status: Int): OfferFailure? = when {
        this == DUPLEX && status == 400 -> OfferFailure(
            "The computer rejected listening and talking together. Check that both apps are up to date. To listen only, turn off Send microphone and reconnect.",
            SessionFailure.MODE_NOT_CONFIRMED,
            R.string.stream_offer_duplex_rejected,
        )
        microphone && status == 409 -> OfferFailure(
            "The computer can't receive your mic. To listen only, turn on Play desktop audio, turn off Send microphone and reconnect. For voice, choose a virtual cable under Audio → Phone microphone destination while the host is stopped. Save and start the host.",
            SessionFailure.HOST_MICROPHONE_GATE,
            R.string.stream_offer_mic_gate,
        )
        else -> null
    }

    data class OfferFailure(val message: String, val code: SessionFailure, val uiResId: Int = 0)

    companion object {
        const val MODE_NOT_CONFIRMED_MESSAGE =
            "The computer didn't confirm the selected audio mode. Check that both apps are up to date, then reconnect."

        fun microphoneControlFailure(status: Int): String? = when (status) {
            410 -> "The computer ended the session. Check that the host is running, then reconnect."
            500 -> "The computer couldn't apply the microphone change. Check the virtual cable under Audio → Phone microphone destination before reconnecting."
            else -> null
        }

        fun microphoneControlFailureUiRes(status: Int): Int? = when (status) {
            410 -> R.string.stream_mic_control_ended
            500 -> R.string.stream_mic_control_failed
            else -> null
        }
    }

    fun offerFields(version: Int): Map<String, Int> {
        require(!microphone || version == 3)
        return linkedMapOf("version" to version).apply {
            if (microphone) put("microphone_return_version", 1)
            if (this@StreamMode == DUPLEX) put("duplex_version", 1)
        }
    }

    fun acceptsOffer(microphoneVersion: Int, duplexVersion: Int, actualDirection: String): Boolean = when (this) {
        PLAYBACK -> microphoneVersion == 0 && duplexVersion == 0 && actualDirection in listOf("", direction)
        MICROPHONE -> microphoneVersion == 1 && duplexVersion == 0 && actualDirection == direction
        DUPLEX -> microphoneVersion == 1 && duplexVersion == 1 && actualDirection == direction
    }
}
