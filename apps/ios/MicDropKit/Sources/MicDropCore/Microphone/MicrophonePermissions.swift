import Foundation

/// Microphone permission rules (`A/MicrophonePermissions.kt`).
///
/// iOS requires only the record permission for every input kind: there is no
/// `BLUETOOTH_CONNECT` analog (`BLUETOOTH_PERMISSION` is never raised) and no notification
/// permission. The app maps `AVAudioApplication.shared.recordPermission` to `Status`
/// (`SystemMicrophonePermission`, app target).
public enum MicrophonePermissions {
    /// `AVAudioApplication.recordPermission` (`.undetermined/.denied/.granted`).
    public enum Status: String, CaseIterable, Sendable {
        case undetermined
        case denied
        case granted
    }

    /// Listening can continue without permission. iOS cannot re-prompt for microphone access after a denial.
    public static var deniedGuidance: String {
        L10n.string(
            "device.mic_perm_denied_guidance",
            fallback: "Microphone permission was denied. To listen only, turn on Play desktop audio, "
                + "then turn off Send microphone. To talk, allow microphone access for MicDrop in Settings.")
    }
    public static var deniedText: String { deniedText(action: Strings.connect) }
    /// Formats microphone denial guidance with the offered action button label.
    public static func deniedText(action: String) -> String {
        L10n.format("device.mic_perm_denied_text", fallback: "%1$@ Then tap %2$@.", deniedGuidance, action)
    }

    /// The user turned off the microphone first. A silent connection is still allowed.
    public static var listeningGuidance: String {
        L10n.format(
            "device.mic_perm_listening_guidance",
            fallback: "Both switches are off. To listen, turn on %1$@",
            Strings.enableAudio)
    }
    public static var listeningStep: String { listeningStep(action: Strings.connect) }
    /// Formats the listen-only recovery step with the offered action button label.
    public static func listeningStep(action: String) -> String {
        L10n.format("device.mic_perm_listening_step", fallback: "%1$@, then tap %2$@.", listeningGuidance, action)
    }

    /// `denial(kind, granted)` (`A/MicrophonePermissions.kt:10-16`): `nil` iff the record permission is granted.
    /// `.undetermined` counts as not granted (Android evaluates `denial` after the request result; the iOS flow
    /// requests first, and a background re-check never prompts). `kind` is kept for parity: every iOS kind needs only
    /// the microphone permission.
    public static func denial(kind: MicrophoneKind, status: Status) -> String? {
        status == .granted ? nil : deniedText
    }

    /// `missing(kind, granted)` reduced to iOS: whether the system prompt must be shown
    /// (only from an explicit, foreground-active Connect or input change).
    public static func needsRequest(_ status: Status) -> Bool { status == .undetermined }

    /// Runtime evidence `microphone_permission` = `status == .granted`.
    public static func isGranted(_ status: Status) -> Bool { status == .granted }
}

/// name for `MicrophonePermissions.Status`.
public typealias MicrophonePermissionStatus = MicrophonePermissions.Status
