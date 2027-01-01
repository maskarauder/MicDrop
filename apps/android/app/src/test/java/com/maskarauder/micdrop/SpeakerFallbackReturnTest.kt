package com.maskarauder.micdrop

import android.media.AudioDeviceInfo
import org.junit.Assert.*
import org.junit.Test

class SpeakerFallbackReturnTest {
    private val bluetooth = OutputDevice(40, AudioDeviceInfo.TYPE_BLUETOOTH_A2DP, true, "synthetic-headset")
    private val phone = OutputDevice(2, AudioDeviceInfo.TYPE_BUILTIN_SPEAKER, true)
    private val temporary = OutputSelection.fallbackSpeaker()

    @Test fun aReturnDuringSpeakerVerificationInvalidatesTheOldResultBeforeTheNextPoll() {
        for (binding in listOf(false, true)) for (enabled in listOf(false, true)) {
            val inventory = BluetoothMediaInventory()
            inventory.update(listOf(phone))
            val baseline = inventory.generation
            val route = OutputRouteChange(temporary)
            val gate = AudioOutputGate(enabled, held = binding)
            val policy = DefaultOutputPolicy(temporary)
            val nativeCheck = route.ticket
            if (!binding) assertTrue(route.verified(nativeCheck))

            // Both callbacks run while the worker binds or verifies the old speaker.
            inventory.update(listOf(phone, bluetooth))
            route.acceptBluetoothReturn(inventory.generation, baseline, policy, gate)
            inventory.update(listOf(phone))
            assertFalse(route.acceptBluetoothReturn(inventory.generation, baseline, policy, gate))
            assertFalse(inventory.available)
            assertNotEquals(nativeCheck, route.ticket)
            assertFalse(route.verified(nativeCheck))
            assertTrue(gate.playbackHeld)
            assertEquals(OutputSelection(), route.selection)
            assertTrue(route.verified(route.ticket))
            gate.verified()
            policy.observe(listOf(OutputKind.PHONE))
            assertEquals(OutputPause.BLUETOOTH, policy.pause)
            policy.observe(listOf(OutputKind.BLUETOOTH))
            assertFalse(policy.held)
            assertEquals(!enabled, gate.muted)
        }
    }

    @Test fun pauseBeforeTheNextWorkerPollKeepsAnObservedBluetoothReturn() {
        val selected = requireNotNull(temporary.refresh(listOf(phone)))
        val inventory = BluetoothMediaInventory(selected.fallbackPorts)
        val route = OutputRouteChange(selected)
        val policy = DefaultOutputPolicy(selected)
        val gate = AudioOutputGate()
        assertTrue(route.verified(route.ticket))
        inventory.update(listOf(phone, bluetooth))
        route.acceptBluetoothReturn(inventory.generation, 0L, policy, gate)
        // Pause closes the worker before the service receives its selection update.
        route.stop(); policy.stop(); gate.stop()
        val protection = policy.protectSpeakerOnResume
        val retained = selected.forPlaybackResume(protection)
        assertEquals(OutputSelection(), retained)
        val resumed = DefaultOutputPolicy(retained, protection)
        resumed.observe(listOf(OutputKind.PHONE))
        assertTrue(resumed.held)
    }

    @Test fun aReturnSeenOnPlayOutlastsLossButNeverOverridesAFreshChoice() {
        val selected = requireNotNull(temporary.refresh(listOf(phone)))
        val inventory = BluetoothMediaInventory(selected.fallbackPorts)
        inventory.update(listOf(phone, bluetooth))
        inventory.update(listOf(phone))
        val route = OutputRouteChange(selected)
        val policy = DefaultOutputPolicy(selected)
        val gate = AudioOutputGate()
        assertTrue(route.acceptBluetoothReturn(inventory.generation, 0L, policy, gate))
        assertTrue(policy.protectSpeakerOnResume)
        val baseline = inventory.generation
        assertTrue(route.request(temporary))
        policy.select(temporary)
        assertFalse(route.acceptBluetoothReturn(inventory.generation, baseline, policy, gate))
        assertFalse(policy.protectSpeakerOnResume)
        val pin = OutputSelection.restored(OutputKind.PHONE)
        assertTrue(route.request(pin))
        inventory.update(listOf(phone, bluetooth))
        assertFalse(route.acceptBluetoothReturn(inventory.generation, baseline, policy, gate))
        assertEquals(pin, route.selection)
    }

    @Test fun onlyAReturningBluetoothMediaInventoryAdvancesTheHandoff() {
        val inventory = BluetoothMediaInventory()
        inventory.update(listOf(phone, bluetooth.copy(sink = false),
            bluetooth.copy(type = AudioDeviceInfo.TYPE_BLUETOOTH_SCO)))
        assertFalse(inventory.available)
        assertEquals(0L, inventory.generation)
        for (type in listOf(AudioDeviceInfo.TYPE_BLUETOOTH_A2DP, AudioDeviceInfo.TYPE_BLE_HEADSET,
                AudioDeviceInfo.TYPE_BLE_SPEAKER, AudioDeviceInfo.TYPE_HEARING_AID)) {
            val next = bluetooth.copy(type = type)
            inventory.update(listOf(next, phone))
            assertTrue(inventory.available)
            val generation = inventory.generation
            inventory.update(listOf(next, phone.copy(id = 3)))
            assertEquals(generation, inventory.generation)
            inventory.update(listOf(phone))
            assertFalse(inventory.available)
            assertEquals(generation, inventory.generation)
            inventory.update(listOf(next, phone))
            assertEquals(generation + 1, inventory.generation)
        }
    }

    @Test fun temporarySpeakerReturnsToDefaultOnlyAfterANewBluetoothAvailability() {
        val inventory = BluetoothMediaInventory()
        inventory.update(listOf(bluetooth, phone))
        val baseline = inventory.generation
        val route = OutputRouteChange(temporary)
        assertFalse(route.returnToDefault(route.ticket, inventory.available && inventory.generation > baseline))
        inventory.update(listOf(phone))
        assertFalse(route.returnToDefault(route.ticket, inventory.available && inventory.generation > baseline))
        inventory.update(listOf(bluetooth, phone))
        assertTrue(route.returnToDefault(route.ticket, inventory.available && inventory.generation > baseline))
        assertEquals(OutputSelection(), route.selection)
        assertTrue(route.pending)
        assertFalse(route.returnToDefault(route.ticket, true)) // One handoff, no repeated selection.
    }

    @Test fun mediaPortsReturningWhilePausedAreDetectedBeforeSpeakerPlaybackResumes() {
        for (before in listOf(listOf(phone), listOf(phone, bluetooth))) {
            val selected = requireNotNull(temporary.refresh(before))
            val after = before + bluetooth.copy(id = 50)
            // PlaybackService refreshes the retained selection before handing
            // it to a fresh worker. The first inventory must see the return.
            val resumed = requireNotNull(selected.refresh(after))
            val inventory = BluetoothMediaInventory(resumed.fallbackPorts)
            inventory.update(after)
            val route = OutputRouteChange(resumed)
            val speaker = route.ticket
            assertTrue(route.returnToDefault(speaker, inventory.available && inventory.generation > 0))
            assertFalse(route.verified(speaker))
            assertTrue(route.pending)
            assertEquals(OutputSelection(), route.selection)
            val policy = DefaultOutputPolicy(resumed)
            policy.select(route.selection, protectSpeakerOnReturn = true)
            policy.observe(listOf(OutputKind.PHONE))
            assertEquals(OutputPause.BLUETOOTH, policy.pause)
            policy.observe(listOf(OutputKind.BLUETOOTH))
            assertFalse(policy.held)
        }
    }

    @Test fun bluetoothReturnAndLossEntirelyBetweenWorkersRetireOnlyTheTemporarySpeaker() {
        val chosen = requireNotNull(temporary.refresh(listOf(phone)))
        for (phase in listOf(SessionPhase.PAUSING, SessionPhase.PAUSED, SessionPhase.INTERRUPTED)) {
            val session = SessionLifecycle()
            val ticket = ResumeTicket("paused", ResumeTicket.fingerprint("link"), true)
            assertTrue(session.begin(ticket.id, "host"))
            assertTrue(session.pause(ticket.id, automatic = phase == SessionPhase.INTERRUPTED))
            if (phase != SessionPhase.PAUSING) assertTrue(session.finish(ticket.id, "Paused."))
            assertEquals(phase, session.view.phase)

            // Only the service gets the addition. The new worker will see a phone alone.
            val protect = session.view.protectOnPlaybackAddition(chosen, listOf(bluetooth))
            val returned = chosen.forPlaybackResume(protect)
            val removed = RemovedAudioPort(bluetooth.id, bluetooth.type, source = false, sink = true)
            val resumed = requireNotNull(returned.afterRemoval(listOf(removed)).refresh(listOf(phone)))
            val policy = DefaultOutputPolicy(resumed, protect)
            policy.observe(listOf(OutputKind.PHONE))
            assertEquals(phase.name, OutputPause.BLUETOOTH, policy.pause)
            assertEquals(OutputSelection(), resumed)
            val saved = requireNotNull(ticket.protectionUpdate(session, protect && !resumed.explicit))
            val restored = SessionLifecycle()
            assertTrue(saved.restorePause(restored, resumed))
            assertTrue(saved.keepsSpeakerProtection(restored, "link", true, resumed))
            assertFalse(session.view.protectOnPlaybackAddition(resumed, listOf(bluetooth)))
            policy.observe(listOf(OutputKind.BLUETOOTH))
            assertFalse(policy.held)
        }
    }

    @Test fun bluetoothCanReturnAndLeaveAfterWorkerAssignmentBeforeItsFirstInventory() {
        val connecting = SessionView(SessionPhase.CONNECTING)
        for (reused in listOf(false, true)) {
            val before = if (reused) listOf(phone, bluetooth) else listOf(phone)
            val selected = requireNotNull(temporary.refresh(before))
            val route = OutputRouteChange(selected)
            val original = route.ticket
            val gate = AudioOutputGate(held = true)
            val policy = DefaultOutputPolicy(selected)
            val inventory = BluetoothMediaInventory(selected.fallbackPorts)
            val removed = RemovedAudioPort(bluetooth.id, bluetooth.type, source = false, sink = true)
            val current = if (reused) selected.afterRemoval(listOf(removed)) else selected

            // Only the service was observing ports. The receiver now owns the pin.
            assertFalse(connecting.protectOnPlaybackAddition(current, listOf(bluetooth), worker = {
                route.acceptBluetoothReturn(inventory.generation, 0L, policy, gate, servicePhase = it)
            }))
            inventory.update(listOf(phone))
            assertEquals(0L, inventory.generation)
            assertFalse(route.verified(original))
            assertTrue(gate.muted)
            assertEquals(OutputSelection(), route.selection)
            assertTrue(route.verified(route.ticket))
            gate.verified()
            policy.observe(listOf(OutputKind.PHONE))
            assertEquals(OutputPause.BLUETOOTH, policy.pause)
            policy.observe(listOf(OutputKind.BLUETOOTH))
            assertFalse(policy.held)
        }
    }

    @Test fun startupReturnRequiresANewMediaSinkAndCurrentTemporaryChoice() {
        val connecting = SessionView(SessionPhase.CONNECTING)
        val selected = requireNotNull(temporary.refresh(listOf(phone, bluetooth)))
        val added = bluetooth.copy(id = 51)
        val unexpected = { _: SessionPhase -> fail("Not a new Bluetooth media sink during setup") }
        for (ports in listOf(listOf(bluetooth), listOf(added, added), listOf(added.copy(sink = false)),
                listOf(added.copy(type = AudioDeviceInfo.TYPE_BLUETOOTH_SCO))))
            assertFalse(connecting.protectOnPlaybackAddition(selected, ports, worker = unexpected))
        val pin = OutputSelection.restored(OutputKind.PHONE)
        assertFalse(connecting.protectOnPlaybackAddition(pin, listOf(added), worker = unexpected))
        for (phase in listOf(SessionPhase.ROUTE_RECOVERING, SessionPhase.STOPPING, SessionPhase.ENDED))
            assertFalse(SessionView(phase).protectOnPlaybackAddition(selected, listOf(added), worker = unexpected))

        // Even a valid addition cannot undo a newer permanent speaker choice.
        val route = OutputRouteChange(selected)
        assertTrue(route.request(pin))
        assertFalse(route.acceptBluetoothReturn(0L, 0L, DefaultOutputPolicy(pin), AudioOutputGate(),
            servicePhase = SessionPhase.CONNECTING))
        assertEquals(pin, route.selection)
    }

    @Test fun aBriefLiveReturnCanBeVisibleOnlyToTheServiceAfterSpeakerVerification() {
        for (phase in listOf(SessionPhase.PLAYING, SessionPhase.RECOVERING)) {
            val selected = requireNotNull(temporary.refresh(listOf(phone)))
            val inventory = BluetoothMediaInventory(selected.fallbackPorts)
            inventory.update(listOf(phone))
            val route = OutputRouteChange(selected)
            val ticket = route.ticket
            assertTrue(route.verified(ticket))
            val policy = DefaultOutputPolicy(selected)
            val gate = AudioOutputGate()

            // The service gets the exact port. Both worker queries see only the phone.
            assertFalse(SessionView(phase).protectOnPlaybackAddition(selected, listOf(bluetooth), worker = {
                route.acceptBluetoothReturn(inventory.generation, 0L, policy, gate, servicePhase = it)
            }))
            inventory.update(listOf(phone), bluetoothAdded = true)
            inventory.update(listOf(phone))
            assertEquals(0L, inventory.generation)
            assertNotEquals(phase.name, ticket, route.ticket)
            assertTrue(gate.muted)
            assertEquals(OutputSelection(), route.selection)
            assertTrue(route.verified(route.ticket))
            gate.verified()
            policy.observe(listOf(OutputKind.PHONE))
            assertEquals(OutputPause.BLUETOOTH, policy.pause)
            assertTrue(policy.protectSpeakerOnResume)
        }
    }

    @Test fun delayedAdditionsCannotRetireAFreshLiveSpeakerChoice() {
        val added = bluetooth.copy(id = 51)
        val selected = requireNotNull(temporary.refresh(listOf(phone, bluetooth)))
        for (phase in listOf(SessionPhase.PLAYING, SessionPhase.RECOVERING)) {
            for (ports in listOf(listOf(bluetooth), listOf(added, added), listOf(added.copy(sink = false)),
                    listOf(added.copy(type = AudioDeviceInfo.TYPE_BLUETOOTH_SCO)))) {
                assertFalse(SessionView(phase).protectOnPlaybackAddition(selected, ports, worker = {
                    fail("A pre-existing or ambiguous media port cannot end a temporary choice")
                }))
            }
            // The main-thread phase can still say PLAYING after a newer
            // speaker request, before the worker reports SWITCHING.
            val route = OutputRouteChange(selected)
            assertTrue(route.verified(route.ticket))
            val fresh = requireNotNull(temporary.refresh(listOf(phone)))
            assertTrue(route.request(fresh))
            val ticket = route.ticket
            val policy = DefaultOutputPolicy(fresh)
            val gate = AudioOutputGate(held = true)
            assertFalse(SessionView(phase).protectOnPlaybackAddition(fresh, listOf(added), worker = {
                assertFalse(route.acceptBluetoothReturn(0L, 0L, policy, gate, servicePhase = it))
            }))
            assertTrue(route.verified(ticket))
            assertSame(fresh, route.selection)
            assertFalse(policy.protectSpeakerOnResume)
            // A repair of this verified pin is not a new speaker request.
            assertTrue(route.recoverSpeaker(ticket, 1000))
            assertTrue(route.acceptBluetoothReturn(0L, 0L, policy, gate, servicePhase = phase))
            assertTrue(policy.protectSpeakerOnResume)
        }
    }

    @Test fun aTrackRestartAndLatePhaseUpdateDoNotRenewTheVerifiedSpeakerChoice() {
        val selected = requireNotNull(temporary.refresh(listOf(phone)))
        for (phase in listOf(SessionPhase.PLAYING, SessionPhase.RECOVERING, SessionPhase.SWITCHING)) {
            for (restarting in listOf(false, true)) {
                val route = OutputRouteChange(selected)
                val policy = DefaultOutputPolicy(selected)
                val gate = AudioOutputGate()
                assertTrue(route.verified(route.ticket))
                // An explicit re-selection is fresh even if it chose the same speaker.
                assertTrue(route.request(selected))
                route.trackStarted()
                fun returned() = SessionView(phase).protectOnPlaybackAddition(selected, listOf(bluetooth), worker = {
                    route.acceptBluetoothReturn(0L, 0L, policy, gate, servicePhase = it)
                })
                val request = route.ticket
                assertFalse(returned())
                assertTrue(route.verified(request))
                // A new track now belongs to an already verified choice. The
                // main thread can still show SWITCHING in either case.
                if (restarting) route.trackStarted()
                val old = route.ticket
                assertFalse(returned())
                assertNotEquals("$phase restarting=$restarting", old, route.ticket)
                assertFalse(route.verified(old))
                assertEquals(OutputSelection(), route.selection)
                assertTrue(gate.muted && policy.protectSpeakerOnResume)
            }
        }
    }

    @Test fun bluetoothCanReturnAndLeaveDuringADuplexMicrophoneReplacement() {
        val selected = requireNotNull(temporary.refresh(listOf(phone)))
        val input = MicrophoneSelection(MicrophoneKind.USB, 7, AudioDeviceInfo.TYPE_USB_HEADSET)
        val devices = MicrophoneDevices(input, selected)
        val held = requireNotNull(devices.outputForInputSwitch(StreamMode.DUPLEX, selected,
            { false }) { it.refresh(listOf(phone)) })
        assertFalse(held.protectSpeakerOnInputChange(StreamMode.DUPLEX, MicrophoneKind.BUILT_IN,
            input.kind, workerProtected = false))
        for (phase in listOf(SessionPhase.SWITCHING, SessionPhase.PAUSING, SessionPhase.PAUSED, SessionPhase.INTERRUPTED)) {
            val state = SessionLifecycle()
            assertTrue(state.begin("old", "host"))
            assertTrue(state.update("old", SessionPhase.PLAYING))
            assertTrue(state.switchRoute("old"))
            if (phase != SessionPhase.SWITCHING) {
                assertTrue(state.pause("old", automatic = phase == SessionPhase.INTERRUPTED, duplex = true))
                if (phase != SessionPhase.PAUSING) assertTrue(state.finish("old", "Paused."))
            }
            assertEquals(phase, state.view.phase)
            val protect = state.view.protectOnPlaybackAddition(held, listOf(bluetooth), replacingInput = true)
            val returned = held.forPlaybackResume(protect)
            // Only the phone remains when the replacement worker opens its media route.
            val policy = DefaultOutputPolicy(requireNotNull(returned.refresh(listOf(phone))), protect)
            policy.observe(listOf(OutputKind.PHONE))
            assertEquals(phase.name, OutputPause.BLUETOOTH, policy.pause)
            assertFalse(state.view.protectOnPlaybackAddition(returned, listOf(bluetooth), replacingInput = true))
            policy.observe(listOf(OutputKind.BLUETOOTH))
            assertFalse(policy.held)
        }
    }

    @Test fun aLateAdditionCannotOverrideALiveWorkerOrANewerSpeakerChoice() {
        val switching = SessionView(SessionPhase.SWITCHING)
        val selected = requireNotNull(temporary.refresh(listOf(phone)))
        val added = listOf(bluetooth)
        assertFalse(switching.protectOnPlaybackAddition(selected, added, replacingInput = false))
        for (phase in listOf(SessionPhase.CONNECTING, SessionPhase.PLAYING, SessionPhase.RECOVERING,
                SessionPhase.STOPPING, SessionPhase.ENDED))
            assertFalse(SessionView(phase).protectOnPlaybackAddition(selected, added, replacingInput = true))
        val newer = requireNotNull(temporary.refresh(listOf(phone, bluetooth)))
        for (choice in listOf(newer, OutputSelection.restored(OutputKind.PHONE), OutputSelection()))
            assertFalse(switching.protectOnPlaybackAddition(choice, added, replacingInput = true))
    }

    @Test fun anObservedSinkRemovalAllowsTheSameBluetoothPortToReturn() {
        val other = bluetooth.copy(id = 41)
        val choice = requireNotNull(temporary.refresh(listOf(phone, bluetooth, other)))
        val removed = RemovedAudioPort(bluetooth.id, bluetooth.type, source = false, sink = true)
        val paused = SessionView(SessionPhase.PAUSED)
        assertFalse(paused.protectOnPlaybackAddition(choice, listOf(bluetooth)))
        for (unrelated in listOf(removed.copy(source = true, sink = false), removed.copy(id = 99),
                removed.copy(type = AudioDeviceInfo.TYPE_BLUETOOTH_SCO)))
            assertSame(choice, choice.afterRemoval(listOf(unrelated)))
        val permanent = OutputSelection.restored(OutputKind.PHONE)
        assertSame(permanent, permanent.afterRemoval(listOf(removed)))

        val held = choice.afterRemoval(listOf(removed))
        assertTrue(held.temporarySpeaker)
        assertSame(held, held.afterRemoval(listOf(removed)))
        // Neither a late worker report nor a picker opened before the removal
        // can put the old port back in the speaker choice.
        assertFalse(held.acceptsWorkerUpdate(choice))
        assertTrue(held.acceptsWorkerUpdate(held))
        assertTrue(held.acceptsWorkerUpdate(OutputSelection()))
        val request = MicrophoneDevices(MicrophoneSelection(), choice)
        assertSame(held, request.outputForInputSwitch(StreamMode.DUPLEX, held,
            { false }) { it.refresh(listOf(phone, other)) })
        assertFalse(paused.protectOnPlaybackAddition(held, listOf(other)))
        assertTrue(paused.protectOnPlaybackAddition(held, listOf(bluetooth)))
        assertTrue(SessionView(SessionPhase.SWITCHING).protectOnPlaybackAddition(held,
            listOf(bluetooth), replacingInput = true))
    }

    @Test fun aBluetoothReturnDuringPlaybackPromotionRetiresTheTemporarySpeaker() {
        val session = SessionLifecycle()
        assertTrue(session.begin("original", "host"))
        assertTrue(session.update("original", SessionPhase.PLAYING))
        val choice = requireNotNull(temporary.refresh(listOf(phone)))
        assertTrue(session.pause("original", automatic = false))
        assertTrue(session.finish("original", "Paused."))
        val resumed = requireNotNull(choice.forPlaybackResume(false).refresh(listOf(phone)))
        assertTrue(session.begin("resume", "host"))
        var pending: String? = "resume"
        var worker: DefaultOutputPolicy? = null
        var protect = false
        val promotion = PlaybackPromotion(session, { pending }, { true })
        val callback = checkNotNull(promotion.callback(required = true, start = {
            pending = null
            worker = DefaultOutputPolicy(resumed.forPlaybackResume(protect), protect)
        }, fail = { fail("Unexpected foreground denial") }))
        fun returned() = session.view.protectOnPlaybackAddition(resumed, listOf(bluetooth),
            awaitingPromotion = pending == session.token && worker == null)

        // The headset has already left when foreground promotion completes.
        protect = returned()
        callback.onSuccess(null)
        val policy = requireNotNull(worker)
        policy.observe(listOf(OutputKind.PHONE))
        assertEquals(OutputPause.BLUETOOTH, policy.pause)
        assertFalse(returned()) // The worker owns any subsequent changes.
    }

    @Test fun pausedAdditionRequiresANewBluetoothMediaSinkAndTheCurrentTemporaryChoice() {
        val paused = SessionView(SessionPhase.PAUSED)
        val selected = requireNotNull(temporary.refresh(listOf(phone, bluetooth)))
        val added = bluetooth.copy(id = 51)
        for (type in listOf(AudioDeviceInfo.TYPE_BLUETOOTH_A2DP, AudioDeviceInfo.TYPE_BLE_HEADSET,
                AudioDeviceInfo.TYPE_BLE_SPEAKER, AudioDeviceInfo.TYPE_HEARING_AID)) {
            assertTrue(paused.protectOnPlaybackAddition(selected, listOf(added.copy(type = type))))
        }
        for (ports in listOf(emptyList(), listOf(phone, bluetooth), listOf(added.copy(sink = false)),
                listOf(added.copy(type = AudioDeviceInfo.TYPE_BLUETOOTH_SCO)), listOf(added.copy(id = 0)),
                listOf(added.copy(type = AudioDeviceInfo.TYPE_USB_HEADSET)), listOf(added, added))) {
            assertFalse(paused.protectOnPlaybackAddition(selected, ports))
        }
        val newer = requireNotNull(temporary.refresh(listOf(phone, added)))
        for (selection in listOf(temporary, newer, OutputSelection(), OutputSelection.restored(OutputKind.PHONE),
                OutputSelection(OutputKind.BLUETOOTH, bluetooth.id, bluetooth.type, bluetooth.address))) {
            assertFalse(paused.protectOnPlaybackAddition(selection, listOf(added)))
        }
        for (phase in SessionPhase.entries - setOf(SessionPhase.PAUSED, SessionPhase.INTERRUPTED, SessionPhase.PAUSING))
            assertFalse(SessionView(phase).protectOnPlaybackAddition(selected, listOf(added)))
    }

    @Test fun pauseBeforeTheBluetoothReturnCallbackCannotRestoreAnOldSpeakerOverride() {
        val selected = requireNotNull(temporary.refresh(listOf(phone)))
        val route = OutputRouteChange(selected)
        val policy = DefaultOutputPolicy(selected)
        assertTrue(route.verified(route.ticket))
        assertTrue(route.returnToDefault(route.ticket, bluetoothReturned = true))
        policy.select(route.selection, protectSpeakerOnReturn = true)
        policy.observe(listOf(OutputKind.BLUETOOTH))
        assertFalse(policy.held)

        // Pause wins the race with the worker's posted onOutputSelection.
        // The Bluetooth port disappears again before Play can see it.
        route.stop(); policy.stop()
        val protection = policy.protectSpeakerOnResume
        val retained = selected.forPlaybackResume(protection)
        assertEquals(OutputSelection(), retained)
        val resumed = DefaultOutputPolicy(requireNotNull(retained.refresh(listOf(phone))), protection)
        resumed.observe(listOf(OutputKind.PHONE))
        assertTrue(resumed.held)
        resumed.observe(listOf(OutputKind.BLUETOOTH))
        assertFalse(resumed.held)

        // A restored card and same-link Reconnect must honor the same hold.
        val ticket = ResumeTicket("paused", ResumeTicket.fingerprint("link"), true,
            protectDefaultSpeaker = protection && !retained.explicit)
        val restored = SessionLifecycle()
        assertTrue(ticket.restorePause(restored, OutputSelection()))
        assertTrue(ticket.keepsSpeakerProtection(restored, "link", true, retained))
    }

    @Test fun playbackResumeKeepsCurrentChoicesUnlessTheTemporarySpeakerReturnedToDefault() {
        val selected = requireNotNull(temporary.refresh(listOf(phone, bluetooth)))
        assertSame(selected, selected.forPlaybackResume(protectDefaultSpeaker = false))
        for (choice in listOf(OutputSelection(), OutputSelection.restored(OutputKind.PHONE),
                OutputSelection(OutputKind.BLUETOOTH, bluetooth.id, bluetooth.type, bluetooth.address))) {
            assertSame(choice, choice.forPlaybackResume(protectDefaultSpeaker = true))
            assertSame(choice, choice.forPlaybackResume(protectDefaultSpeaker = false))
        }
    }

    @Test fun retainedFallbackIgnoresUnchangedPortsAndPreservesLaterReturnDetection() {
        val before = listOf(phone, bluetooth, bluetooth.copy(id = 42))
        val retained = requireNotNull(temporary.refresh(before))
        for (after in listOf(before, listOf(phone, bluetooth), listOf(phone),
                listOf(phone, bluetooth, bluetooth.copy(id = 53, sink = false)),
                listOf(phone, bluetooth.copy(id = 53, type = AudioDeviceInfo.TYPE_BLUETOOTH_SCO)))) {
            val resumed = requireNotNull(retained.refresh(after))
            val inventory = BluetoothMediaInventory(resumed.fallbackPorts)
            inventory.update(after)
            assertEquals(0L, inventory.generation)
            inventory.update(after + bluetooth.copy(id = 54))
            assertEquals(1L, inventory.generation)
        }
        val pin = requireNotNull(OutputSelection.restored(OutputKind.PHONE).refresh(before))
        assertNull(pin.fallbackPorts)
        assertFalse(OutputRouteChange(pin).returnToDefault(0, true))
    }

    @Test fun temporaryInventoryIsNeverSavedAsAnOutputPreference() {
        val selected = requireNotNull(temporary.refresh(listOf(phone, bluetooth)))
        assertEquals(setOf(bluetooth.id to bluetooth.type), selected.fallbackPorts)
        assertEquals(OutputKind.DEFAULT, selected.preferenceKind)
        assertTrue(AudioDevicePreferences.outputFields(selected).values.all { it == null })
    }

    @Test fun removingAnotherDeviceOrChangingNonBluetoothInventoryDoesNotCauseReturn() {
        val inventory = BluetoothMediaInventory()
        val second = bluetooth.copy(id = 41, address = "synthetic-other")
        inventory.update(listOf(bluetooth, second, phone))
        val baseline = inventory.generation
        inventory.update(listOf(bluetooth, phone))
        assertTrue(inventory.available)
        assertEquals(baseline, inventory.generation)
        inventory.update(listOf(bluetooth, phone,
            OutputDevice(50, AudioDeviceInfo.TYPE_USB_HEADSET, true)))
        assertEquals(baseline, inventory.generation)
        inventory.update(listOf(bluetooth, second, phone))
        assertEquals(baseline + 1, inventory.generation)
    }

    @Test fun aBluetoothAddedCallbackCanReportReturnThroughAReusedPort() {
        val inventory = BluetoothMediaInventory()
        inventory.update(listOf(bluetooth, phone))
        val baseline = inventory.generation
        inventory.update(listOf(bluetooth, phone))
        assertEquals(baseline, inventory.generation)
        inventory.update(listOf(bluetooth, phone), bluetoothAdded = true)
        assertEquals(baseline + 1, inventory.generation)
        inventory.update(listOf(phone), bluetoothAdded = true)
        assertFalse(inventory.available)
        assertEquals(baseline + 1, inventory.generation)
    }

    @Test fun automaticReturnPreservesSilenceFocusAndRequiresFreshSpeakerConsentAfterLoss() {
        for (enabled in listOf(false, true)) {
            val route = OutputRouteChange(temporary)
            val gate = AudioOutputGate(enabled)
            val focus = MediaOutputFocus()
            val policy = DefaultOutputPolicy(temporary)
            route.verified(route.ticket)
            focus.lose(true)
            val speakerTicket = route.ticket
            assertTrue(route.returnToDefault(speakerTicket, true))
            gate.hold(); policy.select(route.selection, protectSpeakerOnReturn = true)
            assertFalse(route.verified(speakerTicket))
            policy.observe(listOf(OutputKind.PHONE))
            assertEquals(OutputPause.BLUETOOTH, policy.pause)
            assertTrue(gate.muted || policy.held || focus.pause != null)
            policy.observe(listOf(OutputKind.BLUETOOTH))
            assertTrue(route.verified(route.ticket)); gate.verified()
            assertEquals(enabled, gate.enabled)
            assertTrue(gate.muted || policy.held || focus.pause != null)
            assertTrue(focus.gain())
            assertEquals(!enabled, gate.muted || policy.held || focus.pause != null)
            policy.observe(listOf(OutputKind.PHONE))
            assertEquals(OutputPause.BLUETOOTH, policy.pause)
            assertTrue(policy.held) // Losing Bluetooth does not regrant speaker playback.
        }
    }

    @Test fun aPinnedChoiceStopOrNewRequestSupersedesAutomaticReturn() {
        val permanentPhone = OutputSelection.restored(OutputKind.PHONE)
        assertFalse(OutputRouteChange(permanentPhone).returnToDefault(0, true))
        val route = OutputRouteChange(temporary)
        val old = route.ticket
        route.request(permanentPhone)
        assertFalse(route.returnToDefault(old, true))
        assertFalse(route.returnToDefault(route.ticket, true))
        assertFalse(permanentPhone.acceptsUpdate(OutputSelection()))
        assertFalse(permanentPhone.acceptsUpdate(temporary))
        assertTrue(temporary.acceptsUpdate(OutputSelection()))
        assertFalse(temporary.acceptsUpdate(permanentPhone))
        route.request(temporary)
        val pending = route.ticket
        route.stop()
        assertFalse(route.returnToDefault(pending, true))
        assertFalse(route.verified(pending))
    }

    @Test fun speakerRepairCanBeSupersededWithoutAcceptingItsLateVerification() {
        val route = OutputRouteChange(temporary)
        route.verified(route.ticket)
        assertTrue(route.recoverSpeaker(route.ticket, 1000))
        val repair = route.ticket
        assertTrue(route.returnToDefault(repair, true))
        assertFalse(route.recovering)
        assertFalse(route.verified(repair))
        assertFalse(route.expired(6000))
    }
}
