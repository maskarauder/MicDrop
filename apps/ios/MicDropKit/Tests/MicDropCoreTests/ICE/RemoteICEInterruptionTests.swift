import Foundation
import XCTest

@testable import MicDropCore

final class RemoteICEInterruptionTests: XCTestCase {
    private struct Clock: MonotonicClock { func nowMs() -> Int64 { 1_000 } }

    private struct AdjustableClock: MonotonicClock {
        let elapsed = Locked<Int64>(0)
        func nowMs() -> Int64 { elapsed.value }
    }

    func testClockCorrectionDoesNotExtendCachedLifetime() throws {
        let clock = AdjustableClock()
        let wall = Locked<Int64>(1_000)
        let cache = RemoteICECache(clock: clock, wallSeconds: { wall.value })
        var requests = 0
        func fetch() throws {
            _ = try cache.fetch(
                url: "https://relay.example", token: "test", forceRelay: false, checkpoint: {},
                perform: { _ in
                    requests += 1
                    let expiry = wall.value + 600
                    return Data("{\"version\":1,\"expires_at\":\(expiry),\"ice_servers\":[]}".utf8)
                })
        }
        try fetch()
        wall.value = 1_420
        clock.elapsed.value = 539_999
        try fetch()
        XCTAssertEqual(requests, 1)
        cache.retryAfterInterruption()
        clock.elapsed.value = 540_000
        try fetch()
        XCTAssertEqual(requests, 2)
        wall.value += 540
        clock.elapsed.value += 30_000
        try fetch()
        XCTAssertEqual(requests, 3)
    }

    func testCacheAgeIsBoundedFromRequestStartEvenWithASlowWallClock() throws {
        let clock = AdjustableClock()
        let wall = Locked<Int64>(1_000)
        let cache = RemoteICECache(clock: clock, wallSeconds: { wall.value })
        func lookup() throws -> RemoteICECache.Lookup {
            try cache.lookup(url: "https://relay.example", token: "test", forceRelay: false)
        }
        guard case .fetch(let attempt) = try lookup() else { return XCTFail("expected initial fetch") }
        clock.elapsed.value = 6_000
        wall.value += 6
        _ = try cache.complete(
            attempt, body: Data("{\"version\":1,\"expires_at\":1666,\"ice_servers\":[]}".utf8), checkpoint: {})
        wall.value = 1_539
        clock.elapsed.value = 539_999
        guard case .cached = try lookup() else { return XCTFail("early refresh") }
        clock.elapsed.value += 1
        guard case .fetch = try lookup() else { return XCTFail("server lifetime extended") }
    }

    func testLifetimeIsMeasuredAfterTheResponseArrives() throws {
        for seconds in [60, 61, 660, 661] {
            let wall = Locked<Int64>(1_000)
            let cache = RemoteICECache(clock: Clock(), wallSeconds: { wall.value })
            func fetch() throws -> RemoteICEConfiguration {
                try cache.fetch(
                    url: "https://relay.example", token: "test", forceRelay: false, checkpoint: {},
                    perform: { _ in
                        wall.value += 6
                        let expiry = wall.value + Int64(seconds)
                        return Data("{\"version\":1,\"expires_at\":\(expiry),\"ice_servers\":[]}".utf8)
                    })
            }
            if (61...660).contains(seconds) {
                XCTAssertEqual(try fetch().expiresAt, 1_006 + Int64(seconds))
            } else {
                XCTAssertThrowsError(try fetch()) {
                    XCTAssertEqual($0 as? ICEProtocolError, .clockMismatch)
                }
            }
        }
    }

    func testInterruptedNetworkReopensThrottleForReplacementNetwork() throws {
        let cache = RemoteICECache(clock: Clock(), wallSeconds: { 1_000 })
        _ = try cache.lookup(url: "https://relay.example", token: "test", forceRelay: false)
        XCTAssertThrowsError(try cache.lookup(url: "https://relay.example", token: "test", forceRelay: false)) {
            XCTAssertEqual($0 as? ControlIOError, ControlIOError(.iceUnavailable(.throttled)))
        }
        cache.retryAfterInterruption()
        guard case .fetch = try cache.lookup(url: "https://relay.example", token: "test", forceRelay: false) else {
            return XCTFail("replacement network remained throttled")
        }
    }

    func testInterruptionRetainsValidCachedCredentials() throws {
        let cache = RemoteICECache(clock: Clock(), wallSeconds: { 1_000 })
        guard
            case .fetch(let attempt) = try cache.lookup(url: "https://relay.example", token: "test", forceRelay: false)
        else {
            return XCTFail("initial fetch missing")
        }
        let configuration = try cache.complete(
            attempt, body: Data("{\"version\":1,\"expires_at\":1600,\"ice_servers\":[]}".utf8), checkpoint: {})
        cache.retryAfterInterruption()
        guard
            case .cached(let reused) = try cache.lookup(url: "https://relay.example", token: "test", forceRelay: false)
        else {
            return XCTFail("valid credentials were discarded")
        }
        XCTAssertEqual(reused, configuration)
    }
}
