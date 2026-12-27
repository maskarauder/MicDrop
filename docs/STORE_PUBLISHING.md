# Store Publishing Guide (Google Play & Apple App Store)

This guide covers build and signing setup, English listing copy, privacy and service declarations, and review notes for publishing **MicDrop** (`com.maskarauder.micdrop`) on **Google Play** and the **Apple iPhone App Store**.

For a shorter listening-first description, regional store fields and a screenshot test plan, see the [localized listing drafts](store/README.md). Check the language of the shipped controls before using a translation. The drafts do not change the app’s interface.

---

## 1. Shared Canonical URLs & Identity

| Field | Value |
| :--- | :--- |
| **Application / Bundle ID** | `com.maskarauder.micdrop` |
| **Google Play URL** | `https://play.google.com/store/apps/details?id=com.maskarauder.micdrop` |
| **Apple App Store URL** | `https://apps.apple.com/us/app/micdrop-audio/id6834570593` |
| **Privacy Policy URL** | `https://maskarauder.com/micdrop/privacy/` |
| **Support / Marketing URL** | `https://maskarauder.com/micdrop/` |
| **Source Repository** | `https://github.com/maskarauder/MicDrop` |
| **License & Pricing** | `MPL-2.0` open source (free desktop hosts, source code, and sideloadable dev builds on GitHub Releases; Google Play and Apple App Store apps are one-time paid convenience builds with no ads, no subscriptions, and no in-app purchases) |

Both the Android app (`Diagnostics → Privacy policy`) and iPhone app (`Diagnostics → Privacy policy`) link directly to `https://maskarauder.com/micdrop/privacy/`.

---

## 2. Google Play Store Setup & Metadata

### 2.1 Generate Upload Keystore & Configure GitHub Secrets

Generate a dedicated Google Play upload keystore locally (keep a backup in your password manager; Play App Signing manages the final distribution key):

```bash
keytool -genkeypair \
  -keystore micdrop-upload.p12 \
  -storetype PKCS12 \
  -alias upload \
  -keyalg RSA \
  -keysize 4096 \
  -validity 10000 \
  -dname "CN=MicDrop Upload, O=Maskarauder, C=US"
```

Add these secrets to the protected GitHub Environments in `maskarauder/MicDrop` (`Settings → Environments`):

- **`release-signing`** (`main` branch only, no required reviewers): holds signing credentials used automatically on `push` to `main` and manual `workflow_dispatch` runs on `main`.
- **`store-publish`** (`main` branch only, required reviewer approval): holds store-upload credentials used exclusively by `publish-play` (`build.yml`) and `publish-testflight` (`ios.yml`).

| Secret Name | GitHub Environment | Value |
| :--- | :--- | :--- |
| `MICDROP_ANDROID_UPLOAD_KEYSTORE_BASE64` | `release-signing` | `base64 -w0 micdrop-upload.p12` (Linux) or `base64 -i micdrop-upload.p12 \| tr -d '\n'` (macOS) |
| `MICDROP_ANDROID_UPLOAD_STORE_PASSWORD` | `release-signing` | Your keystore password |
| `MICDROP_ANDROID_UPLOAD_KEY_ALIAS` | `release-signing` | `upload` |
| `MICDROP_ANDROID_UPLOAD_KEY_PASSWORD` | `release-signing` | Optional for PKCS12 (defaults to `MICDROP_ANDROID_UPLOAD_STORE_PASSWORD`) |
| `GOOGLE_PLAY_SERVICE_ACCOUNT_JSON_BASE64` | `store-publish` | *(Optional, after first manual AAB upload)* Base64-encoded Google Cloud service-account JSON granted **Release manager** in Play Console |

Once `MICDROP_ANDROID_UPLOAD_*` secrets are configured in `release-signing`:
- Every non-`pull_request` `Build and audio contracts` run on **`refs/heads/main`** (`push` to `main`, or `workflow_dispatch` from `main` with `upload_artifacts` enabled) builds, 16 KB-verifies, JAR-verifies, and uploads `app-release.aab` as the `android-play-aab` workflow artifact. Pull requests and non-`main` branches receive no signing secrets, exercise signing with a disposable key, and do not upload `android-play-aab`.
- **First upload:** Google Play Console requires the very first `.aab` of a new app to be uploaded manually in the Play Console web UI to enroll Play App Signing (completed for `0.1.0`).
- **Subsequent uploads (`main` branch only):** Trigger `Build and audio contracts` via `workflow_dispatch` **from `main`** (`Use workflow from: Branch: main` / `--ref main`) with `play_track` set to `internal`, `alpha`, `beta`, or `production` (and `play_release_status` set to `completed` or `draft`). Dispatches with `play_track != none` from any other ref fail immediately before signing. Once all build and verification gates pass, `publish-play` pauses for required reviewer approval in the `store-publish` GitHub Environment before uploading to Google Play.

### 2.2 Store Listing Copy & Assets

- **App Icon (`512 × 512` 32-bit PNG):** `apps/android/play-store/icon-512.png`
- **Feature Graphic (`1024 × 500` 24-bit PNG):** `apps/android/play-store/feature-graphic-1024x500.png`
- **Phone Screenshots (`1080 × 1920` PNG):** `apps/android/play-store/screenshots/01-connection-setup.png`..`04-diagnostics-local-test.png` (captured/verified by `.github/workflows/android-screenshots.yml` on Android UI/screenshot/Gradle PRs or `workflow_dispatch`, and `tools/play_store_screenshots.py`, artifact `android-play-screenshots`)
- **Category:** `Music & Audio` (or `Tools`)
- **App Name (29 / 30 chars):**
  ```text
  MicDrop: PC Audio & Phone Mic
  ```
- **Short Description (80 / 80 chars):**
  ```text
  Stream PC audio over Wi-Fi & send your mic back. Up to 4 phones, private, local.
  ```
- **Full Description (2,619 / 4,000 chars):**
  ```text
  MicDrop streams desktop audio from your computer to your Android phone over local Wi-Fi and lets you send your phone or headset microphone back to your PC—with no account, cloud login, or subscription.

  LISTEN, TALK, OR BOTH
  • PC to Phone (Listen): Hear Windows 11 desktop audio (plus experimental Linux and Apple Silicon Mac hosts) through your phone speaker, wired headphones, USB audio, or Bluetooth headphones.
  • Phone to PC (Talk): Route your phone or headset microphone into Discord, OBS, voice chat, games, or recording software using a standard desktop virtual audio cable.
  • Full Duplex (Both): Listen to desktop playback and talk back simultaneously over a single encrypted WebRTC session.
  • Up to 4 Phones at Once: Connect up to four paired Android or iPhone devices to one desktop host—desktop audio fans out to every listener, unmuted microphones mix cleanly into one virtual cable, and the host can independently mute or deafen each device.
  • Voice Commands & Shortcuts: Control playback and microphone state hands-free using Android app-icon shortcuts (Connect, Stop, Mute, Deafen), Google Assistant Routines, and Android 16+ AppFunctions.

  DESIGNED FOR PRIVACY & CONTROL
  • Direct Local Pairing: Scan a one-time QR code or paste an invitation link from the open-source MicDrop desktop app, then approve the pairing on your computer.
  • Mutual TLS & Pinned Identity: Control traffic and WebRTC audio streams are encrypted end-to-end between your paired phone and desktop host.
  • Explicit Session Lifecycle: Audio playback and microphone capture start only from explicit foreground user action (in-app Connect, confirmed shortcut, or unlocked Android 16+ AppFunction), show persistent system status indicators while active, and stop immediately on Stop.
  • Open Source: First-party code is licensed under MPL-2.0 with no ads, analytics SDKs, or telemetry.
  • Convenience Build: This one-time paid store release supports development with easy installation and automatic updates. Free desktop hosts, source code, and sideloadable developer builds are available on GitHub (github.com/maskarauder/MicDrop).

  REQUIREMENTS
  • Desktop App: Free, open-source MicDrop host on Windows 11 (or experimental Linux x64 / Apple Silicon macOS), available at maskarauder.com/micdrop.
  • Network: Same local Wi-Fi/LAN as your computer, or an optional user-configured self-hosted relay for remote connections.
  • Phone Microphone (Optional): A standard desktop virtual audio cable (such as VB-CABLE on Windows, BlackHole on macOS, or a PipeWire/PulseAudio virtual sink on Linux) to route your phone mic into Discord, OBS, or games.
  ```

### 2.3 Google Play App Content Declarations

1. **Privacy Policy:** `https://maskarauder.com/micdrop/privacy/`
2. **Ads:** *No, my app does not contain ads.*
3. **Target Audience:** `18 and over` (or `13–15, 16–17, 18 and over`; *not* targeted at children under 13).
4. **Advertising ID (`AD_ID`):** *No* (not declared in `AndroidManifest.xml`, no Play Services ads/analytics SDKs).
5. **Data Safety Questionnaire:**
   - *Does your app collect or share any of the required user data types?* → **No.**
   - Rationale: Audio frames are streamed ephemerally peer-to-peer over DTLS-SRTP directly to the user's own paired computer (or optional user-configured self-hosted TURN server) and are never collected by or transmitted to the developer. Camera frames for QR scanning are decoded on-device in memory and discarded immediately.
6. **Foreground Service (`FOREGROUND_SERVICE_MEDIA_PLAYBACK` & `FOREGROUND_SERVICE_MICROPHONE`) Declaration:**
   - **`mediaPlayback` justification:**
     ```text
     When the user taps Connect with "Play desktop audio" enabled, MicDrop starts PlaybackService with foregroundServiceType="mediaPlayback" and a persistent MediaSession notification (Pause / Stop) so live WebRTC desktop audio continues playing reliably when the user switches apps or locks the phone screen. Stopping the session immediately stops the foreground service.
     ```
   - **`microphone` justification:**
     ```text
     When the user taps Connect in the foreground with "Send microphone" enabled and grants RECORD_AUDIO, MicDrop starts MicrophoneService (declared with foregroundServiceType="microphone|mediaPlayback", promoting with microphone for mic-only or microphone|mediaPlayback for duplex) and a persistent notification (Mute / Stop) so the user's voice continues transmitting to their paired PC while viewing another app or locking the screen. Microphone capture never starts from the background and stops immediately on Stop.
     ```
   - **Video walkthrough requirement:** Record a short (`30–60 s`) screen/camera clip showing: (1) tapping `Connect` inside MicDrop, (2) locking the screen / switching apps while the persistent notification stays visible and audio/mic continues, and (3) tapping `Stop` in the notification/app dismissing the foreground service.
7. **App Access Instructions (for Play Reviewers):**
   - Select *All or some functionality is restricted* → provide instructions explaining that MicDrop pairs with the free open-source MicDrop desktop app (`https://github.com/maskarauder/MicDrop/releases`), and note that reviewers without a Windows PC can also exercise local audio playback directly on-device via `Diagnostics → Start local output test → Play click`.

---

## 3. Apple iPhone App Store Setup & Metadata

### 3.1 Build, Signing & Automated Screenshots

`ios.yml` (`iPhone app`) archives, signs (`Apple Distribution`, using secrets scoped to the `main`-only `release-signing` GitHub Environment), and verifies `AppIcon.png` (`1024 × 1024`) + `PrivacyInfo.xcprivacy` on non-`pull_request` **`refs/heads/main`** runs. Pull requests and non-`main` branches receive no Apple signing secrets.

To upload `com.maskarauder.micdrop` to **App Store Connect / TestFlight**, trigger `iPhone app` via `workflow_dispatch` **from `main`** (`Use workflow from: Branch: main` / `--ref main`) with `upload_testflight = true`. Dispatches with `upload_testflight = true` from any other ref fail immediately before signing. After the `ios` job verifies the signed IPA, a dedicated `publish-testflight` job pauses for required reviewer approval in the `store-publish` GitHub Environment (`APPLE_API_PRIVATE_KEY_BASE64`, `APPLE_API_KEY_ID`, `APPLE_API_ISSUER_ID`), re-verifies the transferred IPA SHA-256 and signature, and uploads it via `xcrun altool`. A signed TestFlight build can be attached directly to an iOS App Store version in App Store Connect without rebuilding (see `internal/version/version.properties` for the current build metadata).

`ios-screenshots.yml` (`iPhone App Store screenshots`) runs automatically on iOS UI, presentation, screenshot, and version changes (as well as on demand via `workflow_dispatch`), booting iOS Simulators on `xcode-27` (with a clean `9:41` status bar, full Wi-Fi/signal/battery, dark mode, and Debug-only deterministic scenes), capturing 4 real UI screenshots (`01-connection-setup.png`, `02-connected-audio-output.png`, `03-microphone-controls.png`, `04-diagnostics-local-test.png`), converting them to strict alpha-free 24-bit RGB PNGs (`color_type=2`), validating dimensions and UI rendering via `tools/app_store_screenshots.py`, and uploading them as the **`ios-app-store-screenshots`** GitHub Actions artifact:
- `iphone-6.3/*.png` (`1206 × 2622`, iPhone with Dynamic Island — medium display, required by App Store Connect)
- `iphone-6.9/*.png` (`1320 × 2868`, iPhone with Dynamic Island — large display, optional / legacy 6.9" slot)

You can also trigger `iPhone App Store screenshots` manually from the GitHub Actions tab via `workflow_dispatch`.

### 3.2 App Store Connect Listing Copy

- **Name (13 / 30 chars):** *(in-app `CFBundleDisplayName` remains `MicDrop`)*
  ```text
  MicDrop Audio
  ```
- **Subtitle (27 / 30 chars):**
  ```text
  PC Audio & Wi-Fi Microphone
  ```
- **Primary Category:** `Utilities` (current US listing)
- **Secondary Category:** `Music` if appropriate for the release
- **Promotional Text (153 / 170 chars):**
  ```text
  Stream desktop audio to up to 4 phones over Wi-Fi and mix microphones back to your PC with per-device mute and deafen—no accounts, ads, or subscriptions.
  ```
- **Keywords (91 / 100 bytes):**
  ```text
  headphones,headset,wireless,listen,stream,desktop,laptop,sound,earbuds,share,voice,chat,mic
  ```
- **Support URL:** `https://maskarauder.com/micdrop/`
- **Marketing URL:** `https://maskarauder.com/micdrop/`
- **Privacy Policy URL:** `https://maskarauder.com/micdrop/privacy/`
- **Copyright:** `2026 Maskarauder`
- **Description:** Reuse the Full Description in §2.2 with iPhone-specific wording (2,517 / 4,000 chars):
  ```text
  MicDrop streams desktop audio from your computer to your iPhone over local Wi-Fi and lets you send your iPhone or headset microphone back to your PC—with no account, cloud login, or subscription.

  LISTEN, TALK, OR BOTH
  • PC to Phone (Listen): Hear Windows 11 desktop audio (plus experimental Linux and Apple Silicon Mac hosts) through your iPhone speaker, wired/USB audio, AirPods, or Bluetooth headphones.
  • Phone to PC (Talk): Route your iPhone or headset microphone into Discord, OBS, voice chat, games, or recording software using a standard desktop virtual audio cable.
  • Full Duplex (Both): Listen to desktop playback and talk back simultaneously over a single encrypted WebRTC session.
  • Up to 4 Phones at Once: Connect up to four paired iPhone or Android devices to one desktop host—desktop audio fans out to every listener, unmuted microphones mix cleanly into one virtual cable, and the host can independently mute or deafen each device.
  • Siri & Apple Shortcuts: Connect, Stop, Pause, Resume, Mute, Unmute, Deafen, and Undeafen hands-free with built-in iOS App Shortcuts—no extra configuration needed.

  DESIGNED FOR PRIVACY & CONTROL
  • Direct Local Pairing: Scan a one-time QR code or paste an invitation link from the open-source MicDrop desktop app, then approve the pairing on your computer.
  • Mutual TLS & Pinned Identity: Control traffic and WebRTC audio streams are encrypted end-to-end between your paired iPhone and desktop host.
  • Explicit Session Lifecycle: Audio playback and microphone capture start only from explicit unlocked foreground action, integrate with Lock Screen Now Playing controls while active, and stop immediately on Stop.
  • Open Source: First-party code is licensed under MPL-2.0 with no ads, analytics SDKs, or telemetry.
  • Convenience Build: This one-time paid store release supports development with easy installation and automatic updates. Free desktop hosts, source code, and sideloadable developer builds are available on GitHub (github.com/maskarauder/MicDrop).

  REQUIREMENTS
  • Desktop App: Free, open-source MicDrop host on Windows 11 (or experimental Linux x64 / Apple Silicon macOS), available at maskarauder.com/micdrop.
  • Network: Same local Wi-Fi/LAN as your computer, or an optional user-configured self-hosted relay for remote connections.
  • iPhone Microphone (Optional): A standard desktop virtual audio cable (such as VB-CABLE on Windows, BlackHole on macOS, or a PipeWire/PulseAudio virtual sink on Linux) to route your iPhone mic into Discord, OBS, or games.
  ```

### 3.3 App Store Connect Privacy, Encryption & Age Rating

- **App Privacy (Nutrition Label):** *Data Not Collected* (matches bundled `apps/ios/MicDrop/PrivacyInfo.xcprivacy`: `NSPrivacyCollectedDataTypes = []`, `NSPrivacyTracking = false`).
- **Export Compliance:** Exempt (`ITSAppUsesNonExemptEncryption = false` is already declared in `apps/ios/MicDrop/Info.plist` for standard TLS / DTLS-SRTP OS/WebRTC transport encryption).
- **Content Rights:** *No, it does not contain, show, or access third-party content.*
- **Age Rating:** Select *None* / *No* for all violence, mature, gambling, medical, and unrestricted web access prompts (`4+`).

### 3.4 App Review Information (Notes for Apple Reviewer)

Paste the following into **App Review Information → Notes** (sign-in required = **unchecked**, since MicDrop uses no accounts):

```text
MicDrop is a local Wi-Fi companion audio utility that pairs directly with the free, open-source MicDrop desktop host app (available at https://github.com/maskarauder/MicDrop/releases for Windows 11, Apple Silicon macOS 14.2+, and Linux x64). No user account or login exists.

HOW TO TEST WITHOUT A PAIRED COMPUTER (ON-DEVICE):
1. Open MicDrop on iPhone and expand all five sections (Connection setup, Audio output, Microphone, Advanced, Diagnostics).
2. In Connection setup, tap "Scan pairing QR" to verify Camera permission handling, or "Find computer on Wi-Fi" to verify Local Network (_micdrop._tcp Bonjour) discovery.
3. Expand "Diagnostics", tap "Start local output test", and tap "Play click" to verify real-time native audio engine initialization and output playback directly on the iPhone. Tap "Stop" to end the test.
4. In Diagnostics, tap "Open-source notices" and "Privacy policy" to verify bundled notices and policy access.

HOW TO TEST FULL END-TO-END STREAMING WITH A MAC OR WINDOWS PC ON THE SAME WI-FI:
1. Download MicDrop.app (macOS arm64, Apple-notarized) or MicDrop Setup (Windows 11, Authenticode-signed) from https://github.com/maskarauder/MicDrop/releases.
2. Open the desktop app -> Phones -> Pair a phone to display a one-time pairing QR code.
3. In MicDrop on iPhone, scan the QR code, tap Connect, and click Approve on the desktop app.
4. Background audio mode ("audio" in UIBackgroundModes) keeps live desktop audio playback and/or active voice microphone streaming running when the iPhone screen locks, with Lock Screen Now Playing Pause/Stop controls.
5. Siri & Shortcuts (iOS 17+ AppIntents via MicDropAppShortcuts; no Siri entitlement required) expose Connect, Stop, Pause, Resume, Mute, Unmute, Deafen, and Undeafen: audio-enabling intents require local device authentication and open MicDrop in the foreground, while Stop/Pause/Mute/Deafen run in the background on active sessions.

Please also see the attached demo video showing live desktop pairing, Lock Screen audio controls, and microphone return.
```
