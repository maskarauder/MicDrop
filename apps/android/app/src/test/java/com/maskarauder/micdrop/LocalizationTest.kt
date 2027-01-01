// SPDX-License-Identifier: MPL-2.0
package com.maskarauder.micdrop

import java.io.File
import java.io.IOException
import java.net.ConnectException
import java.net.SocketTimeoutException
import java.text.Normalizer
import javax.net.ssl.SSLException
import javax.xml.parsers.DocumentBuilderFactory
import org.junit.Assert.*
import org.junit.Test
import org.w3c.dom.Element

class LocalizationTest {
    private val pilotLocales = listOf("es", "de", "ja")
    private val catalogs = listOf("src/main/res/values") + pilotLocales.map { "src/main/res/values-$it" }
    private val formatSpec = Regex("%(?:[0-9]+\\$)?[sd]")

    private fun file(path: String) =
        requireNotNull(listOf(path, "app/$path").map(::File).firstOrNull { it.exists() }) { path }

    private fun parseStrings(path: String): Pair<Map<String, String>, Set<String>> {
        val doc = DocumentBuilderFactory.newInstance().newDocumentBuilder().parse(file(path))
        val nodes = doc.getElementsByTagName("string")
        val values = linkedMapOf<String, String>()
        val nonTranslatable = linkedSetOf<String>()
        for (i in 0 until nodes.length) {
            val element = nodes.item(i) as Element
            val name = element.getAttribute("name")
            assertFalse("Duplicate string '$name' in $path", name in values)
            values[name] = element.textContent
            if (element.getAttribute("translatable") == "false") {
                nonTranslatable.add(name)
            }
        }
        return values to nonTranslatable
    }

    private fun parseVoiceShortcuts(path: String): Pair<Map<String, String>, Map<String, List<String>>> {
        val doc = DocumentBuilderFactory.newInstance().newDocumentBuilder().parse(file(path))
        val strings = linkedMapOf<String, String>()
        val strNodes = doc.getElementsByTagName("string")
        for (i in 0 until strNodes.length) {
            val element = strNodes.item(i) as Element
            strings[element.getAttribute("name")] = element.textContent
        }
        val arrays = linkedMapOf<String, List<String>>()
        val arrNodes = doc.getElementsByTagName("string-array")
        for (i in 0 until arrNodes.length) {
            val element = arrNodes.item(i) as Element
            val items = element.getElementsByTagName("item")
            arrays[element.getAttribute("name")] = (0 until items.length).map { items.item(it).textContent }
        }
        return strings to arrays
    }

    private fun specifiers(value: String): List<String> =
        formatSpec.findAll(value).map { it.value }.sorted().toList()

    @Test fun localesConfigDeclaresEnglishAndPilotLocales() {
        val doc = DocumentBuilderFactory.newInstance().newDocumentBuilder()
            .parse(file("src/main/res/xml/locales_config.xml"))
        val nodes = doc.getElementsByTagName("locale")
        val declared = (0 until nodes.length).map { (nodes.item(it) as Element).getAttribute("android:name") }
        assertEquals(listOf("en") + pilotLocales, declared)
    }

    @Test fun localizedStringCatalogsMatchEnglishKeysAndFormatSpecifiers() {
        val (enStrings, nonTranslatable) = parseStrings("src/main/res/values/strings.xml")
        val expectedKeys = enStrings.keys - nonTranslatable
        assertTrue(expectedKeys.size > 400)
        for (locale in pilotLocales) {
            val path = "src/main/res/values-$locale/strings.xml"
            val (localized, _) = parseStrings(path)
            assertEquals("Key mismatch in $path", expectedKeys, localized.keys)
            for (key in expectedKeys) {
                val enVal = enStrings.getValue(key)
                val locVal = localized.getValue(key)
                assertTrue("Blank translation for $key in $path", locVal.isNotBlank())
                assertEquals(
                    "Format specifier mismatch for $key in $path: en='$enVal' vs $locale='$locVal'",
                    specifiers(enVal),
                    specifiers(locVal),
                )
            }
        }
    }

    @Test fun pausedQuickControlsShareTheSameStateLabel() {
        val paused = MicrophoneView(SessionView(SessionPhase.INTERRUPTED), muted = false, mode = StreamMode.DUPLEX)
        val indicator = microphoneIndicator(checked = !paused.muted, setupPending = false, mic = paused)
        assertEquals(R.string.quick_mic_paused, indicator.labelRes)
        assertEquals(R.string.microphone_paused, indicator.stateRes)
        for (catalog in catalogs) {
            val (strings, _) = parseStrings("$catalog/strings.xml")
            val listen = strings.getValue("quick_listen_paused").substringAfter('·').trim()
            val mic = strings.getValue("quick_mic_paused").substringAfter('·').trim()
            assertEquals(catalog, listen, mic)
            assertNotEquals(catalog, strings.getValue("status_stopping"), mic)
        }
    }

    @Test fun pauseAdviceNamesTheLocalizedStopCommand() {
        val live = MicrophoneView(SessionView(SessionPhase.PLAYING), muted = false, mode = StreamMode.DUPLEX)
        val plan = VoiceCommandPlanner.plan(VoiceCommandAction.PAUSE, VoiceCommandState(microphone = live))
        assertEquals(UiText.Res(R.string.voice_pause_listen_only), plan.outcome.uiMessage)
        for (catalog in catalogs) {
            val (strings, _) = parseStrings("$catalog/strings.xml")
            val (shortcuts, _) = parseVoiceShortcuts("$catalog/voice_shortcuts.xml")
            val stop = shortcuts.getValue("shortcut_stop_long")
            assertEquals(catalog, VoiceCommandAction.STOP, VoiceCommandParser.parse(stop))
            assertTrue("$catalog: missing '$stop' in Pause advice", stop in strings.getValue("voice_pause_listen_only"))
        }
    }

    @Test fun voiceShortcutCatalogsRespectLengthsAndParserAcceptsEverySynonym() {
        val expectedActionByArray = mapOf(
            "voice_shortcut_connect_synonyms" to VoiceCommandAction.CONNECT,
            "voice_shortcut_stop_synonyms" to VoiceCommandAction.STOP,
            "voice_shortcut_mute_synonyms" to VoiceCommandAction.MUTE,
            "voice_shortcut_deafen_synonyms" to VoiceCommandAction.DEAFEN,
        )
        val (enStrings, enArrays) = parseVoiceShortcuts("src/main/res/values/voice_shortcuts.xml")
        for (catalog in catalogs) {
            val path = "$catalog/voice_shortcuts.xml"
            val (strings, arrays) = parseVoiceShortcuts(path)
            assertEquals("Voice shortcut string keys mismatch in $path", enStrings.keys, strings.keys)
            assertEquals("Voice shortcut array keys mismatch in $path", enArrays.keys, arrays.keys)
            for ((key, value) in strings) {
                assertTrue("Blank voice string $key in $path", value.isNotBlank())
                if (key.endsWith("_short")) {
                    assertTrue("$path:$key exceeds 10 chars: '$value'", value.length <= 10)
                }
                if (key.endsWith("_long")) {
                    assertTrue("$path:$key exceeds 25 chars: '$value'", value.length <= 25)
                }
            }
            for ((arrayName, expectedAction) in expectedActionByArray) {
                val items = arrays.getValue(arrayName)
                assertTrue("Empty synonym array $arrayName in $path", items.isNotEmpty())
                for (synonym in items) {
                    for (form in setOf(synonym, Normalizer.normalize(synonym, Normalizer.Form.NFD))) {
                        assertEquals(
                            "VoiceCommandParser did not map '$form' from $path:$arrayName",
                            expectedAction,
                            VoiceCommandParser.parse(form),
                        )
                    }
                }
            }
        }
    }

    @Test fun decomposedVoiceCommandsKeepTheRawLengthLimitAndExactSpelling() {
        val mute = "¡SILENCIAR MICRO\u0301FONO!".padEnd(64, '!')
        assertEquals(VoiceCommandAction.MUTE, VoiceCommandParser.parse(mute))
        assertNull(VoiceCommandParser.parse(mute + "!"))
        assertNull(VoiceCommandParser.parse("silenciar microfono"))
        assertNull(VoiceCommandParser.parse("silenciar micro\u0300fono"))
        assertNull(VoiceCommandParser.parse("ｓｔｏｐ"))
    }

    @Test fun voiceCommandParserAcceptsLocalizedPunctuatedPhrasesAndRejectsUntrustedInput() {
        assertEquals(VoiceCommandAction.CONNECT, VoiceCommandParser.parse("¡Conectar MicDrop!"))
        assertEquals(VoiceCommandAction.STOP, VoiceCommandParser.parse("MicDrop trennen!"))
        assertEquals(VoiceCommandAction.MUTE, VoiceCommandParser.parse("マイクをミュート。"))
        assertEquals(VoiceCommandAction.UNMUTE, VoiceCommandParser.parse("ミュート解除！"))
        assertEquals(VoiceCommandAction.DEAFEN, VoiceCommandParser.parse("MicDrop taub schalten?"))
        assertEquals(VoiceCommandAction.UNDEAFEN, VoiceCommandParser.parse("消音解除"))
        assertEquals(VoiceCommandAction.PAUSE, VoiceCommandParser.parse("Pausar reproducción"))
        assertEquals(VoiceCommandAction.RESUME, VoiceCommandParser.parse("Wiedergabe fortsetzen"))

        assertNull(VoiceCommandParser.parse("https://example.com/conectar"))
        assertNull(VoiceCommandParser.parse("micdrop://pair/v1/abc"))
        assertNull(VoiceCommandParser.parse("接続 " + "あ".repeat(70)))
    }

    @Test fun connectionFailureClassifyMatchesDescribeCodesAndReasons() {
        val cases = listOf(
            Triple(ConnectionStage.PAIRING, SignalingRoutesUnavailable(), FailureReason.SIGNALING_UNAVAILABLE),
            Triple(ConnectionStage.INPUT_ROUTE, IllegalStateException(), FailureReason.MICROPHONE_ROUTE),
            Triple(ConnectionStage.PAIRING, MicrophoneRouteException(MicrophoneRouteProblem.IN_USE), FailureReason.MICROPHONE_ROUTE),
            Triple(ConnectionStage.PAIRING, PairingKeyUpgradeRequired(), FailureReason.PAIRING_KEY_UPDATE),
            Triple(ConnectionStage.PAIRING, HttpFailure(401), FailureReason.HTTP_401),
            Triple(ConnectionStage.PAIRING, HttpFailure(403), FailureReason.HTTP_403),
            Triple(ConnectionStage.PAIRING, HttpFailure(410), FailureReason.ENDED_LINK),
            Triple(ConnectionStage.PAIRING, HttpFailure(423), FailureReason.BUSY_SESSION),
            Triple(ConnectionStage.PAIRING, HttpFailure(400), FailureReason.HTTP_400),
            Triple(ConnectionStage.PAIRING, HttpFailure(503), FailureReason.HTTP_BUSY),
            Triple(ConnectionStage.PAIRING, HttpFailure(502), FailureReason.HTTP_OTHER),
            Triple(ConnectionStage.PAIRING, IceClockFailure(), FailureReason.ICE_CLOCK),
            Triple(ConnectionStage.PAIRING, SSLException("tls"), FailureReason.TLS_CONNECTION),
            Triple(ConnectionStage.PAIRING, SignalingStreamEnded(), FailureReason.SIGNALING_ENDED),
            Triple(ConnectionStage.PAIRING, ConnectException(), FailureReason.HOST_UNREACHABLE),
            Triple(ConnectionStage.PAIRING, SocketTimeoutException(), FailureReason.TIMEOUT_PAIRING),
            Triple(ConnectionStage.OFFER, SocketTimeoutException(), FailureReason.TIMEOUT_STAGE),
            Triple(ConnectionStage.AUDIO, UnsatisfiedLinkError(), FailureReason.NATIVE_LOAD),
            Triple(ConnectionStage.OFFER, IOException(), FailureReason.NETWORK_IO),
            Triple(ConnectionStage.OFFER, IllegalStateException(), FailureReason.SETUP_FAILED),
        )
        for ((stage, error, expectedReason) in cases) {
            val info = ConnectionFailure.classify(stage, error)
            assertEquals("Reason mismatch for $error at $stage", expectedReason, info.reason)
            val described = ConnectionFailure.describe(stage, error)
            assertTrue("describe() did not contain [${info.code}]: $described", described.contains("[${info.code}]."))
        }
    }

    @Test fun pairingCheckSourcesRemainFreeOfAndroidResources() {
        val pairingSources = listOf(
            "AndroidIdentity.kt", "PublicIdentity.kt", "LanInvitation.kt", "LanNetwork.kt",
            "LanRecovery.kt", "PairingClient.kt", "ConnectionFailure.kt", "ConnectionPreferences.kt",
            "ConnectionNumberField.kt", "AddressEdit.kt", "SignalingFailure.kt", "SignalingRoute.kt",
            "LocalProbe.kt", "RemoteConnection.kt", "RemoteHttp.kt", "RemoteTunnel.kt",
            "EngineStream.kt", "OfferAttempt.kt", "SessionResume.kt", "PhoneControl.kt",
            "TrickleIce.kt", "ContinuousIce.kt", "TurnTlsTrust.kt",
        )
        val forbidden = Regex("\\b(R\\.string|UiText|AppStrings)\\b")
        for (name in pairingSources) {
            val text = file("src/main/java/com/maskarauder/micdrop/$name").readText()
            assertFalse("pairing-check file $name must not reference R.string/UiText/AppStrings", forbidden.containsMatchIn(text))
        }
    }
}
