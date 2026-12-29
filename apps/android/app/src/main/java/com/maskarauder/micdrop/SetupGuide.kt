// SPDX-License-Identifier: MPL-2.0
package com.maskarauder.micdrop

import android.app.AlertDialog
import android.content.Context
import android.content.Intent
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
    val shareDesktopApp: String,
    val micTitle: String,
    val listen: String,
    val mic: String,
) {
    val rightToLeft: Boolean get() = id == "ar" || id == "he"

    // Show where Automatic leads even when the current guide is in a
    // different script. Keep the native name first on narrow phones.
    fun automaticLabel(preferred: List<Locale>, available: Map<String, SetupGuide>,
        label: (String, String) -> String): String {
        val phone = available[selectedLanguage(null, preferred, available.keys)] ?: return automatic
        return label(phone.name, automatic)
    }

    companion object {
        // Share the public download page only. Never use a pairing link or discovery result.
        fun desktopAppIntent(context: Context) = Intent(Intent.ACTION_SEND).apply {
            type = "text/plain"
            putExtra(Intent.EXTRA_TEXT, context.getString(R.string.desktop_app_url))
        }

        fun language(locale: Locale): String? = when (locale.language) {
            "es" -> when (locale.country) {
                "AR" -> "es-AR"
                "ES" -> "es-ES"
                else -> "es-419"
            }
            "pt" -> if (locale.country == "PT") "pt-PT" else "pt-BR"
            "zh", "yue" -> when {
                locale.script == "Hans" ||
                    (locale.script.isEmpty() && locale.language == "yue" && locale.country == "CN") -> "zh-Hans"
                locale.country == "HK" || locale.language == "yue" -> "zh-Hant-HK"
                locale.script == "Hant" || locale.country == "TW" || locale.country == "MO" -> "zh-Hant"
                else -> "zh-Hans"
            }
            // Locale.getLanguage() may return legacy codes for Indonesian and Hebrew.
            "in" -> "id"
            "iw" -> "he"
            "en", "de", "ja", "hi", "bn", "ta", "te", "ko",
            "fr", "it", "nl", "pl", "ru", "tr", "vi", "id",
            "uk", "th", "ms", "mr", "gu", "kn", "ml",
            "ar", "he", "ro", "cs", "el", "hu", "sv", "da" -> locale.language
            else -> null
        }

        // Treat English as a real preference. An unsupported locale must not
        // mask a later language that has a packaged guide.
        fun selectedLanguage(choice: String?, preferred: List<Locale>, available: Set<String>): String {
            if (choice != null && choice in available) return choice
            for (locale in preferred) {
                val id = language(locale) ?: continue
                if (id in available) return id
            }
            return "en"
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
                    entry.getString("listenTitle"), entry.getString("shareDesktopApp"), entry.getString("micTitle"),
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
    private val byId = guides.associateBy { it.id }
    private val prefs = context.getSharedPreferences("setup-guide", Context.MODE_PRIVATE)
    private val listeners = mutableListOf<(SetupGuide) -> Unit>()

    private fun selected() = prefs.getString("language", "")

    private fun preferred(): List<Locale> {
        val locales = LocaleList.getDefault()
        return (0 until locales.size()).mapNotNull { locales[it] }
    }

    fun current(): SetupGuide? = byId[SetupGuide.selectedLanguage(selected(), preferred(), byId.keys)]

    fun bind(render: (SetupGuide) -> Unit) {
        val guide = current() ?: return
        listeners.add(render)
        render(guide)
    }

    fun picker(): AlertDialog {
        val guide = checkNotNull(current())
        val automatic = guide.automaticLabel(preferred(), byId) { name, action ->
            context.getString(R.string.setup_guide_label, name, action)
        }
        val names = listOf(automatic) + guides.map { it.name }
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
