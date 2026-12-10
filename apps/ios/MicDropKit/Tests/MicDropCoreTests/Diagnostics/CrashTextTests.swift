import XCTest

@testable import MicDropCore

final class CrashTextTests: XCTestCase {
    func testRedactsHyphenBoundedSecretsAndTruncationStraddlers() {
        let leadingHyphen = "-" + String(repeating: "a", count: 42)
        let trailingHyphen = String(repeating: "b", count: 42) + "-"
        let bothHyphens = "-" + String(repeating: "c", count: 41) + "-"
        for secret in [leadingHyphen, trailingHyphen, bothHyphens] {
            XCTAssertEqual(
                CrashText.safe("token=\(secret) end", limit: 256),
                "token=[long identifier excluded] end")
        }

        let straddler = String(repeating: "x", count: 40) + " " + String(repeating: "s", count: 43) + " tail"
        let truncated = CrashText.safe(straddler, limit: 70)
        XCTAssertFalse(truncated.contains(String(repeating: "s", count: 10)))
        XCTAssertTrue(truncated.contains("[long identifier excluded]"))
        XCTAssertLessThanOrEqual(truncated.count, 70)
    }

    func testRedactsAdditionalUriSchemesWithoutFalsePositives() {
        let input =
            "wss://relay.example/v1/tunnel ws://10.0.0.1:8080 turns:turn.example:443 "
            + "turn:1.2.3.4:3478 stun:stun.example:3478 micdrop://pair/v1/secret return:kept"
        let safe = CrashText.safe(input, limit: 512)
        XCTAssertFalse(safe.contains("relay.example"))
        XCTAssertFalse(safe.contains("10.0.0.1"))
        XCTAssertFalse(safe.contains("turn.example"))
        XCTAssertFalse(safe.contains("1.2.3.4"))
        XCTAssertFalse(safe.contains("stun.example"))
        XCTAssertFalse(safe.contains("secret"))
        XCTAssertTrue(safe.contains("return:kept"))
    }
}
