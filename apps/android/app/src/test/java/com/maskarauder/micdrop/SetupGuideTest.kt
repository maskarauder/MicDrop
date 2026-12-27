// SPDX-License-Identifier: MPL-2.0
package com.maskarauder.micdrop

import java.util.Locale
import org.junit.Assert.assertEquals
import org.junit.Test

class SetupGuideTest {
    @Test
    fun selectsSpanishForTheRequestedRegionOnly() {
        for (tag in listOf("es-AR", "es-Latn-AR", "es-AR-u-nu-latn")) {
            assertEquals("es-AR", SetupGuide.language(Locale.forLanguageTag(tag)))
        }
        assertEquals("es-ES", SetupGuide.language(Locale.forLanguageTag("es-ES")))
        for (tag in listOf("es", "es-MX", "es-419", "es-CO", "es-UY")) {
            assertEquals("es-419", SetupGuide.language(Locale.forLanguageTag(tag)))
        }
        assertEquals("en", SetupGuide.language(Locale.forLanguageTag("en-AR")))
    }

    @Test
    fun respectsChineseScriptAndDoesNotInferLanguageFromCountry() {
        val cases = mapOf(
            "zh-Hans" to listOf("zh", "zh-CN", "zh-SG", "zh-Hans-TW", "zh-Hans-HK", "zh-Hans-MO", "yue-CN", "yue-Hans-CN"),
            "zh-Hant" to listOf("zh-TW", "zh-MO", "zh-Hant", "zh-Hant-CN", "zh-Hant-SG", "zh-TW-u-nu-hanidec"),
            "zh-Hant-HK" to listOf("zh-HK", "zh-Hant-HK", "yue", "yue-HK", "yue-Hant-CN", "yue-Hant-HK"),
            "hi" to listOf("hi", "hi-IN", "hi-Latn-IN"),
            "bn" to listOf("bn-IN", "bn-BD"),
            "ta" to listOf("ta-IN", "ta-SG", "ta-LK"),
            "te" to listOf("te-IN"),
            "ko" to listOf("ko", "ko-KR", "ko-US"),
            "en" to listOf("en-IN", "en-HK", "en-KR", "fr-TW"),
        )
        for ((guide, tags) in cases) {
            for (tag in tags) assertEquals(tag, guide, SetupGuide.language(Locale.forLanguageTag(tag)))
        }
    }

    @Test
    fun supportsOtherGuideLanguagesAndFallsBackToEnglish() {
        assertEquals("de", SetupGuide.language(Locale.GERMANY))
        assertEquals("ja", SetupGuide.language(Locale.JAPAN))
        assertEquals("pt-BR", SetupGuide.language(Locale.forLanguageTag("pt-BR")))
        assertEquals("en", SetupGuide.language(Locale.FRENCH))
        assertEquals("en", SetupGuide.language(Locale.ROOT))
    }
}
