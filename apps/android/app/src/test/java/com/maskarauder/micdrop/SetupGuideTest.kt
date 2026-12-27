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
    fun supportsOtherGuideLanguagesAndFallsBackToEnglish() {
        assertEquals("de", SetupGuide.language(Locale.GERMANY))
        assertEquals("ja", SetupGuide.language(Locale.JAPAN))
        assertEquals("pt-BR", SetupGuide.language(Locale.forLanguageTag("pt-BR")))
        assertEquals("en", SetupGuide.language(Locale.FRENCH))
        assertEquals("en", SetupGuide.language(Locale.ROOT))
    }
}
