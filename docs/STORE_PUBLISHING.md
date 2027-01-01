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

Both mobile apps link to the policy under **Diagnostics → Privacy policy**. Before submitting, check [Windows setup](WINDOWS_DESKTOP.md), [Mac permissions](MACOS_DESKTOP.md) and [virtual cable routing](VIRTUAL_AUDIO_CABLE.md) on the version under review. Run `python -B -m unittest discover -s tools -p "test_store_listings.py"` from the repository root to check text lengths, control order and the reviewer notes offline.

---

## 2. Google Play Store Setup & Metadata

### 2.1 Generate Upload Keystore & Configure GitHub Secrets

For an update, use the [registered upload key](https://developer.android.com/studio/publish/app-signing) for the existing app. Do not
replace it during routine releases. Only for initial setup, generate a
dedicated upload keystore outside the checkout and store a secure backup.
Play App Signing manages the distribution key.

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

After the bundle upload, the publisher compares the returned `versionCode` with
`android_version_code` in the checkout's `internal/version/version.properties`.
A missing or different code stops the job before the track update and edit commit,
including for drafts. The upload itself may already have succeeded. Check the
uploaded bundle and the selected source revision before retrying.

### 2.2 Store Listing Copy & Assets

- **App Icon (`512 × 512` 32-bit PNG):** `apps/android/play-store/icon-512.png`
- **Feature Graphic (`1024 × 500` 24-bit PNG):** `apps/android/play-store/feature-graphic-1024x500.png`
- **Phone screenshots (`1080 × 1920` PNG)** · Use the release candidate’s `android-play-screenshots` artifact from the [Android screenshot workflow](../.github/workflows/android-screenshots.yml). The examples in `apps/android/play-store/screenshots/` can show an older version and build ID. [Check each scene before upload](store/README.md#which-screenshot-shows-that-the-mic-is-optional).
- **Category:** `Music & Audio` (or `Tools`)
- **App Name (29 / 30 chars):**
  ```text
  MicDrop: PC Audio & Phone Mic
  ```
- **Short Description (78 / 80 chars):**
  ```text
  Hear your Windows 11 PC on your phone over Wi-Fi, even with the screen locked.
  ```
- **Full Description (2,902 / 4,000 chars):**
  ```text
  Step away from your desk while a tutorial plays. MicDrop sends the sound from your PC to your Android phone over Wi-Fi. Connect your headphones to your phone and keep listening with the screen locked. If your editing app plays a sound when an export finishes, you can hear it in the next room.

  LISTEN TOGETHER
  Watching a movie together? The picture stays on your PC. Up to four people can listen over Wi-Fi, each with their own phone, headphones and volume setting. Sound can arrive at slightly different times on each phone. Bluetooth can add delay.

  Your PC speakers can still play. Listeners can hear other apps on the same Windows output, so silence notifications before sharing. Some protected audio may be unavailable.

  CONNECT YOUR PHONE
  • Get the free Windows 11 x64 desktop app at maskarauder.com/micdrop/. Keep the PC awake and connect both devices to the same local network. The PC can use Ethernet.
  • On the PC, choose the output playing sound and your local network. Save, click Start host and open Phones > Pair a phone.
  • On your Android phone, tap Scan pairing QR, scan the code and tap Connect. Compare the request IDs on both screens. Only if the request IDs match, click Approve on the PC. Use a fresh code for each new phone. Next time, tap Reconnect.
  • For listening alone, keep Play desktop audio on and Send microphone off. You do not need an extra audio driver.
  • Built-in offline setup guides are available in 39 languages under Connection setup and Microphone (app controls are in English).

  USE YOUR PHONE AS A PC MICROPHONE
  Talk while listening or use just the microphone. To use a phone or headset mic in a voice chat, game or recording app, install a separate virtual audio cable on the computer. For example, with VB-CABLE on Windows, send the mic to CABLE Input in MicDrop and choose CABLE Output as the input in Discord or OBS. All active, unmuted microphones feed one mix.

  CONTROL YOUR AUDIO
  • From the PC you can silence one phone’s playback or microphone independently. Tap Stop on the phone to end its stream.
  • Long-press the app icon for Connect, Stop, Mute or Deafen. Confirm Connect in the app. Android 16+ AppFunctions support depends on your device, assistant and platform approval.

  BEFORE YOU START
  • MicDrop carries audio. To see or control your PC, use a separate remote desktop app. Keep sound playing through the PC output selected in MicDrop. Test the sound when you connect and disconnect.
  • To listen over cellular or another network, set up your own connection service before you leave. You also need a TURN relay if your devices can't connect directly or you choose relay-only mode. Hosting and data charges may apply.
  • Support for Linux x64 and Apple Silicon Macs with macOS 14.2 or later is experimental.
  • Audio is encrypted between paired devices. Local use requires no account. No ads or subscriptions. MicDrop is open source under MPL-2.0.
  ```

Check [Play’s listing limits](https://support.google.com/googleplay/android-developer/answer/9859152?hl=en) before copying these fields.

### 2.3 Google Play App Content Declarations

1. **Privacy Policy:** `https://maskarauder.com/micdrop/privacy/`
2. **Ads:** *No, my app does not contain ads.*
3. **Target Audience.** Verify the intended audience for this release against [Play’s guidance](https://support.google.com/googleplay/android-developer/answer/9285070?hl=en) before selecting age groups.
4. **Advertising ID (`AD_ID`):** *No* (not declared in `AndroidManifest.xml`, no Play Services ads/analytics SDKs).
5. **Data safety.** Review the [current questions](https://support.google.com/googleplay/android-developer/answer/10787469?hl=en)
   against the submitted binary, its SDKs and the privacy policy. Check local
   QR decoding, ephemeral audio between paired devices, optional user-hosted
   relays and any changes to diagnostic reporting. Record the reasons for
   the answers with the release.
6. **Foreground services.** For each declared use, describe the user action,
   the effect of a delay or an interruption, and provide a working video
   link as specified in [Google's foreground service guide](https://support.google.com/googleplay/android-developer/answer/13392821?hl=en).
   - **`mediaPlayback` justification**
     ```text
     The user starts a live listening session with Play desktop audio enabled. PlaybackService uses mediaPlayback so PC audio keeps playing when the phone locks or another app opens. A delayed start misses the beginning of live audio. An interruption causes gaps the listener cannot replay. Stop ends the session and service.
     ```
   - **`microphone` justification**
     ```text
     The user turns on Send microphone, connects in the foreground and grants microphone access. MicrophoneService uses microphone for voice alone and adds mediaPlayback when listening too. A delayed start cuts off the first words. An interruption breaks the conversation when the phone locks or another app opens. Stop ends transmission and the service.
     ```
   - **Demonstration.** On a paired test device, show the user starting live
     playback, leaving the app while audio continues, and stopping it.
     For microphone return, show the user enabling the microphone and
     connecting, then a PC input meter responding to speech and stopping
     after **Stop**. Show the notification for each active service. Check
     that each link plays without access to the publisher's account. Keep
     personal notifications, pairing codes, links and device IDs out of the
     footage. A local click alone cannot demonstrate either service.

### 2.4 Google Play reviewer access

In **App content → App access**, explain the desktop dependency in English.
Use the [Play instructions for restricted features](https://support.google.com/googleplay/android-developer/answer/9859455?hl=en) and
check [reviewer access requirements](https://support.google.com/googleplay/android-developer/answer/15748846?hl=en) against the
candidate. MicDrop has no user login. The reviewer generates a private,
single-use invitation on their own computer. Never send a live invitation
or use an expired QR image as a credential. The three short blocks below
are ordered for separate instruction sets. Check the download against the
candidate and use its tagged release link if the latest host differs.

**1. Phone check and Windows host**

```text
No sign-in. Use headphones at low volume. While disconnected, open Diagnostics > Start local output test > Play click, listen, then tap Stop. This checks phone output only.

For live audio, install the free Windows 11 x64 host from https://github.com/maskarauder/MicDrop/releases/latest on the same LAN. In Audio > Desktop audio source choose the output playing sound. In Connection > LAN adapter choose the local network. Click Save settings, Start host, then Phones > Pair a phone.
```

**2. Pairing and listening**

```text
On Android, turn on Play desktop audio and leave Send microphone off. In Connection setup tap Scan pairing QR, allow camera access and scan the PC code. Tap Connect. Only if both request IDs match, click Approve on the PC and confirm. If the code expired, use Pair a phone again.

Play audio on the PC. Lock the phone to hear playback continue, unlock and tap Stop. Tap Reconnect to try the saved pairing. Tap Stop before testing the microphone.
```

**3. Optional microphone return**

```text
Optional mic after pairing. Install a virtual audio cable such as VB-CABLE on Windows. Click Stop host (disconnects all phones). In Audio > Phone microphone destination select CABLE Input. Click Save settings, then Start host. In a voice app select CABLE Output as its mic. Keep monitoring off.

On Android turn on Send microphone, tap Reconnect and allow mic access. Speak and check the input meter in the PC app. Tap Stop on the phone, then turn Send microphone off.
```

---

## 3. Apple iPhone App Store Setup & Metadata

### 3.1 Build, Signing & Automated Screenshots

`ios.yml` (`iPhone app`) archives, signs (`Apple Distribution`, using secrets scoped to the `main`-only `release-signing` GitHub Environment), and verifies `AppIcon.png` (`1024 × 1024`) + `PrivacyInfo.xcprivacy` on non-`pull_request` **`refs/heads/main`** runs. Pull requests and non-`main` branches receive no Apple signing secrets.

To upload `com.maskarauder.micdrop` to **App Store Connect / TestFlight**, trigger `iPhone app` via `workflow_dispatch` **from `main`** (`Use workflow from: Branch: main` / `--ref main`) with `upload_testflight = true`. Dispatches with `upload_testflight = true` from any other ref fail immediately before signing. After the `ios` job verifies the signed IPA, a dedicated `publish-testflight` job pauses for required reviewer approval in the `store-publish` GitHub Environment (`APPLE_API_PRIVATE_KEY_BASE64`, `APPLE_API_KEY_ID`, `APPLE_API_ISSUER_ID`), re-verifies the transferred IPA SHA-256 and signature, and uploads it via `xcrun altool`.

Check the version before preparing a submission.

1. From the exact release commit run `python tools/ios_version.py`.
   Compare `MICDROP_MARKETING_VERSION` and `MICDROP_BUILD_NUMBER` with the
   signed IPA's `CFBundleShortVersionString` and `CFBundleVersion`. The
   [version tool](../tools/ios_version.py) strips any prerelease suffix and
   uses the shared Android version code for the build number.
2. Check the live version in App Store Connect. For an update, follow
   [Apple's new version steps](https://developer.apple.com/help/app-store-connect/update-your-app/create-a-new-version/). Verify that the intended
   version is incremental and the build number is unused for that upload.
   Resolve any discrepancy before dispatching. A Git tag alone does not
   identify the version customers can install.
3. After [upload and processing](https://developer.apple.com/help/app-store-connect/manage-builds/upload-builds/), open the target
   version and [choose the matching build](https://developer.apple.com/help/app-store-connect/manage-builds/choose-a-build-to-submit/). Verify the
   bundle ID, version and build number there. If the build is missing,
   check processing status and version association before uploading again.
   A successful TestFlight upload alone does not publish an App Store update.
   Confirm the guide language and reviewer steps on the selected build.

`ios-screenshots.yml` (`iPhone App Store screenshots`) runs automatically on iOS UI, presentation, screenshot, and version changes (as well as on demand via `workflow_dispatch`), booting iOS Simulators on `xcode-27` (with a clean `9:41` status bar, full Wi-Fi/signal/battery, dark mode, and Debug-only deterministic scenes), capturing 4 real UI screenshots (`01-connection-setup.png`, `02-connected-audio-output.png`, `03-microphone-controls.png`, `04-diagnostics-local-test.png`), converting them to strict alpha-free 24-bit RGB PNGs (`color_type=2`), validating dimensions and UI rendering via `tools/app_store_screenshots.py`, and uploading them as the **`ios-app-store-screenshots`** GitHub Actions artifact:
- `iphone-6.3/*.png` (`1206 × 2622`, iPhone with Dynamic Island — medium display, required by App Store Connect)
- `iphone-6.9/*.png` (`1320 × 2868`, iPhone with Dynamic Island — large display, additional large set)

For a manual run choose `all` to capture both sets. Inspect the actual
dimensions in the run summary against [Apple's current screenshot table](https://developer.apple.com/help/app-store-connect/reference/app-information/screenshot-specifications/).
The simulator can fall back to a different accepted device within a class.
Confirm that the artwork and controls match the selected release and that
no pairing code or personal information appears.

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
- **Description (2,971 / 4,000 chars):**
  ```text
  Step away from your desk while a tutorial plays. MicDrop sends the sound from your PC to your iPhone over Wi-Fi. Connect your headphones to your phone and keep listening with the screen locked. If your editing app plays a sound when an export finishes, you can hear it in the next room.

  LISTEN TOGETHER
  Watching a movie together? The picture stays on your PC. Up to four people can listen over Wi-Fi, each with their own phone, headphones and volume setting. Sound can arrive at slightly different times on each phone. Bluetooth can add delay.

  Your PC speakers can still play. Listeners can hear other apps on the same Windows output, so silence notifications before sharing. Some protected audio may be unavailable.

  CONNECT YOUR IPHONE
  • Get the free Windows 11 x64 desktop app at maskarauder.com/micdrop/. Keep the PC awake and connect both devices to the same local network. The PC can use Ethernet.
  • On the PC, choose the output playing sound and your local network. Save, click Start host and open Phones > Pair a phone.
  • On your iPhone, tap Scan pairing QR, scan the code and tap Connect. Allow Local Network access if asked. Compare the request IDs on both screens. Only if the request IDs match, click Approve on the PC. Use a fresh code for each new phone. Next time, tap Reconnect.
  • For listening alone, keep Play desktop audio on and Send microphone off. You do not need an extra audio driver.
  • Built-in offline setup guides are available in 39 languages under Connection setup and Microphone (app controls are in English).

  USE YOUR IPHONE AS A PC MICROPHONE
  Talk while listening or use just the microphone. To use a phone or headset mic in a voice chat, game or recording app, install a separate virtual audio cable on the computer. For example, with VB-CABLE on Windows, send the mic to CABLE Input in MicDrop and choose CABLE Output as the input in Discord or OBS. All active, unmuted microphones feed one mix.

  CONTROL YOUR AUDIO
  • From the PC you can silence one phone’s playback or microphone independently. Tap Stop on the phone to end its stream.
  • Siri and Shortcuts support Connect, Stop, Pause, Resume, Mute, Unmute, Deafen and Undeafen with a saved pairing. Commands that enable audio require authentication and open MicDrop. Pause is for listening without the mic.

  BEFORE YOU START
  • MicDrop carries audio. To see or control your PC, use a separate remote desktop app. Keep sound playing through the PC output selected in MicDrop. Test the sound when you connect and disconnect.
  • To listen over cellular or another network, set up your own connection service before you leave. You also need a TURN relay if your devices can't connect directly or you choose relay-only mode. Hosting and data charges may apply.
  • Support for Linux x64 and Apple Silicon Macs with macOS 14.2 or later is experimental.
  • Audio is encrypted between paired devices. Local use requires no account. No ads or subscriptions. MicDrop is open source under MPL-2.0.
  ```

### 3.3 App Store Connect Privacy, Encryption & Age Rating

- **App privacy.** Reconcile the [privacy answers](https://developer.apple.com/app-store/app-privacy-details/)
  with the shipped app, its SDKs and the public policy. The [privacy manifest](../apps/ios/MicDrop/PrivacyInfo.xcprivacy)
  declares no collected data types or tracking. Verify this for the release.
- **Export compliance.** The [app plist](../apps/ios/MicDrop/Info.plist) declares
  `ITSAppUsesNonExemptEncryption = false`. Review [Apple’s questions](https://developer.apple.com/help/app-store-connect/manage-app-information/overview-of-export-compliance/)
  against the actual build and its dependencies before confirming.
- **Content rights and age rating.** Check [content rights](https://developer.apple.com/help/app-store-connect/reference/app-information/app-information/)
  and complete the [age rating questionnaire](https://developer.apple.com/help/app-store-connect/manage-app-information/set-an-app-age-rating/)
  for the release. Check the calculated regional ratings.


### 3.4 App Review Information (Notes for Apple Reviewer)

Keep **Sign-in required** unchecked for the account-free build. Verify
the contact information and [review resources](https://developer.apple.com/app-store/review/guidelines/).
Follow [Apple's Notes field guidance](https://developer.apple.com/help/app-store-connect/reference/app-information/platform-version-information/) and keep the
text within 4,000 UTF-8 bytes. Test the download on a clean machine and
use the matching tagged release URL if the latest desktop differs from
the candidate. If supplying a demo, attach it and verify playback before
mentioning it. Exclude active QR codes and personal information.

```text
MicDrop streams PC audio to an iPhone and can send microphone audio back. No sign-in, subscription or external service is required on a local network. The app uses background audio to keep a user-started stream running with the screen locked.

PHONE OUTPUT ONLY
While disconnected, start with the volume low. Open Diagnostics > Start local output test > Play click. Listen for a click and tap Stop. This checks the phone's audio output. Live streaming requires a desktop host.

LIVE PLAYBACK
1. Get the free Windows 11 x64 desktop app from https://github.com/maskarauder/MicDrop/releases/latest and open MicDrop. An experimental Apple Silicon Mac app is also available for macOS 14.2 or later. Connect your computer and iPhone to the same local network. The computer can use Ethernet. Use headphones on the phone.
2. On the computer, under Audio > Desktop audio source choose the output playing sound. Under Connection > LAN adapter choose the local network. Click Save settings, then Start host. Open Phones > Pair a phone to generate a fresh code.
3. On iPhone leave Play desktop audio on and Send microphone off. Open Connection setup > Scan pairing QR. Allow camera access, scan the code and tap Connect. Allow Local Network access if prompted. Compare request IDs on both devices. Only if they match, click Approve on the computer and confirm. If the code expired, use Pair a phone again.
4. Play audio on the computer. On Mac, allow Local Network and System Audio Recording when prompted. Check that playback continues when you lock the phone. Try Pause and Play on the Lock Screen during this listen-only session. In MicDrop, tap Stop. Tap Reconnect to check the saved pairing without another scan, then tap Stop.

OPTIONAL MICROPHONE
1. Install a virtual audio cable on the computer. Click Stop host. This disconnects all phones. In Audio > Phone microphone destination select CABLE Input for VB-CABLE on Windows or BlackHole 2ch on Mac. Keep your normal speakers or headphones as system output. Click Save settings, then Start host. In a voice app select CABLE Output on Windows or BlackHole 2ch on Mac as its mic. Leave input monitoring off.
2. On iPhone turn on Send microphone, tap Reconnect and allow microphone access. Speak and watch the input meter in the voice app. Tap Stop on the phone to end the stream. Turn Send microphone off.

App Shortcuts can control a saved connection. Connect, Resume, Unmute and Undeafen require authentication and open MicDrop. Stop, Pause, Mute and Deafen can act on an active session without opening the app. Pause applies to listening without the microphone.
```
