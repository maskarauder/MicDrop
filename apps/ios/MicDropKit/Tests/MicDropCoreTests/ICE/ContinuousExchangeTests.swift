import XCTest

@testable import MicDropCore

final class ContinuousExchangeTests: XCTestCase {
    private func candidate(_ port: Int) -> ICECandidateWire {
        ICECandidateWire(
            mid: "0", index: 0, ufrag: "host",
            candidate: "candidate:\(port) 1 udp 123 192.0.2.\(port % 250 + 1) \(port) typ host")
    }

    private let offerSDP = "v=0\r\nm=audio 9 UDP/TLS/RTP/SAVPF 111\r\na=mid:0\r\na=ice-ufrag:host\r\n"

    func testPartialNativeFailureKeepsRemoteSyncedAndRequiresFullReconciliation() throws {
        let c1 = candidate(5001)
        let c2 = candidate(5002)
        let c3 = candidate(5003)
        let cBad = candidate(5009)
        let scenarios: [(Int64, [ICECandidateWire])] = [
            (2, [c1]),  // restore previous candidate on next revision
            (2, [c3]),  // replace with new candidate
            (1, [c1]),  // reconcile back to old revision
        ]

        for (nextRevision, target) in scenarios {
            let exchange = try ContinuousExchange(remoteDescription: offerSDP, relayOnly: false, generation: 2)
            var native = Set<ICECandidateWire>()
            let add: (ICECandidateWire) -> Bool = { c in
                if c == cBad { return false }
                XCTAssertTrue(native.insert(c).inserted, "duplicate native add")
                return true
            }
            let remove: (ICECandidateWire) -> Bool = { c in
                XCTAssertNotNil(native.remove(c), "unknown native remove")
                return true
            }

            // Revision 1 installs [c1].
            try exchange.accept(
                ContinuousExchange.Snapshot(generation: 2, revision: 1, ack: 0, candidates: [c1]),
                add: add, remove: remove)
            XCTAssertEqual(native, [c1])

            // Revision 2 removes c1, adds c2, then fails on cBad.
            XCTAssertThrowsError(
                try exchange.accept(
                    ContinuousExchange.Snapshot(generation: 2, revision: 2, ack: 0, candidates: [c2, cBad]),
                    add: add, remove: remove)
            ) { XCTAssertEqual($0 as? ICEProtocolError, .candidateRejected) }
            XCTAssertEqual(native, [c2])

            // While dirty, a nil-candidates heartbeat at revision 1 must be rejected.
            XCTAssertThrowsError(
                try exchange.accept(
                    ContinuousExchange.Snapshot(generation: 2, revision: 1, ack: 0, candidates: nil),
                    add: add, remove: remove)
            ) { XCTAssertEqual($0 as? ICEProtocolError, .missingSnapshot) }

            // Full replacement reconciles native state cleanly without duplicate add/remove.
            try exchange.accept(
                ContinuousExchange.Snapshot(generation: 2, revision: nextRevision, ack: 0, candidates: target),
                add: add, remove: remove)
            XCTAssertEqual(native, Set(target))

            // Once reconciled, nil-candidates heartbeat succeeds again.
            try exchange.accept(
                ContinuousExchange.Snapshot(generation: 2, revision: nextRevision, ack: 0, candidates: nil),
                add: add, remove: remove)
        }
    }
}
