// SPDX-License-Identifier: MPL-2.0
#if DEBUG
    import MicDropCore
    import XCTest

    @testable import MicDrop

    final class PairingStatusTests: XCTestCase {
        @MainActor
        private final class Saved: SavedConnectionStoring {
            var view = SavedConnectionView(message: SavedConnectionView.Messages.noSavedConnection, working: false) {
                didSet { observer?(view) }
            }
            private var observer: ((SavedConnectionView) -> Void)?

            func observe(_ observer: @escaping (SavedConnectionView) -> Void) -> ObservationToken {
                self.observer = observer
                observer(view)
                return ObservationToken { [weak self] in self?.observer = nil }
            }

            func connection() -> String? { nil }
            func pair(_ text: String, label: String) throws -> Int64? { nil }
            func cancelPairing() {}
            func dismissPairingFailure() { view.pairingFailure = nil }
            func forget() {
                view = SavedConnectionView(message: SavedConnectionView.Messages.forgotten, working: false)
            }
            func updateAddress(host: String, port: Int) throws {}
        }

        @MainActor
        private func model(_ saved: Saved) -> MainViewModel {
            let fixture = ScreenshotEnvironment(
                launch: ScreenshotLaunch(scene: .connection, readyFileName: nil),
                revision: "abcdef123456", versionName: "0.1.0", savedOverride: saved)
            fixture.activateIfNeeded()
            return fixture.mainViewModel
        }

        @MainActor
        func testFailedFirstPairingReplacesApprovalWithRecoveryAndClearsOnRetry() {
            let saved = Saved()
            let model = model(saved)
            let pending = SavedConnectionView(message: "Request ID: 0123456789ab", working: true, pairing: true)
            saved.view = pending
            XCTAssertEqual(model.render.statusText, pending.message)
            var failed = SavedConnectionView(
                message: SavedConnectionView.Messages.noSavedConnection, present: true, working: false)
            failed.failedPairing(id: 7, reason: PairingFailureText.describe(HTTPFailure(410)))
            saved.view = failed
            XCTAssertEqual(model.render.statusTitle, Strings.connectionNeedsAttention)
            XCTAssertEqual(model.render.statusTone, .attention)
            XCTAssertEqual(model.render.statusText, PairingFailureText.windowEnded)
            XCTAssertFalse(model.render.diagnosticsText.contains("0123456789ab"))
            XCTAssertFalse(model.render.connectEnabled)
            XCTAssertTrue(model.render.emphasizeScanAction)
            saved.view = pending
            XCTAssertEqual(model.render.statusText, pending.message)
            saved.view = SavedConnectionView(message: PairingFailureText.cancelled, working: false)
            XCTAssertEqual(model.render.statusTone, .ready)
            XCTAssertFalse(model.render.diagnosticsText.contains(PairingFailureText.windowEnded))
        }

        @MainActor
        func testRetainedComputerStaysIdentifiableAndForgetClearsRestoredNotice() {
            let saved = Saved()
            let target = "Paired computer: 192.0.2.10:8443"
            var failed = SavedConnectionView(
                message: target, available: true, present: true, working: false, paired: true, pairingSuccessID: 3)
            failed.failedPairing(id: 7, reason: PairingFailureText.describe(HTTPFailure(409)))
            saved.view = failed
            let model = model(saved)
            XCTAssertEqual(model.render.connectionSummary, target)
            XCTAssertEqual(model.render.connectLabel, Strings.reconnect)
            XCTAssertEqual(
                model.render.statusText,
                PairingFailureText.windowEnded + "\nReconnect still uses the previously saved computer.")
            XCTAssertEqual(failed.pairingSuccessID, 0)
            model.forgetTapped()
            XCTAssertEqual(model.render.statusTone, .ready)
            XCTAssertFalse(model.render.connectEnabled)
        }

        @MainActor
        func testCancelledReplacementShowsTheSavedTargetAndCancellationTogether() {
            let saved = Saved()
            let model = model(saved)
            let target = "Paired computer: 192.0.2.10:8443"
            saved.view = SavedConnectionView(message: "Request ID: 0123456789ab", working: true, pairing: true)
            var restored = SavedConnectionView(
                message: target + "\nSaved for this phone.", available: true, present: true,
                working: false, paired: true, pairingSuccessID: 3)
            restored.cancelledPairing()
            saved.view = restored
            XCTAssertEqual(model.render.connectionSummary, target)
            XCTAssertEqual(model.render.statusText, target)
            XCTAssertEqual(model.render.connectLabel, Strings.reconnect)
            XCTAssertTrue(model.render.savedMessage.hasSuffix(PairingFailureText.cancelled))
            XCTAssertFalse(model.render.savedMessage.contains("0123456789ab"))
            XCTAssertNil(restored.pairingFailure)
            XCTAssertEqual(restored.pairingSuccessID, 0)

            let legacyTarget = "Saved computer: 192.0.2.10:8443\nLink expires later."
            var legacy = SavedConnectionView(message: legacyTarget, available: true, present: true, working: false)
            legacy.cancelledPairing()
            XCTAssertEqual(legacy.message, legacyTarget + "\n" + PairingFailureText.cancelled)

            var first = SavedConnectionView(message: SavedConnectionView.Messages.noSavedConnection, working: false)
            first.cancelledPairing()
            saved.view = first
            XCTAssertEqual(model.render.savedMessage, PairingFailureText.cancelled)
            XCTAssertFalse(model.render.connectEnabled)
        }

        @MainActor
        func testNewConnectReplacesLocalNetworkGuidanceAndSettingsLink() {
            let saved = Saved()
            let model = model(saved)
            let reason = PairingFailureText.describe(ControlIOError(.localNetworkDenied))
            var failed = saved.view
            failed.failedPairing(id: 7, reason: reason)
            saved.view = failed
            XCTAssertEqual(model.render.statusText, reason)
            XCTAssertTrue(model.render.openSettingsVisible)
            model.invitationChanged("invalid")
            model.connectTapped()
            XCTAssertEqual(model.render.statusText, Strings.invalidInvitation)
            XCTAssertFalse(model.render.openSettingsVisible)
            XCTAssertNil(saved.view.pairingFailure)
        }
    }
#endif
