import Foundation

/// Session setup stages (`A/ConnectionFailure.kt:12-24`).
///
/// The raw value is the wire stage of terminal diagnostics (`"stage"`, lowercased Kotlin name,
/// `internal/diagnostics/session.go`), e.g. `input_route`.
public enum ConnectionStage: String, Sendable, Equatable, CaseIterable {
    case waiting
    case pairing
    case audio
    case codec
    case offer
    case answer
    case routes
    case submitting
    case playback
    case inputRoute = "input_route"
    case microphone

    /// User-visible label, shown as `"<label>…"` and in failure text (`describe`). AUDIO uses the iOS wording.
    public var label: String {
        switch self {
        case .waiting: return L10n.string("stage.waiting", fallback: "Waiting for the previous session to stop")
        case .pairing: return L10n.string("stage.pairing", fallback: "Connecting securely to computer")
        case .audio: return L10n.string("stage.audio", fallback: "Initializing iPhone audio")
        case .codec: return L10n.string("stage.codec", fallback: "Selecting Opus")
        case .offer: return L10n.string("stage.offer", fallback: "Applying the computer offer")
        case .answer: return L10n.string("stage.answer", fallback: "Creating the stereo answer")
        case .routes: return L10n.string("stage.routes", fallback: "Gathering local network routes")
        case .submitting: return L10n.string("stage.submitting", fallback: "Sending the answer to computer")
        case .playback: return L10n.string("stage.playback", fallback: "Receiving audio")
        case .inputRoute: return L10n.string("stage.input_route", fallback: "Selecting microphone input")
        case .microphone: return L10n.string("stage.microphone", fallback: "Sending phone microphone")
        }
    }

    /// Terminal-diagnostics `stage` value (host vocabulary).
    public var wire: String { rawValue }

    /// Kotlin enum name, used in the log line `"Connection stage: <NAME>"` (`A/StreamReceiver.kt:877-883`).
    public var name: String { rawValue.uppercased() }

    /// Journal checkpoint written by `step(stage)`: `"setup_<stage lowercase>"`.
    public var journalCheckpoint: String { "setup_" + rawValue }

    /// Status text published by `step(stage)`: `"<label>…"`.
    public var statusText: String {
        L10n.format("stage.status_format", fallback: "%1$@…", label)
    }
}
