package com.maskarauder.micdrop

internal enum class HeadsetEndpointState(val text: String) {
    ORIGINAL("original port available"), RECREATED("same headset available on a recreated port"),
    PROFILE_MISSING("selected audio profile unavailable"),
    IDENTITY_MISSING("original headset identity unavailable"),
    ADDRESS_MISSING("original port missing; stable Bluetooth address unavailable"),
    AMBIGUOUS("original headset identity ambiguous")
}

internal data class HeadsetEndpointMatch(val device: MicrophoneDevice?, val state: HeadsetEndpointState)

// Identity from the explicitly selected communication sink. Only a stable
// address/profile may be saved privately; port IDs are process-local.
// A recreated port is eligible only with one matching,
// non-redacted Bluetooth address and the original audio profile.
internal class HeadsetEndpoint private constructor(private val original: MicrophoneDevice,
    private val revealedFrom: HeadsetEndpoint?) {
    constructor(original: MicrophoneDevice) : this(original, null)

    // A new choice of the same Android port is a separate selection.
    fun continuesChoice(choice: HeadsetEndpoint): Boolean = this === choice || revealedFrom === choice

    // The caller checks the current port ID. A restored pin has no original
    // port ID, and a verified headset can return on a newly assigned one.
    fun matchesPickerPort(current: HeadsetEndpoint): Boolean =
        if (address == null) stillSelected(current.original)
        else !current.original.source && current.original.type == original.type && sameAddress(current.original)

    private val address = BluetoothAudioIdentity.stableAddress(original.address)
    val hasStableAddress get() = address != null
    fun addressForStorage(type: Int): String? = address.takeIf { original.type == type }

    // Two masked headsets can occupy the same Android port in succession.
    // Keep this distinction inside the session handle, never in preferences.
    fun choiceHandle(prefix: String): String = sha256(prefix + (address ?: original.address))

    fun maskedPort(id: Int, type: Int): Boolean = !original.source && original.id == id && original.type == type &&
        BluetoothAudioIdentity.needsPairedLookup(original.address)

    // A settings redraw can check the exact port across a permission change.
    // Do not learn its address here. Only an explicit start may upgrade it.
    fun stillSelected(device: MicrophoneDevice): Boolean = !device.source && device.id == original.id &&
        device.type == original.type && (sameAddress(device) ||
            BluetoothAudioIdentity.sameRedactedAddress(original.address, device.address))

    // A profile connection can expose the original headset even while audio
    // policy exposes only the newly active headset's SCO port.
    fun matchesScoAddress(value: String): Boolean =
        MicrophoneKind.forType(original.type) == MicrophoneKind.SCO &&
            address != null && BluetoothAudioIdentity.stableAddress(value) == address

    // Permission grant can reveal the address of the still-selected exact
    // port. Only a fresh explicit start can upgrade this in-memory pin, before
    // capture. Never learn identity from a different/recreated port or name.
    fun withVisibleAddress(devices: List<MicrophoneDevice>): HeadsetEndpoint {
        if (hasStableAddress) return this
        val exact = devices.singleOrNull { !it.source && it.id == original.id && it.type == original.type }
            ?: return this
        return if (BluetoothAudioIdentity.sameRedactedAddress(original.address, exact.address))
            HeadsetEndpoint(exact, this) else this
    }

    fun resolve(devices: List<MicrophoneDevice>): MicrophoneDevice? = inspect(devices).device

    fun inspect(devices: List<MicrophoneDevice>): HeadsetEndpointMatch {
        val profile = devices.filter { !it.source && it.type == original.type }
        if (profile.isEmpty()) return HeadsetEndpointMatch(null, HeadsetEndpointState.PROFILE_MISSING)
        val exact = profile.singleOrNull { it.id == original.id }
        if (exact != null && sameAddress(exact)) return HeadsetEndpointMatch(exact, HeadsetEndpointState.ORIGINAL)
        if (address == null) return HeadsetEndpointMatch(null, HeadsetEndpointState.ADDRESS_MISSING)
        val matching = profile.filter { BluetoothAudioIdentity.stableAddress(it.address) == address }
        return when (matching.size) {
            0 -> HeadsetEndpointMatch(null, HeadsetEndpointState.IDENTITY_MISSING)
            1 -> HeadsetEndpointMatch(matching.single(), HeadsetEndpointState.RECREATED)
            else -> HeadsetEndpointMatch(null, HeadsetEndpointState.AMBIGUOUS)
        }
    }

    fun matches(actual: MicrophoneDevice?, bound: MicrophoneDevice?): Boolean =
        actual != null && bound != null && !actual.source && !bound.source &&
            actual.id == bound.id && actual.type == original.type && bound.type == original.type &&
            sameAddress(actual) && sameAddress(bound)

    private fun sameAddress(device: MicrophoneDevice): Boolean = if (address != null)
        BluetoothAudioIdentity.stableAddress(device.address) == address
    else device.id == original.id && device.address == original.address
}
