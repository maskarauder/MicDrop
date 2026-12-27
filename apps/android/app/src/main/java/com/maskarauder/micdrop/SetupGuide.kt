// SPDX-License-Identifier: MPL-2.0
package com.maskarauder.micdrop

import android.app.AlertDialog
import android.content.Context
import android.content.res.AssetManager
import android.os.LocaleList
import androidx.core.content.edit
import org.json.JSONArray
import org.json.JSONException
import java.io.IOException
import java.util.Locale

/** The guide is local help. Its language never changes the session or the control labels. */
internal data class SetupGuide(
    val id: String,
    val name: String,
    val languages: String,
    val automatic: String,
    val listenTitle: String,
    val micTitle: String,
    val listen: String,
    val mic: String,
) {
    companion object {
        fun language(locale: Locale): String = when (locale.language) {
            "es" -> when (locale.country) {
                "AR" -> "es-AR"
                "ES" -> "es-ES"
                else -> "es-419"
            }
            "pt" -> "pt-BR"
            "zh", "yue" -> when {
                locale.script == "Hans" ||
                    (locale.script.isEmpty() && locale.language == "yue" && locale.country == "CN") -> "zh-Hans"
                locale.country == "HK" || locale.language == "yue" -> "zh-Hant-HK"
                locale.script == "Hant" || locale.country == "TW" || locale.country == "MO" -> "zh-Hant"
                else -> "zh-Hans"
            }
            "de", "ja", "hi", "bn", "ta", "te", "ko" -> locale.language
            else -> "en"
        }

        fun load(assets: AssetManager): List<SetupGuide> = try {
            val entries = assets.open("micdrop-setup.json").bufferedReader().use { JSONArray(it.readText()) }
            List(entries.length()) { index ->
                val entry = entries.getJSONObject(index)
                fun paragraphs(key: String): String {
                    val lines = entry.getJSONArray(key)
                    return (0 until lines.length()).joinToString("\n\n") { lines.getString(it) }
                }
                SetupGuide(
                    entry.getString("id"), entry.getString("name"),
                    entry.getString("languages"), entry.getString("automatic"),
                    entry.getString("listenTitle"), entry.getString("micTitle"),
                    paragraphs("listen"), paragraphs("mic"),
                )
            }
        } catch (_: IOException) {
            emptyList()
        } catch (_: JSONException) {
            emptyList()
        }
    }
}

/** Both sections share one explicit choice. An empty choice follows the phone language. */
internal class SetupGuideSelection(private val context: Context) {
    private val guides = SetupGuide.load(context.assets)
    private val prefs = context.getSharedPreferences("setup-guide", Context.MODE_PRIVATE)
    private val listeners = mutableListOf<(SetupGuide) -> Unit>()

    private fun selected() = prefs.getString("language", "")

    fun current(): SetupGuide? {
        val saved = selected()
        val phone = SetupGuide.language(LocaleList.getDefault()[0] ?: Locale.getDefault())
        return guides.find { it.id == saved } ?: guides.find { it.id == phone } ?: guides.find { it.id == "en" }
    }

    fun bind(render: (SetupGuide) -> Unit) {
        val guide = current() ?: return
        listeners.add(render)
        render(guide)
    }

    fun picker(): AlertDialog {
        val guide = checkNotNull(current())
        val names = listOf(guide.automatic) + guides.map { it.name }
        val choice = selected()
        return AlertDialog.Builder(context)
            .setTitle(guide.languages)
            .setSingleChoiceItems(names.toTypedArray(), guides.indexOfFirst { it.id == choice } + 1) { dialog, index ->
                prefs.edit { putString("language", guides.getOrNull(index - 1)?.id.orEmpty()) }
                current()?.let { next -> listeners.forEach { it(next) } }
                dialog.dismiss()
            }
            .setNegativeButton(android.R.string.cancel, null)
            .create()
    }
}
