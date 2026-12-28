// Resume ticket of a paused playback session: `Application Support/MicDrop/paused-playback.json` (Android
// `PausedPlayback.kt`).
//
// The ticket holds a session ID, digest, recovery preference and one speaker-protection bit. It contains no
// route identity or credential. The saved link in the Keychain is the only credential source.
//
// Written at the first PLAYING of a v≥2 session and updated as the route changes. Cleared by `beginConnection` (after
// validation), `stopSession`, a non-pausing `finish`, and by the UI on Forget / pairing / Change address / starting a
// microphone session (`MainActivity.kt`). Not cleared by termination or process death: the next launch restores PAUSED
// from it.

import Foundation
import MicDropCore

final class PausedPlaybackStore: @unchecked Sendable {
    /// The process-wide store over `Application Support/MicDrop/paused-playback.json`.
    static let shared = PausedPlaybackStore()

    /// File name inside `AudioPreferencesStore.storageDirectory()`.
    static let fileName = "paused-playback.json"

    private let directoryOverride: URL?
    private let lock = NSLock()
    /// `.some(nil)` = known absent; `nil` = not read yet.
    private var cached: ResumeTicket??

    /// - Parameter directory: test override; nil = `AudioPreferencesStore.storageDirectory()`.
    init(directory: URL? = nil) {
        self.directoryOverride = directory
    }

    /// The stored ticket, nil when `id` or `digest` is missing (`PausedPlayback.ticket()`).
    func ticket() -> ResumeTicket? {
        lock.lock()
        defer { lock.unlock() }
        return ticketLocked()
    }

    private func ticketLocked() -> ResumeTicket? {
        if let cached { return cached }
        let data = (try? fileURL()).flatMap { try? Data(contentsOf: $0) }
        let value = PausedPlaybackStore.decode(data)
        cached = .some(value)
        return value
    }

    /// Writes all keys (`PausedPlayback.save`). A write failure keeps the ticket in memory
    /// for this process (parity: SharedPreferences `apply()`).
    func save(_ ticket: ResumeTicket) {
        lock.lock()
        defer { lock.unlock() }
        saveLocked(ticket)
    }

    /// Route events can arrive after Forget or a new session. Never revive or replace a different card.
    func updateSpeakerProtection(id: String, protect: Bool) {
        lock.lock()
        defer { lock.unlock() }
        guard var ticket = ticketLocked(), ticket.id == id, ticket.protectDefaultSpeaker != protect else { return }
        ticket.protectDefaultSpeaker = protect
        saveLocked(ticket)
    }

    private func saveLocked(_ ticket: ResumeTicket) {
        cached = .some(ticket)
        guard let url = try? fileURL() else { return }
        do {
            try AudioPreferencesStore.writeProtected(PausedPlaybackStore.encode(ticket), to: url)
        } catch {
            // A stale ticket could restore the old speaker permission after a failed write.
            try? FileManager.default.removeItem(at: url)
        }
    }

    /// Deletes the file (`PausedPlayback.clear` removes all keys). Idempotent.
    func clear() {
        lock.lock()
        defer { lock.unlock() }
        cached = .some(nil)
        if let url = try? fileURL() {
            try? FileManager.default.removeItem(at: url)
        }
    }

    private func fileURL() throws -> URL {
        let directory = try directoryOverride ?? AudioPreferencesStore.storageDirectory()
        return directory.appendingPathComponent(PausedPlaybackStore.fileName, isDirectory: false)
    }

    // MARK: - Strict coding (pure, testable)

    /// Older tickets have no speaker flag. Reject a malformed hold rather than guessing that playback is safe.
    static func decode(_ data: Data?) -> ResumeTicket? {
        guard let data,
            let fields = try? JSONDecoder().decode([String: AudioPreferences.StoredValue].self, from: data),
            case .string(let id)? = fields["id"],
            case .string(let digest)? = fields["digest"]
        else { return nil }
        var fast = true
        if case .bool(let value)? = fields["fast"] { fast = value }
        var protect = false
        if let flag = fields["protectDefaultSpeaker"] {
            guard case .bool(let value) = flag else { return nil }
            protect = value
        }
        return ResumeTicket(id: id, digest: digest, fast: fast, protectDefaultSpeaker: protect)
    }

    /// Stable local encoding, including the speaker hold.
    static func encode(_ ticket: ResumeTicket) throws -> Data {
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.sortedKeys]
        return try encoder.encode(ticket)
    }
}
