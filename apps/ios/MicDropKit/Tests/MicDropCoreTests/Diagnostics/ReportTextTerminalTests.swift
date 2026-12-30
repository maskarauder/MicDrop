import XCTest

@testable import MicDropCore

/// Terminal copy-report refresh (`StreamReceiver.kt:839-866`): request failures, the worker's current recovery state
/// and fresh signaling lines, with or without a periodic snapshot.
final class ReportTextTerminalTests: XCTestCase {
    func testOutputAtStopSeparatesTheLastSampleFromANewerRequest() {
        let pin = OutputSelection(kind: .bluetooth, portType: RouteOutput.PortType.bluetoothA2DP, uid: "example")
        let prior = [
            OutputPause.selectedBluetooth.detail(bluetoothRecoveryMs: 7_500),
            OutputRouteChange.Text.appOutputSelection(
                usesMediaOutput: true, selection: pin, recovering: true, pending: true),
            OutputRouteChange.Text.selectedIdentity,
        ]
        let old = OutputRouteChange.Text.outputRecovery(recreations: 0, selection: pin)
        let previous = (["Playback snapshot: earlier"] + prior + [old]).joined(separator: "\n")
        let current = OutputRouteChange.Text.outputRecovery(recreations: 1, selection: .restored(.phone))
        func refresh(_ last: String) -> String {
            ReportText.refreshedFinalSnapshot(
                last, headsetLines: nil, outputRecoveryText: current, signalingFailureText: nil,
                requestFailuresText: nil, recoveryText: "Media recovery: settled", recoveryRemainingMs: 0,
                requestedOutput: .phone)
        }
        let lines = refresh(refresh(previous)).components(separatedBy: "\n")
        XCTAssertEqual(lines.first, "Playback snapshot: earlier")
        for line in prior {
            XCTAssertEqual(lines.filter { $0.hasSuffix(line) }, ["At last sample: " + line])
        }
        XCTAssertEqual(
            lines.filter { $0.hasPrefix("Output requested at stop:") }, ["Output requested at stop: iPhone speaker"])
        XCTAssertFalse(refresh("").contains("At last sample:"))
        XCTAssertFalse(lines.contains { $0.contains("iPhone speaker · verified") })
        XCTAssertFalse(lines.contains(OutputRouteChange.Text.systemBluetoothRoute))
        XCTAssertEqual(lines.filter { $0.hasPrefix("Output recovery:") }, [current])
    }

    func testSetupFailureWithoutPeriodicSnapshotStillReportsFailuresAndRecovery() {
        var failures = SignalingRequestFailures()
        failures.record(uptimeMs: 9_000, "route=rendezvous · request=offer")
        let snapshot = ReportText.refreshedFinalSnapshot(
            "", headsetLines: nil, outputRecoveryText: nil, signalingFailureText: nil,
            requestFailuresText: failures.text, recoveryText: LanRecovery(supported: false).text(),
            recoveryRemainingMs: 10_000, offerReply: .none)
        let lines = snapshot.components(separatedBy: "\n")
        XCTAssertTrue(lines.contains("Recent signaling request failures (phone uptime):"), snapshot)
        XCTAssertTrue(lines.contains("9000 ms · route=rendezvous · request=offer"), snapshot)
        XCTAssertTrue(lines.contains("Media recovery: not negotiated (no Windows offer reply)"), snapshot)
        XCTAssertFalse(lines.contains(where: { $0.hasPrefix("Recovery time remaining:") }), snapshot)
        let delivery = ReportText.TerminalDelivery.delivery(reply: .none, connectionNegotiated: false)
        XCTAssertEqual(delivery, "not sent; no Windows offer reply")
        let report = ReportText.terminal(
            finalSnapshot: snapshot, signalingText: "Signaling: HTTPS rendezvous", result: "Stopped",
            terminal: nil, delivery: delivery)
        let tail =
            "Media recovery: not negotiated (no Windows offer reply)\nSignaling: HTTPS rendezvous\n\nSession result: Stopped"
        XCTAssertTrue(report.contains(tail), report)
        XCTAssertTrue(report.hasSuffix("Windows terminal diagnostics: not sent; no Windows offer reply"), report)
    }

    func testTerminalDeliveryAndMediaRecoveryLabelsDistinguishNoOfferRejectedAndAccepted() {
        XCTAssertEqual(
            ReportText.TerminalDelivery.delivery(reply: .none, connectionNegotiated: false),
            "not sent; no Windows offer reply")
        XCTAssertEqual(
            ReportText.TerminalDelivery.delivery(reply: .none, connectionNegotiated: true),
            "not sent; no Windows offer reply")
        XCTAssertEqual(
            ReportText.TerminalDelivery.delivery(reply: .rejected, connectionNegotiated: false),
            "not sent; Windows offer reply rejected")
        XCTAssertEqual(
            ReportText.TerminalDelivery.delivery(reply: .accepted, connectionNegotiated: false),
            "not requested by Windows (older Windows or logging off)")
        XCTAssertEqual(
            ReportText.TerminalDelivery.delivery(reply: .accepted, connectionNegotiated: true),
            "not confirmed")

        XCTAssertEqual(
            ReportText.TerminalDelivery.mediaRecovery(
                reply: .none, recoveryText: LanRecovery(supported: false).text(), recoveryRemainingMs: 10_000),
            "Media recovery: not negotiated (no Windows offer reply)")
        XCTAssertEqual(
            ReportText.TerminalDelivery.mediaRecovery(
                reply: .rejected, recoveryText: LanRecovery(supported: false).text(), recoveryRemainingMs: 10_000),
            "Media recovery: not negotiated (Windows offer reply rejected)")
        XCTAssertEqual(
            ReportText.TerminalDelivery.mediaRecovery(
                reply: .accepted, recoveryText: LanRecovery(supported: false).text(), recoveryRemainingMs: 10_000),
            "Media recovery: settled · ICE restarts requested: 0 · Window: 10 seconds\nRecovery time remaining: 10000 ms"
        )
    }

    func testTerminalPolicyReplacesSnapshotSettingsWithoutLosingCaptureEvidence() {
        let preferences = ConnectionPreferences()
        let deadlines = ConnectionDeadlines(recoveryMs: 30_000, setupMs: 10_000, heartbeatMs: 3000, confirmed: true)
        let route = "LAN signaling route: default · Cellular media candidates: excluded"
        let timing = preferences.text(deadlines: deadlines)
        let previous = AdvancedAudioPreferences.text(bluetoothRecoveryMs: 20_000, keepMicrophoneActiveWhileMuted: true)
        let current = AdvancedAudioPreferences.text(bluetoothRecoveryMs: 20_000, keepMicrophoneActiveWhileMuted: false)
        let captured = AdvancedAudioPreferences.mutedCaptureText(option: true, retained: true)
        let last = ReportText.periodic(
            .init(
                mode: .microphone, capturedAt: "earlier", environment: nil, state: "Connected", mediaOutput: "waiting",
                deliveryText: "Reports enabled", host: ReportText.HostFigures(),
                snapshot: PlaybackSnapshot(codec: "Opus", path: "direct", values: [], transport: .unavailable),
                connection: ConnectionSnapshot(peer: "connected", ice: "connected", host: "connected", runtime: nil),
                signalingText: [route, timing, previous].joined(separator: "\n"),
                lanRecoveryText: "Media recovery: settled", routeSelectionText: "", phoneTurnText: "", hostTurnText: "",
                outputEnabled: false, mutedCaptureText: captured))
        XCTAssertTrue(last.contains(previous))
        let snapshot = ReportText.refreshedFinalSnapshot(
            last, headsetLines: nil, outputRecoveryText: nil, signalingFailureText: nil,
            requestFailuresText: nil, recoveryText: "Media recovery: settled", recoveryRemainingMs: 0)
        let report = ReportText.terminal(
            finalSnapshot: snapshot, signalingText: [route, timing, current].joined(separator: "\n"),
            result: "Stopped.", terminal: nil, delivery: "not confirmed")
        let lines = report.components(separatedBy: "\n")
        XCTAssertTrue(lines.contains(captured))
        XCTAssertFalse(lines.contains(previous))
        for field in [route, current] + timing.components(separatedBy: "\n") {
            XCTAssertEqual(lines.filter { $0 == field }.count, 1, field)
        }
    }

    func testStaleSignalingAndRecoveryLinesAreReplaced() {
        let periodic = [
            "Playback snapshot: earlier",
            "Signaling: direct LAN · Local probe: verified · Fallback: none",
            "Cellular media candidates: allowed · Force TURN relay: false",
            "Signaling history: Connect: LAN verified",
            "LAN signaling route: wifi · Cellular media candidates: excluded",
            ReportText.remoteSignaling(forceRelay: true),
            "Media recovery: settled · ICE restarts requested: 0 · Window: 30 seconds",
            "Network handoffs detected: 1 · Signaling: rendezvous · Default network: wifi",
        ].joined(separator: "\n")
        let recovery = LanRecovery(supported: true)
        recovery.observe(healthy: true, now: 0)
        recovery.observe(healthy: false, now: 100)
        let snapshot = ReportText.refreshedFinalSnapshot(
            periodic, headsetLines: nil, outputRecoveryText: nil, signalingFailureText: nil,
            requestFailuresText: nil, recoveryText: recovery.text(), recoveryRemainingMs: recovery.remaining(10_100))
        let lines = snapshot.components(separatedBy: "\n")
        XCTAssertFalse(lines.contains(where: { $0.hasPrefix("Signaling") }), snapshot)
        XCTAssertFalse(lines.contains(where: { $0.hasPrefix("Cellular media candidates:") }), snapshot)
        XCTAssertFalse(lines.contains(where: { $0.hasPrefix("LAN signaling route:") }), snapshot)
        XCTAssertFalse(lines.contains(where: { $0.hasPrefix("Remote signaling:") }), snapshot)
        let recoveryLines = lines.filter { $0.hasPrefix("Media recovery:") }
        XCTAssertEqual(recoveryLines, ["Media recovery: recovering · ICE restarts requested: 0 · Window: 30 seconds"])
        XCTAssertTrue(lines.contains("Network handoffs detected: 1 · Signaling: rendezvous · Default network: wifi"))
        XCTAssertEqual(lines.first, "Playback snapshot: earlier")
        XCTAssertEqual(lines.last, "Recovery time remaining: 20000 ms")
    }
}
