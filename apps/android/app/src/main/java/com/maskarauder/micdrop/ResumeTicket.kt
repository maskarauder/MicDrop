package com.maskarauder.micdrop

import java.security.MessageDigest

// A notification carries only a random control ID. The private ticket binds it
// to the exact encrypted saved link, including its token, certificate and expiry.
internal data class ResumeTicket(
    val id: String,
    val digest: String,
    val fast: Boolean,
    val adaptiveJitterHold: Boolean = false,
) {
    fun matches(link: String): Boolean = digest == fingerprint(link)

    // Reconnect starts a fresh transport, but the app offers it alongside Play on the paused card.
    fun keepsSpeakerProtection(session: SessionLifecycle, text: String, reconnect: Boolean, output: OutputSelection) =
        reconnect && !output.explicit && session.view.phase == SessionPhase.PAUSED && session.token == id && matches(text)

    companion object {
        fun fingerprint(link: String): String = MessageDigest.getInstance("SHA-256")
            .digest(link.trim().toByteArray(Charsets.UTF_8)).joinToString("") { "%02x".format(it) }
    }
}
