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
        label(context.getString(R.string.conn_settings_intro))
        if (group == ConnectionSettingsGroup.RECOVERY) {
            label(context.getString(R.string.conn_settings_recovery_note))
        }
        if (group == ConnectionSettingsGroup.AUDIO) {
            label(context.getString(R.string.conn_settings_audio_note))
        }
        fun order(title: String, value: ConnectionOrder): Spinner {
            val heading = label(title)
            return Spinner(context).apply {
                id = android.view.View.generateViewId(); heading.labelFor = id
                adapter = ArrayAdapter(context, android.R.layout.simple_spinner_item,
                    ConnectionOrder.entries.map { it.localizedLabel(context) }).apply { setDropDownViewResource(android.R.layout.simple_spinner_dropdown_item) }
                setSelection(value.ordinal); body.addView(this)
            }
        }
        val initial = if (group == ConnectionSettingsGroup.RECOVERY) order(context.getString(R.string.conn_settings_initial_order), current.initialOrder) else null
        val recovery = if (group == ConnectionSettingsGroup.RECOVERY) order(context.getString(R.string.conn_settings_recovery_order), current.recoveryOrder) else null
        val inputs = ConnectionTimeout.entries.filter { it.group == group }.associateWith { timeout ->
            val heading = label(context.getString(R.string.conn_settings_seconds_range,
                timeout.localizedLabel(context), seconds(timeout.minimumMs), seconds(timeout.maximumMs)))
            connectionNumberField(context, decimal = true).apply {
                id = android.view.View.generateViewId(); heading.labelFor = id
                setText(seconds(current[timeout])); body.addView(this)
            }
        }
        val restarts = if (group == ConnectionSettingsGroup.RECOVERY) {
            val heading = label(context.getString(R.string.conn_settings_max_restarts))
            connectionNumberField(context).apply {
                id = android.view.View.generateViewId(); heading.labelFor = id
                setText(current.maxRestarts.toString()); body.addView(this)
            }
        } else null
        val dialog = AlertDialog.Builder(context).setTitle(group.localizedLabel(context))
            .setView(ScrollView(context).apply { addView(body) })
            .setNegativeButton(android.R.string.cancel, null).setNeutralButton(R.string.defaults, null)
            .setPositiveButton(R.string.save, null).create()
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
                    input.error = if (parsed == null) context.getString(R.string.conn_settings_enter_seconds,
                        seconds(key.minimumMs), seconds(key.maximumMs)) else null
                    if (parsed == null && firstInvalid == null) firstInvalid = input
                    parsed ?: key.defaultMs
                }
                val count = restarts?.let { connectionInteger(it.text.toString(), 1..10) }
                if (restarts != null) {
                    restarts.error = if (count == null) context.getString(R.string.conn_settings_enter_restarts) else null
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
