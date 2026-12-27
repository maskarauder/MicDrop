// SPDX-License-Identifier: MPL-2.0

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
        XCTAssertEqual(SetupGuide.language("fr-FR"), "en")
    }

    func testManualChoiceAndReturnToPhoneLanguage() {
        let manual = SetupGuide.selected("es-AR", preferred: "en-US")
        XCTAssertEqual(manual?.name, "Español (Argentina)")
        XCTAssertTrue(manual?.listen.joined().contains("Tocá") == true)
        XCTAssertTrue(manual?.listen.joined().contains("Revisá") == true)
        XCTAssertTrue(manual?.mic.joined().contains("Hablá") == true)
        XCTAssertEqual(SetupGuide.selected("", preferred: "es-MX")?.id, "es-419")
        XCTAssertEqual(SetupGuide.selected("unknown", preferred: "ja-JP")?.id, "ja")
    }

    func testPackagedGuidesKeepButtonNamesAndCableDirections() throws {
        for code in ["en", "es-AR", "es-419", "es-ES", "pt-BR", "de", "ja"] {
            let matches = SetupGuide.guides.filter { $0.id == code }
            XCTAssertEqual(matches.count, 1)
            let entry = try XCTUnwrap(matches.first)
            let listen = entry.listen.joined()
            let mic = entry.mic.joined()
            for control in [
                "Desktop audio source", "LAN adapter", "Save settings", "Scan pairing QR",
                "Send microphone", "Approve", "Undeafen",
            ] {
                XCTAssertTrue(listen.contains(control), "\(code) listening guide omits \(control)")
            }
            for control in ["Stop host", "Phone microphone destination", "Save settings", "Reconnect", "Unmute"] {
                XCTAssertTrue(mic.contains(control), "\(code) microphone guide omits \(control)")
            }
            XCTAssertFalse(listen.contains("Unmute"))
            XCTAssertFalse(mic.contains("Undeafen"))
            let input = try XCTUnwrap(mic.range(of: "CABLE Input"))
            let output = try XCTUnwrap(mic.range(of: "CABLE Output"))
            XCTAssertLessThan(input.lowerBound, output.lowerBound)
        }
    }
}
