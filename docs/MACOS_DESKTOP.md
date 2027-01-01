# macOS Desktop App (`MicDrop.app`)

`MicDrop.app` is the native Apple Silicon (`arm64`, macOS 14.2+) desktop host UI. It shares the same Go host controller, settings file schema (`desktop-v1.json`), pairing keystore, LAN discovery, remote rendezvous transport, and phone settings editor as the Windows desktop app (`MicDrop.exe`) and the CLI host (`micdrop-host`).

## Hardware Testing Status & Feedback Wanted

> [!IMPORTANT]
> **Apple Silicon hardware feedback requested:** `MicDrop.app` and `micdrop-host` are built and contract-tested in GitHub Actions on `macos-26` (live AppKit window/control contracts with rendered tab screenshots, and native C++ WebRTC Opus/DTLS-SRTP loopback). Non-PR CI runs with Apple signing/notarization credentials configured also Developer ID sign (`--options runtime --timestamp`) and Apple-notarize both packages (`xcrun notarytool` + stapled ticket on `MicDrop.app` + Gatekeeper `spctl --assess` verification; ad-hoc signed when unconfigured — check the release notes and `MicDrop-<version>-macos-build.json` for a build's verified status), **but maintainer testing does not yet include physical Apple Silicon Mac hardware.**
>
> If you test `MicDrop.app` or `micdrop-host` on an M-series Mac (macOS 14.2+), please share what works or fails in a [GitHub Issue](https://github.com/maskarauder/MicDrop/issues):
> - Your macOS version, Mac chip model, and phone OS/model.
> - Whether the macOS **System Audio Recording** and **Local Network** permission prompts appear and capture desktop playback across built-in speakers, USB/wired DACs, or AirPods/Bluetooth outputs.
> - Optional phone microphone return through a user-space virtual audio cable (such as BlackHole 2ch) into Discord, Zoom, or QuickTime/Voice Memos.
> - Menu bar (`NSStatusItem`), Notification Center alerts, and optional login `LaunchAgent` startup behavior.
> - Never attach pairing invitations, QR screenshots containing live tokens, or relay credentials.

### Optional manual shutdown regression check

The v0.1.7 shutdown fix has automated AppKit coverage. This check exercises the
actual macOS quit paths on an Apple Silicon Mac, not just the test fixture.

1. Start MicDrop and connect an already paired phone in playback mode. With
   non-private test audio playing, open **Audio → Audio setup…** and leave the
   alert open.
2. Choose **Quit** from MicDrop's Dock menu without closing the alert first.
   Check that the alert dismisses, playback stops, and the app exits without
   needing Force Quit. Relaunch MicDrop, start the host, and reconnect the same
   phone without pairing again.
3. Repeat from a fresh launch with **Quit MicDrop** in the menu bar. With the
   host stopped, also try quitting while **Connection → Import remote config…**
   is open, without selecting a file. No configuration should be changed.
4. If convenient, separately repeat the open-alert test during a normal macOS
   logout, after saving work in other apps. Do not log out just to complete this
   check if it would interrupt other work. After signing in again, verify that
   MicDrop can start and reconnect normally.

Report the app version, Mac model/chip and macOS version, the quit path, whether
the stream was active, whether the alert dismissed and the app exited, and
whether reconnect succeeded. Mark logout or any unavailable path as skipped.
If the app hangs, record which step failed before recovering. Do not delete
the lock file or your saved pairing as part of a passing test.

## Capabilities and Design

*(Older [v0.1.8 downloads](https://github.com/maskarauder/MicDrop/releases/tag/v0.1.8)
did not include the **Get phone app** tab or the **Selected phone mic** status
line described below; on v0.1.8, use the [phone store links](../README.md#download--quick-start)
and check microphone status on your phone.)*

- **Native AppKit UI (`internal/desktop/appkit_darwin_arm64.m`, `ui_darwin_arm64.go`, `phone_settings_unix.go`):**
  - While the host is running, **Mute/Deafen not saved** means a change is in effect in memory while MicDrop retries the save. This includes changes for offline phones. Check free space and write access to the settings folder. Wait for the warning to clear before quitting or upgrading. With the host stopped, a failed save leaves the previous setting in place.
  - Persistent header with host state, Start/Stop controls, connected device summary (up to 4 simultaneous paired phones), live transport metrics (`RTT`, `Jitter`, `Buffer`, `Queue`), `Device settings…`, and independent per-device **Mute** / **Deafen** controls (dispatched asynchronously per phone; active transitions show pending tags such as `[Muting…]` / `[Deafening…]` / `[Updating…]` and **Updating…** on the toggled button until confirmed, then persist in `desktop-v1.json` as `[Muted]` / `[Deafened]`, while offline toggles persist immediately).
  - For **Mic only**, the phone's reported status replaces Buffer and Queue. If you see **Muted on phone**, check the phone. **Unmute** on the computer clears only its own `[Muted]` setting.
  - When you listen and send microphone audio together, select the phone in the list. **Selected phone mic** shows **Muted on phone** or **Waiting for input** under the host status while that report is fresh. Buffer and Queue remain visible.
  - **Audio:** Select `Default macOS output` or a specific CoreAudio output endpoint for desktop playback capture, and select `Disabled — desktop playback only` or a user-space virtual audio cable (such as BlackHole 2ch) for phone microphone return.
  - **Connection:** Explicit private IPv4 LAN adapter picker, control port (`9844` default), opt-in remote connections toggle, `Import remote config…` (`NSOpenPanel`), `Forget remote config`, and `macOS Firewall…` shortcut.
  - **Phones:** Approved phone list (up to 16 paired phones, with clear guidance when the list is full before approving a new device) with revocation, private one-time QR code invitation (rendered with nearest-neighbor Retina crispness), `Copy pairing link`, and request-ID verification (`Approve` / `Reject`).
  - **Options:** Opt-in per-user login startup (`~/Library/LaunchAgents/com.maskarauder.micdrop.host.plist` running `MicDrop desktop --background` in the `Aqua` session), macOS Notification Center alerts (`UNUserNotificationCenter`), connection log retention controls (with a **Log incomplete** footer warning beside **Open logs** if a session log could not finish cleanly), and default-on automatic update checks (once every 24 hours against GitHub Releases `release-manifest.json`, with a manual **Check for updates** button, dismissible top update banner opening the verified release page, and one-time notification per version).
  - **Get phone app**, when available, shows the Google Play and App Store links. Scan with your phone camera to see the one-time price in your store. These public codes cannot pair a phone.
  - **Phone Settings Editor:** Live/Audio/Advanced remote phone settings editing with revision locking and explicit `Reload` protection on concurrent phone-side changes.
  - **Accessibility & Localization:** Respects macOS Increase Contrast automatically, exposes **Audio**, **Connection**, **Phones**, **Options**, and **Get phone app** as tab radio buttons (`NSAccessibilityRadioButtonRole` / `NSAccessibilityTabButtonSubrole`) whose selected state tracks the open page for VoiceOver, and automatically follows your macOS preferred language for **English**, **Spanish**, **German**, and **Japanese** (overrideable via `MICDROP_LANG=en|es|de|ja`; CLI output and session logs stay in English).
- **App Bundle Icon & Menu Bar (`NSStatusItem`):**
  - Bundles `AppIcon.icns` (`apps/windows-host/resources/AppIcon.icns`, verified by `tools/generate_apple_icons.py check`) as `Contents/Resources/AppIcon.icns` for Finder and Dock, while the menu bar `NSStatusItem` uses standard macOS SF Symbols (`mic`, `mic.fill`, `waveform`) in template mode with `Open MicDrop`, `Start host` / `Stop host`, and `Quit MicDrop`.
  - Closing the window hides it to the menu bar while `NSStatusItem` is active; clicking `MicDrop` in Finder/Dock or launching a second instance brings the existing window forward (`desktop.lock` + `SIGUSR1` / `applicationShouldHandleReopen:`). Quitting via **Quit MicDrop**, `Cmd+Q`, Dock Quit, system logout/restart (`applicationShouldTerminate:`), or `SIGINT`/`SIGTERM`/`SIGHUP` dismisses any open modal dialog cleanly (`stopModalWithCode:`), stops the host gracefully, and releases `desktop.lock` before exiting.
  - **Quit MicDrop** can skip a device check during Refresh or before the host starts. Draft settings stay unsaved and a pending request to enable startup is canceled. Quit still waits for pending remote configuration changes and for the host to finish stopping, including any device checks the host itself started.

If two outputs would look the same in the default preview, **Audio** adds
numbers such as **Device 1 — USB Audio**.
The same numbers appear in both lists and in the default output preview.
Numbers can change when devices are added or removed. **Refresh devices**
keeps your selection by device ID. Check both lists before starting the host.

## Files and State Locations

- **Desktop preferences, lock, update cache & logs:** `~/Library/Application Support/MicDrop/desktop-v1.json`, `desktop.lock`, `update-check.json`, and `~/Library/Application Support/MicDrop/logs/`.
- **Host identity, paired phones & remote config:** `~/Library/Application Support/MicDrop/identity/` and `~/Library/Application Support/MicDrop/keystore/` (mode `0700` directories, `0600` AES-256-GCM keystore envelope + `flock`).
- **Optional login LaunchAgent:** `~/Library/LaunchAgents/com.maskarauder.micdrop.host.plist` (created only when `Start host when I sign in to macOS` is enabled; removed when unchecked).

If the login option stays unchecked, your edits are still on screen.
Use **Audio → Refresh devices** and choose separate outputs for desktop
audio and microphone return. Check the LAN adapter and, if enabled, the
imported remote config in **Connection**. Then try enabling startup again.

## Permissions on macOS 14.2+

1. **System Audio Recording (`NSAudioCaptureUsageDescription`):** CoreAudio Process Tap (`CATapDescription`) prompts for `Screen & System Audio Recording` -> **System Audio Recording Only** when an authenticated phone starts desktop playback capture. Capture never opens at app launch or during pairing.
2. **Local Network (`NSLocalNetworkUsageDescription` & `_micdrop._tcp`):** macOS 15+ prompts for Local Network access when starting the paired LAN listener and Bonjour/mDNS advertisement.
3. **Notifications:** Requested via `UNUserNotificationCenter` only when running inside `MicDrop.app` with notifications enabled.

## Building and Verifying `MicDrop.app` Locally

```sh
python3 tools/fetch_webrtc.py macos
cmake -S . -B build/native -DCMAKE_BUILD_TYPE=Release -DMICDROP_BUILD_RTC=ON
cmake --build build/native --config Release --parallel 4

MACOSX_DEPLOYMENT_TARGET=14.2 CGO_ENABLED=1 go build -trimpath -o build/macos-app/MicDrop-bin ./apps/windows-host
python3 tools/macos_app_bundle.py build \
  --executable build/macos-app/MicDrop-bin \
  --rtc-dylib build/native/native/rtc/libmicdrop_rtc.dylib \
  --webrtc-notice .deps/webrtc/macos/webrtc/NOTICE \
  --webrtc-versions .deps/webrtc/macos/webrtc/VERSIONS \
  --output-app build/macos-app/MicDrop.app
rm -f build/macos-app/MicDrop-bin

codesign --force --sign - build/macos-app/MicDrop.app/Contents/Frameworks/libmicdrop_rtc.dylib
codesign --force --sign - build/macos-app/MicDrop.app
codesign --verify --deep --strict --verbose=2 build/macos-app/MicDrop.app

# Launch the GUI:
open build/macos-app/MicDrop.app

# Or run CLI diagnostics directly from the app bundle executable:
./build/macos-app/MicDrop.app/Contents/MacOS/MicDrop doctor
./build/macos-app/MicDrop.app/Contents/MacOS/MicDrop rtc-check
```

## UI Preview

Rendered automatically by `go test ./internal/desktop` on `macos-26` using synthetic test fixtures:

| Audio | Connection |
| --- | --- |
| ![MicDrop macOS Audio tab](images/macos-desktop/audio.png) | ![MicDrop macOS Connection tab](images/macos-desktop/connection.png) |

| Phones & QR Pairing | Options |
| --- | --- |
| ![MicDrop macOS Phones tab](images/macos-desktop/phones.png) | ![MicDrop macOS Options tab](images/macos-desktop/options.png) |

| Connected Phone Settings Editor |
| --- |
| ![MicDrop macOS Phone Settings editor](images/macos-desktop/device-settings.png) |
