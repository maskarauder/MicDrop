package com.maskarauder.micdrop

import org.junit.Assert.*
import org.junit.Test

class CrashTextTest {
    @Test fun javaStackKeepsTypesAndLocationsWithoutExceptionMessages() {
        val error = IllegalStateException("micdrop://private-invitation", IllegalArgumentException("private-token"))
        error.stackTrace = arrayOf(StackTraceElement("SyntheticSession", "stop", "SyntheticSession.kt", 12))
        val report = CrashText.javaStack(error)
        assertTrue(report.contains("java.lang.IllegalStateException"))
        assertTrue(report.contains("java.lang.IllegalArgumentException"))
        assertTrue(report.contains("SyntheticSession.kt:12"))
        assertFalse(report.contains("private-invitation")); assertFalse(report.contains("private-token"))
    }

    @Test fun outputIsBoundedAndLinksLongIdentifiersAndControlCharactersAreExcluded() {
        val value = "micdrop://pair/synthetic " + "a".repeat(64) + "\u0001" + "remaining".repeat(1000)
        val safe = CrashText.safe(value, 256)
        assertFalse(safe.contains("micdrop://")); assertFalse(safe.contains("a".repeat(64)))
        assertFalse(safe.contains('\u0001')); assertTrue(safe.length < 300)
    }

    @Test fun redactsHyphenBoundedSecretsTruncationStraddlersAndAdditionalSchemes() {
        val leadingHyphen = "-" + "a".repeat(42)
        val trailingHyphen = "b".repeat(42) + "-"
        val bothHyphens = "-" + "c".repeat(41) + "-"
        for (secret in listOf(leadingHyphen, trailingHyphen, bothHyphens)) {
            val safe = CrashText.safe("token=$secret end", 256)
            assertEquals("token=[long identifier excluded] end", safe)
        }
        val straddler = "x".repeat(40) + " " + "s".repeat(43) + " tail"
        val truncated = CrashText.safe(straddler, 60)
        assertFalse(truncated.contains("s".repeat(10)))
        assertTrue(truncated.contains("[long identifier excluded]"))
        val links = CrashText.safe(
            "wss://relay.example/v1/tunnel ws://10.0.0.1:8080 turns:turn.example:443 turn:1.2.3.4:3478 stun:stun.example:3478 return:kept",
            512,
        )
        assertFalse(links.contains("relay.example"))
        assertFalse(links.contains("10.0.0.1"))
        assertFalse(links.contains("turn.example"))
        assertFalse(links.contains("1.2.3.4"))
        assertFalse(links.contains("stun.example"))
        assertTrue(links.contains("return:kept"))
    }
}
