// SPDX-License-Identifier: MPL-2.0
package com.maskarauder.micdrop

import android.Manifest
import android.content.Intent
import android.os.ParcelFileDescriptor
import android.os.SystemClock
import android.util.Log
import android.view.View
import android.view.ViewGroup
import android.view.accessibility.AccessibilityNodeInfo
import android.widget.TextView
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Assert.fail
import org.junit.Test
import org.junit.runner.RunWith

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
                assertTrue(visible(activity.getString(R.string.scan_pairing)).isEnabled)
                assertTrue(!visible(activity.getString(R.string.connect)).isEnabled)
            }
            "connected_output" -> {
                visible("Connected")
                visible(activity.getString(R.string.quick_listen_on))
                visible(activity.getString(R.string.quick_mic_on))
                visible(activity.getString(R.string.enable_audio))
            }
        }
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
    fun setupGuideIsBundledWithBothTopics() {
        val guides = SetupGuide.load(InstrumentationRegistry.getInstrumentation().targetContext.assets)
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
            assertEquals(id, id == "ar" || id == "he", guide.rightToLeft)
            for (control in listOf("Desktop audio source", "LAN adapter", "Save settings", "Scan pairing QR",
                "Send microphone", "Approve", "Undeafen")) {
                assertTrue("$id listening guide omits $control", guide.listen.contains(control))
            }
            for (control in listOf("Stop host", "Phone microphone destination", "Save settings", "Reconnect", "Unmute")) {
                assertTrue("$id microphone guide omits $control", guide.mic.contains(control))
            }
            assertTrue("$id mixes up the two controls", "Unmute" !in guide.listen && "Undeafen" !in guide.mic)
            assertTrue(guide.mic.indexOf("CABLE Input") in 0 until guide.mic.indexOf("CABLE Output"))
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
    }
}
