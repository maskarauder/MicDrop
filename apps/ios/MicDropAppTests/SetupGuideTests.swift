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
        XCTAssertEqual(SetupGuide.selected("", preferred: "es-MX")?.id, "es-419")
        XCTAssertEqual(SetupGuide.selected("unknown", preferred: "ja-JP")?.id, "ja")
    }

    func testPackagedGuidesKeepButtonNamesAndCableDirections() throws {
        for code in ["en", "es-AR", "es-419", "es-ES", "pt-BR", "de", "ja"] {
            let matches = SetupGuide.guides.filter { $0.id == code }
            XCTAssertEqual(matches.count, 1)
            let entry = try XCTUnwrap(matches.first)
            XCTAssertTrue(entry.listen.joined().contains("Scan pairing QR"))
            XCTAssertTrue(entry.listen.joined().contains("Send microphone"))
            let mic = entry.mic.joined()
            let input = try XCTUnwrap(mic.range(of: "CABLE Input"))
            let output = try XCTUnwrap(mic.range(of: "CABLE Output"))
            XCTAssertLessThan(input.lowerBound, output.lowerBound)
        }
    }
}
