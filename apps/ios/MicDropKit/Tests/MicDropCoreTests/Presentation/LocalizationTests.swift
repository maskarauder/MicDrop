// SPDX-License-Identifier: MPL-2.0
import Foundation
import MicDropCore
import XCTest

final class LocalizationTests: XCTestCase {
    private static func placeholders(in template: String) -> [String] {
        var result: [String] = []
        var index = template.startIndex
        while index < template.endIndex {
            guard template[index] == "%" else {
                index = template.index(after: index)
                continue
            }
            let next = template.index(after: index)
            guard next < template.endIndex else { break }
            if template[next] == "%" {
                index = template.index(after: next)
                continue
            }
            if template[next] == "@" {
                result.append("%@")
                index = template.index(after: next)
                continue
            }
            var scan = next
            var digits = ""
            while scan < template.endIndex, template[scan].isASCII, template[scan].isNumber {
                digits.append(template[scan])
                scan = template.index(after: scan)
            }
            if !digits.isEmpty, scan < template.endIndex, template[scan] == "$" {
                let spec = template.index(after: scan)
                if spec < template.endIndex, template[spec] == "@" {
                    result.append("%\(digits)$@")
                    index = template.index(after: spec)
                    continue
                }
            }
            index = next
        }
        return result.sorted()
    }

    func testAllSupportedLocaleTablesExistWithMatchingKeysAndPlaceholders() {
        let english = L10n.table(forLocale: "en")
        XCTAssertFalse(english.isEmpty, "English Localizable.strings must load from Bundle.module")
        let englishKeys = Set(english.keys)

        for locale in L10n.supportedLocales {
            let table = L10n.table(forLocale: locale)
            XCTAssertEqual(Set(table.keys), englishKeys, "Key set mismatch for locale \(locale)")
            for (key, englishValue) in english {
                let value = table[key] ?? ""
                XCTAssertFalse(value.isEmpty, "Empty value for \(key) in \(locale)")
                XCTAssertEqual(
                    Self.placeholders(in: value),
                    Self.placeholders(in: englishValue),
                    "Placeholder mismatch for \(key) in \(locale)")
            }
        }
    }

    func testApplySubstitutesPositionalImplicitAndEscapedPlaceholders() {
        XCTAssertEqual(L10n.apply("Host %1$@:%2$@", arguments: ["192.168.1.5", "8443"]), "Host 192.168.1.5:8443")
        XCTAssertEqual(L10n.apply("Port %2$@ on %1$@", arguments: ["192.168.1.5", "8443"]), "Port 8443 on 192.168.1.5")
        XCTAssertEqual(L10n.apply("Media volume · %1$@%%", arguments: ["75"]), "Media volume · 75%")
        XCTAssertEqual(L10n.apply("%@ -> %@", arguments: ["a", "b"]), "a -> b")
    }

    func testParseStringsHandlesCommentsEscapesAndRejectsMalformedInput() throws {
        let sample = """
            // line comment
            /* block comment */
            "greeting" = "Hello\\n\\"world\\" \\u2192 \\\\";
            "plain" = "ok";
            """
        let parsed = try XCTUnwrap(L10n.parseStrings(sample))
        XCTAssertEqual(parsed["greeting"], "Hello\n\"world\" → \\")
        XCTAssertEqual(parsed["plain"], "ok")
        XCTAssertNil(L10n.parseStrings("\"unterminated\" = \"oops"))
        XCTAssertNil(L10n.parseStrings("\"missing_semicolon\" = \"value\""))
    }

    func testAllPilotLocalesTranslatePrimaryUIAndVoiceStrings() {
        let expected: [(locale: String, connect: String, reconnect: String, stop: String, setup: String)] = [
            ("en", "Connect", "Reconnect", "Stop", "Connection setup"),
            ("es", "Conectar", "Reconectar", "Detener", "Configuración de conexión"),
            ("de", "Verbinden", "Erneut verbinden", "Stoppen", "Verbindung einrichten"),
            ("ja", "接続", "再接続", "停止", "接続設定"),
        ]
        for row in expected {
            L10n.withLocale(row.locale) {
                XCTAssertEqual(Strings.connect, row.connect, row.locale)
                XCTAssertEqual(Strings.reconnect, row.reconnect, row.locale)
                XCTAssertEqual(Strings.stop, row.stop, row.locale)
                XCTAssertEqual(Strings.connectionSetup, row.setup, row.locale)
                XCTAssertEqual(StreamMode.playback.reconnectAction, row.reconnect, row.locale)
                XCTAssertEqual(StreamMode.duplex.reconnectAction, row.connect, row.locale)
                let plan = VoiceCommandPlanner.plan(
                    .connect, state: VoiceCommandState(hasSavedConnection: true))
                XCTAssertEqual(plan.effect, .connectSaved)
                XCTAssertFalse(plan.outcome.message.isEmpty)
                if row.locale != "en" {
                    XCTAssertNotEqual(plan.outcome.message, "Connecting MicDrop.", row.locale)
                }
            }
        }
    }

    func testPairingPendingRequestIDWorksAcrossAllLocales() {
        let requestID = "0123456789ab"
        for locale in L10n.supportedLocales {
            L10n.withLocale(locale) {
                let message = PairingClient.pendingText(requestID)
                XCTAssertEqual(PairingClient.pendingRequestID(in: message), requestID, locale)
                XCTAssertNil(PairingClient.pendingRequestID(in: "Arbitrary text \(requestID)"), locale)
            }
        }
    }

    func testEndedStatusAndFailureRewritingWorksAcrossAllLocales() {
        for locale in L10n.supportedLocales {
            L10n.withLocale(locale) {
                var session = SessionLifecycle()
                let destination = Strings.destinationComputer(host: "10.0.0.2", port: 8443)
                XCTAssertTrue(session.begin("attempt", destination: destination))
                let failure = ConnectionFailure.describe(
                    .offer, HTTPFailure(423), action: StreamMode.duplex.reconnectAction)
                XCTAssertTrue(session.finish("attempt", message: failure + "\nreceipt", failed: true))

                var input = PresentationFixtures.idle {
                    $0.saved = PresentationFixtures.pairedSaved
                    $0.mic = MicrophoneView(session: session.view, muted: false, mode: .duplex)
                    $0.showingMicrophone = true
                }
                let reconnecting = ControlsDeriver.derive(input)
                XCTAssertEqual(reconnecting.connectLabel, Strings.reconnect, locale)
                XCTAssertTrue(reconnecting.statusText.contains("[HTTP_423]"), locale)
                XCTAssertTrue(reconnecting.statusText.contains(Strings.reconnect), locale)
                XCTAssertFalse(reconnecting.statusText.contains("receipt"), locale)

                // A pasted replacement hides the unavailable Reconnect advice cleanly in every language.
                var playback = SessionLifecycle()
                XCTAssertTrue(playback.begin("play", destination: ""))
                let timeout = SessionLifecycle.Messages.startTimeout + "\nreceipt"
                XCTAssertTrue(playback.finish("play", message: timeout, failed: true))
                input = PresentationFixtures.idle {
                    $0.saved = PresentationFixtures.pairedSaved
                    $0.session = playback.view
                    $0.entered = "replacement"
                }
                let stripped = ControlsDeriver.derive(input)
                XCTAssertFalse(stripped.statusText.contains(Strings.reconnect), "\(locale): \(stripped.statusText)")
                XCTAssertFalse(stripped.statusText.isEmpty, locale)
            }
        }
    }

    func testDiagnosticsAndWireProtocolStayFixedEnglishUnderNonEnglishLocale() {
        L10n.withLocale("ja") {
            // Wire and diagnostics labels stay fixed English.
            XCTAssertEqual(MicrophoneKind.builtIn.label, "built-in microphone")
            XCTAssertEqual(MicrophoneKind.routeLabels.first, "built-in microphone")
            let routeLabel = MicrophoneKind.routeLabel(portTypeRaw: MicrophoneKind.PortType.builtInMic)
            XCTAssertEqual(routeLabel, "built-in microphone")
            XCTAssertEqual(MicrophoneChoice.builtInTitle, "Built-in phone microphone")
            let wireMicChoices = MicrophoneChoice.list(ports: [], includeBluetooth: false)
            XCTAssertEqual(wireMicChoices.first?.title, "Built-in phone microphone")
            XCTAssertEqual(OutputKind.default.label, "iPhone media output")
            XCTAssertEqual(OutputKind.phone.label, "iPhone speaker")
            XCTAssertEqual(OutputKind.default.wireLabel, "default")
            let wireOutputChoices = OutputChoice.list(route: [], speakerPinnable: false)
            XCTAssertEqual(wireOutputChoices.first?.title, "iPhone media output")
            XCTAssertEqual(OutputPause.route.detail, "Playback paused while iOS changes the media output.")
            let btPauseDetail = OutputPause.selectedBluetooth.detail(bluetoothRecoveryMs: 20_000)
            XCTAssertTrue(btPauseDetail.hasPrefix("Playback paused "))
            XCTAssertEqual(
                ControlsDeriver.hostAudioNotice(
                    hostMuted: true, hostDeafened: false, playbackActive: true, microphoneActive: true),
                "Muted by computer")
            XCTAssertEqual(ConnectionPreferences.Order.lanFirst.label, "LAN → rendezvous")
            XCTAssertEqual(ConnectionPreferences.Timeout.recovery.label, "Media connection / recovery window")
            XCTAssertEqual(StopReason.user.wire, "user_stop")
            XCTAssertEqual(StreamMode.duplex.direction, "duplex")
            XCTAssertEqual(ConnectionStage.inputRoute.wire, "input_route")
            let buildInfo = BuildInfo(versionName: "0.1.10", revision: "local")
            XCTAssertEqual(buildInfo.reportHeader, "MicDrop 0.1.10 · build local")
            XCTAssertEqual(Strings.crashInformationUnavailable, "Crash information unavailable.")
            XCTAssertEqual(Strings.crashRecordUnavailable, "iOS has no retained MicDrop crash record.")
            XCTAssertTrue(Strings.localOutputInstructions.hasPrefix("Tap Play click "))

            // Localized UI counterparts translate cleanly.
            XCTAssertEqual(MicrophoneKind.builtIn.localizedLabel, "内蔵マイク")
            XCTAssertEqual(MicrophoneChoice.localizedBuiltInTitle, "スマホ内蔵マイク")
            let uiMicChoices = MicrophoneChoice.list(ports: [], includeBluetooth: false, localized: true)
            XCTAssertEqual(uiMicChoices.first?.title, "スマホ内蔵マイク")
            XCTAssertEqual(OutputKind.default.localizedLabel, "iPhone のメディア出力")
            let uiOutputChoices = OutputChoice.list(route: [], speakerPinnable: false, localized: true)
            XCTAssertEqual(uiOutputChoices.first?.title, "iPhone のメディア出力")
            XCTAssertNotEqual(OutputPause.route.localizedDetail, OutputPause.route.detail)
            XCTAssertEqual(
                ControlsDeriver.localizedHostAudioNotice(
                    hostMuted: true, hostDeafened: false, playbackActive: true, microphoneActive: true),
                "パソコン側でミュート中")
            XCTAssertEqual(ConnectionPreferences.Order.lanFirst.localizedLabel, "LAN → ランデブー")
            XCTAssertEqual(ConnectionPreferences.Timeout.recovery.localizedLabel, "メディア接続 / 復帰ウィンドウ")
            XCTAssertEqual(buildInfo.buildLabel, "ビルド local")
        }
    }
}
