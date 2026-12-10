package com.maskarauder.micdrop

internal object CrashText {
    private val LINK_PATTERN = Regex(
        "(?<![A-Za-z0-9])(?:(?:https?|wss?|micdrop)://|(?:turns?|stun):)[^\\s]+",
        RegexOption.IGNORE_CASE,
    )
    private val CONTROL_PATTERN = Regex("[\\p{Cntrl}&&[^\\n\\t]]")
    private val IDENTIFIER_PATTERN = Regex("(?<![A-Za-z0-9_-])[A-Za-z0-9_-]{43,}(?![A-Za-z0-9_-])")
    private const val REDACTION_LOOKAHEAD = 4096

    private fun isIdentifierChar(ch: Char): Boolean =
        ch in 'A'..'Z' || ch in 'a'..'z' || ch in '0'..'9' || ch == '_' || ch == '-'

    private fun sanitize(value: String, limit: Int, redactIdentifiers: Boolean): String {
        val boundedLimit = maxOf(limit, 0)
        val scanLimit = boundedLimit.toLong()
            .coerceAtMost(Int.MAX_VALUE.toLong() - REDACTION_LOOKAHEAD).toInt() + REDACTION_LOOKAHEAD
        var text = value.take(scanLimit)
        if (redactIdentifiers && value.length > scanLimit && isIdentifierChar(value[scanLimit])) {
            val end = text.length
            var start = end
            while (start > 0 && isIdentifierChar(text[start - 1])) start--
            if (end - start in 1..42) text = text.substring(0, start)
        }
        text = text.replace(LINK_PATTERN, "[link excluded]")
        if (redactIdentifiers) {
            text = text.replace(IDENTIFIER_PATTERN, "[long identifier excluded]")
        }
        return text.replace(CONTROL_PATTERN, " ").take(boundedLimit)
    }

    fun symbol(value: String, limit: Int = 512): String = sanitize(value, limit, redactIdentifiers = false)

    fun safe(value: String, limit: Int = 1024): String = sanitize(value, limit, redactIdentifiers = true)

    // Exception messages can contain invitations or URLs. Class names and
    // source locations are sufficient for a Java crash stack and stay bounded.
    fun javaStack(error: Throwable): String = buildString {
        val seen = java.util.Collections.newSetFromMap(java.util.IdentityHashMap<Throwable, Boolean>())
        var cause: Throwable? = error
        repeat(6) {
            val current = cause ?: return@buildString
            if (!seen.add(current)) return@buildString
            appendLine("Exception type: ${current.javaClass.name}")
            current.stackTrace.take(24).forEach { frame -> appendLine("  at ${symbol(frame.toString())}") }
            cause = current.cause
        }
    }
}
