# MicDrop for Windows

This free Windows 11 x64 app sends PC audio to your phone over your home
network. Keep your headphones connected to your phone. Listening requires
no extra driver or microphone access.

## Get the phone app

The store versions are one-time purchases. Open the link for your phone.

**Android 12+ (arm64) · MicDrop: PC Audio & Phone Mic · Google Play**
<https://play.google.com/store/apps/details?id=com.maskarauder.micdrop>

**iPhone (iOS 17+) · MicDrop Audio · App Store**
<https://apps.apple.com/us/app/micdrop-audio/id6834570593>

See **BETA_TESTING.md** for the free developer builds, pairing, background
settings and troubleshooting. Use compatible Windows and phone versions.

## Install or run portable

Run `MicDrop-<version>-windows-x64-setup.exe` as your normal Windows user, then
open **MicDrop** from Start. Setup installs to `%LOCALAPPDATA%\Programs\MicDrop`.
It does not require an administrator, install a driver, enable startup, or change
firewall policy. The optional desktop shortcut is off by default.

For portable use, extract the entire `MicDrop-<version>-windows-x64-portable.zip`
to a fresh, writable folder for each version. Keep the DLL and notices with
the app. If another copy is running, choose **Exit** first. Closing the window
can leave MicDrop in the tray, so launching it again brings back the old copy.
Open **MicDrop.exe** in the new folder. Check that the title bar shows the
version in the ZIP filename.

If you used sign-in startup and want to keep it after moving to a new folder,
enable **Options → Start host when I sign in to Windows** in the new copy.
Otherwise Windows can still launch the old one.

The developer console program `windows-host.exe` is not needed for normal use.
Only one host may use the same identity store at a time.

## Audio and phone controls

- Under **Audio**, select the Windows playback device to capture.
- Under **Connection**, select your home-network adapter/address, save, and
  choose **Start host**. Start host waits for a phone; it does not start capture.
- If Windows asks, allow the `MicDrop.exe` you just opened only on your trusted
  **Private** home network. If you dismissed the prompt, use
  **Connection → Windows Firewall…**.
  A rule for an old portable path does not cover the installed app.
- For the first listen, enable **Play desktop audio** on the phone and leave
  **Send microphone** off. Choose **Phones → Pair a phone** on the PC. Tap
  **Scan pairing QR** in MicDrop and scan the code on the **Phones** page.
- Without a camera, choose **Copy pairing link** below the code on the PC.
  Transfer the link privately to your phone. In **Connection setup**, use the
  field labeled **Or paste a pairing link**. Keep the QR code and link private.
- After scanning or pasting, tap **Connect** on the phone.
- Find the request ID on the PC's **Phones** page. Choose **Approve** only
  if it matches the ID on the phone. Otherwise choose **Reject**.
  Play audio on the PC. If the phone saved the pairing but stayed idle, tap
  **Reconnect**. Use **Reconnect** for later sessions.
- Microphone return needs a separately installed virtual audio cable. If you're
  listening, tap **Stop** on the phone. On the PC, click **Stop host** if it's
  running. This disconnects all phones. Click **Audio → Refresh devices**.
  Under **Phone microphone destination**, choose the cable's playback endpoint
  (**CABLE Input** for VB-CABLE). Keep your usual speakers or headphones as
  **Desktop audio source**. Click **Save settings**, then **Start host**.
  In the receiving app, select the cable's recording endpoint (**CABLE Output**
  for VB-CABLE). Use headphones and keep Windows input monitoring off.
  On your paired phone, turn on **Send microphone**, tap **Reconnect** and
  allow microphone access if prompted. Your voice can reach the PC immediately.
  To return to listening only, tap **Stop**, turn off **Send microphone**, turn on
  **Play desktop audio** and tap **Reconnect**.

Up to four paired phones may stream simultaneously (one session per phone), with
independent per-device **Mute** and **Deafen** controls in the desktop header.
Bluetooth microphone use may reduce playback
quality. Remote access requires separate rendezvous/TURN setup; it is optional
and is not needed for LAN playback.

Windows **Device settings…** requires the phone's **Advanced → Allow computer to
change phone settings** opt-in. Controls cannot grant phone OS permissions or
start an unauthorized microphone session, and iOS does not expose remote
system-volume control. For settings marked for the next connection, tap
**Stop** on the phone, then **Reconnect** to the saved PC. Use **Connect**
for a new link. RTT/jitter/buffer figures are diagnostics, not physical
speaker-to-microphone latency measurements.

## Check for updates

By default, MicDrop checks GitHub Releases at most once every 24 hours.
To turn off automatic checks, finish any phone sessions and click **Stop host**
if it's running. With the host stopped, clear
**Options → Check for updates automatically** and click **Save settings**.
You can still choose **Options → Check for updates** to check manually.

**Later** hides the version shown in the banner, even if a check already
in progress finds it again. Choose **Check for updates** afterward to see
the offer again if it's still available. A new version gets its own banner.

If the offer changes just as you click **Install update** or **Download update**,
MicDrop refreshes the banner. Review it and click again to proceed.

- **Install update** can appear on signed Windows installations. Tap **Stop**
  on each phone still connecting or streaming, then click **Install update**
  and confirm. If a phone reconnects during confirmation, stop its session
  and try again.
- **Download update** opens the release page. Choose the setup file for an
  installed copy or the ZIP for a portable copy. Choose **Exit** in the old
  copy before following **Install or run portable** above.

## Settings, logs, upgrades, and removal

| Location | Contents |
| --- | --- |
| `%LOCALAPPDATA%\Programs\MicDrop` | Installed application and uninstaller |
| `%LOCALAPPDATA%\MicDrop\desktop-v1.json` | Desktop preferences |
| `%LOCALAPPDATA%\MicDrop\identity` | Protected host identity, pairings, and remote configuration |
| `%LOCALAPPDATA%\MicDrop\logs` | Connection logs; also available through **Open logs** |
| `%LOCALAPPDATA%\MicDrop\update-check.json` | Update check timestamp used to schedule automatic checks |
| `%LOCALAPPDATA%\MicDrop\updates` | Temporary staging directory for verified downloaded installers |

Save host settings while the host is stopped. **Options** controls sign-in
startup, notifications, logging, and log retention. Startup is opt-in. Turning
logging off retains existing logs. A positive retention count removes older
MicDrop session logs; 0 keeps all.

Rerun setup to upgrade, repair/modify shortcuts, or uninstall. After confirmation,
setup closes verified MicDrop processes owned by your Windows account before
replacing files. It requests a clean exit, then stops remaining verified hosts
if necessary. Finish any session first. If another program keeps files locked,
close it and retry.

Upgrades remove the old packaged console executable, milestone guides and
latency scripts from the installation folder. They preserve preferences,
pairings, logs and unrelated files. An existing startup entry for the removed
installed console is redirected to `MicDrop.exe`; startup remains off if it was
off. A separate portable startup entry is left alone.

Uninstall through Windows **Settings → Apps → Installed apps**, or through setup.
Personal data remains available for reinstall under the same Windows account.
The virtual audio cable is managed separately. An intentional full reset
requires exiting/uninstalling MicDrop and manually removing
`%LOCALAPPDATA%\MicDrop`; this deletes identities and requires pairing again.

## Security detections and reports

When Azure Artifact Signing credentials are configured, official `main`-branch
and release packages are Authenticode-signed and timestamped (unconfigured,
local developer, and pull-request builds remain unsigned; see the release notes
and `MicDrop-<version>-windows-build.json` for verified status). Newly
issued code-signing certificates still build Windows SmartScreen download
reputation gradually, and a SmartScreen reputation prompt and an antivirus
malware detection are different checks. If a file is flagged as malware, stop
and send the maintainer the exact detection, affected file, time, and whether
it happened during download, setup, upgrade, or launch. Check Windows
Security's **Protection history** and update its protection intelligence. Do not
disable protection or create an exclusion to make an installation work.

For other problems, use the report checklist in **BETA_TESTING.md**. Review logs
before sharing and remove pairing links, credentials, and private audio.

## Package contents and license

Normal operation uses `MicDrop.exe` and `micdrop_rtc.dll`. The portable package
also contains this README, BETA_TESTING.md, LICENSE, NOTICE, and dependency
notices/provenance. Setup adds its maintenance helper, installer notice,
payload manifest, and uninstaller. Developer tools and milestone reports belong
in the source checkout, not this app directory.

First-party code is MPL-2.0; see LICENSE and NOTICE. Recipients must have
access to the matching source and required dependency notices for the exact
binary revision.
