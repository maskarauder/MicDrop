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
        private final class Handle: BonjourCancellable {
            func cancel() {}
        }

        func resolve(
            _ endpoint: NWEndpoint,
            completion: @escaping @MainActor (Result<BonjourResolvedAddress, Error>) -> Void
        ) -> BonjourCancellable {
            Handle()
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
