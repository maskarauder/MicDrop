package com.maskarauder.micdrop

import android.content.Context
import android.media.AudioManager

// One store per process, so an in-memory port (see AudioSettingsStore)
// is shared by the activity, both services and Windows phone control.
internal object AppAudioSettings {
    @Volatile private var opened: AudioSettingsStore? = null

    private fun store(context: Context): AudioSettingsStore = opened ?: synchronized(this) {
        opened ?: open(context.applicationContext ?: context).also { opened = it }
    }

    private fun open(context: Context): AudioSettingsStore {
        val preferences = context.getSharedPreferences("audio-settings", Context.MODE_PRIVATE)
        return AudioSettingsStore({ preferences.all }) { fields ->
            val editor = preferences.edit()
            fields.forEach { (key, value) -> when (value) {
                null -> editor.remove(key)
                is Boolean -> editor.putBoolean(key, value)
                is Int -> editor.putInt(key, value)
                is String -> editor.putString(key, value)
            } }
            editor.apply() // Kind/profile/identity change together, including removal.
        }
    }

    fun load(context: Context): AudioPreferences = store(context).load()

    fun update(context: Context, change: (AudioPreferences) -> AudioPreferences): AudioPreferences =
        store(context).update(change)

    fun selectInput(context: Context, selection: MicrophoneSelection): AudioPreferences =
        store(context).selectInput(selection)

    fun devicesRemoved(context: Context, removed: List<RemovedAudioPort>) =
        store(context).devicesRemoved(removed)

    fun selectOutput(context: Context, selection: OutputSelection): AudioPreferences =
        store(context).selectOutput(selection)

    fun input(context: Context): MicrophoneSelection = store(context).input { choice ->
        if (choice.maskedPort) {
            val sinks = context.getSystemService(AudioManager::class.java).availableCommunicationDevices
            choice.checkMaskedPort(sinks.filter { it.isSink && it.id == choice.deviceId }
                .map { MicrophoneDevice(it.id, it.type, false, it.address) })
        } else MicrophoneRouting.lookup(context, choice)
    }

    fun output(context: Context): OutputSelection = store(context).output { choice ->
        if (choice.maskedPort) {
            val sinks = context.getSystemService(AudioManager::class.java).getDevices(AudioManager.GET_DEVICES_OUTPUTS)
            choice.checkMaskedPort(sinks.map(OutputDevices::describe))
        } else OutputDevices.lookup(context, choice)
    }
}
