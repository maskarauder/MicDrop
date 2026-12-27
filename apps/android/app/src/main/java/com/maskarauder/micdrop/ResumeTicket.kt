package com.maskarauder.micdrop

import java.security.MessageDigest

// A notification carries only a random control ID. The private ticket binds it
// to the exact encrypted saved link, including its token, certificate and expiry.
internal data class ResumeTicket(
    val id: String,
    val digest: String,
    val fast: Boolean,
    val adaptiveJitterHold: Boolean = false,
    val protectDefaultSpeaker: Boolean = false,
) {
    fun matches(link: String): Boolean = digest == fingerprint(link)

    // Update only the existing card. A late route event must not recreate a
    // cleared ticket or replace a different session's resumption metadata.
    fun protectionUpdate(session: SessionLifecycle, protect: Boolean): ResumeTicket? {
        if (id != session.token || protect == protectDefaultSpeaker) return null
        return when (session.view.phase) {
            SessionPhase.PLAYING, SessionPhase.RECOVERING, SessionPhase.ROUTE_RECOVERING, SessionPhase.SWITCHING,
            SessionPhase.PAUSING, SessionPhase.INTERRUPTED, SessionPhase.PAUSED ->
                copy(protectDefaultSpeaker = protect)
            else -> null
        }
    }

    // Restoring a media card never starts playback. Only restore its hold for
    // the matching paused session, and leave explicit output choices alone.
    fun restorePause(session: SessionLifecycle, output: OutputSelection): Boolean {
        session.restorePause(id)
        return protectDefaultSpeaker && !output.explicit &&
            session.view.phase == SessionPhase.PAUSED && session.token == id
    }

    // Reconnect starts a fresh transport, but the app offers it alongside Play on the paused card.
    fun keepsSpeakerProtection(session: SessionLifecycle, text: String, reconnect: Boolean, output: OutputSelection) =
        reconnect && !output.explicit && session.view.phase == SessionPhase.PAUSED && session.token == id && matches(text)

    companion object {
        fun fingerprint(link: String): String = MessageDigest.getInstance("SHA-256")
            .digest(link.trim().toByteArray(Charsets.UTF_8)).joinToString("") { "%02x".format(it) }
    }
}
