// Connection setup section body (order is significant, `MainActivity.kt:384-389`).

import MicDropCore
import SwiftUI

/// Saved-connection text, help, the invitation field, Scan pairing QR (+ status), Find Windows on LAN
/// (+ status and one row per discovered host), Cancel pairing, Change Windows address and Forget. The phone
/// settings opt-in and Connection settings are in Advanced (`AdvancedSectionView`).
struct ConnectionSectionView: View {
    let model: MainViewModel
    var invitationFocused: FocusState<Bool>.Binding
    @Environment(\.openURL) private var openURL
    @Environment(\.scenePhase) private var scenePhase

    init(model: MainViewModel, invitationFocused: FocusState<Bool>.Binding) {
        self.model = model
        self.invitationFocused = invitationFocused
    }

    var body: some View {
        let render = model.render
        VStack(alignment: .leading, spacing: 10) {
            // 1. Saved connection (selectable so the request ID can be read and copied).
            if !render.savedMessage.isEmpty {
                HelpText(render.savedMessage)
                    .textSelection(.enabled)
                    .accessibilityLabel(Text(verbatim: model.approvalAccessibilityLabel ?? render.savedMessage))
            }
            // 2. Concise setup instructions + tappable link to the free desktop companion app.
            HelpText(Strings.connectionHelp, padded: false)
            Button {
                if model.render.desktopAppLinkEnabled, let url = URL(string: Strings.desktopAppURLString) {
                    openURL(url)
                }
            } label: {
                Text(Strings.desktopAppLink)
                    .font(.subheadline.weight(.medium))
                    .foregroundStyle(render.desktopAppLinkEnabled ? Theme.accent : Theme.textSecondary)
                    .multilineTextAlignment(.leading)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            .buttonStyle(.plain)
            .disabled(!render.desktopAppLinkEnabled)
            .frame(minHeight: Theme.minimumTouchTarget, alignment: .leading)
            // 3. Scan pairing QR: primary gold CTA when unpaired, tonal once paired or a link is entered.
            if render.emphasizeScanAction {
                Button {
                    model.scanTapped()
                } label: {
                    WideButtonLabel(Strings.scanPairing, systemImage: "qrcode.viewfinder")
                }
                .buttonStyle(PrimaryButtonStyle())
                .disabled(!render.scanEnabled)
            } else {
                Button {
                    model.scanTapped()
                } label: {
                    WideButtonLabel(Strings.scanPairing, systemImage: "qrcode.viewfinder")
                }
                .buttonStyle(SurfaceButtonStyle())
                .disabled(!render.scanEnabled)
            }
            if !model.scanStatus.isEmpty {
                HelpText(model.scanStatus)
            }
            if model.scanPreview != nil {
                Button(Strings.clearScannedCode) { model.clearScannedInvitation() }
                    .frame(minHeight: Theme.minimumTouchTarget)
                    .disabled(!render.invitationEnabled)
            }
            if model.scanSettingsVisible {
                SettingsLinkButton { model.openSettingsTapped() }
            }
            SetupGuideView(topic: .listen, showDesktopAppShare: render.showDesktopAppShare)
            // 4. Local network discovery: button, status (+ Settings link while Local Network is blocked), rows.
            Button {
                model.findTapped()
            } label: {
                WideButtonLabel(render.discoveryButtonLabel, systemImage: "wifi")
            }
            .buttonStyle(SurfaceButtonStyle())
            .disabled(!render.discoveryEnabled)
            if !render.discoveryStatus.isEmpty {
                HelpText(render.discoveryStatus)
            }
            if render.discoverySettingsVisible {
                SettingsLinkButton { model.openSettingsTapped() }
            }
            ForEach(render.discoveryRows) { row in
                Button {
                    model.discoveredHostTapped(row.host)
                } label: {
                    WideButtonLabel(row.label)
                }
                .buttonStyle(SurfaceButtonStyle())
                .disabled(!row.enabled)
            }
            // 5. Manual invitation field: never persisted, at most 4096 characters, no suggestions/autofill.
            TextField(
                Strings.invitationHint, text: invitationBinding,
                prompt: Text(Strings.invitationHint)
                    .foregroundStyle(render.invitationEnabled ? Theme.textSecondary : Theme.textDisabled),
                axis: .vertical
            )
            .lineLimit(1...3)
            .textInputAutocapitalization(.never)
            .autocorrectionDisabled()
            .keyboardType(.asciiCapable)
            .textContentType(nil)
            .privacySensitive()
            .redacted(reason: scenePhase != .active && !model.invitationText.isEmpty ? .placeholder : [])
            .submitLabel(.done)
            .focused(invitationFocused)
            .foregroundStyle(render.invitationEnabled ? Theme.textPrimary : Theme.textDisabled)
            .padding(12)
            .background(
                RoundedRectangle(cornerRadius: Theme.controlCornerRadius, style: .continuous)
                    .fill(Theme.inputBackground)
            )
            .overlay(
                RoundedRectangle(cornerRadius: Theme.controlCornerRadius, style: .continuous)
                    .stroke(
                        model.invitationPrompt.isEmpty ? Theme.surfaceBorder : Theme.statusAttention,
                        lineWidth: 1)
            )
            .disabled(!render.invitationEnabled)
            if !model.invitationPrompt.isEmpty {
                HelpText(model.invitationPrompt, padded: false, color: Theme.statusAttention)
            }
            // 6. Cancel pairing (only while pairing).
            if render.cancelPairingVisible {
                Button {
                    model.cancelPairingTapped()
                } label: {
                    WideButtonLabel(Strings.cancelPairing)
                }
                .buttonStyle(DestructiveButtonStyle())
                .disabled(!render.cancelPairingEnabled)
            }
            // 7. Change computer address (only when paired).
            if render.addressVisible {
                Button {
                    model.changeAddressTapped()
                } label: {
                    WideButtonLabel(Strings.changeAddress)
                }
                .buttonStyle(SurfaceButtonStyle())
                .disabled(!render.addressEnabled)
            }
            // 8. Forget saved connection.
            Button {
                model.forgetTapped()
            } label: {
                WideButtonLabel(Strings.forgetConnection)
            }
            .buttonStyle(DestructiveButtonStyle())
            .disabled(!render.forgetEnabled)
        }
    }

    /// User edits go through the model (truncation to 4096 characters, re-derive on every change).
    private var invitationBinding: Binding<String> {
        Binding(
            get: { model.invitationText },
            set: { model.invitationChanged($0) })
    }
}
