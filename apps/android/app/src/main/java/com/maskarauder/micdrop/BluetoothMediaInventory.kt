package com.maskarauder.micdrop

// Detect returning media ports only. This never selects a particular headset
// or proves the actual AudioTrack route; the worker verifies that separately.
internal class BluetoothMediaInventory(private var fallbackPorts: Set<Pair<Int, Int>>? = null) {
    private var ports = emptySet<OutputDevice>()
    @Volatile var available = false
        private set
    @Volatile var generation = 0L
        private set

    @Synchronized fun update(devices: Collection<OutputDevice>, bluetoothAdded: Boolean = false) {
        val next = devices.filter { it.sink && OutputKind.forType(it.type)?.bluetooth == true }.toSet()
        // The previous worker did not watch the route while paused. Count
        // media ports that appeared in that gap, but not unrelated existing ones.
        val before = fallbackPorts
        fallbackPorts = null
        val added = if (before != null) next.any { (it.id to it.type) !in before } else next.any { it !in ports }
        if (added || (bluetoothAdded && next.isNotEmpty())) generation++
        ports = next
        available = next.isNotEmpty()
    }
}

// Under the receiver's audio lock. Invalidate the old speaker ticket as soon
// as a return is observed, before native verification or Pause can win the race.
internal fun OutputRouteChange.acceptBluetoothReturn(generation: Long, baseline: Long,
    policy: DefaultOutputPolicy, gate: AudioOutputGate, servicePhase: SessionPhase? = null): Boolean {
    val observed = when (servicePhase) {
        null -> generation > baseline
        SessionPhase.CONNECTING -> true
        // The phase can lag both a fresh choice and its first verification.
        SessionPhase.PLAYING, SessionPhase.RECOVERING, SessionPhase.SWITCHING -> choiceWasVerified
        else -> false
    }
    if (!returnToDefault(ticket, observed)) return false
    policy.select(selection, protectSpeakerOnReturn = true)
    gate.hold()
    return true
}
