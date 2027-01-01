// SPDX-License-Identifier: MPL-2.0

import MicDropCore
import XCTest

@testable import MicDrop

final class SetupGuideTests: XCTestCase {
    func testLanguageUsesSpokenLanguageAndSpanishRegion() {
        for code in ["es-AR", "es_AR", "es-Latn-AR", "es-AR-u-nu-latn"] {
            XCTAssertEqual(SetupGuide.language(code), "es-AR")
        }
        for code in ["es", "es-MX", "es-419", "es-CO", "es-UY"] {
            XCTAssertEqual(SetupGuide.language(code), "es-419")
        }
        XCTAssertEqual(SetupGuide.language("es-ES"), "es-ES")
        XCTAssertEqual(SetupGuide.language("en-AR"), "en")
        XCTAssertEqual(SetupGuide.language("pt-BR"), "pt-BR")
        XCTAssertEqual(SetupGuide.language("de-AT"), "de")
        XCTAssertEqual(SetupGuide.language("ja-JP"), "ja")
        XCTAssertEqual(SetupGuide.selected("", preferred: ["fi-FI"])?.id, "en")
        XCTAssertEqual(SetupGuide.selected("", preferred: ["fi-TW"])?.id, "en")
    }

    func testRegionalVariantsAndLegacyIndonesian() {
        let cases = [
            "fr": ["fr-FR", "fr-CA", "fr-TW", "fr-Latn-CH"],
            "it": ["it-IT", "it-CH"],
            "nl": ["nl-NL", "nl-BE"],
            "pl": ["pl-PL", "pl-GB"],
            "ru": ["ru-RU", "ru-KZ"],
            "tr": ["tr-TR", "tr-CY"],
            "vi": ["vi-VN", "vi-US"],
            "id": ["id-ID", "in-ID", "id", "in"],
        ]
        for (id, tags) in cases {
            for tag in tags {
                XCTAssertEqual(SetupGuide.selected("", preferred: [tag, "ko-KR"])?.id, id, tag)
                XCTAssertEqual(SetupGuide.selected("es-AR", preferred: [tag])?.id, "es-AR", tag)
            }
        }
    }

    func testPortugueseRegionAndNewGuidePreferences() {
        let cases = [
            "pt-PT": ["pt-PT", "pt-Latn-PT", "pt-PT-u-nu-latn"],
            "pt-BR": ["pt", "pt-BR", "pt-AO", "pt-MZ"],
            "uk": ["uk", "uk-UA", "uk-PL"],
            "th": ["th", "th-TH", "th-TH-u-nu-thai"],
            "ms": ["ms", "ms-MY", "ms-SG", "ms-BN"],
            "mr": ["mr", "mr-IN", "mr-Deva-IN"],
            "gu": ["gu", "gu-IN", "gu-GB"],
            "kn": ["kn", "kn-IN", "kn-Knda-IN"],
            "ml": ["ml", "ml-IN", "ml-AE"],
            "ar": ["ar", "ar-SA", "ar-EG", "ar-MA", "ar-AE-u-nu-latn"],
            "he": ["he", "he-IL", "iw", "iw-IL", "he-US"],
            "ro": ["ro", "ro-RO", "ro-MD"],
            "cs": ["cs", "cs-CZ"],
            "el": ["el", "el-GR", "el-CY"],
            "hu": ["hu", "hu-HU"],
            "sv": ["sv", "sv-FI", "sv-SE"],
            "da": ["da", "da-DK"],
        ]
        for (id, tags) in cases {
            for tag in tags {
                XCTAssertEqual(SetupGuide.selected("", preferred: ["fi-FI", tag, "en-US"])?.id, id, tag)
                XCTAssertEqual(SetupGuide.selected("es-AR", preferred: [tag])?.id, "es-AR", tag)
            }
        }
        XCTAssertEqual(SetupGuide.selected("pt-BR", preferred: ["pt-PT"])?.id, "pt-BR")
        XCTAssertEqual(SetupGuide.selected("pt-PT", preferred: ["pt-BR"])?.id, "pt-PT")
        XCTAssertEqual(SetupGuide.selected("", preferred: ["en-PT", "pt-PT"])?.id, "en")
    }

    func testChineseScriptAndPhoneLanguageTakePriorityOverCountry() {
        let cases = [
            "zh-Hans": ["zh", "zh-CN", "zh-SG", "zh-Hans-TW", "zh-Hans-HK", "zh-Hans-MO", "yue-CN", "yue-Hans-CN"],
            "zh-Hant": ["zh-TW", "zh-MO", "zh-Hant", "zh-Hant-CN", "zh-Hant-SG", "zh-TW-u-nu-hanidec"],
            "zh-Hant-HK": ["zh-HK", "zh-Hant-HK", "yue", "yue-HK", "yue-Hant-CN", "yue-Hant-HK", "zh_Hant_HK"],
            "hi": ["hi", "hi-IN", "hi-Latn-IN"],
            "bn": ["bn-IN", "bn-BD"],
            "ta": ["ta-IN", "ta-SG", "ta-LK"],
            "te": ["te-IN"],
            "ko": ["ko", "ko-KR", "ko-US"],
            "en": ["en-IN", "en-HK", "en-KR"],
        ]
        for (guide, tags) in cases {
            for tag in tags {
                XCTAssertEqual(SetupGuide.language(tag), guide, tag)
            }
        }
    }

    func testFollowsPhoneOrderUntilAPackagedGuideMatches() {
        let cases: [([String], String)] = [
            (["fr-FR", "ko-KR", "en-US"], "fr"),
            (["fi-FI", "ko-KR", "en-US"], "ko"),
            (["fi-FI", "es-AR", "es-ES"], "es-AR"),
            (["ur-PK", "hi-IN", "en-IN"], "hi"),
            (["fi-FI", "zh-Hant-HK", "en-HK"], "zh-Hant-HK"),
            (["fi-FI", "zh-Hans-HK", "zh-Hant-HK"], "zh-Hans"),
            (["en-IN", "hi-IN"], "en"),
            (["fi-TW", "en-US", "ko-KR"], "en"),
            (["fi-FI", "sv-SE"], "sv"),
            (["fi-FI", "ur-PK"], "en"),
            ([], "en"),
        ]
        for (languages, expected) in cases {
            XCTAssertEqual(SetupGuide.selected("", preferred: languages)?.id, expected)
        }
        XCTAssertEqual(SetupGuide.selected("es-AR", preferred: ["en-US", "ko-KR"])?.id, "es-AR")
        XCTAssertEqual(SetupGuide.selected("removed", preferred: ["fi-FI", "hi-IN"])?.id, "hi")
    }

    func testManualChoiceAndReturnToPhoneLanguage() {
        let manual = SetupGuide.selected("es-AR", preferred: ["en-US"])
        XCTAssertEqual(manual?.name, "Español (Argentina)")
        XCTAssertTrue(manual?.listen.joined().contains("Tocá") == true)
        XCTAssertTrue(manual?.listen.joined().contains("Revisá") == true)
        XCTAssertTrue(manual?.mic.joined().contains("Hablá") == true)
        XCTAssertEqual(SetupGuide.selected("", preferred: ["es-MX"])?.id, "es-419")
        XCTAssertEqual(SetupGuide.selected("unknown", preferred: ["ja-JP"])?.id, "ja")
    }

    func testPickerUsesAutomaticForAStaleChoiceAndPreservesManualOverrides() {
        for choice in ["", "removed"] {
            let tag = SetupGuide.pickerChoice(choice)
            XCTAssertEqual(tag, "")
            XCTAssertEqual(SetupGuide.selected(tag, preferred: ["fi-FI", "es-AR"])?.id, "es-AR")
            XCTAssertEqual(SetupGuide.selected(tag, preferred: ["ar-EG"])?.id, "ar")
        }
        for guide in SetupGuide.guides {
            XCTAssertEqual(SetupGuide.pickerChoice(guide.id), guide.id)
        }
    }

    func testAutomaticRowNamesThePhoneLanguageEvenWhileReadingAnotherGuide() throws {
        let english = try XCTUnwrap(SetupGuide.selected("en", preferred: []))
        let argentina = try XCTUnwrap(SetupGuide.selected("es-AR", preferred: []))
        let arabic = try XCTUnwrap(SetupGuide.selected("ar", preferred: []))
        XCTAssertEqual(
            english.automaticLabel(preferred: ["fi-FI", "es-AR", "en-US"]),
            "Español (Argentina) · Use phone language")
        XCTAssertEqual(argentina.automaticLabel(preferred: ["ar-EG"]), "العربية · \(argentina.automatic)")
        XCTAssertEqual(arabic.automaticLabel(preferred: ["en-GB", "es-AR"]), "English · \(arabic.automatic)")
        XCTAssertEqual(argentina.automaticLabel(preferred: ["fi-FI"]), "English · \(argentina.automatic)")
    }

    private struct DesktopControls {
        let desktopAudioSource: String
        let lanAdapter: String
        let saveSettings: String
        let startHost: String
        let firewallPath: String
        let pairPhone: String
        let approve: String
        let copyPairingLink: String
        let undeafen: String
        let stopHost: String
        let refreshDevicesPath: String
        let phoneMicDestination: String
        let unmute: String

        static let english = DesktopControls(
            desktopAudioSource: "Desktop audio source",
            lanAdapter: "LAN adapter",
            saveSettings: "Save settings",
            startHost: "Start host",
            firewallPath: "Connection → Windows Firewall…",
            pairPhone: "Pair a phone",
            approve: "Approve",
            copyPairingLink: "Copy pairing link",
            undeafen: "Undeafen",
            stopHost: "Stop host",
            refreshDevicesPath: "Audio → Refresh devices",
            phoneMicDestination: "Phone microphone destination",
            unmute: "Unmute")

        static let spanish = DesktopControls(
            desktopAudioSource: "Fuente de audio del escritorio",
            lanAdapter: "Adaptador LAN",
            saveSettings: "Guardar ajustes",
            startHost: "Iniciar host",
            firewallPath: "Conexión → Firewall de Windows…",
            pairPhone: "Emparejar teléfono",
            approve: "Aprobar",
            copyPairingLink: "Copiar enlace de emparejamiento",
            undeafen: "Oír audio",
            stopHost: "Detener host",
            refreshDevicesPath: "Audio → Actualizar dispositivos",
            phoneMicDestination: "Destino del micrófono del teléfono",
            unmute: "Activar mic")

        static let german = DesktopControls(
            desktopAudioSource: "Desktop-Audioquelle",
            lanAdapter: "LAN-Adapter",
            saveSettings: "Speichern",
            startHost: "Host starten",
            firewallPath: "Verbindung → Windows-Firewall…",
            pairPhone: "Telefon koppeln",
            approve: "Genehmigen",
            copyPairingLink: "Kopplungslink kopieren",
            undeafen: "Ton an",
            stopHost: "Host stoppen",
            refreshDevicesPath: "Audio → Geräte aktualisieren",
            phoneMicDestination: "Ziel für Telefon-Mikrofon",
            unmute: "Mikro an")

        static let japanese = DesktopControls(
            desktopAudioSource: "デスクトップ音声ソース",
            lanAdapter: "LAN アダプター",
            saveSettings: "設定を保存",
            startHost: "ホスト開始",
            firewallPath: "接続 → Windows ファイアウォール…",
            pairPhone: "電話をペアリング",
            approve: "承認",
            copyPairingLink: "ペアリングリンクをコピー",
            undeafen: "消音解除",
            stopHost: "ホスト停止",
            refreshDevicesPath: "音声 → デバイスを更新",
            phoneMicDestination: "電話マイクの出力先",
            unmute: "ミュート解除")

        static func forGuide(_ code: String) -> (uiLocale: String, desktop: DesktopControls) {
            switch code {
            case "es-AR", "es-419", "es-ES": return ("es", .spanish)
            case "de": return ("de", .german)
            case "ja": return ("ja", .japanese)
            default: return ("en", .english)
            }
        }
    }

    func testPackagedGuidesKeepButtonNamesAndCableDirections() throws {
        let ids = [
            "en", "es-AR", "es-419", "es-ES", "pt-BR", "de", "ja",
            "zh-Hans", "zh-Hant", "zh-Hant-HK", "hi", "bn", "ta", "te", "ko",
            "fr", "it", "nl", "pl", "ru", "tr", "vi", "id",
            "pt-PT", "uk", "th", "ms", "mr", "gu", "kn", "ml",
            "ar", "he", "ro", "cs", "el", "hu", "sv", "da",
        ]
        XCTAssertEqual(SetupGuide.guides.map(\.id).sorted(), ids.sorted())
        for code in ids {
            XCTAssertEqual(SetupGuide.selected(code, preferred: ["fr-FR"])?.id, code)
            XCTAssertEqual(SetupGuide.selected("", preferred: [code])?.id, code)
            let matches = SetupGuide.guides.filter { $0.id == code }
            XCTAssertEqual(matches.count, 1)
            let entry = try XCTUnwrap(matches.first)
            XCTAssertFalse(entry.shareDesktopApp.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty, code)
            XCTAssertTrue(entry.shareDesktopApp.contains("Windows"), code)
            XCTAssertEqual(entry.rightToLeft, code == "ar" || code == "he", code)
            let (uiLocale, desktop) = DesktopControls.forGuide(code)
            try L10n.withLocale(uiLocale) {
                let audioPath = "\(SettingsSectionID.output.title) → \(Strings.enableAudio)"
                let micPath = "\(SettingsSectionID.microphone.title) → \(Strings.enableMicrophone)"
                let scanPath = "\(SettingsSectionID.connection.title) → \(Strings.scanPairing)"
                let listen = entry.listen.joined()
                let mic = entry.mic.joined()
                for control in [
                    desktop.desktopAudioSource, desktop.lanAdapter, desktop.saveSettings,
                    audioPath, micPath, scanPath, desktop.approve, Strings.reconnect, desktop.undeafen,
                ] {
                    XCTAssertTrue(listen.contains(control), "\(code) listening guide omits \(control)")
                }
                for control in [
                    desktop.stopHost, desktop.refreshDevicesPath, desktop.phoneMicDestination,
                    desktop.saveSettings, micPath, Strings.reconnect, desktop.unmute,
                ] {
                    XCTAssertTrue(mic.contains(control), "\(code) microphone guide omits \(control)")
                }
                XCTAssertFalse(listen.contains(desktop.unmute), "\(code) listening guide mentions \(desktop.unmute)")
                XCTAssertFalse(mic.contains(desktop.undeafen), "\(code) microphone guide mentions \(desktop.undeafen)")
                let fallback = try XCTUnwrap(entry.listen.first { $0.contains(desktop.copyPairingLink) }, code)
                let paste = try XCTUnwrap(fallback.range(of: Strings.invitationHint), code)
                XCTAssertTrue(fallback[..<paste.lowerBound].contains(desktop.copyPairingLink), code)
                XCTAssertTrue(fallback[paste.upperBound...].contains(Strings.connect), code)
                let start = try XCTUnwrap(listen.range(of: desktop.startHost), code)
                let app = try XCTUnwrap(listen.range(of: "MicDrop.exe"), code)
                let firewall = try XCTUnwrap(listen.range(of: desktop.firewallPath), code)
                let pair = try XCTUnwrap(listen.range(of: desktop.pairPhone), code)
                XCTAssertLessThan(start.lowerBound, app.lowerBound, code)
                XCTAssertLessThan(app.lowerBound, firewall.lowerBound, code)
                XCTAssertLessThan(firewall.lowerBound, pair.lowerBound, code)
                let refresh = try XCTUnwrap(mic.range(of: desktop.refreshDevicesPath), code)
                let input = try XCTUnwrap(mic.range(of: "CABLE Input"), code)
                let output = try XCTUnwrap(mic.range(of: "CABLE Output"), code)
                XCTAssertLessThan(refresh.lowerBound, input.lowerBound, code)
                XCTAssertLessThan(input.lowerBound, output.lowerBound, code)
                // Ending the stream and switching off the saved microphone are separate actions.
                let reminder = try XCTUnwrap(entry.mic.last)
                for control in [Strings.reconnect, Strings.stop, Strings.enableMicrophone, Strings.enableAudio] {
                    XCTAssertTrue(reminder.contains(control), "\(code) reminder omits \(control)")
                }
                let listenOnly = try XCTUnwrap(reminder.range(of: Strings.enableAudio), code)
                XCTAssertTrue(reminder[listenOnly.upperBound...].contains(Strings.reconnect), code)
            }
        }
    }
}
