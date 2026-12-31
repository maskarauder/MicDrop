import MicDropCore
import Network
import XCTest

@testable import MicDrop

@MainActor
final class LanDiscoveryTests: XCTestCase {
    private final class FakeBrowser: BonjourBrowsing {
        var onState: (@MainActor (BonjourBrowseState) -> Void)?
        var onChanges: (@MainActor ([BonjourBrowseChange]) -> Void)?
        private(set) var startCount = 0
        private(set) var cancelCount = 0

        func start() { startCount += 1 }
        func cancel() { cancelCount += 1 }
    }

    private final class FakeResolver: BonjourResolving {
        var address: BonjourResolvedAddress?
        var deferred: [@MainActor (Result<BonjourResolvedAddress, Error>) -> Void] = []
        var cancellations = 0

        private final class Handle: BonjourCancellable {
            private var cancelled: (() -> Void)?
            init(_ cancelled: @escaping () -> Void) { self.cancelled = cancelled }
            func cancel() {
                cancelled?()
                cancelled = nil
            }
        }

        func resolve(
            _ endpoint: NWEndpoint,
            completion: @escaping @MainActor (Result<BonjourResolvedAddress, Error>) -> Void
        ) -> BonjourCancellable {
            if let address { completion(.success(address)) } else { deferred.append(completion) }
            return Handle { [weak self] in self?.cancellations += 1 }
        }
    }

    private final class FakeScheduler: BonjourScheduling {
        var fire: (@MainActor () -> Void)?
        private final class Handle: BonjourCancellable {
            func cancel() {}
        }

        func schedule(afterMs: Int64, _ action: @escaping @MainActor () -> Void) -> BonjourCancellable {
            fire = action
            return Handle()
        }
    }

    #if DEBUG
        private func startSearch(_ browser: FakeBrowser, _ resolver: FakeResolver, _ scheduler: FakeScheduler)
            -> (MainViewModel, BonjourBrowseResult)
        {
            var deps = ScreenshotEnvironment(
                launch: ScreenshotLaunch(scene: .diagnostics, readyFileName: nil)
            ).dependencies
            resolver.address = BonjourResolvedAddress(host: "192.168.1.21", port: 9844)
            deps.discovery = LanDiscovery(makeBrowser: { browser }, resolver: resolver, scheduler: scheduler)
            let model = MainViewModel(dependencies: deps)
            model.scenePhaseChanged(.active)
            model.findTapped()
            browser.onState?(.ready)
            let result = BonjourBrowseResult(
                name: "PC", type: DiscoveryRecord.type, domain: DiscoveryRecord.domain,
                attributes: [
                    "v": Data("1".utf8), "p": Data("3".utf8), "id": Data(ScreenshotEnvironment.hostKey.utf8),
                ],
                endpoint: .service(
                    name: "PC", type: DiscoveryRecord.type, domain: DiscoveryRecord.domain, interface: nil))
            browser.onChanges?([.added(result)])
            return (model, result)
        }

        func testOnlyTheDisplayedDiscoveryResultCanConfirmConnect() throws {
            enum Event: CaseIterable { case removed, moved, reappeared, background, active, stopped, timeout }
            for event in Event.allCases {
                let browser = FakeBrowser()
                let resolver = FakeResolver()
                let scheduler = FakeScheduler()
                let (model, result) = startSearch(browser, resolver, scheduler)
                let host = try XCTUnwrap(model.render.discoveryRows.first).host
                model.discoveredHostTapped(host)
                let shown = try XCTUnwrap(model.discoveryAlert)
                switch event {
                case .removed: browser.onChanges?([.removed(result)])
                case .moved:
                    resolver.address = BonjourResolvedAddress(host: "192.168.1.22", port: 9844)
                    browser.onChanges?([.metadataChanged(result)])
                case .reappeared: browser.onChanges?([.removed(result), .added(result)])
                case .background:
                    model.scenePhaseChanged(.background)
                    model.scenePhaseChanged(.active)
                case .active: break
                case .stopped: model.findTapped()
                case .timeout: scheduler.fire?()
                }
                let retained = event == .active || event == .stopped || event == .timeout
                if event == .timeout || event == .stopped {
                    XCTAssertEqual(model.render.discoveryButtonLabel, Strings.findWindows)
                }
                XCTAssertEqual(model.discoveryAlert != nil, retained, "\(event)")
                if event == .removed || event == .moved || event == .background {
                    model.discoveredHostTapped(host)
                    XCTAssertNil(model.discoveryAlert)
                }
                // A button callback may arrive after SwiftUI hid the alert.
                model.hideDiscoveryAlert(shown)
                model.confirmDiscoveredConnect(shown)
                XCTAssertEqual(model.isConnectPending, retained, "\(event)")
            }
        }

        func testDiscoveryInstructionsFollowVisibleRowsAndNetworkPermission() throws {
            let browser = FakeBrowser()
            let resolver = FakeResolver()
            let scheduler = FakeScheduler()
            let (model, result) = startSearch(browser, resolver, scheduler)
            XCTAssertEqual(model.render.discoveryStatus, Strings.Discovery.select)

            let incomplete = BonjourBrowseResult(
                name: result.name, type: result.type, domain: result.domain, attributes: nil,
                endpoint: result.endpoint)
            browser.onChanges?([.metadataChanged(incomplete)])
            XCTAssertTrue(model.render.discoveryRows.isEmpty)
            XCTAssertEqual(model.render.discoveryStatus, Strings.Discovery.looking)
            resolver.address = BonjourResolvedAddress(host: "127.0.0.1", port: 9844)
            browser.onChanges?([.metadataChanged(result)])
            XCTAssertTrue(model.render.discoveryRows.isEmpty)
            XCTAssertEqual(model.render.discoveryStatus, Strings.Discovery.looking)

            resolver.address = BonjourResolvedAddress(host: "192.168.1.21", port: 9844)
            browser.onChanges?([.metadataChanged(result)])
            let retained = try XCTUnwrap(model.render.discoveryRows.first)
            let other = BonjourBrowseResult(
                name: "Second", type: result.type, domain: result.domain, attributes: result.attributes,
                endpoint: .service(name: "Second", type: result.type, domain: result.domain, interface: nil))
            browser.onChanges?([.added(other), .removed(other)])
            XCTAssertEqual(model.render.discoveryRows, [retained])
            XCTAssertEqual(model.render.discoveryStatus, Strings.Discovery.select)
            resolver.address = nil
            browser.onChanges?([.added(other)])
            let fail = try XCTUnwrap(resolver.deferred.first)
            fail(.failure(CancellationError()))
            XCTAssertEqual(model.render.discoveryStatus, Strings.Discovery.select)

            browser.onState?(.waiting(policyDenied: true))
            browser.onChanges?([.removed(result)])
            XCTAssertEqual(model.render.discoveryStatus, Strings.Discovery.localNetworkPrompt)
            browser.onState?(.ready)
            XCTAssertEqual(model.render.discoveryStatus, Strings.Discovery.looking)
            scheduler.fire?()
            XCTAssertEqual(model.render.discoveryStatus, Strings.Discovery.noneFound)
        }

        func testLocalNetworkGuidanceAtTimeoutWithASavedComputer() throws {
            for restored in [false, true] {
                let browser = FakeBrowser()
                let scheduler = FakeScheduler()
                let (model, _) = startSearch(browser, FakeResolver(), scheduler)
                let row = try XCTUnwrap(model.render.discoveryRows.first)
                XCTAssertTrue(row.savedCandidate)

                browser.onState?(.waiting(policyDenied: true))
                XCTAssertTrue(model.render.discoverySettingsVisible)
                XCTAssertTrue(model.render.discoveryStatus.contains(Strings.openSettings))
                if restored { browser.onState?(.ready) }
                scheduler.fire?()

                let expected = restored ? Strings.Discovery.finished : Strings.Discovery.blocked
                XCTAssertEqual(model.render.discoveryStatus, expected)
                XCTAssertEqual(model.render.discoverySettingsVisible, !restored)
                XCTAssertEqual(model.render.discoveryStatus.contains(Strings.openSettings), !restored)
                XCTAssertEqual(model.render.discoveryRows, [row])
                model.discoveredHostTapped(row.host)
                XCTAssertEqual(model.discoveryAlert?.title, Strings.discoveredConnectTitle)
            }
        }

        func testResolvingChangedServiceRetiresOnlyItsOldResultBeforeStopOrTimeout() throws {
            enum Finish: CaseIterable { case running, stopped, timedOut }
            for finish in Finish.allCases {
                let browser = FakeBrowser()
                let resolver = FakeResolver()
                let scheduler = FakeScheduler()
                let (model, service) = startSearch(browser, resolver, scheduler)
                let old = try XCTUnwrap(model.render.discoveryRows.first).host
                let other = BonjourBrowseResult(
                    name: "Other", type: service.type, domain: service.domain, attributes: service.attributes,
                    endpoint: .service(name: "Other", type: service.type, domain: service.domain, interface: nil))
                resolver.address = BonjourResolvedAddress(host: "192.168.1.22", port: 9844)
                browser.onChanges?([.added(other)])
                model.discoveredHostTapped(old)
                let shown = try XCTUnwrap(model.discoveryAlert)
                resolver.address = nil
                browser.onChanges?([.metadataChanged(service)])
                XCTAssertNil(model.discoveryAlert)
                XCTAssertEqual(model.render.discoveryRows.map(\.host.host), ["192.168.1.22"])
                switch finish {
                case .running: break
                case .stopped: model.findTapped()
                case .timedOut: scheduler.fire?()
                }
                XCTAssertEqual(resolver.cancellations, finish == .running ? 0 : 1)
                model.confirmDiscoveredConnect(shown)
                XCTAssertFalse(model.isConnectPending)
                let resolve = try XCTUnwrap(resolver.deferred.first)
                resolve(.success(BonjourResolvedAddress(host: "192.168.1.23", port: 9844)))
                XCTAssertEqual(
                    model.render.discoveryRows.map(\.host.host),
                    finish == .running ? ["192.168.1.22", "192.168.1.23"] : ["192.168.1.22"])
            }
        }

        func testRetiredResolveCannotReplaceOrCancelItsSuccessor() throws {
            let browser = FakeBrowser()
            let resolver = FakeResolver()
            let (model, result) = startSearch(browser, resolver, FakeScheduler())
            resolver.address = nil
            browser.onChanges?([.metadataChanged(result), .metadataChanged(result)])
            let late = try XCTUnwrap(resolver.deferred.first)
            let fresh = try XCTUnwrap(resolver.deferred.last)
            XCTAssertEqual(resolver.cancellations, 1)
            // Deliver even a cancelled callback to exercise the service ticket check.
            late(.success(BonjourResolvedAddress(host: "192.168.1.24", port: 9844)))
            XCTAssertTrue(model.render.discoveryRows.isEmpty)
            fresh(.success(BonjourResolvedAddress(host: "192.168.1.25", port: 9844)))
            XCTAssertEqual(model.render.discoveryRows.map(\.host.host), ["192.168.1.25"])
        }

        func testRefreshAtServiceLimitReusesItsSlotAndKeepsOnlyCurrentResolution() throws {
            let browser = FakeBrowser()
            let resolver = FakeResolver()
            let (model, result) = startSearch(browser, resolver, FakeScheduler())
            resolver.address = nil
            for i in 1...DiscoveryRecord.maxServices {
                let name = "Other\(i)"
                let other = BonjourBrowseResult(
                    name: name, type: result.type, domain: result.domain, attributes: result.attributes,
                    endpoint: .service(name: name, type: result.type, domain: result.domain, interface: nil))
                browser.onChanges?([.added(other)])
            }
            XCTAssertEqual(resolver.deferred.count, DiscoveryRecord.maxServices - 1)
            browser.onChanges?([.metadataChanged(result), .metadataChanged(result)])
            XCTAssertEqual(resolver.deferred.count, DiscoveryRecord.maxServices + 1)
            XCTAssertEqual(resolver.cancellations, 1)
            resolver.deferred[DiscoveryRecord.maxServices - 1](
                .success(BonjourResolvedAddress(host: "192.168.1.24", port: 9844)))
            model.findTapped()
            XCTAssertEqual(resolver.cancellations, DiscoveryRecord.maxServices + 1)
            XCTAssertTrue(model.render.discoveryRows.isEmpty)
        }

        func testSecondServiceCanStillOfferTheSameEndpoint() throws {
            let browser = FakeBrowser()
            let resolver = FakeResolver()
            let (model, result) = startSearch(browser, resolver, FakeScheduler())
            let other = BonjourBrowseResult(
                name: "Other", type: result.type, domain: result.domain, attributes: result.attributes,
                endpoint: .service(name: "Other", type: result.type, domain: result.domain, interface: nil))
            browser.onChanges?([.added(other)])
            let row = try XCTUnwrap(model.render.discoveryRows.first)
            model.discoveredHostTapped(row.host)
            let shown = try XCTUnwrap(model.discoveryAlert)
            resolver.address = nil
            browser.onChanges?([.metadataChanged(result)])
            XCTAssertEqual(model.render.discoveryRows, [row])
            XCTAssertEqual(model.discoveryAlert, shown)
            model.confirmDiscoveredConnect(shown)
            XCTAssertTrue(model.isConnectPending)
        }

        func testLateDiscoveryActionsNeverConsumeAReplacementPrompt() throws {
            let browser = FakeBrowser()
            let (model, result) = startSearch(browser, FakeResolver(), FakeScheduler())
            let host = try XCTUnwrap(model.render.discoveryRows.first).host
            model.discoveredHostTapped(host)
            let first = try XCTUnwrap(model.discoveryAlert)
            browser.onChanges?([.removed(result), .added(result)])
            model.discoveredHostTapped(host)
            let second = try XCTUnwrap(model.discoveryAlert)
            XCTAssertNotEqual(first.id, second.id)
            model.hideDiscoveryAlert(first)
            model.cancelDiscoveryAlert(first)
            model.confirmDiscoveredConnect(first)
            XCTAssertEqual(model.discoveryAlert, second)
            XCTAssertFalse(model.isConnectPending)
            model.cancelDiscoveryAlert(second)
            model.confirmDiscoveredConnect(second)
            XCTAssertFalse(model.isConnectPending)
            XCTAssertNil(model.discoveryAlert)

            let unknown = DiscoveredHost(host: host.host, port: host.port, keyHint: String(repeating: "0", count: 64))
            model.renderDiscovery(DiscoveryView(hosts: [unknown, host]))
            model.discoveredHostTapped(unknown)
            let pair = try XCTUnwrap(model.discoveryAlert)
            model.hideDiscoveryAlert(pair)
            model.discoveredHostTapped(host)
            let current = try XCTUnwrap(model.discoveryAlert)
            model.scanFromDiscoveryDialog(pair)
            model.pasteFromDiscoveryDialog(pair)
            XCTAssertEqual(model.invitationFocusRequest, 0)
            XCTAssertFalse(model.scannerPresented)
            XCTAssertEqual(model.discoveryAlert, current)
            model.confirmDiscoveredConnect(current)
            XCTAssertTrue(model.isConnectPending)
        }

        func testOnlyACurrentEnabledRowCanOpenAnAlert() throws {
            let (model, _) = startSearch(FakeBrowser(), FakeResolver(), FakeScheduler())
            let host = try XCTUnwrap(model.render.discoveryRows.first).host
            model.scenePhaseChanged(.inactive)
            model.discoveredHostTapped(host)
            XCTAssertNil(model.discoveryAlert)
            model.scenePhaseChanged(.active)
            model.discoveredHostTapped(host)
            let alert = try XCTUnwrap(model.discoveryAlert)
            model.hideDiscoveryAlert(alert)
            model.scenePhaseChanged(.background)
            model.scenePhaseChanged(.active)
            model.renderDiscovery(DiscoveryView(hosts: [host]))
            model.confirmDiscoveredConnect(alert)
            XCTAssertFalse(model.isConnectPending)
            model.discoveredHostTapped(host)
            XCTAssertNotNil(model.discoveryAlert)
            XCTAssertNil(model.connectSavedForVoice())
            XCTAssertTrue(model.isConnectPending)
            XCTAssertNil(model.discoveryAlert)
            model.renderDiscovery(DiscoveryView(hosts: [host]))
            model.discoveredHostTapped(host)
            XCTAssertNil(model.discoveryAlert)
        }

        func testPairFirstPromptCanOnlyPasteOrScanOnce() throws {
            for scan in [false, true] {
                let (model, _) = startSearch(FakeBrowser(), FakeResolver(), FakeScheduler())
                let host = DiscoveredHost(host: "10.0.0.3", port: 9844, keyHint: String(repeating: "0", count: 64))
                model.renderDiscovery(DiscoveryView(hosts: [host]))
                model.discoveredHostTapped(host)
                let alert = try XCTUnwrap(model.discoveryAlert)
                model.hideDiscoveryAlert(alert)
                if scan { model.scanFromDiscoveryDialog(alert) } else { model.pasteFromDiscoveryDialog(alert) }
                model.pasteFromDiscoveryDialog(alert)
                model.scanFromDiscoveryDialog(alert)
                XCTAssertEqual(model.invitationFocusRequest, scan ? 0 : 1)
                XCTAssertEqual(model.scannerPresented, scan)
                XCTAssertFalse(model.isConnectPending)
            }
        }

        func testForgetDropsSavedRowsEvenAfterSearchStops() {
            for stopFirst in [false, true] {
                let browser = FakeBrowser()
                let (model, result) = startSearch(browser, FakeResolver(), FakeScheduler())
                if stopFirst { model.findTapped() }
                XCTAssertEqual(model.render.discoveryRows.map(\.savedCandidate), [true])
                XCTAssertTrue(model.render.forgetEnabled)
                model.forgetTapped()
                browser.onChanges?([.added(result)])
                XCTAssertTrue(model.render.discoveryRows.isEmpty)
                XCTAssertTrue(model.render.discoveryStatus.isEmpty)
                XCTAssertEqual(model.render.discoveryButtonLabel, Strings.findWindows)
            }
        }
    #endif

    func testLateStartFailureReleasesBrowserWithoutReplacingStopOrTimeout() {
        for timeout in [false, true] {
            let first = FakeBrowser()
            let second = FakeBrowser()
            let scheduler = FakeScheduler()
            var next = first
            let discovery = LanDiscovery(makeBrowser: { next }, resolver: FakeResolver(), scheduler: scheduler)
            var latest = DiscoveryView()
            discovery.start { latest = $0 }
            if timeout { scheduler.fire?() } else { discovery.stop() }
            let ended = latest
            first.onState?(.failed(policyDenied: true))
            XCTAssertEqual(latest, ended)
            next = second
            discovery.start { latest = $0 }
            XCTAssertEqual(second.startCount, 1)
            XCTAssertEqual(latest.message, Strings.Discovery.looking)
        }
    }

    func testFailedBrowserIsCancelledBeforeRelease() {
        var browsers: [FakeBrowser] = []
        let discovery = LanDiscovery(
            makeBrowser: {
                let browser = FakeBrowser()
                browsers.append(browser)
                return browser
            },
            resolver: FakeResolver(),
            scheduler: FakeScheduler())

        var latest = DiscoveryView()
        discovery.start { latest = $0 }
        XCTAssertEqual(browsers.count, 1)
        XCTAssertTrue(latest.searching)

        browsers[0].onState?(.failed(policyDenied: false))
        XCTAssertEqual(browsers[0].cancelCount, 1)
        XCTAssertFalse(latest.searching)

        discovery.start { latest = $0 }
        XCTAssertEqual(browsers.count, 2)
        browsers[1].onState?(.failed(policyDenied: true))
        XCTAssertEqual(browsers[1].cancelCount, 1)
        XCTAssertTrue(latest.localNetworkBlocked)
    }
}
