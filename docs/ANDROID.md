# Android app

Use the [testing & troubleshooting guide](BETA_TESTING.md) for installation,
pairing, background battery settings, and testing. Android 12/API 31+ on arm64
is supported. Install the public release (`com.maskarauder.micdrop`) from
[Google Play](https://play.google.com/store/apps/details?id=com.maskarauder.micdrop)
(a one-time paid convenience build with signed automatic updates that supports
development), or sideload the free GitHub Releases development APK
(`com.maskarauder.micdrop.dev`, signed with a stable development key and updated
manually). The two package IDs install side-by-side and cannot update each other
in place. Use a matching desktop host version.

### Switching from the free APK to Google Play

Open [MicDrop on Google Play](https://play.google.com/store/apps/details?id=com.maskarauder.micdrop)
and tap **Open** after installing. Each app keeps its own saved computers, so
pair the Play app once with a fresh code from your PC. Leave the microphone off
and play something on the PC to check the sound before removing the old app.

The Play app and the [v0.1.8 developer APK](https://github.com/maskarauder/MicDrop/releases/tag/v0.1.8)
both appear as **MicDrop**. Use **Open** on Google Play if the icons look
the same. Developer builds from v0.1.10 onward appear as **MicDrop Dev**.

## Connection and audio

Select a paired desktop host or scan/paste a private pairing invitation. Choose
**Play desktop audio**, **Send microphone**, or both, then **Connect**. The
desktop host must approve new pairings. Discovery locates hosts; it does not
establish trust or start audio. Camera permission is optional when using a
pasted invitation.

The in-app interface, launcher shortcuts, and voice-command replies are
localized in **English**, **Spanish**, **German**, and **Japanese**, following
your Android system language (or your per-app choice under Android 13+
**App info → Language**). Stream reports, crash reports, and logs stay in
English for troubleshooting.

The listening guide in **Connection setup** and the guide in **Microphone**
work offline in 39 languages, covering camera-less link pasting, virtual audio
cable setup, and sharing the Windows desktop app link. Guides for localized UI
languages cite the translated button names; other languages cite English button
names. They share your language
choice. If you rotate the phone while reading, each guide stays open or closed
as you left it. Opening a guide doesn’t connect to a computer or turn on the
microphone.

Choose the intended output and microphone input before connecting. Microphone
permission is requested for microphone use; playback alone does not need it.
The desktop host must have microphone return enabled with a suitable
[virtual cable](VIRTUAL_AUDIO_CABLE.md). No unavailable microphone is silently
replaced by a different source. In microphone-only sessions, echo reduction is
dimmed and explained as unavailable because no desktop audio is being played
back for reference.

During a session, the microphone checkbox mutes/unmutes an already authorized
microphone. Pause/resume and Stop are available through the app and notification;
while paused, the quick-status controls show **Listen · Paused** / **Mic · Paused**
and a paused duplex session labels the microphone toggle **Send microphone on
resume**. Notification Play is playback-only; it cannot silently start a new
microphone session. Play, **Resume listen & talk**, a returned audio focus and a
microphone input switch tell a current desktop host why the same phone is
resuming, so its status reads accordingly without a second connected notice (see
the [Windows desktop guide](WINDOWS_DESKTOP.md#host-ownership-and-settings)). Live media-output changes and microphone replacement have different
route/reconnect behavior; observe the reported effective route before testing.

When using Android's default output, try unplugging headphones while paused
and while changing between a USB and built-in microphone in Listen & Talk.
Check that audio stays off the phone speaker until you explicitly choose it.
Reconnecting headphones should restore playback while preserving microphone mute.

For playback alone, disconnect Bluetooth headphones, tap **Use phone speaker**
and then **Pause playback**. Keep MicDrop open. Once paused, reconnect the
headphones, wait for Android to report them connected and disconnect them
again before tapping **Play**. If MicDrop saw the new Bluetooth output while
paused, audio should stay off the speaker until you choose it again.

In Listen & Talk with the built-in microphone, let another app take audio
focus until the MicDrop notification offers **Resume audio**. This retries
playback without changing your saved audio settings. Turn **Play desktop
audio** off and check that **Resume audio** disappears. If a previous
notification remains visible briefly, tapping it should leave playback off.

For playback alone, also try a temporary interruption from another app.
While MicDrop waits for audio focus, let Android recreate the playback service
and disconnect the headphones. The restored media card should stay paused.
Try **Play** and **Reconnect** separately. After MicDrop has observed the
headphone route and saved the interruption, neither action should send
audio to the phone speaker without an explicit speaker choice.
Repeat after connecting headphones to an already playing session. Give
MicDrop time to verify and save the route, then recreate the service
without first pausing. Check that the restored card behaves the same way.

With **Android media output**, disconnect Bluetooth headphones during playback
and tap **Use phone speaker**. Reconnect the headphones and tap **Pause playback**
as soon as Android reports them connected. Disconnect them again before **Play**.
Once MicDrop has seen the headphones return, audio should stay off the speaker
until you choose it again. Repeat with a permanent speaker choice from the
output menu and check that it stays selected.

Bluetooth media and communication routes have different limits. Classic headset
microphone use commonly switches playback to voice quality. LE Audio, hearing
aids, wired and USB routes require device-specific testing; an available picker
entry is not proof of stereo duplex or low latency. Mark unavailable hardware
checks skipped with a reason.

## Voice commands and shortcuts

MicDrop supports launcher shortcuts and Android 16+ AppFunctions on Android:

- **Android 16+ AppFunctions (Gemini / system agents):** Exposes
  `connectMicDrop`, `stopMicDrop`, `pauseMicDrop`, `resumeMicDrop`,
  `muteMicDrop`, `unmuteMicDrop`, `deafenMicDrop`, and `undeafenMicDrop`
  through `MicDropAppFunctionService`, protected by Android's privileged
  `android.permission.BIND_APP_FUNCTION_SERVICE` permission. Local inspection
  and invocation work on Android 16+ devices via
  `adb shell cmd app_function list-app-functions`. **Note:** Live consumer
  Gemini voice routing (such as `"Hey Google, connect MicDrop"`) does **not**
  work out of the box yet—it requires Google Connected Apps Platform preview
  approval for the Play Store app (unlike iPhone Siri, which works immediately).
- **Launcher shortcuts and `shortcuts.xml`:** Long-pressing the MicDrop app icon
  immediately offers **Connect**, **Stop**, **Mute**, and **Deafen**, and
  `shortcuts.xml` declares `actions.intent.OPEN_APP_FEATURE` mappings for
  classic Google Assistant and custom Routines.
- **Semantics and safety:** **Deafen** silences desktop audio and mutes the
  microphone together (Discord-style); **Undeafen** restores both when active.
  **Pause** applies to listen-only playback sessions (during duplex sessions,
  use Mute, Deafen, or Stop). Audio-enabling AppFunctions (**Connect**,
  **Resume**, **Unmute**, **Undeafen**) and lock-screen `MicrophoneService`
  notification actions (**Unmute**, **Resume**, **Resume audio**) require an
  unlocked phone, and idle preference changes are rejected while locked.
  **Stop**, **Pause**, **Mute**, and **Deafen** stay usable on active sessions
  while locked. If Android has
  closed the playback service but kept the paused media card, unlock the phone
  before changing its audio setting. **Deafen** and **Undeafen** then change
  only the saved desktop audio choice. The session stays paused and the
  microphone setting is unchanged. Starting a new
  connection or resuming a duplex session opens MicDrop in the foreground and
  honors all existing pairing and permission checks. Unauthenticated external
  or launcher-shortcut intents only accept the four static shortcuts
  (**Connect**, **Stop**, **Mute**, **Deafen**)—never `Unmute`, `Undeafen`,
  links, addresses, or credentials—and **Connect** prompts for an explicit
  in-app confirmation tap before starting audio or microphone capture.
  Voice commands and shortcuts can wait for the initial saved connection to
  load. If pairing or another change is in progress when you ask to connect,
  or the saved computer changes while MicDrop opens, try again after setup
  finishes. If MicDrop is waiting for your confirmation or an Android
  permission, finish or cancel the request before asking to connect again.
  While you wait, Unmute and Undeafen cannot enable audio for the next
  connection. Stop, Mute and Deafen remain available.
  If a voice command reports that the five-minute **Listen & talk** pause
  ended, ask again to connect or change the next session’s audio settings.
  During listen-only playback, a Resume confirmation means MicDrop accepted
  the request. It may still need to open the app, check the saved computer
  and verify the audio output. If playback stays paused or the session is
  unavailable, open MicDrop and check those choices before trying again.
  If the local output test is running in Diagnostics, ask MicDrop to Stop
  or tap **Stop** before using Connect or Resume.

## Settings and diagnostics

[Advanced settings](ADVANCED_SETTINGS.md) covers remote/LAN ordering, timeouts,
buffer/jitter-hold recovery, microphone processing, and desktop control
permission. Most connection settings take effect the next time you start a
session. Tap **Stop**, then **Reconnect** for a saved computer. Use **Connect**
for a new link. Desktop-originated changes require
the phone's **Allow computer to change phone settings** opt-in. Neither the
desktop host nor saved preferences can grant Android permissions.

With the opt-in on, the desktop host may change the settings the app advertises,
one command at a time. The host is offered Unmute only after this phone opened
capture in the session and while microphone (and, for a Bluetooth input,
Bluetooth) permission is granted; a Mute tapped while connecting withholds it
until one unmute on the phone. A host Unmute or **Play desktop audio**
change lasts only for the current session, while a host Mute is saved like
the phone's own. **Keep microphone active while muted** is read once when
you start a new session, so a desktop edit waits for the next one. A desktop
media-output choice applies at once during playback and during duplex with the
phone, wired or USB microphone, through the same verified switch as the app's
own chooser; with a Bluetooth headset microphone it is held and saved for a
later switch to another input, and in a microphone-only session it is saved for
the next connection. Details and the desktop editor's messages are in the
[phone settings exchange](PHONE_CONTROL_V1.md) and the
[Windows desktop guide](WINDOWS_DESKTOP.md#persistent-device-status-and-phone-settings).

**Diagnostics** contains the last stream report, crash report, local output
check, open-source notices, and privacy policy link. The output check tests
Android playback without a desktop connection. RTT/jitter/buffer counters do not
measure physical latency.
Before the host returns a 200 `/offer` body, the report labels the deadlines and
media recovery `not negotiated (no Windows offer reply)` and the terminal
diagnostics `not sent; no Windows offer reply` rather than legacy or
unsupported; see
[Advanced settings](ADVANCED_SETTINGS.md#windows-coordination).
Keep reports private and review them before sharing.

Google Play updates the store build automatically. For sideloaded `.dev` APKs,
in-place updates require the same application ID and signing certificate.
Uninstalling removes app data and pairing. If Android reports a signature
conflict, contact the maintainer before uninstalling. See
[Development](DEVELOPMENT.md#android-app) for source builds and ADB installation.
