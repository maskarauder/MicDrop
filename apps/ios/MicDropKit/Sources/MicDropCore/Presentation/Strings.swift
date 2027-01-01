import Foundation

/// Localized UI string catalogue of the main screen (`res/values/strings.xml`, hard-coded `MainActivity.kt` texts),
/// with the iOS texts applied.
///
/// Diagnostics, crash reports, logs, and wire protocol schemas stay fixed in English.
/// Unicode is exact: `…` U+2026, `·` U+00B7, `▾` U+25BE, `▸` U+25B8, `→` U+2192.
public enum Strings {
    // MARK: strings.xml

    public static let appName = "MicDrop"
    public static var subtitle: String {
        L10n.string("ui.subtitle", fallback: "Listen to your computer. Send your microphone back.")
    }
    public static var connectionSetup: String {
        L10n.string("ui.connection_setup", fallback: "Connection setup")
    }
    public static var audioOutput: String {
        L10n.string("ui.audio_output", fallback: "Audio output")
    }
    public static var chooseOutput: String {
        L10n.string("ui.choose_output", fallback: "Choose audio output")
    }
    /// Formats the selected media output button title.
    public static func selectedOutput(_ title: String) -> String {
        L10n.format("ui.selected_output", fallback: "Audio output: %1$@", title)
    }
    /// Formats the media output button title while a Bluetooth headset microphone owns the route.
    public static func nextMediaOutput(_ title: String) -> String {
        L10n.format("ui.next_media_output", fallback: "Output after headset mic: %1$@", title)
    }
    /// Formats the speaker output label when a headset microphone blocks speaker availability.
    public static func withBuiltInMic(_ title: String) -> String {
        L10n.format("ui.with_built_in_mic_suffix", fallback: "%1$@ (with built-in mic)", title)
    }
    /// Unavailable media output guidance.
    public static var outputReselect: String { SessionLifecycle.Messages.outputReselect }
    /// Message of the media output dialog, pointing to the system route picker row.
    public static var outputDialogMessage: String {
        L10n.string(
            "ui.output_dialog_message",
            fallback: "iOS lets MicDrop list only outputs in the current iPhone route. If a connected device is "
                + "missing, make it the iPhone output with AirPlay & Bluetooth output…, then choose it here to "
                + "remember it. Your current MicDrop choice stays saved.")
    }
    public static var outputChangeUnavailable: String {
        L10n.string(
            "ui.output_change_unavailable",
            fallback: "The output could not be changed. Choose a connected media output after the current audio setup "
                + "finishes.")
    }
    public static var inputChangeUnavailable: String {
        L10n.string(
            "ui.input_change_unavailable",
            fallback: "The microphone could not be changed. Check its connection and permissions, and choose a media "
                + "output before changing to a phone, wired or USB microphone.")
    }
    public static var inputChoiceUnavailable: String {
        L10n.string(
            "ui.input_choice_unavailable",
            fallback: "Microphone not changed. Check its connection and choose again.")
    }
    public static var microphone: String {
        L10n.string("ui.microphone", fallback: "Microphone")
    }
    public static var advanced: String {
        L10n.string("ui.advanced", fallback: "Advanced")
    }
    /// Inline help for the Advanced section.
    public static var advancedHelp: String {
        L10n.string(
            "ui.advanced_help",
            fallback: "Connection order and timeouts apply the next time you connect.")
    }
    /// Summary of the Advanced section, showing the saved recovery window in seconds.
    public static func advancedSummary(recoverySeconds: String) -> String {
        L10n.format(
            "ui.advanced_summary",
            fallback: "Recovery window: %1$@ s · Connection and computer controls",
            recoverySeconds)
    }
    public static var diagnostics: String {
        L10n.string("ui.diagnostics", fallback: "Diagnostics")
    }
    /// Inline help for the Diagnostics section.
    public static var diagnosticsHelp: String {
        L10n.string(
            "ui.diagnostics_help",
            fallback: "Copy a report for troubleshooting, or test audio playback on this iPhone without connecting "
                + "to a computer.")
    }
    public static var learnMore: String {
        L10n.string("ui.learn_more", fallback: "Learn more")
    }
    public static var desktopAppLink: String {
        L10n.string("ui.desktop_app_link", fallback: "Need the free desktop app? maskarauder.com/micdrop")
    }
    public static let desktopAppURLString = "https://maskarauder.com/micdrop/"
    public static var sectionExpanded: String {
        L10n.string("ui.section_expanded", fallback: "Expanded")
    }
    public static var sectionCollapsed: String {
        L10n.string("ui.section_collapsed", fallback: "Collapsed")
    }
    public static var enableAudio: String {
        L10n.string("ui.enable_audio", fallback: "Play desktop audio")
    }
    public static var enableAudioPaused: String {
        L10n.string("ui.enable_audio_paused", fallback: "Play desktop audio (paused)")
    }
    /// Status-card action for temporary speaker fallback.
    public static var usePhoneSpeaker: String {
        L10n.string("ui.use_phone_speaker", fallback: "Use iPhone speaker")
    }
    /// Status-card action to return to following the system route.
    public static var followSystemOutput: String {
        L10n.string("ui.follow_system_output", fallback: "Follow iPhone media output")
    }
    public static var enableMicrophone: String {
        L10n.string("ui.enable_microphone", fallback: "Send microphone")
    }
    public static var enableMicrophoneOnResume: String {
        L10n.string("ui.enable_microphone_on_resume", fallback: "Send microphone on resume")
    }
    public static var pause: String {
        L10n.string("ui.pause", fallback: "Pause playback")
    }
    public static var cancelPairing: String {
        L10n.string("ui.cancel_pairing", fallback: "Cancel pairing")
    }
    public static var changeAddress: String {
        L10n.string("ui.change_address", fallback: "Change computer address")
    }
    public static var forgetConnection: String {
        L10n.string("ui.forget_connection", fallback: "Forget saved connection")
    }
    /// Label of the system `AVRoutePickerView` row.
    public static var routePickerRow: String {
        L10n.string("ui.route_picker_row", fallback: "AirPlay & Bluetooth output…")
    }
    /// Caption while a session or setup with a pinned output disables the system picker.
    public static var routePickerPinnedCaption: String {
        L10n.string(
            "ui.route_picker_pinned_caption",
            fallback: "While a session or setup is in progress, a selected output ignores the system picker. "
                + "Tap Stop to use it. Your choice stays saved. After choosing your device, tap Reconnect for a "
                + "saved PC or Connect for a new link. Microphone capture will not restart automatically.")
    }
    /// Caption while idle with a pinned output on the current route.
    public static var routePickerIdlePinCaption: String {
        L10n.string(
            "ui.route_picker_idle_pin_caption",
            fallback: "Your selected output stays saved. If a connected device is missing from Choose audio output, "
                + "make it the iPhone output with the system picker, then choose it there.")
    }
    /// Caption while idle when a pinned output is not the current route.
    public static var routePickerUnavailablePinCaption: String {
        L10n.string(
            "ui.route_picker_unavailable_pin_caption",
            fallback: "The selected output is not the current iPhone output. "
                + "Use the system picker to switch to it, or choose another media output.")
    }
    /// Caption while a Bluetooth headset microphone session owns the audio route.
    public static var routePickerHeadsetCaption: String {
        L10n.string(
            "ui.route_picker_headset_caption",
            fallback: "The selected headset microphone owns the audio route, and the system picker would move it. "
                + "Tap Stop to use the picker. Then tap Reconnect for a saved PC or Connect for a new link.")
    }
    /// Fallback volume label when system volume is unavailable.
    public static var playbackVolume: String {
        L10n.string("ui.playback_volume", fallback: "Playback volume")
    }
    static var mediaVolumeTitle: String {
        L10n.string("ui.media_volume_title", fallback: "Media volume")
    }
    static var voiceVolumeTitle: String {
        L10n.string("ui.voice_volume_title", fallback: "Headset voice volume")
    }
    /// Formats the media volume label with a percentage.
    public static func mediaVolume(percent: Int) -> String {
        L10n.format("ui.media_volume", fallback: "Media volume · %1$@%%", String(percent))
    }
    /// Formats the headset voice volume label with a percentage.
    public static func voiceVolume(percent: Int) -> String {
        L10n.format("ui.voice_volume", fallback: "Headset voice volume · %1$@%%", String(percent))
    }
    public static var mediaVolumeHint: String {
        L10n.string("ui.media_volume_hint", fallback: "Media volume is at zero. Press Volume Up on your phone.")
    }
    public static var undeafenHint: String {
        L10n.string(
            "ui.undeafen_hint",
            fallback: "To hear the computer, select this phone in the desktop app and click Undeafen.")
    }
    public static var microphoneInput: String {
        L10n.string("ui.microphone_input", fallback: "Choose microphone input")
    }
    /// Formats the selected microphone input button title.
    public static func selectedMicrophone(_ title: String) -> String {
        L10n.format("ui.selected_microphone", fallback: "Microphone input: %1$@", title)
    }
    public static var leStereo: String {
        L10n.string("ui.le_stereo", fallback: "LE Audio stereo playback (experimental)")
    }
    /// Formats the build revision label.
    public static func buildLabel(_ revision: String) -> String {
        L10n.format("ui.build_label", fallback: "Build %1$@", revision)
    }
    /// Formats the Diagnostics section summary.
    public static func diagnosticsSummary(versionName: String) -> String {
        L10n.format("ui.diagnostics_summary", fallback: "MicDrop %1$@ · Reports and notices", versionName)
    }
    public static var connectionHelp: String {
        L10n.string(
            "ui.connection_help",
            fallback: "On your computer, open Phones → Pair a phone. Scan here and tap Connect. "
                + "Approve only if the request IDs match.")
    }
    /// Concise inline output help.
    public static var outputHelp: String {
        L10n.string(
            "ui.output_help",
            fallback: "Mute desktop audio without disconnecting. "
                + "Follows iPhone's active audio route unless you pick one above.")
    }
    /// Detailed audio routing rules shown via Learn more.
    public static var outputHelpDetails: String {
        L10n.string(
            "ui.output_help_details",
            fallback: "Turning this off silences desktop audio while keeping the connection open. "
                + "On means playback is requested; paused means it is temporarily held. "
                + "iPhone media output follows the system route; use AirPlay & Bluetooth output to change it. "
                + "Losing Bluetooth pauses playback on iPhone-speaker fallback; the microphone keeps its current "
                + "setting. Tap Use iPhone speaker for temporary speaker playback. When Bluetooth returns, iPhone "
                + "media output resumes automatically. Follow iPhone media output remains available as a fallback. "
                + "A device chosen in the output menu is only guarded: MicDrop pauses rather than play elsewhere.")
    }
    public static var headsetOutputHelp: String {
        L10n.string(
            "ui.headset_output_help",
            fallback: "Playback follows your selected headset microphone. "
                + "Turning audio off silences desktop audio without changing the headset device.")
    }
    public static var outputUnavailable: String {
        L10n.string(
            "ui.output_unavailable",
            fallback: "Desktop audio was not enabled when this session started. "
                + "Stop, enable audio, and reconnect to listen.")
    }
    public static var microphoneHelp: String {
        L10n.string(
            "ui.microphone_help",
            fallback: "Mute your microphone during a session, or choose whether to include it the next time you "
                + "connect.")
    }
    public static var microphonePausedHelp: String {
        L10n.string(
            "ui.microphone_paused_help",
            fallback: "This setting takes effect when listening and talking resume.")
    }
    public static var microphoneHeadsetRecoveryHelp: String {
        L10n.string(
            "ui.microphone_headset_recovery_help",
            fallback: "This setting takes effect when your headset reconnects.")
    }
    public static var microphoneNetworkRecoveryHelp: String {
        L10n.string(
            "ui.microphone_network_recovery_help",
            fallback: "This setting takes effect when the microphone reconnects.")
    }
    public static var microphoneUnavailable: String {
        L10n.string(
            "ui.microphone_unavailable",
            fallback: "This session started without a microphone. Stop, enable Send microphone, and reconnect to talk.")
    }
    /// Guidance when the microphone input must be chosen again.
    public static var microphoneReselect: String {
        L10n.string("ui.microphone_reselect", fallback: "Choose your microphone input again before connecting.")
    }
    public static var microphoneUpdating: String {
        L10n.string("ui.microphone_updating", fallback: "Updating microphone…")
    }
    public static var noReport: String {
        L10n.string("ui.no_report", fallback: "No stream report yet. Connection details will appear here.")
    }
    public static var audioOn: String { L10n.string("ui.audio_on", fallback: "Audio on") }
    public static var audioSilenced: String { L10n.string("ui.audio_silenced", fallback: "Audio silenced") }
    public static var audioPaused: String { L10n.string("ui.audio_paused", fallback: "Audio paused") }
    public static var microphoneOn: String { L10n.string("ui.microphone_on", fallback: "Microphone on") }
    public static var microphoneSelected: String {
        L10n.string("ui.microphone_selected", fallback: "Microphone selected for the next connection")
    }
    public static var microphonePending: String {
        L10n.string("ui.microphone_pending", fallback: "Microphone setup pending")
    }
    public static var microphoneStarting: String {
        L10n.string("ui.microphone_starting", fallback: "Microphone starting")
    }
    public static var microphonePaused: String {
        L10n.string("ui.microphone_paused", fallback: "Microphone paused")
    }
    public static var microphoneMuted: String { L10n.string("ui.microphone_muted", fallback: "Microphone muted") }
    public static var microphoneOff: String { L10n.string("ui.microphone_off", fallback: "Microphone off") }
    public static var quickListenOn: String { L10n.string("ui.quick_listen_on", fallback: "Listen · On") }
    public static var quickListenPaused: String { L10n.string("ui.quick_listen_paused", fallback: "Listen · Paused") }
    public static var quickListenOff: String { L10n.string("ui.quick_listen_off", fallback: "Listen · Off") }
    public static var quickMicOn: String { L10n.string("ui.quick_mic_on", fallback: "Mic · On") }
    public static var quickMicSelected: String { L10n.string("ui.quick_mic_selected", fallback: "Mic · Selected") }
    public static var quickMicPending: String { L10n.string("ui.quick_mic_pending", fallback: "Mic · Pending") }
    public static var quickMicStarting: String { L10n.string("ui.quick_mic_starting", fallback: "Mic · Starting") }
    public static var quickMicPaused: String { L10n.string("ui.quick_mic_paused", fallback: "Mic · Paused") }
    public static var quickMicMuted: String { L10n.string("ui.quick_mic_muted", fallback: "Mic · Muted") }
    public static var quickMicOff: String { L10n.string("ui.quick_mic_off", fallback: "Mic · Off") }
    public static var statusNotPaired: String {
        L10n.string("ui.status_not_paired", fallback: "Scan a QR code or paste a link below to pair.")
    }
    public static var invitationHint: String { L10n.string("ui.invitation_hint", fallback: "Or paste a pairing link") }
    public static var invitationRequired: String {
        L10n.string("ui.invitation_required", fallback: "Scan a pairing QR code or paste a link first.")
    }
    public static var connect: String { L10n.string("ui.connect", fallback: "Connect") }
    public static var findWindows: String { L10n.string("ui.find_windows", fallback: "Find computer on Wi-Fi") }
    public static var stopDiscovery: String { L10n.string("ui.stop_discovery", fallback: "Stop searching") }
    /// Formats a discovered row matching the saved computer.
    public static func discoveredSaved(host: String, port: Int) -> String {
        L10n.format("ui.discovered_saved", fallback: "Saved computer · %1$@:%2$@", host, String(port))
    }
    /// Formats a discovered computer row with its 12-character key prefix.
    public static func discoveredHost(keyPrefix: String, host: String, port: Int) -> String {
        L10n.format("ui.discovered_host", fallback: "Computer · %1$@ · %2$@:%3$@", keyPrefix, host, String(port))
    }
    public static var discoveredConnectTitle: String {
        L10n.string("ui.discovered_connect_title", fallback: "Connect to saved computer?")
    }
    /// Confirmation message before connecting to a discovered saved computer.
    public static func discoveredConnectMessage(host: String, port: Int, replacesRemote: Bool = false) -> String {
        if replacesRemote {
            return L10n.format(
                "ui.discovered_connect_replaces_remote",
                fallback: "If MicDrop connects to %1$@:%2$@ and saves this address, Reconnect will use only your "
                    + "local network. Tap Cancel to keep your saved remote settings. To restore them later, pair "
                    + "again with a remote invitation.",
                host, String(port))
        }
        return L10n.format(
            "ui.discovered_connect_message",
            fallback: "Try %1$@:%2$@ with your saved pairing. MicDrop checks your computer's identity before playing "
                + "and remembers this address after connecting.",
            host, String(port))
    }
    public static var discoveredRouteChanged: String {
        L10n.string(
            "ui.discovered_route_changed",
            fallback: "The saved connection changed. Select the computer again to review it.")
    }
    public static var audioSettingsChanged: String {
        L10n.string("ui.audio_settings_changed", fallback: "Audio settings changed. Check them and try again.")
    }
    public static var discoveryPairTitle: String {
        L10n.string("ui.discovery_pair_title", fallback: "Pair with your computer first")
    }
    public static var discoveryPairFirst: String {
        L10n.string(
            "ui.discovery_pair_first",
            fallback: "Finding a computer on Wi-Fi does not pair it automatically. In the desktop app, open "
                + "Phones → Pair a phone. Scan its QR code or paste the link, then tap Connect. "
                + "Approve only if the request IDs match.")
    }
    public static var discoveryPaste: String { L10n.string("ui.discovery_paste", fallback: "Paste invitation") }
    public static var scanPairing: String { L10n.string("ui.scan_pairing", fallback: "Scan pairing QR") }
    /// Prompt shown over the QR scanner.
    public static var scanPrompt: String {
        L10n.string(
            "ui.scan_prompt",
            fallback: "Scan the code from Phones → Pair a phone on your computer. Tap Cancel to paste a link.")
    }
    public static var scanCameraDenied: String {
        L10n.string(
            "ui.scan_camera_denied",
            fallback: "Camera access is only needed to scan QR codes. You can paste a pairing link instead.")
    }
    public static var scanCameraUnavailable: String {
        L10n.string("ui.scan_camera_unavailable", fallback: "Camera unavailable. Paste a pairing link instead.")
    }
    public static var scanInvalidTitle: String {
        L10n.string("ui.scan_invalid_title", fallback: "Not a pairing code")
    }
    public static var scanInvalid: String {
        L10n.string(
            "ui.scan_invalid",
            fallback: "Open Phones → Pair a phone in the desktop app and scan that code. "
                + "Tap Clear scanned code to go back.")
    }
    public static var scanExpired: String {
        L10n.string(
            "ui.scan_expired",
            fallback: "That pairing QR expired. Open Phones → Pair a phone in the desktop app for a new code.")
    }
    public static var scanComplete: String {
        L10n.string("ui.scan_complete", fallback: "Pairing invitation scanned. Tap Connect.")
    }
    /// Formats the ready-to-pair scan summary with host and port.
    public static func scanReady(host: String, port: Int) -> String {
        L10n.format(
            "ui.scan_ready",
            fallback: "Scanned computer at %1$@:%2$@. Tap Connect. "
                + "Approve on the computer only if both request IDs match.",
            host, String(port))
    }
    public static var clearScannedCode: String {
        L10n.string("ui.clear_scanned_code", fallback: "Clear scanned code")
    }
    public static var scanReadyTitle: String { L10n.string("ui.scan_ready_title", fallback: "Ready to pair") }
    public static var scanExpiredTitle: String {
        L10n.string("ui.scan_expired_title", fallback: "Pairing code expired")
    }
    /// Formats the scanned endpoint status line.
    public static func scanTarget(_ endpoint: LANEndpoint) -> String {
        L10n.format("ui.scan_target", fallback: "Scanned computer at %1$@. Tap Connect.", "\(endpoint)")
    }
    public static var copyDiagnostics: String {
        L10n.string("ui.copy_diagnostics", fallback: "Copy last stream report")
    }
    public static var copyLocalReport: String {
        L10n.string("ui.copy_local_report", fallback: "Copy local test report")
    }
    public static var copyCrashDiagnostics: String {
        L10n.string("ui.copy_crash_diagnostics", fallback: "Copy crash report")
    }
    public static var crashDiagnosticsCopied: String {
        L10n.string("ui.crash_diagnostics_copied", fallback: "Crash diagnostics copied. Keep this report private.")
    }
    public static var diagnosticsCopied: String {
        L10n.string("ui.diagnostics_copied", fallback: "Report copied. Host address and invitation excluded.")
    }
    public static var invalidInvitation: String {
        L10n.string(
            "ui.invalid_invitation",
            fallback: "Paste the complete pairing or connection link from the desktop app, then tap Connect.")
    }
    public static var connectionLinkExpired: String {
        L10n.string("ui.connection_link_expired", fallback: "This connection link has expired.")
    }
    public static var connectionFailed: String {
        L10n.string("ui.connection_failed", fallback: "The connection failed. Check the connection status.")
    }
    public static var notices: String { L10n.string("ui.notices", fallback: "Open-source notices") }
    public static var privacyPolicy: String { L10n.string("ui.privacy_policy", fallback: "Privacy policy") }
    public static let privacyPolicyURLString = "https://maskarauder.com/micdrop/privacy/"
    public static var localOutputTest: String {
        L10n.string("ui.local_output_test", fallback: "Start local output test")
    }
    public static var playClick: String { L10n.string("ui.play_click", fallback: "Play click") }
    public static var fastRecovery: String {
        L10n.string("ui.fast_recovery", fallback: "Faster recovery after audio interruptions")
    }
    /// Diagnostics-only local output baseline instruction header (fixed English for copied reports).
    public static let localOutputInstructions =
        "Tap Play click and listen for the response. This audio-only test uses matching streaming output settings. "
        + "Tap-to-sound includes touch and scheduling delay; it is not a calibrated latency measurement. Stop, then "
        + "connect to your computer to include this baseline in the combined log."
    public static var stop: String { L10n.string("ui.stop", fallback: "Stop") }
    /// Audio session busy failure message.
    public static var focusDenied: String {
        L10n.string("ui.focus_denied", fallback: "Audio is busy. Try again after other playback stops.")
    }
    public static var localOutputBusy: String {
        L10n.string(
            "ui.local_output_busy",
            fallback: "Local output test could not start. Audio is busy. Try again after other playback stops.")
    }
    public static var localOutputFailedNotice: String {
        L10n.string("ui.local_output_failed_notice", fallback: "Local output test failed.")
    }
    public static var localOutputFailed: String {
        L10n.string(
            "ui.local_output_failed",
            fallback: "Local output test failed. Check your phone’s audio output, then start the test again.")
    }
    public static var localOutputStopped: String {
        L10n.string("ui.local_output_stopped", fallback: "Local output test stopped.")
    }
    public static var microphoneEcho: String {
        L10n.string("ui.microphone_echo", fallback: "Reduce microphone echo (experimental)")
    }
    public static var microphoneNoise: String {
        L10n.string("ui.microphone_noise", fallback: "Reduce microphone background noise")
    }
    public static var microphoneProcessingHelp: String {
        L10n.string(
            "ui.microphone_processing_help",
            fallback: "Choose before connecting. Applies to phone and wired/USB mics; "
                + "headphones are still recommended.")
    }
    public static var microphoneProcessingBluetooth: String {
        L10n.string(
            "ui.microphone_processing_bluetooth",
            fallback: "Bluetooth headset processing is managed by iOS and your headset. "
                + "These options still apply to phone or wired/USB mics.")
    }

    // MARK: Hard-coded MainActivity texts

    public static var connectionLinkExpiredDetail: String {
        L10n.string(
            "ui.connection_link_expired_detail",
            fallback: "That connection link expired. Reopen the desktop app and paste a new link.")
    }
    /// Failure text when playback could not start; uses the default `Connect` action.
    public static var connectStartFailed: String { connectStartFailed(action: connect) }
    /// Formats playback start failure with the offered button label.
    public static func connectStartFailed(action: String) -> String {
        L10n.format(
            "ui.connect_start_failed",
            fallback: "MicDrop could not start playback. Keep MicDrop open and try %1$@ again.",
            action)
    }
    public static var microphoneDialogTitle: String {
        L10n.string("ui.microphone_dialog_title", fallback: "Microphone input")
    }
    /// Guidance shown in the microphone selector sheet.
    public static var microphoneDialogMessage: String {
        L10n.string(
            "ui.microphone_dialog_message",
            fallback: "Connect Bluetooth headsets in iOS Settings, then choose them here. "
                + "A media output does not necessarily support microphone input.")
    }
    /// Footer shown while a retained session hides Bluetooth headset inputs.
    public static var microphoneDialogBluetoothFooter: String { MicrophoneChoice.bluetoothUnavailableFooter }
    public static var cancel: String { L10n.string("ui.cancel", fallback: "Cancel") }
    public static var ok: String { L10n.string("ui.ok", fallback: "OK") }
    /// Keyboard toolbar button that clears the invitation field focus.
    public static var done: String { L10n.string("ui.done", fallback: "Done") }
    /// Sheet dismiss button label.
    public static var close: String { L10n.string("ui.close", fallback: "Close") }
    public static var listInputsFailed: String {
        L10n.string(
            "ui.list_inputs_failed",
            fallback: "iOS could not list microphone inputs. Check your headset connection and try again.")
    }
    public static var pairBeforeMicrophone: String {
        L10n.string("ui.pair_before_microphone", fallback: "Pair with your computer before using microphone return.")
    }
    public static var microphoneStartFailed: String {
        L10n.string(
            "ui.microphone_start_failed",
            fallback: "Microphone return could not start. Keep MicDrop open and check microphone permission.")
    }
    public static var pairingInvitationExpired: String {
        L10n.string(
            "ui.pairing_invitation_expired",
            fallback: "That pairing invitation expired. In the desktop app, open Phones → Pair a phone for a new one.")
    }
    public static var pairingInvitationInvalid: String {
        L10n.string(
            "ui.pairing_invitation_invalid",
            fallback: "Paste the pairing invitation from the MicDrop desktop app.")
    }
    public static var connectionNeedsAttention: String {
        L10n.string("ui.connection_needs_attention", fallback: "Connection needs attention")
    }
    public static var addressHostHint: String {
        L10n.string("ui.address_host_hint", fallback: "Computer private IPv4 address")
    }
    public static var addressPortHint: String { L10n.string("ui.address_port_hint", fallback: "Port") }
    public static var addressHostAccessibilityHint: String {
        L10n.string(
            "ui.address_host_a11y_hint",
            fallback: "Enter a private IPv4 address, for example 192.168.1.2.")
    }
    public static var addressPortAccessibilityHint: String {
        L10n.string("ui.address_port_a11y_hint", fallback: "Enter a port from 1 to 65535.")
    }
    public static var changeAddressMessage: String {
        L10n.string(
            "ui.change_address_message",
            fallback: "Use the same paired computer. Its identity will still be checked when connecting.")
    }
    public static var saveAddress: String { L10n.string("ui.save_address", fallback: "Save address") }
    public static var savingAddress: String { L10n.string("ui.saving_address", fallback: "Saving address…") }
    public static var addressSaveError: String {
        L10n.string(
            "ui.address_save_error",
            fallback: "Could not confirm the address change. Check the saved computer and try again.")
    }
    public static var addressInvalid: String {
        L10n.string("ui.address_invalid", fallback: "Use a private IPv4 address and a port from 1 to 65535.")
    }
    public static var savedComputerChangedAddress: String {
        L10n.string(
            "ui.saved_computer_changed_address",
            fallback: "The saved computer changed. Check the address and try again.")
    }
    public static var savedComputerChangedConnection: String {
        L10n.string(
            "ui.saved_computer_changed_connection",
            fallback: "The saved computer changed. Check your connection and try again.")
    }
    public static var unlockIPhoneTryAgain: String {
        L10n.string("ui.unlock_iphone_try_again", fallback: "Unlock your iPhone and try again.")
    }
    public static var tempSpeakerSwitchDetail: String {
        L10n.string(
            "ui.temp_speaker_switch_detail",
            fallback: "The earlier speaker choice was temporary. In Audio output, choose iPhone media output "
                + "or another output, then change the microphone again.")
    }
    public static var tempSpeakerSwitchNotice: String {
        L10n.string("ui.temp_speaker_switch_notice", fallback: "Choose an audio output before changing microphones.")
    }
    /// Instruction for retrying a microphone connection after discovery moved the target.
    public static func micRetryRediscover(section: String, action: String) -> String {
        L10n.format(
            "ui.mic_retry_rediscover",
            fallback: "In %1$@, tap %2$@ and select your computer again.",
            section, action)
    }
    /// Instruction for retrying a microphone connection when a pasted draft is present.
    public static func micRetryClearPasted(action: String) -> String {
        L10n.format(
            "ui.mic_retry_clear_pasted",
            fallback: "To use your saved computer, clear the pasted link, then tap %1$@.",
            action)
    }
    /// Diagnostics-only local baseline header (fixed English for copied reports).
    public static func localOutputBaselineHeader(uptimeMs: Int64) -> String {
        "Local output baseline · phone uptime \(uptimeMs) ms"
    }
    public static var unavailableSuffix: String {
        L10n.string("ui.unavailable_suffix", fallback: " (unavailable)")
    }
    public static var inputHelpLEStereo: String {
        L10n.string(
            "ui.input_help_le_stereo",
            fallback: "LE Audio stereo playback selected. Switching mics briefly reconnects; echo reduction is off.")
    }
    public static var inputHelpLEMono: String {
        L10n.string(
            "ui.input_help_le_mono",
            fallback: "LE Audio mono playback selected. Switching mics briefly reconnects; echo reduction is off.")
    }
    public static var inputHelpSCO: String {
        L10n.string(
            "ui.input_help_sco",
            fallback: "Classic Bluetooth headset mics use mono voice audio. Choose the phone mic for stereo listening.")
    }
    public static var inputHelpMicrophoneOnly: String {
        L10n.string(
            "ui.input_help_microphone_only",
            fallback: "Switching microphones briefly reconnects the stream. "
                + "Echo reduction requires desktop audio and a microphone in the same session.")
    }
    public static var inputHelpDefault: String {
        L10n.string(
            "ui.input_help_default",
            fallback: "Switching microphones briefly reconnects the stream. "
                + "Use headphones, or try echo reduction when using the speaker.")
    }
    /// Suffix appended when microphone inputs could not be checked.
    public static var inputHelpUncheckedSuffix: String {
        L10n.string(
            "ui.input_help_unchecked_suffix",
            fallback: "\nCould not check microphone inputs. Tap Choose microphone input to retry.")
    }
    public static var resumeDuplex: String { L10n.string("ui.resume_duplex", fallback: "Resume listen & talk") }
    public static var connecting: String { L10n.string("ui.connecting", fallback: "Connecting…") }
    public static var reconnect: String { L10n.string("ui.reconnect", fallback: "Reconnect") }
    public static var keepPaused: String { L10n.string("ui.keep_paused", fallback: "Keep paused") }
    public static var selectedHeadset: String { L10n.string("ui.selected_headset", fallback: "selected headset") }
    /// Diagnostics-only fallback when crash information cannot be read (fixed English for crash reports).
    public static let crashInformationUnavailable = "Crash information unavailable."
    /// Diagnostics-only fallback when iOS has no retained crash record (fixed English for crash reports).
    public static let crashRecordUnavailable = "iOS has no retained MicDrop crash record."
    /// Status-card / discovery link to iOS Settings.
    public static var openSettings: String { L10n.string("ui.open_settings", fallback: "Open Settings") }
    /// Default notice for connection failures.
    public static var defaultFailureNotice: String { connectionFailed }

    /// Formats the computer destination line shown on the status card.
    public static func destinationComputer(host: String, port: Int) -> String {
        L10n.format("session.destination_computer", fallback: "Computer: %1$@:%2$@", host, String(port))
    }

    /// Collapsible section header text: two spaces, then `▾` (expanded) or `▸` (collapsed).
    public static func sectionHeader(_ title: String, expanded: Bool) -> String {
        title + (expanded ? "  ▾" : "  ▸")
    }

    // MARK: Advanced section: phone settings exchange v1

    /// Phone-local opt-in label for desktop-managed phone settings.
    public static var allowWindowsSettings: String {
        L10n.string("ui.allow_windows_settings", fallback: "Allow computer to change phone settings")
    }
    /// Concise inline caption for desktop-managed phone settings.
    public static var allowWindowsSettingsHelp: String {
        L10n.string(
            "ui.allow_windows_settings_help",
            fallback: "Lets your paired computer adjust audio preferences, output, and mute while connected. "
                + "Pairing and mic consent stay on this iPhone (iOS does not allow volume control).")
    }
    /// Full iPhone scope & unmute details shown via Learn more.
    public static var allowWindowsSettingsDetails: String {
        L10n.string(
            "ui.allow_windows_settings_details",
            fallback: "While connected, your paired computer can adjust Audio and Advanced preferences, audio output, "
                + "Play desktop audio, and microphone mute. Pairing and microphone consent stay on this iPhone. An "
                + "audio output change applies at once when desktop audio uses media output. To apply settings "
                + "marked for the next connection, tap Stop, then Reconnect. Use Connect for a new link. "
                + "Your computer can unmute the microphone only after it has been on during "
                + "this connection and while microphone access is allowed; while MicDrop is in the background, only "
                + "if it was kept active while muted. iOS does not let apps set the iPhone volume. These controls "
                + "are unavailable while paused or disconnected.")
    }
    /// Error shown when the phone-settings opt-in file could not be written.
    public static var allowWindowsSettingsSaveFailed: String {
        L10n.string("ui.allow_windows_settings_save_failed", fallback: "Could not save this setting. Try again.")
    }
    /// Button that opens the Connection settings sheet.
    public static var connectionSettings: String {
        L10n.string("ui.connection_settings", fallback: "Connection settings")
    }

    // MARK: Status card

    public static var statusLocalTest: String { L10n.string("ui.status_local_test", fallback: "Local audio test") }
    public static var statusConnecting: String { L10n.string("ui.status_connecting", fallback: "Connecting") }
    public static var statusMicrophonePermission: String {
        L10n.string("ui.status_microphone_permission", fallback: "Microphone permission")
    }
    public static var statusInputPermission: String {
        L10n.string("ui.status_input_permission", fallback: "Input permission")
    }
    public static var statusPairing: String { L10n.string("ui.status_pairing", fallback: "Pairing with computer") }
    public static var statusDeviceAttention: String {
        L10n.string("ui.status_device_attention", fallback: "Device selection needs attention")
    }
    public static var statusConnected: String { L10n.string("ui.status_connected", fallback: "Connected") }
    public static var statusReady: String { L10n.string("ui.status_ready", fallback: "Ready") }
    /// Status text while the local output probe runs.
    public static var statusProbeRunning: String {
        L10n.string("ui.status_probe_running", fallback: "Tap Play click in Diagnostics. Stop ends the test.")
    }
    public static var statusProbeStopping: String {
        L10n.string("ui.status_probe_stopping", fallback: "The local output test is stopping. Try again in a moment.")
    }
    public static var statusMicrophonePermissionText: String {
        L10n.string(
            "ui.status_microphone_permission_text",
            fallback: "Allow microphone access to continue, or Stop to cancel.")
    }
    public static var statusInputPermissionText: String {
        L10n.string(
            "ui.status_input_permission_text",
            fallback: "Allow the requested permissions to change input, or Stop to cancel.")
    }
    public static var statusStopped: String { L10n.string("ui.status_stopped", fallback: "Stopped.") }
    /// Status text for a paused playback session while the action bar offers Reconnect.
    public static var statusPausedReconnect: String {
        L10n.format(
            "ui.status_paused_reconnect",
            fallback: "Paused. Tap %1$@ here or Play in the media controls.",
            reconnect)
    }
    /// Status text for a paused playback session when discovery is offered to find a moved computer.
    public static var statusPausedFind: String {
        L10n.format("ui.status_paused_find", fallback: "Paused. Tap %1$@, then select your computer.", findWindows)
    }
    /// Short paused status line without a retry prompt.
    public static var statusPausedShort: String { L10n.string("ui.status_paused_short", fallback: "Paused.") }
    /// Status text when the paused session does not match the saved connection.
    public static var statusPausedDifferentConnection: String {
        L10n.string(
            "ui.status_paused_different_connection",
            fallback: "Paused. The saved connection differs from this session.")
    }
    /// Status text while media Play checks the saved computer before resuming.
    public static var statusCheckingSaved: String {
        L10n.string(
            "ui.status_checking_saved",
            fallback: "Checking the saved computer before resuming playback.")
    }
    /// Formats the idle status text summarizing the active control choices.
    public static func statusIdle(controls: String) -> String {
        L10n.format("ui.status_idle", fallback: "%1$@\nConnect uses these options.", controls)
    }

    // MARK: LAN discovery

    public enum Discovery {
        public static var looking: String {
            L10n.string("discovery.looking", fallback: "Looking for computers on your local network…")
        }
        public static var previousStopping: String {
            L10n.string(
                "discovery.previous_stopping",
                fallback: "The previous search is stopping. Tap Find again in a moment.")
        }
        public static var finished: String {
            L10n.string(
                "discovery.finished",
                fallback: "Search finished. Tap Find again to refresh. QR or paste also work.")
        }
        public static var noneFound: String {
            L10n.string(
                "discovery.none_found",
                fallback: "No computers found. Check that both devices share the same Wi-Fi and firewall access "
                    + "is allowed. QR or paste still work.")
        }
        public static var userStopped: String {
            L10n.string("discovery.user_stopped", fallback: "Search stopped. Tap Find again to refresh.")
        }
        public static var browserStopped: String {
            L10n.string("discovery.browser_stopped", fallback: "Discovery stopped. Tap Find to try again.")
        }
        public static var select: String {
            L10n.string(
                "discovery.select",
                fallback: "Select your computer below. Its identity will be checked when connecting.")
        }
        public static var unresolved: String {
            L10n.string(
                "discovery.unresolved",
                fallback: "A computer address could not be resolved. Still searching. "
                    + "You can also scan a QR code or paste an invitation.")
        }
        public static var startFailed: String {
            L10n.string(
                "discovery.start_failed",
                fallback: "Local network discovery could not start. Try again, or use QR/paste.")
        }
        public static var couldNotStart: String {
            L10n.string(
                "discovery.could_not_start",
                fallback: "iOS could not start local network discovery. Check network access, or use QR/paste.")
        }
        public static var localNetworkPrompt: String {
            L10n.format(
                "discovery.local_network_prompt",
                fallback: "Allow Local Network access for MicDrop. If you declined, tap %1$@ to turn it on.",
                Strings.openSettings)
        }
        public static var blocked: String {
            L10n.format(
                "discovery.blocked",
                fallback: "Tap %1$@ and turn on Local Network for MicDrop. Then tap %2$@ again.",
                Strings.openSettings, Strings.findWindows)
        }
    }

    // MARK: Info.plist usage descriptions (fixed English fallbacks)

    public enum UsageDescription {
        public static let camera = "MicDrop uses the camera only to scan the desktop pairing QR code."
        public static let localNetwork = "MicDrop finds and connects to your paired computer on this network."
    }
}
