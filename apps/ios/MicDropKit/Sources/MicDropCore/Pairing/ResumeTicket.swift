import Crypto
import Foundation

/// Paused-playback resume ticket (Android `ResumeTicket.kt:7-12`).
///
/// Binds a lock-screen / media "Play" to the exact saved link: `id` is the session token at the time, `digest =
/// fingerprint(link)`. Persisted by the app's `PausedPlaybackStore` (owner) as `paused-playback.json`
/// with an optional speaker hold. Older tickets default to fast recovery and no hold.
public struct ResumeTicket: Codable, Equatable, Sendable {
    public let id: String
    /// Lowercase hex SHA-256 of the trimmed saved link (64 characters).
    public let digest: String
    /// Fast-recovery flag of the paused session.
    public let fast: Bool

    /// A default-route resume must wait for headphones or an explicit speaker choice. No device identity is saved.
    public var protectDefaultSpeaker: Bool

    public init(id: String, digest: String, fast: Bool = true, protectDefaultSpeaker: Bool = false) {
        self.id = id
        self.digest = digest
        self.fast = fast
        self.protectDefaultSpeaker = protectDefaultSpeaker
    }

    /// Ticket for `link` (digest computed with `fingerprint`).
    public init(id: String, link: String, fast: Bool, protectDefaultSpeaker: Bool = false) {
        self.init(
            id: id, digest: ResumeTicket.fingerprint(link), fast: fast, protectDefaultSpeaker: protectDefaultSpeaker)
    }

    /// `digest == fingerprint(link)` (`ResumeTicket.kt:8`).
    public func matches(_ link: String) -> Bool {
        digest == ResumeTicket.fingerprint(link)
    }

    /// Lowercase hex SHA-256 of UTF-8 Kotlin-`trim(text)` (`ResumeTicket.kt:10-11`). Also used by
    /// `SessionDestination.digest` over the NUL-joined fields. Vector: `micdrop://v2/original-opaque-credential` →
    /// `617d5db28e72d3cf8bfa7079dec0a2e8c710026c5f5b1802ae64658834599ca9`.
    public static func fingerprint(_ text: String) -> String {
        let trimmed = ConnectionLink.trimmed(text)
        return HexPin.encode(SHA256.hash(data: Data(trimmed.utf8)))
    }

    private enum CodingKeys: String, CodingKey {
        case id
        case digest
        case fast
        case protectDefaultSpeaker
    }

    /// Strict decoding: `id` and `digest` required strings; `fast` optional JSON boolean
    /// (default true), never coerced (`PausedPlayback.kt:12-23`).
    public init(from decoder: Decoder) throws {
        let container = try decoder.container(keyedBy: CodingKeys.self)
        id = try container.decode(String.self, forKey: .id)
        digest = try container.decode(String.self, forKey: .digest)
        fast = try container.decodeIfPresent(Bool.self, forKey: .fast) ?? true
        protectDefaultSpeaker =
            container.contains(.protectDefaultSpeaker)
            ? try container.decode(Bool.self, forKey: .protectDefaultSpeaker) : false
    }

    public func encode(to encoder: Encoder) throws {
        var container = encoder.container(keyedBy: CodingKeys.self)
        try container.encode(id, forKey: .id)
        try container.encode(digest, forKey: .digest)
        try container.encode(fast, forKey: .fast)
        try container.encode(protectDefaultSpeaker, forKey: .protectDefaultSpeaker)
    }
}
