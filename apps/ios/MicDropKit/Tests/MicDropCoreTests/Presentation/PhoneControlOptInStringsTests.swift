import Foundation
import MicDropCore
import XCTest

/// The phone-local opt-in of phone settings exchange v1 (D046) under **Advanced**.
final class PhoneControlOptInStringsTests: XCTestCase {
    /// Desktop asks for exactly this option (`internal/desktop/phone_settings_windows.go`, `phone_settings_unix.go`),
    /// so the label matches Android verbatim (`allow_windows_settings`, `strings.xml`).
    func testTheLabelIsTheOneDesktopNames() {
        XCTAssertEqual(Strings.allowWindowsSettings, "Allow computer to change phone settings")
        let desktopHint = "Enable ‘Allow computer to change phone settings’ on the phone to edit here."
        XCTAssertTrue(desktopHint.contains("‘" + Strings.allowWindowsSettings + "’"))
        // The desktop also shows the phone's refusal of an edit while the option is off; it names the option alike.
        XCTAssertTrue(PhoneControlSession.disabledText.contains("‘" + Strings.allowWindowsSettings + "’"))
    }

    /// Inline caption stays concise while the Learn more detail keeps every iPhone limit explicit; no Android wording.
    func testTheHelpStatesTheIPhoneLimits() {
        let summary = Strings.allowWindowsSettingsHelp
        XCTAssertTrue(summary.contains("this iPhone"))
        XCTAssertTrue(summary.contains("iOS does not allow volume control"))
        XCTAssertFalse(summary.contains("Android"))

        let details = Strings.allowWindowsSettingsDetails
        XCTAssertEqual(
            details,
            "While connected, your paired computer can adjust Audio and Advanced preferences, audio output, "
                + "Play desktop audio, and microphone mute. Pairing and microphone consent stay on this iPhone. An "
                + "audio output change applies at once when desktop audio uses media output. To apply settings "
                + "marked for the next connection, tap Stop, then Reconnect. Use Connect for a new link. "
                + "Your computer can unmute the microphone only after it has been on during "
                + "this connection and while microphone access is allowed; while MicDrop is in the background, only "
                + "if it was kept active while muted. iOS does not let apps set the iPhone volume. These controls "
                + "are unavailable while paused or disconnected.")
        for phrase in [
            "While connected, your paired computer can adjust Audio and Advanced preferences",
            "audio output, Play desktop audio, and microphone mute.",
            "Pairing and microphone consent stay on this iPhone.",
            "An audio output change applies at once when desktop audio uses media output.",
            "tap Stop, then Reconnect. Use Connect for a new link.", "iOS does not let apps set the iPhone volume.",
            "Your computer can unmute the microphone only after it has been on during this connection",
            "while microphone access is allowed", "in the background, only if it was kept active while muted.",
            "These controls are unavailable while paused or disconnected.",
        ] {
            XCTAssertTrue(details.contains(phrase), phrase)
        }
        let saved = PresentationFixtures.derive { $0.saved = PresentationFixtures.pairedSaved }
        let link = PresentationFixtures.derive { $0.entered = "micdrop://pair/v1/example" }
        for text in [details, PhoneControlSession.savedText, PhoneControlSession.limitText] {
            XCTAssertTrue(text.contains("tap \(Strings.stop), then \(saved.connectLabel)"), text)
            XCTAssertTrue(text.contains("Use \(link.connectLabel) for a new link."), text)
        }
        XCTAssertFalse(details.contains("Android"))
        XCTAssertFalse(details.contains(" phone volume"), "Computer gets no volume control on the iPhone")
        XCTAssertFalse(details.contains("this phone"))
        XCTAssertFalse(details.contains("  "))
        XCTAssertFalse(Strings.allowWindowsSettingsSaveFailed.isEmpty)
    }
}
