package com.maskarauder.micdrop

import android.content.Context
import android.content.pm.PackageManager
import android.media.AudioDeviceCallback
import android.media.AudioDeviceInfo
import android.media.AudioManager
import android.os.Handler
import android.os.Looper

// One store per process, so an in-memory port (see AudioSettingsStore)
// is shared by the activity, both services and Windows phone control.
internal object AppAudioSettings {
    const val STORE = "audio-settings"
    @Volatile private var opened: AudioSettingsStore? = null

    private fun store(context: Context): AudioSettingsStore = opened ?: synchronized(this) {
        opened ?: open(context.applicationContext ?: context).also { opened = it }
    }

    private fun open(context: Context): AudioSettingsStore {
        val preferences = context.getSharedPreferences(STORE, Context.MODE_PRIVATE)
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

    fun keepPortWatch(hasObservers: Boolean) = opened?.keepPortWatch(hasObservers) ?: hasObservers

    fun update(context: Context, change: (AudioPreferences) -> AudioPreferences): AudioPreferences =
        store(context).update(change)

    fun selectInput(context: Context, selection: MicrophoneSelection): AudioPreferences =
        store(context).selectInput(selection)

    fun devicesRemoved(context: Context, removed: List<RemovedAudioPort>) =
        store(context).devicesRemoved(removed)

    fun selectOutput(context: Context, selection: OutputSelection): AudioPreferences =
        store(context).selectOutput(selection)

    fun acceptsOutputReport(context: Context, previous: OutputSelection, verified: OutputSelection) =
        output(context).acceptsOutputReport(previous, verified,
            { context.checkSelfPermission(it) == PackageManager.PERMISSION_GRANTED }) {
            OutputDevices.refresh(context, verified) == verified
        }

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

// One application-context callback for the foreground screen, both services
// and any transient ports still held by the process between bindings.
// A paused session can outlive the screen and the worker that used its port.
// An empty event is an inventory refresh, never evidence of removal.
internal object AudioPortWatch {
    private class Observer(val listener: (List<RemovedAudioPort>) -> Unit,
        val added: ((List<OutputDevice>) -> Unit)?)
    private val observers = mutableListOf<Observer>()
    private var manager: AudioManager? = null
    private var callback: AudioDeviceCallback? = null

    fun observe(context: Context, listener: (List<RemovedAudioPort>) -> Unit, screen: Boolean = false,
        added: ((List<OutputDevice>) -> Unit)? = null) {
        // Invalidate pending UI actions before a service publishes its new
        // state. A synchronous screen observer may consume a permission result.
        if (observers.none { it.listener == listener })
            observers.add(if (screen) 0 else observers.size, Observer(listener, added))
        if (callback != null) return
        val app = context.applicationContext
        val audio = app.getSystemService(AudioManager::class.java)
        val next = object : AudioDeviceCallback() {
            override fun onAudioDevicesAdded(devices: Array<out AudioDeviceInfo>) = changed(emptyList(), devices)
            override fun onAudioDevicesRemoved(devices: Array<out AudioDeviceInfo>) =
                changed(devices.map { RemovedAudioPort(it.id, it.type, it.isSource, it.isSink) })
            private fun changed(removed: List<RemovedAudioPort>, addedPorts: Array<out AudioDeviceInfo>? = null) {
                if (callback !== this) return
                if (removed.isNotEmpty()) AppAudioSettings.devicesRemoved(app, removed)
                for (observer in observers.toList()) {
                    if (observer !in observers) continue
                    // Use the event itself. A later device query can miss a brief return.
                    if (addedPorts != null && observer.added != null)
                        observer.added.invoke(addedPorts.map { OutputDevice(it.id, it.type, it.isSink) })
                    else observer.listener(removed)
                }
                releaseIfIdle()
            }
        }
        try {
            audio.registerAudioDeviceCallback(next, Handler(Looper.getMainLooper()))
            manager = audio
            callback = next
        } catch (_: RuntimeException) { /* Route checks on start still apply. */ }
    }

    fun remove(listener: (List<RemovedAudioPort>) -> Unit) {
        observers.removeAll { it.listener == listener }
        releaseIfIdle()
    }

    private fun releaseIfIdle() {
        if (AppAudioSettings.keepPortWatch(observers.isNotEmpty())) return
        val previous = callback ?: return
        callback = null
        runCatching { manager?.unregisterAudioDeviceCallback(previous) }
        manager = null
    }
}
