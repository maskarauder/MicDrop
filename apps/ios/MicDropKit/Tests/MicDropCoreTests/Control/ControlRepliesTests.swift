import XCTest

@testable import MicDropCore

final class ControlRepliesTests: XCTestCase {
    func testReceiverDiagnosticsAllowlistsKnownHostStates() throws {
        let known = ["accepted", "closed", "unavailable", "disabled", "not_recorded", "busy", "full", "rejected"]
        for state in known {
            let json = try ControlTestSupport.json(#"{"ok":true,"receiver_diagnostics":"\#(state)"}"#)
            XCTAssertEqual(json.receiverDiagnostics, state)
        }
        let untrusted = [
            #"{"ok":true}"#,
            #"{"ok":true,"receiver_diagnostics":""}"#,
            #"{"ok":true,"receiver_diagnostics":"ACCEPTED"}"#,
            #"{"ok":true,"receiver_diagnostics":"accepted\nInjected: yes"}"#,
            #"{"ok":true,"receiver_diagnostics":"\#(String(repeating: "x", count: 2048))"}"#,
        ]
        for body in untrusted {
            let json = try ControlTestSupport.json(body)
            XCTAssertEqual(json.receiverDiagnostics, "not confirmed", body)
        }
    }
}
