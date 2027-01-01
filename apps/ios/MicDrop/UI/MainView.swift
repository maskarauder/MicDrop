// The single main screen (`MainActivity.kt:282-525`).
//
// Scroll view with the header, status card and five collapsible sections (Connection setup, Audio output,
// Microphone, Advanced, Diagnostics); a persistent action bar (`Connect | Stop`, then `Pause playback`)
// outside the scroll view, kept above the keyboard by `.safeAreaInset(edge: .bottom)`; toasts above the
// action bar; dialogs, alerts, the scanner cover and the notices sheet. Section expansion persists in
// `@SceneStorage` (`section.connection` … `section.diagnostics`).

import MicDropCore
import SwiftUI
import UIKit

private enum MainViewAnchor: Hashable {
    case top
    case status
}

struct MainView: View {
    @Bindable var model: MainViewModel
    #if DEBUG
        private let screenshotEnvironment: ScreenshotEnvironment?
        @State private var screenshotPrepared = false
    #endif

    @Environment(\.scenePhase) private var scenePhase
    @SceneStorage("section.connection") private var connectionExpanded = true
    @SceneStorage("section.output") private var outputExpanded = false
    @SceneStorage("section.microphone") private var microphoneExpanded = false
    @SceneStorage("section.advanced") private var advancedExpanded = false
    @SceneStorage("section.diagnostics") private var diagnosticsExpanded = false
    @State private var userToggledConnection = false
    @State private var autoCollapsedConnection = false
    @FocusState private var invitationFocused: Bool
    @AccessibilityFocusState(for: .voiceOver) private var approvalFocused: Bool

    private var isScreenshotMode: Bool {
        #if DEBUG
            return screenshotEnvironment != nil
        #else
            return false
        #endif
    }

    #if DEBUG
        init(model: MainViewModel, screenshotEnvironment: ScreenshotEnvironment? = nil) {
            self.model = model
            self.screenshotEnvironment = screenshotEnvironment
        }
    #else
        init(model: MainViewModel) {
            self.model = model
        }
    #endif

    var body: some View {
        let discoveryAlert = model.discoveryAlert
        let dialogID = model.deviceDialogID
        ScrollViewReader { proxy in
            ScrollView(.vertical) {
                VStack(alignment: .leading, spacing: 0) {
                    HeaderView()
                        .id(MainViewAnchor.top)
                    StatusCardView(model: model, approvalFocused: $approvalFocused)
                        .padding(.bottom, 8)
                        .id(MainViewAnchor.status)
                    VStack(spacing: 12) {
                        SettingsSectionView(
                            .connection, summary: model.render.connectionSummary,
                            expanded: $connectionExpanded,
                            onUserToggle: { _ in userToggledConnection = true }
                        ) {
                            ConnectionSectionView(model: model, invitationFocused: $invitationFocused)
                        }
                        .id(SettingsSectionID.connection)
                        SettingsSectionView(
                            .output, summary: model.render.outputSummary,
                            expanded: $outputExpanded
                        ) {
                            OutputSectionView(model: model)
                        }
                        .id(SettingsSectionID.output)
                        SettingsSectionView(
                            .microphone, summary: model.render.microphoneSummary,
                            expanded: $microphoneExpanded
                        ) {
                            MicrophoneSectionView(model: model)
                        }
                        .id(SettingsSectionID.microphone)
                        SettingsSectionView(
                            .advanced, summary: model.render.advancedSummary,
                            expanded: $advancedExpanded
                        ) {
                            AdvancedSectionView(model: model)
                        }
                        .id(SettingsSectionID.advanced)
                        SettingsSectionView(
                            .diagnostics, summary: model.render.diagnosticsSummary,
                            expanded: $diagnosticsExpanded
                        ) {
                            DiagnosticsSectionView(model: model)
                        }
                        .id(SettingsSectionID.diagnostics)
                    }
                    .padding(.top, 8)
                }
                .padding(.horizontal, 16)
                .padding(.top, 12)
                .padding(.bottom, 16)
            }
            #if DEBUG
                .scrollIndicators(screenshotEnvironment == nil ? .automatic : .hidden)
                .task(id: scenePhase) {
                    guard let screenshotEnvironment, scenePhase == .active, !screenshotPrepared else { return }
                    screenshotEnvironment.activateIfNeeded()
                    let scene = screenshotEnvironment.launch.scene
                    var noAnimation = Transaction()
                    noAnimation.disablesAnimations = true
                    withTransaction(noAnimation) {
                        connectionExpanded = scene == .connection
                        outputExpanded = scene == .connectedOutput
                        microphoneExpanded = scene == .microphone
                        advancedExpanded = false
                        diagnosticsExpanded = scene == .diagnostics
                    }
                    do {
                        try await Task.sleep(for: .milliseconds(250))
                    } catch {
                        return
                    }
                    guard !Task.isCancelled else { return }
                    withTransaction(noAnimation) {
                        switch scene {
                        case .connection:
                            proxy.scrollTo(MainViewAnchor.top, anchor: .top)
                        case .connectedOutput:
                            proxy.scrollTo(MainViewAnchor.status, anchor: .top)
                        case .microphone:
                            proxy.scrollTo(SettingsSectionID.microphone, anchor: .top)
                        case .diagnostics:
                            proxy.scrollTo(SettingsSectionID.diagnostics, anchor: .top)
                        }
                    }
                    do {
                        try await Task.sleep(for: .milliseconds(350))
                    } catch {
                        return
                    }
                    guard !Task.isCancelled else { return }
                    screenshotPrepared = true
                    screenshotEnvironment.launch.writeReadyMarker()
                }
            #endif
            .scrollDismissesKeyboard(.interactively)
            .onChange(of: model.approvalFocusRequest) { _, request in
                guard scenePhase == .active, let request, request == model.approvalFocusRequest else {
                    approvalFocused = false
                    return
                }
                invitationFocused = false
                proxy.scrollTo(MainViewAnchor.status, anchor: .top)
                approvalFocused = true
            }
            .onChange(of: model.sectionRequest) { _, request in
                guard let request else { return }
                setExpanded(request.section)
                withAnimation { proxy.scrollTo(request.section, anchor: .top) }
            }
        }
        .overlay(alignment: .bottom) {
            ToastOverlay(center: model.toasts)
        }
        .safeAreaInset(edge: .top, spacing: 0) {
            Theme.appBackground
                .frame(height: 4)
                .background(Theme.appBackground.ignoresSafeArea(edges: .top))
        }
        .safeAreaInset(edge: .bottom, spacing: 0) {
            ActionBarView(model: model)
        }
        .background(Theme.appBackground.ignoresSafeArea())
        .tint(Theme.accent)
        .toolbar {
            ToolbarItemGroup(placement: .keyboard) {
                Spacer()
                Button(Strings.done) { invitationFocused = false }
            }
        }
        .onChange(of: model.invitationFocusRequest) { _, _ in
            invitationFocused = true
        }
        .onChange(of: scenePhase, initial: true) { _, phase in
            model.scenePhaseChanged(phase)
        }
        .onChange(of: model.render.savedWorking, initial: true) { _, working in
            guard !isScreenshotMode, !autoCollapsedConnection, !working else { return }
            autoCollapsedConnection = true
            if SettingsSectionID.shouldAutoCollapseConnection(
                savedPaired: model.render.savedPaired,
                userToggled: userToggledConnection
            ) {
                connectionExpanded = false
            }
        }
        // Media output list; iOS replaces Android's "Device missing?" button with a message that points to the picker
        // row (D042).
        .confirmationDialog(
            Strings.chooseOutput,
            isPresented: Binding(
                get: { dialogID == model.deviceDialogID && model.outputChoicesDialog != nil },
                set: { if !$0, dialogID == model.deviceDialogID { model.outputChoicesDialog = nil } }),
            titleVisibility: .visible,
            presenting: model.outputChoicesDialog
        ) { choices in
            ForEach(choices) { choice in
                Button(choice.title) { model.chooseOutput(choice, from: dialogID) }
            }
            Button(Strings.cancel, role: .cancel) {}
        } message: { _ in
            Text(model.render.outputDialogMessage)
        }
        // Microphone input list; iOS replaces Android's "Bluetooth settings" button with a message.
        .confirmationDialog(
            Strings.microphoneDialogTitle,
            isPresented: Binding(
                get: { dialogID == model.deviceDialogID && model.inputChoicesDialog != nil },
                set: { if !$0, dialogID == model.deviceDialogID { model.inputChoicesDialog = nil } }),
            titleVisibility: .visible,
            presenting: model.inputChoicesDialog
        ) { choices in
            ForEach(choices) { choice in
                Button(choice.title) { model.chooseMicrophone(choice, from: dialogID) }
            }
            Button(Strings.cancel, role: .cancel) {}
        } message: { _ in
            Text(model.render.inputDialogMessage)
        }
        // Discovered host: saved candidate or pair first.
        .alert(
            discoveryAlert?.title ?? "",
            isPresented: Binding(
                get: { discoveryAlert != nil && model.discoveryAlert == discoveryAlert },
                set: { if !$0, let discoveryAlert { model.hideDiscoveryAlert(discoveryAlert) } }),
            presenting: discoveryAlert
        ) { alert in
            Button(Strings.cancel, role: .cancel) { model.cancelDiscoveryAlert(alert) }
            if alert.choice != nil {
                Button(Strings.connect) { model.confirmDiscoveredConnect(alert) }
            } else {
                Button(Strings.discoveryPaste) { model.pasteFromDiscoveryDialog(alert) }
                Button(Strings.scanPairing) { model.scanFromDiscoveryDialog(alert) }
            }
        } message: { alert in
            Text(alert.message)
        }
        // Keep corrections in place. An alert action dismisses its fields even on invalid input.
        .sheet(
            isPresented: Binding(
                get: { model.addressForm != nil },
                set: { if !$0 { model.addressForm = nil } })
        ) {
            AddressEditor(model: model)
        }
        .fullScreenCover(isPresented: $model.scannerPresented, onDismiss: { model.scannerDismissed() }) {
            QRScannerScreen { result in model.scannerFinished(result) }
        }
        .sheet(isPresented: $model.noticesPresented) {
            NoticesView()
        }
    }

    private func setExpanded(_ section: SettingsSectionID) {
        switch section {
        case .connection: connectionExpanded = true
        case .output: outputExpanded = true
        case .microphone: microphoneExpanded = true
        case .advanced: advancedExpanded = true
        case .diagnostics: diagnosticsExpanded = true
        }
    }
}

private struct AddressEditor: View {
    @Bindable var model: MainViewModel
    private static var saveError: String { Strings.addressSaveError }

    private func field(_ key: WritableKeyPath<MainViewModel.AddressForm, String>) -> Binding<String> {
        Binding(
            get: { model.addressForm?[keyPath: key] ?? "" },
            set: { if model.addressForm?.saving == false { model.addressForm?[keyPath: key] = $0 } })
    }

    var body: some View {
        let saving = model.addressForm?.saving == true
        NavigationStack {
            Form {
                Section {
                    // Both fields start filled. Keep their labels visible and let
                    // VoiceOver read each label once, with the editable value.
                    VStack(alignment: .leading, spacing: 4) {
                        Text(Strings.addressHostHint).font(.subheadline).accessibilityHidden(true)
                        TextField(Strings.addressHostHint, text: field(\.host))
                            .keyboardType(.numbersAndPunctuation)
                            .textInputAutocapitalization(.never)
                            .autocorrectionDisabled()
                            .accessibilityLabel(Text(Strings.addressHostHint))
                            .accessibilityHint(Strings.addressHostAccessibilityHint)
                    }
                    VStack(alignment: .leading, spacing: 4) {
                        Text(Strings.addressPortHint).font(.subheadline).accessibilityHidden(true)
                        TextField(Strings.addressPortHint, text: field(\.port))
                            .keyboardType(.asciiCapableNumberPad)
                            .accessibilityLabel(Text(Strings.addressPortHint))
                            .accessibilityHint(Strings.addressPortAccessibilityHint)
                    }
                } footer: {
                    if let form = model.addressForm {
                        if saving {
                            ProgressView(Strings.savingAddress)
                        } else if form.endpoint == nil {
                            Text(Strings.addressInvalid).foregroundStyle(.red)
                        } else if form.saveFailure != nil {
                            Text(Self.saveError).foregroundStyle(.red)
                        }
                        Text(Strings.changeAddressMessage)
                    }
                }
            }
            .disabled(saving)
            .onChange(of: model.addressForm?.saveFailure) { _, failure in
                if failure != nil && model.isScreenResumed {
                    UIAccessibility.post(notification: .announcement, argument: Self.saveError)
                }
            }
            .navigationTitle(Strings.changeAddress)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button(saving ? Strings.close : Strings.cancel) { model.addressForm = nil }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button(Strings.saveAddress) { model.saveAddress() }
                        .disabled(saving || !model.render.addressEnabled || model.addressForm?.endpoint == nil)
                }
            }
        }
    }
}

/// Brand badge + title (accent) and subtitle.
struct HeaderView: View {
    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 10) {
                ZStack {
                    RoundedRectangle(cornerRadius: 10, style: .continuous)
                        .fill(Theme.surface)
                        .overlay(
                            RoundedRectangle(cornerRadius: 10, style: .continuous)
                                .stroke(Theme.surfaceBorder, lineWidth: 1)
                        )
                    Image(systemName: "mic.fill")
                        .font(.system(size: 18, weight: .semibold))
                        .foregroundStyle(Theme.accent)
                }
                .frame(width: 36, height: 36)
                .accessibilityHidden(true)
                Text(Strings.appName)
                    .font(Theme.titleFont)
                    .foregroundStyle(Theme.accent)
                    .accessibilityAddTraits(.isHeader)
            }
            HelpText(Strings.subtitle, padded: false)
                .padding(.bottom, 12)
        }
    }
}
