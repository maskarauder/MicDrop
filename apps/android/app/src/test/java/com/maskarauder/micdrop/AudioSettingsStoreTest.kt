package com.maskarauder.micdrop

import android.media.AudioDeviceInfo
import org.junit.Assert.*
import org.junit.Test

// These tests drive AudioSettingsStore, the Context-free core that every
// AppAudioSettings call delegates to, over an in-memory map with the same write
// rule as its SharedPreferences editor (a null value removes its key). The port
// lookups stand in for Android inventories. A masked Bluetooth choice must
// match the exact port until a stable identity is verified. MainActivity's
// idle redraw assigns AppAudioSettings.input/output directly. That call site and
// the real Android port lists still need the device reproduction.
class AudioSettingsStoreTest {
    private val address = "12:34:56:78:90:ab"
    private val other = "ab:90:78:56:34:12"
    private val a2dp = AudioDeviceInfo.TYPE_BLUETOOTH_A2DP
    private val sco = AudioDeviceInfo.TYPE_BLUETOOTH_SCO
    private val speaker = OutputDevice(2, AudioDeviceInfo.TYPE_BUILTIN_SPEAKER, true)
    private val wired = OutputDevice(7, AudioDeviceInfo.TYPE_WIRED_HEADSET, true)
    private val usb = OutputDevice(8, AudioDeviceInfo.TYPE_USB_HEADSET, true, "card=1;device=0")
    private val usbOther = OutputDevice(11, AudioDeviceInfo.TYPE_USB_DEVICE, true, "card=2;device=0")
    private val hdmi = OutputDevice(9, AudioDeviceInfo.TYPE_HDMI, true)
    private val headset = OutputDevice(20, a2dp, true, address)
    private val outputs = listOf(speaker, wired, usb, usbOther, hdmi, headset)
    private val phoneMic = MicrophoneDevice(1, AudioDeviceInfo.TYPE_BUILTIN_MIC, true)
    private val wiredMic = MicrophoneDevice(9, AudioDeviceInfo.TYPE_WIRED_HEADSET, true)
    private val usbMic = MicrophoneDevice(10, AudioDeviceInfo.TYPE_USB_HEADSET, true)
    private val usbMicOther = MicrophoneDevice(12, AudioDeviceInfo.TYPE_USB_DEVICE, true)
    private val headsetSink = MicrophoneDevice(30, sco, false, address)
    private val inputs = listOf(phoneMic, wiredMic, usbMic, usbMicOther, headsetSink)

    private class Preferences(var fields: Map<String, Any?> = emptyMap()) {
        val store = AudioSettingsStore({ fields }) { changes -> fields = (fields + changes).filterValues { it != null } }
        // Process death: the same saved fields, nothing in memory.
        fun restart() = Preferences(fields)
    }

    private fun Preferences.output(devices: List<OutputDevice> = outputs): OutputSelection =
        store.output { if (it.maskedPort) it.checkMaskedPort(devices) else it.refresh(devices) }
    private fun Preferences.input(devices: List<MicrophoneDevice> = inputs): MicrophoneSelection = store.input { selection ->
        if (selection.maskedPort) selection.checkMaskedPort(devices)
        else if (selection.kind.bluetooth) selection.refreshBluetooth(devices)
        else selection.takeIf { it.resolveInput(devices) != null }
    }

    private fun chosen(device: OutputDevice) =
        OutputSelection(requireNotNull(OutputKind.forType(device.type)), device.id, device.type, device.address)
    private fun chosen(device: MicrophoneDevice, leStereo: Boolean = true) =
        MicrophoneSelection(requireNotNull(MicrophoneKind.forType(device.type)), device.id, device.type, leStereo)
    private fun headsetMic() = MicrophoneSelection(MicrophoneKind.SCO, 30, sco, headsetEndpoint = HeadsetEndpoint(headsetSink))

    @Test fun nextConnectionPickersOfferOnlyRecoverableBluetoothChoices() {
        for (value in listOf("", "group:1", "02:00:00:00:00:00", "00:00:00:00:00:00",
                "XX:XX:XX:XX:90:AB", address)) {
            val canSave = value == address || value == "XX:XX:XX:XX:90:AB"
            for (type in listOf(sco, AudioDeviceInfo.TYPE_BLE_HEADSET)) {
                val sink = headsetSink.copy(address = value, type = type)
                val mic = chosen(sink).copy(headsetEndpoint = HeadsetEndpoint(sink))
                assertEquals(canSave, mic.canSaveChoice)
                val prefs = Preferences()
                prefs.store.selectInput(mic)
                assertEquals(canSave, prefs.input(listOf(sink)).deviceId == sink.id)
            }
            for (type in listOf(a2dp, AudioDeviceInfo.TYPE_BLE_SPEAKER, AudioDeviceInfo.TYPE_HEARING_AID)) {
                val sink = headset.copy(address = value, type = type)
                val output = chosen(sink)
                assertEquals(canSave, output.canSaveChoice)
                val prefs = Preferences()
                prefs.store.selectOutput(output)
                assertEquals(canSave, prefs.output(listOf(sink)).deviceId == sink.id)
            }
        }
        assertTrue(MicrophoneSelection().canSaveChoice)
        assertTrue(chosen(usbMic).canSaveChoice)
        assertTrue(OutputSelection().canSaveChoice)
        assertTrue(chosen(wired).canSaveChoice)
    }

    @Test fun aWiredOutputChosenWhileIdleStaysBoundThroughConnect() {
        val prefs = Preferences()
        val selected = chosen(wired)
        prefs.store.selectOutput(selected)
        // The defect: the saved fields alone restore only the kind, which no port matches.
        val cold = prefs.restart().output()
        assertEquals(OutputSelection(OutputKind.WIRED, -1), cold)
        assertNull(cold.refresh(outputs))
        repeat(3) { assertEquals(selected, prefs.output()) } // Idle redraws.
        // Phone toggles and Windows applies update other options; the port stays.
        prefs.store.update { it.copy(outputEnabled = false, echoCancellation = true) }
        val current = prefs.output()
        assertEquals(selected, current)
        assertEquals(wired, current.resolve(outputs))
        // Connect's checkOutputChoice: same kind as saved, and the exact port refreshes.
        assertFalse(prefs.store.load().needsOutputSelection(current))
        assertEquals(current, current.refresh(outputs, revealAddress = true))
    }

    @Test fun usbAndOtherDirectOutputsComeBackAsTheExactPort() {
        for (device in listOf(usb, usbOther, hdmi)) {
            val prefs = Preferences()
            prefs.store.selectOutput(chosen(device))
            assertEquals(chosen(device), prefs.output())
            prefs.store.update { it.copy(microphoneEnabled = true, noiseReduction = true) }
            assertEquals(device, prefs.output().resolve(outputs))
        }
    }

    @Test fun wiredAndUsbMicrophonesStayBoundAndFollowTheSavedStereoOption() {
        for (device in listOf(wiredMic, usbMic)) {
            val prefs = Preferences()
            val selected = chosen(device)
            prefs.store.selectInput(selected)
            assertEquals(-1, prefs.restart().input().deviceId)
            repeat(3) { assertEquals(selected, prefs.input()) }
            assertEquals(device, prefs.input().resolveInput(inputs))
            prefs.store.update { it.copy(microphoneEnabled = true) }
            // Connect: the kind check passes and the exact port still resolves.
            val current = prefs.input()
            assertFalse(prefs.store.load().needsInputSelection(current))
            assertEquals(device, current.resolveInput(inputs))
            // Windows can edit LE stereo alone; the same port stays chosen.
            prefs.store.update { it.copy(leStereo = false) }
            assertEquals(selected.copy(leStereo = false), prefs.input())
        }
    }

    @Test fun reselectingTheCurrentDirectMicIgnoresAWindowsEditToTheNextLeProfile() {
        for (mic in listOf(MicrophoneSelection(), chosen(wiredMic), chosen(usbMic))) {
            for (stereo in listOf(true, false)) {
                val prefs = Preferences()
                prefs.store.selectInput(mic.copy(leStereo = stereo))
                val active = prefs.input()
                prefs.store.update { it.copy(leStereo = !stereo) }
                // The phone picker uses the latest saved flag, even on a non-LE row.
                val picked = mic.copy(leStereo = prefs.store.load().leStereo)
                assertNotEquals(active, picked)
                assertTrue(picked.sameInputRoute(active))
                assertEquals(picked, prefs.input())
            }
        }
    }

    @Test fun inputReselectionStillDistinguishesPortsHeadsetChoicesAndRealLeChanges() {
        val usb = chosen(usbMic)
        val picked = usb.copy(leStereo = false)
        assertFalse(picked.sameInputRoute(usb.copy(deviceId = usbMicOther.id)))
        assertFalse(picked.sameInputRoute(usb.copy(deviceType = usbMicOther.type)))
        val removed = RemovedAudioPort(usbMic.id, usbMic.type, source = true, sink = false)
        assertFalse(picked.sameInputRoute(usb.afterRemoval(listOf(removed))))

        val classic = headsetMic()
        assertTrue(classic.copy(leStereo = false).sameInputRoute(classic))
        // A fresh picker choice may reuse the port. Keep its separate endpoint.
        assertFalse(headsetMic().sameInputRoute(classic))
        val sink = headsetSink.copy(type = AudioDeviceInfo.TYPE_BLE_HEADSET)
        val le = chosen(sink).copy(headsetEndpoint = HeadsetEndpoint(sink))
        assertTrue(le.copy().sameInputRoute(le))
        assertFalse(le.copy(leStereo = false).sameInputRoute(le))
        assertFalse(le.sameInputRoute(le.copy(leStereo = false)))
    }

    @Test fun aLaterSaveOfAnotherPortOfTheSameKindIsAdopted() {
        // Windows phone control and the services save the concrete port they chose.
        val prefs = Preferences()
        prefs.store.selectOutput(chosen(usb))
        prefs.store.selectOutput(chosen(usbOther))
        assertEquals(usbOther, prefs.output().resolve(outputs))
        prefs.store.selectOutput(chosen(usb))
        assertEquals(usb, prefs.output().resolve(outputs))
        val mic = Preferences()
        mic.store.selectInput(chosen(usbMic))
        mic.store.selectInput(chosen(usbMicOther))
        assertEquals(chosen(usbMicOther), mic.input())
    }

    @Test fun aWiredOrUsbPortSavedByWindowsIsResolvableForConnect() {
        val prefs = Preferences()
        prefs.store.selectOutput(OutputSelection())
        assertEquals(OutputSelection(), prefs.output())
        prefs.store.selectOutput(chosen(usb)) // While the phone shows the default output.
        assertEquals(chosen(usb), prefs.output())
        assertFalse(prefs.store.load().needsOutputSelection(prefs.output()))
        assertEquals(usb, prefs.output().resolve(outputs))
        val mic = Preferences()
        mic.store.selectInput(chosen(wiredMic))
        assertEquals(chosen(wiredMic), mic.input())
    }

    @Test fun aSaveOfAnotherOutputReplacesTheHeldPort() {
        val bluetooth = OutputSelection(OutputKind.BLUETOOTH, 20, a2dp, address)
        for ((edit, expected) in listOf(OutputSelection() to OutputSelection(),
                OutputSelection.restored(OutputKind.PHONE) to OutputSelection.restored(OutputKind.PHONE),
                OutputSelection.fallbackSpeaker() to OutputSelection(), bluetooth to bluetooth,
                chosen(usb) to chosen(usb), OutputSelection(OutputKind.WIRED, -1) to OutputSelection(OutputKind.WIRED, -1))) {
            val prefs = Preferences()
            prefs.store.selectOutput(chosen(wired))
            prefs.store.selectOutput(edit)
            assertEquals(expected, prefs.output())
        }
    }

    @Test fun aSaveOfAnotherInputReplacesTheHeldPort() {
        for (edit in listOf(chosen(usbMic), MicrophoneSelection(), headsetMic(),
                MicrophoneSelection(MicrophoneKind.WIRED, -1, 0))) {
            val prefs = Preferences()
            prefs.store.selectInput(chosen(wiredMic))
            prefs.store.selectInput(edit)
            val loaded = prefs.input()
            assertEquals(edit.kind, loaded.kind)
            assertEquals(edit.deviceId, loaded.deviceId)
        }
    }

    @Test fun bluetoothChoicesStillFollowTheSavedIdentity() {
        val prefs = Preferences()
        prefs.store.selectOutput(OutputSelection(OutputKind.BLUETOOTH, 20, a2dp, address))
        assertEquals(21, prefs.output(outputs - headset + OutputDevice(21, a2dp, true, address)).deviceId)
        assertEquals(-1, prefs.output(outputs - headset + OutputDevice(22, a2dp, true, other)).deviceId)
        val mic = Preferences()
        mic.store.selectInput(headsetMic())
        assertEquals(30, mic.input().deviceId)
        assertEquals(31, mic.input(inputs - headsetSink + MicrophoneDevice(31, sco, false, address)).deviceId)
        // Bare IDs and empty addresses do not identify a Bluetooth choice.
        val unstable = OutputDevice(20, a2dp, true)
        prefs.store.selectOutput(OutputSelection(OutputKind.BLUETOOTH, 20, a2dp))
        assertEquals(OutputSelection(OutputKind.BLUETOOTH, -1), prefs.output(outputs - headset + unstable))
        mic.store.selectInput(MicrophoneSelection(MicrophoneKind.SCO, 30, sco))
        assertEquals(-1, mic.input(inputs - headsetSink + MicrophoneDevice(30, sco, false)).deviceId)
    }

    @Test fun phoneSpeakerDefaultAndBuiltInMicrophoneAreUnchanged() {
        val prefs = Preferences()
        prefs.store.selectOutput(chosen(speaker))
        assertEquals(OutputSelection.restored(OutputKind.PHONE), prefs.output())
        prefs.store.selectOutput(OutputSelection.fallbackSpeaker())
        assertEquals(OutputSelection(), prefs.output())
        prefs.store.selectInput(chosen(phoneMic))
        assertEquals(MicrophoneSelection(), prefs.input())
    }

    @Test fun firstNearbyGrantCanVerifyTheSameHeadsetChosenBeforePermission() {
        for (type in listOf(sco, AudioDeviceInfo.TYPE_BLE_HEADSET)) {
            val prefs = Preferences()
            val masked = headsetSink.copy(type = type, address = "XX:XX:XX:XX:90:AB")
            val selected = chosen(masked).copy(headsetEndpoint = HeadsetEndpoint(masked))
            prefs.store.selectInput(selected)
            assertEquals(setOf("preferredInputKind", "leStereo"), prefs.fields.keys)
            prefs.store.update { it.copy(microphoneEnabled = true, leStereo = false) }
            val visible = masked.copy(address = address)
            // Idle redraws occur before Connect can ask for Nearby devices.
            val redraw = prefs.input(listOf(masked))
            assertFalse(prefs.store.load().needsInputSelection(redraw))
            val granted = redraw.refreshBluetooth(listOf(visible), revealAddress = true)
            assertEquals(masked.id, granted?.deviceId)
            assertFalse(checkNotNull(granted).leStereo)
            assertEquals(address, granted.headsetEndpoint?.addressForStorage(type))
            // A redraw after returning from Settings or the service's sameDevice
            // check can still see the choice, without learning an identity.
            val shown = prefs.input(listOf(visible))
            assertTrue(shown.sameDevice(granted))
            assertFalse(checkNotNull(shown.headsetEndpoint).hasStableAddress)
            assertFalse(prefs.fields.containsKey("inputBluetoothAddress"))
            assertEquals(-1, prefs.restart().input(listOf(visible)).deviceId)
            prefs.store.selectInput(granted)
            assertEquals(address, prefs.fields["inputBluetoothAddress"])
            assertEquals(31, prefs.restart().input(listOf(visible.copy(id = 31))).deviceId)
        }
    }

    @Test fun aSavedNextConnectionMediaChoiceCanWaitForNearbyPermission() {
        val prefs = Preferences()
        val masked = headset.copy(address = "XX:XX:XX:XX:90:AB")
        val selection = chosen(masked)
        assertEquals(OutputRoute.SAVE, PhoneOutputControl.route(PhoneLiveSettings(3), selection))
        prefs.store.selectOutput(selection)
        assertEquals(setOf("preferredOutputKind"), prefs.fields.keys)
        val redraw = prefs.output(listOf(masked))
        assertEquals(address, redraw.refresh(listOf(headset), revealAddress = true)?.address)
        assertEquals(selection, prefs.output(listOf(headset)))
        assertEquals(-1, prefs.restart().output().deviceId)
    }

    @Test fun verifiedMediaOutputSurvivesTheFirstPermissionGrantAndANewProcess() {
        for (type in listOf(a2dp, AudioDeviceInfo.TYPE_BLE_HEADSET, AudioDeviceInfo.TYPE_BLE_SPEAKER,
                AudioDeviceInfo.TYPE_HEARING_AID)) {
            val prefs = Preferences()
            val visible = headset.copy(type = type)
            val masked = visible.copy(address = "XX:XX:XX:XX:90:AB")
            prefs.store.selectOutput(chosen(masked))
            val original = prefs.output(listOf(masked))
            val granted = checkNotNull(original.refresh(listOf(visible), revealAddress = true))
            // Activity preflight, service startup and worker verification each refresh the selection.
            val started = checkNotNull(granted.refresh(listOf(visible), revealAddress = true))
            val verified = checkNotNull(started.refresh(listOf(visible)))
            val saved = prefs.output(listOf(visible))
            assertEquals(setOf("preferredOutputKind"), prefs.fields.keys)
            assertEquals(chosen(visible), verified)
            assertEquals(chosen(visible).toString(), verified.toString())
            assertTrue(started.acceptsUpdate(verified))
            assertTrue(saved.acceptsOutputReport(started, verified, { true }) { true })
            prefs.store.selectOutput(verified)
            assertEquals(setOf("preferredOutputKind", "outputBluetoothType", "outputBluetoothAddress"), prefs.fields.keys)
            assertEquals(address, prefs.fields["outputBluetoothAddress"])
            assertEquals(73, prefs.restart().output(listOf(visible.copy(id = 73))).deviceId)
        }
    }

    @Test fun aLateMediaReportCannotUpgradeARevokedRemovedOrSupersededChoice() {
        val prefs = Preferences()
        val masked = headset.copy(address = "XX:XX:XX:XX:90:AB")
        prefs.store.selectOutput(chosen(masked))
        val original = prefs.output(listOf(masked))
        val granted = checkNotNull(original.refresh(outputs, revealAddress = true))
        for (permission in OutputPermissions.required(granted.kind)) {
            assertFalse(original.acceptsOutputReport(granted, granted, { it != permission }) { true })
            val permissions = OutputPermissions.required(granted.kind).toMutableSet()
            assertFalse(original.acceptsOutputReport(granted, granted, permissions::contains) {
                permissions.remove(permission)
                true
            })
        }
        assertFalse(original.acceptsOutputReport(granted, granted, { true }) { false })
        assertFalse(original.acceptsOutputReport(chosen(headset), chosen(headset), { true }) { true })
        assertFalse(original.acceptsOutputReport(granted, granted.copy(address = other), { true }) { true })
        assertFalse(original.acceptsOutputReport(granted, granted.copy(deviceId = 73), { true }) { true })
        prefs.store.devicesRemoved(listOf(RemovedAudioPort(masked.id, masked.type, false, true)))
        assertFalse(prefs.output().acceptsOutputReport(granted, granted, { true }) { true })
        for (newer in listOf(original, chosen(masked), chosen(masked.copy(id = 40)), chosen(headset.copy(address = other)),
                chosen(usb), OutputSelection(), OutputSelection.restored(OutputKind.PHONE))) {
            prefs.store.selectOutput(newer)
            val saved = prefs.output(listOf(masked.copy(id = newer.deviceId), usb, speaker))
            assertFalse(saved.acceptsOutputReport(granted, granted, { true }) { true })
        }
    }

    @Test fun cleanupRedrawsCannotReplaceTheGrantedHeadsetOnTheWayToTheService() {
        for (type in listOf(sco, AudioDeviceInfo.TYPE_BLE_HEADSET)) {
            val prefs = Preferences()
            val masked = headsetSink.copy(type = type, address = "XX:XX:XX:XX:90:AB")
            val visible = masked.copy(address = address)
            prefs.store.selectInput(chosen(masked).copy(headsetEndpoint = HeadsetEndpoint(masked)))
            val shown = prefs.input(listOf(masked))
            val granted = checkNotNull(shown.refreshBluetooth(listOf(visible), revealAddress = true))
            val devices = MicrophoneDevices(granted, OutputSelection())
            // Clearing discovery, local playback and the invitation redraws
            // the settings after permission handling but before service startup.
            repeat(3) {
                val redraw = prefs.input(listOf(visible))
                assertNull(redraw.refreshBluetooth(listOf(visible)))
            }
            // The service rechecks the route without revealing a new address.
            assertNotNull(devices.input.refreshBluetooth(listOf(visible)))
            assertNull(devices.input.refreshBluetooth(emptyList()))
            assertNull(devices.input.refreshBluetooth(listOf(visible.copy(address = other))))
            assertFalse(prefs.fields.containsKey("inputBluetoothAddress"))
        }
    }

    @Test fun duplexWithThePhoneMicKeepsTheGrantedMediaDeviceThroughCleanup() {
        val prefs = Preferences()
        val masked = headset.copy(address = "XX:XX:XX:XX:90:AB")
        prefs.store.selectOutput(chosen(masked))
        val granted = checkNotNull(prefs.output(listOf(masked)).refresh(listOf(headset), revealAddress = true))
        val devices = MicrophoneDevices(MicrophoneSelection(), granted)
        assertNull(prefs.output().refresh(outputs))
        assertNotNull(devices.output.refresh(outputs))
        assertNull(devices.output.refresh(outputs - headset))
        assertNull(devices.output.refresh(outputs - headset + headset.copy(address = other)))
        assertFalse(prefs.fields.containsKey("outputBluetoothAddress"))
    }

    @Test fun switchingOffTheHeadsetMicrophoneUsesTheMediaChoiceRevealedOnThePhone() {
        val prefs = Preferences()
        val masked = headset.copy(address = "XX:XX:XX:XX:90:AB")
        prefs.store.selectOutput(chosen(masked))
        // Duplex with a headset microphone leaves the media choice dormant.
        val current = prefs.output(listOf(masked))
        assertNull(current.refresh(outputs))
        val revealed = checkNotNull(current.refresh(outputs, revealAddress = true))
        for (input in listOf(phoneMic, wiredMic, usbMic)) {
            val devices = MicrophoneDevices(chosen(input), revealed)
            val switched = devices.outputForInputSwitch(StreamMode.DUPLEX, current, { true }) { it.refresh(outputs) }
            assertSame(revealed, switched)
            assertTrue(current.acceptsOutputReport(revealed, checkNotNull(switched), { true }) { true })
        }
        assertFalse(prefs.fields.containsKey("outputBluetoothAddress"))
    }

    @Test fun aLateInputSwitchCannotReviveAnotherMediaChoiceOrOutliveNearbyPermission() {
        val current = chosen(headset.copy(address = "XX:XX:XX:XX:90:AB"))
        val revealed = checkNotNull(current.refresh(outputs, revealAddress = true))
        val devices = MicrophoneDevices(MicrophoneSelection(), revealed)
        for (otherChoice in listOf(current.copy(), chosen(usb), OutputSelection(), chosen(headset.copy(address = other))))
            assertNull(devices.outputForInputSwitch(StreamMode.DUPLEX, otherChoice, { true }) { it.refresh(outputs) })
        for (available in listOf(outputs - headset, outputs - headset + headset.copy(id = 71),
                outputs - headset + headset.copy(address = other)))
            assertNull(devices.outputForInputSwitch(StreamMode.DUPLEX, current, { true }) { it.refresh(available) })
        for (permission in OutputPermissions.required(current.kind)) {
            assertNull(devices.outputForInputSwitch(StreamMode.DUPLEX, current, { it != permission }) { it.refresh(outputs) })
            val granted = OutputPermissions.required(current.kind).toMutableSet()
            assertNull(devices.outputForInputSwitch(StreamMode.DUPLEX, current, granted::contains) {
                granted.remove(permission)
                it.refresh(outputs)
            })
        }
    }

    @Test fun switchingWhenMediaIsUnusedDoesNotResolveOrPromptForMedia() {
        val current = chosen(headset.copy(address = "XX:XX:XX:XX:90:AB"))
        for ((mode, input) in listOf(StreamMode.MICROPHONE to MicrophoneSelection(), StreamMode.DUPLEX to headsetMic())) {
            val devices = MicrophoneDevices(input, OutputSelection())
            assertSame(current, devices.outputForInputSwitch(mode, current, { error("permission") }) { error("lookup") })
        }
        val wiredOutput = chosen(wired)
        val devices = MicrophoneDevices(MicrophoneSelection(), wiredOutput)
        assertSame(wiredOutput, devices.outputForInputSwitch(StreamMode.DUPLEX, wiredOutput,
            { error("permission") }) { it.refresh(outputs) })
    }

    @Test fun duplexResumeUsesTheGrantedOutputOnlyForItsOwnHeldChoiceAndVerifiedReport() {
        val prefs = Preferences()
        val masked = headset.copy(address = "XX:XX:XX:XX:90:AB")
        prefs.store.selectOutput(chosen(masked))
        val current = prefs.output(listOf(masked))
        val granted = checkNotNull(current.refresh(outputs, revealAddress = true))
        val paused = MicrophoneView(SessionView(SessionPhase.PAUSED, outputSelection = current), mode = StreamMode.DUPLEX)
        val resolved = checkNotNull(paused.pendingResumeOutput(granted, { true }) { it.refresh(outputs) })
        assertSame(granted, resolved)
        assertFalse(prefs.fields.containsKey("outputBluetoothAddress"))
        for (replacement in listOf(current.copy(), chosen(usb), chosen(headset.copy(address = other)), OutputSelection())) {
            val changed = paused.copy(session = paused.session.copy(outputSelection = replacement))
            assertNull(changed.pendingResumeOutput(granted, { true }) { it.refresh(outputs) })
        }
        assertNull(paused.pendingResumeOutput(granted, { true }) { it.refresh(outputs - headset) })
        assertNull(paused.pendingResumeOutput(granted, { true }) { it.refresh(outputs - headset + headset.copy(id = 71)) })
        assertTrue(prefs.output().acceptsOutputReport(resolved, resolved, { true }) { true })
        prefs.store.selectOutput(resolved)
        val moved = listOf(headset.copy(id = 71))
        val stable = paused.copy(session = paused.session.copy(outputSelection = resolved))
        assertEquals(71, stable.pendingResumeOutput(granted, { true }) { it.refresh(moved) }?.deviceId)
        assertEquals(71, prefs.restart().output(moved).deviceId)
    }

    @Test fun resumePermissionCannotOutliveEitherRequiredPortOrTheLatestPermissionCheck() {
        val current = chosen(headset)
        val paused = MicrophoneView(SessionView(SessionPhase.INTERRUPTED, outputSelection = current), mode = StreamMode.DUPLEX)
        for (view in listOf(paused.copy(input = MicrophoneSelection(MicrophoneKind.WIRED, -1, 0)),
                paused.copy(input = headsetMic()), paused.copy(session = paused.session.copy(phase = SessionPhase.PAUSING)),
                paused.copy(session = paused.session.copy(phase = SessionPhase.STOPPING))))
            assertNull(view.pendingResumeOutput(current, { true }) { it.refresh(outputs) })
        val granted = OutputPermissions.required(current.kind).toMutableSet()
        assertNull(paused.pendingResumeOutput(current, granted::contains) {
            granted.clear()
            it.refresh(outputs)
        })
    }

    @Test fun maskedPortsAreForgottenOnRemovalAmbiguityOrReplacement() {
        val masked = headsetSink.copy(address = "XX:XX:XX:XX:90:AB")
        val mic = chosen(masked).copy(headsetEndpoint = HeadsetEndpoint(masked))
        for (devices in listOf(emptyList(), listOf(masked, masked), listOf(masked.copy(id = 31)),
            listOf(masked.copy(type = AudioDeviceInfo.TYPE_BLE_HEADSET)), listOf(masked.copy(source = true)),
            listOf(masked.copy(address = other)), listOf(masked.copy(address = "XX:XX:XX:XX:11:22")))) {
            val prefs = Preferences()
            prefs.store.selectInput(mic)
            assertEquals(-1, prefs.input(devices).deviceId)
            assertEquals(-1, prefs.input(listOf(masked)).deviceId)
        }
        val media = headset.copy(address = masked.address)
        for (devices in listOf(emptyList(), listOf(media, media), listOf(media.copy(id = 21)),
            listOf(media.copy(type = AudioDeviceInfo.TYPE_BLE_HEADSET)), listOf(media.copy(sink = false)),
            listOf(media.copy(address = other)), listOf(media.copy(address = "XX:XX:XX:XX:11:22")))) {
            val prefs = Preferences()
            prefs.store.selectOutput(chosen(media))
            assertEquals(-1, prefs.output(devices).deviceId)
            assertEquals(-1, prefs.output(listOf(media)).deviceId)
        }
    }

    @Test fun aDelayedSessionReportCannotReplaceANewerMaskedChoiceOnTheSamePort() {
        val prefs = Preferences()
        val masked = headsetSink.copy(address = "XX:XX:XX:XX:90:AB")
        val choice = chosen(masked).copy(headsetEndpoint = HeadsetEndpoint(masked))
        prefs.store.selectInput(choice)
        val saved = prefs.input(listOf(masked))
        val verified = checkNotNull(saved.refreshBluetooth(listOf(headsetSink), revealAddress = true))
        assertTrue(saved.acceptsInputReport(verified, verified))
        for (newChoice in listOf(masked, masked.copy(address = "XX:XX:XX:XX:11:22"))) {
            prefs.store.selectInput(chosen(newChoice).copy(headsetEndpoint = HeadsetEndpoint(newChoice)))
            val newer = prefs.input(listOf(newChoice))
            assertTrue(newer.sameDevice(verified))
            assertFalse(newer.acceptsInputReport(verified, verified))
        }
        val replacement = headsetSink.copy(address = other)
        prefs.store.selectInput(chosen(replacement).copy(headsetEndpoint = HeadsetEndpoint(replacement)))
        assertFalse(prefs.input(listOf(replacement)).acceptsInputReport(verified, verified))
        prefs.store.selectInput(verified)
        assertTrue(prefs.input().acceptsInputReport(verified, verified))
        prefs.store.selectInput(MicrophoneSelection())
        assertFalse(prefs.input().acceptsInputReport(verified, verified))
    }

    @Test fun aFailedInventoryReadIsNotAnUnplugOrPermissionToUseAnUnverifiedDevice() {
        val prefs = Preferences()
        val masked = headsetSink.copy(address = "XX:XX:XX:XX:90:AB")
        val choice = chosen(masked).copy(headsetEndpoint = HeadsetEndpoint(masked))
        val media = headset.copy(address = masked.address)
        prefs.store.selectInput(choice)
        prefs.store.selectOutput(chosen(media))
        assertEquals(-1, prefs.store.input { throw SecurityException() }.deviceId)
        assertEquals(-1, prefs.store.output { throw SecurityException() }.deviceId)
        assertEquals(choice, prefs.input(listOf(masked)))
        assertEquals(chosen(media), prefs.output(listOf(media)))
        prefs.store.update { it.copy(preferredInputKind = MicrophoneKind.BUILT_IN, preferredOutputKind = OutputKind.DEFAULT) }
        prefs.store.update { it.copy(preferredInputKind = choice.kind, preferredOutputKind = chosen(media).kind) }
        assertEquals(-1, prefs.input(listOf(masked)).deviceId)
        assertEquals(-1, prefs.output(listOf(media)).deviceId)
    }

    @Test fun anUnpluggedPortIsForgottenAndAReplugIsNeverBoundSilently() {
        val prefs = Preferences()
        prefs.store.selectOutput(chosen(wired))
        val unplugged = outputs - wired
        val after = prefs.output(unplugged)
        assertEquals(OutputSelection(OutputKind.WIRED, -1), after)
        assertNull(after.refresh(unplugged)) // Connect asks for the output again.
        // Forgotten: not even a port with the original ID is bound again.
        assertEquals(OutputSelection(OutputKind.WIRED, -1), prefs.output())
        val replugged = unplugged + wired.copy(id = 12)
        assertEquals(OutputSelection(OutputKind.WIRED, -1), prefs.output(replugged))
        prefs.store.selectOutput(chosen(wired.copy(id = 12))) // A new explicit choice binds it.
        assertEquals(12, prefs.output(replugged).deviceId)

        val mic = Preferences()
        mic.store.selectInput(chosen(wiredMic))
        assertEquals(MicrophoneSelection(MicrophoneKind.WIRED, -1, 0), mic.input(inputs - wiredMic))
        assertEquals(MicrophoneSelection(MicrophoneKind.WIRED, -1, 0), mic.input())
    }

    @Test fun aRemovalWhileWaitingForPermissionOrPairingBreaksPortContinuityEvenWithoutAnIdleRead() {
        val masked = headsetSink.copy(address = "XX:XX:XX:XX:90:AB")
        for (device in listOf(wiredMic, usbMic, masked, masked.copy(type = AudioDeviceInfo.TYPE_BLE_HEADSET))) {
            val prefs = Preferences()
            val selected = chosen(device, leStereo = false).copy(
                headsetEndpoint = if (device.source) null else HeadsetEndpoint(device))
            prefs.store.selectInput(selected)
            val saved = prefs.fields
            // The next enumeration already has a replacement at the same ID.
            // Even a matching Bluetooth suffix no longer proves continuity.
            val replacement = if (device.source) device else device.copy(address = address)
            val current = listOf(phoneMic, replacement)
            val removed = listOf(RemovedAudioPort(device.id, device.type, device.source, !device.source))
            prefs.store.devicesRemoved(removed)
            val pending = selected.afterRemoval(removed)
            assertEquals(MicrophoneSelection(selected.kind, -1, 0, leStereo = false), pending)
            assertNull(pending.resolveInput(current))
            assertNull(pending.refreshBluetooth(current, revealAddress = true))
            assertEquals(pending, prefs.input(current))
            assertEquals(saved, prefs.fields)
            prefs.store.selectInput(selected)
            assertEquals(selected, prefs.input(current))
        }
    }

    @Test fun unrelatedRemovalsKeepTheOriginalChoiceAcrossPermissionChangesAndVerifiedReconnections() {
        val masked = headsetSink.copy(address = "XX:XX:XX:XX:90:AB")
        for (device in listOf(usbMic, masked)) {
            val prefs = Preferences()
            val selected = chosen(device).copy(headsetEndpoint = if (device.source) null else HeadsetEndpoint(device))
            prefs.store.selectInput(selected)
            val port = RemovedAudioPort(device.id, device.type, device.source, !device.source)
            val unrelated = listOf(port.copy(id = 77), port.copy(type = wiredMic.type),
                port.copy(source = !device.source, sink = device.source))
            prefs.store.devicesRemoved(unrelated)
            assertSame(selected, selected.afterRemoval(unrelated))
            assertEquals(selected, prefs.input(listOf(usbMic, headsetSink)))
        }
        val stable = headsetMic()
        val prefs = Preferences()
        prefs.store.selectInput(stable)
        val removed = inputs.map { RemovedAudioPort(it.id, it.type, it.source, !it.source) }
        prefs.store.devicesRemoved(removed)
        assertSame(stable, stable.afterRemoval(removed))
        assertEquals(83, prefs.input(listOf(headsetSink.copy(id = 83))).deviceId)
        assertEquals(MicrophoneSelection(), MicrophoneSelection().afterRemoval(removed))
    }

    @Test fun openDeviceListsRetireWhenTheirSessionEndsOrRestarts() {
        val idle = OutputPermissionScope(null, null)
        for (mode in listOf(StreamMode.DUPLEX, StreamMode.PLAYBACK)) {
            val original = OutputPermissionScope(mode, "paused")
            for (next in listOf(idle, OutputPermissionScope(mode, "resumed"), OutputPermissionScope(mode, null))) {
                val menu = AudioDeviceMenu(listOf(chosen(usb)), OutputSelection::lostPort, original)
                assertTrue(menu.keepFor(original.copy()))
                assertEquals(chosen(usb), menu.selection(0))
                assertFalse(menu.keepFor(next))
                assertNull(menu.selection(0))
            }
        }
        val input = chosen(usbMic)
        val menu = AudioDeviceMenu(listOf(input), MicrophoneSelection::lostPort, idle)
        assertTrue(menu.keepFor(idle))
        assertFalse(menu.keepFor(OutputPermissionScope(StreamMode.DUPLEX, "active")))
        assertFalse(menu.keepFor(idle))
        assertNull(menu.selection(0))
        val fresh = AudioDeviceMenu(listOf(input), MicrophoneSelection::lostPort, idle)
        assertTrue(fresh.keepFor(idle))
        assertSame(input, fresh.selection(0))
    }

    @Test fun deviceTapRechecksTheDuplexDeadlineOnlyForItsOwnSession() {
        val scope = OutputPermissionScope(StreamMode.DUPLEX, "paused")
        fun open(owner: OutputPermissionScope) =
            AudioDeviceMenu(listOf(chosen(usb)), OutputSelection::lostPort, owner)
        val window = PauseWindow().apply { retain(0L) }
        assertTrue(open(scope).acceptsTap(scope) { window.expired(299_999L) })
        val expired = open(scope)
        assertFalse(expired.acceptsTap(scope) { window.expired(300_000L) })
        assertNull(expired.selection(0))
        assertFalse(expired.acceptsTap(scope) { error("already retired") })
        assertFalse(open(scope).acceptsTap(scope.copy(generation = "next")) { error("new session") })
        for (other in listOf(OutputPermissionScope(null, null), OutputPermissionScope(StreamMode.PLAYBACK, "play"))) {
            assertTrue(open(other).acceptsTap(other) { error("not duplex") })
        }
    }

    @Test fun missingDeviceConfirmationHasNoPortRowsButStillExpiresWithItsSession() {
        val paused = OutputPermissionScope(StreamMode.DUPLEX, "paused")
        val idle = OutputPermissionScope(null, null)
        val window = PauseWindow().apply { retain(0L) }
        assertTrue(AudioDeviceMenu.confirmation(paused).acceptsTap(paused) { window.expired(299_999L) })
        val delayed = AudioDeviceMenu.confirmation(paused)
        assertTrue(delayed.keepFor(paused))
        assertFalse(delayed.acceptsTap(paused) { window.expired(300_000L) })
        delayed.devicesRemoved(listOf(RemovedAudioPort(usb.id, usb.type, source = false, sink = true)))
        assertFalse(delayed.acceptsTap(paused) { error("expired confirmation") })
        for (current in listOf(idle, paused.copy(generation = "resumed"), paused.copy(generation = null))) {
            val stale = AudioDeviceMenu.confirmation(paused)
            assertFalse(stale.keepFor(current))
            assertFalse(stale.acceptsTap(paused) { error("previous dialog") })
        }
        val returning = AudioDeviceMenu.confirmation(idle)
        assertFalse(returning.keepFor(paused))
        assertFalse(returning.keepFor(idle))
        assertTrue(AudioDeviceMenu.confirmation(idle).acceptsTap(idle) { error("no session") })
        val fresh = AudioDeviceMenu(listOf(chosen(usb)), OutputSelection::lostPort, idle)
        assertTrue(fresh.acceptsTap(idle) { error("no session") })
        assertEquals(chosen(usb), fresh.selection(0))
    }

    @Test fun deviceDialogsCannotConfirmAnUnboundSession() {
        for (mode in StreamMode.entries) {
            val unbound = OutputPermissionScope(mode, null)
            assertFalse(AudioDeviceMenu.confirmation(unbound).keepFor(unbound))
            val menu = AudioDeviceMenu(listOf(chosen(usb)), OutputSelection::lostPort, unbound)
            assertFalse(menu.keepFor(unbound))
            assertFalse(menu.acceptsTap(unbound) { error("no owner") })
            assertNull(menu.selection(0))
        }
    }

    @Test fun aRemovedTransientSinkCannotReturnThroughASettingsReadPermissionOrAnOpenMenu() {
        val masked = headset.copy(address = "XX:XX:XX:XX:90:AB")
        for (device in listOf(usb, wired, hdmi, masked, masked.copy(type = AudioDeviceInfo.TYPE_BLE_HEADSET),
                masked.copy(type = AudioDeviceInfo.TYPE_HEARING_AID))) {
            val prefs = Preferences()
            val choice = chosen(device)
            val other = choice.copy(deviceId = 45)
            val port = RemovedAudioPort(device.id, device.type, source = false, sink = true)
            val current = listOf(speaker, if (choice.kind.bluetooth) device.copy(address = address) else device)
            val rows = listOf(choice, other, OutputSelection(), chosen(speaker), OutputSelection.fallbackSpeaker())
            val menu = AudioDeviceMenu(rows, OutputSelection::lostPort)
            prefs.store.selectOutput(choice)
            val saved = prefs.fields
            val unrelated = listOf(port.copy(source = true, sink = false), port.copy(type = speaker.type),
                port.copy(id = 77), RemovedAudioPort(speaker.id, speaker.type, false, true))
            menu.devicesRemoved(unrelated)
            prefs.store.devicesRemoved(unrelated)
            rows.forEachIndexed { index, row -> assertSame(row, menu.selection(index)) }
            assertEquals(choice, prefs.output(current))

            val removed = listOf(port)
            menu.devicesRemoved(removed)
            prefs.store.devicesRemoved(removed)
            assertNull(menu.selection(0))
            for (index in 1..rows.lastIndex) assertSame(rows[index], menu.selection(index))
            val pending = choice.afterRemoval(removed)
            assertTrue(pending.requiresReselection)
            assertNull(pending.refresh(current, revealAddress = true))
            assertEquals(pending, prefs.output(current))
            assertEquals(saved, prefs.fields)
            val reopened = AudioDeviceMenu(rows, OutputSelection::lostPort)
            prefs.store.selectOutput(checkNotNull(reopened.selection(0)))
            assertEquals(choice, prefs.output(current))
        }
    }

    @Test fun removingOneSinkDoesNotResetALaterSaveOrAStableBluetoothChoice() {
        val prefs = Preferences()
        val removed = listOf(RemovedAudioPort(usb.id, usb.type, false, true),
            RemovedAudioPort(headset.id, headset.type, false, true))
        prefs.store.selectOutput(chosen(usb))
        prefs.store.selectOutput(chosen(usbOther))
        prefs.store.devicesRemoved(removed)
        assertEquals(chosen(usbOther), prefs.output())
        val stable = chosen(headset)
        prefs.store.selectOutput(stable)
        prefs.store.devicesRemoved(removed)
        assertSame(stable, stable.afterRemoval(removed))
        assertEquals(74, prefs.output(listOf(headset.copy(id = 74))).deviceId)
        assertFalse(stable.copy(deviceId = -1).requiresReselection)
        assertTrue(stable.copy(address = "").afterRemoval(removed).requiresReselection)
    }

    @Test fun aRestoredPlaybackCardCannotRebindAForgottenOrSupersededPort() {
        val masked = headset.copy(address = "XX:XX:XX:XX:90:AB")
        for (device in listOf(usb, wired, hdmi, masked, masked.copy(type = AudioDeviceInfo.TYPE_BLE_HEADSET))) {
            val prefs = Preferences()
            val prior = chosen(device)
            val devices = listOf(device, speaker)
            prefs.store.selectOutput(prior)
            assertSame(prior, prior.afterServiceRestart(prefs.output(devices)))
            prefs.store.devicesRemoved(listOf(RemovedAudioPort(device.id, device.type, false, true)))
            // The stale process snapshot still names the ID now used by a replacement.
            val restored = prior.afterServiceRestart(prefs.output(devices))
            assertEquals(OutputSelection(prior.kind, -1), restored)
            assertNull(restored.refresh(devices, revealAddress = true))
            assertEquals(restored, prior.afterServiceRestart(prior.copy(deviceId = 74)))
            assertEquals(restored, prior.afterServiceRestart(OutputSelection()))
            assertEquals(restored, restored.afterServiceRestart(prior))
        }
        for (prior in listOf(chosen(headset), chosen(speaker), OutputSelection.fallbackSpeaker())) {
            assertSame(prior, prior.afterServiceRestart(chosen(wired)))
        }
        assertEquals(chosen(usb), OutputSelection().afterServiceRestart(chosen(usb)))
    }

    @Test fun aKindChangeThroughUpdateClearsTheHeldPort() {
        val prefs = Preferences()
        prefs.store.selectOutput(chosen(wired))
        prefs.store.selectInput(chosen(wiredMic))
        prefs.store.update { it.copy(preferredOutputKind = OutputKind.DEFAULT, preferredInputKind = MicrophoneKind.BUILT_IN) }
        prefs.store.update { it.copy(preferredOutputKind = OutputKind.WIRED, preferredInputKind = MicrophoneKind.WIRED) }
        assertEquals(OutputSelection(OutputKind.WIRED, -1), prefs.output())
        assertEquals(-1, prefs.input().deviceId)
    }

    @Test fun noPortIdIsSavedAndANewProcessHasOnlyTheKind() {
        for (device in listOf(wired, usb, hdmi)) {
            val prefs = Preferences()
            prefs.store.selectOutput(chosen(device))
            assertEquals(setOf("preferredOutputKind"), prefs.fields.keys)
            assertEquals(chosen(device), prefs.output())
            assertEquals(OutputSelection(chosen(device).kind, -1), prefs.restart().output())
        }
        for (device in listOf(wiredMic, usbMic)) {
            val prefs = Preferences()
            prefs.store.selectInput(chosen(device))
            assertEquals(setOf("preferredInputKind", "leStereo"), prefs.fields.keys)
            assertEquals(-1, prefs.restart().input().deviceId)
        }
    }

    @Test fun aFailedDeviceQueryIsNotAnUnplug() {
        // OutputDevices.lookup and MicrophoneRouting.lookup throw when AudioManager fails.
        val prefs = Preferences()
        prefs.store.selectOutput(chosen(usb))
        var failures = 1
        assertEquals(OutputSelection(OutputKind.USB, -1),
            prefs.store.output { if (failures-- > 0) throw IllegalStateException("audioserver") else it.refresh(outputs) })
        assertEquals(chosen(usb), prefs.output())
        val mic = Preferences()
        mic.store.selectInput(chosen(usbMic))
        failures = 2
        assertEquals(MicrophoneSelection(MicrophoneKind.USB, -1, 0),
            mic.store.input { if (failures-- > 0) throw SecurityException("audioserver") else it })
        assertEquals(chosen(usbMic), mic.input())
    }

    @Test fun aSaveMadeDuringTheLookupIsKept() {
        // A service save can land while the activity's lookup is in flight.
        val prefs = Preferences()
        prefs.store.selectOutput(chosen(usb))
        var first = true
        prefs.store.output { if (first) { first = false; prefs.store.selectOutput(chosen(usbOther)); null } else it.refresh(outputs) }
        assertEquals(chosen(usbOther), prefs.output())
        val mic = Preferences()
        mic.store.selectInput(chosen(usbMic))
        first = true
        mic.store.input { if (first) { first = false; mic.store.selectInput(chosen(usbMicOther)); null } else null }
        assertEquals(chosen(usbMicOther), mic.input())
    }

    @Test fun serviceReportsResaveOnlyWhileTheSavedChoiceIsTheSessionPort() {
        // The guards in PlaybackService/MicrophoneService.onOutputSelection and
        // onMicrophoneSelection: re-save the receiver's report only while the saved
        // choice is the session's port, never over a newer Windows save.
        val prefs = Preferences()
        prefs.store.selectOutput(chosen(usb))
        assertTrue(prefs.output().sameEndpoint(chosen(usb)))
        prefs.store.selectOutput(chosen(usb))
        assertEquals(chosen(usb), prefs.output())
        prefs.store.selectOutput(chosen(usbOther))
        assertFalse(prefs.output().sameEndpoint(chosen(usb)))
        val mic = Preferences()
        mic.store.selectInput(chosen(usbMic))
        assertTrue(mic.input().sameDevice(chosen(usbMic)))
        mic.store.selectInput(chosen(usbMic))
        assertEquals(chosen(usbMic), mic.input())
        mic.store.selectInput(chosen(usbMicOther))
        assertFalse(mic.input().sameDevice(chosen(usbMic)))
    }
}
