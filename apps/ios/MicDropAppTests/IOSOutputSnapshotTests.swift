import MicDropCore
import XCTest

@testable import MicDrop

/// The local output test uses AVAudioSession getters. No audio engine or real session is involved here.
final class IOSOutputSnapshotTests: XCTestCase {
    private let probe = IOSOutputSnapshot(
        capturedUptimeMs: 1000, route: "phone speaker", sampleRateHz: 48_000, outputChannels: 2,
        ioBufferDuration: 0.01, outputLatency: 0.024, decodedChannels: 2,
        playoutGlitches: 0, trackGeneration: 1, routeChanges: 0)

    func testLocalProbeAndCombinedReportUseTheCapturedAudioSession() {
        let baseline = probe.outputSnapshot(backend: OutputSnapshot.localBackend)
        let text = baseline.text()
        XCTAssertTrue(text.contains("Actual iOS audio route: phone speaker"))
        XCTAssertTrue(text.contains("I/O buffer: 10.0 ms"))
        XCTAssertTrue(text.contains("Reported output latency: 24.0 ms"))
        XCTAssertTrue(text.contains("physical latency remain unmeasured"))
        XCTAssertTrue(text.contains("Buffer capacity, underrun counts and queued output are unavailable"))
        XCTAssertFalse(text.contains("Capacity: 10.0 ms"))
        XCTAssertFalse(text.contains("Output underruns: 0"))
        XCTAssertFalse(text.contains("Observed route changes: 0"))

        let input = ReportText.Periodic(
            mode: .playback, capturedAt: "later", environment: nil, state: "Connected",
            mediaOutput: "running", deliveryText: "Reports enabled", host: ReportText.HostFigures(),
            snapshot: PlaybackSnapshot(codec: "Opus", path: "direct", values: [], transport: .unavailable),
            connection: ConnectionSnapshot(peer: "connected", ice: "connected", host: "connected", runtime: nil),
            signalingText: "", lanRecoveryText: "", routeSelectionText: "", phoneTurnText: "", hostTurnText: "",
            outputEnabled: true, audioSessionText: "Current stream", localBaselineUptimeMs: baseline.capturedUptimeMs,
            localBaselineText: baseline.text())
        XCTAssertTrue(
            ReportText.periodic(input).contains("Last local output baseline (phone uptime 1000 ms):\n" + text))
    }

    func testMissingRouteDoesNotTurnUnavailableDurationsIntoNumbers() {
        let missing = IOSOutputSnapshot(
            capturedUptimeMs: 1010, route: nil, sampleRateHz: 0, outputChannels: 0,
            ioBufferDuration: 0, outputLatency: .nan, decodedChannels: nil,
            playoutGlitches: 0, trackGeneration: 1, routeChanges: 0)
        let text = missing.outputSnapshot(backend: OutputSnapshot.localBackend).text()
        XCTAssertTrue(text.contains("I/O buffer: unavailable"))
        XCTAssertTrue(text.contains("Reported output latency: unavailable"))
        XCTAssertFalse(text.contains("NaN"))
        XCTAssertFalse(text.contains("0 Hz"))
    }

    func testLocalDescriptionDoesNotReplaceInstrumentedCountersOrChangeWireFields() {
        let reference = OutputSnapshot(
            backend: OutputSnapshot.localBackend, capturedUptimeMs: 1000, route: "phone speaker",
            trackGeneration: 1, routeChanges: 0, sampleRateHz: 48_000, channels: 2, bufferFrames: 480,
            capacityFrames: 480, underruns: 0, performanceMode: "none", timestampAgeMs: nil, estimatedQueueMs: nil)
        let baseline = probe.outputSnapshot(backend: OutputSnapshot.localBackend)
        XCTAssertEqual(baseline.json().encoded(), reference.json().encoded())
        XCTAssertTrue(reference.text().contains("Capacity: 10.0 ms"))
        XCTAssertTrue(reference.text().contains("Output underruns: 0"))
    }
}
