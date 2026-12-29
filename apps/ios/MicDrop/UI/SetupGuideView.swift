// SPDX-License-Identifier: MPL-2.0

import MicDropCore
import SwiftUI

/// Expands inline so the session controls remain accessible while reading.
struct SetupGuideView: View {
    enum Topic {
        case listen
        case microphone
    }

    let topic: Topic
    var showDesktopAppShare = false
    @AppStorage("setup-guide.language") private var choice = ""

    private var pickerChoice: Binding<String> {
        Binding(get: { SetupGuide.pickerChoice(choice) }, set: { choice = $0 })
    }

    var body: some View {
        let preferred = Locale.preferredLanguages
        if let guide = SetupGuide.selected(choice, preferred: preferred) {
            DisclosureGroup {
                VStack(alignment: .leading, spacing: 10) {
                    Picker(guide.languages, selection: pickerChoice) {
                        Text(verbatim: guide.automaticLabel(preferred: preferred)).tag("")
                        ForEach(SetupGuide.guides) { entry in
                            Text(entry.name).tag(entry.id)
                        }
                    }
                    .pickerStyle(.menu)
                    .frame(minHeight: Theme.minimumTouchTarget, alignment: .leading)
                    if topic == .listen && showDesktopAppShare {
                        ShareLink(item: Strings.desktopAppURLString) {
                            Label {
                                Text(verbatim: guide.shareDesktopApp)
                                    .multilineTextAlignment(.leading)
                                    .fixedSize(horizontal: false, vertical: true)
                            } icon: {
                                Image(systemName: "square.and.arrow.up")
                            }
                            .frame(minHeight: Theme.minimumTouchTarget, alignment: .leading)
                        }
                    }
                    HelpText(
                        (topic == .listen ? guide.listen : guide.mic).joined(separator: "\n\n"),
                        padded: false
                    )
                    .textSelection(.enabled)
                }
            } label: {
                let title = topic == .listen ? guide.listenTitle : guide.micTitle
                HStack(spacing: 8) {
                    Image(systemName: "globe").accessibilityHidden(true)
                    Text(verbatim: "\(title) · \(guide.languages)")
                        .multilineTextAlignment(.leading)
                        .fixedSize(horizontal: false, vertical: true)
                }
                .font(.subheadline.weight(.medium))
                .foregroundStyle(Theme.accent)
                .frame(minHeight: Theme.minimumTouchTarget, alignment: .leading)
            }
            .tint(Theme.accent)
            .environment(\.locale, Locale(identifier: guide.id))
            .environment(\.layoutDirection, guide.rightToLeft ? .rightToLeft : .leftToRight)
        }
    }
}
