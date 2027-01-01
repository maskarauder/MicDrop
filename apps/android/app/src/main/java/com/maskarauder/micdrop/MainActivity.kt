// SPDX-License-Identifier: MPL-2.0
package com.maskarauder.micdrop

import android.app.AlertDialog
import android.Manifest
import android.content.pm.PackageManager
import android.content.BroadcastReceiver
import android.content.ComponentName
import android.content.Context
import android.content.Intent
import android.content.IntentFilter
import android.content.ServiceConnection
import android.content.res.ColorStateList
import android.graphics.Color
import android.graphics.Typeface
import android.graphics.drawable.GradientDrawable
import android.media.AudioFocusRequest
import android.media.AudioManager
import android.os.Build
import android.os.Bundle
import android.os.Handler
import android.os.IBinder
import android.os.Looper
import android.util.TypedValue
import android.view.Gravity
import android.view.MotionEvent
import android.view.View
import android.view.WindowInsets
import android.view.WindowManager
import android.widget.Button
import android.widget.CheckBox
import android.widget.EditText
import android.widget.ImageView
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.SeekBar
import android.widget.TextView
import android.widget.Toast
import androidx.activity.ComponentActivity
import androidx.activity.SystemBarStyle
import androidx.activity.enableEdgeToEdge
import androidx.activity.result.contract.ActivityResultContracts
import androidx.core.view.doOnPreDraw
import androidx.core.view.isGone
import com.google.zxing.client.android.Intents
import com.journeyapps.barcodescanner.ScanContract
import com.journeyapps.barcodescanner.ScanIntentResult
import com.journeyapps.barcodescanner.ScanOptions

open class MainActivity : ComponentActivity() {
    private val handler = Handler(Looper.getMainLooper())
    private var activeDialog: AlertDialog? = null
    private var audioMenu: AudioDeviceMenu<*>? = null
    private var voiceConfirmDialog: AlertDialog? = null
    private lateinit var audioManager: AudioManager
    private val localFocus = LocalOutputFocus<AudioFocusRequest>(
        create = { onLoss ->
            AudioFocusRequest.Builder(AudioManager.AUDIOFOCUS_GAIN)
                .setAudioAttributes(PlaybackEnvironment.attributes())
                .setOnAudioFocusChangeListener({ change ->
                    if (change != AudioManager.AUDIOFOCUS_GAIN) onLoss()
                }, handler).build()
        },
        request = { audioManager.requestAudioFocus(it) == AudioManager.AUDIOFOCUS_REQUEST_GRANTED },
        abandon = { audioManager.abandonAudioFocusRequest(it) }
    )
    private lateinit var scrollView: ScrollView
    private lateinit var contentLayout: LinearLayout
    private lateinit var statusCard: LinearLayout
    private lateinit var statusBadge: LinearLayout
    private lateinit var statusDot: View
    private lateinit var statusView: TextView
    private lateinit var statusTitle: TextView
    private lateinit var quickListenButton: Button
    private lateinit var quickMicButton: Button
    private lateinit var diagnosticsView: TextView
    private lateinit var outputEnabled: CheckBox
    private lateinit var microphoneEnabled: CheckBox
    private lateinit var echoCancellation: CheckBox
    private lateinit var noiseReduction: CheckBox
    private lateinit var processingHelp: TextView
    private lateinit var outputHelp: TextView
    private lateinit var microphoneToggleHelp: TextView
    private lateinit var outputSettingsButton: Button
    private lateinit var outputDeviceButton: Button
    private lateinit var outputActionButton: Button
    private var selectedOutput = rememberedOutput ?: if (MicrophoneService.lastView.ownsSession)
        MicrophoneService.lastView.session.outputSelection else PlaybackService.lastView.outputSelection
    private lateinit var volume: SeekBar
    private lateinit var volumeLabel: TextView
    private val playbackVolume = PlaybackVolume()
    private var volumeAllowed = true
    private var volumeOutput: OutputSelection? = null
    private lateinit var connectionSection: SettingsSection
    private lateinit var outputSection: SettingsSection
    private lateinit var microphoneSection: SettingsSection
    private lateinit var advancedSection: SettingsSection
    private lateinit var diagnosticsSection: SettingsSection
    private var listeningGuideBody: View? = null
    private var microphoneGuideBody: View? = null
    private var preferences = AudioPreferences()
    // AppFunctions can edit the next connection without reopening this activity.
    private val audioSettingsChanged = android.content.SharedPreferences.OnSharedPreferenceChangeListener { _, key ->
        if (screenVisible && !isDestroyed && !isFinishing &&
            (key == "microphoneEnabled" || key == "outputEnabled") &&
            !microphoneView.ownsSession && !sessionView.retained) updateControls()
    }
    private var renderingControls = false
    private var idleMessage: String? = null
    private var routeBlockedConnect = false
    private var liveOutputWarning: LiveOutputWarning? = null
    private lateinit var stopButton: Button
    private lateinit var pauseButton: Button
    private lateinit var connectButton: Button
    private lateinit var scanButton: Button
    private var shareDesktopButton: Button? = null
    private lateinit var desktopAppLink: TextView
    private var scanButtonEmphasized: Boolean? = null
    private lateinit var scanStatusView: TextView
    private lateinit var clearScanButton: TextView
    private var scannedInvitation: ScannedInvitation? = null
    private var playbackFailureAtScan: String? = null
    private val scanExpiry = Runnable { refreshScannedCode() }
    private var scanResultToast: Toast? = null
    private lateinit var discoveryButton: Button
    private lateinit var discoveryStatusView: TextView
    private lateinit var discoveryList: LinearLayout
    private lateinit var lanDiscovery: LanDiscovery
    private var discoveryView = DiscoveryView()
    private val discoveryPrompt = DiscoveryPrompt<AlertDialog>()
    private var pendingScan: ScanIntentResult? = null
    private var screenResumed = false
    private var pendingVoiceCommand: VoiceCommandHandoff.Command? = null
    private val cancelVoiceSetup: () -> Boolean = { cancelPendingSetup() }
    private val voiceCommandRunner = object : Runnable {
        override fun run() {
            val command = pendingVoiceCommand ?: return
            if (command.expired()) {
                pendingVoiceCommand = null
                updateControls()
                return
            }
            if (!screenResumed || playback == null || microphone == null ||
                (savedState.working && !savedState.pairing)) {
                handler.postDelayed(this, 50)
                return
            }
            pendingVoiceCommand = null
            executeVoiceCommand(command)
        }
    }
    private val scanLauncher = registerForActivityResult(ScanContract()) { result ->
        pendingScan = result
        // Results can arrive during onStart, before the screen is visible and
        // before service binding completes. Scanning only stages an invitation.
        // Connect remains the explicit network action.
        if (screenResumed) consumeScanResult()
    }
    private lateinit var forgetButton: Button
    private lateinit var cancelPairButton: Button
    private lateinit var addressButton: Button
    private lateinit var savedView: TextView
    private lateinit var savedConnections: SavedConnections
    private var savedState = SavedConnectionView()
    private var restoredMatch: Boolean? = null
    private var receivedSavedView = false
    private var hasRestoredSectionState = false
    private var userToggledConnection = false
    private var autoCollapsedConnection = false
    private val pairingConnect = PairingConnectIntent()
    private var pairingConsent: ConnectionConsent? = null
    private val savedObserver: (SavedConnectionView) -> Unit = { state ->
        val newFailure = receivedSavedView && state.pairingFailure != null &&
            state.pairingFailure.id != savedState.pairingFailure?.id
        idleMessage = state.idleMessageAfter(savedState, idleMessage)
        receivedSavedView = true
        savedState = state
        restoredMatch = playback?.restoredPlaybackMatch(savedState)
        setStatusNote(savedView, AppStrings.renderSavedMessage(this, state))
        if (!autoCollapsedConnection && !state.working) {
            autoCollapsedConnection = true
            if (shouldAutoCollapseConnection(state.paired, userToggledConnection, hasRestoredSectionState)) {
                connectionSection.expand(false)
            }
        }
        if (state.available && ::invitationInput.isInitialized) invitationInput.error = null
        updateControls()
        consumeApprovedPairing()
        if (newFailure) showConnectionNotice()
    }
    private lateinit var invitationInput: EditText
    private lateinit var copyButton: Button
    private lateinit var localButton: Button
    private lateinit var clickButton: Button
    private lateinit var fastRecovery: CheckBox
    private lateinit var adaptiveJitterHold: CheckBox
    private lateinit var keepMicrophoneActive: CheckBox
    private lateinit var allowWindowsSettings: CheckBox
    private lateinit var microphoneInputButton: Button
    private lateinit var microphoneInputHelp: TextView
    private lateinit var leStereoPlayback: CheckBox
    private var microphone: MicrophoneService? = null
    private var microphoneBound = false
    private var microphoneView = MicrophoneService.lastView
    private var selectedMicrophone = rememberedInput ?: microphoneView.input
    private val inputDevices: (List<RemovedAudioPort>) -> Unit = { removed ->
        if (screenVisible && removed.isNotEmpty()) {
            // While permission or pairing is pending, redraw skips the idle
            // settings reload. Invalidate the pending choice as well as the
            // next connection. The service manages its own live route.
            audioMenu?.devicesRemoved(removed)
            rememberedInput = rememberedInput?.afterRemoval(removed)
            rememberedOutput = rememberedOutput?.afterRemoval(removed)
            if (!microphoneView.ownsSession) {
                selectedMicrophone = selectedMicrophone.afterRemoval(removed)
                if (!sessionView.retained) selectedOutput = selectedOutput.afterRemoval(removed)
            }
            // A duplex input switch can also be waiting for permission to
            // resume media output. Do not change the service's live choice.
            pendingInputChoice = pendingInputChoice?.let {
                it.copy(selection = it.selection.afterRemoval(removed),
                    outputRemoved = it.outputRemoved || selectedOutput.lostPort(removed))
            }
            pendingOutputPermission = pendingOutputPermission?.let { it.copy(selection = it.selection.afterRemoval(removed)) }
        }
        playbackVolume.interruptTouch()
        if (screenVisible) updateControls()
    }
    private var receivedMicrophoneView = false
    private var pendingMicrophoneText: String? = null
    private var pendingMicrophoneMode = StreamMode.MICROPHONE
    private var pendingMicrophoneConsent: ConnectionConsent? = null
    private var microphoneRetry: MicrophoneRetry? = null
    private var microphonePermissionReady = false
    private var pendingInputChoice: PendingInputChoice? = null
    private var inputChoiceReady = false
    private enum class OutputPermissionAction { SELECT, CONNECT, RESUME_DUPLEX }
    private data class PendingOutputPermission(val selection: OutputSelection, val scope: OutputPermissionScope,
        val action: OutputPermissionAction, val text: String? = null, val reconnect: Boolean = false,
        val consent: ConnectionConsent? = null, val voiceResume: Boolean = false)
    private var pendingOutputPermission: PendingOutputPermission? = null
    private var outputPermissionReady = false
    private val outputPermission = registerForActivityResult(ActivityResultContracts.RequestMultiplePermissions()) {
        val pending = pendingOutputPermission ?: return@registerForActivityResult
        val denial = OutputPermissions.denial(pending.selection.kind, ::permissionGranted)
        if (denial != null) {
            pendingOutputPermission = null; outputPermissionReady = false
            showOutputDenial(pending, denial)
        } else { outputPermissionReady = true; consumeOutputPermission() }
    }
    private val inputChoicePermission = registerForActivityResult(ActivityResultContracts.RequestMultiplePermissions()) {
        val pending = pendingInputChoice ?: return@registerForActivityResult
        val denial = pending.denial(microphoneView.mode, selectedOutput.kind, ::permissionGranted)
        if (denial != null) {
            pendingInputChoice = null; inputChoiceReady = false
            // Stop or input loss can end the session behind the permission dialog.
            if (pending.matches(microphone?.inputActionToken())) showConnectionFailure(denial)
            updateControls()
        } else { inputChoiceReady = true; consumeInputChoice() }
    }
    private val microphonePermission = registerForActivityResult(ActivityResultContracts.RequestMultiplePermissions()) {
        val text = pendingMicrophoneText ?: return@registerForActivityResult
        // A headset may need only Nearby Devices after microphone consent was
        // granted earlier. The result map contains only permissions requested
        // this time; check the complete current requirements instead.
        val denial = MicrophonePermissions.startDenial(selectedMicrophone.kind, ::permissionGranted)
        if (denial != null) {
            clearPendingMicrophone()
            showMicrophoneDenial(text, denial)
        } else { microphonePermissionReady = true; consumeMicrophonePermission() }
    }
    private var localProbe: LocalOutputProbe? = null
    private var localBaseline: OutputSnapshot? = null
    private var latestDiagnostics: String? = null
    private val reportCopy by lazy { StoredReports.copies.Selection(StoredReports.stream(this)) }
    private var playback: PlaybackService? = null
    private var bound = false
    private var pendingConnect = false
    private var sessionView = PlaybackService.lastView
    private var showingMicrophone = microphoneView.ownsSession || microphoneEndCards.matches(microphoneView.session, sessionView)
    // An ended microphone card can outlive service ownership. Keep controls tied to the live owner.
    private val displayedSession: SessionView
        get() = if (microphoneView.ownsSession || showingMicrophone) microphoneView.session else sessionView
    private var receivedSessionView = false
    private var screenVisible = false
    private var connectionToast: Toast? = null
    private var invitationToast: Toast? = null
    private var generation = 0

    private val sessionObserver: (SessionView) -> Unit = { view ->
        val newFailure = receivedSessionView && view.failureId != null && view.failureId != sessionView.failureId
        if (view.replacesInvitationWarning(sessionView)) clearInvitationWarning()
        receivedSessionView = true
        sessionView = view; pendingConnect = false
        restoredMatch = playback?.restoredPlaybackMatch(savedState)
        if (view.retained && !microphoneView.ownsSession) {
            selectedOutput = view.outputSelection; rememberedOutput = selectedOutput
        }
        if (view.retained || newFailure || !microphoneEndCards.matches(microphoneView.session, view)) {
            if (!microphoneView.ownsSession) showingMicrophone = false
        }
        if (localProbe == null && !microphoneView.ownsSession && !showingMicrophone) {
            latestDiagnostics = view.diagnostics ?: latestDiagnostics
        }
        updateControls()
        consumeOutputPermission()
        if (newFailure) showConnectionNotice()
    }
    private val microphoneObserver: (MicrophoneView) -> Unit = { view ->
        val wasBusy = receivedMicrophoneView && microphoneView.ownsSession
        val failure = receivedMicrophoneView && view.session.failureId != null && view.session.failureId != microphoneView.session.failureId
        receivedMicrophoneView = true; microphoneView = view
        if (view.ownsSession) {
            selectedMicrophone = view.input; rememberedInput = view.input
            selectedOutput = view.session.outputSelection; rememberedOutput = selectedOutput
        }
        val restoring = microphoneEndCards.matches(view.session, sessionView)
        if ((view.ownsSession || wasBusy || failure || restoring) && !sessionView.retained) {
            showingMicrophone = true
            latestDiagnostics = view.session.diagnostics ?: latestDiagnostics
        } else {
            showingMicrophone = false
        }
        updateControls()
        consumeOutputPermission()
        if (failure) showConnectionNotice()
    }
    private val microphoneConnection = object : ServiceConnection {
        override fun onServiceConnected(name: ComponentName, binder: IBinder) {
            microphone = (binder as MicrophoneService.LocalBinder).service
            microphone?.observe(microphoneObserver)
            consumeMicrophonePermission()
            consumeInputChoice()
            consumeOutputPermission()
            consumeApprovedPairing()
        }
        override fun onServiceDisconnected(name: ComponentName) {
            microphone = null
            microphoneObserver(MicrophoneView(SessionView(SessionPhase.ENDED, "Microphone service disconnected. Open MicDrop to start it again.",
                uiMessage = UiText.Res(R.string.mic_service_disconnected))))
        }
    }
    private val serviceConnection = object : ServiceConnection {
        override fun onServiceConnected(name: ComponentName, binder: IBinder) {
            playback = (binder as PlaybackService.LocalBinder).service
            playback?.observe(sessionObserver)
            consumeOutputPermission()
            consumeApprovedPairing()
        }
        override fun onServiceDisconnected(name: ComponentName) {
            playback = null; pendingConnect = false
            sessionObserver(SessionView(SessionPhase.ENDED, "Playback service disconnected. Wait for your computer to end the session, then use Reconnect.",
                uiMessage = UiText.Retryable(R.string.playback_service_disconnected_action,
                    R.string.playback_service_disconnected_no_action, defaultIsReconnect = true)))
        }
    }

    private val noisyReceiver = object : BroadcastReceiver() {
        override fun onReceive(context: Context?, intent: Intent?) { stopLocalPlayback() }
    }
    override fun onCreate(savedInstanceState: Bundle?) {
        enableEdgeToEdge(
            statusBarStyle = SystemBarStyle.dark(Color.TRANSPARENT),
            navigationBarStyle = SystemBarStyle.dark(Color.TRANSPARENT),
        )
        super.onCreate(savedInstanceState)
        latestDiagnostics = reportCopy.text
        audioManager = getSystemService(AudioManager::class.java)
        preferences = AppAudioSettings.load(this)
        if (rememberedOutput == null && !selectedOutput.explicit && !sessionView.retained && !microphoneView.ownsSession)
            selectedOutput = AppAudioSettings.output(this)
        if (rememberedInput == null && !microphoneView.ownsSession)
            selectedMicrophone = AppAudioSettings.input(this)
        selectedMicrophone = selectedMicrophone.copy(leStereo = preferences.leStereo)
        savedInstanceState?.getString("microphoneKind")?.let { kind ->
            runCatching { MicrophoneSelection(MicrophoneKind.valueOf(kind),
                savedInstanceState.getInt("microphoneDeviceId"), savedInstanceState.getInt("microphoneDeviceType"),
                savedInstanceState.getBoolean("microphoneLeStereo", true)) }
                .getOrNull()?.let { restored ->
                    // Keep an in-process identity across rotation; the bundle
                    // stores only the selector's existing kind/port/profile.
                    val original = selectedMicrophone
                    val remembered = MicrophoneRouting.refresh(this, original) ?: original
                    if (restored.sameDevice(original) || restored.sameDevice(remembered))
                        selectedMicrophone = restored.copy(headsetEndpoint = remembered.headsetEndpoint)
                }
        }
        savedConnections = SavedConnections.get(applicationContext)
        lanDiscovery = LanDiscovery.get(applicationContext)
        volumeControlStream = AudioManager.STREAM_MUSIC

        createLayout(savedInstanceState)
        VoiceSessionBridge.handoff.register(cancelVoiceSetup, localOutputTest = { localProbe != null }) {
            awaitingVoiceStart || voiceConfirmDialog != null || connectionSetupPending()
        }
        updateControls()
        if (savedInstanceState == null) receiveVoiceCommand(intent)
    }

    override fun onNewIntent(intent: Intent) {
        super.onNewIntent(intent)
        receiveVoiceCommand(intent)
    }

    private fun createLayout(savedState: Bundle?) {
        hasRestoredSectionState = savedState != null
        val spacing = dp(16)
        val root = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            setPadding(spacing, spacing, spacing, spacing)
            setOnApplyWindowInsetsListener { view, insets ->
                val bars = insets.getInsets(
                    WindowInsets.Type.systemBars() or WindowInsets.Type.displayCutout() or WindowInsets.Type.ime()
                )
                view.setPadding(spacing + bars.left, spacing + bars.top,
                    spacing + bars.right, spacing + bars.bottom)
                insets
            }
        }
        val content = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL }.also { contentLayout = it }
        val headerRow = LinearLayout(this).apply {
            orientation = LinearLayout.HORIZONTAL
            gravity = Gravity.CENTER_VERTICAL
        }
        val brandBadge = ImageView(this).apply {
            setImageResource(R.drawable.ic_brand_mark)
            scaleType = ImageView.ScaleType.FIT_CENTER
            setPadding(dp(7), dp(7), dp(7), dp(7))
            background = GradientDrawable().apply {
                setColor(getColor(R.color.surface))
                setStroke(dp(1), getColor(R.color.surface_border))
                cornerRadius = dp(10).toFloat()
            }
            importantForAccessibility = View.IMPORTANT_FOR_ACCESSIBILITY_NO
        }
        headerRow.addView(brandBadge, LinearLayout.LayoutParams(dp(36), dp(36)).apply { marginEnd = dp(10) })
        headerRow.addView(TextView(this).apply {
            setText(R.string.title); textSize = 26f
            setTextColor(getColor(R.color.accent))
            typeface = Typeface.create("sans-serif-medium", Typeface.NORMAL)
            isAccessibilityHeading = true
        })
        content.addView(headerRow)
        content.addView(help(R.string.subtitle).apply { setPadding(0, dp(4), 0, dp(14)) })

        val status = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            background = getDrawable(R.drawable.settings_card)
            setPadding(dp(14), dp(14), dp(14), dp(14))
        }.also { statusCard = it }
        statusDot = View(this).apply {
            background = GradientDrawable().apply { shape = GradientDrawable.OVAL }
            importantForAccessibility = View.IMPORTANT_FOR_ACCESSIBILITY_NO
        }
        statusTitle = TextView(this).apply {
            textSize = 14.5f
            typeface = Typeface.create("sans-serif-medium", Typeface.NORMAL)
            setTextColor(getColor(R.color.accent))
            isAccessibilityHeading = true
        }
        statusBadge = LinearLayout(this).apply {
            orientation = LinearLayout.HORIZONTAL
            gravity = Gravity.CENTER_VERTICAL
            setPaddingRelative(dp(10), dp(5), dp(12), dp(5))
            addView(statusDot, LinearLayout.LayoutParams(dp(8), dp(8)).apply { marginEnd = dp(7) })
            addView(statusTitle)
        }
        status.addView(statusBadge, LinearLayout.LayoutParams(LinearLayout.LayoutParams.WRAP_CONTENT, LinearLayout.LayoutParams.WRAP_CONTENT))
        statusView = TextView(this).apply {
            textSize = 15f
            setTextColor(getColor(R.color.text_primary))
            setPadding(0, dp(10), 0, 0)
        }
        status.addView(statusView)
        val quickRow = object : LinearLayout(this) {
            override fun onMeasure(widthMeasureSpec: Int, heightMeasureSpec: Int) {
                // Include the drawable and padding. Large text and split-screen can each exhaust a half row.
                fun required(button: Button) = button.paint.measureText(button.text.toString()) +
                    button.compoundPaddingLeft + button.compoundPaddingRight
                val widest = maxOf(required(quickListenButton), required(quickMicButton))
                val stack = MeasureSpec.getMode(widthMeasureSpec) != MeasureSpec.UNSPECIFIED &&
                    widest * 2 + dp(12) > MeasureSpec.getSize(widthMeasureSpec)
                val direction = if (stack) VERTICAL else HORIZONTAL
                if (direction != orientation) {
                    orientation = direction
                    for (button in listOf(quickListenButton, quickMicButton)) {
                        (button.layoutParams as LayoutParams).apply {
                            width = if (stack) LayoutParams.MATCH_PARENT else 0
                            weight = if (stack) 0f else 1f
                            marginEnd = if (!stack && button === quickListenButton) dp(6) else 0
                            marginStart = if (!stack && button === quickMicButton) dp(6) else 0
                            topMargin = if (stack && button === quickMicButton) dp(8) else 0
                        }
                    }
                }
                super.onMeasure(widthMeasureSpec, heightMeasureSpec)
            }
        }.apply {
            orientation = LinearLayout.HORIZONTAL
            setPadding(0, dp(12), 0, 0)
        }
        quickListenButton = Button(this).apply {
            isAllCaps = false; textSize = 13.5f; minHeight = dp(48); minWidth = 0; setSingleLine(false)
            contentDescription = getString(R.string.enable_audio)
            gravity = Gravity.CENTER
            typeface = Typeface.create("sans-serif-medium", Typeface.NORMAL)
            setPadding(dp(12), dp(8), dp(12), dp(8))
            stateListAnimator = null
            setOnClickListener { if (outputEnabled.isEnabled) changeOutput(!outputEnabled.isChecked) }
        }
        quickMicButton = Button(this).apply {
            isAllCaps = false; textSize = 13.5f; minHeight = dp(48); minWidth = 0; setSingleLine(false)
            contentDescription = getString(R.string.enable_microphone)
            gravity = Gravity.CENTER
            typeface = Typeface.create("sans-serif-medium", Typeface.NORMAL)
            setPadding(dp(12), dp(8), dp(12), dp(8))
            stateListAnimator = null
            setOnClickListener { if (microphoneEnabled.isEnabled) changeMicrophone(!microphoneEnabled.isChecked) }
        }
        quickRow.addView(quickListenButton, LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f).apply { marginEnd = dp(6) })
        quickRow.addView(quickMicButton, LinearLayout.LayoutParams(0, LinearLayout.LayoutParams.WRAP_CONTENT, 1f).apply { marginStart = dp(6) })
        status.addView(quickRow, LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT))
        outputActionButton = button(R.string.use_phone_speaker) { changeOutputFromStatus() }.apply {
            visibility = View.GONE
        }
        status.addView(outputActionButton, stackedButtonParams(top = dp(10)))
        content.addView(status, LinearLayout.LayoutParams(-1, -2).apply { bottomMargin = dp(8) })

        val actionBar = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            setPadding(0, dp(10), 0, 0)
        }
        actionBar.addView(View(this).apply {
            setBackgroundColor(getColor(R.color.surface_border))
        }, LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, dp(1)).apply { bottomMargin = dp(10) })
        val actions = LinearLayout(this).apply { orientation = LinearLayout.HORIZONTAL }
        connectButton = button(R.string.connect) { connectSelected() }.also { stylePrimaryButton(it) }
        // The button can be enabled for a voice start before either service has bound.
        stopButton = button(R.string.stop) { VoiceSessionBridge.executeFromAppFunction(this, VoiceCommandAction.STOP) }
            .also { styleDestructiveButton(it) }
        actions.addView(connectButton, LinearLayout.LayoutParams(0, -2, 1f).apply { marginEnd = dp(5) })
        actions.addView(stopButton, LinearLayout.LayoutParams(0, -2, 1f).apply { marginStart = dp(5) })
        actionBar.addView(actions)
        pauseButton = button(R.string.pause) { playback?.pauseFromActivity() }
        actionBar.addView(pauseButton, stackedButtonParams(top = dp(8)))
        root.addView(actionBar)

        val sections = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL; setPadding(0, dp(8), 0, 0) }
        connectionSection = SettingsSection(this, getString(R.string.connection_setup),
            savedState?.getBoolean("section.connection") ?: true,
            hideSummaryWhenExpanded = true,
            onUserToggle = { userToggledConnection = true })
        outputSection = SettingsSection(this, getString(R.string.audio_output),
            savedState?.getBoolean("section.output") ?: false)
        microphoneSection = SettingsSection(this, getString(R.string.microphone),
            savedState?.getBoolean("section.microphone") ?: false)
        advancedSection = SettingsSection(this, getString(R.string.advanced),
            savedState?.getBoolean("section.advanced") ?: false)
        diagnosticsSection = SettingsSection(this, getString(R.string.diagnostics),
            savedState?.getBoolean("section.diagnostics") ?: false)
        for (section in listOf(connectionSection, outputSection, microphoneSection, advancedSection, diagnosticsSection)) sections.addView(section)

        savedView = help().apply { visibility = View.GONE }
        desktopAppLink = linkButton(R.string.desktop_app_link) { if (it.isEnabled) openDesktopAppPage() }.apply {
            minHeight = dp(48)
            setTextColor(ColorStateList(
                arrayOf(intArrayOf(android.R.attr.state_enabled), intArrayOf()),
                intArrayOf(getColor(R.color.accent), getColor(R.color.text_secondary))))
        }
        scanButton = button(R.string.scan_pairing) { scanPairing() }
        scanStatusView = help().apply { visibility = View.GONE }
        clearScanButton = linkButton(R.string.scan_clear) { clearScan() }
            .apply { visibility = View.GONE; minHeight = dp(48) }
        discoveryButton = button(R.string.find_windows) {
            clearMicrophoneRetry()
            if (discoveryView.searching) lanDiscovery.stop() else lanDiscovery.start(::renderDiscovery)
        }
        discoveryStatusView = help().apply { visibility = View.GONE }
        discoveryList = LinearLayout(this).apply { orientation = LinearLayout.VERTICAL }
        invitationInput = EditText(this).apply {
            setHint(R.string.invitation_hint)
            background = getDrawable(R.drawable.input_field_bg)
            setPadding(dp(12), dp(12), dp(12), dp(12))
            val states = arrayOf(intArrayOf(android.R.attr.state_enabled), intArrayOf())
            val disabled = getColor(R.color.text_disabled)
            setTextColor(ColorStateList(states,
                intArrayOf(getColor(R.color.text_primary), disabled)))
            setHintTextColor(ColorStateList(states,
                intArrayOf(getColor(R.color.text_secondary), disabled)))
            inputType = android.text.InputType.TYPE_CLASS_TEXT or android.text.InputType.TYPE_TEXT_FLAG_MULTI_LINE or
                android.text.InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS or
                android.text.InputType.TYPE_TEXT_VARIATION_VISIBLE_PASSWORD
            imeOptions = android.view.inputmethod.EditorInfo.IME_FLAG_NO_PERSONALIZED_LEARNING
            maxLines = 3
            filters = arrayOf(android.text.InputFilter.LengthFilter(4096))
            importantForAutofill = View.IMPORTANT_FOR_AUTOFILL_NO_EXCLUDE_DESCENDANTS
            isSaveEnabled = false
            addTextChangedListener(object : android.text.TextWatcher {
                override fun beforeTextChanged(s: CharSequence?, start: Int, count: Int, after: Int) {}
                override fun onTextChanged(s: CharSequence?, start: Int, before: Int, count: Int) {
                    if (before != 0 || count != 0) {
                        clearInvitationWarning()
                    }
                    // Manual edits supersede a scan, even if the user then deletes the edit.
                    if (before != 0 || count != 0) {
                        // onStop also clears this field. Keep a discovery reminder through
                        // a Settings visit, but never tell someone to clear an empty field.
                        if (microphoneRetry == MicrophoneRetry.CLEAR_PASTE && s.isNullOrBlank()) {
                            clearMicrophoneRetry(keepDenial = true)
                        } else if (screenVisible) clearMicrophoneRetry()
                    }
                    clearScan()
                    if (error != null && !s.isNullOrBlank()) error = null
                    if (::fastRecovery.isInitialized && !renderingControls) updateControls()
                }
                override fun afterTextChanged(s: android.text.Editable?) {}
            })
        }
        cancelPairButton = button(R.string.cancel_pairing) { pairingConnect.cancel(); savedConnections.cancelPairing() }
            .also { styleDestructiveButton(it) }
        addressButton = button(R.string.change_address) { changeAddress() }
        forgetButton = button(R.string.forget_connection) {
            pairingConnect.cancel()
            if (sessionView.phase == SessionPhase.PAUSED) playback?.stopFromActivity()
            PausedPlayback.clear(this@MainActivity)
            clearScan()
            clearDiscovery()
            savedConnections.forget()
        }.also { styleDestructiveButton(it) }
        val guides = SetupGuideSelection(this)
        connectionSection.body.apply {
            addView(savedView)
            addView(help(R.string.connection_help))
            addView(desktopAppLink)
            addView(scanButton, stackedButtonParams(top = dp(6)))
            addView(scanStatusView)
            addView(clearScanButton)
            listeningGuideBody = addSetupGuide(guides, microphone = false,
                expanded = savedState?.getBoolean("guide.listen") == true)
            addView(discoveryButton, stackedButtonParams(top = dp(8)))
            addView(discoveryStatusView)
            addView(discoveryList)
            addView(invitationInput, LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT).apply {
                topMargin = dp(10); bottomMargin = dp(2)
            })
            addView(cancelPairButton, stackedButtonParams(top = dp(8)))
            addView(addressButton, stackedButtonParams(top = dp(8)))
            addView(forgetButton, stackedButtonParams(top = dp(8)))
        }

        outputEnabled = CheckBox(this).apply {
            setText(R.string.enable_audio); minHeight = dp(48); isSaveEnabled = false
            setOnCheckedChangeListener { _, checked -> if (!renderingControls) changeOutput(checked) }
        }
        outputHelp = help()
        outputDeviceButton = button(R.string.choose_output) { selectOutput() }
        outputSettingsButton = button(R.string.more_bluetooth_devices) { showBluetoothDeviceHelp() }
        volumeLabel = help()
        volume = object : SeekBar(this@MainActivity) {
            // Inside the ScrollView, Android can defer onStartTrackingTouch
            // until the finger lifts. Bind the gesture at the initial press.
            override fun dispatchTouchEvent(event: MotionEvent): Boolean {
                val action = event.actionMasked
                if (action == MotionEvent.ACTION_DOWN) playbackVolume.startTouch()
                val handled = super.dispatchTouchEvent(event)
                if (action == MotionEvent.ACTION_UP || action == MotionEvent.ACTION_CANCEL ||
                    (action == MotionEvent.ACTION_DOWN && !handled)) playbackVolume.finishTouch()
                return handled
            }
        }.apply {
            minHeight = dp(48); contentDescription = getString(R.string.playback_volume)
            setOnSeekBarChangeListener(object : SeekBar.OnSeekBarChangeListener {
                override fun onProgressChanged(bar: SeekBar?, value: Int, fromUser: Boolean) {
                    if (fromUser) {
                        val level = readVolume()
                        if (screenResumed && playbackVolume.canSet(level, value) && level != null) {
                            runCatching { audioManager.setStreamVolume(level.stream, value, 0) }
                        }
                        updateVolume()
                    }
                }
                override fun onStartTrackingTouch(bar: SeekBar?) {}
                override fun onStopTrackingTouch(bar: SeekBar?) { updateVolume() }
            })
        }
        outputSection.body.apply {
            addView(outputEnabled)
            addView(outputDeviceButton, stackedButtonParams(top = dp(4)))
            addView(outputHelp)
            addView(learnMoreLink(R.string.audio_output, R.string.output_help_details))
            addView(volumeLabel)
            addView(volume)
            addView(outputSettingsButton, stackedButtonParams(top = dp(6)))
        }

        microphoneEnabled = CheckBox(this).apply {
            setText(R.string.enable_microphone); minHeight = dp(48); isSaveEnabled = false
            setOnCheckedChangeListener { _, checked -> if (!renderingControls) changeMicrophone(checked) }
        }
        microphoneToggleHelp = help()
        microphoneInputButton = button(R.string.microphone_input) { selectMicrophone() }
        microphoneInputHelp = help()
        echoCancellation = CheckBox(this).apply {
            setText(R.string.microphone_echo); minHeight = dp(48); isSaveEnabled = false
            setOnCheckedChangeListener { _, checked -> if (!renderingControls && isEnabled) {
                preferences = AppAudioSettings.update(this@MainActivity) { it.copy(echoCancellation = checked) }
            } }
        }
        noiseReduction = CheckBox(this).apply {
            setText(R.string.microphone_noise); minHeight = dp(48); isSaveEnabled = false
            setOnCheckedChangeListener { _, checked -> if (!renderingControls && isEnabled) {
                preferences = AppAudioSettings.update(this@MainActivity) { it.copy(noiseReduction = checked) }
            } }
        }
        processingHelp = help(R.string.microphone_processing_help)
        leStereoPlayback = CheckBox(this).apply {
            minHeight = dp(48); isSaveEnabled = false
            setOnCheckedChangeListener { _, checked ->
                if (!renderingControls && microphoneInputButton.isEnabled && selectedMicrophone.kind == MicrophoneKind.LE) {
                    chooseMicrophone(selectedMicrophone.copy(leStereo = checked))
                }
            }
        }
        microphoneSection.body.apply {
            addView(microphoneEnabled); addView(microphoneToggleHelp)
            addView(microphoneInputButton, stackedButtonParams(top = dp(4)))
            addView(microphoneInputHelp); addView(leStereoPlayback)
            addView(echoCancellation); addView(noiseReduction); addView(processingHelp)
            microphoneGuideBody = addSetupGuide(guides, microphone = true,
                expanded = savedState?.getBoolean("guide.microphone") == true)
        }

        adaptiveJitterHold = CheckBox(this).apply {
            setText(R.string.adaptive_jitter_hold); minHeight = dp(48); isSaveEnabled = false
            setOnCheckedChangeListener { _, checked -> if (!renderingControls) {
                preferences = AppAudioSettings.update(this@MainActivity) { it.copy(adaptiveJitterHold = checked) }
            } }
        }
        fastRecovery = CheckBox(this).apply {
            setText(R.string.fast_recovery); minHeight = dp(48); isSaveEnabled = false
            setOnCheckedChangeListener { _, checked -> if (!renderingControls) {
                preferences = AppAudioSettings.update(this@MainActivity) { it.copy(fastRecovery = checked) }
            } }
        }
        keepMicrophoneActive = CheckBox(this).apply {
            setText(R.string.keep_microphone_active); minHeight = dp(48); isSaveEnabled = false
            setOnCheckedChangeListener { _, checked -> if (!renderingControls) {
                preferences = AppAudioSettings.update(this@MainActivity) { it.copy(keepMicrophoneActive = checked) }
            } }
        }
        allowWindowsSettings = CheckBox(this).apply {
            setText(R.string.allow_windows_settings); minHeight = dp(48); isSaveEnabled = false
            setOnCheckedChangeListener { _, checked -> if (!renderingControls) {
                AppPhoneControlSettings.setEnabled(this@MainActivity, checked)
            } }
        }
        copyButton = button(R.string.copy_diagnostics) {
            reportCopy.text?.let { report ->
                copySensitiveText("MicDrop diagnostics", report)
                Toast.makeText(this@MainActivity, R.string.diagnostics_copied, Toast.LENGTH_SHORT).show()
            }
        }
        val crashButton = button(R.string.copy_crash_diagnostics) { }
        crashButton.setOnClickListener {
            crashButton.isEnabled = false
            val app = applicationContext
            val mainHandler = handler
            val activityRef = java.lang.ref.WeakReference(this)
            val buttonRef = java.lang.ref.WeakReference(crashButton)
            Thread({
                val report = runCatching { CrashDiagnostics.latest(app) }.getOrDefault("Crash information unavailable.")
                mainHandler.post {
                    val activity = activityRef.get() ?: return@post
                    if (!activity.isDestroyed) {
                        buttonRef.get()?.isEnabled = true
                        activity.copySensitiveText("MicDrop crash diagnostics", report)
                        Toast.makeText(activity, R.string.crash_diagnostics_copied, Toast.LENGTH_LONG).show()
                    }
                }
            }, "MicDrop-crash-report").start()
        }
        localButton = button(R.string.local_output_test) { startLocalOutput() }
        clickButton = button(R.string.play_click) { localProbe?.playClick() }
        diagnosticsView = TextView(this).apply {
            textSize = 12f; setTextColor(getColor(R.color.text_secondary))
            typeface = Typeface.MONOSPACE
            setTextIsSelectable(true)
            setPadding(0, dp(10), 0, dp(6))
        }
        advancedSection.body.apply {
            addView(help(R.string.advanced_help))
            addView(allowWindowsSettings)
            addView(help(R.string.windows_settings_help))
            addView(learnMoreLink(R.string.allow_windows_settings, R.string.windows_settings_help_details))
            for (group in ConnectionSettingsGroup.entries) {
                addView(Button(this@MainActivity).apply {
                    text = group.localizedLabel(this@MainActivity); isAllCaps = false; minHeight = dp(48); minWidth = 0; maxLines = 2
                    styleTonalButton(this)
                    setOnClickListener { showDialog(ConnectionSettingsDialog.create(this@MainActivity, group) { updateControls() }) }
                }, stackedButtonParams(top = dp(8)))
            }
            addView(keepMicrophoneActive)
            addView(help(R.string.keep_microphone_active_help))
            addView(learnMoreLink(R.string.keep_microphone_active, R.string.keep_microphone_active_details))
            addView(fastRecovery)
            addView(adaptiveJitterHold)
            addView(help(R.string.adaptive_jitter_hold_help))
        }
        diagnosticsSection.body.apply {
            addView(help(R.string.diagnostics_help))
            addView(help(R.string.build_label, BuildConfig.REVISION))
            addView(copyButton, stackedButtonParams(top = dp(4)))
            addView(crashButton, stackedButtonParams(top = dp(8)))
            addView(localButton, stackedButtonParams(top = dp(8)))
            addView(clickButton, stackedButtonParams(top = dp(8)))
            addView(diagnosticsView)
            addView(button(R.string.notices) { showNotices() }, stackedButtonParams(top = dp(8)))
            addView(button(R.string.privacy_policy) { openPrivacyPolicy() }, stackedButtonParams(top = dp(8)))
        }
        content.addView(sections)
        scrollView = ScrollView(this).apply {
            isFillViewport = true; addView(content)
        }
        root.addView(scrollView, 0, LinearLayout.LayoutParams(-1, 0, 1f))
        setContentView(root)
        root.requestApplyInsets()
    }

    private fun dp(value: Int) = (value * resources.displayMetrics.density).toInt()
    private fun stackedButtonParams(top: Int = dp(8)) =
        LinearLayout.LayoutParams(LinearLayout.LayoutParams.MATCH_PARENT, LinearLayout.LayoutParams.WRAP_CONTENT).apply {
            topMargin = top
        }
    private fun button(label: Int, action: () -> Unit) = Button(this).apply {
        setText(label); isAllCaps = false; minHeight = dp(48); minWidth = 0; maxLines = 2
        styleTonalButton(this)
        setOnClickListener { action() }
    }
    private fun stylePrimaryButton(view: Button) {
        view.background = getDrawable(R.drawable.button_primary_bg)?.mutate()
        view.backgroundTintList = null
        view.setTextColor(getColorStateList(R.color.button_primary_text))
        view.typeface = Typeface.create("sans-serif-medium", Typeface.NORMAL)
        view.stateListAnimator = null
        view.refreshDrawableState()
        view.jumpDrawablesToCurrentState()
    }
    private fun styleTonalButton(view: Button) {
        view.background = getDrawable(R.drawable.button_tonal_bg)?.mutate()
        view.backgroundTintList = null
        view.setTextColor(getColorStateList(R.color.button_tonal_text))
        view.typeface = Typeface.create("sans-serif-medium", Typeface.NORMAL)
        view.stateListAnimator = null
        view.refreshDrawableState()
        view.jumpDrawablesToCurrentState()
    }
    private fun styleDestructiveButton(view: Button) {
        view.background = getDrawable(R.drawable.button_destructive_bg)?.mutate()
        view.backgroundTintList = null
        view.setTextColor(getColorStateList(R.color.button_destructive_text))
        view.typeface = Typeface.create("sans-serif-medium", Typeface.NORMAL)
        view.stateListAnimator = null
        view.refreshDrawableState()
        view.jumpDrawablesToCurrentState()
    }
    private fun applyButtonIcon(view: TextView, iconRes: Int, tintColor: Int) {
        val icon = getDrawable(iconRes)?.mutate() ?: return
        val size = dp(18)
        icon.setBounds(0, 0, size, size)
        icon.setTint(tintColor)
        view.setCompoundDrawablesRelative(icon, null, null, null)
        view.compoundDrawablePadding = dp(8)
    }
    private fun linkButton(labelRes: Int? = null, action: (TextView) -> Unit): TextView = TextView(this).apply {
        if (labelRes != null) setText(labelRes)
        textSize = 14f
        typeface = Typeface.create("sans-serif-medium", Typeface.NORMAL)
        setTextColor(getColor(R.color.accent))
        gravity = Gravity.CENTER_VERTICAL
        minHeight = dp(44)
        setPaddingRelative(0, dp(6), dp(8), dp(6))
        isClickable = true
        isFocusable = true
        val selectable = TypedValue()
        if (theme.resolveAttribute(android.R.attr.selectableItemBackground, selectable, true)) {
            setBackgroundResource(selectable.resourceId)
        }
        setOnClickListener { action(this) }
    }
    // Keep the main action bar (especially Stop) reachable while reading the guide.
    private fun LinearLayout.addSetupGuide(selection: SetupGuideSelection, microphone: Boolean, expanded: Boolean): View? {
        if (selection.current() == null) return null
        val body = LinearLayout(context).apply { orientation = LinearLayout.VERTICAL }
        fun setExpanded(label: TextView, open: Boolean) {
            body.isGone = !open
            label.stateDescription = getString(if (open) R.string.section_expanded else R.string.section_collapsed)
        }
        val toggle = linkButton { setExpanded(it, body.isGone) }.apply {
            minHeight = dp(48)
            applyButtonIcon(this, R.drawable.ic_language, getColor(R.color.accent))
            setExpanded(this, expanded)
        }
        val picker = linkButton { showDialog(selection.picker()) }.apply { minHeight = dp(48) }
        val instructions = help()
        body.addView(picker)
        val share = if (microphone) null else Button(context).apply {
            isGone = true
            isAllCaps = false
            setSingleLine(false)
            minWidth = 0
            minHeight = dp(48)
            styleTonalButton(this)
            setOnClickListener { if (isShown) shareDesktopApp() }
        }
        if (share != null) {
            shareDesktopButton = share
            body.addView(share)
        }
        body.addView(instructions)
        addView(toggle)
        addView(body)
        selection.bind { guide ->
            val title = if (microphone) guide.micTitle else guide.listenTitle
            toggle.text = getString(R.string.setup_guide_label, title, guide.languages)
            picker.text = getString(R.string.setup_guide_label, guide.languages, guide.name)
            share?.text = guide.shareDesktopApp
            instructions.text = if (microphone) guide.mic else guide.listen
            val locale = java.util.Locale.forLanguageTag(guide.id)
            // The reader can switch directions without changing the rest of the app.
            for (view in listOfNotNull(toggle, picker, share, instructions)) {
                view.textLocale = locale
                view.textDirection = if (guide.rightToLeft) View.TEXT_DIRECTION_RTL else View.TEXT_DIRECTION_LTR
                view.textAlignment = View.TEXT_ALIGNMENT_TEXT_START
            }
        }
        return body
    }
    private fun showDialog(dialog: AlertDialog, menu: AudioDeviceMenu<*>? = null) {
        if (isFinishing || isDestroyed) return
        activeDialog?.dismiss()
        activeDialog = dialog
        audioMenu = menu
        dialog.setOnDismissListener {
            if (activeDialog === dialog) {
                activeDialog = null
                audioMenu = null
            }
        }
        dialog.show()
    }

    private fun dismissAudioMenu() {
        if (audioMenu == null) return
        audioMenu = null
        val dialog = activeDialog
        activeDialog = null
        dialog?.dismiss()
    }

    private fun acceptsAudioMenu(clicked: android.content.DialogInterface, menu: AudioDeviceMenu<*>): Boolean =
        clicked === activeDialog && acceptsAudioMenu(menu)

    private fun acceptsAudioMenu(menu: AudioDeviceMenu<*>): Boolean =
        screenResumed && screenVisible && activeDialog?.isShowing == true &&
            audioMenu === menu && menu.acceptsTap(outputPermissionScope()) {
                microphoneView.duplexPaused && microphone?.expirePauseIfNeeded() == true
            }

    // Only one callback, holding no invitation. Always re-read the current scan and wall clock.
    internal fun refreshScannedCode(nowMillis: Long = System.currentTimeMillis()) {
        handler.removeCallbacks(scanExpiry)
        val scan = scannedInvitation ?: return
        if (scan.expired) return
        val delay = scan.refresh(nowMillis)
        if (delay > 0) {
            handler.postDelayed(scanExpiry, delay)
            return
        }
        showExpiredScan()
    }

    private fun showExpiredScan() {
        handler.removeCallbacks(scanExpiry)
        cancelScanNotice()
        setStatusNote(scanStatusView, getString(R.string.scan_expired))
        updateWindowSecurity()
        updateControls()
        announceScanExpiry()
    }

    private fun announceScanExpiry() {
        val scan = scannedInvitation ?: return
        val foreground = screenVisible && screenResumed && !isFinishing && !isDestroyed
        if (!scan.takeExpiryNotice(foreground, otherNotice = connectionToast != null)) return
        // The preview can be collapsed and the previous toast said to tap Connect.
        // Announce only the next step, never the scan, address or saved device.
        showConnectionNotice(R.string.scan_expired_notice)
        scanResultToast = connectionToast
    }

    private fun cancelScanNotice() {
        if (connectionToast === scanResultToast) connectionToast = null
        scanResultToast?.cancel()
        scanResultToast = null
    }

    private fun clearScan() {
        val hadScan = scannedInvitation != null
        handler.removeCallbacks(scanExpiry)
        cancelScanNotice()
        scannedInvitation = null
        playbackFailureAtScan = null
        setStatusNote(scanStatusView, "")
        updateWindowSecurity()
        if (hadScan) updateControls()
    }

    private fun updateWindowSecurity() {
        val sensitive = scannedInvitation?.expired == false ||
            (::invitationInput.isInitialized && invitationInput.text.isNotEmpty())
        if (sensitive) window.addFlags(WindowManager.LayoutParams.FLAG_SECURE)
        else window.clearFlags(WindowManager.LayoutParams.FLAG_SECURE)
    }
    private fun copySensitiveText(label: String, text: String) {
        val clip = android.content.ClipData.newPlainText(label, text)
        if (Build.VERSION.SDK_INT >= 33) {
            clip.description.extras = android.os.PersistableBundle().apply {
                putBoolean(android.content.ClipDescription.EXTRA_IS_SENSITIVE, true)
            }
        }
        getSystemService(android.content.ClipboardManager::class.java).setPrimaryClip(clip)
    }
    private fun learnMoreLink(titleRes: Int, detailRes: Int): TextView = linkButton(R.string.learn_more) {
        showDialog(AlertDialog.Builder(this).setTitle(titleRes)
            .setMessage(detailRes)
            .setPositiveButton(android.R.string.ok, null).create())
    }.apply {
        val icon = getDrawable(R.drawable.ic_info)?.mutate()
        if (icon != null) {
            val size = dp(16)
            icon.setBounds(0, 0, size, size)
            icon.setTint(getColor(R.color.accent))
            setCompoundDrawablesRelative(icon, null, null, null)
            compoundDrawablePadding = dp(6)
        }
    }
    private fun help(label: Int? = null, vararg args: Any): TextView = TextView(this).apply {
        textSize = 14f; setTextColor(getColor(R.color.text_secondary))
        setPadding(0, dp(4), 0, dp(6))
        if (label != null) text = getString(label, *args)
    }
    private fun showNotices() {
        val content = TextView(this).apply {
            text = listOf("NOTICE", "LICENSE", "qr-notices.txt", "remote-notices.txt", "webrtc-notice.txt").joinToString("\n\n") { file ->
                assets.open(file).bufferedReader().use { it.readText() }
            }
            setPadding(dp(16), dp(16), dp(16), dp(16))
        }
        showDialog(AlertDialog.Builder(this).setTitle(R.string.notices)
            .setView(ScrollView(this).apply { addView(content) })
            .setPositiveButton(android.R.string.ok, null).create())
    }
    private fun openExternalUrl(titleRes: Int, urlRes: Int) {
        val url = getString(urlRes)
        val intent = Intent(Intent.ACTION_VIEW, android.net.Uri.parse(url)).addCategory(Intent.CATEGORY_BROWSABLE)
        runCatching { startActivity(intent) }.onFailure {
            showDialog(AlertDialog.Builder(this).setTitle(titleRes)
                .setMessage(url)
                .setPositiveButton(android.R.string.ok, null).create())
        }
    }
    private fun openDesktopAppPage() = openExternalUrl(R.string.connection_setup, R.string.desktop_app_url)
    private fun shareDesktopApp() {
        val chooser = Intent.createChooser(SetupGuide.desktopAppIntent(this), null)
        runCatching { startActivity(chooser) }.onFailure {
            showDialog(AlertDialog.Builder(this).setTitle(R.string.connection_setup)
                .setMessage(R.string.desktop_app_url)
                .setPositiveButton(android.R.string.ok, null).create())
        }
    }
    private fun openPrivacyPolicy() = openExternalUrl(R.string.privacy_policy, R.string.privacy_policy_url)

    override fun onStart() {
        super.onStart()
        screenVisible = true
        getSharedPreferences(AppAudioSettings.STORE, MODE_PRIVATE)
            .registerOnSharedPreferenceChangeListener(audioSettingsChanged)
        // Initial snapshots retain the reason without replaying an old toast
        // after rotation or returning from the background.
        receivedSavedView = false; receivedSessionView = false; receivedMicrophoneView = false
        // Both services can finish while unbound. Read the pair before either binder replies.
        sessionView = PlaybackService.lastView
        microphoneView = MicrophoneService.lastView
        showingMicrophone = microphoneView.ownsSession || microphoneEndCards.matches(microphoneView.session, sessionView)
        savedConnections.observe(savedObserver)
        bound = bindService(Intent(this, PlaybackService::class.java).setAction(PlaybackService.ACTION_LOCAL_BIND), serviceConnection, BIND_AUTO_CREATE)
        microphoneBound = bindService(Intent(this, MicrophoneService::class.java), microphoneConnection, BIND_AUTO_CREATE)
        AudioPortWatch.observe(this, inputDevices, screen = true)
    }

    override fun onStop() {
        screenVisible = false
        getSharedPreferences(AppAudioSettings.STORE, MODE_PRIVATE)
            .unregisterOnSharedPreferenceChangeListener(audioSettingsChanged)
        // Approval can still finish saving in the background. Starting a new
        // capture/service must come from a fresh visible action after returning.
        pairingConnect.cancel()
        AudioPortWatch.remove(inputDevices)
        // A picker cannot verify continuity while device callbacks are detached.
        dismissAudioMenu()
        clearDiscovery()
        connectionToast?.cancel(); connectionToast = null
        savedConnections.removeObserver(savedObserver)
        playback?.removeObserver(sessionObserver)
        restoredMatch = null
        playback = null
        if (bound) { unbindService(serviceConnection); bound = false }
        microphone?.removeObserver(microphoneObserver); microphone = null
        if (microphoneBound) { unbindService(microphoneConnection); microphoneBound = false }
        pendingScan = null
        if (::invitationInput.isInitialized) {
            clearScan()
            invitationInput.text.clear()
        }
        clearPendingMicrophone()
        pendingInputChoice = null; inputChoiceReady = false
        pendingOutputPermission = null; outputPermissionReady = false
        super.onStop()
    }

    override fun onDestroy() {
        VoiceSessionBridge.handoff.unregister(cancelVoiceSetup)
        activeDialog?.dismiss()
        activeDialog = null
        audioMenu = null
        voiceConfirmDialog = null
        handler.removeCallbacksAndMessages(null)
        super.onDestroy()
    }

    override fun onResume() {
        super.onResume()
        updateControls()
        val filter = IntentFilter(AudioManager.ACTION_AUDIO_BECOMING_NOISY)
        if (Build.VERSION.SDK_INT >= 33) registerReceiver(noisyReceiver, filter, RECEIVER_NOT_EXPORTED)
        else registerReceiver(noisyReceiver, filter)
    }

    override fun onSaveInstanceState(outState: Bundle) {
        outState.putBoolean("section.connection", connectionSection.expanded)
        outState.putBoolean("section.output", outputSection.expanded)
        outState.putBoolean("section.microphone", microphoneSection.expanded)
        outState.putBoolean("section.advanced", advancedSection.expanded)
        outState.putBoolean("section.diagnostics", diagnosticsSection.expanded)
        // Each guide keeps its own state even when its enclosing card is collapsed.
        outState.putBoolean("guide.listen", listeningGuideBody?.visibility == View.VISIBLE)
        outState.putBoolean("guide.microphone", microphoneGuideBody?.visibility == View.VISIBLE)
        val selection = if (microphoneView.ownsSession) microphoneView.input else selectedMicrophone
        outState.putString("microphoneKind", selection.kind.name)
        outState.putInt("microphoneDeviceId", selection.deviceId)
        outState.putInt("microphoneDeviceType", selection.deviceType)
        outState.putBoolean("microphoneLeStereo", selection.leStereo)
        super.onSaveInstanceState(outState)
    }

    override fun onPause() {
        screenResumed = false
        pairingConnect.approval(null, foreground = false)
        statusView.accessibilityLiveRegion = View.ACCESSIBILITY_LIVE_REGION_NONE
        // A pending pre-draw may never run. Keep manual readback available.
        if (savedState.pairing && statusView.text.toString() == AppStrings.renderSavedMessage(this, savedState)) {
            statusView.contentDescription = savedView.contentDescription
        }
        playbackVolume.interruptTouch()
        handler.removeCallbacks(voiceCommandRunner)
        pendingVoiceCommand = null
        dismissVoiceConfirmDialog()
        // Local measurement tools are foreground-only. A service-owned stream
        // survives Home, screen lock, rotation, and activity recreation.
        stopLocalPlayback()
        unregisterReceiver(noisyReceiver)
        super.onPause()
    }

    override fun onPostResume() {
        super.onPostResume()
        screenResumed = true
        refreshScannedCode()
        // Stop must win over results which became ready while a permission dialog was open.
        if (pendingVoiceCommand?.action == VoiceCommandAction.STOP) runVoiceStop()
        consumeInputChoice()
        consumeOutputPermission()
        consumeScanResult()
        consumeMicrophonePermission()
        consumeApprovedPairing()
        announceScanExpiry()
        // A system dialog may have covered the first poll. onStop clears
        // the intent, so returning from the background cannot move focus.
        val savedMessage = AppStrings.renderSavedMessage(this, savedState)
        if (pairingConnect.pending && savedState.pairing && statusView.text.toString() == savedMessage) {
            showPendingApproval(savedMessage)
        }
        if (pendingVoiceCommand != null) {
            handler.removeCallbacks(voiceCommandRunner)
            handler.post(voiceCommandRunner)
        }
    }

    private fun receiveVoiceCommand(incoming: Intent?) {
        // AdbControlActivity subclasses MainActivity with its own permission-protected
        // command path; only MainActivity handles allowlisted voice/shortcut intents.
        if (javaClass != MainActivity::class.java) return
        if (incoming?.action != VoiceCommand.ACTION_VOICE_COMMAND) return
        val raw = incoming.getStringExtra(VoiceCommand.EXTRA_VOICE_COMMAND)
            ?: incoming.getStringExtra(VoiceCommand.EXTRA_VOICE_FEATURE)
        setIntent(Intent(this, MainActivity::class.java))
        val parsed = VoiceCommandParser.parse(raw) ?: return
        val command = if (incoming.hasExtra(VoiceCommandHandoff.EXTRA_ID)) {
            VoiceSessionBridge.handoff.take(incoming.getStringExtra(VoiceCommandHandoff.EXTRA_ID), parsed)
                ?: return
        } else {
            // Unauthenticated external/shortcut intents only permit the four static shortcuts
            // declared in shortcuts.xml; audio-enabling commands require an AppFunctions handoff.
            if (!VoiceCommandHandoff.isAllowedShortcutAction(parsed)) return
            // onCreate can run before onStart attaches the saved-state observer.
            VoiceSessionBridge.handoff.shortcut(parsed, savedConnections.revisionForVoiceStart())
        }
        dismissVoiceConfirmDialog()
        handler.removeCallbacks(voiceCommandRunner)
        pendingVoiceCommand = command
        if (screenResumed) {
            if (parsed == VoiceCommandAction.STOP) runVoiceStop()
            else {
                updateControls()
                handler.post(voiceCommandRunner)
            }
        }
    }

    private fun runVoiceStop() {
        val command = pendingVoiceCommand ?: return
        pendingVoiceCommand = null
        if (command.expired()) return
        // Service registration can precede binding. Use the same Stop as AppFunctions
        // without waiting for both bindings or the saved-link read to finish.
        val outcome = VoiceSessionBridge.executeFromAppFunction(this, VoiceCommandAction.STOP)
        updateControls()
        showVoiceFeedback(outcome.render(this))
    }

    private fun executeVoiceCommand(command: VoiceCommandHandoff.Command) {
        val action = command.action
        updateControls()
        val busyConnecting = connectionSetupPending() || savedState.pairing
        val state = VoiceCommandState(
            session = sessionView,
            microphone = microphoneView,
            preferences = preferences,
            hasSavedConnection = savedConnections.connection() != null,
            busyConnecting = busyConnecting,
            localOutputTest = VoiceSessionBridge.handoff.localOutputTestRunning()
        )
        val plan = VoiceCommandPlanner.plan(action, state)
        if (plan.effect != null && VoiceSessionBridge.blockedByLock(this, plan.effect)) {
            showVoiceFeedback(getString(R.string.voice_unlock_first))
            return
        }
        if (plan.effect != null && !command.matches(plan.effect, outputPermissionScope(), savedConnections.revisionForVoice())) {
            if (!command.expired()) showVoiceFeedback(getString(R.string.voice_session_changed))
            return
        }
        val renderedOutcome = plan.outcome.render(this)
        when (val effect = plan.effect) {
            null -> {
                if (VoiceCommandPlanner.shouldPromptForInvitation(action, state, plan)) {
                    connectionSection.expand(true)
                    invitationInput.error = getString(R.string.invitation_required)
                }
                showVoiceFeedback(renderedOutcome)
            }
            VoiceCommandEffect.ConnectSaved -> {
                if (savedState.working) {
                    showVoiceFeedback(getString(R.string.voice_busy))
                    return
                }
                val saved = savedConnections.connection() ?: run {
                    connectionSection.expand(true)
                    invitationInput.error = getString(R.string.invitation_required)
                    showVoiceFeedback(getString(R.string.voice_no_paired))
                    return
                }
                if (command.expired()) return
                if (command.requiresConnectConfirmation) {
                    confirmShortcutStart(effect, renderedOutcome)
                    return
                }
                connect(saved, true, command.savedStart ?: return)
                showVoiceFeedback(idleMessage?.let { AppStrings.renderIdleMessage(this, it, reconnectOffered = true, savedState = savedState) }
                    ?: renderedOutcome)
            }
            VoiceCommandEffect.ResumePlayback -> {
                if (command.requiresConnectConfirmation) {
                    confirmShortcutStart(effect, renderedOutcome)
                    return
                }
                playback?.resumeFromVoice()
                showVoiceFeedback(renderedOutcome)
            }
            VoiceCommandEffect.ResumeDuplex -> {
                if (command.requiresConnectConfirmation) {
                    confirmShortcutStart(effect, renderedOutcome)
                    return
                }
                if (microphoneView.mode.playback && !microphoneView.input.kind.bluetooth &&
                    requestOutputConsent(PendingOutputPermission(selectedOutput, outputPermissionScope(),
                        OutputPermissionAction.RESUME_DUPLEX, voiceResume = true))) {
                    return
                }
                if (command.expired()) return
                microphone?.resumeFromActivity()
                showVoiceFeedback(renderedOutcome)
            }
            VoiceCommandEffect.PausePlayback -> {
                playback?.pauseFromActivity()
                showVoiceFeedback(plan.afterPause(playback?.currentViewForVoice()?.phase).render(this))
            }
            VoiceCommandEffect.Stop -> {
                stopPlayback()
                showVoiceFeedback(renderedOutcome)
            }
            is VoiceCommandEffect.SetMicrophoneMuted -> {
                microphone?.setMuted(effect.muted)
                updateControls()
                showVoiceFeedback(renderedOutcome)
            }
            is VoiceCommandEffect.SetOutputEnabled -> {
                if (microphoneView.ownsSession) microphone?.setOutputEnabled(effect.enabled)
                else playback?.setOutputEnabled(effect.enabled)
                updateControls()
                showVoiceFeedback(renderedOutcome)
            }
            is VoiceCommandEffect.SetDeafened -> {
                microphone?.setOutputEnabled(effect.outputEnabled)
                effect.microphoneMuted?.let { microphone?.setMuted(it) }
                updateControls()
                showVoiceFeedback(renderedOutcome)
            }
            is VoiceCommandEffect.UpdatePreferences -> {
                preferences = AppAudioSettings.update(this) { previous ->
                    previous.copy(
                        outputEnabled = effect.outputEnabled ?: previous.outputEnabled,
                        microphoneEnabled = effect.microphoneEnabled ?: previous.microphoneEnabled
                    )
                }
                updateControls()
                showVoiceFeedback(renderedOutcome)
            }
        }
    }

    private fun confirmShortcutStart(effect: VoiceCommandEffect, confirmationMessage: String) {
        val expected = VoiceStart(savedConnections.revisionForVoice(), preferences)
        val expectedScope = outputPermissionScope()
        val title = getString(if (effect == VoiceCommandEffect.ConnectSaved)
            R.string.voice_confirm_connect_title else R.string.voice_confirm_resume_title)
        val buttonLabel = getString(if (effect == VoiceCommandEffect.ConnectSaved)
            R.string.connect else R.string.resume)
        val prompt = when (effect) {
            VoiceCommandEffect.ConnectSaved -> expected.localizedPrompt(this)
            VoiceCommandEffect.ResumeDuplex -> getString(R.string.voice_confirm_resume_duplex_prompt)
            VoiceCommandEffect.ResumePlayback -> getString(R.string.voice_confirm_resume_playback_prompt)
            else -> return
        }
        val dialog = AlertDialog.Builder(this)
            .setTitle(title)
            .setMessage(prompt)
            .setPositiveButton(buttonLabel) { clicked, _ ->
                // Android posts the click and dismissal separately. Stop, a replacement
                // dialog or onPause can invalidate a click already on the main queue.
                if (!screenResumed || !screenVisible || isFinishing || isDestroyed ||
                    clicked !== voiceConfirmDialog || clicked !== activeDialog) return@setPositiveButton
                voiceConfirmDialog = null
                updateControls()
                if (VoiceSessionBridge.handoff.localOutputTestRunning()) {
                    showVoiceFeedback(getString(R.string.voice_local_test_busy))
                    return@setPositiveButton
                }
                if (effect != VoiceCommandEffect.ConnectSaved && VoiceSessionBridge.blockedByLock(this, effect)) {
                    showVoiceFeedback(getString(R.string.voice_unlock_first))
                    return@setPositiveButton
                }
                when (effect) {
                    VoiceCommandEffect.ConnectSaved -> {
                        if (savedState.working || outputPermissionScope() != expectedScope) {
                            showVoiceFeedback(getString(R.string.voice_session_changed))
                            return@setPositiveButton
                        }
                        expected.refusal(savedConnections.revisionForVoice(), preferences,
                            VoiceSessionBridge.deviceLockedCheck(this))?.let {
                            showVoiceFeedback(AppStrings.renderIdleMessage(this, it, reconnectOffered = true, savedState = savedState))
                            return@setPositiveButton
                        }
                        val saved = savedConnections.connection() ?: run {
                            connectionSection.expand(true)
                            invitationInput.error = getString(R.string.invitation_required)
                            showVoiceFeedback(getString(R.string.voice_no_paired))
                            return@setPositiveButton
                        }
                        connect(saved, true, expected)
                        showVoiceFeedback(idleMessage?.let { AppStrings.renderIdleMessage(this, it, reconnectOffered = true, savedState = savedState) }
                            ?: confirmationMessage)
                    }
                    VoiceCommandEffect.ResumePlayback -> {
                        if (!expectedScope.matches(outputPermissionScope())) {
                            showVoiceFeedback(getString(R.string.voice_session_changed))
                            return@setPositiveButton
                        }
                        if (sessionView.playbackResumeIssue != null) {
                            showVoiceFeedback(getString(R.string.playback_resume_choose_output))
                            return@setPositiveButton
                        }
                        playback?.resumeFromVoice()
                        showVoiceFeedback(confirmationMessage)
                    }
                    VoiceCommandEffect.ResumeDuplex -> {
                        if (outputPermissionScope() != expectedScope) {
                            showVoiceFeedback(getString(R.string.voice_session_changed))
                            return@setPositiveButton
                        }
                        microphoneView.localizedResumeIssue(this)?.let {
                            showVoiceFeedback(it)
                            return@setPositiveButton
                        }
                        if (microphoneView.mode.playback && !microphoneView.input.kind.bluetooth &&
                            requestOutputConsent(PendingOutputPermission(selectedOutput, outputPermissionScope(),
                                OutputPermissionAction.RESUME_DUPLEX, voiceResume = true))) {
                            return@setPositiveButton
                        }
                        microphone?.resumeFromActivity()
                        showVoiceFeedback(confirmationMessage)
                    }
                    else -> Unit
                }
            }
            .setNegativeButton(android.R.string.cancel, null)
            .create()
        voiceConfirmDialog = dialog
        showDialog(dialog)
        dialog.setOnDismissListener {
            if (activeDialog === dialog) activeDialog = null
            if (voiceConfirmDialog === dialog) voiceConfirmDialog = null
        }
    }

    private fun dismissVoiceConfirmDialog() {
        val dialog = voiceConfirmDialog ?: return
        voiceConfirmDialog = null
        if (activeDialog === dialog) activeDialog = null
        dialog.dismiss()
    }

    private fun showVoiceFeedback(message: String) {
        if (!screenVisible || message.isBlank()) return
        showConnectionToast(Toast.makeText(this, message, Toast.LENGTH_SHORT))
    }

    private fun setStatusNote(view: TextView, text: CharSequence) {
        view.text = text
        view.visibility = if (text.isBlank()) View.GONE else View.VISIBLE
    }

    private fun showCameraFallback(reason: Int) {
        setStatusNote(scanStatusView, cameraFallback(reason))
        if (reason == R.string.scan_camera_unavailable) showConnectionNotice(reason)
    }

    private fun scanPairing() {
        if (!scanButton.isEnabled) return
        clearDiscovery()
        clearScan()
        if (!packageManager.hasSystemFeature(android.content.pm.PackageManager.FEATURE_CAMERA_ANY)) {
            showCameraFallback(R.string.scan_camera_unavailable)
            return
        }
        // QrCaptureActivity requests CAMERA only when opened, pauses its camera
        // on background/rotation, and never saves a frame with this option off.
        val options = ScanOptions().setCaptureActivity(QrCaptureActivity::class.java)
            .setDesiredBarcodeFormats(ScanOptions.QR_CODE)
            .setPrompt(getString(R.string.scan_prompt)).setOrientationLocked(false)
            .setBeepEnabled(false).setBarcodeImageEnabled(false)
            .addExtra(Intents.Scan.SCAN_TYPE, Intents.Scan.MIXED_SCAN)
            .addExtra(Intents.Scan.SHOW_MISSING_CAMERA_PERMISSION_DIALOG, false)
        try { scanLauncher.launch(options) }
        catch (_: RuntimeException) {
            showCameraFallback(R.string.scan_camera_unavailable)
        }
    }

    private fun consumeScanResult() {
        val result = pendingScan ?: return
        pendingScan = null
        if (result.originalIntent?.getBooleanExtra(Intents.Scan.MISSING_CAMERA_PERMISSION, false) == true) {
            showCameraFallback(R.string.scan_camera_denied)
            return
        }
        val contents = result.contents ?: return // Back/cancel is not a connection failure.
        acceptScannedCode(contents)
    }

    // Also exercised by the emulator with a synthetic invitation. No network or camera here.
    internal fun acceptScannedCode(contents: String) {
        clearScan()
        invitationInput.text.clear() // A rejected scan must not leave an older link ready to connect.
        invitationInput.error = null
        idleMessage = null
        playbackFailureAtScan = sessionView.failureId
        val text = contents.trim()
        // Only enrollment QR codes are accepted. Never open arbitrary URLs,
        // import saved credentials, start audio, or replace a pairing here.
        val invitation = try { PairingInvitation.parse(text) } catch (_: Exception) {
            scannedInvitation = ScannedInvitation.Rejected
            setStatusNote(scanStatusView, getString(R.string.scan_invalid))
            updateWindowSecurity()
            updateControls()
            showConnectionNotice(R.string.scan_invalid_title)
            scanResultToast = connectionToast
            return
        }
        val scan = ScannedInvitation(text, invitation.host, invitation.port, invitation.expiresAt)
        scannedInvitation = scan
        refreshScannedCode()
        if (scan.expired) return
        updateWindowSecurity()
        setStatusNote(scanStatusView, getString(R.string.scan_ready, invitation.host, invitation.port))
        updateControls()
        showConnectionNotice(R.string.scan_complete)
        scanResultToast = connectionToast
    }

    // Only the debug source-set's permission-protected activity calls this.
    // The exported launcher never reads automation extras. Use the same visible
    // controls, permission prompts and single-session services as a manual test.
    protected fun debugCommand(command: String, mode: String?, enabled: Boolean?, invitation: String?): String? {
        check(BuildConfig.DEBUG)
        if (command == "launch") return "ok"
        if (!screenResumed || playback == null || microphone == null ||
            (savedState.working && !savedState.pairing)) return null
        updateControls()
        when (command) {
            "connect", "pair" -> {
                val idleForCommand = !sessionView.busy && !microphoneView.ownsSession &&
                    pendingMicrophoneText == null && pendingOutputPermission == null &&
                    pendingInputChoice == null && !pendingConnect && !pairingConnect.pending &&
                    localProbe == null && !savedState.working
                if (sessionView.retained || microphoneView.ownsSession || !idleForCommand)
                    return "busy_stop_first"
                val text = if (command == "pair") {
                    if (invitation == null || !PairingInvitation.isPairingLink(invitation)) return "invalid_invitation"
                    try { PairingInvitation.parse(invitation) } catch (_: Exception) { return "invalid_invitation" }
                    invitation
                } else savedConnections.connection() ?: return "no_saved_connection"
                val options = when (mode) {
                    null -> preferences
                    "playback" -> preferences.copy(outputEnabled = true, microphoneEnabled = false)
                    "microphone" -> preferences.copy(outputEnabled = false, microphoneEnabled = true)
                    "duplex" -> preferences.copy(outputEnabled = true, microphoneEnabled = true)
                    else -> return "invalid_mode"
                }
                preferences = AppAudioSettings.update(this) { options }
                connect(text, command == "connect")
                return "requested_check_status"
            }
            "stop" -> stopPlayback()
            "microphone" -> {
                if (enabled == null || !microphoneView.ownsSession || !microphoneEnabled.isEnabled)
                    return "control_unavailable"
                changeMicrophone(enabled)
            }
            "output" -> {
                if (enabled == null || !outputEnabled.isEnabled) return "control_unavailable"
                changeOutput(enabled)
            }
            "status" -> {
                val current = displayedSession
                return "phase=${current.phase.name.lowercase()} saved=${savedState.available} build=${BuildConfig.REVISION}"
            }
            "report" -> {
                val report = StoredReports.stream(this) ?: return "no_report"
                java.io.File(noBackupFilesDir, "adb-session-report.txt").writeText(report, Charsets.UTF_8)
                return "report_saved"
            }
            else -> return "invalid_command"
        }
        return "ok"
    }

    internal fun debugScreenshotReady(): Boolean {
        check(BuildConfig.DEBUG)
        return screenResumed && screenVisible && playback != null && microphone != null &&
            receivedSavedView && !savedState.working &&
            receivedSessionView && receivedMicrophoneView &&
            scrollView.height > 0 && contentLayout.height > 0
    }

    internal fun applyDebugScreenshotScene(scene: String) {
        check(BuildConfig.DEBUG)
        connectionToast?.cancel(); connectionToast = null
        stopLocalPlayback()
        lanDiscovery.detach()
        currentFocus?.clearFocus()
        scrollView.isVerticalScrollBarEnabled = false
        invitationInput.error = null
        invitationInput.text.clear()
        clearScan()
        idleMessage = null
        pendingConnect = false
        clearPendingMicrophone()
        pendingOutputPermission = null; outputPermissionReady = false
        pendingInputChoice = null; inputChoiceReady = false
        autoCollapsedConnection = true

        val pairedSummary = "Paired computer: 192.168.1.42:8443\n" +
            "Saved for this phone. Ready to connect."
        savedState = if (scene == "connection") {
            SavedConnectionView.unpaired()
        } else {
            SavedConnectionView(pairedSummary, available = true, present = true, working = false, paired = true,
                uiMessage = UiText.Res(R.string.saved_paired_lan, "192.168.1.42", 8443))
        }
        setStatusNote(savedView, AppStrings.renderSavedMessage(this, savedState))

        selectedOutput = OutputSelection(); rememberedOutput = selectedOutput
        selectedMicrophone = MicrophoneSelection(); rememberedInput = selectedMicrophone
        preferences = AppAudioSettings.selectOutput(this, selectedOutput)
        preferences = AppAudioSettings.selectInput(this, selectedMicrophone)
        preferences = AppAudioSettings.update(this) {
            val usesMic = scene == "connected_output" || scene == "microphone"
            AudioPreferences(microphoneEnabled = usesMic, echoCancellation = usesMic, noiseReduction = usesMic)
        }
        runCatching {
            val maxVolume = audioManager.getStreamMaxVolume(AudioManager.STREAM_MUSIC)
            if (maxVolume > 0) {
                audioManager.setStreamVolume(AudioManager.STREAM_MUSIC, ((maxVolume * 3 + 2) / 4).coerceIn(1, maxVolume), 0)
            }
        }

        sessionView = SessionView()
        microphoneView = MicrophoneView()
        showingMicrophone = false
        localBaseline = null
        latestDiagnostics = null
        reportCopy.reset(localTest = scene == "diagnostics")
        discoveryView = DiscoveryView()
        setStatusNote(discoveryStatusView, "")
        discoveryButton.setText(R.string.find_windows)
        discoveryList.removeAllViews()

        connectionSection.expand(scene == "connection")
        outputSection.expand(scene == "connected_output")
        microphoneSection.expand(scene == "microphone")
        advancedSection.expand(false)
        diagnosticsSection.expand(scene == "diagnostics")

        when (scene) {
            "connection" -> updateControls()
            "connected_output" -> {
                showingMicrophone = true
                microphoneView = MicrophoneView(
                    session = SessionView(
                        phase = SessionPhase.PLAYING,
                        message = "Streaming desktop audio and microphone.",
                        destination = "Computer: 192.168.1.42:8443",
                        outputEnabled = true,
                        outputSelection = OutputSelection(),
                        networkStatus = "Network: Wi-Fi",
                        uiMessage = UiText.Res(R.string.session_streaming_duplex),
                        uiDestination = UiText.Res(R.string.status_computer, "192.168.1.42", 8443),
                        uiNetworkStatus = UiText.Network("wifi", false)
                    ),
                    muted = false,
                    changing = false,
                    mode = StreamMode.DUPLEX,
                    input = MicrophoneSelection()
                )
                updateControls()
            }
            "microphone" -> {
                updateControls()
                microphoneInputButton.text = getString(R.string.selected_microphone, getString(R.string.built_in_phone_microphone))
            }
            "diagnostics" -> {
                val baseline = OutputSnapshot(
                    backend = "local_audiotrack",
                    capturedUptimeMs = 18420L,
                    route = "phone speaker",
                    trackGeneration = 1,
                    routeChanges = 0,
                    sampleRateHz = 48000,
                    channels = 2,
                    bufferFrames = 192,
                    capacityFrames = 960,
                    underruns = 0,
                    performanceMode = "low latency",
                    timestampAgeMs = 1.8,
                    estimatedQueueMs = 6.2
                )
                localBaseline = baseline
                val report = "Local output baseline · phone uptime ${baseline.capturedUptimeMs} ms\n" +
                    getString(R.string.local_output_instructions) + "\n" + baseline.text()
                latestDiagnostics = report
                reportCopy.probe(report)
                updateControls()
                connectButton.isEnabled = false
                localButton.isEnabled = false
                scanButton.isEnabled = false
                discoveryButton.isEnabled = false
                forgetButton.isEnabled = false
                addressButton.isEnabled = false
                invitationInput.isEnabled = false
                outputEnabled.isEnabled = false
                outputDeviceButton.isEnabled = false
                outputSettingsButton.isEnabled = false
                microphoneEnabled.isEnabled = false
                microphoneInputButton.isEnabled = false
                updateQuickPill(quickListenButton, R.drawable.ic_playback, R.string.quick_listen_on, active = true, enabled = false, stateDesc = getString(R.string.audio_on))
                updateQuickPill(quickMicButton, R.drawable.ic_microphone, R.string.quick_mic_off, active = false, enabled = false, stateDesc = getString(R.string.microphone_off))
                stopButton.isEnabled = true
                clickButton.visibility = android.view.View.VISIBLE
                clickButton.isEnabled = true
                copyButton.isEnabled = true
                statusTitle.text = getString(R.string.status_local_audio_test)
                applyStatusTone(StatusTone.READY)
                setStatusBody(getString(R.string.local_output_status))
                diagnosticsView.text = report
            }
            else -> error("Unknown screenshot scene: $scene")
        }
    }

    internal fun finalizeDebugScreenshotScene(scene: String) {
        check(BuildConfig.DEBUG)
        connectionToast?.cancel(); connectionToast = null
        currentFocus?.clearFocus()
        getSystemService(android.view.inputmethod.InputMethodManager::class.java)
            ?.hideSoftInputFromWindow(window.decorView.windowToken, 0)
        if (scene == "microphone") {
            microphoneInputButton.text = getString(R.string.selected_microphone, getString(R.string.built_in_phone_microphone))
        }
        fun rectInContent(view: android.view.View): android.graphics.Rect {
            val rect = android.graphics.Rect(0, 0, view.width, view.height)
            contentLayout.offsetDescendantRectToMyCoords(view, rect)
            return rect
        }
        val viewport = scrollView.height
        val maxScroll = (contentLayout.height - viewport).coerceAtLeast(0)
        val rawScrollY = when (scene) {
            "connection" -> 0
            // Keep the live status and both quick controls in frame with the output selector.
            "connected_output" -> rectInContent(statusCard).top
            "microphone", "diagnostics" -> {
                val targetView = if (scene == "microphone") microphoneSection else diagnosticsSection
                val targetRect = rectInContent(targetView)
                if (targetRect.bottom <= viewport) {
                    0
                } else {
                    val anchors = listOf(statusCard, connectionSection, outputSection,
                        microphoneSection, advancedSection, diagnosticsSection)
                    val candidates = anchors.take(anchors.indexOf(targetView) + 1)
                    val fittingAnchor = candidates.firstOrNull { anchor ->
                        targetRect.bottom - rectInContent(anchor).top <= viewport
                    }
                    fittingAnchor?.let { rectInContent(it).top } ?: targetRect.top
                }
            }
            else -> error("Unknown screenshot scene: $scene")
        }
        scrollView.scrollTo(0, rawScrollY.coerceIn(0, maxScroll))
    }

    private fun connectSelected() {
        if (!screenResumed || !connectButton.isEnabled) return
        if (microphoneView.resumeIssue != null) {
            if (microphoneView.needsResumeOutput) selectOutput() else selectMicrophone()
            return
        }
        if (microphoneView.canResume) {
            if (microphoneView.mode.playback && !microphoneView.input.kind.bluetooth &&
                requestOutputConsent(PendingOutputPermission(selectedOutput, outputPermissionScope(), OutputPermissionAction.RESUME_DUPLEX))) return
            microphone?.resumeFromActivity(); return
        }
        scannedInvitation?.let { scan ->
            if (scan === ScannedInvitation.Rejected) return
            val code = scan.forConnect(System.currentTimeMillis())
            if (code == null) {
                // A delayed callback must not leave an expired preview or fall through to saved.
                showExpiredScan()
            } else connect(code)
            return
        }
        val entered = invitationInput.text.toString().trim()
        if (entered.isNotEmpty()) { connect(entered); return }
        val saved = savedConnections.connection()
        if (saved != null) connect(saved, true)
        else {
            connectionSection.expand(true)
            invitationInput.error = getString(R.string.invitation_required)
            invitationInput.requestFocus()
            updateControls()
        }
    }

    private fun consentChanged(start: ConnectionConsent): Boolean {
        preferences = AppAudioSettings.load(this)
        val refusal = start.refusal(savedConnections.revisionForVoice(), preferences,
            VoiceSessionBridge.deviceLockedCheck(this)) ?: return false
        showConnectionFailure(refusal)
        updateControls()
        return true
    }

    private fun connect(text: String, reconnect: Boolean = false, voiceStart: VoiceStart? = null,
        consent: ConnectionConsent = ConnectionConsent(savedConnections.revisionForVoice(), preferences, voiceStart)) {
        pairingConnect.cancel()
        if (consentChanged(consent)) return
        if (playback == null || sessionView.busy || microphoneView.ownsSession || pendingMicrophoneText != null ||
            pendingOutputPermission != null || pendingConnect || savedState.working) return
        savedConnections.dismissPairingFailure()
        invitationInput.error = null
        clearDiscovery()
        clearScan()
        if (PairingInvitation.isPairingLink(text)) { pairWithWindows(text); return }
        try {
            if (LanInvitation.parse(text).expired()) {
                showInvitationFailure(EXPIRED_CONNECTION_LINK, R.string.connection_link_expired)
                return
            }
        }
        catch (_: Exception) { showInvitationFailure(getString(R.string.invalid_invitation)); return }
        if (preferences.connectionMode.playback && (!preferences.microphoneEnabled || !selectedMicrophone.kind.bluetooth) &&
            requestOutputConsent(PendingOutputPermission(selectedOutput, outputPermissionScope(),
                OutputPermissionAction.CONNECT, text, reconnect, consent))) return
        if (preferences.connectionMode.playback &&
            (!preferences.microphoneEnabled || !selectedMicrophone.kind.bluetooth) && !checkOutputChoice()) return
        if (preferences.microphoneEnabled) {
            requestMicrophone(text, preferences.connectionMode, consent)
            return
        }
        idleMessage = null
        showingMicrophone = false
        microphoneEndCards.clear()
        pendingConnect = true
        updateControls()
        try {
            invitationInput.text.clear()
            reportCopy.reset()
            latestDiagnostics = null; copyButton.isEnabled = false
            playback?.connectFromActivity(text, preferences.fastRecovery, localBaseline, reconnect,
                preferences.outputEnabled, selectedOutput, preferences.adaptiveJitterHold, consent.discoveryRevision)
        } catch (_: RuntimeException) {
            pendingConnect = false
            showConnectionFailure(PLAYBACK_START_FAILED)
            updateControls()
        }
    }

    private fun selectMicrophone() {
        if (!screenResumed || !microphoneInputButton.isEnabled) return
        try {
            val choices = MicrophoneRouting.choices(this, localized = true)
            val menu = AudioDeviceMenu(choices.map { it.selection }, MicrophoneSelection::lostPort, outputPermissionScope())
            showDialog(AlertDialog.Builder(this).setTitle(R.string.microphone_input_title)
                .setItems(choices.map { it.title }.toTypedArray()) { clicked, index ->
                    if (!acceptsAudioMenu(clicked, menu) || !microphoneInputButton.isEnabled) return@setItems
                    val choice = menu.selection(index) ?: run {
                        updateControls()
                        if (acceptsAudioMenu(clicked, menu)) showConnectionNotice(R.string.microphone_choice_gone)
                        return@setItems
                    }
                    if (!microphoneView.ownsSession && choice.kind != MicrophoneKind.BUILT_IN) {
                        val current = runCatching { MicrophoneRouting.choices(this) }.getOrNull()
                        if (!choice.canSaveChoice || choice.listedChoice(current) == null) {
                            updateControls()
                            showConnectionNotice(if (choice.canSaveChoice) R.string.microphone_choice_gone
                                else R.string.bluetooth_choice_unknown)
                            return@setItems
                        }
                    }
                    chooseMicrophone(choice.copy(leStereo = preferences.leStereo))
                }.setNeutralButton(R.string.more_bluetooth_devices) { clicked, _ ->
                    if (acceptsAudioMenu(clicked, menu)) showBluetoothDeviceHelp()
                }
                .setNegativeButton(android.R.string.cancel, null).create(), menu)
        } catch (_: RuntimeException) {
            showConnectionFailure(getString(R.string.microphone_list_failed))
        }
    }

    private fun chooseMicrophone(selection: MicrophoneSelection) {
        if (!screenResumed || !microphoneInputButton.isEnabled) return
        if (!microphoneView.ownsSession) {
            selectedMicrophone = selection; rememberedInput = selection
            preferences = AppAudioSettings.selectInput(this, selection)
            idleMessage = MicrophonePermissions.afterDeviceChoice(idleMessage, microphoneRetry)
            updateControls()
            return
        }
        val token = microphone?.inputActionToken() ?: return
        pendingInputChoice = PendingInputChoice(token, selection, selectedOutput)
        idleMessage = null
        val missing = MicrophonePermissions.missing(selection.kind, ::permissionGranted) +
            (if (microphoneView.mode.playback && !selection.kind.bluetooth)
                OutputPermissions.missing(selectedOutput.kind, ::permissionGranted) else emptyList())
        if (missing.isEmpty()) { inputChoiceReady = true; consumeInputChoice() }
        else {
            updateControls()
            // The permission query and device refresh can outlast the pause.
            if (microphone?.inputActionToken() != token) {
                pendingInputChoice = null
                updateControls()
                return
            }
            inputChoicePermission.launch(missing.toTypedArray())
        }
    }

    private fun consumeInputChoice() {
        val pending = pendingInputChoice ?: return
        if (!inputChoiceReady || !screenResumed || !screenVisible || microphone == null) return
        pendingInputChoice = null; inputChoiceReady = false
        if (!pending.matches(microphone?.inputActionToken())) { updateControls(); return }
        MicrophonePermissions.inputDenial(pending.selection.kind, ::permissionGranted)?.let {
            showConnectionFailure(it); updateControls(); return
        }
        val selected = MicrophoneRouting.refresh(this, pending.selection, revealAddress = true)
            ?: run { showConnectionFailure(MicrophoneRouteProblem.UNAVAILABLE.detail); updateControls(); return }
        val output = if (microphoneView.mode.usesMediaOutput(selected.kind)) {
            resolveOutputChoice(pending.outputRemoved || pending.originalOutput !== selectedOutput)
                ?: run { updateControls(); return }
        } else selectedOutput
        if (microphone?.switchInputFromActivity(MicrophoneDevices(selected, output), pending.generation) != true)
            showConnectionFailure(getString(R.string.input_change_unavailable))
        updateControls()
    }

    private fun checkOutputChoice(): Boolean {
        selectedOutput = resolveOutputChoice() ?: return false
        rememberedOutput = selectedOutput
        return true
    }

    private fun resolveOutputChoice(removed: Boolean = false): OutputSelection? {
        OutputPermissions.denial(selectedOutput.kind, ::permissionGranted)?.let { showConnectionFailure(it); return null }
        val refreshed = if (removed) null else OutputDevices.refresh(this, selectedOutput, revealAddress = true)
        if (!preferences.needsOutputSelection(selectedOutput) && refreshed != null) return refreshed
        outputSection.expand(true)
        showConnectionFailure(getString(R.string.output_reselect),
            routeBlocked = !microphoneView.ownsSession && !sessionView.retained)
        return null
    }

    private fun showOutputChoiceFailure(detail: String, action: OutputPermissionAction = OutputPermissionAction.SELECT) {
        showConnectionFailure(detail, routeBlocked = action == OutputPermissionAction.CONNECT)
        if (action == OutputPermissionAction.SELECT)
            liveOutputWarning = LiveOutputWarning.forPicker(detail, sessionView, microphoneView)
    }

    private fun selectOutput() {
        if (!screenResumed || !outputDeviceButton.isEnabled) return
        try {
            val choices = OutputDevices.choices(this, localized = true)
            val menu = AudioDeviceMenu(choices.map { it.selection }, OutputSelection::lostPort, outputPermissionScope())
            showDialog(AlertDialog.Builder(this).setTitle(R.string.choose_output)
                .setItems(choices.map { it.title }.toTypedArray()) { clicked, index ->
                    if (!acceptsAudioMenu(clicked, menu) || !outputDeviceButton.isEnabled) return@setItems
                    val selected = menu.selection(index) ?: run {
                        updateControls()
                        if (acceptsAudioMenu(clicked, menu)) showConnectionNotice(R.string.output_change_unavailable)
                        return@setItems
                    }
                    if (!requestOutputConsent(PendingOutputPermission(selected, outputPermissionScope(picker = true),
                            OutputPermissionAction.SELECT)))
                        applyOutputChoice(selected)
                }.setNeutralButton(R.string.more_bluetooth_devices) { clicked, _ ->
                    if (acceptsAudioMenu(clicked, menu)) showBluetoothDeviceHelp()
                }
                .setNegativeButton(android.R.string.cancel, null).create(), menu)
        } catch (_: RuntimeException) {
            showOutputChoiceFailure(getString(R.string.output_change_unavailable))
        }
    }

    // A newer Windows choice can arrive while Nearby devices is open, without
    // changing the session. Only a pending picker competes with that choice.
    private fun outputPermissionScope(picker: Boolean = false): OutputPermissionScope = when {
        microphoneView.ownsSession -> OutputPermissionScope(microphoneView.mode, microphone?.outputActionToken(),
            microphoneView.session.outputChoiceRevision.takeIf { picker })
        sessionView.retained -> OutputPermissionScope(StreamMode.PLAYBACK, playback?.outputActionToken(),
            sessionView.outputChoiceRevision.takeIf { picker })
        else -> OutputPermissionScope(null, null)
    }
    private fun showBluetoothDeviceHelp() {
        if (!screenResumed || !screenVisible) return
        val scope = outputPermissionScope()
        val confirmation = AudioDeviceMenu.confirmation(scope)
        if (!confirmation.keepFor(scope)) return
        val stopping = scope.mode != null
        // The second dialog must retire with its session just like the list it replaced.
        fun showDialog(dialog: AlertDialog) = this@MainActivity.showDialog(dialog, confirmation)

        // A system picker cannot identify an absent audio port for our pinned
        // selection. Stop first; never discard the pin or infer a new one from
        // a route name. Returning from Android grants no reconnect/mic consent.
        fun open(action: () -> Unit) {
            if (!acceptsAudioMenu(confirmation)) return
            stopPlayback()
            action()
        }
        showDialog(AlertDialog.Builder(this).setTitle(R.string.more_bluetooth_devices)
            .setMessage(getString(R.string.bluetooth_device_help) +
                if (stopping) "\n\n" + getString(R.string.device_picker_stops_session) else "")
            .setPositiveButton(if (stopping) R.string.stop_and_open_output_picker else R.string.android_output_picker) { _, _ ->
                open { openAndroidOutputPicker() }
            }
            .setNeutralButton(if (stopping) R.string.stop_and_open_bluetooth_settings else R.string.bluetooth_settings) { _, _ ->
                open { openBluetoothSettings() }
            }
            .setNegativeButton(android.R.string.cancel, null).create())
    }
    private fun openAndroidOutputPicker() {
        if (!screenResumed || !screenVisible) return
        if (Build.VERSION.SDK_INT >= 34 && runCatching {
                android.media.MediaRouter2.getInstance(this).showSystemOutputSwitcher()
            }.getOrDefault(false)) return
        // Older Android versions and OEMs may not provide the system dialog.
        openBluetoothSettings()
    }
    private fun openBluetoothSettings() {
        if (!screenResumed || !screenVisible) return
        try { startActivity(Intent(android.provider.Settings.ACTION_BLUETOOTH_SETTINGS)) }
        catch (_: RuntimeException) { showConnectionFailure(getString(R.string.bluetooth_settings_unavailable)) }
    }
    private fun requestOutputConsent(pending: PendingOutputPermission): Boolean {
        if (pending.selection.requiresReselection) {
            outputSection.expand(true)
            showOutputChoiceFailure(getString(R.string.output_reselect), pending.action)
            return true
        }
        val missing = OutputPermissions.missing(pending.selection.kind, ::permissionGranted)
        if (missing.isEmpty()) return false
        pendingOutputPermission = pending; outputPermissionReady = false
        // Nearby devices access can be requested before a Bluetooth choice is applied.
        val picker = pending.action == OutputPermissionAction.SELECT
        idleMessage = if (picker) MicrophonePermissions.afterDeviceChoice(idleMessage, microphoneRetry) else null
        if (!picker) outputSection.expand(true)
        updateControls()
        // Expiry publishes the ending synchronously. Clear the prompt and redraw that card.
        if (picker && microphoneView.duplexPaused && microphone?.expirePauseIfNeeded() == true) {
            pendingOutputPermission = null
            updateControls()
            return true
        }
        outputPermission.launch(missing.toTypedArray())
        if (picker) outputSection.expand(true)
        return true
    }
    private fun showOutputDenial(pending: PendingOutputPermission, denial: String) {
        val pickerOnly = pending.action == OutputPermissionAction.SELECT
        if (pickerOnly && !pending.scope.matches(outputPermissionScope(picker = true))) {
            updateControls(); return
        }
        val message = pending.scope.denialMessage(denial, pickerOnly, idleMessage, microphoneRetry)
        if (message != null && pickerOnly) showOutputChoiceFailure(message)
        else if (message != null) showConnectionFailure(message)
        else showConnectionNotice(R.string.bluetooth_choice_unknown)
        updateControls()
    }
    private fun consumeOutputPermission() {
        val pending = pendingOutputPermission ?: return
        if (!outputPermissionReady || !screenResumed || !screenVisible || playback == null ||
            (microphoneView.ownsSession && microphone == null)) return
        if (!pending.scope.matches(outputPermissionScope(picker = pending.action == OutputPermissionAction.SELECT))) {
            pendingOutputPermission = null; outputPermissionReady = false; updateControls(); return
        }
        // A focus interruption can still be disposing its old peer. Wait for
        // the retained pause instead of applying a selection during teardown.
        val current = if (microphoneView.ownsSession) microphoneView.session else sessionView
        if (current.phase == SessionPhase.PAUSING) return
        pendingOutputPermission = null; outputPermissionReady = false
        if (pending.action == OutputPermissionAction.RESUME_DUPLEX && !microphoneView.canResume) {
            // A removal may have replaced Resume with a device picker.
            updateControls()
            return
        }
        OutputPermissions.denial(pending.selection.kind, ::permissionGranted)?.let {
            showOutputDenial(pending, it); return
        }
        val selected = OutputDevices.refresh(this, pending.selection, revealAddress = true)
            ?: run {
                showOutputChoiceFailure(getString(R.string.output_reselect), pending.action)
                updateControls()
                return
            }
        when (pending.action) {
            OutputPermissionAction.SELECT -> applyOutputChoice(selected)
            OutputPermissionAction.CONNECT -> {
                selectedOutput = selected; rememberedOutput = selected
                pending.text?.let { connect(it, pending.reconnect, consent = pending.consent ?: return) }
            }
            OutputPermissionAction.RESUME_DUPLEX -> {
                if (pending.voiceResume && VoiceSessionBridge.deviceLockedCheck(this)) {
                    showVoiceFeedback(getString(R.string.voice_unlock_first))
                    updateControls()
                    return
                }
                if (microphone?.resumeAfterOutputPermission(selected) != true &&
                    microphoneView.canResume && pending.scope.matches(outputPermissionScope())) {
                    showConnectionFailure(OutputPermissions.denial(selected.kind, ::permissionGranted)
                        ?: getString(R.string.output_reselect))
                }
            }
        }
        updateControls()
    }
    private fun applyOutputChoice(choice: OutputSelection) {
        val selected = OutputDevices.refresh(this, choice, revealAddress = true)
            ?: run { showOutputChoiceFailure(getString(R.string.output_reselect)); updateControls(); return }
        val accepted = when {
            microphoneView.ownsSession -> microphone?.setOutputSelection(selected) == true
            sessionView.retained -> playback?.setOutputSelection(selected) == true
            !selected.canSaveChoice -> {
                updateControls()
                showConnectionNotice(R.string.bluetooth_choice_unknown)
                return
            }
            else -> { preferences = AppAudioSettings.selectOutput(this, selected); true }
        }
        if (accepted) {
            selectedOutput = selected; rememberedOutput = selected
            idleMessage = MicrophonePermissions.afterDeviceChoice(idleMessage, microphoneRetry)
        }
        // The setter can expire a paused session and publish its ending before it returns.
        else if (microphoneView.ownsSession || sessionView.retained)
            showOutputChoiceFailure(getString(R.string.output_change_unavailable))
        updateControls()
    }

    private fun canUsePhoneSpeaker(): Boolean = when {
        microphoneView.ownsSession -> microphoneView.mode.playback && !microphoneView.input.kind.bluetooth &&
            microphoneView.session.canUsePhoneSpeaker
        sessionView.retained -> sessionView.canUsePhoneSpeaker
        else -> false
    }

    private fun canFollowAndroidOutput(): Boolean = when {
        microphoneView.ownsSession -> microphoneView.mode.usesMediaOutput(microphoneView.input.kind) &&
            microphoneView.session.canFollowAndroidOutput
        sessionView.retained -> sessionView.canFollowAndroidOutput
        else -> false
    }

    private fun changeOutputFromStatus() {
        if (!screenResumed || !screenVisible || !outputActionButton.isEnabled || !outputDeviceButton.isEnabled) {
            updateControls(); return
        }
        // Use the existing route-selection path and current session. It verifies
        // the new route before releasing audio, without starting or unmuting capture.
        when {
            canUsePhoneSpeaker() -> applyOutputChoice(OutputSelection.fallbackSpeaker())
            canFollowAndroidOutput() -> applyOutputChoice(OutputSelection())
            else -> updateControls()
        }
    }

    private fun requestMicrophone(text: String, mode: StreamMode, consent: ConnectionConsent) {
        if (!screenResumed || microphone == null) return
        if (LanInvitation.parse(text).version != 3) {
            connectionSection.expand(true)
            showConnectionFailure(getString(R.string.perm_pair_before_mic)); return
        }
        if (preferences.needsInputSelection(selectedMicrophone) || selectedMicrophone.requiresReselection) {
            microphoneSection.expand(true)
            showConnectionFailure(getString(R.string.microphone_reselect), routeBlocked = true); return
        }
        idleMessage = null
        showingMicrophone = true
        pendingMicrophoneText = text
        pendingMicrophoneMode = mode
        pendingMicrophoneConsent = consent
        val permissions = MicrophonePermissions.missing(selectedMicrophone.kind, ::permissionGranted).toMutableList()
        if (permissions.isEmpty()) {
            microphonePermissionReady = true; consumeMicrophonePermission()
        } else {
            updateControls()
            if (Build.VERSION.SDK_INT >= 33 && !permissionGranted(Manifest.permission.POST_NOTIFICATIONS))
                permissions.add(Manifest.permission.POST_NOTIFICATIONS)
            microphonePermission.launch(permissions.toTypedArray())
        }
    }

    private fun permissionGranted(permission: String): Boolean =
        checkSelfPermission(permission) == PackageManager.PERMISSION_GRANTED

    private fun clearPendingMicrophone() {
        pendingMicrophoneText = null
        microphonePermissionReady = false
        pendingMicrophoneConsent = null
    }

    private fun showMicrophoneDenial(text: String, denial: String) {
        microphoneRetry = MicrophoneRetry.forTarget(text, invitationInput.text.toString(), savedConnections.connection())
        showConnectionFailure(microphoneRetry?.guidance(preferences, ::permissionGranted) ?: denial)
        updateControls()
    }

    private fun clearMicrophoneRetry(keepDenial: Boolean = false) {
        val retry = microphoneRetry ?: return
        microphoneRetry = null
        if (retry.owns(idleMessage)) idleMessage = if (keepDenial) MicrophonePermissions.DENIED else null
    }

    private fun consumeMicrophonePermission() {
        val text = pendingMicrophoneText ?: return
        if (!microphonePermissionReady || !screenResumed || !screenVisible || microphone == null) return
        val mode = pendingMicrophoneMode
        val consent = pendingMicrophoneConsent ?: return
        clearPendingMicrophone()
        if (consentChanged(consent)) return
        if (sessionView.busy || microphoneView.ownsSession || pendingConnect || savedState.working ||
            !preferences.microphoneEnabled) {
            updateControls(); return
        }
        MicrophonePermissions.startDenial(selectedMicrophone.kind, ::permissionGranted)?.let {
            showMicrophoneDenial(text, it); return
        }
        if (mode.playback && !selectedMicrophone.kind.bluetooth && !checkOutputChoice()) { updateControls(); return }
        // Re-enumerate after permission grant while this explicit action is
        // still foreground. The selected exact port can now reveal its address;
        // a different port cannot initialize an addressless identity.
        val input = MicrophoneRouting.refresh(this, selectedMicrophone, revealAddress = true)
            ?: run {
                showConnectionFailure(MicrophoneRouteProblem.UNAVAILABLE.detail, routeBlocked = true)
                updateControls()
                return
            }
        val devices = MicrophoneDevices(input, selectedOutput)
        try {
            clearDiscovery(); stopLocalPlayback()
            if (sessionView.retained) playback?.stopFromActivity()
            PausedPlayback.clear(this) // Media Play must never recreate this microphone session.
            reportCopy.reset()
            latestDiagnostics = null; copyButton.isEnabled = false
            invitationInput.text.clear()
            microphone?.connectFromActivity(text, mode, devices, preferences.outputEnabled,
                preferences.fastRecovery, preferences.adaptiveJitterHold, consent.discoveryRevision)
        } catch (error: MicrophoneRouteException) {
            showConnectionFailure(error.problem.detail)
        } catch (_: Exception) {
            showConnectionFailure(getString(R.string.mic_start_failed_activity))
        }
        updateControls()
    }

    private fun pairWithWindows(text: String) {
        if (playback == null || sessionView.busy || microphoneView.ownsSession || pendingMicrophoneText != null ||
            pendingOutputPermission != null || pendingConnect || savedState.working) return
        try {
            if (PairingInvitation.parse(text).expired()) {
                showInvitationFailure(getString(R.string.pairing_invitation_expired), R.string.connection_link_expired)
                return
            }
            if (sessionView.phase == SessionPhase.PAUSED) playback?.stopFromActivity()
            PausedPlayback.clear(this)
            val label = Build.MODEL.replace(Regex("[^A-Za-z0-9 ._()-]"), "_").take(64).ifBlank { "Android" }
            val shown = preferences
            val operation = savedConnections.pair(text, label)
            pairingConnect.begin(operation)
            pairingConsent = operation?.let { ConnectionConsent(it, shown) }
            invitationInput.text.clear()
            updateControls()
        } catch (_: Exception) {
            showInvitationFailure(INVALID_PAIRING_LINK)
        }
    }

    private fun consumeApprovedPairing() {
        if (!pairingConnect.pending) return
        val options = AppAudioSettings.load(this)
        val ready = screenResumed && playback != null && (!options.microphoneEnabled || microphone != null) &&
            !sessionView.busy && !microphoneView.ownsSession && !pendingConnect &&
            pendingMicrophoneText == null && pendingOutputPermission == null && pendingInputChoice == null
        if (!pairingConnect.take(savedState.pairingSuccessId, savedState.working, savedState.available, ready)) {
            if (!pairingConnect.pending) updateControls()
            return
        }
        val text = savedConnections.connection() ?: return
        idleMessage = null
        // The pairing operation is also the revision of its saved computer.
        connect(text, true, consent = pairingConsent ?: return)
    }

    private fun clearInvitationWarning() {
        idleMessage = idleMessageAfterInvitationEdit(idleMessage, ::getString)
        if (connectionToast === invitationToast) {
            invitationToast?.cancel()
            connectionToast = null
        }
        invitationToast = null
    }

    private fun showInvitationFailure(detail: String, notice: Int = R.string.connection_failed) {
        showConnectionFailure(detail, notice)
        invitationToast = connectionToast
    }

    private fun showConnectionFailure(detail: String, notice: Int = R.string.connection_failed, routeBlocked: Boolean = false) {
        routeBlockedConnect = routeBlocked
        liveOutputWarning = null
        idleMessage = detail
        setStatusBody(AppStrings.renderIdleMessage(this, detail, reconnectOffered = false, savedState = savedState))
        statusTitle.text = AppStrings.idleFailureTitle(this, detail)
        applyStatusTone(StatusTone.ATTENTION)
        showConnectionNotice(notice)
    }

    private fun showConnectionNotice(message: Int = R.string.connection_failed) {
        if (!screenVisible) return
        showConnectionToast(Toast.makeText(this, message, Toast.LENGTH_SHORT))
    }

    private fun showConnectionToast(toast: Toast) {
        connectionToast?.cancel()
        connectionToast = toast
        toast.addCallback(object : Toast.Callback() {
            override fun onToastHidden() {
                if (connectionToast === toast) connectionToast = null
                if (invitationToast === toast) invitationToast = null
                if (scanResultToast === toast) scanResultToast = null
            }
        })
        toast.show()
    }

    private fun renderDiscovery(view: DiscoveryView) {
        discoveryView = view
        discoveryPrompt.withdrawn(view.hosts)?.dismiss()
        setStatusNote(discoveryStatusView, AppStrings.renderDiscoveryMessage(this, view))
        discoveryButton.setText(if (view.searching) R.string.stop_discovery else R.string.find_windows)
        discoveryList.removeAllViews()
        val saved = if (view.hosts.isEmpty()) null else savedConnections.connection()?.let { LanInvitation.parse(it) }
        for (host in view.hosts) {
            discoveryList.addView(Button(this).apply {
                // Keep endpoint digits identical to the saved address and the desktop host.
                val port = host.port.toString()
                text = if (host.matches(saved)) getString(R.string.discovered_saved, host.host, port)
                    else getString(R.string.discovered_host, host.keyHint.take(12), host.host, port)
                isAllCaps = false; minHeight = dp(48); minWidth = 0; maxLines = 2
                styleTonalButton(this)
                setOnClickListener { selectDiscoveredHost(host) }
            }, stackedButtonParams(top = dp(8)))
        }
        updateControls()
    }

    private fun clearDiscovery() {
        lanDiscovery.detach()
        renderDiscovery(DiscoveryView())
    }

    private fun canSelectDiscoveredHost() = screenResumed && screenVisible && !isFinishing && !isDestroyed &&
        discoveryButton.isEnabled

    private fun acceptDiscoveryAction(clicked: android.content.DialogInterface): Boolean {
        val dialog = activeDialog ?: return false
        return dialog === clicked && discoveryPrompt.consume(dialog) && dialog.isShowing && canSelectDiscoveredHost()
    }

    private fun selectDiscoveredHost(host: DiscoveredHost) {
        if (!canSelectDiscoveredHost()) return
        if (sessionView.busy || microphoneView.ownsSession || pendingMicrophoneText != null ||
            pendingOutputPermission != null || pendingConnect || savedState.working || playback == null) return
        if (host !in discoveryView.hosts) return
        val saved = savedConnections.connection()?.let { LanInvitation.parse(it) }
        if (saved != null && host.matches(saved)) {
            val consent = ConnectionConsent(savedConnections.revisionForVoice(), preferences,
                discoveryRevision = host.retryRevision(saved, savedConnections.committedRevision))
            showDialog(AlertDialog.Builder(this).setTitle(R.string.discovered_connect_title)
                .setMessage(getString(R.string.discovered_connect_message, host.host, host.port.toString()))
                .setNegativeButton(android.R.string.cancel, null)
                .setPositiveButton(R.string.connect) { clicked, _ ->
                    if (!acceptDiscoveryAction(clicked)) return@setPositiveButton
                    if (sessionView.busy || microphoneView.ownsSession || pendingMicrophoneText != null ||
                        pendingOutputPermission != null || pendingConnect || savedState.working || playback == null) return@setPositiveButton
                    // Re-read the saved pairing after the dialog. An advertisement
                    // can suggest an endpoint, but never the key used for TLS.
                    val current = savedConnections.connection()?.let { LanInvitation.parse(it) }
                    if (current == null || !host.matches(current)) {
                        showConnectionFailure(getString(R.string.discovery_pair_first)); return@setPositiveButton
                    }
                    connect(host.connectionFor(current).pairedRecord(), true, consent = consent)
                    // SavedConnections.remember runs only after authenticated Playing.
                }.create())
        } else {
            showDialog(AlertDialog.Builder(this).setTitle(R.string.discovery_pair_title)
                .setMessage(R.string.discovery_pair_first)
                .setNegativeButton(android.R.string.cancel, null)
                .setNeutralButton(R.string.discovery_paste) { clicked, _ ->
                    if (!acceptDiscoveryAction(clicked)) return@setNeutralButton
                    clearDiscovery(); invitationInput.requestFocus()
                }
                .setPositiveButton(R.string.scan_pairing) { clicked, _ ->
                    if (acceptDiscoveryAction(clicked)) scanPairing()
                }.create())
        }
        val dialog = activeDialog ?: return
        discoveryPrompt.open(host, dialog)
        dialog.setOnDismissListener {
            discoveryPrompt.consume(dialog)
            if (activeDialog === dialog) activeDialog = null
        }
    }

    private fun changeAddress() {
        val text = savedConnections.connection() ?: return
        val connection = LanInvitation.parse(text)
        if (connection.version != 3) return
        val fields = LinearLayout(this).apply {
            orientation = LinearLayout.VERTICAL
            setPadding(dp(20), dp(8), dp(20), dp(8))
            addView(help(R.string.address_explanation))
        }
        // Both values are prefilled, so hints alone never identify the fields.
        fun field(label: Int, value: String, input: EditText): EditText {
            input.apply {
                id = View.generateViewId()
                setText(value)
                textDirection = View.TEXT_DIRECTION_LTR
            }
            fields.addView(help(label).apply { labelFor = input.id })
            fields.addView(input)
            return input
        }
        val host = field(R.string.address_host, connection.host, EditText(this).apply {
            inputType = android.text.InputType.TYPE_CLASS_TEXT or android.text.InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS
            setSingleLine()
        })
        val port = field(R.string.address_port, connection.port.toString(), connectionNumberField(this))
        val dialog = AlertDialog.Builder(this).setTitle(R.string.change_address)
            .setView(ScrollView(this).apply { addView(fields) })
            .setNegativeButton(android.R.string.cancel, null)
            .setPositiveButton(R.string.address_save, null).create()
        dialog.setOnShowListener {
            dialog.getButton(AlertDialog.BUTTON_POSITIVE).setOnClickListener {
                // Discard an editor opened for a different PC or before another setup took over.
                if (dialog !== activeDialog || !screenResumed || !addressButton.isEnabled ||
                    savedConnections.connection() != text) {
                    dialog.dismiss()
                    return@setOnClickListener
                }
                host.error = null
                port.error = null
                when (val edit = AddressEdit.check(connection.host, connection.port, host.text.toString(), port.text.toString())) {
                    AddressEdit.InvalidPort -> {
                        port.error = getString(R.string.address_invalid_port)
                        port.requestFocus()
                    }
                    AddressEdit.InvalidHost -> {
                        host.error = getString(R.string.address_invalid_host)
                        host.requestFocus()
                    }
                    AddressEdit.Unchanged -> dialog.dismiss()
                    is AddressEdit.Change -> {
                        dialog.dismiss()
                        try {
                            if (sessionView.phase == SessionPhase.PAUSED) playback?.stopFromActivity()
                            PausedPlayback.clear(this)
                            savedConnections.updateAddress(edit.host, edit.port)
                        } catch (_: Exception) {
                            showConnectionFailure(getString(R.string.address_change_failed))
                        }
                    }
                }
            }
        }
        showDialog(dialog)
    }

    private fun startLocalOutput() {
        // A second queued click must not replace the only handle to the running probe.
        if (!screenResumed || !localButton.isEnabled || localProbe != null || isFinishing || isDestroyed) return
        if (sessionView.busy || microphoneView.ownsSession || pendingMicrophoneText != null || pendingOutputPermission != null) return
        val hasFocus = localFocus.acquire(sessionView.phase, ::stopLocalPlayback) { playback?.stopFromActivity() }
        if (!hasFocus) {
            if (sessionView.phase == SessionPhase.PAUSED) showConnectionNotice(R.string.focus_denied)
            else showConnectionFailure(LOCAL_OUTPUT_BUSY, R.string.focus_denied)
            return
        }
        val current = ++generation
        connectButton.isEnabled = false; localButton.isEnabled = false
        fastRecovery.isEnabled = false; adaptiveJitterHold.isEnabled = false; keepMicrophoneActive.isEnabled = false
        invitationInput.isEnabled = false; stopButton.isEnabled = true
        clickButton.isEnabled = true
        reportCopy.reset(localTest = true)
        localBaseline = null; latestDiagnostics = null; copyButton.isEnabled = false
        window.addFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
        idleMessage = null
        localProbe = LocalOutputProbe({ snapshot -> handler.post {
            if (current == generation) {
                localBaseline = snapshot
                val report = "Local output baseline · phone uptime ${snapshot.capturedUptimeMs} ms\n" +
                    getString(R.string.local_output_instructions) + "\n" + snapshot.text()
                reportCopy.probe(report)
                updateControls()
            }
        } }, { message -> handler.post {
            if (current == generation) {
                stopPlayback()
                showConnectionFailure(message, R.string.local_output_failed)
            }
        } })
        localProbe?.start()
        updateControls()
    }

    private val awaitingVoiceStart: Boolean
        get() = pendingVoiceCommand?.action == VoiceCommandAction.CONNECT ||
            pendingVoiceCommand?.action == VoiceCommandAction.RESUME

    private fun connectionSetupPending(): Boolean =
        pendingInputChoice != null || pendingMicrophoneText != null || pendingOutputPermission != null ||
            pendingConnect || pairingConnect.pending

    private fun cancelPendingSetup(): Boolean {
        val pending = pendingVoiceCommand != null || voiceConfirmDialog != null || connectionSetupPending() ||
            (screenVisible && savedState.pairing) || localProbe != null
        if (!pending) return false
        handler.removeCallbacks(voiceCommandRunner)
        pendingVoiceCommand = null
        dismissVoiceConfirmDialog()
        pendingConnect = false
        pairingConnect.cancel()
        pendingOutputPermission = null; outputPermissionReady = false
        clearPendingMicrophone()
        pendingInputChoice = null; inputChoiceReady = false
        if (screenVisible && savedState.pairing) savedConnections.cancelPairing()
        if (localProbe != null) stopLocalPlayback()
        else if (screenVisible) updateControls()
        return true
    }

    private fun stopPlayback() {
        VoiceSessionBridge.handoff.stop()
        if (microphoneView.ownsSession) microphone?.stopFromActivity()
        else if (sessionView.retained) playback?.stopFromActivity()
    }

    private fun stopLocalPlayback() {
        val hadLocalPlayback = localProbe != null
        ++generation
        localProbe?.close(); localProbe = null
        localFocus.release()
        updateControls()
        window.clearFlags(WindowManager.LayoutParams.FLAG_KEEP_SCREEN_ON)
        if (hadLocalPlayback) { idleMessage = null; updateControls() }
    }

    private fun changeOutput(enabled: Boolean) {
        if (!outputEnabled.isEnabled) { updateControls(); return }
        when {
            microphoneView.ownsSession -> microphone?.setOutputEnabled(enabled)
            sessionView.retained -> playback?.setOutputEnabled(enabled)
            else -> preferences = AppAudioSettings.update(this) { it.copy(outputEnabled = enabled) }
        }
        updateControls()
    }

    private fun changeMicrophone(enabled: Boolean) {
        if (!microphoneEnabled.isEnabled) { updateControls(); return }
        if (microphoneView.ownsSession) microphone?.setMuted(!enabled)
        else preferences = AppAudioSettings.update(this) { it.copy(microphoneEnabled = enabled) }
        updateControls()
    }

    private fun formatWithAvailability(base: String, maskedChoice: Boolean, available: Boolean, needsNearby: () -> Boolean): String {
        val statusRes = when {
            maskedChoice && needsNearby() -> R.string.device_avail_nearby_needed
            available -> return base
            maskedChoice -> R.string.device_avail_verify
            else -> R.string.device_avail_unavailable
        }
        return getString(R.string.device_with_status, base, getString(statusRes))
    }

    private fun updateControls() {
        if (audioMenu?.keepFor(outputPermissionScope()) == false) dismissAudioMenu()
        if (renderingControls) return
        renderingControls = true
        try {
            liveOutputWarning?.let { warning ->
                if (idleMessage != warning.message) liveOutputWarning = null
                else if (warning.resolved(sessionView, microphoneView)) {
                    idleMessage = null
                    liveOutputWarning = null
                }
            }
            preferences = AppAudioSettings.load(this)
            val local = localProbe != null
            val setupPending = awaitingVoiceStart || connectionSetupPending()
            val idle = !setupPending && !sessionView.busy && !microphoneView.ownsSession &&
                !local && playback != null && !savedState.working
            val loadingChoices = idle && !sessionView.retained
            if (loadingChoices) {
                // A direct or masked port comes back only while still attached.
                selectedMicrophone = AppAudioSettings.input(this)
                selectedOutput = AppAudioSettings.output(this)
                rememberedInput = selectedMicrophone; rememberedOutput = selectedOutput
            }
            if (!sessionView.retained && !microphoneView.ownsSession) OutputDevices.refresh(this, selectedOutput)?.let {
                selectedOutput = it; rememberedOutput = it
            }
            if (!microphoneView.ownsSession) MicrophoneRouting.refresh(this, selectedMicrophone)?.let {
                selectedMicrophone = it; rememberedInput = it
            }
            val selection = if (microphoneView.ownsSession) microphoneView.input else selectedMicrophone
            val inputNeedsSelection = if (microphoneView.ownsSession) selection.requiresReselection
                else preferences.needsInputSelection(selection)
            val current = displayedSession
            val mode = when {
                microphoneView.ownsSession -> microphoneView.mode
                sessionView.retained -> StreamMode.PLAYBACK
                else -> null
            }
            volumeControlStream = if (microphoneView.session.active &&
                microphoneView.session.phase != SessionPhase.PAUSING && selection.kind.bluetooth)
                AudioManager.STREAM_VOICE_CALL else AudioManager.STREAM_MUSIC

            outputEnabled.isChecked = if (mode != null) mode.playback && current.outputEnabled else preferences.outputEnabled
            outputEnabled.setText(if (mode?.playback == true && current.outputPaused) R.string.enable_audio_paused
                else R.string.enable_audio)
            outputEnabled.stateDescription = getString(outputStateResource(current, mode))
            outputEnabled.isEnabled = !setupPending && (if (mode != null) mode.playback && current.canSetOutput &&
                (if (mode.microphone) microphone != null else playback != null) else idle)
            val helpResource = when {
                mode != null && !mode.playback -> R.string.output_unavailable
                mode?.microphone == true && selection.kind.bluetooth -> R.string.headset_output_help
                else -> R.string.output_help
            }
            outputHelp.text = (current.localizedOutputPauseDetail(this)?.takeIf { mode?.playback == true && current.outputEnabled }?.plus("\n\n") ?: "") + getString(helpResource)
            outputSettingsButton.isEnabled = idle
            // On return, the retained snapshot can arrive before its service binds.
            outputDeviceButton.isEnabled = !setupPending && (idle || (mode?.playback == true &&
                (if (mode.microphone) microphone != null else playback != null) && current.phase in
                listOf(SessionPhase.PLAYING, SessionPhase.RECOVERING, SessionPhase.ROUTE_RECOVERING,
                    SessionPhase.PAUSED, SessionPhase.INTERRUPTED)))
            val outputActionAvailable = canUsePhoneSpeaker() || canFollowAndroidOutput()
            outputActionButton.setText(if (canUsePhoneSpeaker()) R.string.use_phone_speaker else R.string.follow_android_output)
            outputActionButton.visibility = if (outputActionAvailable) android.view.View.VISIBLE else android.view.View.GONE
            outputActionButton.isEnabled = outputDeviceButton.isEnabled && outputActionAvailable
            val outputNeedsSelection = selectedOutput.requiresReselection || preferences.needsOutputSelection(selectedOutput)
            val outputReady = !outputNeedsSelection && OutputDevices.available(this, selectedOutput)
            val reconnectedOutput = loadingChoices && outputWarningResolved(routeBlockedConnect,
                preferences.connectionMode, selection.kind, outputReady) && idleMessage == getString(R.string.output_reselect)
            if (reconnectedOutput || OutputPermissions.denialResolved(idleMessage, ::permissionGranted)) {
                idleMessage = null
                routeBlockedConnect = false
            }
            val outputs = runCatching { OutputDevices.choices(this, localized = true) }.getOrNull()
            val listedOutput = outputs?.let { selectedOutput.listedChoice(it) }
            val outputTitle = listedOutput?.title ?: selectedOutput.kind.localizedLabel(this)
            outputDeviceButton.text = if (outputNeedsSelection) getString(R.string.choose_output)
                else formatWithAvailability(
                    getString(if (mode?.microphone == true && selection.kind.bluetooth) R.string.next_media_output
                        else R.string.selected_output, outputTitle),
                    selectedOutput.maskedPort && (if (outputs != null) listedOutput != null else loadingChoices),
                    outputReady,
                ) {
                    OutputPermissions.missing(selectedOutput.kind, ::permissionGranted).isNotEmpty()
                }
            updateVolume((mode?.playback ?: true) && current.phase != SessionPhase.STOPPING)

            // Only retained duplex pauses offer Resume. Recovery resumes on its own.
            val duplexPaused = microphoneView.duplexPaused
            microphoneEnabled.setText(if (duplexPaused) R.string.enable_microphone_on_resume else R.string.enable_microphone)
            microphoneEnabled.isChecked = when {
                mode?.microphone == true -> !microphoneView.muted
                mode != null -> false
                else -> preferences.microphoneEnabled
            }
            microphoneEnabled.isEnabled = !setupPending && when {
                mode?.microphone == true -> microphone != null && microphoneView.canSetMuted(!microphoneView.muted)
                mode != null -> false
                else -> idle
            }
            microphoneToggleHelp.setText(when {
                mode != null && !mode.microphone -> R.string.microphone_unavailable
                duplexPaused -> R.string.microphone_paused_help
                microphoneView.ownsSession && microphoneView.changing -> R.string.microphone_updating
                inputNeedsSelection -> R.string.microphone_reselect
                else -> R.string.microphone_help
            })
            microphoneInputButton.isEnabled = !setupPending && (idle || (microphone != null && microphoneView.canChooseInput))
            val choices = runCatching { MicrophoneRouting.choices(this, localized = true) }.getOrNull()
            val listed = selection.listedChoice(choices)
            val inputTitle = listed?.title ?: selection.kind.localizedLabel(this)
            val inputReady = !inputNeedsSelection &&
                (microphoneView.ownsSession || MicrophoneRouting.available(this, selection))
            if (loadingChoices && inputWarningResolved(routeBlockedConnect, preferences.connectionMode,
                    inputReady && listed != null, idleMessage, getString(R.string.microphone_reselect))) {
                idleMessage = null
                routeBlockedConnect = false
            }
            microphoneInputButton.text = if (inputNeedsSelection) getString(R.string.microphone_input)
                else formatWithAvailability(
                    getString(R.string.selected_microphone, inputTitle),
                    !microphoneView.ownsSession && selection.maskedPort && (if (choices != null) listed != null else loadingChoices),
                    inputReady,
                ) {
                    !permissionGranted(Manifest.permission.BLUETOOTH_CONNECT)
                }
            val notice = microphoneInputNotice(choices, microphoneInputButton.isEnabled)
            microphoneInputHelp.text = getString(when {
                microphoneView.leMicOnly -> R.string.le_mic_only_help
                selection.leStereoRequested -> R.string.mic_help_le_stereo
                selection.kind == MicrophoneKind.LE -> R.string.mic_help_le_mono
                selection.kind == MicrophoneKind.SCO -> R.string.mic_help_sco
                needsMicOnlyEchoHelp(mode, preferences, selection.kind) -> R.string.microphone_echo_no_playback
                else -> R.string.mic_help_default
            }) + if (notice == null) "" else "\n${getString(notice)}"
            leStereoPlayback.visibility = if (selection.kind == MicrophoneKind.LE) View.VISIBLE else View.GONE
            leStereoPlayback.setText(if (microphoneView.leMicOnly) R.string.le_mic_only_profile else R.string.le_stereo)
            leStereoPlayback.isEnabled = microphoneInputButton.isEnabled && selection.kind == MicrophoneKind.LE
            leStereoPlayback.isChecked = selection.leStereo
            echoCancellation.isChecked = preferences.echoCancellation
            noiseReduction.isChecked = preferences.noiseReduction
            echoCancellation.isEnabled = idle && !selection.kind.bluetooth && preferences.outputEnabled
            noiseReduction.isEnabled = idle && !selection.kind.bluetooth
            processingHelp.setText(if (selection.kind.bluetooth) R.string.microphone_processing_bluetooth else R.string.microphone_processing_help)
            allowWindowsSettings.isChecked = AppPhoneControlSettings.enabled(this)
            fastRecovery.isChecked = preferences.fastRecovery
            adaptiveJitterHold.isChecked = preferences.adaptiveJitterHold
            keepMicrophoneActive.isChecked = preferences.keepMicrophoneActive

            val resume = duplexPaused && microphone != null && !setupPending &&
                (microphoneView.canResume || microphoneView.canChooseInput)
            val entered = invitationInput.text.toString().trim()
            val scan = scannedInvitation
            // A cleared link or expired scan must not leave a retry instruction for an unavailable target.
            val hasTarget = hasConnectionTarget(entered, savedState.available, scan)
            microphoneRetry?.let { retry ->
                if (!retry.owns(idleMessage) || scan != null || !savedState.available || savedState.working ||
                    sessionView.busy || microphoneView.ownsSession) clearMicrophoneRetry()
            }
            idleMessage = microphoneRetry?.guidance(preferences, ::permissionGranted)
                ?: MicrophonePermissions.idleMessage(idleMessage, preferences, hasTarget, ::permissionGranted)
            clearScanButton.isGone = scan == null
            clearScanButton.isEnabled = idle
            desktopAppLink.isEnabled = canOpenDesktopPage(idle, entered, scan, discoveryView)
            shareDesktopButton?.isGone = savedState.available || !desktopAppLink.isEnabled
            connectButton.isEnabled = resume || canConnectFromIdle(
                idle = idle,
                entered = entered,
                savedAvailable = savedState.available,
                microphoneEnabled = preferences.microphoneEnabled,
                microphoneReady = microphone != null,
                scanned = scan,
            )
            val reconnectLabelShown = microphoneView.resumeIssue == null && !resume &&
                !(awaitingVoiceStart || pendingConnect || pairingConnect.pending ||
                    pendingMicrophoneText != null || pendingOutputPermission != null) &&
                scan == null && entered.isEmpty() && savedState.available
            connectButton.text = when {
                microphoneView.resumeIssue != null -> getString(if (microphoneView.needsResumeOutput)
                    R.string.choose_output else R.string.microphone_input)
                resume -> getString(R.string.resume_listen_and_talk)
                awaitingVoiceStart || pendingConnect || pairingConnect.pending ||
                    pendingMicrophoneText != null || pendingOutputPermission != null -> getString(R.string.connecting_ellipsis)
                reconnectLabelShown -> getString(R.string.reconnect)
                else -> getString(R.string.connect)
            }
            val reconnectOffered = connectButton.isEnabled && reconnectLabelShown
            scanButton.isEnabled = idle
            val emphasizeScan = scan?.expired ?: shouldEmphasizeScanAction(savedState.available, entered)
            if (scanButtonEmphasized != emphasizeScan) {
                scanButtonEmphasized = emphasizeScan
                if (emphasizeScan) stylePrimaryButton(scanButton) else styleTonalButton(scanButton)
            }
            applyButtonIcon(
                scanButton,
                R.drawable.ic_qr_code,
                getColor(when {
                    !scanButton.isEnabled -> R.color.text_disabled
                    emphasizeScan -> R.color.on_primary
                    else -> R.color.on_control
                })
            )
            discoveryButton.isEnabled = idle
            applyButtonIcon(
                discoveryButton,
                R.drawable.ic_wifi,
                getColor(if (discoveryButton.isEnabled) R.color.on_control else R.color.text_disabled)
            )
            for (i in 0 until discoveryList.childCount) discoveryList.getChildAt(i).isEnabled = idle
            forgetButton.isEnabled = idle && savedState.present
            cancelPairButton.isEnabled = savedState.pairing
            cancelPairButton.visibility = if (savedState.pairing) View.VISIBLE else View.GONE
            addressButton.isEnabled = idle && savedState.paired
            addressButton.visibility = if (savedState.paired) View.VISIBLE else View.GONE
            localButton.isEnabled = idle
            fastRecovery.isEnabled = idle
            adaptiveJitterHold.isEnabled = idle
            keepMicrophoneActive.isEnabled = idle
            invitationInput.isEnabled = idle
            clickButton.isEnabled = localProbe != null
            clickButton.visibility = if (localProbe != null) View.VISIBLE else View.GONE
            val canPause = !microphoneView.ownsSession && !pendingConnect && playback != null && sessionView.phase in
                listOf(SessionPhase.PLAYING, SessionPhase.RECOVERING, SessionPhase.SWITCHING, SessionPhase.INTERRUPTED, SessionPhase.PAUSING)
            pauseButton.visibility = if (canPause) View.VISIBLE else View.GONE
            pauseButton.isEnabled = canPause
            pauseButton.text = getString(if (sessionView.phase == SessionPhase.INTERRUPTED) R.string.keep_paused else R.string.pause)
            stopButton.isEnabled = setupPending || savedState.pairing || local ||
                (microphoneView.ownsSession && microphoneView.session.phase != SessionPhase.STOPPING && microphone != null) ||
                (sessionView.retained && sessionView.phase != SessionPhase.STOPPING && playback != null)

            updateQuickPill(
                quickListenButton,
                iconRes = R.drawable.ic_playback,
                labelRes = when {
                    !outputEnabled.isChecked -> R.string.quick_listen_off
                    mode?.playback == true && current.outputPaused -> R.string.quick_listen_paused
                    else -> R.string.quick_listen_on
                },
                active = outputEnabled.isChecked && !(mode?.playback == true && current.outputPaused),
                enabled = outputEnabled.isEnabled,
                stateDesc = getString(outputStateResource(current, mode)),
            )
            val micIndicator = microphoneIndicator(microphoneEnabled.isChecked, setupPending, microphoneView)
            val microphoneState = getString(micIndicator.stateRes)
            microphoneEnabled.stateDescription = microphoneState.takeIf { mode?.microphone == true || microphoneEnabled.isChecked }
            updateQuickPill(
                quickMicButton,
                iconRes = R.drawable.ic_microphone,
                labelRes = micIndicator.labelRes,
                active = micIndicator == MicIndicator.ON,
                enabled = microphoneEnabled.isEnabled,
                stateDesc = microphoneState,
            )

            val scanSummary = scan?.let {
                if (it === ScannedInvitation.Rejected) getString(R.string.scan_invalid_title)
                else if (it.expired) getString(R.string.scan_expired_title)
                else getString(R.string.scan_target, it.host, it.port)
            }
            connectionSection.summarize(scanSummary ?: AppStrings.renderSavedSummary(this, savedState))
            outputSection.summarize(getString(outputStateResource(current, mode)) + " · " +
                (if (mode?.microphone == true && selection.kind.bluetooth) getString(R.string.selected_headset) else
                    if (outputNeedsSelection) getString(R.string.choose_output) else selectedOutput.kind.localizedLabel(this)))
            microphoneSection.summarize(microphoneState + " · " +
                if (inputNeedsSelection) getString(R.string.microphone_input) else selection.kind.localizedLabel(this))
            advancedSection.summarize(getString(R.string.advanced_summary,
                ConnectionTimeout.seconds(AppConnectionSettings.load(this)[ConnectionTimeout.RECOVERY])))
            diagnosticsSection.summarize(getString(R.string.version_label, BuildConfig.VERSION_NAME))
            renderStatus(local, current, mode, reconnectOffered)
            if (scan != null && idle && idleMessage == null &&
                !current.failedAfterScan(playbackFailureAtScan, showingMicrophone, savedConnections.retired(current))) {
                statusTitle.text = if (scan.expired) scanSummary else getString(R.string.scan_ready_title)
                setStatusBody(when {
                    scan === ScannedInvitation.Rejected -> getString(R.string.scan_invalid)
                    scan.expired -> getString(R.string.scan_expired)
                    else -> scanSummary.orEmpty()
                })
                applyStatusTone(if (scan.expired) StatusTone.ATTENTION else StatusTone.READY)
            }
        } finally { renderingControls = false }
    }

    private fun updateQuickPill(
        view: Button,
        iconRes: Int,
        labelRes: Int,
        active: Boolean,
        enabled: Boolean,
        stateDesc: String,
    ) {
        view.setText(labelRes)
        view.isEnabled = enabled
        view.isSelected = active
        view.stateDescription = stateDesc
        val fillColor = when {
            !enabled -> getColor(R.color.control_disabled)
            active -> getColor(R.color.pill_active_bg)
            else -> getColor(R.color.pill_inactive_bg)
        }
        val strokeColor = when {
            !enabled -> getColor(R.color.control_disabled_border)
            active -> getColor(R.color.accent)
            else -> getColor(R.color.surface_border)
        }
        val textColor = when {
            !enabled -> getColor(R.color.text_disabled)
            active -> getColor(R.color.text_primary)
            else -> getColor(R.color.text_secondary)
        }
        val iconColor = when {
            !enabled -> getColor(R.color.text_disabled)
            active -> getColor(R.color.accent)
            else -> getColor(R.color.text_secondary)
        }
        view.background = GradientDrawable().apply {
            setColor(fillColor)
            setStroke(dp(1), strokeColor)
            cornerRadius = dp(10).toFloat()
        }
        view.setTextColor(textColor)
        applyButtonIcon(view, iconRes, iconColor)
    }

    private fun readVolume(): PlaybackVolume.Level? = try {
        val stream = volumeControlStream
        PlaybackVolume.Level(stream, audioManager.getStreamMinVolume(stream), audioManager.getStreamMaxVolume(stream),
            audioManager.getStreamVolume(stream), audioManager.isVolumeFixed).takeIf { it.valid }
    } catch (_: RuntimeException) {
        null
    }

    private fun updateVolume(allowed: Boolean = volumeAllowed) {
        volumeAllowed = allowed
        if (volumeOutput != selectedOutput) {
            volumeOutput = selectedOutput
            playbackVolume.interruptTouch()
        }
        val level = readVolume()
        volume.isEnabled = playbackVolume.display(level, allowed)
        // SeekBar clamps each bound against the other one. Lower the old
        // minimum first only if it would block the incoming maximum.
        if (volume.min > (level?.maximum ?: 0)) volume.min = 0
        volume.max = level?.maximum ?: 0
        volume.min = level?.minimum ?: 0
        volume.progress = level?.value ?: 0
        volumeLabel.text = when {
            level == null -> getString(R.string.volume_unavailable)
            !level.adjustable -> getString(R.string.volume_fixed)
            else -> getString(if (level.stream == AudioManager.STREAM_VOICE_CALL)
                R.string.voice_volume else R.string.media_volume, level.value, level.maximum)
        }
        volume.stateDescription = if (level?.adjustable == true) null else volumeLabel.text
    }

    private fun outputStateResource(current: SessionView, mode: StreamMode?): Int = when {
        !outputEnabled.isChecked -> R.string.audio_silenced
        mode?.playback == true && current.outputPaused -> R.string.audio_paused
        else -> R.string.audio_on
    }

    private fun applyStatusTone(tone: StatusTone) {
        val (fgRes, bgRes) = when (tone) {
            StatusTone.READY -> R.color.status_ready to R.color.status_ready_bg
            StatusTone.CONNECTED -> R.color.status_connected to R.color.status_connected_bg
            StatusTone.ATTENTION -> R.color.status_attention to R.color.status_attention_bg
        }
        val fg = getColor(fgRes)
        statusTitle.setTextColor(fg)
        (statusDot.background as? GradientDrawable)?.setColor(fg)
        statusBadge.background = GradientDrawable().apply {
            setColor(getColor(bgRes))
            cornerRadius = dp(999).toFloat()
        }
    }

    private fun setStatusBody(text: String) {
        // Rebinding identical text can make TalkBack repeat a live region.
        if (statusView.text.toString() == text) return
        statusView.accessibilityLiveRegion = View.ACCESSIBILITY_LIVE_REGION_NONE
        statusView.contentDescription = null
        statusView.text = text
        showPendingApproval(text)
    }

    private fun showPendingApproval(text: String) {
        val savedMessage = AppStrings.renderSavedMessage(this, savedState)
        val id = if (savedState.pairing && savedState.working && savedMessage == text) {
            savedState.pendingRequestId ?: approvalId(savedState.message)
        } else null
        val spoken = id?.let { AppStrings.spokenApproval(this, it) }
        savedView.contentDescription = spoken
        val action = pairingConnect.approval(id, screenVisible && screenResumed)
        if (action == null) {
            statusView.contentDescription = spoken
            return
        }
        statusView.contentDescription = null
        invitationInput.clearFocus()
        window.insetsController?.hide(WindowInsets.Type.ime())
        scrollView.doOnPreDraw {
            if (!pairingConnect.takeApproval(action) || !screenVisible || !screenResumed ||
                isFinishing || isDestroyed || !savedState.pairing ||
                AppStrings.renderSavedMessage(this, savedState) != text ||
                statusView.text.toString() != text) return@doOnPreDraw
            // With large text or a short viewport, put the ID itself first.
            val layout = statusView.layout
            val offset = text.indexOf(action.id)
            val top = if (layout != null && offset >= 0 && statusView.bottom > scrollView.height) {
                statusView.top + statusView.totalPaddingTop + layout.getLineTop(layout.getLineForOffset(offset))
            } else 0
            scrollView.scrollTo(0, statusCard.top + top)
            statusView.accessibilityLiveRegion = View.ACCESSIBILITY_LIVE_REGION_POLITE
            statusView.contentDescription = spoken
        }
    }

    private fun renderStatus(local: Boolean, current: SessionView, mode: StreamMode?, reconnectOffered: Boolean) {
        val prompt = pendingMicrophoneText?.let { MicrophonePermissions.prompt(selectedMicrophone.kind, ::permissionGranted) }
        val pendingPermission = prompt != null || pendingInputChoice != null || pendingOutputPermission != null
        statusTitle.text = when {
            local -> getString(R.string.status_local_audio_test)
            pendingConnect -> getString(R.string.status_connecting)
            prompt != null -> prompt.localizedTitle(this)
            pendingInputChoice != null -> getString(R.string.status_input_permission)
            pendingOutputPermission != null -> getString(R.string.status_bluetooth_output_permission)
            savedState.pairing -> getString(R.string.status_pairing_with_computer)
            mode != null && idleMessage != null -> getString(R.string.status_device_selection_attention)
            mode != null && current.phase == SessionPhase.PLAYING -> getString(R.string.status_connected)
            mode != null -> current.phase.localizedLabel(this)
            idleMessage != null || current.failureId != null && !savedConnections.retired(current) ->
                AppStrings.idleFailureTitle(this, idleMessage)
            current.phase == SessionPhase.ENDED && !savedConnections.retired(current) -> current.phase.localizedLabel(this)
            else -> getString(R.string.status_ready)
        }
        applyStatusTone(statusTone(
            local = local,
            pendingConnect = pendingConnect,
            pendingPermission = pendingPermission,
            pairing = savedState.pairing,
            hasSession = mode != null,
            phase = current.phase,
            idleMessage = idleMessage,
            failed = current.failureId != null && !savedConnections.retired(current),
        ))
        val message = current.message.takeUnless { it.contains(" snapshot:") }
        val findLabel = if (discoveryButton.isEnabled && !discoveryView.searching) getString(R.string.find_windows) else null
        val rediscover = current.needsDiscovery(savedConnections.committedRevision)
        val idleNotice = idleMessage?.let { AppStrings.renderIdleMessage(this, it, reconnectOffered, savedState) }
            ?: if (mode == StreamMode.PLAYBACK && current.phase == SessionPhase.PAUSED &&
                (rediscover || current.restoredPause)) {
                AppStrings.renderActiveMessage(this, current, reconnectOffered, rediscover, findLabel, restoredMatch)
            } else null
        val body = when {
            local -> getString(R.string.local_output_status)
            prompt != null -> prompt.localizedBody(this)
            pendingInputChoice != null -> getString(R.string.perm_input_choice_body)
            pendingOutputPermission != null -> getString(R.string.perm_output_choice_body)
            savedState.pairing -> AppStrings.renderSavedMessage(this, savedState)
            mode != null -> listOf(
                AppStrings.renderDestination(this, current),
                AppStrings.renderNetworkStatus(this, current),
                mediaVolumeHint(current, mode,
                    ready = outputEnabled.isEnabled && idleMessage == null,
                    mediaStream = volumeControlStream == AudioManager.STREAM_MUSIC,
                    volume = if (volume.isEnabled && volume.max > volume.min) volume.progress else null,
                ) {
                    // A disabled, stale or clamped slider is not proof of silence.
                    !audioManager.isVolumeFixed && audioManager.getStreamVolume(AudioManager.STREAM_MUSIC) == 0
                }?.let { getString(R.string.media_volume_zero) },
                AppStrings.hostStatusLine(this, current, mode, ready = outputEnabled.isEnabled && idleMessage == null),
                current.localizedOutputPauseDetail(this)?.takeIf { mode.playback && current.outputEnabled },
                idleNotice ?: current.takeUnless { it.phase == SessionPhase.PLAYING }
                    ?.let { AppStrings.renderActiveMessage(this, it, reconnectOffered) })
                .filterNotNull().filter { it.isNotBlank() }.joinToString("\n")
            idleNotice != null -> idleNotice
            current.phase == SessionPhase.ENDED && !savedConnections.retired(current) ->
                AppStrings.renderEndedStatus(this, current, reconnectOffered, savedConnections.committedRevision, findLabel)
            savedState.available -> AppStrings.renderSavedMessage(this, savedState).lineSequence().firstOrNull().orEmpty()
            else -> getString(R.string.status_not_paired)
        }
        setStatusBody(body)
        val panel = reportCopy.panel(idleMessage, message.takeIf { current.phase == SessionPhase.ENDED }, latestDiagnostics)
        copyButton.isEnabled = panel.canCopy
        copyButton.setText(if (panel.localTest) R.string.copy_local_report else R.string.copy_diagnostics)
        diagnosticsView.text = panel.details.ifBlank { getString(R.string.no_report) }
    }

    private companion object {
        // Selection survives activity recreation, never process death. Saving
        // only an input kind cannot authorize a different physical headset.
        var rememberedInput: MicrophoneSelection? = null
        var rememberedOutput: OutputSelection? = null
    }
}
