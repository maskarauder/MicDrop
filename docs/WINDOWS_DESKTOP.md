# Windows desktop app

The desktop host supports Windows 11 x64. For installation, upgrades and removal,
see the [installer guide](WINDOWS_INSTALLER.md). Use the
[testing & troubleshooting guide](BETA_TESTING.md) for a first desktop/phone
session.

## Get the phone app

The Windows app is free. Each store app is a one-time purchase.
Open the **Get phone app** tab (even before starting the host) to scan the
Android or iPhone QR code with your phone camera or open
[Google Play](https://play.google.com/store/apps/details?id=com.maskarauder.micdrop)
or the [App Store](https://apps.apple.com/us/app/micdrop-audio/id6834570593)
directly. *(Older [v0.1.8 downloads](https://github.com/maskarauder/MicDrop/releases/tag/v0.1.8)
did not include this tab; use those store links directly on v0.1.8.)*

With a keyboard, press **Alt+O** for Options, **Tab** to **Get phone app**,
then **Space** to open it. Press **Tab** once for **Open Google Play** or
twice for **Open App Store**. **Alt+C** returns to Connection and **Alt+P**
opens Phones.

Check the line under the store buttons before adding a phone. If all four
streams are in use, tap **Stop** on one phone. **Stop host** would disconnect
everyone. If the 16 saved slots are full, only a new phone needs a free slot.
You can still reconnect or renew an existing pairing.

These public codes only open the stores. To connect, start the host and open
**Phones**. If a private code is already showing, scan it inside MicDrop.
Choose **Pair a phone** only if you need a new code. It replaces the old one.
If a request is waiting, compare the request IDs on both screens before approving.

## Start without a console

1. Install MicDrop or extract the complete portable ZIP into a fresh folder. Keep
   `MicDrop.exe`, `micdrop_rtc.dll` and the notices together.
   Stop the old command-line listener with `quit` before starting the desktop
   host. Only one paired listener may own the existing identity store.
2. Double-click **MicDrop.exe**. Under **Audio**, choose the Windows output to
   capture. The default option resolves the default output at each session start.
   If it says **unavailable at last refresh**, connect your speakers or
   headphones, set them as the default in Windows and click **Refresh devices**
   before starting. If the host is already running with **Default Windows output**,
   reconnect from the phone after setting the default.
   Leave microphone return disabled for playback only, or explicitly select the
   virtual cable's playback endpoint (usually **CABLE Input**) for microphone/
   duplex. The receiving Windows app uses **CABLE Output**. MicDrop neither
   installs nor bundles a virtual audio driver. Before a call, you can
   [check your phone mic in Audacity without recording](VIRTUAL_AUDIO_CABLE.md#check-your-phone-mic-in-audacity-without-recording)
   or [try the Google Meet preview](VIRTUAL_AUDIO_CABLE.md#use-a-phone-mic-in-google-meet-on-windows).
3. Under **Connection**, select the physical home-LAN adapter and its private
   IPv4 address. Adapter names and current addresses are shown, including virtual
   adapters; MicDrop does not guess which one is your home network. Save and
   **Start host**. When Windows requests firewall access, allow your trusted
   **Private** network. An old rule scoped to `windows-host.exe` does not cover
   `MicDrop.exe`; **Windows Firewall…** opens Windows' own settings if needed.
4. For an already paired phone, connect normally. The desktop app uses the same
   current-user DPAPI identity, approved-phone database and remote configuration
   as the CLI. There is no forced reset or re-pairing.
5. For a new phone, open **Phones → Pair a phone**, scan the private QR and tap
   **Connect** on your phone (Android or iPhone). If you prefer to paste the
   private invitation, use **Copy pairing link** before tapping **Connect**.
6. Compare the request ID on **Phones** with the one on the phone. The phone
   name is unverified. Click **Approve** and confirm only if the IDs match.
   Otherwise choose **Reject**.

When a pairing request arrives, MicDrop replaces the QR code with the request ID
and disables **Copy pairing link** (hiding the QR does not clear a link you
already copied). If you click **Pair a phone** while a request is pending,
choose **No** to keep the current request; confirming replacement cancels it and
invalidates the old code and link. *(Older v0.1.8 builds kept the QR visible
during a request and replaced it immediately on a second click.)*

To [listen on two to four phones at once](SHARE_PC_AUDIO.md), leave the
first phone connected and open a fresh invitation for each additional phone.

The host can remember 16 phones. When the list is full, you can still approve
the same phone key again or reject a new request. To make room, select a
phone you no longer use under **Phones**, verify its key and choose **Remove
phone**. This stops that phone's stream and closes the current invitation.
Choose **Pair a phone** and scan the new code. The other approvals stay in place.

The UI is native Win32, with dark slate (`#202831`) and gold (`#D4AC45`) accents,
standard Windows control behavior/application icon and a text wordmark. Buttons,
device lists and option controls use flat slate surfaces with black text, including
locked controls; gold marks selection, press and focus. The title bar follows the
slate palette where Windows supports caption colors. No generated art or custom
logo is included. Native keyboard navigation and per-monitor DPI
scaling are enabled; Windows high-contrast colors take priority, and screen
readers receive the open page state via the active tab button text
(`(selected)`) while the owner-drawn button keeps its concise visual label.

Use **Alt+A** for Audio, **Alt+C** for Connection, **Alt+P** for Phones and
**Alt+O** for Options. **Alt+S** saves settings, **Alt+H** starts the host
and **Alt+T** stops it. On Phones, press **Tab** to focus **Pair a phone**,
**Approve** or **Reject**, then **Space** to select it. Compare the request
IDs before approving. **Alt+U** checks for updates only on Options.

The desktop UI automatically follows your Windows display language for
**English**, **Spanish**, **German**, and **Japanese** (falling back to
English for other languages). Set `MICDROP_LANG` (`en`, `es`, `de`, or `ja`)
before launching `MicDrop.exe` to override the UI language. CLI subcommands,
connection logs, and diagnostic reports remain in English.

## Host ownership and settings

**Start host** opens the paired listener. It does not itself start desktop or
microphone capture. The phone still authorizes a session and chooses its modes.

If two outputs would look the same in the default preview, **Audio** adds
numbers such as **Device 1 — USB Audio**.
The same numbers appear in both lists and in the default output preview.
Numbers can change when devices are added or removed. **Refresh devices**
keeps your selection by device ID. Check both lists before starting the host.

**Stop host** stops media and closes listeners; Start stays disabled until cleanup
releases ownership. Changes to audio/network/remote choices require stopping the
host. **Exit** waits for that same cleanup and for pending changes to remote
configuration. It can close while Start or Refresh is still checking devices,
without saving the unfinished Start settings. Closing the window keeps the tray
app running. If the tray is unavailable, closing stops and exits. Starting a
second desktop instance opens the first.

**Options → Start host when I sign in to Windows** is opt-in and uses only the current user's Windows
Run entry. It saves the chosen settings, launches in the notification area and
starts the paired listener. There is no pre-login machine service or routine
administrator requirement. If settings/devices/network are unavailable, the
window exposes the error; it does not silently select another device or adapter.
Re-enable startup after deliberately moving the application folder. The desktop
app and development CLI should not run simultaneously with the same identity store.

If the startup box clears itself, your edits are still on screen. Use
**Audio → Refresh devices** and choose separate outputs for desktop audio
and microphone return. In **Connection**, select the LAN adapter. If remote
access is enabled, import a working remote config or turn off **Enable remote
connections**. Try the startup box again to save the corrected settings.

Settings live in `%LOCALAPPDATA%\MicDrop\desktop-v1.json`; combined session logs
live in `%LOCALAPPDATA%\MicDrop\logs`. **Open logs** opens that folder. Existing
CLI logs in `diagnostics-private` are left in place.

**Options → Save connection logs** enables/disables new combined session files.
**Maximum saved logs** accepts 1–10000; 0 keeps all and is the default
for existing settings. A positive limit deletes the oldest recognizable MicDrop session
files when the host starts and as sessions change. Active logs are protected and
may temporarily exceed the limit. Turning logging off keeps existing files and
skips pruning. Save changes with the host stopped; they apply on the next Start.
A recovery belongs to the same connection log, while an explicit new connection
creates another. The CLI supports `--log-retention N` and `--no-log`.

If cleanup fails, **Could not remove some old logs** appears beside
**Open logs** when the main message shows something else, such as how
to restore a missing audio output. The warning clears at the next Start.
**Log incomplete** takes priority in that space.

**Log incomplete** appears beside **Open logs** if the desktop cannot create
or finish a log, reaches the size limit, or drops records while the disk
queue is full. Later records can still be saved if the writer catches up.
The session footer counts queue drops in `dropped_records`. Audio can continue.
On the affected phone, open **Diagnostics** and copy the last stream report.
The warning stays through Stop and clears at the next Start. Turning off
**Save connection logs** does not trigger it.

Identity and remote secrets
remain in the existing DPAPI-protected `identity` subfolder. Desktop preferences
contain no credentials or invitations. Invalid/newer settings are reported and
left intact instead of being overwritten with defaults.

The selected adapter is resolved again at each host start. A changed DHCP
address on that same adapter is accepted when unambiguous; another adapter is
never substituted. If the adapter has several new addresses, refresh and select
one explicitly. Address changes during a running listener still require Stop,
Refresh network and Start; refresh a phone invitation if its saved address needs
updating. The listener does not migrate automatically while running.

Saved explicit audio endpoints are retained when absent and reported unavailable.
There is no fallback to another output or cable. The desktop app checks both
selections at startup. If a device disappears while the host is running, a
phone can still connect for playback alone without the cable or for microphone
return alone without the selected desktop output. The desktop path also checks
for capture/return using the same endpoint, including the current default, before
session creation. If you switch the default from speakers to headphones while
one phone is listening, that phone stays on the speakers. New playback and
duplex sessions use the headphones. Reconnect the first phone to switch it too.
If the default is unavailable, new capture sessions report an error.

Intentional phone Pause and audio-focus interruptions do not raise a Windows
connection-failure notification. A matching updated phone app also identifies
Play/resume, so the same phone resumes without another Connected notification.
The resume is quiet only for the same authenticated phone whose previous
connected session ended with `receiver_pause`, `receiver_focus_lost_transient`,
`receiver_focus_lost_permanent` or the older `receiver_focus_lost` (the wire
`focus_loss` of a phone without lifecycle version 2). The status text follows
the phone's optional resume reason (see [the protocol](PROTOCOL.md#legacy-diagnostic-lan-protocol-version-2)):
no reason, `manual` or an unknown token shows "Resuming the phone connection…";
`focus_regain` shows "The phone's audio interruption ended. Resuming…";
`automatic` shows "The phone is reconnecting to apply a change…". No text
claims that a person pressed Play, because accessory and system Play also
arrive as `manual`. A microphone input switch on a current phone ends the old
session as a pause, so the row briefly shows "Paused on the phone. Resume
playback there.", then the reconnecting text, and no Phone connected
notice. **Stop** followed by **Reconnect** to the saved PC starts a new
connection, even if you stopped while paused. Windows shows "Connecting to
the phone…" and sends a Phone connected notice. The same applies to a new
link, a different or unidentified phone, a first connection after pausing
during setup, and connections after a failure or host restart. A later network
recovery in the same session still triggers Connection restored. Actual connection failures retain their
notifications. A phone that sends no reason gets the generic resuming text; a
Windows build older than the reason header ignores it.

## Persistent device status and phone settings

The header stays visible across all tabs. It lists
approved phones, counts currently connected streams (up to 4 simultaneous paired
phones), and shows the selected phone's Connecting, Connected, Reconnecting,
Paused, Interrupted or Offline state. Use the **Mute** and **Deafen** buttons
below **Device settings…** to toggle independent server-side microphone mute
(blocks that phone's mic from entering the virtual cable) and desktop-audio
deafen (sends silence to that phone) per device. On an active session, changes
dispatch asynchronously per phone so one slow phone never delays another; while
waiting for the host to confirm, the row shows a pending tag (`[Muting…]`,
`[Unmuting…]`, `[Deafening…]`, `[Undeafening…]`, or `[Updating…]`) and the
toggled button reads **Updating…**. Confirmed active states appear as `[Muted]`
and `[Deafened]` tags in the device list and persist in `desktop-v1.json` across
restarts. Offline or stopped toggles persist immediately. If the phone connects
before the host confirms an offline change, that button shows **Updating…**
until the host replies. If you quickly undo and reapply **Mute** or **Deafen**
as the phone reconnects, the button also waits for confirmation before showing
the saved state as active. If an active update fails, the host reports the
error and restores the controls it actually applied.

You can press the other button while an update is pending. A confirmed **Mute**
is saved even if **Deafen** is still updating when you stop the host. The same
applies when you press the buttons in the opposite order. If **Unmute** fails,
a queued **Deafen** keeps the microphone muted, including on the next connection.
The same rule applies to **Mute** after a failed **Undeafen**. Updated Android
and iPhone apps display **Muted by computer**, **Deafened by computer**, or
**Muted and deafened by computer** in the status card while active.

While the host is running, **Mute/Deafen not saved** means a change is in
effect in memory while MicDrop retries the save. This includes changes for
offline phones. Check free space and write access to the settings folder.
Wait for the warning to clear before quitting or installing an update. A new
process uses the last successful save. With the host stopped, a failed save
leaves the previous setting in place.

Pausing closes the transport; Paused is explicitly a last-reported state rather
than proof the phone is reachable. Settings controls and live statistics are
unavailable until it reconnects. Stale telemetry is never displayed as current.

Statistics are labeled compactly as **RTT**, **Jitter**, **Buffer** and an
estimated **Queue** (network RTT, RTP jitter, playback buffer, and output
queue). None measures physical speaker or microphone delay. Live
statistics continue while Windows file logging is off; the phone reports that
Windows is not recording them.

For **Mic only**, the second line shows **Desktop playback off**, **Muted on
phone** or **Waiting for input** in place of Buffer and Queue. Check the phone
if it reports a mute. **Unmute** on the computer clears only the computer's
own `[Muted]` setting. *(Added in v0.1.10; on older v0.1.8 builds, check
microphone status directly on your phone.)*

When you listen and send microphone audio together, select the phone in the
list. **Selected phone mic** shows **Muted on phone** or **Waiting for input**
under the host status while that report is fresh. Buffer and Queue remain
visible. A blank mic status does not confirm that sound is reaching your app.

With matching updated Windows and phone builds, connect the phone and select
its row, then choose **Device settings…** (double-clicking the row also opens
the editor). The Live, Audio and Advanced groups display the phone's current
saved preferences and available controls. To permit changes, enable
**Advanced → Allow computer to change phone settings** on Android or iPhone.
This is off by default. Only the phone can allow edits. With editing off,
the read-only view shows "Enable ‘Allow computer to change phone settings’ on
the phone to edit here." The value controls and **Apply setting** stay
disabled, and **Reload** stays available. This view updates when
the phone reports a change. If the phone reconnects while the editor is open,
choose **Reload** once its settings arrive. You can view them without
allowing changes. Turning the option off replaces any unsent draft
with the phone's values. After turning it back on, choose **Reload** to edit.

While changes are allowed, the status line reads "Only this setting is sent;
mic consent and phone permissions stay on the phone." Select a setting, edit
its value and choose **Apply setting**. Wait for the phone's confirmation.
If you turn the option off just before the host receives an edit, it replies
"enable ‘Allow computer to change phone settings’ on the phone first".

The **Device settings…** button is enabled only while the connected phone has a
current settings snapshot; the editor itself says why a phone's settings are
unavailable. A phone that is not connected (paused, interrupted, reconnecting
or offline) shows "Available only while connected. Resume or reconnect it to
make changes." A connected phone whose
MicDrop predates phone settings exchange v1 (no `X-MicDrop-Phone-Control`
header on its offer) shows "Update MicDrop on the phone and reconnect to edit
settings from this computer."; such a phone keeps streaming. A connected,
supporting phone that has not sent a current snapshot yet, whose last
snapshot reached 15 seconds of age (even while heartbeats continue without
`phone_control`), or whose last edit timed out hides the fields, disables
editing and **Reload**, and shows "Waiting for the phone to share its
settings…".

Live controls adjust Android's media/voice volume, desktop-audio output, and mute
within an already authorized microphone session. If Android temporarily reports
a volume outside its range or cannot read it during a route change, only the
volume control is omitted. Select **Reload** when the phone reports an updated
range. Other settings and audio can continue during the gap.

Unmute is offered only after
the phone itself enabled capture in that session and while its microphone
permission is granted. Windows Unmute and **Play desktop audio** changes last
only for the current phone session; a Windows Mute is saved like the phone's
own Mute. The phone's media output is a live control in playback sessions and
in duplex with a built-in, wired or USB microphone: the phone switches at once
through its own verified route switch and saves the choice like a local one.
When an input switch changes that effect, the phone's settings revision
changes, so the editor reports "Settings changed or unconfirmed. Reload before
making another change." and needs **Reload** before
the next edit. Other audio/routing preferences, initial/recovery ordering and
Advanced timeouts are marked for the next connection. After saving, tap
**Stop** on the phone, then **Reconnect** for the saved computer. Use
**Connect** for a new link. The keep-microphone option edited from Windows
takes effect when you start that new session. Windows cannot grant phone
permissions, change pairing credentials, authorize microphone capture, or start a new microphone
session remotely. An iPhone advertises no volume, LE Audio stereo, or adaptive
jitter hold setting (31 of Android's 34); the editor lists only the settings the
phone advertises.

The phone validates every change. If a local edit or reconnect makes the Windows
editor stale, choose **Reload** before trying again; after an edit timeout, wait
for a fresh snapshot and choose **Reload** even if the revision is unchanged. Pending changes are bound to
that device and session, expire without confirmation, and are never queued for
an offline phone or replayed on a later connection. Settings snapshots are not
written to the connection logs. See [the protocol notes](PHONE_CONTROL_V1.md).

## Remote configuration

The existing imported remote configuration is immediately available. Importing
another private JSON configuration uses the same validation and DPAPI storage
as `windows-host remote import`, while the host is stopped. Enable **remote
connections**, save, then start. Importing a file alone does not enable remote
access. Forgetting it keeps device pairings and requires disabling the remote
checkbox for LAN-only use.

The ready status distinguishes a configured remote route from proven reachability.
The desktop app retains the existing LAN/rendezvous and ICE policies; it does not
modify the VPS, bypass TLS or distribute relay credentials in preferences/logs.

## Automatic updates

**Options → Check for updates automatically** is enabled by default (disable and save with the host stopped to opt out). On startup and while it keeps running, at most once every 24 hours, MicDrop performs a plain HTTPS GET request to GitHub Releases (`release-manifest.json`) with no cookies, account tokens, or device identifiers. Manual checks via **Options → Check for updates** bypass the 24-hour cache.

When a newer stable release is available, MicDrop shows a dismissible banner at the top of the window and sends a single tray notification per version (when notifications are enabled). Active audio sessions are never interrupted:

- **Installed, Authenticode-signed Windows copies** (installed via `MicDrop-<version>-windows-x64-setup.exe` with `unins000.exe` and `payload-manifest.json` alongside `MicDrop.exe`): clicking **Install update** refuses if a phone session is active, prompts for confirmation, stops the host (and starts it again if the installer does not start), downloads the new installer into `%LOCALAPPDATA%\MicDrop\updates\`, opens it with a read-only lock held through launch, re-verifies its exact byte size and SHA-256 hash against `release-manifest.json`, verifies its Windows Authenticode trust chain with online revocation checking directly against that open handle and matching publisher certificate subject against the running `MicDrop.exe`, then launches the verified installer to upgrade in place while preserving settings and pairings. If the update interrupts a running host, setup's last page offers **Start MicDrop and its host again**, which brings the new version back in the notification area with the host running. That is the host **Install update** stopped, unless you have stopped it or changed its settings in the meantime, or a host you started while the update downloaded. Otherwise the last page offers **Start MicDrop**, which opens the window with the host stopped.
- **Portable ZIP or unsigned local builds**: clicking **Download update** opens the verified GitHub Releases page for that tag in the default browser.

If **Install update** stops your host, **Stop host** changes to **Stay off**
(**Alt+T**). Choose it to keep the host off if the update fails or you close
setup without installing. The download continues. Setup chooses its restart
option when it launches. If setup is already opening, clear **Start MicDrop
and its host again** on the last page if offered.

Otherwise, if the installer does not start or you close setup without installing,
MicDrop reports the problem and restarts the host unless you have started it
yourself or changed its settings in the meantime.

Check timestamps are stored in `%LOCALAPPDATA%\MicDrop\update-check.json`.

## Windows notifications

Enabled by default, with a saved checkbox in Options. Notifications are sent
for actual media-peer connection, pairing approval requests, successful recovery,
unexpected session termination, host startup/runtime failure, and newly
discovered desktop updates (once per version). Connecting alone
is not a success. Repeated status polls and intermediate recovery failures do not
produce repeated notices; each interrupted episode can produce one restoration
notice. Intentional phone Stop, host Stop, revocation and Exit are quiet.
If a connection changes again before MicDrop sends a connection or recovery
notice, only the latest success for a still-connected session is sent.
Failure warnings remain available even if the host stops unexpectedly.

Session notifications may include the saved paired phone's label, while pending
approval notices omit unverified phone names; notifications never contain
pairing links, tokens or fingerprints. Clicking a notice opens MicDrop; a pending approval opens Phones.
They use the Windows notification area, so Windows notification/quiet-time policy
controls visibility. They do not grant approval, start capture, or promise a
persistent Notification Center history. The icon is restored after Explorer
restarts. Failed tray creation keeps the window accessible.

## Focused checks

Use matching Windows and Android builds. In addition to the table, check quiet
pause/resume versus an explicit new connection, stale settings rejection after
local edits/reconnect, and live statistics with logging disabled. Record actual
hardware and source revision; earlier acceptance is in the validation records.

| Check | Expected result |
| --- | --- |
| Launch and saved paired connection | Select actual adapter/capture/cable once; start without PowerShell; existing phone connects and a single connected notice appears |
| One playback/duplex session | Audio and optional microphone return work through the chosen endpoints; Stop host stops both; restarting permits a fresh connection |
| Pairing and management | One pairing QR/manual link, request-ID confirmation, reject/expired approval cannot authorize; remove a phone requires confirmation and ends its active session |
| Window/tray lifecycle | X hides, tray opens; second launch opens the first; Exit ends the host; no late callback or automatic restart after Stop |
| Preferences and startup | Close/reopen retains choices and pairings; opt in/out of sign-in startup; absent explicit device/adapter shows an error, not a substitute |
| Notifications | One connected notice; one recovery notice if a naturally occurring handoff recovers; unexpected failure alerts; deliberate Stop/Exit quiet; disabling notices is respected |
| Resume text | Play, a returned audio focus and a microphone input switch on the same phone show the resuming, interruption-ended and reconnecting texts above without a second connected notice. **Stop** followed by **Reconnect** to the saved PC notifies once. |
| Presentation | Gold/slate appearance, keyboard navigation, monitor scaling, high contrast and readable QR on the actual Windows desktop |

Automated contracts cover settings preservation, missing/ambiguous adapter and
endpoint handling, default-capture feedback rejection, ownership through cleanup,
stale callbacks/approval expiry and notification transitions. Windows-native
checks create an isolated fake-backend window, exercise real controls/Stop/Exit,
check ABI layouts, and render previews without capturing the user's desktop or
using real phone credentials. They cannot establish audible routing, visible
Windows notifications, or real monitor/accessibility behavior.

## Build

Use the existing Windows Go/MinGW/MSVC setup and build the pinned WebRTC DLL as
in [DEVELOPMENT.md](DEVELOPMENT.md). From the repository root:

```powershell
Push-Location apps/windows-host/resources
try {
    windres desktop.rc -O coff -o ../desktop_windows_amd64.syso
    if ($LASTEXITCODE -ne 0) { throw 'Manifest compilation failed.' }
} finally { Pop-Location }

go build -trimpath -o build/host/ ./apps/windows-host
if ($LASTEXITCODE -ne 0) { throw 'CLI build failed.' }
go build -trimpath -ldflags="-H=windowsgui" -o build/host/MicDrop.exe ./apps/windows-host
if ($LASTEXITCODE -ne 0) { throw 'Desktop build failed.' }
```

The internal `windows-x64-harness` artifact includes both executables for CI
and developer diagnostics. The CLI also accepts `windows-host.exe desktop`.
Tester packages contain only the desktop executable and media DLL, plus notices
and current guides. See [installer packaging](WINDOWS_INSTALLER.md),
[Windows security detections](WINDOWS_SECURITY.md), and
[releasing](RELEASING.md). Official `main` and release builds are
Authenticode-signed via Azure Artifact Signing, and first-party licensing is MPL-2.0.
