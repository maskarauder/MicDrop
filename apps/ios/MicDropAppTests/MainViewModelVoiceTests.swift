import Foundation
import MicDropCore
import Network
import SwiftUI
import XCTest

@testable import MicDrop

/// Verifies `MainViewModel` voice hooks keep active pairing and busy saved-store operations
/// visible to Siri commands even after backgrounding clears `PairingConnectIntent`.
@MainActor
final class MainViewModelVoiceTests: XCTestCase {
    func testBackgroundedPairingStaysPendingForVoiceStopAndConnect() {
        let playback = FakePlaybackController()
        let saved = FakeSavedConnectionStore(
            view: SavedConnectionView(
                message: "Waiting for approval…",
                available: false,
                present: true,
                working: true,
                pairing: true),
            record: nil)
        let model = makeModel(playback: playback, saved: saved)

        // Foreground, then backgrounding clears `pairingIntent` while `savedView.pairing` stays true.
        model.scenePhaseChanged(.active)
        model.scenePhaseChanged(.background)

        XCTAssertTrue(model.isConnectPending)

        let stopPlan = VoiceCommandPlanner.plan(
            .stop,
            state: VoiceCommandState(hasSavedConnection: false, busyConnecting: model.isConnectPending))
        XCTAssertEqual(stopPlan.effect, .stop)

        let connectPlan = VoiceCommandPlanner.plan(
            .connect,
            state: VoiceCommandState(hasSavedConnection: false, busyConnecting: model.isConnectPending))
        XCTAssertNil(connectPlan.effect)
        XCTAssertTrue(connectPlan.outcome.performed)
        XCTAssertEqual(connectPlan.outcome.message, "MicDrop is already connecting.")

        model.scenePhaseChanged(.active)
        XCTAssertEqual(model.connectSavedForVoice(), "MicDrop is already connecting.")
        XCTAssertTrue(model.invitationPrompt.isEmpty)
        XCTAssertEqual(playback.connectCount, 0)

        model.stopForVoice()
        XCTAssertEqual(saved.cancelPairingCount, 1)
    }

    func testConnectSavedForVoiceRejectsWhenSavedStoreIsWorking() {
        let playback = FakePlaybackController()
        let saved = FakeSavedConnectionStore(
            view: SavedConnectionView(
                message: "Forgetting saved connection…",
                available: false,
                present: true,
                working: true,
                pairing: false),
            record: nil)
        let model = makeModel(playback: playback, saved: saved)
        model.scenePhaseChanged(.active)

        XCTAssertEqual(model.connectSavedForVoice(), "MicDrop is busy. Try again in a moment.")
        XCTAssertTrue(model.invitationPrompt.isEmpty)
        XCTAssertEqual(playback.connectCount, 0)
    }

    private func makeModel(
        playback: FakePlaybackController,
        saved: FakeSavedConnectionStore
    ) -> MainViewModel {
        let discovery = LanDiscovery(
            makeBrowser: { FakeBonjourBrowser() },
            resolver: FakeBonjourResolver(),
            scheduler: FakeBonjourScheduler())
        let dependencies = MainViewDependencies(
            playback: playback,
            microphone: FakeMicrophoneController(),
            saved: saved,
            settings: FakeAudioSettingsStore(),
            outputs: FakeOutputRoutes(),
            inputs: FakeMicrophoneRoutes(),
            tools: FakeLocalAudioTools(),
            permissions: FakePermissionGateway(),
            volume: FakeVolumeReader(),
            discovery: discovery,
            clearPausedPlayback: {},
            storedStreamReport: { nil },
            latestCrashReport: { Strings.crashRecordUnavailable },
            copyToPasteboard: { _ in },
            setIdleTimerDisabled: { _ in },
            deviceLabel: { "iPhone" },
            revision: "test",
            versionName: "0.1.7",
            recoveryWindowMs: { ConnectionPreferences()[.recovery] },
            subscribeAudioEvents: { _ in ObservationToken {} },
            phoneControlOptIn: FakePhoneControlOptInStore())
        return MainViewModel(dependencies: dependencies)
    }
}

@MainActor
private final class FakePlaybackController: PlaybackSessionControlling {
    var view = SessionView()
    var connectCount = 0

    func observe(_ observer: @escaping (SessionView) -> Void) -> ObservationToken {
        observer(view)
        return ObservationToken {}
    }

    func connect(
        text: String, fastRecovery: Bool, baseline: OutputSnapshot?, reconnect: Bool,
        outputEnabled: Bool, outputSelection: OutputSelection
    ) throws {
        connectCount += 1
    }

    func pause() {}
    func stop() {}
    func setOutputEnabled(_ enabled: Bool) {}
    func setOutputSelection(_ selection: OutputSelection) -> Bool { true }
}

@MainActor
private final class FakeMicrophoneController: MicrophoneSessionControlling {
    var view = MicrophoneView()

    func observe(_ observer: @escaping (MicrophoneView) -> Void) -> ObservationToken {
        observer(view)
        return ObservationToken {}
    }

    func connect(
        text: String, mode: StreamMode, input: MicrophoneSelection, outputEnabled: Bool,
        fastRecovery: Bool, outputSelection: OutputSelection
    ) throws {}

    func resume() {}
    func stop() {}
    func setMuted(_ muted: Bool) {}
    func setOutputEnabled(_ enabled: Bool) {}
    func setOutputSelection(_ selection: OutputSelection) -> Bool { true }
    func inputActionToken() -> String? { nil }
    func switchInput(_ selection: MicrophoneSelection, expectedToken: String) -> Bool { true }
}

@MainActor
private final class FakeSavedConnectionStore: SavedConnectionStoring {
    var view: SavedConnectionView
    private let record: String?
    var cancelPairingCount = 0

    init(view: SavedConnectionView, record: String?) {
        self.view = view
        self.record = record
    }

    func observe(_ observer: @escaping (SavedConnectionView) -> Void) -> ObservationToken {
        observer(view)
        return ObservationToken {}
    }

    func connection() -> String? { view.working ? nil : record }
    func pair(_ text: String, label: String) throws -> Int64? { nil }
    func cancelPairing() { cancelPairingCount += 1 }
    func forget() {}
    func updateAddress(host: String, port: Int) throws {}
}

@MainActor
private final class FakeAudioSettingsStore: AudioSettingsStore {
    private var preferences = AudioPreferences()
    let selectionGeneration: UInt64 = 0

    func load() -> AudioPreferences { preferences }

    @discardableResult
    func update(_ change: (AudioPreferences) -> AudioPreferences) -> AudioPreferences {
        preferences = change(preferences)
        return preferences
    }

    func restoredOutputSelection() -> OutputSelection { OutputSelection() }
    func restoredMicrophoneSelection() -> MicrophoneSelection { MicrophoneSelection() }

    @discardableResult
    func rememberOutput(_ selection: OutputSelection) -> AudioPreferences { preferences }

    @discardableResult
    func rememberInput(_ selection: MicrophoneSelection) -> AudioPreferences { preferences }
}

@MainActor
private final class FakeOutputRoutes: OutputRouteProviding {
    func choices() throws -> [OutputChoice] {
        [OutputChoice(selection: OutputSelection(), title: OutputKind.default.label)]
    }

    func refresh(_ selection: OutputSelection) -> OutputSelection? { selection }
    func available(_ selection: OutputSelection) -> Bool { true }
}

@MainActor
private final class FakeMicrophoneRoutes: MicrophoneRouteProviding {
    func choices() throws -> [MicrophoneChoice] {
        [MicrophoneChoice(selection: MicrophoneSelection(), title: MicrophoneChoice.builtInTitle)]
    }

    func refresh(_ selection: MicrophoneSelection) -> MicrophoneSelection? { selection }
    func available(_ selection: MicrophoneSelection) -> Bool { true }
    var processingCapabilities: (echoCancellation: Bool, noiseReduction: Bool) { (true, true) }
}

@MainActor
private final class FakeLocalOutputProbe: LocalOutputProbing {
    func playClick() {}
    func close() {}
}

@MainActor
private final class FakeLocalAudioTools: LocalAudioTools {
    var isReleasing: Bool = false
    var onReleased: (() -> Void)?

    func acquire() -> Bool { true }
    func release() {}

    func startProbe(
        onSnapshot: @escaping (OutputSnapshot) -> Void,
        onEnded: @escaping (String) -> Void
    ) -> any LocalOutputProbing {
        FakeLocalOutputProbe()
    }
}

@MainActor
private final class FakePermissionGateway: PermissionGateway {
    var recordPermission: MicrophonePermissions.Status { .granted }
    func requestRecordPermission(_ completion: @escaping (Bool) -> Void) { completion(true) }
    var cameraAvailable: Bool { true }
    var cameraAuthorization: CameraAuthorization { .authorized }
    func requestCameraAccess(_ completion: @escaping (Bool) -> Void) { completion(true) }
    func openSettings() {}
}

@MainActor
private final class FakeVolumeReader: VolumeReading {
    let percent: Int? = 50
    var onChange: (() -> Void)?
}

private final class FakePhoneControlOptInStore: PhoneControlOptInStoring {
    private var allowed = false
    func allowWindows() -> Bool { allowed }
    func setAllowWindows(_ allow: Bool) throws { allowed = allow }
}

@MainActor
private final class FakeBonjourCancellable: BonjourCancellable {
    func cancel() {}
}

@MainActor
private final class FakeBonjourBrowser: BonjourBrowsing {
    var onState: (@MainActor (BonjourBrowseState) -> Void)?
    var onChanges: (@MainActor ([BonjourBrowseChange]) -> Void)?
    func start() {}
    func cancel() {}
}

@MainActor
private final class FakeBonjourResolver: BonjourResolving {
    func resolve(
        _ endpoint: NWEndpoint,
        completion: @escaping @MainActor (Result<BonjourResolvedAddress, Error>) -> Void
    ) -> BonjourCancellable {
        FakeBonjourCancellable()
    }
}

@MainActor
private final class FakeBonjourScheduler: BonjourScheduling {
    func schedule(afterMs: Int64, _ action: @escaping @MainActor () -> Void) -> BonjourCancellable {
        FakeBonjourCancellable()
    }
}
