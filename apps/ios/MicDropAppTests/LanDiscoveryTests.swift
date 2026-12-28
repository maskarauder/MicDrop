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

        private final class Handle: BonjourCancellable {
            func cancel() {}
        }

        func resolve(
            _ endpoint: NWEndpoint,
            completion: @escaping @MainActor (Result<BonjourResolvedAddress, Error>) -> Void
        ) -> BonjourCancellable {
            if let address { completion(.success(address)) }
            return Handle()
        }
    }

    private final class FakeScheduler: BonjourScheduling {
        private final class Handle: BonjourCancellable {
            func cancel() {}
        }

        func schedule(afterMs: Int64, _ action: @escaping @MainActor () -> Void) -> BonjourCancellable {
            Handle()
        }
    }

    #if DEBUG
        func testForgetDropsSavedRowsEvenAfterSearchStops() {
            for stopFirst in [false, true] {
                var deps = ScreenshotEnvironment(
                    launch: ScreenshotLaunch(scene: .diagnostics, readyFileName: nil)
                ).dependencies
                let browser = FakeBrowser()
                let resolver = FakeResolver()
                resolver.address = BonjourResolvedAddress(host: "192.168.1.21", port: 9844)
                deps.discovery = LanDiscovery(
                    makeBrowser: { browser }, resolver: resolver, scheduler: FakeScheduler())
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
