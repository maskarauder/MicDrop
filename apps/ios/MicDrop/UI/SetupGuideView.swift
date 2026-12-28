// SPDX-License-Identifier: MPL-2.0

import SwiftUI

/// Expands inline so the session controls remain accessible while reading.
struct SetupGuideView: View {
    enum Topic {
        case listen
        case microphone
    }

    let topic: Topic
    @AppStorage("setup-guide.language") private var choice = ""

    var body: some View {
        if let guide = SetupGuide.selected(choice, preferred: Locale.preferredLanguages) {
            DisclosureGroup {
                VStack(alignment: .leading, spacing: 10) {
                    Picker(guide.languages, selection: $choice) {
                        Text(guide.automatic).tag("")
                        ForEach(SetupGuide.guides) { entry in
                            Text(entry.name).tag(entry.id)
                        }
                    }
                    .pickerStyle(.menu)
                    .frame(minHeight: Theme.minimumTouchTarget, alignment: .leading)
                    HelpText(
                        (topic == .listen ? guide.listen : guide.mic).joined(separator: "\n\n"),
                        padded: false
                    )
                    .textSelection(.enabled)
                }
            } label: {
                let title = topic == .listen ? guide.listenTitle : guide.micTitle
                Text(verbatim: "\(title) · \(guide.languages)")
                    .font(.subheadline.weight(.medium))
                    .foregroundStyle(Theme.accent)
                    .multilineTextAlignment(.leading)
                    .fixedSize(horizontal: false, vertical: true)
                    .frame(minHeight: Theme.minimumTouchTarget, alignment: .leading)
            }
            .tint(Theme.accent)
            .environment(\.locale, Locale(identifier: guide.id))
            .environment(\.layoutDirection, guide.rightToLeft ? .rightToLeft : .leftToRight)
        }
    }
}
