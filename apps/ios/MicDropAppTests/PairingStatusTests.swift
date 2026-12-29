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

            var record: String?
            func connection() -> String? { record }
            func pair(_ text: String, label: String) throws -> Int64? { nil }
            func cancelPairing() {}
            func dismissPairingFailure() { view.pairingFailure = nil }
            func forget() {
                record = nil
                view = SavedConnectionView(message: SavedConnectionView.Messages.forgotten, working: false)
            }
            func updateAddress(host: String, port: Int) throws {}
        }

        @MainActor
        private final class Playback: PlaybackSessionControlling {
            var view = SessionView() { didSet { observer?(view) } }
            private var observer: ((SessionView) -> Void)?

            func observe(_ observer: @escaping (SessionView) -> Void) -> ObservationToken {
                self.observer = observer
                observer(view)
                return ObservationToken { [weak self] in self?.observer = nil }
            }

            func connect(
                text: String, fastRecovery: Bool, baseline: OutputSnapshot?, reconnect: Bool,
                outputEnabled: Bool, outputSelection: OutputSelection
            ) throws {
                XCTFail("Changing the saved destination must not start playback")
            }

            func pause() {}
            func stop() {}
            func setOutputEnabled(_ enabled: Bool) {}
            func setOutputSelection(_ selection: OutputSelection) -> Bool { false }
        }

        @MainActor
        func testSavedDestinationChangeRetiresOnlyThePreviousFailure() {
            enum Operation: CaseIterable {
                case approved, sameServer, forgotten, address, cancelled, failed, writeFailed, lateWrite
            }
            let report = ConnectionFailure.describe(stage: .playback, error: ControlIOError(.localNetworkDenied))
            let first = SavedConnectionView(
                message: "Paired computer: 192.168.1.10:9844", available: true, present: true, working: false,
                paired: true)
            for operation in Operation.allCases {
                let saved = Saved()
                saved.view = first
                let playback = Playback()
                var deps = ScreenshotEnvironment(
                    launch: ScreenshotLaunch(scene: .connection, readyFileName: nil)
                ).dependencies
                deps.playback = playback
                deps.saved = saved
                let screen = MainViewModel(dependencies: deps)
                screen.scenePhaseChanged(.active)
                let old = SessionView(phase: .ended, message: report, diagnostics: "Old report", failureId: "old")
                playback.view = old
                XCTAssertTrue(screen.render.openSettingsVisible)

                var result = first
                switch operation {
                case .approved, .sameServer, .cancelled, .failed:
                    saved.view = SavedConnectionView(
                        message: SavedConnectionView.Messages.pairingStarted, pairing: true)
                    screen.scenePhaseChanged(.background)
                    if operation == .approved || operation == .sameServer {
                        if operation == .approved { result.message = "Paired computer: 192.168.1.20:9844" }
                        result.pairingSuccessID = 7
                        result.destinationCommitted = true
                    } else if operation == .failed {
                        result.failedPairing(id: 7, reason: "New pairing failed.")
                    } else {
                        result.cancelledPairing()
                    }
                case .forgotten:
                    saved.view = SavedConnectionView(message: SavedConnectionView.Messages.forgetting)
                    result = SavedConnectionView(message: SavedConnectionView.Messages.forgotten, working: false)
                    result.destinationCommitted = true
                case .address, .writeFailed, .lateWrite:
                    if operation == .lateWrite { playback.view = SessionView(phase: .playing) }
                    saved.view.working = true
                    XCTAssertFalse(screen.render.connectEnabled)
                    if operation == .lateWrite {
                        playback.view = SessionView(phase: .ended, message: report, failureId: "current")
                    } else {
                        XCTAssertTrue(screen.render.openSettingsVisible)
                    }
                    result.destinationCommitted = operation != .writeFailed
                    result.message =
                        operation == .writeFailed
                        ? SavedConnectionView.Messages.saveNotConfirmed
                        : "Paired computer: 192.168.1.20:9844"
                }
                saved.view = result
                screen.scenePhaseChanged(.active)
                XCTAssertTrue(screen.render.diagnosticsText.contains(report))
                XCTAssertFalse(screen.isConnectPending)
                switch operation {
                case .approved, .sameServer, .forgotten, .address:
                    playback.view = old
                    XCTAssertEqual(screen.render.statusTone, .ready)
                    XCTAssertEqual(
                        screen.render.statusText, result.available ? result.message : Strings.statusNotPaired)
                    XCTAssertFalse(screen.render.openSettingsVisible)
                    XCTAssertTrue(screen.render.diagnosticsText.contains("Old report"))
                    playback.view = SessionView(phase: .ended, message: report, failureId: "fresh")
                    XCTAssertTrue(screen.render.openSettingsVisible)
                    XCTAssertEqual(screen.render.statusTone, .attention)
                case .failed:
                    XCTAssertTrue(screen.render.statusText.contains("New pairing failed."))
                    XCTAssertFalse(screen.render.openSettingsVisible)
                case .cancelled, .writeFailed, .lateWrite:
                    XCTAssertTrue(screen.render.openSettingsVisible)
                    XCTAssertEqual(screen.render.statusTone, .attention)
                }
            }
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
        func testDiscoveryWarnsOnlyForAMatchingRemotePairingAndRequiresTheSameChoice() throws {
            let remote = try ConnectionLink(
                version: .paired, endpoint: LANEndpoint(host: "192.168.1.2", port: 8443), token: "",
                pin: Array(repeating: 1, count: 32), expiresAt: 0, clientKey: String(repeating: "a", count: 64),
                remote: RemoteRoute(
                    url: "https://relay.example", token: String(repeating: "A", count: 43), forceRelay: false))
            let host = DiscoveredHost(host: "192.168.1.3", port: 9844, keyHint: remote.pinHex)
            let local = try host.connection(for: remote)
            XCTAssertNil(local.remote)
            let preferences = AudioPreferences()
            let warning = MainViewModel.DiscoveryAlert(host: host, saved: remote, preferences: preferences)
            XCTAssertTrue(warning.message.contains("192.168.1.3:9844"))
            XCTAssertTrue(warning.message.contains("only your local network"))
            XCTAssertTrue(warning.message.contains("Cancel to keep your saved remote settings"))
            XCTAssertTrue(warning.message.contains("remote invitation"))
            XCTAssertFalse(warning.message.contains("relay.example"))
            let ordinary = MainViewModel.DiscoveryAlert(host: host, saved: local, preferences: preferences)
            XCTAssertEqual(ordinary.message, Strings.discoveredConnectMessage(host: host.host, port: host.port))
            let unknown = MainViewModel.DiscoveryAlert(host: host, saved: nil, preferences: preferences)
            XCTAssertEqual(unknown.message, Strings.discoveryPairFirst)

            for (alert, current, changed) in [
                (warning, local, true), (ordinary, remote, true), (warning, remote, false), (ordinary, local, false),
            ] {
                let saved = Saved()
                saved.record = try current.pairedRecord()
                saved.view = .saved(current, now: 0)
                let screen = model(saved)
                // The screenshot fixture's playback controller never starts audio or finishes a connection.
                screen.confirmDiscoveredConnect(alert)
                XCTAssertEqual(screen.isConnectPending, !changed)
                if changed { XCTAssertEqual(screen.render.statusText, Strings.discoveredRouteChanged) }
            }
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
