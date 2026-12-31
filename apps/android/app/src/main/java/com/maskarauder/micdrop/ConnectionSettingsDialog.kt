package com.maskarauder.micdrop

import android.app.AlertDialog
import android.content.Context
import android.widget.ArrayAdapter
import android.widget.EditText
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.Spinner
import android.widget.TextView

internal object ConnectionSettingsDialog {
    fun create(context: Context, group: ConnectionSettingsGroup, saved: () -> Unit): AlertDialog {
        val current = AppConnectionSettings.load(context)
        val decimal = connectionDecimalSeparator(context)
        fun seconds(ms: Int) = ConnectionTimeout.seconds(ms).replace('.', decimal)
        var restored = false
        val body = LinearLayout(context).apply {
            orientation = LinearLayout.VERTICAL
            val padding = (20 * resources.displayMetrics.density).toInt()
            setPadding(padding, padding, padding, padding)
        }
        fun label(text: String) = TextView(context).apply {
            this.text = text; textSize = 14f
            setPadding(0, (12 * resources.displayMetrics.density).toInt(), 0, 0)
            body.addView(this)
        }
        label("Changes apply on the next connection. If connected, tap Stop, then Reconnect. " +
            "Use Connect for a new link. Times are in seconds and can include decimals.")
        if (group == ConnectionSettingsGroup.RECOVERY) {
            label("The desktop app must also be updated to extend its deadlines. Its missing-heartbeat limit follows the recovery window plus 5 seconds. A longer window waits for connectivity; Android still chooses when to leave Wi-Fi.")
        }
        if (group == ConnectionSettingsGroup.AUDIO) {
            label("How long to wait for the selected Bluetooth device to return. Audio stays gated until that device is verified. This is separate from network recovery and does not extend initial route verification or input-switch teardown.")
        }
        fun order(title: String, value: ConnectionOrder): Spinner {
            val heading = label(title)
            return Spinner(context).apply {
                id = android.view.View.generateViewId(); heading.labelFor = id
                adapter = ArrayAdapter(context, android.R.layout.simple_spinner_item,
                    ConnectionOrder.entries.map { it.label }).apply { setDropDownViewResource(android.R.layout.simple_spinner_dropdown_item) }
                setSelection(value.ordinal); body.addView(this)
            }
        }
        val initial = if (group == ConnectionSettingsGroup.RECOVERY) order("Initial Connect / manual Reconnect", current.initialOrder) else null
        val recovery = if (group == ConnectionSettingsGroup.RECOVERY) order("Automatic recovery", current.recoveryOrder) else null
        val inputs = ConnectionTimeout.entries.filter { it.group == group }.associateWith { timeout ->
            val heading = label("${timeout.label} (${seconds(timeout.minimumMs)}–${seconds(timeout.maximumMs)} s)")
            connectionNumberField(context, decimal = true).apply {
                id = android.view.View.generateViewId(); heading.labelFor = id
                setText(seconds(current[timeout])); body.addView(this)
            }
        }
        val restarts = if (group == ConnectionSettingsGroup.RECOVERY) {
            val heading = label("Maximum ICE restarts per interruption (1–10)")
            connectionNumberField(context).apply {
                id = android.view.View.generateViewId(); heading.labelFor = id
                setText(current.maxRestarts.toString()); body.addView(this)
            }
        } else null
        val dialog = AlertDialog.Builder(context).setTitle(group.label)
            .setView(ScrollView(context).apply { addView(body) })
            .setNegativeButton(android.R.string.cancel, null).setNeutralButton("Defaults", null)
            .setPositiveButton("Save", null).create()
        dialog.setOnShowListener {
            dialog.getButton(AlertDialog.BUTTON_NEUTRAL).setOnClickListener {
                restored = true
                for ((key, input) in inputs) input.setText(seconds(key.defaultMs))
                initial?.setSelection(ConnectionOrder.LAN_FIRST.ordinal)
                recovery?.setSelection(ConnectionOrder.RENDEZVOUS_FIRST.ordinal)
                restarts?.setText("2")
            }
            dialog.getButton(AlertDialog.BUTTON_POSITIVE).setOnClickListener {
                var firstInvalid: EditText? = null
                val timeouts = inputs.mapValues { (key, input) ->
                    val parsed = key.parseUserSeconds(input.text.toString(), decimal)
                    input.error = if (parsed == null) "Enter ${seconds(key.minimumMs)}–${seconds(key.maximumMs)} seconds" else null
                    if (parsed == null && firstInvalid == null) firstInvalid = input
                    parsed ?: key.defaultMs
                }
                val count = restarts?.let { connectionInteger(it.text.toString(), 1..10) }
                if (restarts != null) {
                    restarts.error = if (count == null) "Enter 1–10" else null
                    if (count == null && firstInvalid == null) firstInvalid = restarts
                }
                firstInvalid?.let {
                    it.requestFocus()
                    return@setOnClickListener
                }
                val edited = current.copy(timeouts = timeouts,
                    initialOrder = initial?.let { ConnectionOrder.entries[it.selectedItemPosition] } ?: current.initialOrder,
                    recoveryOrder = recovery?.let { ConnectionOrder.entries[it.selectedItemPosition] } ?: current.recoveryOrder,
                    maxRestarts = count ?: current.maxRestarts)
                AppConnectionSettings.save(context, edited.mergedOnto(AppConnectionSettings.load(context), current, group, restored))
                saved(); dialog.dismiss()
            }
        }
        return dialog
    }
}
