// Color tokens, typography, the card and the button styles (`res/values/colors.xml`, `res/values/styles.xml`,
// `res/color/button_surface.xml`, `res/color/button_primary.xml`, `res/drawable/settings_card.xml`).

import MicDropCore
import SwiftUI
import UIKit

/// The MicDrop palette: the Windows desktop's dark slate and gold in both system appearances (removed Android's
/// `values-night` resources; `Theme.MicDrop` is now `Theme.Material.NoActionBar` with `windowLightStatusBar` false).
/// The app forces the dark appearance (`MicDropApp`, Info.plist `UIUserInterfaceStyle`), so the status bar, alerts,
/// confirmation dialogs, sheets and the keyboard match.
enum Theme {
    /// Window background (`#202831`).
    static let appBackground = color(0x202831)
    /// Cards, section headers, toasts and the notices sheet (`#2A3541`).
    static let surface = color(0x2A3541)
    /// Card, toast and text field stroke (`#394551`).
    static let surfaceBorder = color(0x394551)
    /// Text field background (`#1B222A`).
    static let inputBackground = color(0x1B222A)
    /// Title, status title, expanded section headers, Connect, toggles and the text field tint (`#D4AC45`).
    static let accent = color(0xD4AC45)
    /// Body text and collapsed section headers (`#E9EEF2`).
    static let textPrimary = color(0xE9EEF2)
    /// Help, summaries, diagnostics and the invitation hint (`#BDC8D2`).
    static let textSecondary = color(0xBDC8D2)
    /// Disabled text field text and hint, disabled buttons and route picker row (`#6E7E8E`).
    static let textDisabled = color(0x6E7E8E)
    /// Tonal secondary button fill (`control_surface`, `#344250`).
    static let controlSurface = color(0x344250)
    /// Tonal secondary button border (`control_surface_border`, `#465666`).
    static let controlSurfaceBorder = color(0x465666)
    /// Disabled fill of button styles (`control_disabled`, `#25303B`).
    static let controlDisabled = color(0x25303B)
    /// Disabled border of button styles (`control_disabled_border`, `#323F4D`).
    static let controlDisabledBorder = color(0x323F4D)
    /// Secondary button text (`on_control`, `#E9EEF2`).
    static let onControl = color(0xE9EEF2)
    /// Primary gold button text (`on_primary`, `#161C22`).
    static let onPrimary = color(0x161C22)
    /// Pressed button overlay (`control_highlight`, `#33D4AC45`: the accent at alpha 0x33).
    static let controlHighlight = color(0xD4AC45, alpha: 0x33)
    /// Destructive button fill (`destructive_surface`, `#3E272B`).
    static let destructiveSurface = color(0x3E272B)
    /// Destructive button border (`destructive_border`, `#7A4247`).
    static let destructiveBorder = color(0x7A4247)
    /// Status title while ready, stopped, or in progress (`status_ready`, `#D4AC45`).
    static let statusReady = accent
    /// Status title while connected and streaming (`status_connected`, `#6AD49A`).
    static let statusConnected = color(0x6AD49A)
    /// Status title when connection or device selection needs attention (`status_attention`, `#F28B82`).
    static let statusAttention = color(0xF28B82)
    /// Status badge tinted fills matching Android (`status_*_bg`).
    static let statusReadyBackground = color(0xD4AC45, alpha: 0x24)
    static let statusConnectedBackground = color(0x6AD49A, alpha: 0x24)
    static let statusAttentionBackground = color(0xF28B82, alpha: 0x24)
    /// Quick-toggle pill fills (`pill_active_bg`, `pill_inactive_bg`).
    static let pillActiveBackground = color(0xD4AC45, alpha: 0x2B)
    static let pillInactiveBackground = color(0x232D37)

    /// UIKit accent for `AVRoutePickerView.activeTintColor` and the volume slider.
    static let accentUIColor = uiColor(0xD4AC45)

    // MARK: Typography (Android sp → iOS points, scaled with Dynamic Type)

    /// Title 26 sp → `.title` medium.
    static let titleFont = Font.title.weight(.medium)
    /// Section header 16.5 sp → `.body` medium.
    static let sectionHeaderFont = Font.body.weight(.medium)
    /// Status text 15 sp → `.subheadline`.
    static let statusTextFont = Font.subheadline
    /// Diagnostics 12 sp → `.caption` monospaced.
    static let diagnosticsFont = Font.system(.caption, design: .monospaced)
    /// Status title 15 pt, scaled relative to `.subheadline` (use with `@ScaledMetric`).
    static let statusTitleSize: CGFloat = 15
    /// Help / summary 14 pt, scaled relative to `.subheadline` (use with `@ScaledMetric`).
    static let helpSize: CGFloat = 14
    /// Minimum touch target (Android 48 dp → 44 pt).
    static let minimumTouchTarget: CGFloat = 44

    // MARK: Card (`settings_card.xml`: surface fill, 1 dp border, 12 dp corners)

    static let cardCornerRadius: CGFloat = 12

    // MARK: Buttons (`button_*_bg.xml`: 10 dp corners)

    static let controlCornerRadius: CGFloat = 10

    private static func color(_ rgb: UInt32, alpha: UInt32 = 0xFF) -> Color {
        Color(uiColor: uiColor(rgb, alpha: alpha))
    }

    private static func uiColor(_ rgb: UInt32, alpha: UInt32 = 0xFF) -> UIColor {
        UIColor(
            red: CGFloat((rgb >> 16) & 0xFF) / 255,
            green: CGFloat((rgb >> 8) & 0xFF) / 255,
            blue: CGFloat(rgb & 0xFF) / 255,
            alpha: CGFloat(alpha & 0xFF) / 255)
    }
}

/// The `settings_card` background: surface fill, 1 pt `surfaceBorder` stroke, 12 pt corners.
struct SettingsCardModifier: ViewModifier {
    func body(content: Content) -> some View {
        content
            .background(
                RoundedRectangle(cornerRadius: Theme.cardCornerRadius, style: .continuous)
                    .fill(Theme.surface)
            )
            .overlay(
                RoundedRectangle(cornerRadius: Theme.cardCornerRadius, style: .continuous)
                    .stroke(Theme.surfaceBorder, lineWidth: 1)
            )
            .clipShape(RoundedRectangle(cornerRadius: Theme.cardCornerRadius, style: .continuous))
    }
}

/// "Help style" text: 14 pt relative to `.subheadline`, `textSecondary` by default, leading, wrapping.
struct HelpText: View {
    let text: String
    let padded: Bool
    let color: Color
    @ScaledMetric(relativeTo: .subheadline) private var size: CGFloat = Theme.helpSize

    init(_ text: String, padded: Bool = true, color: Color = Theme.textSecondary) {
        self.text = text
        self.padded = padded
        self.color = color
    }

    var body: some View {
        Text(text)
            .font(.system(size: size))
            .foregroundStyle(color)
            .frame(maxWidth: .infinity, alignment: .leading)
            .fixedSize(horizontal: false, vertical: true)
            .padding(.top, padded ? 4 : 0)
            .padding(.bottom, padded ? 6 : 0)
    }
}

/// Compact borderless accent link that opens an informational alert dialog.
struct LearnMoreLink: View {
    let title: String
    let detail: String
    @State private var presented = false

    init(title: String, detail: String) {
        self.title = title
        self.detail = detail
    }

    var body: some View {
        Button {
            presented = true
        } label: {
            Label(Strings.learnMore, systemImage: "info.circle")
                .font(.subheadline.weight(.medium))
                .foregroundStyle(Theme.accent)
        }
        .buttonStyle(.plain)
        .frame(minHeight: Theme.minimumTouchTarget, alignment: .leading)
        .alert(title, isPresented: $presented) {
            Button(Strings.ok, role: .cancel) {}
        } message: {
            Text(detail)
        }
    }
}

/// A full-width button label with an optional leading SF Symbol, up to two lines of text, and 44 pt touch target.
struct WideButtonLabel: View {
    let title: String
    let systemImage: String?

    init(_ title: String, systemImage: String? = nil) {
        self.title = title
        self.systemImage = systemImage
    }

    var body: some View {
        HStack(spacing: 8) {
            if let systemImage {
                Image(systemName: systemImage)
                    .font(.body.weight(.medium))
            }
            Text(title)
                .lineLimit(2)
                .multilineTextAlignment(.center)
        }
        .frame(maxWidth: .infinity, minHeight: Theme.minimumTouchTarget - 16)
    }
}

/// Tonal secondary buttons (`button_tonal_bg.xml`): dark slate fill, subtle border, light text.
struct SurfaceButtonStyle: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        ControlButtonBody(
            configuration: configuration,
            fill: Theme.controlSurface,
            border: Theme.controlSurfaceBorder,
            foreground: Theme.onControl,
            pressedOverlay: Theme.controlHighlight
        )
        .font(.body.weight(.medium))
    }
}

/// Primary gold buttons (`button_primary_bg.xml`): `accent` fill, deep slate semibold text.
struct PrimaryButtonStyle: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        ControlButtonBody(
            configuration: configuration,
            fill: Theme.accent,
            border: nil,
            foreground: Theme.onPrimary,
            pressedOverlay: Theme.controlHighlight
        )
        .font(.body.weight(.semibold))
    }
}

/// Destructive buttons (`button_destructive_bg.xml`): subtle coral-tinted surface for Stop and Forget.
struct DestructiveButtonStyle: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        ControlButtonBody(
            configuration: configuration,
            fill: Theme.destructiveSurface,
            border: Theme.destructiveBorder,
            foreground: Theme.statusAttention,
            pressedOverlay: Theme.statusAttentionBackground
        )
        .font(.body.weight(.medium))
    }
}

/// Shared button chrome: 44 pt minimum height, 10 pt corners, subtle border, and clear disabled styling.
private struct ControlButtonBody: View {
    let configuration: ButtonStyleConfiguration
    let fill: Color
    let border: Color?
    let foreground: Color
    let pressedOverlay: Color
    @Environment(\.isEnabled) private var isEnabled

    var body: some View {
        let shape = RoundedRectangle(cornerRadius: Theme.controlCornerRadius, style: .continuous)
        let activeBorder = isEnabled ? border : Theme.controlDisabledBorder
        configuration.label
            .foregroundStyle(isEnabled ? foreground : Theme.textDisabled)
            .padding(.vertical, 8)
            .padding(.horizontal, 14)
            .frame(minHeight: Theme.minimumTouchTarget)
            .background(shape.fill(isEnabled ? fill : Theme.controlDisabled))
            .overlay {
                if let activeBorder {
                    shape.stroke(activeBorder, lineWidth: 1)
                }
            }
            .overlay(shape.fill(configuration.isPressed ? pressedOverlay : Color.clear))
            .opacity(configuration.isPressed ? 0.88 : 1)
            .contentShape(shape)
    }
}

extension View {
    /// Applies `SettingsCardModifier`.
    func settingsCard() -> some View {
        modifier(SettingsCardModifier())
    }
}
