// SPDX-License-Identifier: MPL-2.0
import Foundation
import MicDropCore
import XCTest

@testable import MicDrop

final class StreamReportCopyTests: XCTestCase {
    func testFailedTerminalSaveSupersedesPeriodicReportAfterScreenRecreation() async throws {
        try await MainActor.run {
            let root = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
            StoredReports.setDirectoryOverride(root)
            defer {
                StoredReports.setDirectoryOverride(nil)
                try? FileManager.default.removeItem(at: root)
            }
            let journal = StopReportJournal(header: "synthetic", save: StoredReports.saveStream)
            journal.snapshot("periodic")
            let saved = try XCTUnwrap(StoredReports.stream())
            let screen = StreamReportCopies.Selection(StoredReports.copies, saved: saved)
            XCTAssertEqual(screen.text, saved)

            // A file blocking directory creation deterministically fails writes on both simulator and device.
            let backup = root.appendingPathExtension("backup")
            try FileManager.default.moveItem(at: root, to: backup)
            defer { try? FileManager.default.removeItem(at: backup) }
            try Data().write(to: root)
            journal.snapshot("terminal")
            journal.completed()
            try FileManager.default.removeItem(at: root)
            try FileManager.default.moveItem(at: backup, to: root)
            XCTAssertEqual(StoredReports.stream(), saved)
            XCTAssertEqual(screen.text, journal.text())
            let recreated = StreamReportCopies.Selection(StoredReports.copies, saved: StoredReports.stream())
            XCTAssertEqual(recreated.text, journal.text())
            journal.snapshot("next write succeeds")
            XCTAssertEqual(screen.text, journal.text())
            XCTAssertEqual(screen.text, StoredReports.stream())
        }
    }

    func testProbeAndConnectClearStaleCopiesUntilAnotherJournalWrite() async {
        await MainActor.run {
            let copies = StreamReportCopies()
            let screen = StreamReportCopies.Selection(copies, saved: "last saved")
            XCTAssertEqual(screen.text, "last saved")
            screen.reset(localTest: true)
            XCTAssertNil(screen.text)
            screen.probe("local test")
            XCTAssertEqual(screen.text, "local test")
            XCTAssertTrue(screen.selected.localTest)
            screen.reset()
            XCTAssertFalse(screen.selected.localTest)
            XCTAssertNil(screen.text)
            copies.publish(Data("playing".utf8))
            XCTAssertEqual(screen.text, "playing")
            XCTAssertEqual(StreamReportCopies.Selection(copies, saved: nil).text, "playing")
            screen.reset(localTest: true)
            copies.publish(Data("stopped".utf8))
            screen.probe("late probe")
            XCTAssertFalse(screen.selected.localTest)
            XCTAssertEqual(screen.text, "stopped")
            screen.reset()
            XCTAssertNil(screen.text)
            copies.publish(Data("stopped".utf8))  // same text, new journal write
            XCTAssertEqual(screen.text, "stopped")
            copies.publish(Data("  ".utf8))
            XCTAssertNil(screen.text)
        }
    }

    func testClipboardAndDiskHaveTheSameByteCapWithoutPartialScalars() async {
        await MainActor.run {
            let copies = StreamReportCopies()
            let screen = StreamReportCopies.Selection(copies, saved: nil)
            for width in 1...4 {
                let prefix = String(repeating: "x", count: StoredReports.limit - width)
                let text = prefix + "🌐more"
                let expected = width == 4 ? prefix + "🌐" : prefix
                screen.reset()
                screen.probe(text)
                XCTAssertEqual(screen.text, expected)
                let bytes = StoredReports.boundedUTF8(text)
                XCTAssertEqual(bytes, Data(expected.utf8))
                copies.publish(bytes)
                XCTAssertEqual(screen.text, expected)
            }
        }
    }
}
