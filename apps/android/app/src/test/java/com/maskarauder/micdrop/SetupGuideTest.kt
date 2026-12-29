// SPDX-License-Identifier: MPL-2.0
package com.maskarauder.micdrop

import java.util.Locale
import org.junit.Assert.assertEquals
import org.junit.Test

class SetupGuideTest {
    private val available = setOf("en", "es-AR", "es-ES", "es-419", "zh-Hans", "zh-Hant-HK", "ko", "hi", "ta")

    private fun resolve(vararg tags: String, choice: String? = null) =
        SetupGuide.selectedLanguage(choice, tags.map { Locale.forLanguageTag(it) }, available)

    @Test
    fun checksSupportedGuidesInPhoneOrderIncludingAnExplicitEnglishPreference() {
        assertEquals("ko", resolve("fr-FR", "ko-KR", "en-US"))
        assertEquals("es-AR", resolve("fr-FR", "es-AR", "es-ES"))
        assertEquals("hi", resolve("ur-PK", "hi-IN", "en-IN"))
        assertEquals("zh-Hant-HK", resolve("fr-FR", "zh-Hant-HK", "en-HK"))
        assertEquals("zh-Hans", resolve("fr-FR", "zh-Hans-HK", "zh-Hant-HK"))
        assertEquals("en", resolve("en-IN", "hi-IN"))
        assertEquals("en", resolve("fr-TW", "en-US", "ko-KR"))
        assertEquals("en", resolve("fr-FR", "it-IT"))
        assertEquals("en", resolve())
    }

    @Test
    fun keepsExplicitGuideAndIgnoresUnavailableChoices() {
        assertEquals("es-AR", resolve("en-US", "ko-KR", choice = "es-AR"))
        assertEquals("hi", resolve("fr-FR", "hi-IN", choice = "removed"))
        assertEquals("ta", resolve("ja-JP", "ta-SG", choice = ""))
    }

    @Test
    fun automaticRowNamesThePhoneLanguageEvenWhileReadingAnotherGuide() {
        fun guide(id: String, name: String, automatic: String) =
            SetupGuide(id, name, "", automatic, "", "", "", "", "")
        val english = guide("en", "English", "Use phone language")
        val argentina = guide("es-AR", "Español (Argentina)", "Usar el idioma del celu")
        val arabic = guide("ar", "العربية", "استخدام لغة الهاتف")
        val guides = listOf(english, argentina, arabic).associateBy { it.id }
        fun label(current: SetupGuide, vararg tags: String) =
            current.automaticLabel(tags.map { Locale.forLanguageTag(it) }, guides) { phone, action -> "${phone.name}\n$action" }

        assertEquals("Español (Argentina)\nUse phone language", label(english, "fi-FI", "es-AR", "en-US"))
        assertEquals("العربية\nUsar el idioma del celu", label(argentina, "ar-EG"))
        assertEquals("English\nاستخدام لغة الهاتف", label(arabic, "en-GB", "es-AR"))
        assertEquals("English\nUsar el idioma del celu", label(argentina, "fi-FI"))
    }

    @Test
    fun selectsRegionalVariantsAndLegacyIndonesianOnOlderPhones() {
        val cases = mapOf(
            "fr" to listOf("fr-FR", "fr-CA", "fr-TW", "fr-Latn-CH"),
            "it" to listOf("it-IT", "it-CH"),
            "nl" to listOf("nl-NL", "nl-BE"),
            "pl" to listOf("pl-PL", "pl-GB"),
            "ru" to listOf("ru-RU", "ru-KZ"),
            "tr" to listOf("tr-TR", "tr-CY"),
            "vi" to listOf("vi-VN", "vi-US"),
            "id" to listOf("id-ID", "in-ID", "id", "in"),
        )
        val packaged = available + cases.keys
        for ((id, tags) in cases) {
            for (tag in tags) {
                val preferred = listOf(Locale.forLanguageTag(tag), Locale.KOREA)
                assertEquals(tag, id, SetupGuide.selectedLanguage(null, preferred, packaged))
                assertEquals(tag, "es-AR", SetupGuide.selectedLanguage("es-AR", preferred, packaged))
                assertEquals(tag, "ko", SetupGuide.selectedLanguage(null, preferred, packaged - id))
            }
        }
    }

    @Test
    fun respectsPortugueseRegionAndNewGuidePreferences() {
        val cases = mapOf(
            "pt-PT" to listOf("pt-PT", "pt-Latn-PT", "pt-PT-u-nu-latn"),
            "pt-BR" to listOf("pt", "pt-BR", "pt-AO", "pt-MZ"),
            "uk" to listOf("uk", "uk-UA", "uk-PL"),
            "th" to listOf("th", "th-TH", "th-TH-u-nu-thai"),
            "ms" to listOf("ms", "ms-MY", "ms-SG", "ms-BN"),
            "mr" to listOf("mr", "mr-IN", "mr-Deva-IN"),
            "gu" to listOf("gu", "gu-IN", "gu-GB"),
            "kn" to listOf("kn", "kn-IN", "kn-Knda-IN"),
            "ml" to listOf("ml", "ml-IN", "ml-AE"),
            "ar" to listOf("ar", "ar-SA", "ar-EG", "ar-MA", "ar-AE-u-nu-latn"),
            "he" to listOf("he", "he-IL", "iw", "iw-IL", "he-US"),
            "ro" to listOf("ro", "ro-RO", "ro-MD"),
            "cs" to listOf("cs", "cs-CZ"),
            "el" to listOf("el", "el-GR", "el-CY"),
            "hu" to listOf("hu", "hu-HU"),
            "sv" to listOf("sv", "sv-FI", "sv-SE"),
            "da" to listOf("da", "da-DK"),
        )
        val packaged = available + cases.keys
        for ((id, tags) in cases) {
            for (tag in tags) {
                val preferred = listOf(Locale.forLanguageTag("fi-FI"), Locale.forLanguageTag(tag), Locale.US)
                assertEquals(tag, id, SetupGuide.selectedLanguage(null, preferred, packaged))
                assertEquals(tag, "es-AR", SetupGuide.selectedLanguage("es-AR", preferred, packaged))
                assertEquals(tag, "en", SetupGuide.selectedLanguage("", preferred, packaged - id))
            }
        }
        val portugal = Locale.forLanguageTag("pt-PT")
        val brazil = Locale.forLanguageTag("pt-BR")
        assertEquals("pt-BR", SetupGuide.selectedLanguage("pt-BR", listOf(portugal), packaged))
        assertEquals("pt-PT", SetupGuide.selectedLanguage("pt-PT", listOf(brazil), packaged))
        assertEquals("en", SetupGuide.selectedLanguage(null, listOf(Locale.forLanguageTag("en-PT"), portugal), packaged))
    }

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
            "en" to listOf("en-IN", "en-HK", "en-KR"),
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
        assertEquals("en", resolve("fr-TW"))
        assertEquals("en", resolve("fr-FR"))
        assertEquals("en", SetupGuide.selectedLanguage(null, listOf(Locale.ROOT), available))
    }
}
