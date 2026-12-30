// SPDX-License-Identifier: MPL-2.0
package com.maskarauder.micdrop

import android.widget.TextView
import androidx.core.view.allViews
import androidx.test.core.app.ActivityScenario
import androidx.test.ext.junit.runners.AndroidJUnit4
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class SetupGuideRecreationTest {
    // Look up the localized controls again after each recreation.
    private class Guides(activity: MainActivity) {
        private val views = activity.window.decorView.allViews.toList()
        private val guide = checkNotNull(SetupGuideSelection(activity).current())
        private fun text(value: String) = views.filterIsInstance<TextView>().single { it.text.toString() == value }
        val listen = text(activity.getString(R.string.setup_guide_label, guide.listenTitle, guide.languages))
        val mic = text(activity.getString(R.string.setup_guide_label, guide.micTitle, guide.languages))
        val micHeader = views.single { it.isClickable && it.contentDescription == activity.getString(R.string.microphone) }

        fun check(listening: Boolean, microphone: Boolean) {
            fun checkGuide(toggle: TextView, instructions: String, open: Boolean) {
                assertTrue(toggle.isShown)
                assertEquals(open, text(instructions).isShown)
                val state = if (open) R.string.section_expanded else R.string.section_collapsed
                assertEquals(toggle.context.getString(state), toggle.stateDescription)
            }
            checkGuide(listen, guide.listen, listening)
            checkGuide(mic, guide.mic, microphone)
        }
    }

    @Test fun remembersEachDisclosureEvenInsideACollapsedCard() {
        ActivityScenario.launch(MainActivity::class.java).use { scenario ->
            fun inspect(block: Guides.() -> Unit) {
                scenario.onActivity { Guides(it).block() }
            }
            inspect {
                micHeader.performClick()
                check(listening = false, microphone = false)
                listen.performClick()
            }
            scenario.recreate()
            inspect {
                check(listening = true, microphone = false)
                listen.performClick()
                mic.performClick()
                micHeader.performClick()
            }
            scenario.recreate()
            inspect {
                assertTrue(!mic.isShown)
                micHeader.performClick()
                check(listening = false, microphone = true)
                listen.performClick()
            }
            scenario.recreate()
            inspect { check(listening = true, microphone = true) }
        }
    }
}
