import XCTest

@testable import MicDropCore

final class LanRecoveryLatchTests: XCTestCase {
    func testNetworkChangedAfterExhaustedRestartsDoesNotPreventSettling() throws {
        for maxRestarts in [1, 2] {
            let recovery = LanRecovery(supported: true, maxRestarts: maxRestarts)
            recovery.observe(healthy: true, now: 0)
            recovery.observe(healthy: false, now: 100)
            var t: Int64 = 1_100
            for _ in 0..<maxRestarts {
                try recovery.begin(t)
                try recovery.accepted(t + 100)
                t += 8_000
            }
            recovery.networkChanged(t)
            XCTAssertFalse(recovery.restartRequested)
            XCTAssertTrue(recovery.observe(healthy: true, now: t + 500))
            XCTAssertFalse(recovery.active)
        }
    }

    func testNetworkChangedWhenCooldownExceedsDeadlineDoesNotPreventSettling() throws {
        // Case 1: networkChanged after lastAttemptAt + restartIntervalMs >= deadline.
        let r1 = LanRecovery(supported: true, limitMs: 30_000, restartIntervalMs: 8_000, maxRestarts: 2)
        r1.observe(healthy: true, now: 0)
        r1.observe(healthy: false, now: 1_000)  // deadline = 31_000
        try r1.begin(23_500)  // next attempt earliest = 31_500 > 31_000
        try r1.accepted(23_600)
        r1.networkChanged(24_000)
        XCTAssertFalse(r1.restartRequested)
        XCTAssertTrue(r1.observe(healthy: true, now: 24_500))
        XCTAssertFalse(r1.active)

        // Case 2: networkChanged while pending, then accepted pushes 5s cooldown past deadline.
        let r2 = LanRecovery(supported: true, limitMs: 30_000, restartIntervalMs: 8_000, maxRestarts: 2)
        r2.observe(healthy: true, now: 0)
        r2.observe(healthy: false, now: 1_000)  // deadline = 31_000
        try r2.begin(18_000)
        r2.networkChanged(20_000)
        XCTAssertTrue(r2.restartRequested)
        try r2.accepted(26_500)  // 26_500 + 5_000 = 31_500 > 31_000
        XCTAssertFalse(r2.restartRequested)
        XCTAssertTrue(r2.observe(healthy: true, now: 27_000))
        XCTAssertFalse(r2.active)
    }
}
