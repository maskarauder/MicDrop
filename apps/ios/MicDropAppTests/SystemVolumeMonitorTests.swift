// SPDX-License-Identifier: MPL-2.0

import XCTest

@testable import MicDrop

final class SystemVolumeMonitorTests: XCTestCase {
    @MainActor
    func testOnlyExactSilenceReadsAsZero() async {
        var volume: Float = 0
        let monitor = MainViewDependencies.SystemVolumeMonitor(readVolume: { volume })
        XCTAssertEqual(monitor.percent, 0)
        var rendered: [Int?] = []
        monitor.onChange = { [weak monitor] in rendered.append(monitor?.percent) }
        for reading: Float in [0.001, 0.002, 0, -1, 2, .nan, .infinity, 0] {
            volume = reading
            monitor.volumeDidChange()
        }
        XCTAssertEqual(rendered, [1, 0, nil, 0])
    }

    @MainActor
    func testRenderReadsTheCurrentVolumeEvenWithoutANotification() async {
        var volume: Float = 0.8
        let monitor = MainViewDependencies.SystemVolumeMonitor(readVolume: { volume })
        XCTAssertEqual(monitor.percent, 80)

        volume = 1
        XCTAssertEqual(monitor.percent, 100)
        volume = 0
        XCTAssertEqual(monitor.percent, 0)
    }

    @MainActor
    func testDelayedNotificationsUseTheLatestPercentageAndSkipRedundantRedraws() async {
        var volume: Float = 0.2
        let monitor = MainViewDependencies.SystemVolumeMonitor(readVolume: { volume })
        XCTAssertEqual(monitor.percent, 20)
        var rendered: [Int?] = []
        monitor.onChange = { [weak monitor] in rendered.append(monitor?.percent) }

        volume = 0.65
        monitor.volumeDidChange()
        monitor.volumeDidChange()
        volume = 0.651
        monitor.volumeDidChange()
        XCTAssertEqual(rendered, [65])

        // A route or foreground redraw got there before its notification.
        volume = 0.8
        XCTAssertEqual(monitor.percent, 80)
        monitor.volumeDidChange()
        volume = 0.2
        monitor.volumeDidChange()
        XCTAssertEqual(rendered, [65, 20])
    }
}
