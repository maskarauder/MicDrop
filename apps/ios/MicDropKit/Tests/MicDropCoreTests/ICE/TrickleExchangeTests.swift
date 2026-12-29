import XCTest

@testable import MicDropCore

final class TrickleExchangeTests: XCTestCase {
    private func candidate(_ foundation: Int, port: Int) -> ICECandidateWire {
        ICECandidateWire(
            mid: "0", index: 0, ufrag: "host",
            candidate: "candidate:\(foundation) 1 udp 123 192.0.2.1 \(port) typ host")
    }

    private func offer(with candidates: [ICECandidateWire]) -> String {
        (["v=0", "m=audio 9 UDP/TLS/RTP/SAVPF 111", "a=mid:0", "a=ice-ufrag:host"]
            + candidates.map { "a=" + $0.candidate }).joined(separator: "\r\n") + "\r\n"
    }

    func testEchoedOfferCandidatesAreNotReappliedAndCountTowardGenerationBound() throws {
        let c0 = candidate(1, port: 5001)
        let c1 = candidate(2, port: 5002)
        let c2 = candidate(3, port: 5003)
        let exchange = try TrickleExchange(remoteDescription: offer(with: [c0, c1]), relayOnly: false)

        // Initial delta acknowledges 0 wire positions (host streams from offset 0).
        XCTAssertEqual(exchange.delta().ack, 0)

        var applied: [ICECandidateWire] = []
        // Host echoes offer candidates in reversed order plus one newly gathered candidate.
        try exchange.accept(
            TrickleExchange.Delta(ack: 0, offset: 0, candidates: [c1, c0, c2], complete: false)
        ) {
            applied.append($0)
            return true
        }

        XCTAssertEqual(applied, [c2])
        XCTAssertEqual(exchange.delta().ack, 3)
        XCTAssertTrue(exchange.text().contains("Remote candidates: 3"))

        // Replay at original offsets is idempotent; conflicting order at offset 0 fails.
        try exchange.accept(
            TrickleExchange.Delta(ack: 0, offset: 0, candidates: [c1, c0], complete: false)
        ) {
            applied.append($0)
            return true
        }
        XCTAssertEqual(applied, [c2])
        XCTAssertThrowsError(
            try exchange.accept(
                TrickleExchange.Delta(ack: 0, offset: 0, candidates: [c0], complete: false)
            ) { _ in true }
        ) { XCTAssertEqual($0 as? ICEProtocolError, .conflictingUpdate) }

        // Generation cap includes offer-embedded candidates (128 in offer -> 1 new delta candidate rejected).
        let fullOffer = (1...TrickleExchange.maxCandidates).map { candidate($0, port: 5000 + $0) }
        let full = try TrickleExchange(remoteDescription: offer(with: fullOffer), relayOnly: false)
        let overflow = candidate(999, port: 6000)
        XCTAssertThrowsError(
            try full.accept(
                TrickleExchange.Delta(ack: 0, offset: 0, candidates: [overflow], complete: false)
            ) { _ in
                XCTFail("must not apply over limit")
                return true
            }
        ) { XCTAssertEqual($0 as? ICEProtocolError, .candidateLimit) }
    }

    func testDuplicateCandidatesWithinBatchOrAtNewOffsetAreRejectedBeforeApply() throws {
        let exchange = try TrickleExchange(remoteDescription: offer(with: []), relayOnly: false)
        let c0 = candidate(1, port: 5001)
        var calls = 0

        // Duplicate within a single batch.
        XCTAssertThrowsError(
            try exchange.accept(
                TrickleExchange.Delta(ack: 0, offset: 0, candidates: [c0, c0], complete: false)
            ) { _ in
                calls += 1
                return true
            }
        ) { XCTAssertEqual($0 as? ICEProtocolError, .duplicateCandidate) }
        XCTAssertEqual(calls, 0)

        // Accept c0 at offset 0, then reject c0 re-sent at offset 1.
        try exchange.accept(
            TrickleExchange.Delta(ack: 0, offset: 0, candidates: [c0], complete: false)
        ) { _ in
            calls += 1
            return true
        }
        XCTAssertEqual(calls, 1)

        XCTAssertThrowsError(
            try exchange.accept(
                TrickleExchange.Delta(ack: 0, offset: 1, candidates: [c0], complete: false)
            ) { _ in
                calls += 1
                return true
            }
        ) { XCTAssertEqual($0 as? ICEProtocolError, .duplicateCandidate) }
        XCTAssertEqual(calls, 1)
        XCTAssertEqual(exchange.delta().ack, 1)
    }
}
