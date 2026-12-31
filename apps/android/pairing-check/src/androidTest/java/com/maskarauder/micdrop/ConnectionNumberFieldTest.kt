// SPDX-License-Identifier: MPL-2.0
package com.maskarauder.micdrop

import android.content.res.Configuration
import android.text.InputType
import android.widget.EditText
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import java.util.Locale
import java.util.concurrent.FutureTask
import org.junit.Assert.*
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class ConnectionNumberFieldTest {
    private fun onMain(block: () -> Unit) {
        // Forward assertion failures to the test runner on every API level.
        val task = FutureTask<Unit> { block() }
        InstrumentationRegistry.getInstrumentation().runOnMainSync(task)
        task.get()
    }

    private fun EditText.replaceWith(value: String): String {
        text.replace(0, text.length, value)
        return text.toString().also { assertEquals(value, it) }
    }

    @Test fun timeoutFieldPreservesTypedAndPastedDecimalMarks() = onMain {
        val base = InstrumentationRegistry.getInstrumentation().targetContext
        val config = Configuration(base.resources.configuration).apply { setLocale(Locale.forLanguageTag("es-AR")) }
        val context = base.createConfigurationContext(config)
        val decimal = connectionDecimalSeparator(context)
        assertEquals(',', decimal)
        val field = connectionNumberField(context, decimal = true)
        assertEquals(InputType.TYPE_CLASS_NUMBER or InputType.TYPE_NUMBER_FLAG_DECIMAL, field.inputType)
        val key = ConnectionTimeout.BLUETOOTH_RECOVERY
        for (char in "7,5") field.text.append(char)
        assertEquals(7500, key.parseUserSeconds(field.text.toString(), decimal))
        assertEquals(7500, key.parseUserSeconds(field.replaceWith("7.5"), decimal))
        for (bad in listOf("-5", "1e2", "7,5.0", "7..5")) {
            assertNull(key.parseUserSeconds(field.replaceWith(bad), decimal))
        }
    }

    @Test fun integerFieldCannotTurnAMalformedPasteIntoAValidChange() = onMain {
        val field = connectionNumberField(InstrumentationRegistry.getInstrumentation().targetContext)
        assertEquals(InputType.TYPE_CLASS_NUMBER, field.inputType)
        field.setText("8443")
        val host = "10.0.0.2"
        for (bad in listOf("-8442", "84a42", "+8442", "84.42")) {
            assertEquals(AddressEdit.InvalidPort, AddressEdit.check(host, 8443, host, field.replaceWith(bad)))
        }
        for (bad in listOf("-5", "1.0", "+2")) assertNull(connectionInteger(field.replaceWith(bad), 1..10))
        assertEquals(2, connectionInteger(field.replaceWith("2"), 1..10))
    }
}
