import Foundation
import MicDropCore
import XCTest

@testable import MicDrop

final class LocalOutputProbeLifecycleTests: XCTestCase {
    func testStopBeforeQueuedStartFinishesEvenAfterCallerDropsProbe() async {
        let queue = DispatchQueue(label: "MicDrop.tests.suspendedProbe")
        queue.suspend()
        let ended = expectation(description: "probe teardown completed")
        ended.expectedFulfillmentCount = 1
        ended.assertForOverFulfill = true
        var probe: LocalOutputProbe? = LocalOutputProbe(
            clock: SystemMonotonicClock(), onSnapshot: { _ in XCTFail("stopped probe rendered") },
            onEnded: { message in
                XCTAssertEqual(message, LocalOutputProbe.stoppedMessage)
                ended.fulfill()
            }, queue: queue)
        weak var retainedUntilTeardown = probe
        probe?.start()
        probe?.playClick()
        probe?.close()
        probe?.close()
        XCTAssertFalse(probe?.isRunning ?? true)
        probe = nil
        XCTAssertNotNil(retainedUntilTeardown)
        queue.resume()
        await fulfillment(of: [ended], timeout: 3)
        XCTAssertNil(retainedUntilTeardown)
    }

    func testStopClearsAndDisablesPendingRenderChirps() {
        let render = LocalOutputProbe.RenderState()
        render.armClick()
        XCTAssertEqual(render.takeChirpStart(advance: 1), 0)
        render.stop()
        XCTAssertNil(render.takeChirpStart(advance: 1))
        render.armClick()
        XCTAssertNil(render.takeChirpStart(advance: 1))
    }

    func testOutputPortMappingsMatchAppleSDKConstants() {
        XCTAssertTrue(AudioRouteInspector.portTypeConstantsMatchSDK())
    }

    func testPlayoutTapSnapshotClampsConcurrentCallbackAgeToZero() {
        let tap = PlayoutTap()
        let pcm = Data(count: 480 * 2 * MemoryLayout<Int16>.size)
        tap.onData(pcm, bitsPerSample: 16, sampleRate: 48_000, numberOfChannels: 2, numberOfFrames: 480)
        // Simulate snapshot() reading uptimeNanoseconds just before the audio thread updates lastCallbackNs.
        let snapshot = tap.snapshot(nowNs: 0)
        XCTAssertTrue(snapshot.active)
        XCTAssertEqual(snapshot.callbacks, 1)
        XCTAssertEqual(snapshot.lastCallbackAgeMs, 0)
        XCTAssertEqual(PlayoutTap.elapsedMs(since: 2_000_000_000, nowNs: 1_999_999_999), 0)
        XCTAssertEqual(PlayoutTap.elapsedMs(since: 1_000_000_000, nowNs: 1_125_000_000), 125)
    }

    func testLocalOutputProbeElapsedMsDoesNotWrapIntoFalseStall() {
        let concurrent = LocalOutputProbe.elapsedMs(since: 2_000_000_000, nowNs: 1_999_999_999)
        XCTAssertEqual(concurrent, 0)
        XCTAssertLessThan(concurrent, UInt64(LocalOutputProbe.stallLimitMs))
        XCTAssertEqual(LocalOutputProbe.elapsedMs(since: 1_000_000_000, nowNs: 4_000_000_000), 3_000)
    }
}
