# Current roadmap

MicDrop is publicly released across Windows 11 x64 (`MicDrop.exe`
installer and portable ZIP on GitHub Releases), Android ([Google Play](https://play.google.com/store/apps/details?id=com.maskarauder.micdrop),
plus the free `.dev` sideload APK on GitHub Releases), and iPhone ([App Store](https://apps.apple.com/us/app/micdrop-audio/id6834570593)
as `MicDrop Audio`, plus TestFlight / optional unsigned IPA on GitHub Releases),
with **experimental** Linux x64 (GTK3 `micdrop-host desktop` + CLI) and Apple
Silicon macOS 14.2+ (AppKit `MicDrop.app` + CLI) hosts. Features include desktop
playback, phone microphone return and duplex, up to four simultaneous paired
phones with independent per-device mute/deafen, paired LAN, opt-in remote access,
native desktop controls, in-app UI localization in English, Spanish, German,
and Japanese across desktop, Android, and iPhone (with 39-language offline
in-app setup guides), hands-free Siri voice commands/shortcuts and Android
launcher shortcuts (plus Android 16+
AppFunctions, pending Google Connected Apps Platform preview approval for live
consumer Gemini routing), and phone diagnostics screens.

Windows/Android LAN and remote streaming have passed functional checks on tested
hardware, the Linux host has passed live PulseAudio/PipeWire loopback and Xvfb
GTK3 UI contracts in CI, the macOS host has passed `macos-26` AppKit/bundle/signing
and WebRTC loopback contracts in CI, and the iPhone client has passed automated
CI/simulator checks plus initial LAN duplex/mute checks; calibrated physical
latency, physical Apple Silicon Mac hardware validation, broader iPhone
route/background/remote device coverage, and broad headset compatibility are not
established by those results.

## Before each new release

1. Validate the Windows installer and portable package, including upgrade from
   the previous package, preserved settings/pairings, and removal of old files.
2. Resolve reported Defender detections for the exact candidate and test normal
   install/upgrade/launch behavior. Follow [Windows security](WINDOWS_SECURITY.md).
3. Choose a new version and incremented `android_version_code` (which also drives
   iOS/macOS `CFBundleVersion`) with matching release notes; never replace an
   assembled candidate with different bytes under the same tag.
4. Deliver matching desktop host packages, store builds (signed Play `.aab` via
   `Build and audio contracts` and signed App Store / TestFlight IPA via `ios.yml`),
   optional sideloadable mobile artifacts, notices, accessible matching source,
   and the [testing guide](BETA_TESTING.md).
5. Record defects and unavailable hardware checks honestly. Retest the behavior
   affected by fixes rather than assuming untested routes pass.

## Open validation and priorities

- Complete physical Apple Silicon Mac validation (`Screen & System Audio
  Recording` Process Tap permission, built-in/USB/AirPods output capture,
  BlackHole microphone return, sleep/wake, and `NSStatusItem` / `LaunchAgent`
  behavior; see [macOS desktop](MACOS_DESKTOP.md#hardware-testing-status--feedback-wanted)).
- Complete broader physical iPhone route, locked-screen, Siri App Intents,
  remote/handoff, and desktop phone-settings device checks, plus wired/USB route
  validation and physical Android 16+ AppFunctions / Play Connected Apps Console
  enrollment checks across both mobile clients.
- Obtain independent security review and calibrated device/latency measurements
  before making wider compatibility or performance claims.

Intel macOS or Linux arm64 desktop targets, synchronized multi-phone playback
(clock-aligned across speakers), a
bundled audio driver, and in-app auto-installers on macOS/Linux (beyond the
built-in release update banner and verified Windows in-app installer updater)
remain future decisions. First-party licensing is MPL-2.0: desktop hosts, source code, and
sideloadable developer mobile builds are free on GitHub Releases, while the
Google Play and Apple App Store apps are one-time paid convenience builds with
signed automatic updates (alongside voluntary donations via Ko-fi; see
[licensing and funding](LICENSING.md) and [store publishing](STORE_PUBLISHING.md)).

The [product requirements](design/PRODUCT.md) and
[decision log](design/DECISIONS.md) retain design context.
