// Port of `MainActivity`'s flows, lifecycle and observers (`MainActivity.kt`).
//
// The pure enable/visible/text rules live in `ControlsDeriver` (MicDropCore); this type owns the state they read,
// performs the two pre-derive side effects and runs every user flow. All work is on the main actor; every
// controller/store observer is invoked synchronously from the publishing call.

import Foundation
import MicDropCore
import Observation
import SwiftUI

@MainActor
@Observable
final class MainViewModel {
    // MARK: Published UI state

    /// Every text/enabled/visible value of the screen (`ControlsDeriver.derive`).
    private(set) var render = ControlsRender()
    /// The editable field contains only manual input. Never place the scan payload in it or its undo history.
    private(set) var invitationText = ""
    @ObservationIgnored private var scannedLink: String?
    @ObservationIgnored private var scanExpiryTask: Task<Void, Never>?
    @ObservationIgnored private var pendingScanExpiryNotice = false
    private(set) var scanPreview: ControlsInput.ScanPreview?
    /// Inline prompt shown below the invitation field when Connect needs a link (no failure toast).
    private(set) var invitationPrompt = ""
    /// `scanStatusView` (hidden when empty).
    private(set) var scanStatus = ""
    /// iOS-only `Open Settings` link under the scan status after a camera denial.
    private(set) var scanSettingsVisible = false
    /// Media output list dialog (non-nil = presented).
    var outputChoicesDialog: [OutputChoice]? = nil
    /// Microphone input list dialog (non-nil = presented).
    var inputChoicesDialog: [MicrophoneChoice]? = nil
    // SwiftUI may hide a dialog before dispatching its button action.
    private(set) var deviceDialogID: UInt64 = 0
    /// "Connect to saved Windows?" / "Pair with Windows first".
    private var discoveryPrompt: DiscoveryAlert?
    // SwiftUI may hide the prompt before dispatching its button action.
    private var discoveryHidden = false
    var discoveryAlert: DiscoveryAlert? { discoveryHidden ? nil : discoveryPrompt }
    /// Change computer address sheet (non-nil = presented).
    var addressForm: AddressForm? = nil
    var scannerPresented = false
    var noticesPresented = false
    /// Programmatic expand-and-scroll request (Android `expand(true)`).
    private(set) var sectionRequest: SectionRequest? = nil
    /// Incremented to move focus to the invitation field.
    private(set) var invitationFocusRequest: UInt64 = 0
    /// In-memory only. Keep the spoken label available for manual rereading after the initial focus.
    private(set) var approvalFocusRequest: String?
    @ObservationIgnored private var focusedApprovalIDs: Set<String> = []

    var approvalAccessibilityLabel: String? {
        guard render.cancelPairingVisible, let id = PairingClient.pendingRequestID(in: render.statusText) else {
            return nil
        }
        return PairingClient.pendingText(id.map(String.init).joined(separator: " "))
    }

    let toasts: ToastCenter
    /// **Advanced > Allow computer to change phone settings** (phone settings exchange v1, D046): saved at once and
    /// changeable at any time, also during a session (`MainActivity.kt:463-468`).
    let phoneControlOptIn: PhoneControlOptIn

    /// Discovered-host dialog state; the tapped host is re-validated on confirmation.
    struct DiscoveryAlert: Identifiable, Equatable {
        struct SavedChoice: Equatable {
            let replacesRemote: Bool
            let outputEnabled: Bool
            let microphoneEnabled: Bool
        }

        let id = UUID()
        let host: DiscoveredHost
        let choice: SavedChoice?

        init(host: DiscoveredHost, saved: ConnectionLink?, preferences: AudioPreferences) {
            // Keep the consent decision with the presented alert, never the remote credentials.
            self.host = host
            guard host.matches(saved) else {
                choice = nil
                return
            }
            choice = SavedChoice(
                replacesRemote: saved?.remote != nil, outputEnabled: preferences.outputEnabled,
                microphoneEnabled: preferences.microphoneEnabled)
        }

        var title: String { choice == nil ? Strings.discoveryPairTitle : Strings.discoveredConnectTitle }

        var message: String {
            guard let choice else { return Strings.discoveryPairFirst }
            return Strings.discoveredConnectMessage(
                host: host.host, port: host.port, replacesRemote: choice.replacesRemote)
        }
    }

    /// Keep the original endpoint and public computer hint, never the full saved link.
    struct AddressForm: Equatable {
        let original: LANEndpoint
        let computer: String
        var host: String { didSet { saveFailure = nil } }
        var port: String { didSet { saveFailure = nil } }
        // Distinguish a second failed attempt with identical text from a redraw of the first.
        var saveFailure: UUID?
        var saving = false

        mutating func failed() {
            saving = false
            saveFailure = UUID()
        }

        var endpoint: LANEndpoint? {
            guard let number = Int(ConnectionLink.trimmed(port)) else { return nil }
            return try? ConnectionLink.validateEndpoint(host: ConnectionLink.trimmed(host), port: number)
        }
    }

    /// `ConnectionFailure.describe` code of the iOS Local Network row.
    static let localNetworkMarker = "[LOCAL_NETWORK]"

    // MARK: Dependencies

    private let playback: any PlaybackSessionControlling
    private let microphone: any MicrophoneSessionControlling
    private let saved: any SavedConnectionStoring
    private let settings: any AudioSettingsStore
    private let outputs: any OutputRouteProviding
    private let inputs: any MicrophoneRouteProviding
    private let tools: any LocalAudioTools
    private let permissions: any PermissionGateway
    private let volume: any VolumeReading
    private let discovery: LanDiscovery
    private let clearPausedPlayback: () -> Void
    private let reportCopy: StreamReportCopies.Selection
    private let latestCrashReport: () async -> String
    private let copyToPasteboard: (String) -> Void
    private let setIdleTimerDisabled: (Bool) -> Void
    private let deviceLabel: () -> String
    private let revision: String
    private let versionName: String
    /// Read on every derive, so the Advanced summary follows each save (the Connection settings sheet, a Windows
    /// edit); the store keeps the saved value in memory.
    private let recoveryWindowMs: () -> Int

    // MARK: Model state (Android activity fields)

    @ObservationIgnored private var prefs = AudioPreferences()
    @ObservationIgnored private var sessionView = SessionView()
    @ObservationIgnored private var micView = MicrophoneView()
    @ObservationIgnored private var savedView = SavedConnectionView()
    /// A save started by a playing session can finish after that session fails. Retire only an
    /// already-ended failure from before the write, never a failure that arrived during it.
    @ObservationIgnored private var failureBeforeSave: String?
    @ObservationIgnored private var retiredFailure: String?
    /// A nil selection means the output was unresolved when we last showed this failure.
    @ObservationIgnored private var resumeOutputFailure: (id: String, selection: OutputSelection?)?
    /// A scan supersedes a previous failure, even if its observer publishes the same view again.
    @ObservationIgnored private var playbackFailureBeforeScan: String?
    @ObservationIgnored private var discoveryView = DiscoveryView()
    /// A discovered route is not the Reconnect target until the store confirms the write.
    @ObservationIgnored private var rediscoverOnRetry = false
    @ObservationIgnored private var restoredPause: ControlsInput.RestoredPause?
    /// Saved connection parsed when the discovery view was last rendered (row labels).
    @ObservationIgnored private var savedLink: ConnectionLink?
    /// Android `selectedOutput` / `rememberedOutput`: the model lives for the process, so one value
    /// covers both. iOS restores an explicit external pin across launches (`RememberedAudioDevices`); it
    /// stays unavailable and gated until the current route resolves that identity.
    @ObservationIgnored private var selectedOutput = OutputSelection()
    /// Android `selectedMicrophone` / `rememberedInput`; restored across launches like `selectedOutput`.
    @ObservationIgnored private var selectedMicrophone = MicrophoneSelection()
    /// `settings.selectionGeneration` whose saved selections the idle rows already show (Windows edits, D046).
    @ObservationIgnored private var adoptedSelectionGeneration: UInt64 = 0
    @ObservationIgnored private var idleMessage: String?
    /// When the main button would try a different destination, retain only the next UI step.
    @ObservationIgnored private var microphoneRetry: MicrophoneRetry?
    /// A failed pick or a live switch can show the same text as a failed Connect check.
    @ObservationIgnored private var routeBlockedConnect = false
    /// Only the output picker owns this warning. A microphone switch can fail with identical text.
    @ObservationIgnored private var liveOutputWarning: (message: String, owner: AnyObject, revision: UInt64)?
    /// A Windows output change does not retry a rejected microphone switch.
    @ObservationIgnored private var liveInputWarning: String?
    /// The last failure shown needs the iOS `Open Settings` link (denied permission).
    @ObservationIgnored private var failureNeedsSettings = false
    /// Keep only the validation message and toast ID, never the submitted link.
    @ObservationIgnored private var pasteWarning: (message: String, noticeID: UInt64?)?
    @ObservationIgnored private var latestDiagnostics: String?
    /// Latest local output probe snapshot (the "local output baseline" of later reports).
    @ObservationIgnored private var localBaseline: OutputSnapshot?
    @ObservationIgnored private var pendingConnect = false
    @ObservationIgnored private var showingMicrophone = false
    @ObservationIgnored private var pendingMicrophone: PendingMicrophone?
    @ObservationIgnored private var pendingInputChoice: PendingInputChoice?
    @ObservationIgnored private var inputChoiceReady = false
    @ObservationIgnored private var pendingScan: QRScanResult?
    @ObservationIgnored private var pendingCamera: CameraRequest?
    private let pairingIntent = PairingConnectIntent()
    /// `scenePhase != .background`.
    @ObservationIgnored private var screenVisible = false
    /// `scenePhase == .active`.
    @ObservationIgnored private var screenResumed = false
    @ObservationIgnored private var probe: (any LocalOutputProbing)?
    @ObservationIgnored private var localGeneration: UInt64 = 0
    @ObservationIgnored private var localAudioHeld = false
    @ObservationIgnored private var crashReportBuilding = false
    @ObservationIgnored private var sectionSerial: UInt64 = 0
    /// Controller/store observation handles (`ObservationHandle` of each protocol) and the audio-event
    /// subscription; kept for the model's lifetime.
    @ObservationIgnored private var observationTokens: [AnyObject] = []

    private struct CameraRequest {
        let id = UUID()
        var answer: Bool?
    }

    private struct PendingMicrophone {
        let id = UUID()
        let text: String
        let mode: StreamMode
        let forVoice: Bool
        let rediscoverOnRetry: Bool
        var ready = false
    }

    private enum MicrophoneRetry {
        case rediscover, clearPasted

        var instruction: String {
            switch self {
            case .rediscover:
                return Strings.micRetryRediscover(section: Strings.connectionSetup, action: Strings.findWindows)
            case .clearPasted:
                return Strings.micRetryClearPasted(action: Strings.reconnect)
            }
        }
    }

    private struct PendingInputChoice {
        let token: String
        let selection: MicrophoneSelection
    }

    // MARK: Init (`onCreate`, `MainActivity.kt:250-284`)

    // Default arguments are evaluated outside the main actor, so the default ToastCenter is built here.
    init(dependencies: MainViewDependencies, toasts: ToastCenter? = nil) {
        playback = dependencies.playback
        microphone = dependencies.microphone
        saved = dependencies.saved
        settings = dependencies.settings
        outputs = dependencies.outputs
        inputs = dependencies.inputs
        tools = dependencies.tools
        permissions = dependencies.permissions
        volume = dependencies.volume
        discovery = dependencies.discovery
        clearPausedPlayback = dependencies.clearPausedPlayback
        reportCopy = StreamReportCopies.Selection(dependencies.streamCopies, saved: dependencies.storedStreamReport())
        latestCrashReport = dependencies.latestCrashReport
        copyToPasteboard = dependencies.copyToPasteboard
        setIdleTimerDisabled = dependencies.setIdleTimerDisabled
        deviceLabel = dependencies.deviceLabel
        revision = dependencies.revision
        versionName = dependencies.versionName
        recoveryWindowMs = dependencies.recoveryWindowMs
        self.toasts = toasts ?? ToastCenter()
        phoneControlOptIn = PhoneControlOptIn(store: dependencies.phoneControlOptIn)

        latestDiagnostics = reportCopy.text
        prefs = dependencies.settings.load()
        sessionView = dependencies.playback.view
        micView = dependencies.microphone.view
        savedView = dependencies.saved.view
        idleMessage = savedView.pairingFailure?.detail
        // Remembered devices are only candidates: `derive()` reports them unavailable, and Connect refuses them,
        // until the current route resolves the same identity. Nothing here starts audio or capture.
        var output = micView.ownsSession ? micView.session.outputSelection : sessionView.outputSelection
        if !output.explicit && !sessionView.retained && !micView.ownsSession {
            output = dependencies.settings.restoredOutputSelection()
        }
        selectedOutput = output
        selectedMicrophone = micView.ownsSession ? micView.input : dependencies.settings.restoredMicrophoneSelection()
        adoptedSelectionGeneration = dependencies.settings.selectionGeneration

        // Observers call back immediately with the current value; those first calls never toast
        // (they compare against the values captured above).
        let savedHandle: AnyObject = saved.observe { [weak self] in self?.savedChanged($0) }
        let playbackHandle: AnyObject = playback.observe { [weak self] in self?.playbackChanged($0) }
        let microphoneHandle: AnyObject = microphone.observe { [weak self] in self?.microphoneChanged($0) }
        observationTokens = [savedHandle, playbackHandle, microphoneHandle]
        volume.onChange = { [weak self] in self?.volumeChanged() }
        tools.onReleased = { [weak self] in self?.derive() }
        observationTokens.append(dependencies.subscribeAudioEvents { [weak self] event in self?.audioEvent(event) })
        derive()
    }

    // MARK: Lifecycle

    /// `onStart`/`onResume`/`onPause`/`onStop` mapping. Permission alerts make the scene `.inactive`, which
    /// must not cancel pending flows; their results are consumed on `.active` (Android `onPostResume`).
    func scenePhaseChanged(_ phase: ScenePhase) {
        let visible = phase != .background
        let resumed = phase == .active
        if visible && !screenVisible {
            screenVisible = true
            toasts.setVisible(true)
            // Failure baselines are the last observed views (updated while hidden too), so a failure that
            // happened in the background is never toasted on return (`MainActivity.kt:537`).
        }
        if !resumed && screenResumed {
            screenResumed = false
            stopLocalPlayback()
        }
        if !visible && screenVisible {
            screenVisible = false
            pairingIntent.cancel()
            clearDiscovery()
            toasts.setVisible(false)
            pendingMicrophone = nil
            pendingInputChoice = nil
            inputChoiceReady = false
            pendingCamera = nil
            pendingScan = nil
            if scanPreview != nil { resetScan() }
            if !invitationText.isEmpty {
                invitationText = ""
                clearPasteWarning()
                // Backgrounding clears private pasted links; never tell someone to clear an empty field.
                if microphoneRetry == .clearPasted {
                    microphoneRetry = nil
                    idleMessage = MicrophonePermissions.deniedText
                    failureNeedsSettings = true
                }
            }
            invitationPrompt = ""
            derive()
        }
        if resumed && !screenResumed {
            screenResumed = true
            // Returning from Settings never starts a scan. Retire only the old denial.
            if scanSettingsVisible, permissions.cameraAuthorization == .authorized {
                scanSettingsVisible = false
                if scanStatus == Strings.scanCameraDenied { scanStatus = "" }
            }
            refreshScannedCode()
            derive()
            consumeCameraPermission()
            consumeInputChoice()
            consumeScanResult()
            consumeMicrophonePermission()
            consumeApprovedPairing()
            announceScanExpiryIfNeeded()
        }
    }

    // MARK: Action bar

    /// `connectSelected` (`MainActivity.kt:674-690`).
    func connectTapped() {
        guard screenResumed, render.connectEnabled else { return }
        if micView.canResume {
            microphone.resume()
            derive()
            return
        }
        if scanPreview != nil {
            // Recheck before taking the private link, even if the scheduled wake was delayed.
            refreshScannedCode()
            if let scannedLink { connect(scannedLink, reconnect: false) }
            return
        }
        let entered = ConnectionLink.trimmed(invitationText)
        if !entered.isEmpty {
            connect(entered, reconnect: false)
            return
        }
        if let text = saved.connection() {
            connect(text, reconnect: true)
            return
        }
        expand(.connection)
        invitationPrompt = Strings.invitationRequired
        focusInvitation()
        derive()
    }

    /// `stopPlayback` (`MainActivity.kt:1110-1118`).
    func stopTapped() {
        guard render.stopEnabled else { return }
        stopPlayback()
    }

    /// `playback.pause()`; "Keep paused" while INTERRUPTED.
    func pauseTapped() {
        guard render.pauseEnabled, !micView.ownsSession else { return }
        playback.pause()
        derive()
    }

    // MARK: Voice command hooks

    /// Whether the main scene is active in the foreground.
    var isScreenResumed: Bool { screenResumed }

    /// Stop clears the probe before its audio permit is released on the completion callback.
    var localOutputTest: VoiceCommandState.LocalOutputTest {
        if probe != nil { return .running }
        return tools.isReleasing ? .stopping : .idle
    }

    /// Whether a connect, microphone permission request, or pairing approval is in flight.
    var isConnectPending: Bool {
        // Cancel clears the auto-connect intent before the store finishes settling the pairing.
        pendingConnect || pendingMicrophone != nil || pairingIntent.pending || savedView.pairing
    }

    /// Starts a foreground connection to the saved computer, returning a failure description if rejected immediately.
    func connectSavedForVoice() -> String? {
        guard screenResumed else {
            return L10n.string("voice.open_to_finish_connecting", fallback: "Open MicDrop to finish connecting.")
        }
        if micView.canResume {
            microphone.resume()
            derive()
            return nil
        }
        guard let text = saved.connection() else {
            expand(.connection)
            invitationPrompt = Strings.invitationRequired
            focusInvitation()
            derive()
            return L10n.string(
                "voice.no_paired_computer",
                fallback: "No paired computer is saved yet. Open MicDrop and pair with your computer first.")
        }
        idleMessage = nil
        connect(text, reconnect: true, forVoice: true)
        // Only speak the failure. The full card can include the network and destination.
        return idleMessage.map {
            ControlsDeriver.idleStatus(
                $0, reconnectOffered: render.connectEnabled && render.connectLabel == Strings.reconnect)
        }
    }

    /// Stops any active or paused session and cancels pending setup flows.
    func stopForVoice() {
        stopPlayback()
    }

    // MARK: Connection setup section

    /// Every text change re-derives (`MainActivity.kt:375-381`); truncated to 4096 characters.
    func invitationChanged(_ text: String) {
        let limited =
            text.count > ConnectionLink.maxLinkLength ? String(text.prefix(ConnectionLink.maxLinkLength)) : text
        if limited != invitationText {
            if microphoneRetry == .clearPasted && ConnectionLink.trimmed(limited).isEmpty {
                // Once cleared, the ordinary Reconnect advice applies again.
                microphoneRetry = nil
                idleMessage = MicrophonePermissions.deniedText
                failureNeedsSettings = true
            } else {
                clearMicrophoneRetry()
            }
            resetScan()
            clearPasteWarning()
            invitationText = limited
            if !invitationPrompt.isEmpty, !ConnectionLink.trimmed(limited).isEmpty {
                invitationPrompt = ""
            }
        }
        derive()
    }

    func clearScannedInvitation() {
        resetScan()
        derive()
    }

    /// The task never captures a scan or its private link. A cancelled wake cannot clear a replacement.
    func refreshScannedCode(now: TimeInterval = Date().timeIntervalSince1970) {
        guard scanPreview?.endpoint != nil else { return }
        scanExpiryTask?.cancel()
        guard let delay = scanPreview?.refresh(now: now) else {
            scanExpiryTask = nil
            // A scan can arrive expired, or expire after VoiceOver has already said
            // to tap Connect. A delayed wake must not displace a newer notice.
            let justScanned = scannedLink == nil
            scannedLink = nil
            scanStatus = Strings.scanExpired
            derive()
            if justScanned || toasts.current?.text == Strings.scanComplete { toasts.cancel() }
            pendingScanExpiryNotice = toasts.current == nil
            announceScanExpiryIfNeeded()
            return
        }
        scanExpiryTask = Task { @MainActor [weak self] in
            try? await Task.sleep(for: .seconds(delay))
            guard !Task.isCancelled else { return }
            self?.refreshScannedCode()
        }
    }

    // A system alert can cover an inactive scene. Defer only the notice, never the expiry itself.
    private func announceScanExpiryIfNeeded() {
        guard screenResumed, pendingScanExpiryNotice else { return }
        pendingScanExpiryNotice = false
        guard toasts.current == nil else { return }
        toasts.show(Strings.scanExpired, length: .long)
    }

    private func resetScan() {
        scanExpiryTask?.cancel()
        scanExpiryTask = nil
        pendingScanExpiryNotice = false
        if scanPreview != nil, let text = toasts.current?.text,
            text == Strings.scanComplete || text == Strings.scanInvalidTitle || text == Strings.scanExpired
        {
            toasts.cancel()
        }
        scannedLink = nil
        scanPreview = nil
        playbackFailureBeforeScan = nil
        scanStatus = ""
        scanSettingsVisible = false
        pendingCamera = nil
    }

    /// `scanPairing` (`MainActivity.kt:607-628`).
    func scanTapped() {
        guard screenResumed, render.scanEnabled, !scannerPresented, pendingCamera == nil else { return }
        resetScan()
        clearDiscovery()
        guard permissions.cameraAvailable else {
            scanStatus = Strings.scanCameraUnavailable
            showConnectionNotice(Strings.scanCameraUnavailable)
            derive()
            return
        }
        switch permissions.cameraAuthorization {
        case .authorized:
            presentScanner()
        case .notDetermined:
            let request = CameraRequest()
            pendingCamera = request
            permissions.requestCameraAccess { [weak self, id = request.id] granted in
                // A cancelled request can finish after a new scan has already started.
                guard let self, self.pendingCamera?.id == id, self.pendingCamera?.answer == nil else { return }
                self.pendingCamera?.answer = granted
                self.consumeCameraPermission()
            }
        case .denied:
            cameraDenied()
        }
        derive()
    }

    /// A permission prompt can make the scene inactive. Wait for its return before
    /// showing either the scanner or the Settings hint. Backgrounding cancels both.
    private func consumeCameraPermission() {
        guard screenResumed, let granted = pendingCamera?.answer else { return }
        pendingCamera = nil
        guard render.scanEnabled, !scannerPresented else { return }
        if granted {
            presentScanner()
        } else {
            cameraDenied()
        }
    }

    /// The scanner screen finished; the result is consumed after the cover is dismissed.
    func scannerFinished(_ result: QRScanResult) {
        pendingScan = screenVisible ? result : nil
        scannerPresented = false
    }

    /// `.fullScreenCover(onDismiss:)`.
    func scannerDismissed() {
        consumeScanResult()
    }

    /// `Find Windows on LAN` / `Stop searching` (`MainActivity.kt:352-354`).
    func findTapped() {
        guard render.discoveryEnabled else { return }
        if discoveryView.searching {
            discovery.stop()
        } else {
            clearMicrophoneRetry()
            discovery.start { [weak self] view in self?.renderDiscovery(view) }
        }
    }

    /// `selectDiscoveredHost` (`MainActivity.kt:1026-1056`).
    func discoveredHostTapped(_ host: DiscoveredHost) {
        guard screenResumed, render.discoveryEnabled, discoveryView.hosts.contains(host) else { return }
        let current = saved.connection().flatMap { try? ConnectionLink.parse($0) }
        discoveryPrompt = DiscoveryAlert(host: host, saved: current, preferences: prefs)
        discoveryHidden = false
    }

    func hideDiscoveryAlert(_ alert: DiscoveryAlert) {
        if discoveryPrompt == alert { discoveryHidden = true }
    }

    func cancelDiscoveryAlert(_ alert: DiscoveryAlert) {
        if discoveryPrompt == alert { discoveryPrompt = nil }
    }

    private func takeDiscoveryAlert(_ alert: DiscoveryAlert) -> Bool {
        guard discoveryPrompt == alert else { return false }
        discoveryPrompt = nil
        return screenResumed && render.discoveryEnabled && discoveryView.hosts.contains(alert.host)
    }

    /// SwiftUI can dismiss the alert before this action runs. Check the choice the user actually saw.
    func confirmDiscoveredConnect(_ alert: DiscoveryAlert) {
        guard takeDiscoveryAlert(alert), let choice = alert.choice else { return }
        let host = alert.host
        guard let current = saved.connection().flatMap({ try? ConnectionLink.parse($0) }),
            host.matches(current),
            let found = try? host.connection(for: current), let record = try? found.pairedRecord()
        else {
            showConnectionFailure(Strings.discoveryPairFirst)
            return
        }
        guard choice.replacesRemote == (current.remote != nil) else {
            showConnectionFailure(Strings.discoveredRouteChanged)
            return
        }
        // A shortcut can change the next connection while the alert is open. Silent and
        // audible playback share the same StreamMode, so check both switches.
        let latest = settings.load()
        guard choice.outputEnabled == latest.outputEnabled, choice.microphoneEnabled == latest.microphoneEnabled else {
            showConnectionFailure(Strings.audioSettingsChanged)
            return
        }
        connect(record, reconnect: true, rediscoverOnRetry: current.remote != nil || current.endpoint != found.endpoint)
    }

    /// "Paste invitation" in "Pair with Windows first".
    func pasteFromDiscoveryDialog(_ alert: DiscoveryAlert) {
        guard takeDiscoveryAlert(alert), alert.choice == nil else { return }
        clearDiscovery()
        focusInvitation()
    }

    /// "Scan pairing QR" in "Pair with Windows first".
    func scanFromDiscoveryDialog(_ alert: DiscoveryAlert) {
        guard takeDiscoveryAlert(alert), alert.choice == nil else { return }
        scanTapped()
    }

    /// `Cancel pairing` (`MainActivity.kt:383`).
    func cancelPairingTapped() {
        pairingIntent.cancel()
        saved.cancelPairing()
        derive()
    }

    /// `Change Windows address` (`MainActivity.kt:1058-1066`): prefill from the saved v3 record.
    func changeAddressTapped() {
        guard render.addressEnabled,
            let text = saved.connection(),
            let link = try? ConnectionLink.parse(text),
            link.version == .paired
        else { return }
        addressForm = AddressForm(
            original: link.endpoint, computer: link.pinHex,
            host: link.endpoint.host.description, port: String(link.endpoint.port))
    }

    private func stillEditing(_ form: AddressForm) -> Bool {
        guard let text = saved.connection(), let current = try? ConnectionLink.parse(text) else { return false }
        return current.version == .paired && current.pinHex == form.computer && current.endpoint == form.original
    }

    /// A cancelled, invalid or stale edit must leave paused playback and its ticket alone.
    func saveAddress() {
        guard let form = addressForm, !form.saving, screenResumed, render.addressEnabled, let endpoint = form.endpoint
        else { return }
        guard stillEditing(form) else {
            addressForm = nil
            showConnectionNotice(Strings.savedComputerChangedAddress)
            return
        }
        guard endpoint != form.original else {
            addressForm = nil
            return
        }
        addressForm?.saveFailure = nil
        addressForm?.saving = true
        do {
            try saved.updateAddress(host: endpoint.host.description, port: Int(endpoint.port))
        } catch {
            addressForm?.failed()
            return
        }
        // A real submission publishes working synchronously. Cancel the old ticket now,
        // never in a later observer that could belong to another session.
        guard savedView.working, addressForm?.saving == true else {
            addressForm?.failed()
            return
        }
        if sessionView.phase == .paused { playback.stop() }
        clearPausedPlayback()
        derive()
    }

    /// `Forget saved connection` (`MainActivity.kt:385-390`).
    func forgetTapped() {
        guard render.forgetEnabled else { return }
        pairingIntent.cancel()
        if sessionView.phase == .paused { playback.stop() }
        clearPausedPlayback()
        resetScan()
        clearDiscovery()
        saved.forget()
        derive()
    }

    // MARK: Audio output section

    /// `changeOutput` (`MainActivity.kt:1132-1140`); a disabled toggle snaps back.
    func changeOutput(_ enabled: Bool) {
        guard render.outputToggleEnabled else {
            derive()
            return
        }
        if micView.ownsSession {
            microphone.setOutputEnabled(enabled)
        } else if sessionView.retained {
            playback.setOutputEnabled(enabled)
        } else {
            settings.update { previous in
                var next = previous
                next.outputEnabled = enabled
                return next
            }
        }
        derive()
    }

    /// `selectOutput` (`MainActivity.kt:794-808`).
    func outputDeviceTapped() {
        guard screenResumed, render.outputDeviceEnabled else { return }
        retireDeviceDialog()
        let choices = try? outputs.choices()
        if micView.ownsSession && microphone.expirePauseIfNeeded() { return }
        guard let choices else {
            showConnectionFailure(Strings.outputChangeUnavailable, outputPicker: true)
            return
        }
        outputChoicesDialog = choices
    }

    /// A media output was picked from the list.
    func chooseOutput(_ choice: OutputChoice, from dialog: UInt64? = nil) {
        guard dialog == nil || dialog == deviceDialogID else { return }
        retireDeviceDialog()
        guard screenResumed, render.outputDeviceEnabled else { return }
        applyOutputChoice(choice.selection)
    }

    /// `changeOutputFromStatus` (`MainActivity.kt:882-893`).
    func statusOutputActionTapped() {
        guard screenResumed, screenVisible, render.outputActionEnabled, render.outputDeviceEnabled else {
            derive()
            return
        }
        if ControlsDeriver.canUsePhoneSpeaker(session: sessionView, mic: micView) {
            applyOutputChoice(OutputSelection.fallbackSpeaker())
        } else if ControlsDeriver.canFollowSystemOutput(session: sessionView, mic: micView) {
            applyOutputChoice(OutputSelection())
        }
    }

    // MARK: Microphone section

    /// `changeMicrophone` (`MainActivity.kt:1142-1147`); a disabled toggle snaps back.
    func changeMicrophone(_ enabled: Bool) {
        guard render.micToggleEnabled else {
            derive()
            return
        }
        if micView.ownsSession {
            microphone.setMuted(!enabled)
        } else {
            settings.update { previous in
                var next = previous
                next.microphoneEnabled = enabled
                return next
            }
        }
        derive()
    }

    /// `selectMicrophone` (`MainActivity.kt:729-744`).
    func microphoneInputTapped() {
        guard screenResumed, render.inputButtonEnabled else { return }
        let retained = micView.ownsSession
        let token = retained ? microphone.inputActionToken() : nil
        guard !retained || token != nil else { return }
        do {
            retireDeviceDialog()
            let choices = try inputs.choices()
            if let token, microphone.inputActionToken() != token { return }
            inputChoicesDialog = choices
        } catch {
            showConnectionFailure(Strings.listInputsFailed, inputToken: token)
        }
    }

    /// An input was picked from the list (`chooseMicrophone`, `MainActivity.kt:746-764`).
    func chooseMicrophone(_ choice: MicrophoneChoice, from dialog: UInt64? = nil) {
        guard dialog == nil || dialog == deviceDialogID else { return }
        retireDeviceDialog()
        chooseMicrophone(selection: choice.selection)
    }

    // An old button must not act on idle preferences, a new worker, or another menu.
    private func retireDeviceDialog() {
        outputChoicesDialog = nil
        inputChoicesDialog = nil
        deviceDialogID &+= 1
    }

    private func retireDeviceDialogIfNeeded(from old: SessionView, to new: SessionView) {
        if old.retained != new.retained || new.phase == .connecting || new.phase == .stopping {
            retireDeviceDialog()
        }
    }

    /// `LE Audio stereo playback` (`MainActivity.kt:447-454`); never visible on iOS (no LE input).
    func setLEStereo(_ checked: Bool) {
        guard render.inputButtonEnabled, selectedMicrophone.kind == .le else {
            derive()
            return
        }
        settings.update { previous in
            var next = previous
            next.leStereo = checked
            return next
        }
        chooseMicrophone(selection: selectedMicrophone)
    }

    /// `Reduce microphone echo` (`MainActivity.kt:434-439`): persisted only while enabled.
    func setEchoCancellation(_ enabled: Bool) {
        if render.echoEnabled {
            settings.update { previous in
                var next = previous
                next.echoCancellation = enabled
                return next
            }
        }
        derive()
    }

    /// `Reduce microphone background noise` (`MainActivity.kt:440-445`): persisted only while enabled.
    func setNoiseReduction(_ enabled: Bool) {
        if render.noiseEnabled {
            settings.update { previous in
                var next = previous
                next.noiseReduction = enabled
                return next
            }
        }
        derive()
    }

    // MARK: Advanced section (`MainActivity.kt:499-511`)

    /// `Faster recovery after audio interruptions` (`MainActivity.kt:451-456`).
    func setFastRecovery(_ enabled: Bool) {
        if render.fastRecoveryEnabled {
            settings.update { previous in
                var next = previous
                next.fastRecovery = enabled
                return next
            }
        }
        derive()
    }

    /// The Connection settings sheet closed (`ConnectionSettingsDialog.show(…) { updateControls() }`,
    /// `MainActivity.kt:506`): re-derive, so the Advanced summary shows the saved recovery window.
    func connectionSettingsDismissed() {
        derive()
    }

    // MARK: Diagnostics section (`MainActivity.kt:512-519`)

    /// `Copy last stream report` (`MainActivity.kt:469-475`).
    func copyReportTapped() {
        guard render.copyEnabled, let report = reportCopy.text else { return }
        copyToPasteboard(report)
        toasts.show(Strings.diagnosticsCopied, length: .short)
    }

    /// `Copy crash report` (`MainActivity.kt:476-491`): built off the main thread, button disabled meanwhile.
    func copyCrashReportTapped() {
        guard !crashReportBuilding else { return }
        crashReportBuilding = true
        derive()
        let build = latestCrashReport
        Task { @MainActor [weak self] in
            let report = await build()
            guard let self else { return }
            self.crashReportBuilding = false
            self.copyToPasteboard(report)
            self.derive()
            self.toasts.show(Strings.crashDiagnosticsCopied, length: .long)
        }
    }

    /// `startLocalOutput` (`MainActivity.kt:1175-1200`).
    func localOutputTestTapped() {
        guard screenResumed, render.localTestEnabled else { return }
        guard !sessionView.busy, !micView.ownsSession, pendingMicrophone == nil else { return }
        guard tools.acquire() else {
            if sessionView.phase == .paused {
                // Keep the media card and its resume ticket. A persistent error would outlive headset Play.
                showConnectionNotice(Strings.focusDenied)
            } else {
                showConnectionFailure(Strings.localOutputBusy, notice: Strings.focusDenied)
            }
            return
        }
        if sessionView.phase == .paused { playback.stop() }
        localAudioHeld = true
        localGeneration &+= 1
        let generation = localGeneration
        localBaseline = nil
        reportCopy.reset(localTest: true)
        latestDiagnostics = nil
        setIdleTimerDisabled(true)
        idleMessage = nil
        probe = tools.startProbe(
            onSnapshot: { [weak self] snapshot in
                guard let self, self.localGeneration == generation else { return }
                self.localBaseline = snapshot
                let report =
                    Strings.localOutputBaselineHeader(uptimeMs: snapshot.capturedUptimeMs) + "\n"
                    + Strings.localOutputInstructions + "\n" + snapshot.text()
                self.reportCopy.probe(report)
                self.derive()
            },
            onEnded: { [weak self] message in
                guard let self, self.localGeneration == generation else { return }
                self.stopPlayback()
                self.showConnectionFailure(message, notice: Strings.localOutputFailedNotice)
            })
        derive()
    }

    /// `Play click` (`MainActivity.kt:493`): one pending chirp.
    func playClickTapped() {
        guard render.clickEnabled else { return }
        probe?.playClick()
    }

    /// `Open-source notices`.
    func noticesTapped() {
        noticesPresented = true
    }

    /// iOS-only `Open Settings` link (status card, scan status, discovery status).
    func openSettingsTapped() {
        permissions.openSettings()
    }

    // MARK: Observers

    /// Either observer can deliver the first ready snapshot. Only read a loaded pairing.
    /// An expired legacy link can synchronously publish another saved view from connection().
    private func refreshRestoredPause() {
        restoredPause = playback.restoredPauseStatus {
            guard !savedView.working, savedView.available, savedView.paired else { return nil }
            return saved.connection()
        }
    }

    /// Saved store observer (`MainActivity.kt:95-103`).
    private func savedChanged(_ view: SavedConnectionView) {
        if view.destinationCommitted { rediscoverOnRetry = false }
        // A second operation can replace the edit, even at the same computer and address.
        if view.destinationCommitted || (view.working && (savedView.working || addressForm?.saving != true)) {
            addressForm = nil
        }
        let newFailure = view.pairingFailure != nil && view.pairingFailure?.id != savedView.pairingFailure?.id
        if view.working && !savedView.working {
            let current = (micView.ownsSession || showingMicrophone) ? micView.session : sessionView
            failureBeforeSave = current.phase == .ended ? current.failureId : nil
        } else if savedView.working && !view.working {
            if view.destinationCommitted, let failureBeforeSave {
                retiredFailure = failureBeforeSave
            }
            failureBeforeSave = nil
        }
        idleMessage = view.idleMessage(after: savedView, current: idleMessage)
        if newFailure {
            failureNeedsSettings = false
            microphoneRetry = nil
        }
        savedView = view
        refreshRestoredPause()
        if view.available && !invitationPrompt.isEmpty { invitationPrompt = "" }
        derive()
        if let form = addressForm, form.saving, !view.working {
            if render.addressEnabled && stillEditing(form) {
                addressForm?.failed()
            } else {
                addressForm = nil
            }
        }
        consumeApprovedPairing()
        if newFailure { showConnectionNotice() }
    }

    /// An explicit Windows choice can look identical to an automatic return or the current route.
    private func retireOutputWarning(for owner: any OutputChoiceTracking, view: SessionView) {
        guard let warning = liveOutputWarning, warning.owner === owner else { return }
        guard view.phase == .ended || (view.retained && owner.outputChoiceRevision != warning.revision) else { return }
        liveOutputWarning = nil
        if idleMessage == warning.message { idleMessage = nil }
    }

    /// Playback observer (`MainActivity.kt:181-195`). Also runs after every Windows phone settings command
    /// (`PhoneControlBinding.changed` republishes), so the derive below refreshes the Advanced summary.
    private func playbackChanged(_ view: SessionView) {
        retireDeviceDialogIfNeeded(from: sessionView, to: view)
        retireOutputWarning(for: playback, view: view)
        let newFailure = view.failureId != nil && view.failureId != sessionView.failureId
        // Media Play bypasses Connect. Keep the draft during lookup, but let a real start or
        // preflight failure report its own status even when the user never edits the paste.
        if view.phase == .connecting || newFailure { clearPasteWarning() }
        sessionView = view
        pendingConnect = false
        refreshRestoredPause()
        if view.retained && !micView.ownsSession { selectedOutput = view.outputSelection }
        if view.busy && !micView.ownsSession { showingMicrophone = false }
        if probe == nil && !micView.ownsSession && !showingMicrophone {
            latestDiagnostics = view.diagnostics ?? latestDiagnostics
        }
        derive()
        if newFailure { showConnectionNotice() }
    }

    /// Microphone observer (`MainActivity.kt:197-213`); like the playback observer, it also follows each Windows
    /// phone settings command.
    private func microphoneChanged(_ view: MicrophoneView) {
        retireDeviceDialogIfNeeded(from: micView.session, to: view.session)
        retireOutputWarning(for: microphone, view: view.session)
        if view.session.phase == .ended, let warning = liveInputWarning {
            liveInputWarning = nil
            if idleMessage == warning { idleMessage = nil }
        }
        let wasBusy = micView.ownsSession
        let failure = view.session.failureId != nil && view.session.failureId != micView.session.failureId
        micView = view
        if view.ownsSession {
            selectedMicrophone = view.input
            selectedOutput = view.session.outputSelection
        }
        if (view.ownsSession || wasBusy || failure) && !sessionView.busy {
            showingMicrophone = true
            latestDiagnostics = view.session.diagnostics ?? latestDiagnostics
        }
        derive()
        if failure { showConnectionNotice() }
    }

    private func volumeChanged() {
        if screenVisible { derive() }
    }

    /// Audio-session fan-out: local tools stop on interruption and on `.oldDeviceUnavailable`; route changes refresh
    /// the rows while visible.
    private func audioEvent(_ event: MainViewAudioEvent) {
        switch event {
        case .interruptionBegan:
            stopLocalPlayback()
        case .routeChanged(let oldDeviceUnavailable):
            if oldDeviceUnavailable { stopLocalPlayback() }
            playback.refreshPausedOutput()
            if screenVisible { derive() }
        }
    }

    // MARK: Derive (`updateControls`, `MainActivity.kt:1239-1393`)

    /// Reloads preferences (also the saved recovery window of the Advanced summary, `AppConnectionSettings.load`),
    /// refreshes idle selections (side effects) and re-derives `render`.
    func derive() {
        prefs = settings.load()
        // Only guide a switch to listening after a denial. Both switches off is otherwise
        // a valid silent choice. Neither step should start a connection.
        if idleMessage == nil { microphoneRetry = nil }
        if let retry = microphoneRetry {
            if savedView.working || !savedView.available || micView.ownsSession || sessionView.busy {
                clearMicrophoneRetry()
            } else {
                let denied = prefs.microphoneEnabled && permissions.recordPermission != .granted
                let silent = !prefs.microphoneEnabled && !prefs.outputEnabled
                if denied {
                    idleMessage = L10n.format(
                        "device.mic_perm_denied_with_retry",
                        fallback: "%1$@ %2$@",
                        MicrophonePermissions.deniedGuidance, retry.instruction)
                } else if silent {
                    idleMessage = L10n.format(
                        "device.mic_perm_listening_with_retry",
                        fallback: "%1$@. %2$@",
                        MicrophonePermissions.listeningGuidance, retry.instruction)
                } else {
                    idleMessage = retry.instruction
                }
                failureNeedsSettings = denied
            }
        } else if showingMicrophoneGuidance {
            let hasTarget = savedView.available || !ConnectionLink.trimmed(invitationText).isEmpty
            // Clearing the last pasted link also removes the Connect action. A live input
            // change can still need Settings independently of that action.
            if permissions.recordPermission == .granted || (!hasTarget && !micView.ownsSession) {
                idleMessage = nil
                failureNeedsSettings = false
            } else if !micView.ownsSession && !prefs.microphoneEnabled {
                let needsOutput = !prefs.outputEnabled && !sessionView.retained && !savedView.working
                idleMessage = needsOutput ? MicrophonePermissions.listeningStep : nil
                failureNeedsSettings = false
            } else {
                idleMessage = MicrophonePermissions.deniedText
                failureNeedsSettings = true
            }
        }
        adoptWindowsSelectionsIfIdle()
        if !sessionView.retained && !micView.ownsSession, let refreshed = outputs.refresh(selectedOutput) {
            selectedOutput = refreshed
        }
        if !micView.ownsSession, let refreshed = inputs.refresh(selectedMicrophone) {
            selectedMicrophone = refreshed
        }
        let selection = micView.ownsSession ? micView.input : selectedMicrophone
        let outputAvailable = outputs.available(selectedOutput)
        let inputChoices = try? inputs.choices()
        let inputAvailable = inputs.available(selection)
        if routeBlockedConnect, idleMessage == Strings.outputReselect,
            !prefs.connectionMode.usesMediaOutput(selectedMicrophone)
                || (outputAvailable && !prefs.needsOutputSelection(selectedOutput))
        {
            idleMessage = nil
            routeBlockedConnect = false
        }
        if routeBlockedConnect,
            idleMessage == MicrophoneRouteProblem.unavailable.detail || idleMessage == Strings.microphoneReselect,
            !micView.ownsSession
        {
            // A hidden Bluetooth input counts as available for preflight. Only a visible,
            // matching port proves the selected microphone actually returned.
            let listed = inputChoices?.contains { $0.selection.sameDevice(selection) } == true
            if !prefs.microphoneEnabled || (listed && inputAvailable && !prefs.needsInputSelection(selection)) {
                idleMessage = nil
                routeBlockedConnect = false
            }
        }
        if idleMessage == nil {
            routeBlockedConnect = false
        }
        let current = (micView.ownsSession || showingMicrophone) ? micView.session : sessionView
        // A failed Resume belongs to the controller, not idleMessage. Require an observed
        // recovery or a different valid choice after this exact failure, never its first render.
        if current.phase == .ended, let id = current.failureId, id != retiredFailure,
            current.message == Strings.outputReselect, !sessionView.retained, !micView.ownsSession
        {
            let resolved = outputAvailable && !prefs.needsOutputSelection(selectedOutput)
            if let previous = resumeOutputFailure, previous.id == id, resolved, previous.selection != selectedOutput {
                retiredFailure = id
                resumeOutputFailure = nil
            } else {
                resumeOutputFailure = (id, resolved ? selectedOutput : nil)
            }
        } else {
            resumeOutputFailure = nil
        }
        // A paused session can still receive headset Play while the scan owns Connect.
        let playbackFailedAfterScan =
            scanPreview != nil && !showingMicrophone && !micView.ownsSession && current.phase == .ended
            && current.failureId != nil && current.failureId != playbackFailureBeforeScan
            && current.failureId != retiredFailure
        let localNetworkBlocked =
            !savedView.pairing && (idleMessage ?? current.message).contains(Self.localNetworkMarker)
        let capabilities = inputs.processingCapabilities
        // A replayed Stop can carry the previous stream's diagnostics while
        // the user is looking at the output test that replaced it.
        let report = reportCopy.selected
        let input = ControlsInput(
            prefs: prefs,
            session: sessionView,
            mic: micView,
            localProbeRunning: localOutputTest != .idle,
            pendingMicrophone: pendingMicrophone != nil,
            pendingInputChoice: pendingInputChoice != nil,
            pendingConnect: pendingConnect,
            pairingIntentPending: pairingIntent.pending,
            playbackAvailable: true,
            microphoneAvailable: true,
            saved: ControlsInput.SavedState(
                message: savedView.message, available: savedView.available,
                present: savedView.present, working: savedView.working,
                pairing: savedView.pairing, paired: savedView.paired),
            savedLink: savedLink,
            showingMicrophone: showingMicrophone,
            selectedOutput: selectedOutput,
            selectedMicrophone: selectedMicrophone,
            entered: ConnectionLink.trimmed(invitationText),
            scanPreview: scanPreview,
            latestDiagnostics: reportCopy.showSelected ? report.text : latestDiagnostics,
            includeSessionEndInDiagnostics: !reportCopy.showSelected,
            idleMessage: idleMessage,
            outputChoices: try? outputs.choices(),
            inputChoices: inputChoices,
            outputAvailable: outputAvailable,
            inputAvailable: inputAvailable,
            discovery: discoveryView,
            rediscoverOnRetry: rediscoverOnRetry,
            playbackFailedAfterScan: playbackFailedAfterScan,
            restoredPause: restoredPause,
            revision: revision,
            versionName: versionName,
            recoveryWindowMs: recoveryWindowMs(),
            volumePercent: volume.percent,
            echoCancellationSupported: capabilities.echoCancellation,
            noiseReductionSupported: capabilities.noiseReduction,
            settingsLinkSuggested: (idleMessage != nil && failureNeedsSettings) || localNetworkBlocked,
            crashReportBuilding: crashReportBuilding)
        var next = ControlsDeriver.derive(input)
        // The full failure and report still belong in Diagnostics. The idle card and its Settings
        // shortcut reflect the new destination or restored output, even if the old worker publishes again.
        if let retiredFailure, current.phase == .ended, current.failureId == retiredFailure, idleMessage == nil {
            next.openSettingsVisible = false
            if input.idle, !sessionView.retained, scanPreview == nil {
                next.statusTitle = Strings.statusReady
                next.statusTone = .ready
                next.statusText =
                    savedView.available ? ControlsDeriver.firstLine(savedView.message) : Strings.statusNotPaired
            }
        }
        next.copyEnabled = report.text != nil
        next.copyLabel = report.localTest ? Strings.copyLocalReport : Strings.copyDiagnostics
        // A withdrawn result cannot be confirmed if it later reappears. Stop and
        // timeout keep the current rows, so their prompts remain valid.
        if let discoveryPrompt, !next.discoveryEnabled || !discoveryView.hosts.contains(discoveryPrompt.host) {
            self.discoveryPrompt = nil
        }
        // The audio permit still blocks new starts, but the closed probe cannot play or stop again.
        if localOutputTest == .stopping {
            next.clickVisible = false
            next.clickEnabled = false
            next.stopEnabled = false
            next.statusText = Strings.statusProbeStopping
        }
        if next != render { render = next }

        // Enrollment polls repeat the same ID, sometimes with a retry notice in between.
        // Only a foreground Connect may move focus. Restored or cancelled attempts never do.
        if !pairingIntent.pending || !savedView.pairing { focusedApprovalIDs.removeAll() }
        if screenResumed, pairingIntent.pending, next.cancelPairingVisible,
            let id = PairingClient.pendingRequestID(in: next.statusText)
        {
            if approvalFocusRequest != id {
                approvalFocusRequest = focusedApprovalIDs.insert(id).inserted ? id : nil
            }
        } else if approvalFocusRequest != nil {
            approvalFocusRequest = nil
        }
    }

    /// Windows saved an input or output for the next connection during a session (phone settings exchange v1):
    /// once no session is retained and no setup is pending, adopt only the rows Windows changed.
    /// Restoring the other row from disk would lose a wired pin or temporary speaker.
    private func adoptWindowsSelectionsIfIdle() {
        let idle =
            !sessionView.retained && !micView.ownsSession && pendingMicrophone == nil && pendingInputChoice == nil
            && !pendingConnect && !pairingIntent.pending
        guard
            let adoption = Self.windowsSelectionAdoption(
                idle: idle, adopted: adoptedSelectionGeneration, settings: settings)
        else { return }
        adoptedSelectionGeneration = adoption.generation
        if let output = adoption.output { selectedOutput = output }
        if let microphone = adoption.microphone { selectedMicrophone = microphone }
    }

    /// The rule of `adoptWindowsSelectionsIfIdle` without the view model's state (simulator tests). Nil keeps the
    /// rows: something still uses them (`idle` false: a retained session, a microphone session, or a pending
    /// microphone setup, input choice, Connect or pairing), or Windows saved nothing since `adopted`. Otherwise the
    /// rows take the selections the next Connect restores and record `settings.selectionGeneration`.
    static func windowsSelectionAdoption(
        idle: Bool, adopted: UInt64, settings: any AudioSettingsStore
    ) -> WindowsSelectionAdoption? {
        idle ? settings.windowsSelections(since: adopted) : nil
    }

    // MARK: Connect flows

    /// `connect(text, reconnect)` (`MainActivity.kt:692-727`).
    func connect(_ text: String, reconnect: Bool, forVoice: Bool = false, rediscoverOnRetry: Bool = false) {
        pairingIntent.cancel()
        guard !connectBlocked else {
            derive()
            return
        }
        saved.dismissPairingFailure()
        invitationPrompt = ""
        clearDiscovery()
        resetScan()
        if PairingInvitation.isPairingLink(text) {
            pairWithWindows(text)
            return
        }
        let link: ConnectionLink
        do {
            link = try ConnectionLink.parse(text)
        } catch {
            showInvitationFailure(Strings.invalidInvitation)
            return
        }
        if link.isExpired() {
            showInvitationFailure(Strings.connectionLinkExpiredDetail, notice: Strings.connectionLinkExpired)
            return
        }
        prefs = settings.load()
        let mode = prefs.connectionMode
        if mode == .playback && sessionView.phase == .paused { playback.refreshPausedOutput() }
        if mode.hasPlayback && (!prefs.microphoneEnabled || !selectedMicrophone.kind.isBluetooth)
            && !checkOutputChoice()
        {
            return
        }
        if prefs.microphoneEnabled {
            requestMicrophone(
                PendingMicrophone(text: text, mode: mode, forVoice: forVoice, rediscoverOnRetry: rediscoverOnRetry))
            return
        }
        idleMessage = nil
        showingMicrophone = false
        pendingConnect = true
        self.rediscoverOnRetry = rediscoverOnRetry
        derive()
        invitationText = ""
        reportCopy.reset()
        latestDiagnostics = nil
        do {
            try playback.connect(
                text: text, fastRecovery: prefs.fastRecovery, baseline: localBaseline,
                reconnect: reconnect, outputEnabled: prefs.outputEnabled,
                outputSelection: selectedOutput)
        } catch {
            pendingConnect = false
            derive()
            showConnectionFailure(Strings.connectStartFailed)
            return
        }
        derive()
    }

    /// `connect` step 2 guard (`MainActivity.kt:694-697`).
    private var connectBlocked: Bool {
        sessionView.busy || micView.ownsSession || pendingMicrophone != nil || pendingConnect || savedView.working
    }

    /// `checkOutputChoice` (`MainActivity.kt:782-792`).
    private func checkOutputChoice(switchingTo input: PendingInputChoice? = nil) -> Bool {
        if let input, micView.input.isBluetooth {
            if selectedOutput.temporarySpeaker {
                showConnectionFailure(
                    Strings.tempSpeakerSwitchDetail,
                    notice: Strings.tempSpeakerSwitchNotice, inputToken: input.token, expandOutput: true)
                return false
            }
            // The current headset route cannot offer the speaker. For a saved speaker pin, let
            // switchInput check the new built-in microphone's route before closing the headset.
            if input.selection.kind == .builtIn, selectedOutput == .restored(.phone),
                micView.session.outputSelection == selectedOutput, !prefs.needsOutputSelection(selectedOutput)
            {
                return true
            }
        }
        let refreshed = outputs.refresh(selectedOutput)
        if !prefs.needsOutputSelection(selectedOutput), let refreshed {
            selectedOutput = refreshed
            return true
        }
        // Keep the immediate failure (including Siri's reply). Later route or mode changes
        // may resolve a Connect check, never a rejected switch during a live mic session.
        showConnectionFailure(
            Strings.outputReselect, routeBlocked: !micView.ownsSession, inputToken: input?.token, expandOutput: true)
        return false
    }

    /// `pairWithWindows` (`MainActivity.kt:956-973`).
    private func pairWithWindows(_ text: String) {
        guard !connectBlocked else { return }
        do {
            let invitation = try PairingInvitation.parse(text)
            if invitation.isExpired() {
                showInvitationFailure(Strings.pairingInvitationExpired, notice: Strings.connectionLinkExpired)
                return
            }
            if sessionView.phase == .paused { playback.stop() }
            clearPausedPlayback()
            let label = deviceLabel()
            pairingIntent.begin(try saved.pair(text, label: label))
            invitationText = ""
            derive()
        } catch {
            showInvitationFailure(Strings.pairingInvitationInvalid)
        }
    }

    private func showInvitationFailure(_ message: String, notice: String = Strings.defaultFailureNotice) {
        showConnectionFailure(message, notice: notice)
        pasteWarning = invitationText.isEmpty ? nil : (message, toasts.current?.id)
    }

    // The status and toast can be replaced separately. A playback failure
    // can even use exactly the same short notice as a rejected paste.
    private func clearPasteWarning() {
        guard let warning = pasteWarning else { return }
        pasteWarning = nil
        if idleMessage == warning.message { idleMessage = nil }
        if let id = warning.noticeID, toasts.current?.id == id { toasts.cancel() }
    }

    /// `consumeApprovedPairing` (`MainActivity.kt:975-990`).
    private func consumeApprovedPairing() {
        guard pairingIntent.pending else { return }
        prefs = settings.load()
        let ready =
            screenResumed && !sessionView.busy && !micView.ownsSession && !pendingConnect
            && pendingMicrophone == nil && pendingInputChoice == nil
        guard
            pairingIntent.take(
                successID: savedView.pairingSuccessID, working: savedView.working,
                available: savedView.available, visibleReady: ready)
        else {
            if !pairingIntent.pending { derive() }
            return
        }
        guard let text = saved.connection() else {
            derive()
            return
        }
        idleMessage = nil
        connect(text, reconnect: true)
    }

    /// `requestMicrophone` (`MainActivity.kt:895-918`).
    private func requestMicrophone(_ request: PendingMicrophone) {
        guard screenResumed else { return }
        guard (try? ConnectionLink.parse(request.text))?.version == .paired else {
            expand(.connection)
            showConnectionFailure(Strings.pairBeforeMicrophone)
            return
        }
        if prefs.needsInputSelection(selectedMicrophone) {
            expand(.microphone)
            showConnectionFailure(Strings.microphoneReselect, routeBlocked: true)
            return
        }
        idleMessage = nil
        showingMicrophone = true
        pendingMicrophone = request
        switch permissions.recordPermission {
        case .granted:
            microphonePermissionAnswered(true, id: request.id)
        case .undetermined:
            derive()
            permissions.requestRecordPermission { [weak self, id = request.id] granted in
                self?.microphonePermissionAnswered(granted, id: id)
            }
        case .denied:
            microphonePermissionAnswered(false, id: request.id)
        }
    }

    private func microphonePermissionAnswered(_ granted: Bool, id: UUID) {
        // A stopped request can finish while a new connection is waiting for its own answer.
        guard let request = pendingMicrophone, request.id == id else { return }
        guard granted else {
            pendingMicrophone = nil
            showMicrophonePermissionDenied(request)
            return
        }
        pendingMicrophone?.ready = true
        consumeMicrophonePermission()
    }

    /// `consumeMicrophonePermission` (`MainActivity.kt:923-954`); also run on `.active`.
    private func consumeMicrophonePermission() {
        guard let request = pendingMicrophone, request.ready else { return }
        let active = screenResumed && screenVisible
        guard active || request.forVoice else { return }
        // Check both a grant delivered while inactive and the later foreground handoff.
        // A voice command cannot silently adopt new audio directions after the prompt.
        if request.forVoice && !permissions.protectedDataAvailable {
            pendingMicrophone = nil
            showConnectionFailure(Strings.unlockIPhoneTryAgain)
            return
        }
        if request.forVoice && saved.connection() != request.text {
            pendingMicrophone = nil
            showConnectionFailure(Strings.savedComputerChangedConnection)
            return
        }
        let latest = settings.load()
        if request.forVoice && latest.connectionMode != request.mode {
            pendingMicrophone = nil
            showConnectionFailure(Strings.audioSettingsChanged)
            return
        }
        guard active else { return }
        pendingMicrophone = nil
        let text = request.text
        let mode = request.mode
        prefs = latest
        if sessionView.busy || micView.ownsSession || pendingConnect || savedView.working || !prefs.microphoneEnabled {
            derive()
            return
        }
        guard permissions.recordPermission == .granted else {
            showMicrophonePermissionDenied(request)
            return
        }
        if mode.hasPlayback && !selectedMicrophone.kind.isBluetooth && !checkOutputChoice() { return }
        guard let refreshed = inputs.refresh(selectedMicrophone) else {
            showConnectionFailure(MicrophoneRouteProblem.unavailable.detail, routeBlocked: true)
            return
        }
        selectedMicrophone = refreshed
        clearDiscovery()
        stopLocalPlayback()
        if sessionView.retained { playback.stop() }
        clearPausedPlayback()
        reportCopy.reset()
        latestDiagnostics = nil
        invitationText = ""
        rediscoverOnRetry = request.rediscoverOnRetry
        do {
            try microphone.connect(
                text: text, mode: mode, input: selectedMicrophone,
                outputEnabled: prefs.outputEnabled, fastRecovery: prefs.fastRecovery,
                outputSelection: selectedOutput)
        } catch let error as MicrophoneRouteError {
            showConnectionFailure(error.problem.detail, routeBlocked: error.problem == .unavailable)
            return
        } catch {
            showConnectionFailure(Strings.microphoneStartFailed)
            return
        }
        derive()
    }

    private var showingMicrophoneGuidance: Bool {
        (failureNeedsSettings && idleMessage == MicrophonePermissions.deniedText)
            || idleMessage == MicrophonePermissions.listeningStep
    }

    private func clearMicrophoneRetry() {
        guard microphoneRetry != nil else { return }
        microphoneRetry = nil
        idleMessage = nil
        failureNeedsSettings = false
    }

    private func showMicrophonePermissionDenied(_ request: PendingMicrophone? = nil) {
        var retry: MicrophoneRetry?
        let entered = ConnectionLink.trimmed(invitationText)
        if let request, request.text != entered {
            // A discovered address is only saved after a successful start. Siri always
            // targets the saved computer, even when the user has pasted a different link.
            if request.text != saved.connection() {
                retry = .rediscover
            } else if !entered.isEmpty {
                retry = .clearPasted
            }
        }
        let text =
            MicrophonePermissions.denial(kind: selectedMicrophone.kind, status: .denied)
            ?? MicrophonePermissions.deniedText
        showConnectionFailure(text, settingsLink: true, retry: retry)
    }

    // MARK: Output / input selection helpers

    /// Choosing a device neither grants microphone permission nor changes which computer Connect targets.
    private func clearDeviceWarning() {
        if microphoneRetry == nil && !showingMicrophoneGuidance { idleMessage = nil }
    }

    /// `applyOutputChoice` (`MainActivity.kt:855-866`).
    private func applyOutputChoice(_ choice: OutputSelection) {
        guard let selected = outputs.refresh(choice) else {
            if micView.ownsSession && microphone.expirePauseIfNeeded() { return }
            showConnectionFailure(Strings.outputReselect, outputPicker: true)
            return
        }
        let accepted: Bool
        if micView.ownsSession {
            accepted = microphone.setOutputSelection(selected)
            // The setter can synchronously expire a duplex pause. Keep the ending
            // published by microphoneChanged instead of reporting a picker failure.
            if !accepted && !micView.ownsSession { return }
        } else if sessionView.retained {
            accepted = playback.setOutputSelection(selected)
        } else {
            settings.rememberOutput(selected)
            accepted = true
        }
        if accepted {
            selectedOutput = selected
            clearDeviceWarning()
            derive()
        } else {
            showConnectionFailure(Strings.outputChangeUnavailable, outputPicker: true)
        }
    }

    /// `chooseMicrophone(selection)` (`MainActivity.kt:746-764`). On iOS the record permission is
    /// necessarily granted during a session, so a live change is consumed immediately.
    private func chooseMicrophone(selection: MicrophoneSelection) {
        guard screenResumed, render.inputButtonEnabled else { return }
        if !micView.ownsSession {
            // A menu can outlive a port. Keep the previous pin if an external input
            // disappeared. The built-in choice is always offered, even with an empty list.
            guard selection.kind == .builtIn || inputs.refresh(selection) != nil else {
                derive()
                toasts.show(Strings.inputChoiceUnavailable, length: .long)
                return
            }
            selectedMicrophone = selection
            settings.rememberInput(selection)
            clearDeviceWarning()
            derive()
            return
        }
        guard let token = microphone.inputActionToken() else {
            derive()
            return
        }
        pendingInputChoice = PendingInputChoice(token: token, selection: selection)
        idleMessage = nil
        inputChoiceReady = true
        consumeInputChoice()
    }

    /// `consumeInputChoice` (`MainActivity.kt:766-780`).
    private func consumeInputChoice() {
        guard inputChoiceReady, screenResumed, screenVisible, let pending = pendingInputChoice else { return }
        pendingInputChoice = nil
        inputChoiceReady = false
        guard microphone.inputActionToken() == pending.token else {
            derive()
            return
        }
        guard permissions.recordPermission == .granted else {
            showMicrophonePermissionDenied()
            return
        }
        guard let selected = inputs.refresh(pending.selection) else {
            showConnectionFailure(MicrophoneRouteProblem.unavailable.detail, inputToken: pending.token)
            return
        }
        if micView.mode.hasPlayback && !selected.kind.isBluetooth && !checkOutputChoice(switchingTo: pending) {
            return
        }
        guard microphone.switchInput(selected, expectedToken: pending.token) else {
            showConnectionFailure(Strings.inputChangeUnavailable, inputToken: pending.token)
            return
        }
        derive()
    }

    // MARK: Stop and local tools

    /// `stopPlayback` (`MainActivity.kt:1110-1118`).
    private func stopPlayback() {
        pairingIntent.cancel()
        if savedView.pairing { saved.cancelPairing() }
        pendingMicrophone = nil
        pendingInputChoice = nil
        inputChoiceReady = false
        if micView.ownsSession {
            microphone.stop()
        } else if sessionView.retained {
            playback.stop()
        } else {
            stopLocalPlayback()
        }
        derive()
    }

    /// `stopLocalPlayback` (`MainActivity.kt:1212-1220`): Stop, scene not active, interruption began,
    /// `.oldDeviceUnavailable`, and before a microphone session starts.
    private func stopLocalPlayback() {
        let hadLocal = probe != nil
        localGeneration &+= 1
        let running = probe
        probe = nil
        running?.close()
        releaseLocalAudio()
        setIdleTimerDisabled(false)
        if hadLocal { idleMessage = nil }
        derive()
    }

    private func releaseLocalAudio() {
        guard localAudioHeld else { return }
        localAudioHeld = false
        tools.release()
    }

    // MARK: Shared helpers

    /// `showConnectionFailure` (`MainActivity.kt:992-997`).
    private func showConnectionFailure(
        _ detail: String, notice: String = Strings.defaultFailureNotice,
        settingsLink: Bool = false, retry: MicrophoneRetry? = nil, outputPicker: Bool = false,
        routeBlocked: Bool = false, inputToken: String? = nil, expandOutput: Bool = false
    ) {
        // Even an unsuccessful port lookup can outlast the duplex pause.
        if let inputToken, microphone.inputActionToken() != inputToken { return }
        if expandOutput { expand(.output) }
        liveInputWarning = inputToken == nil ? nil : detail
        idleMessage = detail
        if outputPicker && (sessionView.retained || micView.ownsSession) {
            let owner: any OutputChoiceTracking = micView.ownsSession ? microphone : playback
            liveOutputWarning = (detail, owner, owner.outputChoiceRevision)
        } else {
            liveOutputWarning = nil
        }
        microphoneRetry = retry
        failureNeedsSettings = settingsLink
        routeBlockedConnect = routeBlocked
        derive()
        showConnectionNotice(notice)
    }

    /// `showConnectionNotice` (`MainActivity.kt:999-1003`): only while visible; replaces the current toast.
    private func showConnectionNotice(_ message: String = Strings.defaultFailureNotice) {
        guard screenVisible else { return }
        toasts.show(message, length: .short)
    }

    /// `clearDiscovery` (`MainActivity.kt:1021-1024`).
    private func clearDiscovery() {
        discovery.detach()
        renderDiscovery(DiscoveryView())
    }

    /// `renderDiscovery` (`MainActivity.kt:1005-1019`).
    func renderDiscovery(_ view: DiscoveryView) {
        discoveryView = view
        savedLink = view.hosts.isEmpty ? nil : saved.connection().flatMap { try? ConnectionLink.parse($0) }
        derive()
    }

    private func cameraDenied() {
        scanStatus = Strings.scanCameraDenied
        scanSettingsVisible = true
        derive()
    }

    private func presentScanner() {
        pendingScan = nil
        scannerPresented = true
    }

    /// `consumeScanResult` (`MainActivity.kt:630-656`). Scanning never connects, opens URLs, imports
    /// records, starts audio or replaces a pairing; Connect stays the explicit network action.
    private func consumeScanResult() {
        guard screenResumed, !scannerPresented, let result = pendingScan else { return }
        pendingScan = nil
        switch result {
        case .cancelled:
            return
        case .cameraUnavailable:
            scanStatus = Strings.scanCameraUnavailable
            showConnectionNotice(Strings.scanCameraUnavailable)
        case .decoded(let payload):
            clearMicrophoneRetry()
            // A rejected scan must not leave an older link ready to connect.
            resetScan()
            playbackFailureBeforeScan = sessionView.failureId
            invitationText = ""
            invitationPrompt = ""
            idleMessage = nil
            let text = ConnectionLink.trimmed(payload)
            do {
                let invitation = try PairingInvitation.parse(text)
                scanPreview = .ready(invitation.endpoint, expiresAt: invitation.expiresAt)
                refreshScannedCode()
                if scanPreview != .expired {
                    scannedLink = text
                    scanStatus = Strings.scanReady(
                        host: invitation.endpoint.host.description,
                        port: Int(invitation.endpoint.port))
                    showConnectionNotice(Strings.scanComplete)
                }
            } catch {
                scanPreview = .rejected
                scanStatus = Strings.scanInvalid
                showConnectionNotice(Strings.scanInvalidTitle)
            }
        }
        derive()
    }

    private func expand(_ section: SettingsSectionID) {
        sectionSerial &+= 1
        sectionRequest = SectionRequest(section: section, serial: sectionSerial)
    }

    private func focusInvitation() {
        invitationFocusRequest &+= 1
    }
}
