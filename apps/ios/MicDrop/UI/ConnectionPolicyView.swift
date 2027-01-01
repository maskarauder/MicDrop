import MicDropCore
import SwiftUI

/// Edits a snapshot; Save applies to the next connection and never changes a running session, except
/// "Keep microphone active while muted in background", which a running session reads at its next
/// background/foreground step after a local Save that changed it (a Windows edit of it waits for the next
/// connection, `AdvancedAudioPreferencesStore`). Save writes only the values changed in the sheet, merged onto the
/// stores' current values (`ConnectionPolicySave`), so it never reverts a Windows edit (phone settings exchange v1)
/// that landed while the sheet was open. Neither Advanced audio value starts a session or capture.
struct ConnectionPolicyView: View {
    @Environment(\.dismiss) private var dismiss
    @State private var initialOrder: ConnectionPreferences.Order
    @State private var recoveryOrder: ConnectionPreferences.Order
    @State private var maxRestarts: Int
    @State private var seconds: [ConnectionPreferences.Timeout: String]
    @State private var bluetoothRecoverySeconds: String
    @State private var keepMicrophoneActive: Bool
    @State private var saveFailed = false
    @State private var savedAudioChanges = false
    /// Each file's baseline starts at the values shown when the sheet opened and advances on a successful write.
    @State private var opened: ConnectionPreferences
    @State private var openedAudio: AdvancedAudioPreferences
    /// **Restore defaults** was used: Save then writes every shown value.
    @State private var restored = false
    private let store: ConnectionPreferencesStore
    private let audioStore: AdvancedAudioPreferencesStore

    init(store: ConnectionPreferencesStore = .shared, audioStore: AdvancedAudioPreferencesStore = .shared) {
        self.store = store
        self.audioStore = audioStore
        let preferences = store.load()
        let audio = audioStore.load()
        _initialOrder = State(initialValue: preferences.initialOrder)
        _recoveryOrder = State(initialValue: preferences.recoveryOrder)
        _maxRestarts = State(initialValue: preferences.maxRestarts)
        _seconds = State(initialValue: Self.seconds(for: preferences))
        _bluetoothRecoverySeconds = State(
            initialValue: AdvancedAudioPreferences.seconds(audio.bluetoothRecoveryWindowMs))
        _keepMicrophoneActive = State(initialValue: audio.keepMicrophoneActiveWhileMuted)
        _opened = State(initialValue: preferences)
        _openedAudio = State(initialValue: audio)
    }

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    Picker(
                        L10n.string("policy.initial_connection", fallback: "Initial connection"),
                        selection: $initialOrder
                    ) { orderOptions }
                    Picker(
                        L10n.string("policy.recovery", fallback: "Recovery"),
                        selection: $recoveryOrder
                    ) { orderOptions }
                } header: {
                    Text(L10n.string("policy.connection_order", fallback: "Connection order"))
                } footer: {
                    Text(
                        L10n.string(
                            "policy.connection_order_footer",
                            fallback: "Applies to your next connection. "
                                + "Direct LAN is used only after verifying your saved computer.")
                    )
                }
                ForEach(ConnectionPreferences.Timeout.Group.allCases, id: \.self) { group in
                    Section(group.localizedLabel) {
                        ForEach(ConnectionPreferences.Timeout.allCases.filter { $0.group == group }, id: \.self) {
                            timeout in
                            VStack(alignment: .leading, spacing: 4) {
                                Text(timeout.localizedLabel)
                                HStack {
                                    TextField(
                                        L10n.string("policy.seconds_placeholder", fallback: "Seconds"),
                                        text: Binding(
                                            get: { seconds[timeout] ?? "" }, set: { seconds[timeout] = $0 })
                                    )
                                    .keyboardType(.decimalPad)
                                    .textInputAutocapitalization(.never)
                                    .autocorrectionDisabled()
                                    .accessibilityLabel(
                                        L10n.format(
                                            "policy.seconds_a11y", fallback: "%1$@, seconds", timeout.localizedLabel))
                                    Text(L10n.string("policy.seconds_unit", fallback: "seconds"))
                                        .foregroundStyle(.secondary)
                                }
                                if timeout.parseUserSeconds(seconds[timeout] ?? "") == nil {
                                    Text(
                                        Self.secondsRangeError(
                                            minimumMs: timeout.limits.minimumMs,
                                            maximumMs: timeout.limits.maximumMs)
                                    )
                                    .font(.caption)
                                    .foregroundStyle(.red)
                                }
                            }
                        }
                        if group == .recovery {
                            Stepper(
                                L10n.format(
                                    "policy.max_ice_restarts",
                                    fallback: "Maximum ICE restarts: %1$@",
                                    String(maxRestarts)),
                                value: $maxRestarts, in: 1...10)
                            Text(Self.recoveryFooter)
                                .font(.caption)
                                .foregroundStyle(.secondary)
                        }
                    }
                }
                audioRouteRecoverySection
                backgroundMicrophoneSection
                Section {
                    Button(L10n.string("policy.restore_defaults", fallback: "Restore defaults")) { restoreDefaults() }
                }
            }
            .navigationTitle(Strings.connectionSettings)
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) { Button(Strings.cancel) { dismiss() } }
                ToolbarItem(placement: .confirmationAction) {
                    Button(L10n.string("policy.save", fallback: "Save")) { save() }
                        .disabled(preferences == nil || audioPreferences == nil)
                }
            }
            .alert(
                L10n.string("policy.save_failed_title", fallback: "Could not save all settings"),
                isPresented: $saveFailed
            ) {
                Button(Strings.ok, role: .cancel) {}
            } message: {
                if savedAudioChanges && audioPreferences != openedAudio {
                    Text(
                        L10n.string(
                            "policy.save_failed_latest",
                            fallback: "Your latest edits weren’t saved. "
                                + "Cancel won’t undo audio changes saved earlier."))
                } else if savedAudioChanges {
                    Text(
                        L10n.string(
                            "policy.save_failed_audio_saved",
                            fallback: "Cancel won’t undo your saved audio changes. "
                                + "Tap Save to retry the connection settings."))
                } else {
                    Text(L10n.string("policy.save_failed_retry", fallback: "Try again."))
                }
            }
        }
    }

    /// Advanced: the Bluetooth route recovery window (`AdvancedAudioPreferences` bounds), used at Connect.
    private var audioRouteRecoverySection: some View {
        let label = L10n.string("policy.bluetooth_recovery", fallback: "Bluetooth route recovery")
        return Section {
            VStack(alignment: .leading, spacing: 4) {
                Text(label)
                HStack {
                    TextField(
                        L10n.string("policy.seconds_placeholder", fallback: "Seconds"),
                        text: $bluetoothRecoverySeconds
                    )
                    .keyboardType(.decimalPad)
                    .textInputAutocapitalization(.never)
                    .autocorrectionDisabled()
                    .accessibilityLabel(L10n.format("policy.seconds_a11y", fallback: "%1$@, seconds", label))
                    Text(L10n.string("policy.seconds_unit", fallback: "seconds")).foregroundStyle(.secondary)
                }
                if AdvancedAudioPreferences.parseBluetoothRecoverySeconds(bluetoothRecoverySeconds) == nil {
                    Text(Self.bluetoothRecoveryBounds)
                        .font(.caption)
                        .foregroundStyle(.red)
                }
            }
        } header: {
            Text(L10n.string("policy.bluetooth_recovery_section", fallback: "Advanced audio: route recovery"))
        } footer: {
            Text(Self.bluetoothRecoveryFooter)
        }
    }

    /// Advanced: the muted background microphone keep-alive, with the approved label and explanation.
    private var backgroundMicrophoneSection: some View {
        Section {
            Toggle(
                L10n.string("policy.keep_mic_active", fallback: "Keep microphone active while muted in background"),
                isOn: $keepMicrophoneActive)
        } header: {
            Text(L10n.string("policy.background_mic_section", fallback: "Advanced audio: background microphone"))
        } footer: {
            Text(Self.backgroundMicrophoneFooter)
        }
    }

    private static func secondsRangeError(minimumMs: Int, maximumMs: Int) -> String {
        L10n.format(
            "policy.seconds_range_error",
            fallback: "Enter %1$@–%2$@ seconds with up to three decimal places.",
            ConnectionPreferences.seconds(minimumMs),
            ConnectionPreferences.seconds(maximumMs))
    }

    /// Localized network recovery group caption.
    private static var recoveryFooter: String {
        L10n.string(
            "policy.recovery_footer",
            fallback: "The desktop app must also be updated to extend its deadlines. Its missing-heartbeat limit "
                + "follows the recovery window plus 5 seconds. A longer window waits for connectivity; iOS still "
                + "chooses when to leave Wi-Fi. Custom recovery and setup windows apply only after your computer "
                + "confirms them; older hosts keep their existing limits.")
    }

    private static var bluetoothRecoveryBounds: String {
        secondsRangeError(
            minimumMs: AdvancedAudioPreferences.bluetoothRecoveryLimits.minimumMs,
            maximumMs: AdvancedAudioPreferences.bluetoothRecoveryLimits.maximumMs)
    }

    private static var bluetoothRecoveryFooter: String {
        L10n.format(
            "policy.bluetooth_recovery_footer",
            fallback: "How long MicDrop waits for the selected Bluetooth output or Bluetooth headset microphone to "
                + "return before ending the session. Playback and microphone stay silenced until iOS verifies the "
                + "route. Default %1$@ seconds; separate from the network recovery window. It does not extend initial "
                + "route verification or the time allowed for a microphone change. Applies to your next connection.",
            ConnectionPreferences.seconds(AdvancedAudioPreferences.bluetoothRecoveryLimits.defaultMs))
    }

    private static var backgroundMicrophoneFooter: String {
        L10n.string(
            "policy.background_mic_footer",
            fallback: "Helps keep microphone-only sessions connected while the screen is locked and makes unmuting "
                + "quicker. No microphone audio is sent while muted. The microphone indicator may stay on and battery "
                + "use may increase. Turning this off may allow iOS to suspend the session.\n\n"
                + "Applies immediately after Save, including to a running session the next time MicDrop goes to the "
                + "background. It never starts a session or replaces microphone permission. Changes made from your "
                + "computer apply at your next connection.")
    }

    private var orderOptions: some View {
        ForEach(ConnectionPreferences.Order.allCases, id: \.self) { order in Text(order.localizedLabel).tag(order) }
    }

    private var preferences: ConnectionPreferences? {
        var values: [ConnectionPreferences.Timeout: Int] = [:]
        for timeout in ConnectionPreferences.Timeout.allCases {
            guard let value = timeout.parseUserSeconds(seconds[timeout] ?? "") else { return nil }
            values[timeout] = value
        }
        return try? ConnectionPreferences(
            initialOrder: initialOrder, recoveryOrder: recoveryOrder, timeouts: values, maxRestarts: maxRestarts)
    }

    private var audioPreferences: AdvancedAudioPreferences? {
        guard let window = AdvancedAudioPreferences.parseBluetoothRecoverySeconds(bluetoothRecoverySeconds) else {
            return nil
        }
        return try? AdvancedAudioPreferences(
            keepMicrophoneActiveWhileMuted: keepMicrophoneActive, bluetoothRecoveryMs: window)
    }

    /// `ConnectionPolicySave.commit`. The sheet closes only after both writes succeeded; a failure of either shows
    /// one message for the whole sheet, and the next Save merges and writes both again.
    private func save() {
        guard let preferences, let audioPreferences else { return }
        do {
            try ConnectionPolicySave.commit(
                connection: preferences, audio: audioPreferences, opened: opened, openedAudio: openedAudio,
                restored: restored, store: store, audioStore: audioStore
            ) { saved in
                if restored || saved != openedAudio { savedAudioChanges = true }
                openedAudio = saved
            }
            dismiss()
        } catch { saveFailed = true }
    }

    private func restoreDefaults() {
        let defaults = ConnectionPreferences()
        let audio = AdvancedAudioPreferences()
        initialOrder = defaults.initialOrder
        recoveryOrder = defaults.recoveryOrder
        maxRestarts = defaults.maxRestarts
        seconds = Self.seconds(for: defaults)
        bluetoothRecoverySeconds = AdvancedAudioPreferences.seconds(audio.bluetoothRecoveryWindowMs)
        keepMicrophoneActive = audio.keepMicrophoneActiveWhileMuted
        restored = true
        saveFailed = false
    }

    private static func seconds(for preferences: ConnectionPreferences) -> [ConnectionPreferences.Timeout: String] {
        Dictionary(
            uniqueKeysWithValues: ConnectionPreferences.Timeout.allCases.map {
                ($0, ConnectionPreferences.seconds(preferences[$0]))
            })
    }
}

/// The Connection settings sheet's Save, apart from the view so it runs against temporary stores in tests.
///
/// The sheet edits values it loaded when it opened, while a Windows edit (phone settings exchange v1) can save a
/// connection or Advanced audio value at any time (`PhoneControlAdapter`). So Save writes only what the user
/// changed: every shown value that differs from its baseline replaces that value of the store's current
/// preferences, and every other value keeps the current one (`merged(onto:since:)`). After **Restore defaults**
/// every shown value is written, as the user asked for all defaults.
enum ConnectionPolicySave {
    /// Writes the Advanced audio file first, so a failure there changes nothing; if the connection file then fails,
    /// the audio values stay saved. The keep-alive applies to a running session at once
    /// (`AdvancedAudioPreferencesStore.save`) only when the user changed it here or restored the defaults;
    /// otherwise the file is written with `saveForNextConnection`, so a Windows edit of it still waits for the next
    /// connection and saving other values does not make it live.
    static func commit(
        connection: ConnectionPreferences, audio: AdvancedAudioPreferences, opened: ConnectionPreferences,
        openedAudio: AdvancedAudioPreferences, restored: Bool, store: ConnectionPreferencesStore,
        audioStore: AdvancedAudioPreferencesStore, audioSaved: (AdvancedAudioPreferences) -> Void = { _ in }
    ) throws {
        let keepAliveChosen =
            restored || audio.keepMicrophoneActiveWhileMuted != openedAudio.keepMicrophoneActiveWhileMuted
        let audioValue = try restored ? audio : audio.merged(onto: audioStore.load(), since: openedAudio)
        if keepAliveChosen {
            try audioStore.save(audioValue)
        } else {
            try audioStore.saveForNextConnection(audioValue)
        }
        // A retry must compare with the last saved controls, excluding any Windows edits the user never saw.
        audioSaved(audio)
        try store.save(restored ? connection : connection.merged(onto: store.load(), since: opened))
    }
}
