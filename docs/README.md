# MicDrop documentation

These guides follow the source code for Windows, Android and iPhone, plus the
experimental Linux x64 and Apple Silicon macOS 14.2+ hosts. Some controls
may differ from your download.
For a released build, open the [release list](https://github.com/maskarauder/MicDrop/releases),
choose its tag and open the `docs` folder. For example, the
[v0.1.8 guides](https://github.com/maskarauder/MicDrop/tree/v0.1.8/docs)
cover the desktop apps before the **Get phone app** tab was added.

## Use MicDrop

| Guide | Purpose |
| --- | --- |
| [Hear your PC away from your desk](LISTEN_AWAY_FROM_DESK.md) · [Español (Argentina)](es-AR/ESCUCHAR_LA_COMPU.md) | Test an export alert, listen with the phone locked and check remote desktop sound settings |
| [Share PC audio with multiple phones](SHARE_PC_AUDIO.md) · [Español (Argentina)](es-AR/COMPARTIR_AUDIO.md) | Pair two to four Android phones or iPhones, test each headset and manage listeners |
| [Testing & troubleshooting](BETA_TESTING.md) | Install, pair, adjust background battery settings, test and report |
| [Windows package README](WINDOWS_PACKAGE.md) | Self-contained guide shipped as README.md |
| [Windows installer](WINDOWS_INSTALLER.md) | Install location, upgrades, removal and preserved data |
| [Windows desktop](WINDOWS_DESKTOP.md) | Audio/network choices, phones, settings, startup and logs |
| [Linux desktop](LINUX_DESKTOP.md) | Experimental GTK3 `micdrop-host desktop` UI, XDG launcher/autostart, tray, and virtual mic setup |
| [macOS desktop](MACOS_DESKTOP.md) | Experimental Apple Silicon `MicDrop.app`, permissions, startup, and hardware feedback |
| [Android](ANDROID.md) | Modes, routes, permissions, diagnostics and updates |
| [iPhone app](DEVELOPMENT.md#install-on-iphone) | Choose between the App Store, an invited TestFlight build and a self-signed IPA |
| [Virtual audio cable](VIRTUAL_AUDIO_CABLE.md) | Phone microphone return and duplex setup |
| [Advanced settings](ADVANCED_SETTINGS.md) | Connection policy, timeouts and microphone options |
| [Remote access](REMOTE_ACCESS.md) | Optional rendezvous/TURN configuration and trust |
| [Service deployment](SERVICE_DEPLOYMENT.md) | Linux systemd installation and certificate renewal |

## Develop and distribute

- [Development](DEVELOPMENT.md): toolchains, source builds, CI workflows, developer harness and checks.
- [Releasing](RELEASING.md): versioning, package contents, immutable drafts and tester delivery.
- [Store publishing](STORE_PUBLISHING.md): Google Play and App Store build/signing setup, listing metadata and review notes.
- [Windows security detections](WINDOWS_SECURITY.md): false-positive evidence, signing and scan limits.
- [Licensing](LICENSING.md): MPL-2.0, source availability, notices and funding.
- [Contributing](../CONTRIBUTING.md): contribution workflow, checks and engineering conventions.
- [Roadmap](ROADMAP.md): current priorities and deferred work.
- [Release notes](releases/): per-version release notes (starting with [`0.1.0`](releases/0.1.0.md); latest: [`0.1.10`](releases/0.1.10.md)).

## Technical references

[Architecture](ARCHITECTURE.md), [protocol](PROTOCOL.md), [pairing](PAIRING.md),
[LAN discovery](LAN_DISCOVERY.md), [phone settings exchange](PHONE_CONTROL_V1.md),
and [security/privacy](SECURITY.md) describe component and trust boundaries.
Report vulnerabilities using the root [security policy](../SECURITY.md).

[Platform audio](PLATFORM_AUDIO.md), [latency](LATENCY.md),
[measurement tools](../tools/latency/README.md), and the
[benchmark template](BENCHMARK_TEMPLATE.md) support device measurements.
[ADB controls](ANDROID_ADB_TESTING.md) are developer-only.
[Primary references](REFERENCES.md) and [dependency records](../third_party/)
preserve platform references, versions, provenance and notices.

## Design

[Product requirements](design/PRODUCT.md) describe design scope, including future
features. The [decision log](design/DECISIONS.md) preserves architectural and
protocol decision context. These records stay in source and are not bundled with
the Windows app.
