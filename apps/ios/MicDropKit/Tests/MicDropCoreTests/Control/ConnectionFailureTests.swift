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

    func testFailedInvitationsNeverSuggestReconnectForAnotherComputer() {
        let failures: [Error] = [HTTPFailure(500), HTTPFailure(423), SignalingRoutesUnavailable()]
        for (locale, desktopStep, networkStep) in [
            ("en", "Check the desktop app.", "Check your network."),
            ("es", "Revisa la app de escritorio.", "Comprueba tu conexión de red."),
            ("de", "Prüfe die Desktop-App.", "Prüfe deine Netzwerkverbindung."),
            ("ja", "デスクトップアプリを確認してください。", "ネットワーク接続を確認してください。"),
        ] {
            L10n.withLocale(locale) {
                for error in failures {
                    let original = ConnectionFailure.describe(stage: .pairing, error: error)
                    let reason = PairingFailureText.describe(error)
                    XCTAssertTrue(original.contains(Strings.reconnect))
                    XCTAssertTrue(reason.hasPrefix(ControlsDeriver.firstLine(original) + "\n"))
                    XCTAssertTrue(reason.hasSuffix("\n" + PairingFailureText.notSavedSuffix))
                    if (error as? HTTPFailure)?.status == 500 { XCTAssertTrue(reason.contains(desktopStep)) }
                    if error is SignalingRoutesUnavailable {
                        let report = L10n.string("failure.copy_report_no_action", fallback: "Copy the session report.")
                        XCTAssertFalse(reason.contains(report))
                        XCTAssertTrue(reason.contains(networkStep))
                    }
                    for saved in [PresentationFixtures.emptySaved, PresentationFixtures.pairedSaved] {
                        let card = PresentationFixtures.derive {
                            $0.saved = saved
                            $0.idleMessage = reason
                        }
                        XCTAssertEqual(card.connectEnabled, saved.available)
                        XCTAssertEqual(card.connectLabel, saved.available ? Strings.reconnect : Strings.connect)
                        XCTAssertFalse(card.statusText.contains(Strings.reconnect), "\(locale) \(card.statusText)")
                    }
                }
                XCTAssertEqual(PairingFailureText.describe(HTTPFailure(410)), PairingFailureText.windowEnded)
                XCTAssertEqual(PairingFailureText.describe(CancellationError()), PairingFailureText.cancelled)
            }
        }
    }

    func testOnlyStreamFailuresSuggestCopyingAReport() {
        for (locale, versionStep, networkStep, report) in [
            ("en", "Check that both apps are up to date.", "Check your network.", "report"),
            ("es", "Comprueba que ambas apps estén actualizadas.", "Comprueba tu conexión de red.", "informe"),
            ("de", "Prüfe, ob beide Apps aktuell sind.", "Prüfe deine Netzwerkverbindung.", "bericht"),
            ("ja", "両方のアプリが最新か確認してください。", "ネットワーク接続を確認してください。", "レポート"),
        ] {
            L10n.withLocale(locale) {
                let failures: [(Error, String)] = [
                    (HTTPFailure(400), versionStep), (SignalingTLSFailure(.windows, .handshake), networkStep),
                ]
                for (error, step) in failures {
                    let original = ConnectionFailure.describe(.pairing, error)
                    let reason = PairingFailureText.describe(error)
                    XCTAssertTrue(reason.hasPrefix(ControlsDeriver.firstLine(original) + "\n"))
                    XCTAssertTrue(reason.hasSuffix(step + "\n" + PairingFailureText.notSavedSuffix), reason)
                    XCTAssertFalse(reason.lowercased().contains(report), reason)
                    XCTAssertTrue(ConnectionFailure.describe(.playback, error).lowercased().contains(report))
                }
            }
        }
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
