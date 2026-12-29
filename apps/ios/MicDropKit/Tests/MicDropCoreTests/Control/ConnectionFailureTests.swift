import Foundation
import XCTest

@testable import MicDropCore

/// The platform-neutral HTTP 400 explanation (`A/ConnectionFailure.kt:72`), shared by session, pairing and rendezvous
/// registration failures; it replaces the adaptation.
final class ConnectionFailureTests: XCTestCase {
    private static let badRequestDetail =
        "Your computer rejected a connection request. Copy the session report and check that both apps are up to date."
    private static let forbiddenDetail =
        "This phone is not approved on your computer, or its pairing was revoked. In the desktop app, open Phones → Pair a phone and pair again."

    func testMissingMicrophoneOffersBothPathsOnlyForSendingModes() throws {
        for mode in [StreamMode.microphone, .duplex] {
            let rejection = try XCTUnwrap(mode.offerFailure(status: 409))
            XCTAssertEqual(rejection.code, .hostMicrophoneGate)
            XCTAssertTrue(rejection.message.contains("Play desktop audio"))
            XCTAssertTrue(rejection.message.contains("turn off Send microphone"))
            XCTAssertTrue(rejection.message.contains("Audio → Phone microphone destination"))
            XCTAssertFalse(rejection.message.contains("--"))
            XCTAssertFalse(rejection.message.contains("\n"))
        }
        XCTAssertNil(StreamMode.playback.offerFailure(status: 409))
        XCTAssertNil(StreamMode.microphoneControlFailure(status: 409))
        XCTAssertFalse(StreamMode.modeNotConfirmedMessage.contains("cable"))
    }

    func testOfferAndMicrophoneRejectionsStaySeparateFromBusyAndPermissionFailures() throws {
        let duplex = try XCTUnwrap(StreamMode.duplex.offerFailure(status: 400))
        XCTAssertEqual(duplex.code, .modeNotConfirmed)
        XCTAssertTrue(duplex.message.contains("turn off Send microphone"))
        XCTAssertNil(StreamMode.microphone.offerFailure(status: 400))
        XCTAssertNil(StreamMode.playback.offerFailure(status: 400))
        for mode in StreamMode.allCases {
            for status in [401, 403, 410, 423, 500] {
                XCTAssertNil(mode.offerFailure(status: status))
            }
        }
        XCTAssertTrue(StreamMode.microphoneControlFailure(status: 410)?.contains("host is running") == true)
        XCTAssertTrue(
            StreamMode.microphoneControlFailure(status: 500)?.contains("Phone microphone destination") == true)
        XCTAssertNil(StreamMode.microphoneControlFailure(status: 403))
    }

    func testHTTP400UsesThePlatformNeutralText() {
        let detail = ConnectionFailure.httpDetail(status: 400, action: "Reconnect")
        XCTAssertEqual(detail, Self.badRequestDetail)
        XCTAssertFalse(detail.contains("iPhone builds"))
        XCTAssertFalse(detail.contains("matching"))
        XCTAssertEqual(ConnectionFailure.httpDetail(status: 400, action: "Connect"), Self.badRequestDetail)
    }

    func testHTTP403NamesPhonesPairAPhone() {
        let detail = ConnectionFailure.httpDetail(status: 403, action: "Reconnect")
        XCTAssertEqual(detail, Self.forbiddenDetail)
        XCTAssertFalse(detail.contains("Open a new pairing window"), detail)
        XCTAssertEqual(
            ConnectionFailure.describe(stage: .pairing, error: HTTPFailure(403)),
            "Connecting securely to computer failed [HTTP_403].\n" + Self.forbiddenDetail)
    }

    func testAClockMismatchOnICECredentialsHasItsOwnCodeAndStaysAFatalSetupFailure() {
        let error = ICEProtocolError.clockMismatch
        XCTAssertEqual(ConnectionFailure.code(stage: .pairing, error: error), "ICE_CONFIGURATION_CLOCK")
        XCTAssertEqual(
            ConnectionFailure.describe(stage: .pairing, error: error),
            "Connecting securely to computer failed [ICE_CONFIGURATION_CLOCK].\n" + ConnectionFailure.iceClockDetail)
        XCTAssertTrue(ConnectionFailure.iceClockDetail.contains("date and time on this phone and on the server"))
        // Everything else about it is what it was while it was `invalidConfiguration`.
        XCTAssertFalse(ConnectionFailure.retryableStatus(error))
        XCTAssertEqual(SessionFailure.from(error), .sessionException)
        XCTAssertEqual(
            ConnectionFailure.code(stage: .pairing, error: ICEProtocolError.invalidConfiguration), "SETUP_FAILED")
    }

    func testHTTP400IsDescribedWithTheSameDetailForSessionsAndPairing() {
        XCTAssertEqual(ConnectionFailure.code(stage: .playback, error: HTTPFailure(400)), "HTTP_400")
        let playback = ConnectionFailure.describe(stage: .playback, error: HTTPFailure(400))
        XCTAssertTrue(playback.hasSuffix("failed [HTTP_400].\n" + Self.badRequestDetail), playback)
        XCTAssertEqual(playback, "Receiving audio failed [HTTP_400].\n" + Self.badRequestDetail)
        let pairing = ConnectionFailure.describe(stage: .pairing, error: HTTPFailure(400), action: "Connect")
        XCTAssertEqual(pairing, "Connecting securely to computer failed [HTTP_400].\n" + Self.badRequestDetail)
        XCTAssertEqual(ConnectionFailure.code(stage: .pairing, error: HTTPFailure(400)), "HTTP_400")
    }

    func testHTTP423MentionsActiveSessionAndFourPhoneLimit() {
        let detail = ConnectionFailure.httpDetail(status: 423, action: "Reconnect")
        XCTAssertTrue(detail.contains("active session"), detail)
        XCTAssertTrue(detail.contains("4-phone"), detail)
        XCTAssertTrue(detail.contains("Reconnect"), detail)
        XCTAssertFalse(detail.contains("seconds"), detail)
        XCTAssertTrue(ConnectionFailure.httpDetail(status: 423, action: "Connect").contains("tap Connect."))
        XCTAssertFalse(ConnectionFailure.retryableStatus(HTTPFailure(423)))
    }

    func testHostStatusDecodesOptionalHostMuteAndDeafenFlags() throws {
        let plain = HostStatus(try ControlJSON(bytes: Array("{\"state\":\"connected\"}".utf8)))
        XCTAssertFalse(plain.hostMuted)
        XCTAssertFalse(plain.hostDeafened)

        let both = HostStatus(
            try ControlJSON(bytes: Array("{\"state\":\"connected\",\"host_muted\":true,\"host_deafened\":true}".utf8)))
        XCTAssertTrue(both.hostMuted)
        XCTAssertTrue(both.hostDeafened)
    }

    func testHostAudioNoticeReflectsActiveDirectionsOnly() {
        XCTAssertNil(
            ControlsDeriver.hostAudioNotice(
                hostMuted: false, hostDeafened: false, playbackActive: true, microphoneActive: true))
        XCTAssertNil(
            ControlsDeriver.hostAudioNotice(
                hostMuted: true, hostDeafened: false, playbackActive: true, microphoneActive: false))
        XCTAssertNil(
            ControlsDeriver.hostAudioNotice(
                hostMuted: false, hostDeafened: true, playbackActive: false, microphoneActive: true))
        XCTAssertEqual(
            ControlsDeriver.hostAudioNotice(
                hostMuted: true, hostDeafened: false, playbackActive: true, microphoneActive: true),
            "Muted by computer")
        XCTAssertEqual(
            ControlsDeriver.hostAudioNotice(
                hostMuted: false, hostDeafened: true, playbackActive: true, microphoneActive: false),
            "Deafened by computer")
        XCTAssertEqual(
            ControlsDeriver.hostAudioNotice(
                hostMuted: true, hostDeafened: true, playbackActive: true, microphoneActive: true),
            "Muted and deafened by computer")
    }

    func testSignalingNetworkChangedAndOfferFallbackClassifyAsNetworkIO() {
        let errors: [Error] = [
            SignalingNetworkChanged(),
            OfferFallbackRequired(),
            SignalingRequestNotSent(SignalingNetworkChanged()),
        ]
        for error in errors {
            XCTAssertTrue(ConnectionFailure.isIOClass(error))
            XCTAssertEqual(SessionFailure.from(error), .networkIO)
            XCTAssertEqual(ConnectionFailure.code(stage: .playback, error: error), "NETWORK_IO")
            XCTAssertEqual(
                ConnectionFailure.describe(stage: .playback, error: error),
                "Receiving audio failed [NETWORK_IO].\n" + ConnectionFailure.networkIODetail)
        }
    }
}
