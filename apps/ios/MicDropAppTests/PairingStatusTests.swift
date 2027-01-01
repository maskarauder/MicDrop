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
            var updates: [LANEndpoint] = []
            var rejectUpdate = false
            func updateAddress(host: String, port: Int) throws {
                let endpoint = try ConnectionLink.validateEndpoint(host: host, port: port)
                if rejectUpdate { throw ConnectionLink.FormatError.endpoint }
                updates.append(endpoint)
                view.working = true
            }
        }

        @MainActor
        private final class Playback: PlaybackSessionControlling {
            var view = SessionView() { didSet { observer?(view) } }
            var attempted: ((String) -> Void)?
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
                guard let attempted else { return XCTFail("Changing the saved destination must not start playback") }
                attempted(text)
            }

            func pause() {}
            var stops = 0
            func stop() { stops += 1 }
            func setOutputEnabled(_ enabled: Bool) {}
            func setOutputSelection(_ selection: OutputSelection) -> Bool { false }
        }

        @MainActor
        func testChangeAddressOnlyClearsPausedPlaybackForAValidEditOfTheSameComputer() throws {
            enum Edit: CaseIterable {
                case unchanged, padded, invalid, cancelled, replaced, moved, absent, busy, inactive, rejected
                case committed, working, host, port
            }
            let original = try LANEndpoint(host: "192.168.1.2", port: 8443)
            let other = try LANEndpoint(host: "10.0.0.3", port: 8443)
            for edit in Edit.allCases {
                let saved = Saved()
                let link = try ConnectionLink(
                    version: .paired, endpoint: original, token: "", pin: Array(repeating: 1, count: 32),
                    expiresAt: 0, clientKey: String(repeating: "a", count: 64), remote: nil)
                saved.record = try link.pairedRecord()
                saved.view = .saved(link, now: 0)
                let playback = Playback()
                playback.view = SessionView(phase: .paused)
                var clears = 0
                var deps = ScreenshotEnvironment(
                    launch: ScreenshotLaunch(scene: .connection, readyFileName: nil)
                ).dependencies
                deps.playback = playback
                deps.saved = saved
                deps.clearPausedPlayback = { clears += 1 }
                let screen = MainViewModel(dependencies: deps)
                screen.scenePhaseChanged(.active)
                screen.changeAddressTapped()
                XCTAssertEqual(screen.addressForm?.host, original.host.description)
                XCTAssertEqual(screen.addressForm?.port, "8443")
                if edit != .unchanged { screen.addressForm?.host = " 10.0.0.3 " }
                switch edit {
                case .unchanged, .host: break
                case .padded:
                    screen.addressForm?.host = " 192.168.1.2 "
                    screen.addressForm?.port = "08443"
                case .invalid: screen.addressForm?.port = "65536"
                case .cancelled: screen.addressForm = nil
                case .replaced:
                    saved.record = try ConnectionLink(
                        version: .paired, endpoint: original, token: "", pin: Array(repeating: 2, count: 32),
                        expiresAt: 0, clientKey: link.clientKey, remote: nil
                    ).pairedRecord()
                case .moved:
                    saved.record = try link.withEndpoint(other).pairedRecord()
                case .absent: saved.record = nil
                case .committed:
                    saved.view.destinationCommitted = true
                    XCTAssertNil(screen.addressForm)
                case .working:
                    saved.view.working = true
                    XCTAssertFalse(screen.render.addressEnabled)
                case .busy: playback.view = SessionView(phase: .playing)
                case .inactive: screen.scenePhaseChanged(.inactive)
                case .rejected: saved.rejectUpdate = true
                case .port:
                    screen.addressForm?.host = original.host.description
                    screen.addressForm?.port = " 1 "
                }
                screen.saveAddress()
                let changes = edit == .host || edit == .port
                XCTAssertEqual(playback.stops, changes ? 1 : 0, "\(edit)")
                XCTAssertEqual(clears, changes ? 1 : 0, "\(edit)")
                let expected = edit == .port ? try LANEndpoint(host: original.host, port: 1) : other
                XCTAssertEqual(saved.updates, changes ? [expected] : [], "\(edit)")
                XCTAssertFalse(screen.isConnectPending)
                if edit == .invalid { XCTAssertEqual(screen.addressForm?.port, "65536") }
                if edit == .rejected {
                    let failure = try XCTUnwrap(screen.addressForm?.saveFailure)
                    screen.saveAddress()
                    XCTAssertNotEqual(try XCTUnwrap(screen.addressForm?.saveFailure), failure)
                    screen.addressForm?.port = "65535"
                    XCTAssertNil(screen.addressForm?.saveFailure)
                    screen.addressForm = nil
                }
                if changes {
                    XCTAssertTrue(screen.render.savedWorking)
                    XCTAssertEqual(screen.addressForm?.endpoint, expected)
                }
            }
        }

        @MainActor
        func testAddressCorrectionsStayInTheEditorAndLeaveNoStaleErrorOnRetry() throws {
            let saved = Saved()
            let link = try ConnectionLink(
                version: .paired, endpoint: LANEndpoint(host: "10.0.0.5", port: 8443), token: "",
                pin: Array(repeating: 1, count: 32), expiresAt: 0, clientKey: String(repeating: "a", count: 64),
                remote: nil)
            saved.record = try link.pairedRecord()
            saved.view = .saved(link, now: 0)
            let screen = model(saved)
            screen.changeAddressTapped()
            for (host, port) in [
                ("10.0.0.02", "1"), ("192.0.2.1", "1"), ("", "65535"), ("10.0.0.5", "0"),
                ("10.0.0.5", "65536"), ("10.0.0.5", "port"), ("10.0.0.5", ""),
            ] {
                screen.addressForm?.host = host
                screen.addressForm?.port = port
                screen.saveAddress()
                XCTAssertEqual(screen.addressForm?.host, host)
                XCTAssertEqual(screen.addressForm?.port, port)
                XCTAssertTrue(saved.updates.isEmpty)
            }
            screen.addressForm?.host = " 172.16.0.4 "
            screen.addressForm?.port = "65535"
            screen.saveAddress()
            let next = try LANEndpoint(host: "172.16.0.4", port: 65535)
            XCTAssertEqual(saved.updates, [next])
            saved.record = try link.withEndpoint(next).pairedRecord()
            var confirmed = SavedConnectionView.saved(link.withEndpoint(next), now: 0)
            confirmed.destinationCommitted = true
            saved.view = confirmed
            XCTAssertNil(screen.addressForm)
            XCTAssertEqual(screen.render.statusTone, .ready)
            XCTAssertTrue(screen.render.statusText.contains(next.description))
            XCTAssertFalse(screen.render.statusText.contains(Strings.addressInvalid))
        }

        @MainActor
        func testAddressWriteKeepsDraftForRetryOnlyWhileEditingTheSameComputer() throws {
            enum Result: CaseIterable { case retry, dismissed, replaced, superseded, otherSession }
            let original = try LANEndpoint(host: "192.168.1.2", port: 8443)
            let next = try LANEndpoint(host: "10.0.0.4", port: 1)
            let link = try ConnectionLink(
                version: .paired, endpoint: original, token: "", pin: Array(repeating: 1, count: 32),
                expiresAt: 0, clientKey: String(repeating: "a", count: 64), remote: nil)
            for result in Result.allCases {
                let saved = Saved()
                saved.record = try link.pairedRecord()
                saved.view = .saved(link, now: 0)
                let playback = Playback()
                playback.view = SessionView(phase: .paused)
                var clears = 0
                var deps = ScreenshotEnvironment(
                    launch: ScreenshotLaunch(scene: .connection, readyFileName: nil)
                ).dependencies
                deps.playback = playback
                deps.saved = saved
                deps.clearPausedPlayback = { clears += 1 }
                let screen = MainViewModel(dependencies: deps)
                screen.scenePhaseChanged(.active)
                screen.changeAddressTapped()
                screen.addressForm?.host = " 10.0.0.4 "
                screen.addressForm?.port = "1"
                screen.saveAddress()
                XCTAssertTrue(screen.render.savedWorking)
                XCTAssertFalse(screen.render.addressEnabled)
                XCTAssertEqual(screen.addressForm?.saving, true)
                XCTAssertEqual(screen.addressForm?.endpoint, next)
                screen.saveAddress()
                XCTAssertEqual(saved.updates, [next])
                XCTAssertEqual(playback.stops, 1)
                XCTAssertEqual(clears, 1)
                playback.view = SessionView(phase: .ended)
                switch result {
                case .retry: break
                case .dismissed: screen.addressForm = nil
                case .replaced: saved.record = try link.withEndpoint(next).pairedRecord()
                case .superseded: saved.view.working = true
                case .otherSession: playback.view = SessionView(phase: .playing)
                }
                saved.view.saveFailed()
                XCTAssertEqual(playback.stops, 1)
                XCTAssertEqual(clears, 1)
                guard result == .retry else {
                    XCTAssertNil(screen.addressForm)
                    screen.saveAddress()
                    XCTAssertEqual(saved.updates, [next])
                    continue
                }
                XCTAssertTrue(screen.render.addressEnabled)
                XCTAssertEqual(screen.addressForm?.host, " 10.0.0.4 ")
                XCTAssertEqual(screen.addressForm?.port, "1")
                let failure = try XCTUnwrap(screen.addressForm?.saveFailure)
                XCTAssertEqual(screen.addressForm?.saving, false)
                screen.derive()
                XCTAssertEqual(screen.addressForm?.saveFailure, failure)
                screen.saveAddress()
                XCTAssertEqual(saved.updates, [next, next])
                XCTAssertNil(screen.addressForm?.saveFailure)
                saved.record = try link.withEndpoint(next).pairedRecord()
                var confirmed = SavedConnectionView.saved(link.withEndpoint(next), now: 0)
                confirmed.destinationCommitted = true
                saved.view = confirmed
                XCTAssertNil(screen.addressForm)
                XCTAssertEqual(playback.stops, 1)
                XCTAssertFalse(screen.isConnectPending)
            }
        }

        @MainActor
        func testAddressEditCannotSaveOverAPendingConnection() throws {
            let saved = Saved()
            let link = try ConnectionLink(
                version: .paired, endpoint: LANEndpoint(host: "10.0.0.5", port: 8443), token: "",
                pin: Array(repeating: 1, count: 32), expiresAt: 0, clientKey: String(repeating: "a", count: 64),
                remote: nil)
            saved.record = try link.pairedRecord()
            saved.view = .saved(link, now: 0)
            let screen = model(saved)
            screen.changeAddressTapped()
            screen.addressForm?.host = "10.0.0.6"
            XCTAssertNil(screen.connectSavedForVoice())
            XCTAssertTrue(screen.isConnectPending)
            XCTAssertFalse(screen.render.addressEnabled)
            screen.saveAddress()
            XCTAssertTrue(saved.updates.isEmpty)
            XCTAssertTrue(screen.isConnectPending)
        }

        @MainActor
        func testSaveFailureDoesNotClaimPlaybackOrOfferAnUnavailableReconnect() {
            for available in [true, false] {
                var view = SavedConnectionView(available: available, present: available, paired: available)
                view.saveFailed()
                XCTAssertFalse(view.working)
                XCTAssertEqual(view.available, available)
                let next =
                    available
                    ? "Reconnect still uses the previous entry in this app session." : "Connect again to retry."
                XCTAssertEqual(view.message, "Could not confirm saving the connection. " + next)
            }
        }

        @MainActor
        func testLocalTestAfterAPairedStreamKeepsTheDisplayedReportAndCopyTogether() {
            var deps = ScreenshotEnvironment(
                launch: ScreenshotLaunch(scene: .connection, readyFileName: nil)
            ).dependencies
            let playback = Playback()
            let old = SessionView(phase: .ended, message: "Stopped.", diagnostics: "Old report")
            playback.view = old
            deps.playback = playback
            var copied = ""
            deps.copyToPasteboard = { copied = $0 }
            let screen = MainViewModel(dependencies: deps)
            screen.scenePhaseChanged(.active)
            XCTAssertTrue(screen.render.diagnosticsText.contains("Old report"))
            XCTAssertEqual(screen.render.copyLabel, Strings.copyDiagnostics)
            screen.localOutputTestTapped()
            screen.copyReportTapped()
            XCTAssertTrue(copied.contains("Actual iOS audio route: phone speaker"))
            XCTAssertEqual(screen.render.diagnosticsText, copied)
            screen.stopTapped()
            screen.scenePhaseChanged(.background)
            screen.scenePhaseChanged(.active)
            playback.view = old
            screen.copyReportTapped()
            XCTAssertEqual(screen.render.copyLabel, "Copy local test report")
            XCTAssertTrue(copied.contains("Actual iOS audio route: phone speaker"))
            XCTAssertEqual(screen.render.diagnosticsText, copied)

            deps.streamCopies.publish(Data("New journal".utf8))
            playback.view = old
            screen.copyReportTapped()
            XCTAssertEqual(copied, "New journal")
            XCTAssertEqual(screen.render.copyLabel, Strings.copyDiagnostics)
            XCTAssertEqual(screen.render.diagnosticsText, copied)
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

            for (shown, current, changed) in [
                (remote, local, true), (local, remote, true), (remote, remote, false), (local, local, false),
            ] {
                let saved = Saved()
                saved.record = try shown.pairedRecord()
                saved.view = .saved(shown, now: 0)
                let screen = model(saved)
                screen.renderDiscovery(DiscoveryView(hosts: [host]))
                screen.discoveredHostTapped(host)
                let alert = try XCTUnwrap(screen.discoveryAlert)
                saved.record = try current.pairedRecord()
                // The screenshot fixture's playback controller never starts audio or finishes a connection.
                screen.confirmDiscoveredConnect(alert)
                XCTAssertEqual(screen.isConnectPending, !changed)
                if changed { XCTAssertEqual(screen.render.statusText, Strings.discoveredRouteChanged) }
            }
        }

        @MainActor
        func testDiscoveredFailureOffersTheRouteThatActuallyRetriesTheComputer() throws {
            enum Route: CaseIterable { case moved, remote, unchanged, saved, saveFailed }
            let report = ConnectionFailure.describe(stage: .pairing, error: HTTPFailure(423))
            let advice = "Stop a session or wait for the previous setup to finish."
            for route in Route.allCases {
                let host = DiscoveredHost(host: "192.168.1.3", port: 9844, keyHint: String(repeating: "01", count: 32))
                let original = route == .remote || route == .unchanged ? host.host : "192.168.1.2"
                let remote = try RemoteRoute(
                    url: "https://relay.example", token: String(repeating: "A", count: 43), forceRelay: false)
                let link = try ConnectionLink(
                    version: .paired, endpoint: LANEndpoint(host: original, port: host.port), token: "",
                    pin: Array(repeating: 1, count: 32), expiresAt: 0, clientKey: String(repeating: "a", count: 64),
                    remote: route == .remote ? remote : nil)
                let found = try host.connection(for: link)
                let saved = Saved()
                saved.record = try link.pairedRecord()
                saved.view = .saved(link, now: 0)
                let playback = Playback()
                var attempts: [String] = []
                playback.attempted = { attempts.append($0) }
                var deps = ScreenshotEnvironment(
                    launch: ScreenshotLaunch(scene: .connection, readyFileName: nil)
                ).dependencies
                deps.playback = playback
                deps.saved = saved
                let screen = MainViewModel(dependencies: deps)
                screen.scenePhaseChanged(.active)
                screen.renderDiscovery(DiscoveryView(hosts: [host]))
                screen.discoveredHostTapped(host)
                screen.confirmDiscoveredConnect(try XCTUnwrap(screen.discoveryAlert))
                XCTAssertTrue(attempts == [try found.pairedRecord()])
                playback.view = SessionView(phase: .connecting)
                if route == .saved || route == .saveFailed {
                    saved.view.working = true
                    playback.view = SessionView(phase: .playing)
                    let receipt = "\nWindows acknowledged Stop."
                    let paused = SessionLifecycle.Messages.paused + receipt
                    // Queued Play still uses the live destination until the worker finishes.
                    playback.view = SessionView(phase: .pausing, message: SessionLifecycle.Messages.paused)
                    XCTAssertEqual(screen.render.statusText, SessionLifecycle.Messages.paused)
                    playback.view = SessionView(phase: .paused, message: paused)
                    XCTAssertEqual(screen.render.statusText, "Paused." + receipt)
                    if route == .saved {
                        saved.record = try found.pairedRecord()
                        var committed = SavedConnectionView.saved(found, now: 0)
                        committed.destinationCommitted = true
                        saved.view = committed
                        XCTAssertEqual(screen.render.statusText, Strings.statusPausedReconnect + receipt)
                        // Media Play resumes the saved computer while Connect belongs to the draft.
                        screen.invitationChanged("replacement")
                        XCTAssertEqual(screen.render.statusText, paused)
                        playback.view = SessionView(phase: .connecting)
                    } else {
                        saved.view.saveFailed()
                        let retry = "Paused. Tap \(Strings.findWindows) to listen again." + receipt
                        XCTAssertEqual(screen.render.statusText, retry)
                        screen.renderDiscovery(DiscoveryView(searching: true, message: Strings.Discovery.looking))
                        XCTAssertEqual(screen.render.statusText, "Paused." + receipt)
                        screen.renderDiscovery(DiscoveryView(message: Strings.Discovery.userStopped))
                        screen.invitationChanged("replacement")
                        XCTAssertEqual(screen.render.statusText, "Paused." + receipt)
                        screen.invitationChanged("")
                        XCTAssertEqual(screen.render.statusText, retry)
                        XCTAssertEqual(playback.view.message, paused)
                    }
                }
                playback.view = SessionView(phase: .ended, message: report, failureId: "first")
                if route == .saved {
                    XCTAssertEqual(screen.invitationText, "replacement")
                    XCTAssertEqual(screen.render.connectLabel, Strings.connect)
                    XCTAssertTrue(screen.render.statusText.contains("4-phone limit"))
                    XCTAssertFalse(screen.render.statusText.contains("tap "))
                    XCTAssertTrue(screen.render.statusText.hasSuffix(advice))
                    XCTAssertTrue(screen.render.diagnosticsText.contains(report))
                    screen.invitationChanged("")
                    XCTAssertEqual(screen.render.statusText, report)
                }
                let needsSearch = route == .moved || route == .remote || route == .saveFailed
                XCTAssertTrue(screen.render.statusText.contains("4-phone limit"))
                XCTAssertEqual(screen.render.statusText.contains(Strings.findWindows), needsSearch, "\(route)")
                XCTAssertEqual(screen.render.statusText.contains("tap Reconnect"), !needsSearch, "\(route)")
                XCTAssertTrue(screen.render.diagnosticsText.contains(report))
                XCTAssertEqual(attempts.count, 1)

                if route == .moved {
                    let original = screen.render.statusText
                    screen.renderDiscovery(DiscoveryView(searching: true, message: Strings.Discovery.looking))
                    XCTAssertEqual(screen.render.discoveryButtonLabel, Strings.stopDiscovery)
                    XCTAssertTrue(screen.render.statusText.contains("4-phone limit"))
                    XCTAssertFalse(screen.render.statusText.contains(Strings.findWindows))
                    XCTAssertFalse(screen.render.statusText.contains("tap Reconnect"))
                    XCTAssertTrue(screen.render.statusText.hasSuffix(advice))
                    screen.renderDiscovery(DiscoveryView(message: Strings.Discovery.userStopped))
                    XCTAssertEqual(screen.render.statusText, original)
                    screen.invitationChanged("replacement")
                    XCTAssertEqual(screen.render.connectLabel, Strings.connect)
                    XCTAssertFalse(screen.render.statusText.contains("tap Reconnect"))
                    XCTAssertFalse(screen.render.statusText.contains("tap Connect"))
                    XCTAssertTrue(screen.render.statusText.hasSuffix(advice))
                    XCTAssertTrue(screen.render.diagnosticsText.contains(report))
                    screen.invitationChanged("")
                    XCTAssertEqual(screen.render.statusText, original)
                    let lost = "Connection lost. Tap Reconnect after Windows finishes the session."
                    playback.view = SessionView(phase: .ended, message: lost, failureId: "first")
                    XCTAssertTrue(screen.render.statusText.contains(Strings.findWindows))
                    screen.renderDiscovery(DiscoveryView(searching: true, message: Strings.Discovery.looking))
                    XCTAssertEqual(screen.render.statusText, "Connection lost.")
                    XCTAssertTrue(screen.render.diagnosticsText.contains(lost))
                    XCTAssertEqual(attempts.count, 1)
                }

                // An explicit Reconnect still uses the durable destination, even after a failed discovery.
                screen.connectTapped()
                XCTAssertEqual(attempts.count, 2)
                XCTAssertTrue(attempts.last == saved.record)
                playback.view = SessionView(phase: .connecting)
                playback.view = SessionView(phase: .ended, message: report, failureId: "next")
                XCTAssertEqual(screen.render.statusText, report)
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
        func testFirstPairingDoesNotSuggestCopyingAMissingReport() {
            let saved = Saved()
            let model = model(saved)
            let failures: [Error] = [HTTPFailure(400), SignalingTLSFailure(.windows, .handshake)]
            for (index, error) in failures.enumerated() {
                var failed = SavedConnectionView(working: false)
                failed.failedPairing(id: Int64(index + 1), reason: PairingFailureText.describe(error))
                saved.view = failed
                XCTAssertFalse(model.render.copyEnabled)
                XCTAssertTrue(model.render.statusText.hasSuffix(PairingFailureText.notSavedSuffix))
                let streamAdvice = ConnectionFailure.describe(.pairing, error)
                XCTAssertFalse(model.render.statusText.contains(streamAdvice), model.render.statusText)
            }
        }

        func testReconnectAppearsOnlyInTheNoticeAboutThePreviousComputer() {
            for locale in L10n.supportedLocales {
                L10n.withLocale(locale) {
                    let reason = PairingFailureText.describe(HTTPFailure(500))
                    for saved in [false, true] {
                        var view = SavedConnectionView(available: saved, present: saved, working: false, paired: saved)
                        view.failedPairing(id: 1, reason: reason)
                        let message = view.pairingFailure?.detail ?? ""
                        XCTAssertTrue(message.hasPrefix(reason))
                        XCTAssertEqual(message.components(separatedBy: Strings.reconnect).count, saved ? 2 : 1)
                    }
                }
            }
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
