package com.maskarauder.micdrop

import android.media.AudioDeviceInfo
import org.junit.Assert.*
import org.junit.Test

class PhoneControlTest {
    private val id = "a".repeat(32)
    private fun snapshot(enabled: Boolean = true, value: Boolean = true) = PhoneSettingsSnapshot(enabled, listOf(
        PhoneSetting("audio.fast_recovery", "Fast recovery", "Audio", "bool", value),
        PhoneSetting("live.volume", "Android media volume", "Live", "int", 3, "live", 0, 15),
        PhoneSetting("audio.input", "Microphone input", "Audio", "choice", "phone",
            choices = listOf("phone" to "Phone", "headset" to "Headset"))))
    private fun command(current: PhoneSettingsSnapshot, changes: Map<String, Any?>,
        commandId: String = id): Map<String, Any?> = mapOf("id" to commandId,
        "base_revision" to current.revision, "changes" to changes)

    @Test fun aReusedMaskedMicrophonePortInvalidatesTheWindowsPicker() {
        for ((kind, type) in listOf(MicrophoneKind.SCO to AudioDeviceInfo.TYPE_BLUETOOTH_SCO,
                MicrophoneKind.LE to AudioDeviceInfo.TYPE_BLE_HEADSET)) {
            fun handle(address: String, salt: String = "session") = microphoneChoiceId(
                MicrophoneSelection(kind, 7, type, headsetEndpoint = HeadsetEndpoint(
                    MicrophoneDevice(7, type, false, address))), salt)
            fun status(choice: String) = PhoneSettingsSnapshot(true, listOf(PhoneSetting(
                "audio.input", "Input", "Audio", "choice", "phone",
                choices = listOf("phone" to "Phone", choice to "Headset 1"))))
            val masked = "XX:XX:XX:XX:11:22"
            val first = handle(masked)
            val shown = status(first)
            val replacement = status(handle("XX:XX:XX:XX:33:44"))
            assertEquals(first, handle(masked))
            assertNotEquals(first, handle(masked, "other session"))
            assertEquals(handle("AA:BB:CC:DD:11:22"), handle("aa:bb:cc:dd:11:22"))
            assertFalse(shown.fields().toString().contains("11:22"))
            val change = command(shown, mapOf("audio.input" to first))
            val ack = PhoneControlSession().receive(change, { replacement }) { fail("accepted a different headset") }
            assertEquals("rejected", ack?.status)
            assertEquals("applied", PhoneControlSession().receive(change, { status(handle(masked)) }) {}?.status)
        }
    }

    @Test fun permissionReturnCanNameTheSameOutputWithoutUpgradingOrRedirectingIt() {
        val held = OutputSelection(OutputKind.BLUETOOTH, 7, AudioDeviceInfo.TYPE_BLUETOOTH_A2DP, "XX:XX:XX:XX:11:22")
        val row = OutputChoice(held.copy(address = "AA:BB:CC:DD:11:22"), "Headset")
        val other = row.copy(selection = row.selection.copy(deviceId = 8))
        assertSame(row, held.listedChoice(listOf(other, row)))
        assertNull(held.listedChoice(listOf(other)))
        assertNull(held.listedChoice(listOf(row, row)))
        assertNull(held.listedChoice(listOf(row.copy(selection = held.copy(address = "AA:BB:CC:DD:33:44")))))
        assertNull(held.listedChoice(listOf(row.copy(selection = held.copy(address = "XX:XX:XX:XX:33:44")))))
        assertTrue(held.maskedPort)
        assertTrue(AudioDevicePreferences.outputFields(held).values.all { it == null })
    }

    @Test fun keepTheSelectedDeviceLabelEvenAtAndBeyondTheChoiceLimit() {
        val rows = (1..48).map { OutputChoice(OutputSelection(OutputKind.USB, it,
            AudioDeviceInfo.TYPE_USB_HEADSET), "USB $it") }
        assertEquals(rows.take(32), boundedDeviceChoices(rows, rows.first()))
        assertEquals(rows.take(32), boundedDeviceChoices(rows, rows[31]))
        assertEquals(rows.take(31) + rows.last(), boundedDeviceChoices(rows, rows.last()))
        val missing = OutputChoice(OutputSelection(OutputKind.WIRED, -1), "Saved headphones")
        assertEquals(listOf(missing), boundedDeviceChoices(emptyList(), missing))
        assertEquals(rows.take(31) + missing, boundedDeviceChoices(rows, missing))
    }

    @Test fun inconsistentVolumeIsOmittedWithoutInventingALevelOrDroppingTheReply() {
        val volume = snapshot().settings.single { it.key == "live.volume" }
        val voice = volume.copy(label = "Android voice volume", minimum = 1, maximum = 5)
        assertNull(readPhoneVolume { null }) // fixed volume
        assertNull(readPhoneVolume { throw IllegalStateException("route changed") })
        for (field in listOf(voice.copy(value = 0), voice.copy(value = 6), voice.copy(maximum = 0))) {
            assertNull(readPhoneVolume { field })
        }
        for (field in listOf(volume.copy(value = 0), voice.copy(value = 1), voice.copy(value = 5))) {
            assertEquals(field, readPhoneVolume { field })
        }

        val original = snapshot()
        val gap = original.copy(settings = original.settings.filterNot { it.key == "live.volume" } +
            listOfNotNull(readPhoneVolume { voice.copy(value = 0) }))
        val edit = command(original, mapOf("live.volume" to 4))
        val session = PhoneControlSession()
        val ack = session.receive(edit, { gap }) { fail("stale volume edit applied") }
        assertEquals("rejected", ack?.status)
        val delivery = PhoneSnapshotDelivery()
        assertNotNull(delivery.accept(delivery.prepare(original, null, 0)))
        assertEquals(gap.fields(ack), delivery.accept(delivery.prepare(gap, ack, 100)))
        assertEquals(original.fields(ack), delivery.accept(delivery.prepare(original, ack, 200)))
    }

    @Test fun lateReadAfterTimeoutDoesNotSuppressTheNextHeartbeat() {
        val delivery = PhoneSnapshotDelivery()
        val value = snapshot()
        // FutureTask.get timed out. The running main-thread task finishes,
        // but the receiver never gets the result of this first prepare.
        assertNull(delivery.accept(null))
        assertNotNull(delivery.prepare(value, null, 1500))
        assertEquals(value.fields(), delivery.accept(delivery.prepare(value, null, 2000)))
        assertNotNull(delivery.prepare(snapshot(value = false), null, 2100))
        assertNull(delivery.prepare(value, null, 6999))
        assertNotNull(delivery.prepare(value, null, 7000))
    }

    @Test fun repeatedCommandForcesAcknowledgmentEvenAcrossALateRead() {
        val delivery = PhoneSnapshotDelivery()
        val session = PhoneControlSession()
        val value = snapshot()
        val update = command(value, mapOf("live.volume" to 4))
        val ack = requireNotNull(session.receive(update, { value }) {})
        delivery.commandReceived()
        val abandoned = delivery.prepare(value, ack, 1000)
        assertNotNull(abandoned)
        assertNull(delivery.accept(null))
        val retry = delivery.prepare(value, ack, 1100)
        assertEquals(ack, session.receive(update, { value }) { fail("reapplied command") })
        delivery.commandReceived()
        // A receipt from before the repeat must not consume the new request.
        assertEquals(value.fields(ack), delivery.accept(retry))
        assertEquals(value.fields(ack), delivery.accept(delivery.prepare(value, ack, 1200)))
        assertNull(delivery.prepare(value, ack, 1300))
    }

    @Test fun disabledOrStaleCommandsCannotChangeAnyPreference() {
        val current = snapshot()
        val update = command(current, mapOf("audio.fast_recovery" to false))
        var calls = 0
        val disabled = PhoneControlSession().receive(update, { snapshot(false) }) { calls++ }
        assertEquals("rejected", disabled?.status)
        assertEquals("Enable ‘Allow computer to change phone settings’ on the phone first.", disabled?.message)
        assertEquals("rejected", PhoneControlSession().receive(update, { snapshot(value = false) }) { calls++ }?.status)
        assertEquals(0, calls)
        assertNotEquals(current.revision, snapshot(false).revision)
    }

    @Test fun validatesTheWholePatchWithoutCoercionOrCaptureKeys() {
        val current = snapshot()
        for (invalid in listOf(
            mapOf("live.volume" to 16), mapOf("live.volume" to 3.0), mapOf("live.volume" to "3"),
            mapOf("live.volume" to 3L), mapOf("audio.fast_recovery" to "false"),
            mapOf("audio.input" to "disconnected-headset"), mapOf("audio.microphone_enabled" to true),
            mapOf("allowWindows" to true), mapOf("audio.fast_recovery" to false, "unknown" to true),
            emptyMap<String, Any?>(), mapOf("audio.fast_recovery" to null))) {
            var called = false
            val ack = PhoneControlSession().receive(command(current, invalid), { current }) { called = true }
            assertEquals(invalid.toString(), "rejected", ack?.status)
            assertFalse(invalid.toString(), called)
        }
    }

    @Test fun retriesReturnTheSameAcknowledgmentWithoutApplyingAgain() {
        var current = snapshot()
        val update = command(current, mapOf("audio.fast_recovery" to false))
        val session = PhoneControlSession()
        var calls = 0
        val first = session.receive(update, { current }) { changes ->
            calls++; current = snapshot(value = changes["audio.fast_recovery"] as Boolean)
        }
        assertEquals("applied", first?.status)
        assertTrue(first?.message?.contains("tap Stop, then $RECONNECT_LABEL") == true)
        assertEquals(first, session.receive(update, { current }) { calls++ })
        assertEquals(1, calls)
        assertEquals(first?.fields(), current.fields(session.acknowledgment)["ack"])
    }

    @Test fun onlyAnEditWithPendingSettingsAsksForAnotherConnection() {
        val current = snapshot()
        fun reply(patch: Map<String, Any>) = PhoneControlSession().receive(command(current, patch), { current }) {}
        val live = mapOf("live.volume" to 4)
        assertEquals("Live settings requested.", reply(live)?.message)
        val mixed = reply(live + ("audio.fast_recovery" to false))
        assertEquals("applied", mixed?.status)
        assertEquals("Saved. On the phone, tap Stop, then Reconnect to apply pending settings. Use Connect for a new link.",
            mixed?.message)
    }

    @Test fun updateLimitNamesTheSavedPcButtonWithoutForgettingAnEarlierReply() {
        val current = snapshot()
        val session = PhoneControlSession()
        fun edit(index: Int) = command(current, mapOf("live.volume" to 4), index.toString(16).padStart(32, '0'))
        var calls = 0
        repeat(1024) { session.receive(edit(it), { current }) { calls++ } }
        val limit = session.receive(edit(1024), { current }) { calls++ }
        assertEquals("rejected", limit?.status)
        assertEquals("Settings update limit reached. On the phone, tap Stop, then Reconnect. Use Connect for a new link.",
            limit?.message)
        val replay = session.receive(edit(0), { current }) { calls++ }
        assertEquals("Live settings requested.", replay?.message)
        assertEquals(1024, calls)
    }

    @Test fun permissionAndCapabilityChangesInvalidateTheEditorRevision() {
        val current = snapshot()
        val removed = current.copy(settings = current.settings.filterNot { it.key == "live.volume" })
        val newDevice = current.copy(settings = current.settings.map {
            if (it.key == "audio.input") it.copy(choices = listOf("phone" to "Phone", "replacement" to "Headset")) else it
        })
        val update = command(current, mapOf("audio.input" to "headset"))
        for (changed in listOf(removed, newDevice)) {
            assertNotEquals(current.revision, changed.revision)
            assertEquals("rejected", PhoneControlSession().receive(update, { changed }) { fail("Stale edit applied") }?.status)
        }
        assertEquals(current.revision, current.copy(settings = current.settings.reversed()).revision)
        assertTrue(current.revision.matches(Regex("[a-f0-9]{64}")))
    }

    @Test fun reorderedEarlierCommandsCannotApplyAgainAfterASettingWasRestored() {
        var current = snapshot()
        val first = command(current, mapOf("audio.fast_recovery" to false))
        val session = PhoneControlSession()
        var calls = 0
        fun apply(changes: Map<String, Any>) { calls++; current = snapshot(value = changes["audio.fast_recovery"] as Boolean) }
        val firstAck = session.receive(first, { current }, ::apply)
        session.receive(command(current, mapOf("audio.fast_recovery" to true), "b".repeat(32)), { current }, ::apply)
        assertEquals(snapshot().revision, current.revision)
        assertEquals(firstAck, session.receive(first, { current }, ::apply))
        assertEquals(2, calls)
        assertTrue(current.settings.first().value as Boolean)
    }

    @Test fun malformedEnvelopeAndUnknownFieldsAreRejected() {
        val current = snapshot()
        val update = command(current, mapOf("live.volume" to 4))
        assertNull(PhoneControlSession().receive(update + ("id" to "bad"), { current }) { fail() })
        assertEquals("rejected", PhoneControlSession().receive(update + ("start_microphone" to true), { current }) { fail() }?.status)
        assertEquals("1", PhoneControlSession.offerHeader(3, "/offer"))
        assertNull(PhoneControlSession.offerHeader(2, "/offer"))
        assertNull(PhoneControlSession.offerHeader(3, "/status"))
    }

    @Test fun onlyNegotiatedStatusExchangesReceiveTheSettingsBodyBudget() {
        assertEquals(160 * 1024, PhoneControlSession.bodyLimit("/status", true))
        assertEquals(96 * 1024, PhoneControlSession.bodyLimit("/status", false))
        for (path in listOf("/offer", "/answer", "/recover-offer", "/recover-answer", "/stop", "/microphone")) {
            assertEquals(path, 96 * 1024, PhoneControlSession.bodyLimit(path, true))
            assertEquals(path, 96 * 1024, PhoneControlSession.bodyLimit(path, false))
        }
    }

    @Test fun aNewReceiverCannotReplayTheOldReceiversAcknowledgment() {
        val current = snapshot()
        val update = command(current, mapOf("live.volume" to 4))
        val old = PhoneControlSession()
        old.receive(update, { current }) {}
        val replacement = PhoneControlSession()
        assertNull(replacement.acknowledgment)
        assertEquals("rejected", replacement.receive(update, { current.copy(enabled = false) }) { fail() }?.status)
    }
}
