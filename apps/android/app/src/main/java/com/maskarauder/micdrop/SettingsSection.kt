package com.maskarauder.micdrop

import android.content.Context
import android.content.res.ColorStateList
import android.graphics.Typeface
import android.util.TypedValue
import android.view.Gravity
import android.view.View
import android.view.ViewOutlineProvider
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.TextView

internal class SettingsSection(
    context: Context,
    private val title: String,
    expanded: Boolean,
    private val hideSummaryWhenExpanded: Boolean = false,
    private val onUserToggle: ((Boolean) -> Unit)? = null,
) : LinearLayout(context) {
    private val titleView = TextView(context).apply {
        text = title
        textSize = 16.5f
        typeface = Typeface.create("sans-serif-medium", Typeface.NORMAL)
        setTextColor(context.getColor(R.color.text_primary))
    }
    private val chevronView = ImageView(context).apply {
        scaleType = ImageView.ScaleType.CENTER_INSIDE
        importantForAccessibility = IMPORTANT_FOR_ACCESSIBILITY_NO
    }
    private val header = LinearLayout(context).apply {
        orientation = HORIZONTAL
        gravity = Gravity.CENTER_VERTICAL
        minimumHeight = dp(52)
        setPadding(dp(14), dp(12), dp(14), dp(12))
        isClickable = true
        isFocusable = true
        isAccessibilityHeading = true
        val selectable = TypedValue()
        if (context.theme.resolveAttribute(android.R.attr.selectableItemBackground, selectable, true)) {
            setBackgroundResource(selectable.resourceId)
        }
        addView(titleView, LayoutParams(0, LayoutParams.WRAP_CONTENT, 1f))
        addView(chevronView, LayoutParams(dp(20), dp(20)).apply { marginStart = dp(8) })
    }
    private val summary = TextView(context).apply {
        textSize = 13.5f
        setTextColor(context.getColor(R.color.text_secondary))
        setPadding(dp(14), 0, dp(14), dp(12))
    }
    private val divider = View(context).apply {
        setBackgroundColor(context.getColor(R.color.surface_border))
    }
    val body = LinearLayout(context).apply {
        orientation = VERTICAL
        setPadding(dp(14), dp(12), dp(14), dp(14))
    }
    val expanded get() = body.visibility == View.VISIBLE

    init {
        orientation = VERTICAL
        background = context.getDrawable(R.drawable.settings_card)
        outlineProvider = ViewOutlineProvider.BACKGROUND
        clipToOutline = true
        layoutParams = LayoutParams(LayoutParams.MATCH_PARENT, LayoutParams.WRAP_CONTENT).apply { bottomMargin = dp(12) }
        addView(header, LayoutParams(LayoutParams.MATCH_PARENT, LayoutParams.WRAP_CONTENT))
        addView(summary)
        addView(divider, LayoutParams(LayoutParams.MATCH_PARENT, dp(1)))
        addView(body)
        header.setOnClickListener {
            val next = !this.expanded
            expand(next)
            onUserToggle?.invoke(next)
        }
        expand(expanded)
    }

    fun expand(value: Boolean) {
        body.visibility = if (value) View.VISIBLE else View.GONE
        divider.visibility = if (value) View.VISIBLE else View.GONE
        titleView.setTextColor(context.getColor(if (value) R.color.accent else R.color.text_primary))
        chevronView.setImageResource(if (value) R.drawable.ic_chevron_down else R.drawable.ic_chevron_right)
        chevronView.imageTintList = ColorStateList.valueOf(
            context.getColor(if (value) R.color.accent else R.color.text_secondary)
        )
        header.contentDescription = title
        header.stateDescription = context.getString(if (value) R.string.section_expanded else R.string.section_collapsed)
        updateSummaryVisibility()
    }

    fun summarize(text: String) {
        summary.text = text
        updateSummaryVisibility()
    }

    private fun updateSummaryVisibility() {
        val visible = shouldShowSectionSummary(summary.text, expanded, hideSummaryWhenExpanded)
        summary.visibility = if (visible) View.VISIBLE else View.GONE
    }
    private fun dp(value: Int) = (value * resources.displayMetrics.density).toInt()
}
