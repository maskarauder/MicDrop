// SPDX-License-Identifier: MPL-2.0

import CoreGraphics
import CoreImage
import Foundation
import MicDropCore
import XCTest

@testable import MicDrop

/// The Go host checks these exact glyphs against its encoder. Feed them to the phone's Vision
/// decoder instead of generating a new QR with a different encoder.
final class TerminalPairingQRTests: XCTestCase {
    func testDarkTerminal() throws {
        try checkInvitation(dark: true)
    }

    func testLightTerminal() throws {
        try checkInvitation(dark: false)
    }

    private func checkInvitation(dark: Bool) throws {
        let bundle = Bundle(for: TerminalPairingQRTests.self)
        let url = try XCTUnwrap(bundle.url(forResource: "pairing-qr", withExtension: "txt"))
        let fixture = try String(contentsOf: url, encoding: .utf8).replacingOccurrences(of: "\r\n", with: "\n")
        // Spaces include the quiet zone. An all-space terminal row is significant.
        let lines = fixture.split(separator: "\n")
        let expected = try XCTUnwrap(lines.first)
        let image = try terminalImage(rows: lines.dropFirst(), dark: dark)
        let actual = try XCTUnwrap(QRFrameDecoder().decodeEitherPolarity(image))
        XCTAssertTrue(actual.utf8.elementsEqual(expected.utf8), "The decoded invitation changed")
        _ = try PairingInvitation.parse(actual)
    }

    private func terminalImage(rows: ArraySlice<Substring>, dark: Bool) throws -> CIImage {
        // Each console cell encodes an upper and a lower module. Use integer pixels and avoid
        // font metrics, antialiasing and any dependency on the simulator's display scale.
        let scale = 8
        let columns = try XCTUnwrap(rows.first?.count)
        let width = columns * scale
        let height = rows.count * 2 * scale
        var pixels = Data(capacity: width * height)
        let halfBlocks: [Character] = ["▀", "▄"]
        for row in rows {
            XCTAssertEqual(row.count, columns)
            XCTAssertTrue(row.allSatisfy { " ▀▄█".contains($0) }, "Unexpected terminal glyph")
            for half in halfBlocks {
                var scanline = Data(capacity: width)
                for cell in row {
                    let ink = cell == "█" || cell == half
                    let gray: UInt8 = ink == dark ? 255 : 0
                    scanline.append(contentsOf: repeatElement(gray, count: scale))
                }
                for _ in 0..<scale { pixels.append(scanline) }
            }
        }
        let provider = try XCTUnwrap(CGDataProvider(data: pixels as CFData))
        let image = try XCTUnwrap(
            CGImage(
                width: width, height: height, bitsPerComponent: 8, bitsPerPixel: 8, bytesPerRow: width,
                space: CGColorSpaceCreateDeviceGray(),
                bitmapInfo: CGBitmapInfo(rawValue: CGImageAlphaInfo.none.rawValue),
                provider: provider, decode: nil, shouldInterpolate: false, intent: .defaultIntent))
        return CIImage(cgImage: image)
    }
}
