import XCTest

@testable import MicDropCore

final class RemoteRouteTests: XCTestCase {
    private static let token = String(repeating: "A", count: 43)

    func testHostIsIPLiteralMatchesParsedAuthority() throws {
        let ipv4 = try RemoteRoute(url: "https://203.0.113.10:8443", token: Self.token, forceRelay: false)
        XCTAssertTrue(ipv4.hostIsIPLiteral)

        let ipv6 = try RemoteRoute(url: "https://[2001:db8::1]", token: Self.token, forceRelay: false)
        XCTAssertTrue(ipv6.hostIsIPLiteral)

        let hostname = try RemoteRoute(url: "https://relay.example", token: Self.token, forceRelay: false)
        XCTAssertFalse(hostname.hostIsIPLiteral)
    }

    func testRejectsLeadingZeroIPv4Literals() {
        for url in [
            "https://010.0.0.1",
            "https://0001.2.3.4",
            "https://192.168.01.1",
            "https://[::ffff:010.0.0.1]",
        ] {
            XCTAssertThrowsError(
                try RemoteRoute(url: url, token: Self.token, forceRelay: false),
                "Expected leading-zero IPv4 literal to be rejected: \(url)")
        }
    }
}
