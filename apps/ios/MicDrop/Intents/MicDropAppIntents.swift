// Siri and Apple Shortcuts integration via App Intents (iOS 17+).
//
// Requires no Siri entitlement or provisioning-profile changes. Background-safe controls (Stop,
// Pause, Mute, Deafen) run without pulling the user away from their current app and remain
// available on active sessions while locked; Connect, Resume, Unmute, and Undeafen require local
// device authentication and bring MicDrop to the foreground so iOS audio activation and microphone
// consent work reliably.

import AppIntents
import MicDropCore

/// Connects MicDrop to the saved paired computer (or resumes a paused session).
struct ConnectMicDropIntent: AppIntent {
    static let title: LocalizedStringResource = "Connect MicDrop"
    static let description = IntentDescription(
        "Connects MicDrop to your saved computer or resumes a paused session.")
    static let openAppWhenRun: Bool = true
    static let authenticationPolicy: IntentAuthenticationPolicy = .requiresLocalDeviceAuthentication

    @MainActor
    func perform() async throws -> some IntentResult & ProvidesDialog {
        let outcome = await AppEnvironment.ensureLive().voiceCommands.perform(.connect)
        return .result(dialog: IntentDialog(stringLiteral: outcome.message))
    }
}

/// Stops the active or paused MicDrop session.
struct StopMicDropIntent: AppIntent {
    static let title: LocalizedStringResource = "Stop MicDrop"
    static let description = IntentDescription("Stops the current MicDrop audio session.")
    static let openAppWhenRun: Bool = false

    @MainActor
    func perform() async throws -> some IntentResult & ProvidesDialog {
        let outcome = await AppEnvironment.ensureLive().voiceCommands.perform(.stop)
        return .result(dialog: IntentDialog(stringLiteral: outcome.message))
    }
}

/// Pauses a listen-only MicDrop playback session.
struct PauseMicDropIntent: AppIntent {
    static let title: LocalizedStringResource = "Pause MicDrop"
    static let description = IntentDescription("Pauses an active listen-only MicDrop playback session.")
    static let openAppWhenRun: Bool = false

    @MainActor
    func perform() async throws -> some IntentResult & ProvidesDialog {
        let outcome = await AppEnvironment.ensureLive().voiceCommands.perform(.pause)
        return .result(dialog: IntentDialog(stringLiteral: outcome.message))
    }
}

/// Resumes a paused MicDrop session or connects when idle.
struct ResumeMicDropIntent: AppIntent {
    static let title: LocalizedStringResource = "Resume MicDrop"
    static let description = IntentDescription(
        "Resumes a paused MicDrop session or connects to your saved computer.")
    static let openAppWhenRun: Bool = true
    static let authenticationPolicy: IntentAuthenticationPolicy = .requiresLocalDeviceAuthentication

    @MainActor
    func perform() async throws -> some IntentResult & ProvidesDialog {
        let outcome = await AppEnvironment.ensureLive().voiceCommands.perform(.resume)
        return .result(dialog: IntentDialog(stringLiteral: outcome.message))
    }
}

/// Mutes the phone microphone in MicDrop.
struct MuteMicDropIntent: AppIntent {
    static let title: LocalizedStringResource = "Mute MicDrop"
    static let description = IntentDescription("Mutes your microphone in MicDrop.")
    static let openAppWhenRun: Bool = false

    @MainActor
    func perform() async throws -> some IntentResult & ProvidesDialog {
        let outcome = await AppEnvironment.ensureLive().voiceCommands.perform(.mute)
        return .result(dialog: IntentDialog(stringLiteral: outcome.message))
    }
}

/// Unmutes the phone microphone in MicDrop.
struct UnmuteMicDropIntent: AppIntent {
    static let title: LocalizedStringResource = "Unmute MicDrop"
    static let description = IntentDescription("Unmutes your microphone in MicDrop.")
    static let openAppWhenRun: Bool = true
    static let authenticationPolicy: IntentAuthenticationPolicy = .requiresLocalDeviceAuthentication

    @MainActor
    func perform() async throws -> some IntentResult & ProvidesDialog {
        let outcome = await AppEnvironment.ensureLive().voiceCommands.perform(.unmute)
        return .result(dialog: IntentDialog(stringLiteral: outcome.message))
    }
}

/// Silences desktop audio and mutes the phone microphone (Discord-style deafen).
struct DeafenMicDropIntent: AppIntent {
    static let title: LocalizedStringResource = "Deafen MicDrop"
    static let description = IntentDescription(
        "Silences desktop audio and mutes your microphone in MicDrop.")
    static let openAppWhenRun: Bool = false

    @MainActor
    func perform() async throws -> some IntentResult & ProvidesDialog {
        let outcome = await AppEnvironment.ensureLive().voiceCommands.perform(.deafen)
        return .result(dialog: IntentDialog(stringLiteral: outcome.message))
    }
}

/// Restores desktop audio and unmutes the phone microphone (Discord-style undeafen).
struct UndeafenMicDropIntent: AppIntent {
    static let title: LocalizedStringResource = "Undeafen MicDrop"
    static let description = IntentDescription(
        "Restores desktop audio and unmutes your microphone in MicDrop.")
    static let openAppWhenRun: Bool = true
    static let authenticationPolicy: IntentAuthenticationPolicy = .requiresLocalDeviceAuthentication

    @MainActor
    func perform() async throws -> some IntentResult & ProvidesDialog {
        let outcome = await AppEnvironment.ensureLive().voiceCommands.perform(.undeafen)
        return .result(dialog: IntentDialog(stringLiteral: outcome.message))
    }
}

/// Pre-configured Siri phrases surfaced automatically without manual Shortcuts setup.
struct MicDropAppShortcuts: AppShortcutsProvider {
    static var appShortcuts: [AppShortcut] {
        AppShortcut(
            intent: ConnectMicDropIntent(),
            phrases: [
                "Connect \(.applicationName)",
                "Start \(.applicationName)",
            ],
            shortTitle: "Connect MicDrop",
            systemImageName: "play.fill")
        AppShortcut(
            intent: StopMicDropIntent(),
            phrases: [
                "Stop \(.applicationName)",
                "Disconnect \(.applicationName)",
            ],
            shortTitle: "Stop MicDrop",
            systemImageName: "stop.fill")
        AppShortcut(
            intent: PauseMicDropIntent(),
            phrases: [
                "Pause \(.applicationName)"
            ],
            shortTitle: "Pause MicDrop",
            systemImageName: "pause.fill")
        AppShortcut(
            intent: ResumeMicDropIntent(),
            phrases: [
                "Resume \(.applicationName)"
            ],
            shortTitle: "Resume MicDrop",
            systemImageName: "play.circle.fill")
        AppShortcut(
            intent: MuteMicDropIntent(),
            phrases: [
                "Mute \(.applicationName)",
                "Mute microphone in \(.applicationName)",
            ],
            shortTitle: "Mute MicDrop",
            systemImageName: "mic.slash.fill")
        AppShortcut(
            intent: UnmuteMicDropIntent(),
            phrases: [
                "Unmute \(.applicationName)",
                "Unmute microphone in \(.applicationName)",
            ],
            shortTitle: "Unmute MicDrop",
            systemImageName: "mic.fill")
        AppShortcut(
            intent: DeafenMicDropIntent(),
            phrases: [
                "Deafen \(.applicationName)"
            ],
            shortTitle: "Deafen MicDrop",
            systemImageName: "speaker.slash.fill")
        AppShortcut(
            intent: UndeafenMicDropIntent(),
            phrases: [
                "Undeafen \(.applicationName)"
            ],
            shortTitle: "Undeafen MicDrop",
            systemImageName: "speaker.wave.2.fill")
    }
}
