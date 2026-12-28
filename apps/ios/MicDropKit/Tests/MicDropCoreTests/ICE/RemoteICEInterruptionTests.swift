import Foundation
import XCTest

@testable import MicDropCore

final class RemoteICEInterruptionTests: XCTestCase {
    private struct Clock: MonotonicClock { func nowMs() -> Int64 { 1_000 } }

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
