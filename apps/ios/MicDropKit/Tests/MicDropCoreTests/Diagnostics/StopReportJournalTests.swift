// SPDX-License-Identifier: MPL-2.0

import XCTest

@testable import MicDropCore

final class StopReportJournalTests: XCTestCase {
    func testStopReceiptSurvivesInterruptedCleanupAndRejectedDiagnosticUpload() {
        let rejected = "Windows terminal diagnostics: rejected; retained in iPhone copy report"
        for success in [true, false] {
            var records: [String] = []
            let journal = StopReportJournal(header: "synthetic") { records.append($0) }
            func save(_ ack: Bool?) {
                journal.terminalSnapshot(rejected, hasToken: true, pendingCancellation: false, acknowledged: ack)
            }
            save(nil)
            journal.checkpoint("windows_stop")
            XCTAssertTrue(journal.text().contains("Windows Stop: unknown"))
            let expected = success ? "Windows Stop: acknowledged" : "Windows Stop: not confirmed"
            let result = SessionShutdown.complete(
                notifyRemote: {
                    if !success { throw NSError(domain: "private response text", code: 1) }
                    return true
                },
                releaseMedia: { confirmed in
                    save(confirmed)
                    journal.checkpoint("peer_dispose")
                    XCTAssertTrue(records.last?.contains(expected) == true)
                    XCTAssertTrue(records.last?.contains("Worker cleanup: not confirmed complete") == true)
                })
            XCTAssertEqual(result, success)
            save(result)
            journal.completed()
            XCTAssertEqual(
                journal.text().components(separatedBy: "\n").filter { $0.hasPrefix("Windows Stop:") }, [expected])
            XCTAssertTrue(journal.text().contains(rejected))
            XCTAssertFalse(journal.text().contains("private response text"))
            XCTAssertEqual(records.last, journal.text())
        }
    }

    func testPendingOffersAndSkippedRequestsAreNotAcknowledgedSessionStops() {
        let journal = StopReportJournal(header: "synthetic") { _ in }
        journal.snapshot("Measurements")
        XCTAssertFalse(journal.text().contains("Windows Stop:"))
        journal.terminalSnapshot("Measurements", hasToken: false, pendingCancellation: false, acknowledged: false)
        XCTAssertTrue(journal.text().contains("Windows Stop: not sent (no session token)"))
        journal.terminalSnapshot("Measurements", hasToken: false, pendingCancellation: true, acknowledged: false)
        XCTAssertTrue(journal.text().contains("Windows Stop: pending offer cancellation not confirmed"))
        journal.terminalSnapshot(
            String(repeating: "x", count: 50 * 1024), hasToken: false, pendingCancellation: true, acknowledged: true)
        XCTAssertTrue(journal.text().contains("Windows Stop: pending offer cancelled"))
        XCTAssertFalse(journal.text().contains("Windows Stop: acknowledged"))
        XCTAssertEqual(journal.text().components(separatedBy: "\n\n").last?.count, 48 * 1024)
    }
}
