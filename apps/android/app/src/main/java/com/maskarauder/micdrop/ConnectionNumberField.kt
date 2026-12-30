// SPDX-License-Identifier: MPL-2.0
package com.maskarauder.micdrop

import android.content.Context
import android.text.InputType
import android.widget.EditText
import java.text.DecimalFormatSymbols

internal fun connectionDecimalSeparator(context: Context): Char =
    DecimalFormatSymbols.getInstance(context.resources.configuration.locales[0]).decimalSeparator

// Request a numeric keyboard without installing DigitsKeyListener. Its filter
// can silently discard a sign or decimal mark before Save sees a pasted value.
internal fun connectionNumberField(context: Context, decimal: Boolean = false) =
    EditText(context).apply {
        setSingleLine()
        setRawInputType(InputType.TYPE_CLASS_NUMBER or (if (decimal) InputType.TYPE_NUMBER_FLAG_DECIMAL else 0))
    }
