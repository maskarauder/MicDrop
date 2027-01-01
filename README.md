# MicDrop

Stream audio from a Windows 11 PC to your Android phone or iPhone over Wi-Fi.
Listen through your headphones, use the phone as a wireless PC microphone,
or do both. You can [share PC audio with up to four phones](docs/SHARE_PC_AUDIO.md)
at once, including a mix of Android phones and iPhones.

**[Download the free Windows 11 x64 installer (.exe)][windows-setup]**
· [v0.1.10 release notes](https://github.com/maskarauder/MicDrop/releases/tag/v0.1.10)
· [Latest release and other downloads](https://github.com/maskarauder/MicDrop/releases/latest)

**Get the phone app** · [Pair your phone](#setup-in-4-steps)

- Android 12+ arm64 · [MicDrop: PC Audio & Phone Mic on Google Play](https://play.google.com/store/apps/details?id=com.maskarauder.micdrop)
- iPhone with iOS 17+ · [MicDrop Audio on the App Store](https://apps.apple.com/us/app/micdrop-audio/id6834570593)

[windows-setup]: https://github.com/maskarauder/MicDrop/releases/download/v0.1.10/MicDrop-0.1.10-windows-x64-setup.exe
[windows-zip]: https://github.com/maskarauder/MicDrop/releases/download/v0.1.10/MicDrop-0.1.10-windows-x64-portable.zip

Listening needs the free desktop app and a phone app. The store apps are
one-time purchases. [Do I need to buy it for each phone?](docs/SHARE_PC_AUDIO.md#do-i-need-to-buy-it-for-each-phone)
Microphone return needs a [virtual audio cable](docs/VIRTUAL_AUDIO_CABLE.md).
Linux x64 and Apple Silicon macOS 14.2+ desktop and CLI hosts are experimental.

[Keep listening away from your desk](docs/LISTEN_AWAY_FROM_DESK.md) to follow
a tutorial or hear an export finish while your phone is locked.

**Already wearing earbuds?** Leave them connected to your phone.
To listen without sending your voice, check for **Listen · On** and **Mic · Off**.

<p align="center">
  <a href="docs/images/windows-desktop/audio.png"><img width="51%" src="docs/images/windows-desktop/audio.png" alt="Windows 11 Audio tab with a test phone connected and the default Windows output selected"></a>
  <a href="apps/android/play-store/screenshots/01-connection-setup.png"><img width="24%" src="apps/android/play-store/screenshots/01-connection-setup.png" alt="Android pairing screen with Listen on, Mic off and Scan pairing QR"></a>
  <a href="docs/images/iphone/01-connection-setup.png"><img width="20%" src="docs/images/iphone/01-connection-setup.png" alt="iPhone pairing screen with Listen on, Mic off and Scan pairing QR"></a>
</p>

*Windows 11, Android and iPhone. Open any preview for the full image.
These test builds may look different from the released apps.*

**Español (Argentina)** · [Escuchá la compu desde otra habitación](docs/es-AR/ESCUCHAR_LA_COMPU.md)
· [Compartí el audio en varios celus](docs/es-AR/COMPARTIR_AUDIO.md)

**[Official Website](https://maskarauder.com/micdrop/)** · **[Setup & Audio Guides](https://maskarauder.com/guides/)** · **[Audio Tools](https://maskarauder.com/tools/)** · **[Privacy Policy](https://maskarauder.com/micdrop/privacy/)**

Feedback from [Apple Silicon Mac testers](docs/MACOS_DESKTOP.md#hardware-testing-status--feedback-wanted) is welcome.

## Features

- **Listen, talk, or both:** Stream desktop audio to your phone, send your phone
  or headset microphone back to desktop apps, or run full duplex over WebRTC/Opus.
- **No account or cloud required:** Works directly over your local Wi-Fi/LAN
  with automatic host discovery and no internet dependency.
- **Private pairing:** Scan a QR code or paste an invitation link on your phone
  and approve the device on your desktop host. Revoke paired phones anytime.
- **Built for daily use:** Choose audio outputs and inputs from the phone, mute,
  pause/resume, keep streaming with the screen off, recover automatically from
  brief Wi-Fi or headset interruptions, use the **localized in-app interface in
  English, Spanish, German, and Japanese** across Windows, macOS, Linux,
  Android, and iPhone (following OS and per-app language settings, with
  `MICDROP_LANG` override on desktop and fixed-English diagnostics/logs), and
  follow built-in **offline setup guides in 39 languages** on Android and iPhone
  (plus a desktop **Get phone app** tab with store QR codes).
- **Voice commands & shortcuts:**
  - On **iPhone**, try “Pause MicDrop” with Siri during a listen-only session.
    Siri and Apple Shortcuts work immediately and can stop, mute or deafen an
    active session without opening MicDrop.
    **Connect**, **Resume**, **Unmute** and **Undeafen** require authentication
    and open the app.
  - On **Android**, long-press the app icon for **Connect**, **Stop**, **Mute**
    or **Deafen** (confirming **Connect** inside MicDrop). Android 16+
    AppFunctions are built in for [compatible system assistants](docs/ANDROID.md#voice-commands-and-shortcuts),
    while live consumer Gemini voice routing requires Google Connected Apps
    Platform preview approval.
- **Optional remote access:** [Connect away from home](docs/REMOTE_ACCESS.md)
  with a self-hosted rendezvous service. A TURN relay carries audio when
  a direct path fails or relay-only mode is enabled.

## Download & Quick Start

**Can I listen with just my PC and phone?** On your home network you can
use the phone speaker or headphones. Before buying, check that the Windows
app you want to hear plays through a working audio output. MicDrop copies
sound from that output. It doesn't add a playback device to Windows or
silence PC speakers already in use. Some
[protected audio](docs/PLATFORM_AUDIO.md#windows-host) may be unavailable.

**Which phone download should I choose?** Buy once in your phone's store
for installation and updates. The Windows app is free. You can also get
[free developer builds](https://github.com/maskarauder/MicDrop/releases)
for manual installation. On Android, the APK installs as a separate app.
On iPhone, the unsigned IPA needs signing and periodic renewal.

| Platform | Download | Notes |
| --- | --- | --- |
| **Windows 11 (x64)** | [Setup installer (.exe)][windows-setup] or [portable ZIP][windows-zip] | [Install for your Windows account](docs/WINDOWS_INSTALLER.md) or extract the entire ZIP. Check signing details in the release notes. |
| **Android 12+ (arm64)** | [Google Play](https://play.google.com/store/apps/details?id=com.maskarauder.micdrop) *(or `MicDrop-*-android-arm64-dev.apk`)* | Paid convenience build on Google Play (`com.maskarauder.micdrop`, automatic updates); free development APK on GitHub Releases (`com.maskarauder.micdrop.dev`, [guide](docs/ANDROID.md)) |
| **iPhone (iOS 17+ arm64)** | [App Store](https://apps.apple.com/us/app/micdrop-audio/id6834570593) *(or `MicDrop-*-ios-arm64-unsigned.ipa`)* | Paid convenience build on the App Store (`MicDrop Audio`, automatic updates); free unsigned IPA on GitHub Releases for Apple ID self-signing ([guide](docs/DEVELOPMENT.md#install-on-iphone)) |
| **macOS 14.2+ (Apple Silicon arm64)** | `MicDrop-*-macos-arm64-app.zip` or `MicDrop-*-macos-arm64-host.tar.gz` | **Experimental** [Mac app and command-line host](docs/MACOS_DESKTOP.md). See **Package signing** in the release notes for this build's notarization status. |
| **Linux (x64)** | `MicDrop-*-linux-x64-host.tar.gz` | **Experimental** GTK3 desktop GUI & PipeWire/PulseAudio CLI host ([desktop guide](docs/LINUX_DESKTOP.md), [audio guide](docs/PLATFORM_AUDIO.md#linux-host)) and optional rendezvous service ([guide](docs/SERVICE_DEPLOYMENT.md)) |

### Setup in 4 Steps

1. **Install or launch on your computer:**
   - **Windows 11 x64** · Run the [setup installer][windows-setup] and open
     **MicDrop** from the Start menu ([Windows guide](docs/WINDOWS_DESKTOP.md)).
   - **Windows 11 x64 portable** · Choose **Exit** in any running copy so you
     don't reopen the old window. Extract the entire [portable ZIP][windows-zip]
     to a fresh folder. Open `MicDrop.exe` in the new folder. Check
     that the title bar shows the version in the ZIP filename.
   - **macOS 14.2+ (Apple Silicon)** · Extract the app ZIP and open
     **MicDrop.app**. If you chose the host archive instead, extract it into
     an empty folder, open Terminal there and run
     `cd MicDrop-macos-arm64-host && ./micdrop-host desktop`.
     See the [macOS guide](docs/MACOS_DESKTOP.md) for audio permissions.
   - **Linux x64** · Extract the host archive into an empty folder. Open a
     terminal there and run `cd MicDrop-linux-x64-host && ./micdrop-host desktop`.
     Keep the library beside the executable. The [Linux guide](docs/LINUX_DESKTOP.md)
     covers required packages and the optional application menu entry.

   **On Mac or Linux**, leave the terminal open if you started MicDrop there.
   Closing it can stop the stream. When upgrading, choose **Quit** in the old
   copy first. Otherwise it can reopen instead. Check the version in the new
   window's title.

2. **Install on your phone:** Install MicDrop on Android from
   **[Google Play](https://play.google.com/store/apps/details?id=com.maskarauder.micdrop)**
   ([Android streaming guide](https://maskarauder.com/guides/stream-pc-audio-to-android/)),
   or on iPhone from the
   **[App Store](https://apps.apple.com/us/app/micdrop-audio/id6834570593)**
   ([iPhone streaming guide](https://maskarauder.com/guides/stream-pc-audio-to-iphone/)).
   You can also open the desktop app's **Get phone app** tab for store QR codes,
   and both mobile apps include offline setup guides in 39 languages under
   **Connection setup**.
   *(Developers and advanced users can also sideload the free matching `.apk` or
   unsigned `.ipa` from GitHub Releases.)*
3. **Start the host and request pairing.** Put both devices on the same home
   network. In **Audio**, select the output you hear. In **Connection**, select
   your LAN adapter, save and click **Start host**. If Windows asks, allow the
   `MicDrop.exe` you just opened only on your trusted **Private** home network.
   If you dismissed the prompt, use **Connection → Windows Firewall…**.
   Open **Phones → Pair a phone**. On your phone, turn on **Play desktop audio**
   and leave **Send microphone** off. Tap **Scan pairing QR** in MicDrop
   and scan the code on the **Phones** page.

   **Can't scan?** Click **Copy pairing link** below that code on the computer.
   Transfer the link privately to your phone. In **Connection setup**, use the
   field labeled **Or paste a pairing link**.

   After scanning or pasting, tap **Connect** on the phone.
4. **Compare the request IDs.** Find the request ID on the computer's **Phones**
   page (replacing the QR code while a request is pending in current builds).
   Click **Approve** only if the ID matches the one on the phone. Otherwise
   choose **Reject**.
   Play audio on the computer and start with the phone volume low.
   If the phone saved the pairing but stayed idle, tap **Reconnect**. Use
   **Reconnect** next time too.
   - **Using your phone as a desktop microphone?** Follow
     [how to use your phone as a Windows microphone](https://maskarauder.com/guides/use-phone-as-windows-microphone/)
     and set up a [virtual audio cable or sink](docs/VIRTUAL_AUDIO_CABLE.md)
     (see [VB-CABLE setup](https://maskarauder.com/guides/vb-cable-setup-windows/),
     [Discord setup](https://maskarauder.com/guides/phone-microphone-discord/), and
     [OBS setup](https://maskarauder.com/guides/phone-microphone-obs/)).
   - **Connecting outside your home Wi-Fi?** See the optional
     [remote access guide](docs/REMOTE_ACCESS.md).

## Setup Guides, Troubleshooting & Audio Tools

Step-by-step walkthroughs, routing checklists, and browser sound checks on
**[maskarauder.com](https://maskarauder.com/guides/)**:

| Topic | Guide |
| --- | --- |
| **Listen on phone** | [Stream PC audio to an Android phone](https://maskarauder.com/guides/stream-pc-audio-to-android/) · [Stream Windows PC audio to an iPhone](https://maskarauder.com/guides/stream-pc-audio-to-iphone/) · [Stream Mac audio to phone](https://maskarauder.com/guides/stream-mac-audio-to-phone/) · [Stream Linux audio to phone](https://maskarauder.com/guides/stream-linux-audio-to-phone/) |
| **Listen together** | [Connect two to four phones to one PC and control each listener](docs/SHARE_PC_AUDIO.md) |
| **Phone as PC mic** | [Use your phone as a Windows microphone](https://maskarauder.com/guides/use-phone-as-windows-microphone/) · [VB-CABLE Input vs. Output setup](https://maskarauder.com/guides/vb-cable-setup-windows/) |
| **Voice & streaming apps** | [Phone microphone in Discord](https://maskarauder.com/guides/phone-microphone-discord/) · [Phone microphone in OBS](https://maskarauder.com/guides/phone-microphone-obs/) |
| **Connection & playback fixes** | [Connected but no sound](https://maskarauder.com/guides/micdrop-no-sound/) · [Cannot find or connect on LAN](https://maskarauder.com/guides/micdrop-connection-troubleshooting/) · [Fix Wi-Fi audio stuttering & jitter](https://maskarauder.com/guides/fix-wifi-audio-stuttering-jitter/) · [Android audio stops with screen off](https://maskarauder.com/guides/android-audio-stops-screen-off/) |
| **Latency & Bluetooth** | [Reduce PC-to-phone audio delay](https://maskarauder.com/guides/reduce-pc-to-phone-audio-latency/) · [Measure audio latency honestly](https://maskarauder.com/guides/measure-audio-latency/) · [Why Bluetooth sounds worse when the mic turns on](https://maskarauder.com/guides/bluetooth-headphones-bad-sound-microphone/) |
| **Compare alternatives** | [MicDrop vs. AudioRelay, SoundWire, WO Mic & SonoBus](https://maskarauder.com/guides/micdrop-vs-pc-audio-apps/) · [MicDrop on AlternativeTo](https://alternativeto.net/software/micdrop/about/) |
| **Browser audio tools** | [Microphone Test](https://maskarauder.com/tools/microphone-test/) · [Left / Right Stereo Test](https://maskarauder.com/tools/stereo-test/) · [Tone & Noise Generator](https://maskarauder.com/tools/tone-generator/) · [Discord & OBS Routing Helper](https://maskarauder.com/tools/audio-routing/) · [WAV File Inspector](https://maskarauder.com/tools/wav-inspector/) · [Audio Sync Check](https://maskarauder.com/tools/audio-sync-test/) |

## Desktop UI Preview

Native dark slate & gold desktop UIs sharing the same host engine across
Windows (`MicDrop.exe`), Linux GTK3 (`micdrop-host desktop`), and Apple Silicon
macOS AppKit (`MicDrop.app`):

| Linux GTK3 (`micdrop-host desktop`) | macOS AppKit (`MicDrop.app`) |
| --- | --- |
| ![MicDrop Linux Audio tab](docs/images/linux-desktop/audio.png) | ![MicDrop macOS Audio tab](docs/images/macos-desktop/audio.png) |

<details>
<summary><strong>More Linux desktop screenshots (Connection, Phones &amp; QR, Options, Phone Settings)</strong></summary>

| Connection | Phones & QR Pairing |
| --- | --- |
| ![MicDrop Linux Connection tab](docs/images/linux-desktop/connection.png) | ![MicDrop Linux Phones tab](docs/images/linux-desktop/phones.png) |

| Options | Connected Phone Settings Editor |
| --- | --- |
| ![MicDrop Linux Options tab](docs/images/linux-desktop/options.png) | ![MicDrop Linux Phone Settings editor](docs/images/linux-desktop/device-settings.png) |

</details>

<details>
<summary><strong>More macOS desktop screenshots (Connection, Phones &amp; QR, Options, Phone Settings)</strong></summary>

| Connection | Phones & QR Pairing |
| --- | --- |
| ![MicDrop macOS Connection tab](docs/images/macos-desktop/connection.png) | ![MicDrop macOS Phones tab](docs/images/macos-desktop/phones.png) |

| Options | Connected Phone Settings Editor |
| --- | --- |
| ![MicDrop macOS Options tab](docs/images/macos-desktop/options.png) | ![MicDrop macOS Phone Settings editor](docs/images/macos-desktop/device-settings.png) |

</details>

## Things to Know

- **Package signing:** Check **Package signing** in the release notes and the
  matching `MicDrop-*-build.json` manifests for Windows Authenticode signing,
  Mac Developer ID signing and Apple notarization. These can vary by build.
  Linux x64 archives are unsigned. See [release details](docs/RELEASING.md)
  and [Windows download prompts](docs/WINDOWS_SECURITY.md).
  On mobile, the **[Google Play](https://play.google.com/store/apps/details?id=com.maskarauder.micdrop)**
  (`com.maskarauder.micdrop`) and **[App Store](https://apps.apple.com/us/app/micdrop-audio/id6834570593)**
  (`MicDrop Audio`, `com.maskarauder.micdrop`) builds receive signed automatic
  updates; the free GitHub Releases Android APK uses a separate
  `com.maskarauder.micdrop.dev` package ID, and sideloading the free unsigned
  iPhone IPA with a free Apple ID requires refreshing every 7 days.
- **Bluetooth audio behavior:** Bluetooth headphones add device buffering delay,
  and using a classic Bluetooth headset's microphone can switch headphone
  playback to voice call quality depending on the headset and OS
  ([why Bluetooth audio changes when the mic turns on](https://maskarauder.com/guides/bluetooth-headphones-bad-sound-microphone/)).
- **Virtual cable not bundled:** Microphone return requires a separately
  configured virtual audio cable or sink (such as
  [VB-CABLE on Windows](https://maskarauder.com/guides/vb-cable-setup-windows/),
  a user-space HAL plugin like BlackHole 2ch on macOS, or a PipeWire/PulseAudio
  `module-null-sink` + `module-remap-source` pair on Linux); MicDrop does not
  install kernel audio drivers.
- **Up to four active streams at a time:** The desktop host runs while you are
  signed in and awake, and accepts up to four simultaneous paired phone audio
  sessions (one per phone), with independent per-device **Mute** and **Deafen**
  controls.
- **Latency stats vs. physical delay:** In-app RTT and buffer counters show
  network/pipeline health, not acoustic speaker-to-ear latency (see
  [reducing PC-to-phone audio delay](https://maskarauder.com/guides/reduce-pc-to-phone-audio-latency/),
  [fixing Wi-Fi audio stuttering & jitter](https://maskarauder.com/guides/fix-wifi-audio-stuttering-jitter/),
  [measuring audio latency honestly](https://maskarauder.com/guides/measure-audio-latency/),
  [docs/LATENCY.md](docs/LATENCY.md), and the [roadmap](docs/ROADMAP.md)).

For step-by-step testing checklists, battery/background settings (including
[Android screen-off audio](https://maskarauder.com/guides/android-audio-stops-screen-off/)),
and full documentation, see the [MicDrop website](https://maskarauder.com/micdrop/),
the [testing & troubleshooting guide](docs/BETA_TESTING.md), and the
[documentation index](docs/README.md).

## Support MicDrop

MicDrop is built by **[Maskarauder](https://maskarauder.com/)**. Purchasing the
**[Google Play](https://play.google.com/store/apps/details?id=com.maskarauder.micdrop)**
or **[App Store](https://apps.apple.com/us/app/micdrop-audio/id6834570593)**
convenience build directly supports ongoing development, code-signing
certificates, and store releases while giving you signed automatic updates. You
can also chip in directly on Ko-fi:

- **[Support MicDrop on Ko-fi (ko-fi.com/maskarauder)](https://ko-fi.com/maskarauder)**
- **[Explore all audio guides & tools on maskarauder.com](https://maskarauder.com/guides/)**

## Report Issues & Contribute

- **Bug reports:** Check [connected but no sound](https://maskarauder.com/guides/micdrop-no-sound/),
  the [LAN connection checklist](https://maskarauder.com/guides/micdrop-connection-troubleshooting/),
  and the [Wi-Fi stuttering & jitter guide](https://maskarauder.com/guides/fix-wifi-audio-stuttering-jitter/)
  first, then use the [bug report form](https://github.com/maskarauder/MicDrop/issues/new?template=bug_report.yml).
  Include your app version, the devices and audio route involved, and steps to
  reproduce the problem. Keep logs, diagnostic reports, QR codes, pairing links,
  relay credentials and private audio out of public issues. See
  [what to include in a private report](docs/BETA_TESTING.md#reporting-a-problem).
- **Security & privacy:** Read the [MicDrop privacy policy](https://maskarauder.com/micdrop/privacy/)
  and [security guide](docs/SECURITY.md), and report vulnerabilities privately
  via [SECURITY.md](SECURITY.md) rather than a public issue.
- **Building from source & contributing:** Developers looking to build locally,
  run contract checks, or submit pull requests should start with
  [CONTRIBUTING.md](CONTRIBUTING.md) and [docs/DEVELOPMENT.md](docs/DEVELOPMENT.md).

## License

First-party MicDrop code and documentation are licensed under the
[Mozilla Public License 2.0](LICENSE). [NOTICE](NOTICE) describes repository
coverage, and third-party components retain their own licenses and notices. See
[licensing and funding](docs/LICENSING.md) for details.
