// SPDX-License-Identifier: MPL-2.0
package com.maskarauder.micdrop

import android.Manifest
import android.content.Intent
import android.content.res.Configuration
import android.os.ParcelFileDescriptor
import android.os.SystemClock
import android.text.Spanned
import android.text.style.LocaleSpan
import android.util.Log
import android.view.View
import android.view.ViewGroup
import android.view.accessibility.AccessibilityNodeInfo
import android.widget.CheckBox
import android.widget.TextView
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test
import org.junit.runner.RunWith
import java.util.Locale

@RunWith(AndroidJUnit4::class)
class PlayStoreScreenshotsTest {
    private var activity: MainActivity? = null

    private fun shell(command: String): String {
        val automation = InstrumentationRegistry.getInstrumentation().uiAutomation
        return ParcelFileDescriptor.AutoCloseInputStream(automation.executeShellCommand(command)).use { stream ->
            stream.readBytes().toString(Charsets.UTF_8)
        }
    }

    private fun focusedWindow(): String =
        shell("dumpsys window").lineSequence().map { it.trim() }
            .filter { it.startsWith("mCurrentFocus=") || it.startsWith("mFocusedApp=") }
            .distinct().joinToString(" ")

    // "Wait" keeps the app that an "isn't responding" prompt is about. The broadcast below
    // would force-close that app instead, and when it is the launcher the navigation bar
    // is missing from the next capture.
    private fun pressWaitOnNotRespondingPrompt(): Boolean {
        val root = InstrumentationRegistry.getInstrumentation().uiAutomation.rootInActiveWindow ?: return false
        val wait = root.findAccessibilityNodeInfosByViewId("android:id/aerr_wait").firstOrNull() ?: return false
        return wait.performAction(AccessibilityNodeInfo.ACTION_CLICK)
    }

    // A system dialog over the app takes the activity's window focus and dims the screen
    // behind it; the emulator's "Pixel Launcher isn't responding" prompt has spoiled CI
    // captures that way. Close such dialogs and wait for the focus to return.
    private fun awaitWindowFocus(activity: MainActivity, fileName: String) {
        val instrumentation = InstrumentationRegistry.getInstrumentation()
        val deadline = SystemClock.elapsedRealtime() + 10_000L
        var focused = false
        var closedDialogs = false
        while (true) {
            instrumentation.runOnMainSync { focused = activity.hasWindowFocus() }
            if (focused || SystemClock.elapsedRealtime() >= deadline) break
            val covering = if (closedDialogs) "" else focusedWindow()
            val pressedWait = pressWaitOnNotRespondingPrompt()
            if (!pressedWait) shell("am broadcast -a android.intent.action.CLOSE_SYSTEM_DIALOGS")
            if (!closedDialogs) {
                val how = if (pressedWait) "Pressed Wait on" else "Broadcast CLOSE_SYSTEM_DIALOGS for"
                Log.w("PlayStoreScreenshots", "$how the window covering MicDrop before $fileName: $covering")
                closedDialogs = true
            }
            Thread.sleep(500)
        }
        if (!focused) fail("Another window still covers MicDrop before $fileName: ${focusedWindow()}")
        if (closedDialogs) {
            instrumentation.waitForIdleSync()
            Thread.sleep(350)
        }
    }

    // Verify the rendered controls, not just the PNG shape or the fixture inputs.
    private fun checkVisibleControls(activity: MainActivity, scene: String) {
        fun find(view: View, text: String): TextView? {
            if (!view.isShown) return null
            if (view is TextView && view.text.toString() == text) return view
            if (view is ViewGroup) {
                for (i in 0 until view.childCount) {
                    find(view.getChildAt(i), text)?.let { return it }
                }
            }
            return null
        }
        fun visible(text: String): TextView {
            val view = checkNotNull(find(activity.window.decorView, text)) { "$scene is missing $text" }
            val rect = android.graphics.Rect()
            assertTrue("$scene cuts off $text", view.getLocalVisibleRect(rect) && rect.height() == view.height)
            return view
        }
        when (scene) {
            "connection" -> {
                visible(activity.getString(R.string.status_not_paired))
                visible(activity.getString(R.string.quick_mic_off))
                visible(activity.getString(R.string.connection_help))
                assertTrue(visible(activity.getString(R.string.scan_pairing)).isEnabled)
                assertTrue(visible(activity.getString(R.string.find_windows)).isEnabled)
                assertTrue(!visible(activity.getString(R.string.connect)).isEnabled)
            }
            "connected_output" -> {
                visible("Connected")
                visible(activity.getString(R.string.quick_listen_on))
                visible(activity.getString(R.string.quick_mic_on))
                visible(activity.getString(R.string.enable_audio))
            }
            "microphone" -> {
                // The saved choice is checked, but this scene has no live microphone.
                val selected = activity.getString(R.string.microphone_selected)
                visible(selected + " · " + MicrophoneKind.BUILT_IN.label)
                val toggle = visible(activity.getString(R.string.enable_microphone)) as CheckBox
                assertTrue(toggle.isChecked)
                assertEquals(selected, toggle.stateDescription?.toString())
                visible(activity.getString(R.string.microphone_help))
                assertTrue(visible(RECONNECT_LABEL).isEnabled)
                assertTrue(!visible(activity.getString(R.string.stop)).isEnabled)
            }
        }
    }

    private fun checkScannedCode(activity: MainActivity) {
        val root = activity.window.decorView
        fun texts(view: View): List<TextView> = when (view) {
            is TextView -> listOf(view)
            is ViewGroup -> (0 until view.childCount).flatMap { texts(view.getChildAt(it)) }
            else -> emptyList()
        }
        val views = texts(root)
        val field = views.filterIsInstance<android.widget.EditText>().single {
            it.hint.toString() == activity.getString(R.string.invitation_hint)
        }
        fun button(id: Int) = views.single { it.text.toString() == activity.getString(id) && it.isShown }
        fun isProtected() =
            (activity.window.attributes.flags and android.view.WindowManager.LayoutParams.FLAG_SECURE) != 0
        fun invitation(expiry: Long): String {
            val data = org.json.JSONObject().put("host", "192.168.1.50").put("port", 9844)
                .put("host_key", "a".repeat(64)).put("secret", "b".repeat(43)).put("expires_at", expiry)
            val encoded = java.util.Base64.getUrlEncoder().withoutPadding().encodeToString(data.toString().toByteArray())
            return "micdrop://pair/v1/$encoded"
        }
        val code = invitation(4102444800L)
        val desktop = button(R.string.desktop_app_link)
        val shareLabel = checkNotNull(SetupGuideSelection(activity).current()).shareDesktopApp
        val share = views.single { it.text.toString() == shareLabel }
        // The guide stays collapsed. Inspect the button's own visibility within it.
        assertEquals(View.VISIBLE, share.visibility)
        assertTrue(desktop.isEnabled)
        field.setText("older link")
        assertEquals(View.GONE, share.visibility)
        assertTrue(!desktop.isEnabled)
        activity.acceptScannedCode(code)
        assertTrue(!desktop.isEnabled)
        assertTrue(field.text.isEmpty() && isProtected())
        assertTrue(views.none { it.text.toString().contains("micdrop://") })
        assertTrue(button(R.string.scan_ready_title).isShown)
        assertTrue(button(R.string.connect).isEnabled)
        activity.refreshScannedCode(4_102_444_799_999L)
        assertTrue(button(R.string.connect).isEnabled)
        activity.refreshScannedCode(4_102_444_800_000L)
        assertTrue(!desktop.isEnabled)
        assertTrue(!isProtected() && !button(R.string.connect).isEnabled)
        assertTrue(button(R.string.scan_pairing).isEnabled)
        assertTrue(views.any { it.isShown && it.text.toString() == activity.getString(R.string.scan_expired_title) })
        fun checkExpiry(expectedCopies: Int) {
            val step = activity.getString(R.string.scan_expired)
            assertEquals(expectedCopies, views.count { it.isShown && it.text.toString() == step })
            for (view in views.filter { it.isShown }) {
                for (text in listOf(view.text, view.contentDescription)) {
                    assertTrue(text == null || (!text.contains("192.168.1.50") && !text.contains("micdrop://")))
                }
            }
        }
        checkExpiry(2) // The status card and expanded Connection section.
        activity.refreshScannedCode(1L)
        assertTrue(!button(R.string.connect).isEnabled)

        activity.acceptScannedCode(invitation(4_102_444_801L))
        activity.refreshScannedCode(4_102_444_800_000L)
        assertTrue(isProtected() && button(R.string.connect).isEnabled)
        button(R.string.scan_clear).performClick()
        assertEquals(View.VISIBLE, share.visibility)
        assertTrue(desktop.isEnabled)
        activity.refreshScannedCode(4_102_444_801_000L)
        assertTrue(!isProtected() && !button(R.string.connect).isEnabled)

        activity.acceptScannedCode(code)
        field.setText("new link")
        assertTrue(isProtected() && views.none { it.isShown && it.text.toString().contains("192.168.1.50") })
        field.text.clear()
        assertTrue(!isProtected() && !button(R.string.connect).isEnabled)
        for (rejected in listOf("invalid", invitation(1))) {
            activity.acceptScannedCode(code)
            activity.acceptScannedCode(rejected)
            assertTrue(!isProtected() && !button(R.string.connect).isEnabled)
        }
        checkExpiry(2)

        // The collapsed Connection section now has a different, saved computer.
        activity.applyDebugScreenshotScene("microphone")
        fun reconnect() = views.single { it.isShown && it.text.toString() == RECONNECT_LABEL }
        assertTrue(reconnect().isEnabled)
        assertEquals(View.GONE, share.visibility)
        assertTrue(desktop.isEnabled)
        activity.acceptScannedCode(code)
        assertTrue(!desktop.isEnabled)
        assertTrue(button(R.string.connect).isEnabled)
        activity.refreshScannedCode(4_102_444_800_000L)
        assertTrue(!button(R.string.connect).isEnabled)
        checkExpiry(1) // The status card still explains what to do with Connection collapsed.
        (button(R.string.connection_setup).parent as View).performClick()
        button(R.string.scan_clear).performClick()
        assertTrue(reconnect().isEnabled)

        // A saved computer with Send microphone on must not inherit a tap
        // meant for the newly scanned computer after an unrelated QR.
        val unrelated = "https://example.invalid/store"
        activity.acceptScannedCode(code)
        activity.acceptScannedCode(unrelated)
        activity.refreshScannedCode(4_102_444_800_000L)
        assertTrue(field.text.isEmpty() && !isProtected())
        assertTrue(!button(R.string.connect).isEnabled)
        assertTrue(button(R.string.scan_pairing).isEnabled)
        assertTrue(views.none { it.isShown && it.text.toString() == RECONNECT_LABEL })
        assertTrue(views.none { it.text.toString().contains(unrelated) || it.text.toString().contains("192.168.1.50") })
        assertTrue(views.any { it.isShown && it.isAccessibilityHeading &&
            it.text.toString() == activity.getString(R.string.scan_invalid_title) })
        // Both the status card and the expanded Connection section explain how to recover.
        assertEquals(2, views.count { it.isShown && it.text.toString() == activity.getString(R.string.scan_invalid) })
        button(R.string.scan_clear).performClick()
        assertTrue(reconnect().isEnabled)
        activity.acceptScannedCode(unrelated)
        field.setText("new link")
        assertTrue(isProtected() && button(R.string.connect).isEnabled)
        field.text.clear()
        assertTrue(reconnect().isEnabled)
        activity.acceptScannedCode(unrelated)
        activity.acceptScannedCode(code)
        assertTrue(isProtected() && button(R.string.connect).isEnabled)
        button(R.string.scan_clear).performClick()
        assertTrue(reconnect().isEnabled)
    }

    @After
    fun tearDown() {
        val instrumentation = InstrumentationRegistry.getInstrumentation()
        activity?.let { current ->
            runCatching { instrumentation.runOnMainSync { current.finish() } }
        }
        activity = null
        runCatching { shell("am broadcast -a com.android.systemui.demo -e command exit") }
    }

    @Test
    fun desktopShareOffersOnlyThePublicPage() {
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        val intent = SetupGuide.desktopAppIntent(context)
        assertEquals(Intent.ACTION_SEND, intent.action)
        assertEquals("text/plain", intent.type)
        assertEquals(setOf(Intent.EXTRA_TEXT), intent.extras?.keySet())
        assertEquals("https://maskarauder.com/micdrop/", intent.getStringExtra(Intent.EXTRA_TEXT))
        assertTrue(intent.data == null && intent.clipData == null && intent.component == null)
    }

    @Test
    fun setupGuidePickerKeepsBothLanguagesOnNarrowRows() {
        val instrumentation = InstrumentationRegistry.getInstrumentation()
        val guides = SetupGuide.load(instrumentation.targetContext.assets)
        val current = guides.single { it.id == "ar" }
        val phone = guides.single { it.id == "es-419" }
        // Measure an unattached row without changing device settings, preferences or screenshots.
        instrumentation.runOnMainSync {
            val context = android.app.AlertDialog.Builder(instrumentation.targetContext).context
            val adapter = current.pickerAdapter(context, listOf(Locale.forLanguageTag("es-MX")), guides)
            assertEquals(guides.size + 1, adapter.count)
            val row = adapter.getView(0, null, android.widget.ListView(context)) as android.widget.CheckedTextView
            assertTrue(row.checkMarkDrawable != null)
            val text = row.text as Spanned
            assertEquals(phone.name + "\n" + current.automatic, text.toString())
            val spans = text.getSpans(0, text.length, LocaleSpan::class.java)
            assertEquals(setOf(phone.id, current.id), spans.map { it.locales[0]?.toLanguageTag() }.toSet())

            val width = (220 * context.resources.displayMetrics.density).toInt()
            row.setTextSize(android.util.TypedValue.COMPLEX_UNIT_SP, 32f)
            row.measure(View.MeasureSpec.makeMeasureSpec(width, View.MeasureSpec.EXACTLY),
                View.MeasureSpec.makeMeasureSpec(0, View.MeasureSpec.UNSPECIFIED))
            row.layout(0, 0, width, row.measuredHeight)
            val lines = checkNotNull(row.layout)
            assertTrue(lines.lineCount >= 3)
            assertTrue(lines.height <= row.height - row.compoundPaddingTop - row.compoundPaddingBottom)
            assertEquals(1, lines.getParagraphDirection(0))
            assertEquals(-1, lines.getParagraphDirection(lines.lineCount - 1))
            assertEquals(text.length, lines.getLineEnd(lines.lineCount - 1))
            assertTrue((0 until lines.lineCount).all { lines.getEllipsisCount(it) == 0 })
        }
    }

    private data class DesktopControls(
        val desktopAudioSource: String,
        val lanAdapter: String,
        val saveSettings: String,
        val startHost: String,
        val firewallPath: String,
        val pairPhone: String,
        val approve: String,
        val copyPairingLink: String,
        val undeafen: String,
        val stopHost: String,
        val refreshDevicesPath: String,
        val phoneMicDestination: String,
        val unmute: String,
    )

    private fun expectedControlsForGuide(id: String): Pair<String, DesktopControls> = when (id) {
        "es-AR", "es-419", "es-ES" -> "es" to DesktopControls(
            desktopAudioSource = "Fuente de audio del escritorio",
            lanAdapter = "Adaptador LAN",
            saveSettings = "Guardar ajustes",
            startHost = "Iniciar host",
            firewallPath = "Conexión → Firewall de Windows…",
            pairPhone = "Emparejar teléfono",
            approve = "Aprobar",
            copyPairingLink = "Copiar enlace de emparejamiento",
            undeafen = "Oír audio",
            stopHost = "Detener host",
            refreshDevicesPath = "Audio → Actualizar dispositivos",
            phoneMicDestination = "Destino del micrófono del teléfono",
            unmute = "Activar mic",
        )
        "de" -> "de" to DesktopControls(
            desktopAudioSource = "Desktop-Audioquelle",
            lanAdapter = "LAN-Adapter",
            saveSettings = "Speichern",
            startHost = "Host starten",
            firewallPath = "Verbindung → Windows-Firewall…",
            pairPhone = "Telefon koppeln",
            approve = "Genehmigen",
            copyPairingLink = "Kopplungslink kopieren",
            undeafen = "Ton an",
            stopHost = "Host stoppen",
            refreshDevicesPath = "Audio → Geräte aktualisieren",
            phoneMicDestination = "Ziel für Telefon-Mikrofon",
            unmute = "Mikro an",
        )
        "ja" -> "ja" to DesktopControls(
            desktopAudioSource = "デスクトップ音声ソース",
            lanAdapter = "LAN アダプター",
            saveSettings = "設定を保存",
            startHost = "ホスト開始",
            firewallPath = "接続 → Windows ファイアウォール…",
            pairPhone = "電話をペアリング",
            approve = "承認",
            copyPairingLink = "ペアリングリンクをコピー",
            undeafen = "消音解除",
            stopHost = "ホスト停止",
            refreshDevicesPath = "音声 → デバイスを更新",
            phoneMicDestination = "電話マイクの出力先",
            unmute = "ミュート解除",
        )
        else -> "en" to DesktopControls(
            desktopAudioSource = "Desktop audio source",
            lanAdapter = "LAN adapter",
            saveSettings = "Save settings",
            startHost = "Start host",
            firewallPath = "Connection → Windows Firewall…",
            pairPhone = "Pair a phone",
            approve = "Approve",
            copyPairingLink = "Copy pairing link",
            undeafen = "Undeafen",
            stopHost = "Stop host",
            refreshDevicesPath = "Audio → Refresh devices",
            phoneMicDestination = "Phone microphone destination",
            unmute = "Unmute",
        )
    }

    @Test
    fun setupGuideIsBundledWithBothTopics() {
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        val guides = SetupGuide.load(context.assets)
        val localizedContexts = listOf("en", "es", "de", "ja").associateWith { tag ->
            val config = Configuration(context.resources.configuration).apply {
                setLocale(Locale.forLanguageTag(tag))
            }
            context.createConfigurationContext(config)
        }
        val ids = listOf(
            "en", "es-AR", "es-419", "es-ES", "pt-BR", "de", "ja",
            "zh-Hans", "zh-Hant", "zh-Hant-HK", "hi", "bn", "ta", "te", "ko",
            "fr", "it", "nl", "pl", "ru", "tr", "vi", "id",
            "pt-PT", "uk", "th", "ms", "mr", "gu", "kn", "ml",
            "ar", "he", "ro", "cs", "el", "hu", "sv", "da",
        )
        assertEquals(ids.sorted(), guides.map { it.id }.sorted())
        for (id in ids) {
            val guide = guides.single { it.id == id }
            val (uiLocale, desktop) = expectedControlsForGuide(id)
            val ui = checkNotNull(localizedContexts[uiLocale])
            fun path(section: Int, control: Int) = "${ui.getString(section)} → ${ui.getString(control)}"
            val audioPath = path(R.string.audio_output, R.string.enable_audio)
            val micPath = path(R.string.microphone, R.string.enable_microphone)
            val scanPath = path(R.string.connection_setup, R.string.scan_pairing)
            val reconnect = ui.getString(R.string.reconnect)
            assertTrue("$id needs a Windows sharing label", guide.shareDesktopApp.contains("Windows"))
            assertEquals(id, id == "ar" || id == "he", guide.rightToLeft)
            for (control in listOf(desktop.desktopAudioSource, desktop.lanAdapter, desktop.saveSettings,
                audioPath, micPath, scanPath, desktop.approve, reconnect, desktop.undeafen)) {
                assertTrue("$id listening guide omits $control", guide.listen.contains(control))
            }
            for (control in listOf(desktop.stopHost, desktop.refreshDevicesPath, desktop.phoneMicDestination,
                desktop.saveSettings, micPath, reconnect, desktop.unmute)) {
                assertTrue("$id microphone guide omits $control", guide.mic.contains(control))
            }
            assertTrue("$id mixes up the two controls",
                desktop.unmute !in guide.listen && desktop.undeafen !in guide.mic)
            val fallback = guide.listen.split("\n\n").single { desktop.copyPairingLink in it }
            val paste = ui.getString(R.string.invitation_hint)
            assertTrue("$id needs a manual pairing path", paste in fallback &&
                desktop.copyPairingLink in fallback.substringBefore(paste) &&
                ui.getString(R.string.connect) in fallback.substringAfter(paste))
            val start = guide.listen.indexOf(desktop.startHost)
            val app = guide.listen.indexOf("MicDrop.exe")
            val firewall = guide.listen.indexOf(desktop.firewallPath)
            val pair = guide.listen.indexOf(desktop.pairPhone)
            assertTrue("$id firewall prompt before pairing",
                start >= 0 && start < app && app < firewall && firewall < pair)
            assertTrue("$id refresh before choosing the cable",
                guide.mic.indexOf(desktop.refreshDevicesPath) in 0 until guide.mic.indexOf("CABLE Input"))
            assertTrue(guide.mic.indexOf("CABLE Input") in 0 until guide.mic.indexOf("CABLE Output"))
            // Ending the stream and switching off the saved microphone are separate actions.
            val reminder = guide.mic.substringAfterLast("\n\n")
            for (control in listOf(reconnect, ui.getString(R.string.stop),
                ui.getString(R.string.enable_microphone), ui.getString(R.string.enable_audio))) {
                assertTrue("$id reminder omits $control", control in reminder)
            }
            assertTrue("$id reconnect after switching back to listening",
                reconnect in reminder.substringAfter(ui.getString(R.string.enable_audio)))
        }
        val argentina = guides.single { it.id == "es-AR" }
        assertTrue(argentina.listen.contains("Tocá") && argentina.listen.contains("Revisá"))
        assertTrue(argentina.mic.contains("Hablá"))
    }

    @Test
    fun capturePlayStoreScreenshots() {
        val args = InstrumentationRegistry.getArguments()
        if (args.getString("micdropScreenshots") != "true") return

        val instrumentation = InstrumentationRegistry.getInstrumentation()
        val targetContext = instrumentation.targetContext
        val outputDir = "/data/local/tmp/micdrop-screenshots"

        listOf(
            Manifest.permission.RECORD_AUDIO,
            Manifest.permission.POST_NOTIFICATIONS,
            Manifest.permission.BLUETOOTH_CONNECT
        ).forEach { permission ->
            runCatching { instrumentation.uiAutomation.grantRuntimePermission(targetContext.packageName, permission) }
        }

        shell("mkdir -p $outputDir")
        shell("input keyevent KEYCODE_WAKEUP")
        shell("wm dismiss-keyguard")
        shell("settings put global window_animation_scale 0")
        shell("settings put global transition_animation_scale 0")
        shell("settings put global animator_duration_scale 0")
        shell("settings put global sysui_demo_allowed 1")
        // SystemUI drops demo commands until it has noticed the setting. Sent straight away,
        // the first ones were sometimes lost and captures showed the real clock.
        Thread.sleep(1_000)
        listOf(
            "enter",
            "clock -e hhmm 0930",
            "network -e mobile hide",
            "network -e wifi hide",
            "status -e bluetooth hide -e alarm hide -e zen hide -e volume hide",
            "battery -e level 100 -e plugged false",
            "notifications -e visible false"
        ).forEach { shell("am broadcast -a com.android.systemui.demo -e command $it") }
        // The Wi-Fi icon is drawn reliably only when it appears on its own, after the rest of
        // the status bar has settled. Shown together with the other commands, it was missing
        // from most captures on a freshly booted emulator.
        Thread.sleep(1_000)
        shell("am broadcast -a com.android.systemui.demo -e command network -e wifi show -e level 4 -e fully true")
        Thread.sleep(1_000)

        val launchIntent = Intent(targetContext, MainActivity::class.java).apply {
            addFlags(Intent.FLAG_ACTIVITY_NEW_TASK or Intent.FLAG_ACTIVITY_CLEAR_TASK)
        }
        val launched = instrumentation.startActivitySync(launchIntent) as MainActivity
        activity = launched

        val deadline = SystemClock.elapsedRealtime() + 15_000L
        var ready = false
        while (SystemClock.elapsedRealtime() < deadline) {
            instrumentation.runOnMainSync { ready = launched.debugScreenshotReady() }
            if (ready) break
            Thread.sleep(100)
        }
        assertTrue("MainActivity did not become ready for screenshot capture within 15s", ready)

        val scenes = listOf(
            "connection" to "01-connection-setup.png",
            "connected_output" to "02-connected-audio-output.png",
            "microphone" to "03-microphone-controls.png",
            "diagnostics" to "04-diagnostics-local-test.png"
        )

        for ((scene, fileName) in scenes) {
            instrumentation.runOnMainSync { launched.applyDebugScreenshotScene(scene) }
            instrumentation.waitForIdleSync()
            Thread.sleep(300)
            instrumentation.runOnMainSync { launched.finalizeDebugScreenshotScene(scene) }
            instrumentation.waitForIdleSync()
            Thread.sleep(350)
            awaitWindowFocus(launched, fileName)
            instrumentation.runOnMainSync { checkVisibleControls(launched, scene) }

            val remotePath = "$outputDir/$fileName"
            shell("screencap -p $remotePath")
            val bytes = shell("stat -c %s $remotePath").trim().toLongOrNull() ?: 0L
            assertTrue("Expected non-empty PNG for $fileName, got $bytes bytes", bytes > 15_000L)
        }

        // Exercise the real input and buttons only after capture. No QR contents enter a PNG.
        instrumentation.runOnMainSync {
            launched.applyDebugScreenshotScene("connection")
            checkScannedCode(launched)
        }
    }
}
