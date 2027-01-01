# MicDrop testing & troubleshooting guide

MicDrop streams desktop audio (Windows 11, or experimental Linux x64 and Apple
Silicon macOS 14.2+) to an Android phone or iPhone and its headphones. It can
also send the phone or a supported headset microphone back to the computer.

MicDrop is publicly released on Windows 11 (GitHub Releases), Android
([Google Play](https://play.google.com/store/apps/details?id=com.maskarauder.micdrop)),
and iPhone ([App Store](https://apps.apple.com/us/app/micdrop-audio/id6834570593)
as **MicDrop Audio**), with experimental Linux x64 and Apple Silicon macOS
14.2+ hosts. Check **Package signing** in the release notes and the matching
`MicDrop-*-build.json` for Windows and Mac signing and Apple notarization.
Status can vary by build. Linux packages are unsigned. The Google Play and Apple App
Store builds are one-time paid convenience builds with signed automatic updates;
the GitHub Releases Android development APK (`com.maskarauder.micdrop.dev`) and
TestFlight / optional unsigned iPhone IPA remain free options for development
testing. Send installation blocks or security detections to the maintainer; do
not disable antivirus or Play Protect to install MicDrop.

## What you need

- A Windows 11 x64 PC, an experimental Linux x64 PC (PulseAudio or
  PipeWire-Pulse, with GTK 3 for the desktop GUI), or an experimental Apple
  Silicon Mac running macOS 14.2+ (arm64), plus an Android 12+ arm64 phone or an
  iPhone running iOS 17+ (arm64).
- Both devices on the same trusted home network for the first test. The computer
  may use Ethernet; avoid guest Wi-Fi that isolates devices.
- The matching desktop host package from
  [GitHub Releases](https://github.com/maskarauder/MicDrop/releases) and MicDrop
  on your phone from [Google Play](https://play.google.com/store/apps/details?id=com.maskarauder.micdrop)
  or the [App Store](https://apps.apple.com/us/app/micdrop-audio/id6834570593)
  (or the matching free development `.apk` / TestFlight invite / optional
  unsigned iPhone `.ipa`).
- Optional headphones. Test the phone speaker first to establish a baseline.

No developer tools, USB debugging, account, or internet connection are needed
for local playback once installed. If sideloading the optional Android `.dev`
APK, Android may ask for permission to install from the browser or file manager
used to open the APK; allow that source only for installation, then turn the
permission off again. Installing on iPhone from the App Store (or TestFlight)
requires no computer; sideloading the optional unsigned IPA instead requires
Apple's web (non-Microsoft Store) iTunes/iCloud USB drivers (on Windows), an
Apple ID for 7-day free developer signing, and internet access once to trust the
developer certificate on the phone.

## Install and pair

1. Install or extract the desktop host for your platform:
   - **Windows**: Run `MicDrop-<version>-windows-x64-setup.exe` as your normal
     Windows user (`%LOCALAPPDATA%\Programs\MicDrop`), or extract
     `MicDrop-<version>-windows-x64-portable.zip` into a fresh folder and open
     `MicDrop.exe`.
   - **macOS (Apple Silicon, 14.2+, experimental)** · Extract
     `MicDrop-<version>-macos-arm64-app.zip` with Finder and open `MicDrop.app`.
     For the terminal option, extract `MicDrop-<version>-macos-arm64-host.tar.gz`
     into an empty folder. Open Terminal there and run
     `cd MicDrop-macos-arm64-host && ./micdrop-host desktop`.
   - **Linux (x64, experimental)** · Extract
     `MicDrop-<version>-linux-x64-host.tar.gz` into an empty folder. Open a
     terminal there and run `cd MicDrop-linux-x64-host && ./micdrop-host desktop`.
     To add a menu entry, run `./micdrop-host desktop --install-launcher` from
     inside `MicDrop-linux-x64-host` in its permanent location.

   On Mac and Linux, choose **Quit** in the old copy before opening an update.
   Closing its window can leave it running. Check the version in the window
   title. If you launched MicDrop from a terminal, keep that terminal open
   while listening. Closing it can stop the host. If you moved the app and
   use login startup, enable it again in the new copy before starting the host.

2. In **MicDrop**, under **Audio**, choose the desktop playback device whose
   audio you want to send. Leave microphone return disabled.
3. Under **Connection**, select your physical home-network adapter and address,
   save, and choose **Start host**. Leave your firewall on.
   - If Windows asks, allow the `MicDrop.exe` you just opened only on your trusted
     **Private** home network. If you dismissed the prompt, use
     **Connection → Windows Firewall…**.
   - On macOS or Linux, permit MicDrop on your trusted local network if your
     firewall asks. On macOS, allow Local Network and System Audio Recording
     when prompted.
4. Install the matching phone app:
   - **Android**: Install **MicDrop** (`com.maskarauder.micdrop`) from
     [Google Play](https://play.google.com/store/apps/details?id=com.maskarauder.micdrop),
     or sideload the separate GitHub Releases development build
     `MicDrop-<version>-android-arm64-dev.apk` (`com.maskarauder.micdrop.dev`,
     which installs beside the Google Play app). Switching from the APK?
     Open the new app from its Google Play page and pair it with a fresh code.
     To keep using the APK, update it in place. If Android reports an
     incompatible signature, stop and report it before uninstalling;
     uninstalling removes saved app data and pairing.
   - **iPhone**: Install **MicDrop Audio** (`com.maskarauder.micdrop`) from the
     [App Store](https://apps.apple.com/us/app/micdrop-audio/id6834570593). For
     development testing instead, install via an invited **TestFlight** link or
     connect the iPhone over USB and sign/install
     `MicDrop-<version>-ios-arm64-unsigned.ipa` with your Apple ID using
     [iloader](https://github.com/nab138/iloader) or [Sideloadly](https://sideloadly.io/)
     (keep the default bundle ID `com.maskarauder.micdrop`). On first sideload,
     enable **Settings → Privacy & Security → Developer Mode** (requires restart),
     trust your Apple ID under **Settings → General → VPN & Device Management**,
     then open MicDrop and allow **Local Network** access when prompted. Free Apple ID
     signatures expire after 7 days; re-sideload with the same Apple ID to keep saved
     pairings and settings.
5. On the phone, turn on **Play desktop audio** and leave **Send microphone**
   off. On the computer, choose **Phones → Pair a phone**. In MicDrop on your
   phone, tap **Scan pairing QR** and scan the code on the **Phones** page.

   To test without camera permission, choose **Copy pairing link** below that
   code on the computer. Transfer the link privately to the phone. In
   **Connection setup**, use the field labeled **Or paste a pairing link**.

   After scanning or pasting, tap **Connect** on the phone. On iPhone, allow
   local network access if prompted. Click **Approve** on the computer only if
   the request IDs match. Otherwise click **Reject**. If the phone saved the
   pairing but stayed idle, tap **Reconnect**.
6. Play familiar audio on your computer and check the phone speaker. Keep
   pairing links and QR images private.

Up to four paired phones can stream simultaneously from a desktop host (one
session per phone), with independent server-side **Mute** and **Deafen** controls
per device. Select the second phone, then stop and start the host in the same
window. Check that both controls still target that phone, even if another
reconnects first. Removing the selected phone closes its settings editor.
Select a phone in the device list to enable its audio controls again.

On Windows and macOS
(and Linux when a system tray host is active), closing the desktop window leaves
MicDrop in the tray/menu bar; use **Exit** / **Quit MicDrop** when you want to
shut it down.

## Background battery and permission settings

Before the locked-screen test on **Android**, check MicDrop's battery settings.
Menu names vary by phone and Android version. (On **iPhone**, iOS manages
background audio without per-app battery-optimization menus; record whether
**Low Power Mode** is on and verify **Settings → MicDrop → Local Network** is
enabled if LAN connections fail.)

1. Open **Settings → Apps → MicDrop → App battery usage** (sometimes **Battery**).
   On Pixel, use **See all apps** if MicDrop is not listed.
2. Record the current setting. If **Allow background usage** is off, turn it on.
   On phones with a **Restricted** choice, switch to **Optimized** for the first
   test. Leave an existing **Optimized** setting unchanged.
3. If audio stops after switching apps or locking the screen, note the time and
   copy the available reports. Then try **Unrestricted** for MicDrop and repeat
   the same test. On some Pixels, tap the **Allow background usage** row to open
   the optimization choices. Some phones call the exemption **Don't optimize**.
4. On Samsung, also check **Settings → Battery → Background usage limits**
   (older versions put Battery under **Battery and device care**). If MicDrop is
   in **Sleeping apps** or **Deep sleeping apps**, record that and remove it.
   If interruptions continue, try adding MicDrop to **Never sleeping apps**.
5. Record whether **Battery Saver / Power saving** (or iOS **Low Power Mode**) is
   on. If an interruption occurs with it enabled, repeat with it off and report
   both results.
6. Report the original settings, each change, and whether it helped. Keep the
   original failure in the report even if the workaround succeeds.

Unrestricted background use may increase battery consumption and does not
guarantee uninterrupted playback or microphone capture. Change MicDrop's
per-app settings only; there is no need to disable Adaptive Battery globally.
If the default settings work, keep them.

Manufacturer references: [Pixel battery settings](https://support.google.com/pixelphone/answer/7015477?hl=en),
[Android background restrictions](https://developer.android.com/topic/performance/background-optimization),
and [Samsung sleeping apps](https://www.samsung.com/us/support/answer/ANS10003442/).

## First test session

Record the app version, phone model and Android/iOS version, desktop OS version,
and headphone model. Testers should try the basic checks on their own hardware
rather than splitting all coverage between them.

| Check | What to report |
| --- | --- |
| Installation and first pairing | Confusing steps, prompts, failures, or missing audio. Check the desktop **Get phone app** tab (store QR codes and slot/stream status) and the phone's 39-language offline setup guides (globe icon, automatic phone-language label, and Windows app share link). |
| Phone-speaker playback for 10 minutes | Dropouts, distortion, or noticeable delay |
| Headphone playback | Model, connection type, sound quality, and delay compared with the speaker |
| Pause playback, resume, Stop, and reconnect | With output enabled, check that Listen and its accessibility value say paused. Verify in-app Reconnect and media Play separately. With output disabled, Listen should stay off. |
| With **Send microphone** off, choose a specific output in **Audio output**. Try wired headphones on iPhone or a remembered Bluetooth headset on Android. While listening to a saved PC, tap **Pause playback**. Wait for the paused card, disconnect the headset and press **Play** on the system media card if offered. | If the session ends with an unavailable output warning, keep MicDrop open. A different headset appearing by itself should leave the warning in place. Restore the original output or choose an available replacement. Check that the warning clears, Diagnostics keeps the failure and playback stays off. If Android stays paused and asks for a device or Nearby devices permission, record that separately. Granting permission alone should not start playback. |
| Try the local output test in Diagnostics while listen-only playback is paused | If the phone denies audio access, check that the paused media card stays available and Play still works once audio is available. Pause again and start the test twice quickly. Expect one test, no paused card and a working Stop button. |
| On Android, interrupt the local output test with another audio app, then restart the test as soon as the other app stops | Check that the new test still plays a click. A fresh loss of audio focus should stop it, and starting again should still work. |
| Deny microphone access on the phone, then choose another microphone or playback device | Check that the next step still names the intended computer or connection action. On Android, try choosing a Bluetooth output that prompts for Nearby devices. Allow it and check the remaining microphone advice. Repeat with Nearby denied, check for a headset notice, then choose Android media output. The microphone advice should remain. Turn off both audio options, choose a device and check the prompt to turn playback on. No device choice should start a session. |
| Interrupt a listen & talk session | During a full pause, verify the microphone shows paused or muted and keeps your mute choice on resume. A playback-only route hold can leave the microphone live. |
| On iPhone, open MicDrop’s microphone or output list during that pause | Leave it open until playback resumes automatically or the pause expires. The list should close without changing the selected device. Reopen it and verify a fresh choice works. |
| Background and locked screen for 20–30 minutes | Battery/power settings, interruptions, and whether returning to the app changes playback |
| Brief Wi-Fi interruption, then restore it | Recovery message, audio recovery, or whether explicit reconnect is needed |
| Stop from the phone and exit the desktop app | Audio ends and the apps remain responsive |

Do not interpret RTT or buffer counters as end-to-end audible latency. Bluetooth
can add substantial delay outside MicDrop's network path.

## Optional second session

- Test phone microphone return or duplex only after setting up a virtual audio
  cable or sink on your computer, such as VB-CABLE on Windows, BlackHole 2ch on
  macOS, or a PipeWire/PulseAudio virtual sink on Linux. See the
  [virtual audio cable setup guide](https://github.com/maskarauder/MicDrop/blob/main/docs/VIRTUAL_AUDIO_CABLE.md).
  MicDrop does not include a virtual audio driver. If you're listening, tap
  **Stop** on the phone. On the computer, click **Stop host** if it's running.
  This disconnects all phones. Click **Audio → Refresh devices** and select the
  cable's playback endpoint (**CABLE Input** for VB-CABLE) under **Phone
  microphone destination**. Click **Save settings**, then **Start host**.
  In the receiving app, choose the recording endpoint (**CABLE Output** for
  VB-CABLE). Use headphones and test privately. On the paired phone, turn on
  **Send microphone**, tap **Reconnect** and allow microphone access if asked.
  Your voice can reach the computer immediately.
- Check that muting the phone's microphone and tapping **Stop** each silence
  that phone's voice. You may still hear other unmuted phones. Try the
  built-in phone microphone before a Bluetooth headset microphone. In a
  microphone-only session, verify that echo reduction is dimmed with an
  explanation (since no desktop audio is playing back) and that the desktop
  header shows **Mic only** / **Selected phone mic** status when muted on the
  phone or waiting for input.
- If a call pauses **Listen & talk**, try changing the microphone just before
  the five-minute pause limit. If the pause expires during the change, check
  that the phone explains the timeout, keeps the previous input and waits for
  you to connect again. You should see no device or permission error.
  Repeat when opening each list at the deadline, and when a port is
  unplugged during selection. Check for a late device menu or a jump to
  the output settings. Neither should happen after the timeout.
  Also try a missing microphone well before the timeout. Its warning should
  remain visible through a desktop output change. Let the pause expire or
  tap **Stop**. Check that the reason the session ended replaces the warning.
- Try desktop phone settings only after enabling the phone's
  **Advanced → Allow computer to change phone settings**. This is off by default.
  Change a setting marked for the next connection. Check the desktop reply,
  tap **Stop** on the phone, then **Reconnect** to the saved PC. Confirm the
  new value. A live setting should work without a restart. On iPhone, iOS
  does not expose remote system-volume control or LE Audio microphone input, and
  wired device selections without persistent OS identifiers are not saved across
  app relaunches.
  - On Android while listening, open the output picker. If Nearby devices
    permission is requested, disconnect the chosen Bluetooth device before
    granting it. Once the phone asks you to choose again, change the live output
    from the desktop. The picker warning should clear. Verify that a route
    check or a desktop Deafen message is visible when applicable. Repeat with
    **Listen & Talk** and a phone microphone. A failed change should keep the
    warning. Ending the stream should show the reason it ended.
- Test voice commands and shortcuts where available:
  - **iPhone (Siri & Apple Shortcuts):** Try `"Connect MicDrop"`, `"Mute MicDrop"`, `"Deafen MicDrop"`, `"Undeafen MicDrop"`, `"Pause MicDrop"` (listen-only), `"Resume MicDrop"`, and `"Stop MicDrop"`. Verify that `Stop`/`Pause`/`Mute`/`Deafen` run in the background without opening MicDrop, while `Connect`/`Resume`/`Unmute`/`Undeafen` require unlocking the iPhone and open MicDrop in the foreground.
  - **Android (launcher shortcuts & Android 16+ AppFunctions):** Long-press the MicDrop app icon to test **Connect** (verifying the in-app confirmation prompt before starting audio/mic), **Stop**, **Mute**, and **Deafen**. Live consumer Gemini voice commands (e.g., `"Hey Google, connect MicDrop"`) are not active out of the box pending Google Connected Apps Platform preview approval (unlike iPhone Siri). On Android 16+, optionally verify registered AppFunctions via `adb shell cmd app_function list-app-functions`, and confirm locked-screen AppFunctions and `MicrophoneService` notification **Unmute** / **Resume** / **Resume audio** actions require unlocking while active-session **Stop** / **Mute** / **Deafen** still work.
  - Pause a listen-only session, unlock the phone and ask to **Undeafen**.
    Verify the reply mentions the pause and playback stays silent until **Resume**.
    With the computer muted or deafened, check that **Unmute** or **Undeafen**
    identifies the remaining computer control for the affected direction.
- Test remote access only after configuring a self-hosted rendezvous/TURN
  service. See the [remote access guide](https://github.com/maskarauder/MicDrop/blob/main/docs/REMOTE_ACCESS.md).
  Local-network playback does not need it.

On experimental macOS, the
[manual shutdown regression check](https://github.com/maskarauder/MicDrop/blob/main/docs/MACOS_DESKTOP.md#optional-manual-shutdown-regression-check)
covers quitting while a native alert or picker is open.

Hardware you do not have can be marked skipped. Classic Bluetooth microphone
use may reduce playback to voice quality; hearing-aid and LE Audio support
varies by device and operating system.

## Reporting a problem

Send the maintainer:

- For a security detection: exact product/detection text, affected file, time,
  and whether it happened during download, installation, upgrade or launch.
- App version/source revision, phone model/OS, desktop OS version, and audio devices.
- The exact steps, expected result, actual result, and approximate time.
- Whether the problem happens every time and whether reconnecting fixes it.
- MicDrop's background battery setting (Android) or Low Power Mode / Local Network
  state (iPhone), and any before/after results from changing those settings.
- Phone **Diagnostics → Copy last stream report** (and **Copy crash report**
  after a crash on either Android or iPhone), when available.
- The corresponding desktop connection log from **Open logs**, if logging was
  enabled. Logging can be configured under Options before starting the host.

After you tap **Stop**, copy the report before you reconnect or run a
local audio test. Look for the **Windows Stop** line. **Acknowledged**
means the computer replied to Stop. The optional diagnostics can still
be rejected. **Not confirmed** means the phone stopped locally without
receiving confirmation. If cleanup was interrupted, the result may be
unknown. If storage failed, closing the app can lose the latest report.

If you switched outputs just before stopping, **At last sample** describes
the earlier selection or pause. **Output requested at stop** names the
output the phone was trying to use. The switch may still have been in
progress. Tell the maintainer where you actually heard sound.

Starting a local output test clears the previous report from the current
screen. Once the test produces a result, **Copy local test report** copies
that result. Save it before reconnecting or leaving the screen.

On the desktop, phone statistics and microphone status can briefly
disappear after a network change while the host waits for a report from
the new connection.

Review reports before sharing. Send them privately and leave out pairing
links, QR images, credentials, and private audio recordings. A screenshot
with private information removed can help explain unclear wording or layout.

## Updates, removal, and source

Desktop hosts check GitHub Releases for updates. If the Windows banner offers
**Install update**, tap **Stop** on each phone still connecting or streaming
before you click it. If a phone reconnects, stop its session and try again.
**Download update** opens the release page on Windows, macOS and Linux.
For a manual update, choose **Exit** in the old Windows copy or **Quit** on
Mac or Linux, then follow step 1 under **Install and pair**.

Google Play and Apple App Store installations receive signed automatic updates
through their respective stores. To update a sideloaded development build,
download the Android `.dev` APK or
re-sideload the matching iPhone IPA with the same Apple ID, from
[GitHub Releases](https://github.com/maskarauder/MicDrop/releases).
Keep both apps up to date. The iPhone App Store and GitHub can show
different version numbers. When reporting a problem, include the phone
app's source and version along with the desktop version.

Windows uninstall retains settings and pairings. Deleting the phone app removes
its saved app data and pairing; an in-place update through the same store or
with the same signer (or same Apple ID and bundle ID on iPhone) is the preferred
update path.

MicDrop's first-party code is MPL-2.0. Matching source for every release is
available at <https://github.com/maskarauder/MicDrop> (and off-GitHub test
bundles include `MicDrop-<version>-source.zip` from the exact binary source
revision). License and dependency notices are included in desktop packages and
each phone app's **Open-source notices**.
