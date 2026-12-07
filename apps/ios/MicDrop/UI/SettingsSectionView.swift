// Collapsible settings card (`SettingsSection.kt:9-54`, `MainActivity.kt:331-342`, `:592-597`).

import MicDropCore
import SwiftUI

/// The five sections of the main screen in Android's order (`listOf(connectionSection, outputSection,
/// microphoneSection, advancedSection, diagnosticsSection)`), with their persisted expansion keys and defaults.
enum SettingsSectionID: String, CaseIterable, Hashable, Sendable {
    case connection
    case output
    case microphone
    case advanced
    case diagnostics

    /// `@SceneStorage` key (Android instance-state key): `section.connection` etc. Like Android, the former
    /// `section.debugging` key is not read (no migration).
    var storageKey: String { "section." + rawValue }

    /// Connection setup starts expanded; the others start collapsed.
    var defaultExpanded: Bool { self == .connection }

    /// Connection setup repeats its first line at the top of the body, so hide its summary while expanded.
    /// Advanced (recovery window) and Diagnostics (app version) show summary-only details and keep theirs.
    var hidesSummaryWhenExpanded: Bool { self == .connection }

    /// Whether the section summary line should be rendered for the given text and expansion state.
    func showsSummary(_ summary: String, expanded: Bool) -> Bool {
        !summary.allSatisfy(\.isWhitespace) && !(hidesSummaryWhenExpanded && expanded)
    }

    /// Auto-collapse Connection setup on launch once a saved pairing is loaded, unless the user toggled it.
    static func shouldAutoCollapseConnection(savedPaired: Bool, userToggled: Bool) -> Bool {
        savedPaired && !userToggled
    }

    /// `strings.xml:11,12,19,20,25`.
    var title: String {
        switch self {
        case .connection: return Strings.connectionSetup
        case .output: return Strings.audioOutput
        case .microphone: return Strings.microphone
        case .advanced: return Strings.advanced
        case .diagnostics: return Strings.diagnostics
        }
    }
}

/// A programmatic "expand and scroll to" request from the view model (Android `expand(true)` when an
/// error needs attention). `serial` makes repeated requests for the same section observable.
struct SectionRequest: Equatable, Sendable {
    let section: SettingsSectionID
    let serial: UInt64
}

/// Header button (title + right-aligned chevron; accent while expanded, primary text while collapsed),
/// optional summary line, hairline divider, and body while expanded.
struct SettingsSectionView<Content: View>: View {
    let section: SettingsSectionID
    let summary: String
    @Binding var expanded: Bool
    let onUserToggle: ((Bool) -> Void)?
    let content: Content

    init(
        _ section: SettingsSectionID, summary: String, expanded: Binding<Bool>,
        onUserToggle: ((Bool) -> Void)? = nil,
        @ViewBuilder content: () -> Content
    ) {
        self.section = section
        self.summary = summary
        self._expanded = expanded
        self.onUserToggle = onUserToggle
        self.content = content()
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            Button {
                expanded.toggle()
                onUserToggle?(expanded)
            } label: {
                HStack(spacing: 8) {
                    Text(section.title)
                        .font(Theme.sectionHeaderFont)
                        .foregroundStyle(expanded ? Theme.accent : Theme.textPrimary)
                    Spacer(minLength: 8)
                    Image(systemName: expanded ? "chevron.down" : "chevron.right")
                        .font(.subheadline.weight(.semibold))
                        .foregroundStyle(expanded ? Theme.accent : Theme.textSecondary)
                }
                .frame(maxWidth: .infinity, minHeight: Theme.minimumTouchTarget + 4, alignment: .leading)
                .padding(.horizontal, 14)
                .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .background(Theme.surface)
            .accessibilityLabel(section.title)
            .accessibilityValue(expanded ? Strings.sectionExpanded : Strings.sectionCollapsed)
            .accessibilityAddTraits(.isHeader)

            if section.showsSummary(summary, expanded: expanded) {
                HelpText(summary, padded: false)
                    .padding(.horizontal, 14)
                    .padding(.bottom, 12)
            }

            if expanded {
                Divider()
                    .overlay(Theme.surfaceBorder)
                VStack(alignment: .leading, spacing: 10) {
                    content
                }
                .padding(EdgeInsets(top: 12, leading: 14, bottom: 14, trailing: 14))
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .settingsCard()
    }
}
