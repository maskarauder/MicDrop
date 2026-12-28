// Status card (`MainActivity.kt:302-318`, `renderStatus` `:1411-1447`).

import MicDropCore
import SwiftUI

/// Status badge (dot + tone-colored pill), status text, quick Listen/Mic toggle pills, optional output action,
/// and the iOS-only `Open Settings` link shown after a denied permission or Local Network block.
struct StatusCardView: View {
    let model: MainViewModel

    @ScaledMetric(relativeTo: .subheadline) private var titleSize: CGFloat = Theme.statusTitleSize

    let approvalFocused: AccessibilityFocusState<Bool>.Binding

    init(model: MainViewModel, approvalFocused: AccessibilityFocusState<Bool>.Binding) {
        self.model = model
        self.approvalFocused = approvalFocused
    }

    var body: some View {
        let render = model.render
        let toneColor = Self.titleColor(for: render.statusTone)
        let toneBackground = Self.badgeBackground(for: render.statusTone)
        VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 7) {
                Circle()
                    .fill(toneColor)
                    .frame(width: 8, height: 8)
                    .accessibilityHidden(true)
                Text(render.statusTitle)
                    .font(.system(size: titleSize, weight: .semibold))
                    .foregroundStyle(toneColor)
            }
            .padding(.horizontal, 11)
            .padding(.vertical, 5)
            .background(Capsule().fill(toneBackground))
            .accessibilityAddTraits(.isHeader)

            if !render.statusText.isEmpty {
                Text(render.statusText)
                    .accessibilityLabel(Text(verbatim: model.approvalAccessibilityLabel ?? render.statusText))
                    .accessibilityFocused(approvalFocused)
                    .font(Theme.statusTextFont)
                    .foregroundStyle(Theme.textPrimary)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .fixedSize(horizontal: false, vertical: true)
            }

            ViewThatFits(in: .horizontal) {
                HStack(spacing: 10) { quickControls(render) }
                VStack(spacing: 10) { quickControls(render) }
            }

            if render.outputActionVisible {
                Button {
                    model.statusOutputActionTapped()
                } label: {
                    WideButtonLabel(render.outputActionLabel)
                }
                .buttonStyle(SurfaceButtonStyle())
                .disabled(!render.outputActionEnabled)
            }
            if render.openSettingsVisible {
                SettingsLinkButton { model.openSettingsTapped() }
            }
        }
        .padding(EdgeInsets(top: 14, leading: 14, bottom: 14, trailing: 14))
        .frame(maxWidth: .infinity, alignment: .leading)
        .settingsCard()
    }

    @ViewBuilder
    private func quickControls(_ render: ControlsRender) -> some View {
        QuickTogglePill(
            title: render.quickListenLabel,
            systemImage: render.outputChecked ? "speaker.wave.2.fill" : "speaker.slash.fill",
            active: render.quickListenActive,
            enabled: render.outputToggleEnabled,
            accessibilityLabel: Strings.enableAudio,
            accessibilityValue: render.outputStateText
        ) {
            model.changeOutput(!render.outputChecked)
        }
        QuickTogglePill(
            title: render.quickMicLabel,
            systemImage: render.micChecked ? "mic.fill" : "mic.slash.fill",
            active: render.quickMicActive,
            enabled: render.micToggleEnabled,
            accessibilityLabel: Strings.enableMicrophone,
            accessibilityValue: render.microphoneStateText
        ) {
            model.changeMicrophone(!render.micChecked)
        }
    }

    private static func titleColor(for tone: ControlsRender.StatusTone) -> Color {
        switch tone {
        case .ready: return Theme.statusReady
        case .connected: return Theme.statusConnected
        case .attention: return Theme.statusAttention
        }
    }

    private static func badgeBackground(for tone: ControlsRender.StatusTone) -> Color {
        switch tone {
        case .ready: return Theme.statusReadyBackground
        case .connected: return Theme.statusConnectedBackground
        case .attention: return Theme.statusAttentionBackground
        }
    }
}

/// Interactive pill toggle for Listen and Mic inside the status card.
private struct QuickTogglePill: View {
    let title: String
    let systemImage: String
    let active: Bool
    let enabled: Bool
    let accessibilityLabel: String
    let accessibilityValue: String
    let action: () -> Void

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: Theme.controlCornerRadius, style: .continuous)
        let activeFill = active ? Theme.pillActiveBackground : Theme.pillInactiveBackground
        let fill = enabled ? activeFill : Theme.controlDisabled
        let stroke = !enabled ? Theme.controlDisabledBorder : (active ? Theme.accent : Theme.surfaceBorder)
        let textColor = !enabled ? Theme.textDisabled : (active ? Theme.textPrimary : Theme.textSecondary)
        let iconColor = !enabled ? Theme.textDisabled : (active ? Theme.accent : Theme.textSecondary)

        Button(action: action) {
            HStack(spacing: 6) {
                Image(systemName: systemImage)
                    .font(.subheadline.weight(.medium))
                    .foregroundStyle(iconColor)
                Text(title)
                    .font(.subheadline.weight(.medium))
                    .foregroundStyle(textColor)
                    .fixedSize(horizontal: false, vertical: true)
            }
            .frame(maxWidth: .infinity, minHeight: Theme.minimumTouchTarget)
            .padding(.horizontal, 10)
            .background(shape.fill(fill))
            .overlay(shape.stroke(stroke, lineWidth: 1))
            .contentShape(shape)
        }
        .buttonStyle(.plain)
        .disabled(!enabled)
        .accessibilityLabel(accessibilityLabel)
        .accessibilityValue(accessibilityValue)
    }
}

/// The iOS-only `Open Settings` link (status card, scan status, discovery status): opens MicDrop's page
/// in Settings (`UIApplication.openSettingsURLString`).
struct SettingsLinkButton: View {
    let action: () -> Void

    init(action: @escaping () -> Void) {
        self.action = action
    }

    var body: some View {
        Button(Strings.openSettings, action: action)
            .buttonStyle(.borderless)
            .frame(minHeight: Theme.minimumTouchTarget)
    }
}
