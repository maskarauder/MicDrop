import Foundation
import XCTest

@testable import MicDropCore

final class SessionEvidenceTests: XCTestCase {
    private final class FixedClock: MonotonicClock, @unchecked Sendable {
        var value: Int64
        init(_ value: Int64) { self.value = value }
        func nowMs() -> Int64 { value }
    }

    func testOmittedDoesNotCountFutureEventsAfterCutoff() {
        let evidence = SessionEvidence()
        evidence.observe(.peer, "connecting", uptimeMs: 100)
        evidence.observe(.peer, "connected", uptimeMs: 200)
        evidence.observe(.ice, "disconnected", uptimeMs: 500)

        XCTAssertEqual(evidence.tail(uptimeMs: 200).count, 2)
        XCTAssertEqual(evidence.omitted(uptimeMs: 200), 0)
    }

    func testCaptureEnforcesGoReceiverEndWireContract() {
        let evidence = SessionEvidence()
        evidence.observe(.peer, "connected", uptimeMs: 1_000)
        let clock = FixedClock(1_000)
        let now = Date(timeIntervalSince1970: 1_700_000_000)

        // Non-failed stop must omit httpStatus and failureUptimeMs even if a stamp is passed.
        let stopped = TerminalEvidence.capture(
            failed: false,
            stamp: FailureEvidence(code: .httpRejected, stage: .offer, uptimeMs: 900, httpStatus: 503),
            currentStage: .playback, evidence: evidence, runtime: nil, clock: clock, now: now,
            outputControl: nil, iceGathering: nil)
        XCTAssertEqual(stopped.code, .none)
        XCTAssertNil(stopped.failureUptimeMs)
        XCTAssertNil(stopped.httpStatus)

        // Failed stop with .none stamp code, out-of-range httpStatus, and out-of-bounds failureUptimeMs.
        let failed = TerminalEvidence.capture(
            failed: true,
            stamp: FailureEvidence(code: .none, stage: .offer, uptimeMs: 5_000, httpStatus: 99),
            currentStage: .playback, evidence: evidence, runtime: nil, clock: clock, now: now,
            outputControl: nil, iceGathering: nil)
        XCTAssertEqual(failed.code, .sessionException)
        XCTAssertEqual(failed.failureUptimeMs, 1_000)
        XCTAssertNil(failed.httpStatus)

        // Concurrent event stamped ahead of clock advances cutoff so final runtime events stay within uptimeMs.
        evidence.observe(.ice, "disconnected", uptimeMs: 1_050)
        let captured = TerminalEvidence.capture(
            failed: true,
            stamp: FailureEvidence(code: .networkIO, stage: .playback, uptimeMs: 1_000, httpStatus: 503),
            currentStage: .playback, evidence: evidence, runtime: RuntimeSnapshot(), clock: clock, now: now,
            outputControl: nil, iceGathering: nil)
        XCTAssertEqual(captured.uptimeMs, 1_050)
        XCTAssertEqual(captured.httpStatus, 503)
        XCTAssertTrue(captured.events.allSatisfy { $0.uptimeMs <= captured.uptimeMs })
        XCTAssertEqual(captured.omittedEvents, 0)
    }
}
