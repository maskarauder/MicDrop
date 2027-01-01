import Foundation

/// Pure port of `MainActivity.updateControls` + `renderStatus` (`MainActivity.kt:1149-1347`).
public enum ControlsDeriver {
    /// Phases in which a playback-capable session accepts an output choice (`MainActivity.kt:1189-1191`): the
    /// rule shared with both session controllers (`SessionPhase.acceptsOutputChoice`).
    static func acceptsOutputChoice(_ phase: SessionPhase) -> Bool {
        phase.acceptsOutputChoice
    }

    /// Phases in which the playback session offers Pause (`MainActivity.kt:1272-1273`). iOS adds
    /// routeRecovering, which Android playback never reaches: selected-output recovery (formerly published as
    /// switching) and default-route probing keep Pause, as the lock-screen controls do (`MediaPresentation`).
    static func offersPause(_ phase: SessionPhase) -> Bool {
        switch phase {
        case .playing, .recovering, .routeRecovering, .switching, .interrupted, .pausing: return true
        default: return false
        }
    }

    public static func derive(_ input: ControlsInput) -> ControlsRender {
        var r = ControlsRender()
        let idle = input.idle
        let setupPending = input.setupPending
        let selection = input.selection
        let current = input.current
        let mode = input.mode
        let modePlayback = mode?.hasPlayback == true
        let modeMicrophone = mode?.hasMicrophone == true
        let prefs = input.prefs
        let mic = input.mic
        let session = input.session
        r.idle = idle
        r.setupPending = setupPending

        // MARK: Audio output
        r.outputChecked = mode.map { $0.hasPlayback && current.outputEnabled } ?? prefs.outputEnabled
        let showsPause = r.outputChecked && modePlayback && (modeMicrophone ? mic.playbackHeld : current.outputPaused)
        r.outputToggleLabel = showsPause ? Strings.enableAudioPaused : Strings.enableAudio
        r.outputStateText =
            !r.outputChecked ? Strings.audioSilenced : (showsPause ? Strings.audioPaused : Strings.audioOn)
        if let mode {
            r.outputToggleEnabled =
                !setupPending && mode.hasPlayback && current.canSetOutput
                && (mode.hasMicrophone ? input.microphoneAvailable : input.playbackAvailable)
        } else {
            r.outputToggleEnabled = !setupPending && idle
        }
        var pausePrefix = ""
        if modePlayback && current.outputEnabled, let pause = current.outputPauseDetail {
            pausePrefix = pause + "\n\n"
        }
        let outputHelpBody: String
        if let mode, !mode.hasPlayback {
            outputHelpBody = Strings.outputUnavailable
        } else if modeMicrophone && selection.kind.isBluetooth {
            outputHelpBody = Strings.headsetOutputHelp
        } else {
            outputHelpBody = Strings.outputHelp
        }
        r.outputHelp = pausePrefix + outputHelpBody
        r.outputDeviceEnabled = !setupPending && (idle || (modePlayback && acceptsOutputChoice(current.phase)))

        // and D042 ("Device missing?", `MainActivity.kt:879-904`): the system picker is how a connected device that the
        // output menu omits becomes the iPhone route. It never changes the selection or the remembered device; it only
        // changes `outputAvailable`, and Connect stays gated until the route resolves the pin.
        // - A Bluetooth headset microphone session owns the live HFP route, so a picker choice would start
        //   headset recovery or end the session: Stop first, whatever the output selection.
        // - A pinned output keeps the picker while no session is retained, whether or not the pin is the route,
        // so reaching an omitted device never requires choosing iPhone media output (which erases the pin). Any
        // retained session (Paused included) or setup needs Stop first, as Android's `stopping =
        // microphoneView.ownsSession || sessionView.retained` (882); `idle` already excludes busy and microphone
        // sessions.
        // - Following the system route (DEFAULT or the temporary speaker) keeps it wherever the output menu is
        // as Control Center does.
        let pinned = !input.selectedOutput.followsSystemRoute
        let headsetRoute = modeMicrophone && selection.kind.isBluetooth
        let noSession = idle && !session.retained
        if headsetRoute {
            r.systemOutputPickerEnabled = false
            r.systemOutputPickerCaption = Strings.routePickerHeadsetCaption
        } else if pinned {
            r.systemOutputPickerEnabled = noSession
            r.systemOutputPickerCaption =
                !noSession
                ? Strings.routePickerPinnedCaption
                : (input.outputAvailable ? Strings.routePickerIdlePinCaption : Strings.routePickerUnavailablePinCaption)
        } else {
            r.systemOutputPickerEnabled = idle || r.outputDeviceEnabled
            r.systemOutputPickerCaption = nil
        }
        // iOS cannot put the picker in the dialog (Android's "Device missing?" button), so the dialog points to
        // the picker row and repeats its Stop caption while that disables it.
        if !r.systemOutputPickerEnabled, let caption = r.systemOutputPickerCaption {
            r.outputDialogMessage = Strings.outputDialogMessage + "\n\n" + caption
        } else {
            r.outputDialogMessage = Strings.outputDialogMessage
        }

        let phoneSpeaker = canUsePhoneSpeaker(session: session, mic: mic)
        let followSystem = canFollowSystemOutput(session: session, mic: mic)
        r.outputActionVisible = phoneSpeaker || followSystem
        r.outputActionLabel = phoneSpeaker ? Strings.usePhoneSpeaker : Strings.followSystemOutput
        if phoneSpeaker {
            r.outputAction = ControlsRender.OutputAction.usePhoneSpeaker
        } else if followSystem {
            r.outputAction = ControlsRender.OutputAction.followSystemOutput
        } else {
            r.outputAction = nil
        }
        r.outputActionEnabled = r.outputDeviceEnabled && (phoneSpeaker || followSystem)

        let afterHeadset = mode == .duplex && selection.isBluetooth && current.outputSelection == input.selectedOutput
        r.outputNeedsSelection = input.outputNeedsSelection || (afterHeadset && input.selectedOutput.temporarySpeaker)
        let outputTitle =
            input.outputChoices?.first(where: { $0.selection == input.selectedOutput })?.title
            ?? input.selectedOutput.kind.localizedLabel
        if r.outputNeedsSelection {
            r.outputDeviceLabel = Strings.chooseOutput
        } else if afterHeadset, input.selectedOutput == .restored(.phone), !input.outputAvailable {
            r.outputDeviceLabel = Strings.nextMediaOutput(Strings.withBuiltInMic(OutputKind.phone.localizedLabel))
        } else {
            let base =
                (modeMicrophone && selection.kind.isBluetooth)
                ? Strings.nextMediaOutput(outputTitle) : Strings.selectedOutput(outputTitle)
            r.outputDeviceLabel = base + (input.outputAvailable ? "" : Strings.unavailableSuffix)
        }
        r.volumeEnabled = (mode?.hasPlayback ?? true) && current.phase != .stopping && input.volumePercent != nil
        if let percent = input.volumePercent {
            if input.volumeUsesVoiceStream {
                r.volumeAccessibilityLabel = Strings.voiceVolumeTitle
                r.volumeLabel = Strings.voiceVolume(percent: percent)
            } else {
                r.volumeAccessibilityLabel = Strings.mediaVolumeTitle
                r.volumeLabel = Strings.mediaVolume(percent: percent)
            }
        }

        // MARK: Microphone
        // A headset hold resumes automatically. An output-only hold still allows capture.
        let microphonePaused = mic.canResume || (modeMicrophone && mic.microphoneHeld)
        r.micToggleLabel = microphonePaused ? Strings.enableMicrophoneOnResume : Strings.enableMicrophone
        if modeMicrophone {
            r.micChecked = !mic.muted
            r.micToggleEnabled = !setupPending && input.microphoneAvailable && mic.canSetMuted(!mic.muted)
        } else if mode != nil {
            r.micChecked = false
            r.micToggleEnabled = false
        } else {
            r.micChecked = prefs.microphoneEnabled
            r.micToggleEnabled = !setupPending && idle
        }
        if let mode, !mode.hasMicrophone {
            r.micToggleHelp = Strings.microphoneUnavailable
        } else if modeMicrophone && mic.headsetRecoveryPending {
            r.micToggleHelp = Strings.microphoneHeadsetRecoveryHelp
        } else if modeMicrophone && mic.microphoneHeld {
            r.micToggleHelp = Strings.microphoneNetworkRecoveryHelp
        } else if mic.canResume {
            r.micToggleHelp = Strings.microphonePausedHelp
        } else if mic.ownsSession && mic.changing {
            r.micToggleHelp = Strings.microphoneUpdating
        } else if input.inputNeedsSelection {
            r.micToggleHelp = Strings.microphoneReselect
        } else {
            r.micToggleHelp = Strings.microphoneHelp
        }
        r.inputButtonEnabled = !setupPending && (idle || (input.microphoneAvailable && mic.canChooseInput))
        let inputTitle =
            input.inputChoices?.first(where: { $0.selection.sameDevice(selection) })?.title
            ?? selection.kind.localizedLabel
        if input.inputNeedsSelection {
            r.inputButtonLabel = Strings.microphoneInput
        } else {
            r.inputButtonLabel =
                Strings.selectedMicrophone(inputTitle)
                + ((!mic.ownsSession && !input.inputAvailable) ? Strings.unavailableSuffix : "")
        }
        // iOS MicrophoneSelection carries no leStereo; the persisted preference stands in for `selection.leStereo`,
        // which Android always copies from it.
        let leStereoRequested = selection.kind == .le && prefs.leStereo
        let inputHelpBase: String
        if leStereoRequested {
            inputHelpBase = Strings.inputHelpLEStereo
        } else if selection.kind == .le {
            inputHelpBase = Strings.inputHelpLEMono
        } else if selection.kind == .sco {
            inputHelpBase = Strings.inputHelpSCO
        } else if (mode ?? prefs.connectionMode) == .microphone {
            inputHelpBase = Strings.inputHelpMicrophoneOnly
        } else {
            inputHelpBase = Strings.inputHelpDefault
        }
        r.inputHelp = inputHelpBase + (input.inputChoices == nil ? Strings.inputHelpUncheckedSuffix : "")
        // The footer follows `MicrophoneInventory.currentListing`: any retained session other than a Bluetooth
        // microphone session hides HFP inputs, Paused playback included (Android's "Device missing?" stops every
        // retained session, `MainActivity.kt:882`).
        let bluetoothInputsHidden = mic.ownsSession ? !mic.input.kind.isBluetooth : session.retained
        r.inputDialogMessage =
            Strings.microphoneDialogMessage
            + (bluetoothInputsHidden ? "\n" + Strings.microphoneDialogBluetoothFooter : "")
        r.leStereoVisible = selection.kind == .le
        r.leStereoEnabled = r.inputButtonEnabled && selection.kind == .le
        r.leStereoChecked = prefs.leStereo
        r.echoChecked = prefs.echoCancellation
        r.noiseChecked = prefs.noiseReduction
        r.echoEnabled = idle && !selection.kind.isBluetooth && prefs.outputEnabled && input.echoCancellationSupported
        r.noiseEnabled = idle && !selection.kind.isBluetooth && input.noiseReductionSupported
        r.processingHelp =
            selection.kind.isBluetooth ? Strings.microphoneProcessingBluetooth : Strings.microphoneProcessingHelp

        // MARK: Advanced, Diagnostics and connection (`MainActivity.kt:1342-1368`)
        // Play click is enabled and shown only while the local output probe runs (`:1367-1368`).
        r.fastRecoveryChecked = prefs.fastRecovery
        let resume = mic.canResume && input.microphoneAvailable && !setupPending
        r.resumeDuplex = resume
        let scan = input.scanPreview?.endpoint
        let expired = input.scanPreview == .expired
        // A scan owns Connect, even when there is no usable endpoint.
        let hasTarget = input.scanPreview != nil ? scan != nil : !input.entered.isEmpty || input.saved.available
        r.connectEnabled =
            resume
            || (idle && hasTarget
                && (!prefs.microphoneEnabled || scan != nil
                    || PairingInvitation.isPairingLink(input.entered) || input.microphoneAvailable))
        if resume {
            r.connectLabel = Strings.resumeDuplex
        } else if input.pendingConnect || input.pairingIntentPending || input.pendingMicrophone
            || session.playLookupPending
        {
            r.connectLabel = Strings.connecting
        } else if input.scanPreview == nil && input.entered.isEmpty && input.saved.available {
            r.connectLabel = Strings.reconnect
        } else {
            r.connectLabel = Strings.connect
        }
        r.scanEnabled = idle
        r.discoveryEnabled = idle
        r.discoveryButtonLabel = input.discovery.searching ? Strings.stopDiscovery : Strings.findWindows
        r.discoveryStatus = input.discovery.message
        r.discoverySettingsVisible = input.discovery.localNetworkBlocked
        r.discoveryRows = input.discovery.hosts.map { host in
            ControlsRender.DiscoveryRow(
                host: host, label: host.rowLabel(saved: input.savedLink),
                savedCandidate: host.matches(input.savedLink), enabled: idle)
        }
        r.savedMessage = input.saved.message
        r.savedPaired = input.saved.paired
        r.savedWorking = input.saved.working
        r.emphasizeScanAction = expired || (scan == nil && !input.saved.available && isBlank(input.entered))
        // Leaving for another app can clear a scan, manual entry or discovery results.
        r.desktopAppLinkEnabled =
            idle && input.scanPreview == nil && input.entered.isEmpty
            && !input.discovery.searching && input.discovery.hosts.isEmpty
        r.showDesktopAppShare = r.desktopAppLinkEnabled && !input.saved.available
        r.forgetEnabled = idle && input.saved.present
        r.cancelPairingVisible = input.saved.pairing
        r.cancelPairingEnabled = input.saved.pairing
        r.addressVisible = input.saved.paired
        r.addressEnabled = idle && input.saved.paired
        r.localTestEnabled = idle
        r.fastRecoveryEnabled = idle
        r.invitationEnabled = idle
        r.clickEnabled = input.localProbeRunning
        r.clickVisible = input.localProbeRunning
        r.copyEnabled = input.latestDiagnostics != nil
        r.copyCrashEnabled = !input.crashReportBuilding
        let canPause =
            !mic.ownsSession && !input.pendingConnect && input.playbackAvailable
            && (session.playLookupPending || offersPause(session.phase))
        r.pauseVisible = canPause
        r.pauseEnabled = canPause
        r.pauseLabel = session.phase == .interrupted || session.playLookupPending ? Strings.keepPaused : Strings.pause
        r.stopEnabled =
            input.pairingIntentPending || input.saved.pairing || input.pendingMicrophone
            || input.pendingInputChoice || input.local
            || (mic.ownsSession && mic.session.phase != .stopping && input.microphoneAvailable)
            || (session.retained && session.phase != .stopping && input.playbackAvailable)

        // MARK: Section summaries (`MainActivity.kt:1379-1390`)
        // Advanced shows the saved recovery window (`ConnectionTimeout.seconds`), Diagnostics the app version.
        // A checked preference survives Stop and can precede permission. Only show On for a live mic.
        if !r.micChecked {
            r.quickMicLabel = modeMicrophone ? Strings.quickMicMuted : Strings.quickMicOff
            r.microphoneStateText = modeMicrophone ? Strings.microphoneMuted : Strings.microphoneOff
        } else if !modeMicrophone {
            r.quickMicLabel = setupPending ? Strings.quickMicPending : Strings.quickMicSelected
            r.microphoneStateText = setupPending ? Strings.microphonePending : Strings.microphoneSelected
        } else if microphonePaused {
            r.quickMicLabel = Strings.quickMicPaused
            r.microphoneStateText = Strings.microphonePaused
        } else if mic.session.phase == .connecting || mic.changing {
            r.quickMicLabel = Strings.quickMicStarting
            r.microphoneStateText = Strings.microphoneStarting
        } else {
            r.quickMicLabel = Strings.quickMicOn
            r.microphoneStateText = Strings.microphoneOn
            r.quickMicActive = true
        }
        let savedSummary = input.saved.message.isEmpty ? Strings.statusNotPaired : firstLine(input.saved.message)
        r.connectionSummary = expired ? Strings.scanExpiredTitle : scan.map(Strings.scanTarget) ?? savedSummary
        r.outputSummary =
            r.outputStateText + " · "
            + ((modeMicrophone && selection.kind.isBluetooth)
                ? Strings.selectedHeadset
                : (r.outputNeedsSelection ? Strings.chooseOutput : input.selectedOutput.kind.localizedLabel))
        r.microphoneSummary =
            r.microphoneStateText + " · "
            + (input.inputNeedsSelection ? Strings.microphoneInput : selection.kind.localizedLabel)
        r.advancedSummary = Strings.advancedSummary(
            recoverySeconds: ConnectionPreferences.seconds(input.recoveryWindowMs))
        r.diagnosticsSummary = Strings.diagnosticsSummary(versionName: input.versionName)
        r.buildLabel = Strings.buildLabel(input.revision)

        // MARK: Status card
        r.statusTitle = statusTitle(input, current: current, mode: mode)
        r.statusTone = statusTone(input, current: current, mode: mode)
        r.quickListenActive = r.outputChecked && !showsPause
        r.quickListenLabel =
            !r.outputChecked ? Strings.quickListenOff : (showsPause ? Strings.quickListenPaused : Strings.quickListenOn)
        // Periodic diagnostics published as the message carry `" snapshot:"` (`MainActivity.kt:1330`).
        let message: String? = current.messageIsDiagnosticSnapshot ? nil : current.message
        let reconnectOffered = r.connectEnabled && r.connectLabel == Strings.reconnect
        let idleNotice = input.idleMessage.map { idleStatus($0, reconnectOffered: reconnectOffered) }
        if input.local {
            r.statusText = Strings.statusProbeRunning
        } else if input.pendingMicrophone {
            r.statusText = Strings.statusMicrophonePermissionText
        } else if input.pendingInputChoice {
            r.statusText = Strings.statusInputPermissionText
        } else if input.saved.pairing {
            r.statusText = input.saved.message
        } else if current.playLookupPending {
            r.statusText = Strings.statusCheckingSaved
        } else if let mode {
            let pausedPlayback = mode == .playback && current.phase == .paused
            let shown = message.map {
                pausedStatus(
                    $0, reconnectOffered: reconnectOffered, rediscover: pausedPlayback && input.rediscoverOnRetry,
                    searching: input.discovery.searching, restored: pausedPlayback ? input.restoredPause : nil)
            }
            let hostNotice =
                current.active
                ? localizedHostAudioNotice(
                    hostMuted: current.hostMuted, hostDeafened: current.hostDeafened,
                    playbackActive: mode.hasPlayback && current.outputEnabled, microphoneActive: modeMicrophone)
                : nil
            // Explain the desktop control only while playback is otherwise ready.
            // Reports and Now Playing keep the short status.
            let readyToListen = r.statusTone == .connected && r.quickListenActive && r.outputToggleEnabled
            let showVolumeHint =
                readyToListen && !current.hostDeafened && !input.volumeUsesVoiceStream && input.volumePercent == 0
            let lines: [String?] = [
                current.destination,
                current.networkStatus,
                showVolumeHint ? Strings.mediaVolumeHint : nil,
                hostNotice,
                readyToListen && current.hostDeafened ? Strings.undeafenHint : nil,
                (mode.hasPlayback && current.outputEnabled) ? current.outputPauseDetail : nil,
                idleNotice ?? (current.phase == .playing ? nil : shown),
            ]
            r.statusText = lines.compactMap { $0 }.filter { !isBlank($0) }.joined(separator: "\n")
        } else if let idleNotice {
            r.statusText = idleNotice
        } else if current.phase == .ended {
            // Discovery can try a new LAN address without replacing the saved route.
            let retry = input.rediscoverOnRetry ? Strings.findWindows : (reconnectOffered ? Strings.reconnect : nil)
            r.statusText =
                message.map {
                    endedStatus($0, failed: current.failureId != nil, retry: retry)
                } ?? Strings.statusStopped
            // Media Play uses the saved computer without consuming a draft or a scan.
            // Keep the original retry text in Diagnostics.
            let hideFind = input.rediscoverOnRetry && (input.discovery.searching || !reconnectOffered)
            let playbackDraft = input.saved.available && !input.entered.isEmpty && !input.showingMicrophone
            // A fresh link that failed to play may still leave Reconnect pointing at the previous computer.
            if let savedPlayback = current.savedPlayback, savedPlayback || reconnectOffered {
                r.statusText = OutputRouteChange.Text.outputRetry(
                    r.statusText, action: savedPlayback && !hideFind ? retry : nil)
            }
            if current.savedPlayback == false, current.failureId != nil, !input.rediscoverOnRetry {
                r.statusText = pastedSetupRetry(r.statusText)
            }
            if hideFind || playbackDraft || input.playbackFailedAfterScan {
                let action = hideFind ? Strings.findWindows : Strings.reconnect
                r.statusText = stripUnavailableRetry(r.statusText, action: action, hideFind: hideFind)
            }
        } else if input.saved.available {
            r.statusText = firstLine(input.saved.message)
        } else {
            r.statusText = Strings.statusNotPaired
        }
        // Keep the rejected scan visible in Connection even while a newer notice owns the card.
        if input.scanPreview == .rejected {
            r.connectionSummary = Strings.scanInvalidTitle
            r.emphasizeScanAction = true
        }
        if input.scanPreview != nil, idle && input.idleMessage == nil && !input.playbackFailedAfterScan {
            r.statusTitle = scan == nil ? r.connectionSummary : Strings.scanReadyTitle
            r.statusTone = scan == nil ? .attention : .ready
            r.statusText = scan.map(Strings.scanTarget) ?? (expired ? Strings.scanExpired : Strings.scanInvalid)
            r.openSettingsVisible = false
        } else {
            r.openSettingsVisible = input.settingsLinkSuggested
        }

        // MARK: Diagnostics text
        // Kotlin `listOfNotNull(...).distinct()`: exact (UTF-16) equality, first occurrence kept.
        var details: [String] = []
        let ended = current.phase == .ended && input.includeSessionEndInDiagnostics ? message : nil
        for item in [input.idleMessage, ended, input.latestDiagnostics] {
            if let item, !details.contains(where: { $0.utf16.elementsEqual(item.utf16) }) { details.append(item) }
        }
        let joined = details.joined(separator: "\n\n")
        r.diagnosticsText = isBlank(joined) ? Strings.noReport : joined
        return r
    }

    /// Match the status card and spoken retry instruction to the available button.
    /// A new invitation still requires Connect even if another link is saved.
    public static func idleStatus(_ message: String, reconnectOffered: Bool) -> String {
        guard reconnectOffered else { return message }
        if message == MicrophonePermissions.deniedText {
            return MicrophonePermissions.deniedText(action: Strings.reconnect)
        }
        if message == MicrophonePermissions.listeningStep {
            return MicrophonePermissions.listeningStep(action: Strings.reconnect)
        }
        if message == Strings.connectStartFailed {
            return Strings.connectStartFailed(action: Strings.reconnect)
        }
        return message
    }

    private struct RetryTemplate {
        let key: String
        let fallback: String
        let actions: [() -> String]
        let stripsSentenceOnHide: Bool

        func rendered(_ action: String) -> String {
            L10n.format(key, fallback: fallback, action)
        }
    }

    /// Single-line exit prompt templates matched only at the end of a headline so device names stay intact.
    private static var retryTemplates: [RetryTemplate] {
        [
            RetryTemplate(
                key: "retry.open_and_try", fallback: " Open MicDrop and try %1$@.",
                actions: [{ Strings.reconnect }], stripsSentenceOnHide: true),
            RetryTemplate(
                key: "retry.open_and_tap", fallback: " Open MicDrop and tap %1$@.",
                actions: [{ Strings.reconnect }], stripsSentenceOnHide: true),
            RetryTemplate(
                key: "retry.tap_when_ready", fallback: " Tap %1$@ when ready.",
                actions: [{ Strings.connect }], stripsSentenceOnHide: false),
            RetryTemplate(
                key: "retry.tap_start_again", fallback: " Tap %1$@ to start again.",
                actions: [{ Strings.connect }], stripsSentenceOnHide: false),
            RetryTemplate(
                key: "retry.tap_after_windows", fallback: " Tap %1$@ after Windows finishes the session.",
                actions: [{ Strings.connect }, { Strings.reconnect }], stripsSentenceOnHide: true),
            RetryTemplate(
                key: "retry.use_when_ready", fallback: " Use %1$@ when ready.",
                actions: [{ Strings.reconnect }], stripsSentenceOnHide: true),
            RetryTemplate(
                key: "retry.use_after_computer", fallback: " Use %1$@ after your computer finishes the stream.",
                actions: [{ Strings.reconnect }], stripsSentenceOnHide: true),
            RetryTemplate(
                key: "retry.tap_again_comma", fallback: " then tap %1$@ again.",
                actions: [{ Strings.connect }], stripsSentenceOnHide: false),
            RetryTemplate(
                key: "retry.tap_again", fallback: " tap %1$@ again.",
                actions: [{ Strings.connect }], stripsSentenceOnHide: false),
            RetryTemplate(
                key: "retry.then_tap", fallback: " then tap %1$@.",
                actions: [{ Strings.connect }], stripsSentenceOnHide: false),
            RetryTemplate(
                key: "retry.try_action", fallback: " try %1$@.",
                actions: [{ Strings.reconnect }], stripsSentenceOnHide: true),
            RetryTemplate(
                key: "retry.tap_action", fallback: " tap %1$@.",
                actions: [{ Strings.reconnect }], stripsSentenceOnHide: true),
        ]
    }

    /// Connect clears a pasted link. The initial offer and answer requests precede Playing, so
    /// Reconnect still targets the previous computer. Later playback failures keep their usual retry.
    private static func pastedSetupRetry(_ text: String) -> String {
        let headline = firstLine(text)
        let setupRequest =
            headline.hasPrefix(ConnectionStage.pairing.label) || headline.hasPrefix(ConnectionStage.submitting.label)
        guard
            text == SessionLifecycle.Messages.startTimeout || text == SessionLifecycle.Messages.backgroundSetupExpired
                || (setupRequest && headline.contains("[HTTP_"))
        else { return text }
        let advice = stripUnavailableRetry(text, action: Strings.reconnect, hideFind: false)
        // Busy responses ask the user to try again without naming a button.
        guard advice != text || headline.contains("[HTTP_429]") || headline.contains("[HTTP_503]") else {
            return text
        }
        return advice + "\n" + Strings.invalidInvitation
    }

    private static func stripUnavailableRetry(_ text: String, action: String, hideFind: Bool) -> String {
        if let updated = ConnectionFailure.replacingAdviceWithoutRetry(in: text, action: action) {
            return updated
        }
        for template in retryTemplates {
            let matchAction = hideFind ? action : Strings.reconnect
            guard hideFind || template.stripsSentenceOnHide else { continue }
            let suffix = template.rendered(matchAction)
            if text.hasSuffix(suffix) {
                let prefix = String(text.dropLast(suffix.count))
                if prefix.hasSuffix(".") || prefix.hasSuffix("。") {
                    return prefix
                }
            }
        }
        if let split = lastSentenceBoundary(in: text) {
            let last = text[split.upperBound...]
            let hideRetry = hideFind ? last.contains(action) : isReconnectPrompt(last)
            if hideRetry {
                return String(text[...split.lowerBound])
            }
        }
        return text
    }

    private static func lastSentenceBoundary(in text: String) -> Range<String.Index>? {
        if let range = text.range(of: ". ", options: .backwards) { return range }
        guard let period = text.dropLast().lastIndex(of: "。") else { return nil }
        return period..<text.index(after: period)
    }

    private static func isReconnectPrompt(_ sentence: Substring) -> Bool {
        let prompt = " " + String(sentence)
        let reconnect = Strings.reconnect
        return retryTemplates.contains { template in
            template.stripsSentenceOnHide && prompt.hasSuffix(template.rendered(reconnect))
        }
    }

    private static func retryHeadline(_ headline: String, action: String) -> String {
        for template in retryTemplates {
            for candidate in template.actions {
                let rendered = template.rendered(candidate())
                if headline.hasSuffix(rendered) {
                    return String(headline.dropLast(rendered.count)) + template.rendered(action)
                }
            }
        }
        return headline
    }

    /// The worker appends a Stop receipt to the failure text. Show only the two lines generated by
    /// ConnectionFailure.describe. Keep the original message and receipt in Diagnostics.
    private static func endedStatus(_ message: String, failed: Bool, retry: String?) -> String {
        let headline = firstLine(message)
        guard failed, ConnectionFailure.isDescribedHeadline(headline),
            let split = message.firstIndex(of: "\n")
        else { return retry.map { retryHeadline(headline, action: $0) } ?? headline }
        let detail = firstLine(String(message[message.index(after: split)...]))
        // An identity upgrade needs a new invitation even if a previous link remains saved.
        guard let retry, !headline.contains("[PAIRING_KEY_UPDATE]") else {
            return headline + "\n" + detail
        }
        let shown = ConnectionFailure.replacingRetryAction(in: detail, with: retry)
        return headline + "\n" + shown
    }

    /// A paused playback session says that Play reconnects. Play is a media control; in the app the action that
    /// reconnects is the Reconnect button, so the status card names it while the action bar offers it
    /// (`pausedStatus`, `MainUiState.kt`). Lines after the first, such as the host's acknowledgement, are kept.
    static func pausedStatus(
        _ message: String, reconnectOffered: Bool, rediscover: Bool = false, searching: Bool = false,
        restored: ControlsInput.RestoredPause? = nil
    ) -> String {
        let paused = SessionLifecycle.Messages.paused
        guard message.hasPrefix(paused) else { return message }
        // After cleanup, Play checks the ticket against the saved link. Neither Play nor
        // Reconnect can reach a moved computer until the new address has been saved.
        if rediscover {
            let find = reconnectOffered && !searching
            let hint = find ? Strings.statusPausedFind : Strings.statusPausedShort
            return hint + String(message.dropFirst(paused.count))
        }
        if let restored {
            let hint =
                restored == .differentConnection ? Strings.statusPausedDifferentConnection : Strings.statusPausedShort
            return hint + String(message.dropFirst(paused.count))
        }
        guard reconnectOffered else { return message }
        return Strings.statusPausedReconnect + String(message.dropFirst(paused.count))
    }

    /// `MainActivity.kt:1312-1325`, first match wins.
    static func statusTitle(_ input: ControlsInput, current: SessionView, mode: StreamMode?) -> String {
        if input.local { return Strings.statusLocalTest }
        if input.pendingConnect || current.playLookupPending { return Strings.statusConnecting }
        if input.pendingMicrophone { return Strings.statusMicrophonePermission }
        if input.pendingInputChoice { return Strings.statusInputPermission }
        if input.saved.pairing { return Strings.statusPairing }
        if mode != nil && input.idleMessage != nil { return Strings.statusDeviceAttention }
        if mode != nil && current.phase == .playing { return Strings.statusConnected }
        if mode != nil { return current.phase.label }
        if input.idleMessage == Strings.localOutputFailed || input.idleMessage == Strings.localOutputBusy {
            return Strings.statusLocalTest
        }
        if input.idleMessage != nil || current.failureId != nil { return Strings.connectionNeedsAttention }
        if current.phase == .ended { return current.phase.label }
        return Strings.statusReady
    }

    /// Visual tone paired with `statusTitle` (`MainUiState.kt` `statusTone`).
    static func statusTone(
        _ input: ControlsInput, current: SessionView, mode: StreamMode?
    ) -> ControlsRender.StatusTone {
        if input.local || input.pendingConnect || current.playLookupPending || input.pendingMicrophone
            || input.pendingInputChoice
            || input.saved.pairing
        {
            return .ready
        }
        if mode != nil && input.idleMessage != nil { return .attention }
        if mode != nil && current.phase == .playing { return .connected }
        if mode != nil { return .ready }
        if input.idleMessage != nil || current.failureId != nil { return .attention }
        return .ready
    }

    /// Exact English status lines shared with the copy report, including when replacing a previous notice at Stop.
    enum HostAudioNotice: String {
        case muted = "Muted by computer"
        case deafened = "Deafened by computer"
        case both = "Muted and deafened by computer"

        var localizedText: String {
            switch self {
            case .muted: return L10n.string("ui.host_notice_muted", fallback: rawValue)
            case .deafened: return L10n.string("ui.host_notice_deafened", fallback: rawValue)
            case .both: return L10n.string("ui.host_notice_both", fallback: rawValue)
            }
        }
    }

    /// Fixed English status line for diagnostics reports describing independent host-side mute/deafen.
    public static func hostAudioNotice(
        hostMuted: Bool, hostDeafened: Bool, playbackActive: Bool, microphoneActive: Bool
    ) -> String? {
        hostAudioNoticeKind(
            hostMuted: hostMuted, hostDeafened: hostDeafened,
            playbackActive: playbackActive, microphoneActive: microphoneActive
        )?.rawValue
    }

    /// Localized status line for UI, Now Playing, and voice replies describing independent host-side mute/deafen.
    public static func localizedHostAudioNotice(
        hostMuted: Bool, hostDeafened: Bool, playbackActive: Bool, microphoneActive: Bool
    ) -> String? {
        hostAudioNoticeKind(
            hostMuted: hostMuted, hostDeafened: hostDeafened,
            playbackActive: playbackActive, microphoneActive: microphoneActive
        )?.localizedText
    }

    private static func hostAudioNoticeKind(
        hostMuted: Bool, hostDeafened: Bool, playbackActive: Bool, microphoneActive: Bool
    ) -> HostAudioNotice? {
        let muted = hostMuted && microphoneActive
        let deafened = hostDeafened && playbackActive
        if muted && deafened { return .both }
        if muted { return .muted }
        if deafened { return .deafened }
        return nil
    }

    /// `canUsePhoneSpeaker()` (`MainActivity.kt:868-873`); also the guard of the status-card action.
    public static func canUsePhoneSpeaker(session: SessionView, mic: MicrophoneView) -> Bool {
        if mic.ownsSession {
            return mic.mode.hasPlayback && !mic.input.kind.isBluetooth && mic.session.canUsePhoneSpeaker
        }
        if session.retained { return session.canUsePhoneSpeaker }
        return false
    }

    /// `canFollowAndroidOutput()` (`MainActivity.kt:875-880`).
    public static func canFollowSystemOutput(session: SessionView, mic: MicrophoneView) -> Bool {
        if mic.ownsSession {
            return mic.mode.usesMediaOutput(mic.input.kind) && mic.session.canFollowSystemOutput
        }
        if session.retained { return session.canFollowSystemOutput }
        return false
    }

    /// Kotlin `lineSequence().first()`: text before the first `\r\n`, `\n` or `\r` (whole text if none).
    public static func firstLine(_ text: String) -> String {
        guard let end = text.firstIndex(where: { $0 == "\n" || $0 == "\r" || $0 == "\r\n" }) else { return text }
        return String(text[..<end])
    }

    /// Kotlin `isBlank()`: empty, or every character is Kotlin `Char.isWhitespace()`
    /// (`Character.isWhitespace || Character.isSpaceChar`): Unicode space, line and paragraph separators
    /// (no-break spaces included) and U+0009…U+000D, U+001C…U+001F. Unlike Swift's `Character.isWhitespace`,
    /// U+0085 is not blank and U+001C…U+001F are.
    static func isBlank(_ text: String) -> Bool {
        text.unicodeScalars.allSatisfy { scalar in
            switch scalar.value {
            case 0x09...0x0D, 0x1C...0x1F:
                return true
            default:
                switch scalar.properties.generalCategory {
                case .spaceSeparator, .lineSeparator, .paragraphSeparator: return true
                default: return false
                }
            }
        }
    }
}
