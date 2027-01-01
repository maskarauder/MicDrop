# Linux Desktop App (`micdrop-host desktop`)

`micdrop-host desktop` is the native Linux (`x86_64`, GTK3 on Wayland or X11) desktop host UI. It shares the same Go host controller, settings file schema (`desktop-v1.json`), pairing keystore, LAN discovery, remote rendezvous transport, and phone settings editor as the Windows desktop app (`MicDrop.exe`) and the macOS desktop app (`MicDrop.app`).

## Capabilities and Design

*(Older [v0.1.8 downloads](https://github.com/maskarauder/MicDrop/releases/tag/v0.1.8)
did not include the **Get phone app** tab or the **Selected phone mic** status
line described below; on v0.1.8, use the [phone store links](../README.md#download--quick-start)
and check microphone status on your phone.)*

- **Native GTK3 UI (`internal/desktop/gtk_linux_amd64.c`, `ui_linux_amd64.go`, `phone_settings_unix.go`):**
  - While the host is running, **Mute/Deafen not saved** means a change is in effect in memory while MicDrop retries the save. This includes changes for offline phones. Check free space and write access to the settings folder. Wait for the warning to clear before quitting or upgrading. With the host stopped, a failed save leaves the previous setting in place.
  - Persistent header with host state, Start/Stop controls, connected device summary (up to 4 simultaneous paired phones), live transport metrics (`RTT`, `Jitter`, `Buffer`, `Queue`), `Device settings…`, and independent per-device **Mute** / **Deafen** controls (dispatched asynchronously per phone; active transitions show pending tags such as `[Muting…]` / `[Deafening…]` / `[Updating…]` and **Updating…** on the toggled button until confirmed, then persist in `desktop-v1.json` as `[Muted]` / `[Deafened]`, while offline toggles persist immediately).
  - For **Mic only**, the phone's reported status replaces Buffer and Queue. If you see **Muted on phone**, check the phone. **Unmute** on the computer clears only its own `[Muted]` setting.
  - When you listen and send microphone audio together, select the phone in the list. **Selected phone mic** shows **Muted on phone** or **Waiting for input** under the host status while that report is fresh. Buffer and Queue remain visible.
  - **Audio:** Select `Default Linux output` or a specific PipeWire/PulseAudio sink (captured via its `.monitor` stream) for desktop playback capture, and select `Disabled — desktop playback only` or a user-space virtual sink (such as `MicDropCable`) for phone microphone return, plus an in-app `Audio setup…` guide.
  - **Connection:** Explicit private IPv4 LAN adapter picker, control port (`9844` default), opt-in remote connections toggle, `Import remote config…` (portal-aware `GtkFileChooserNative`), `Forget remote config`, and `Linux Firewall…` (`ufw` / `firewalld` port guidance).
  - **Phones:** Approved phone list (up to 16 paired phones, with clear guidance when the list is full before approving a new device) with revocation, private one-time QR code invitation (rendered with nearest-neighbor Cairo scaling), `Copy pairing link`, and request-ID verification (`Approve` / `Reject`).
  - **Options:** Opt-in per-user XDG login startup (`~/.config/autostart/micdrop.desktop` running `micdrop-host desktop --background`), freedesktop D-Bus desktop notifications (`org.freedesktop.Notifications`), connection log retention controls (with a **Log incomplete** footer warning beside **Open logs** if a session log could not finish cleanly), and default-on automatic update checks (once every 24 hours against GitHub Releases `release-manifest.json`, with a manual **Check for updates** button, dismissible top update banner opening the verified release page, and one-time notification per version).
  - **Get phone app**, when available, shows the Google Play and App Store links. Scan with your phone camera to see the one-time price in your store. These public codes cannot pair a phone.
  - **Phone Settings Editor:** Live/Audio/Advanced remote phone settings editing with revision locking and explicit `Reload` protection on concurrent phone-side changes.
- **Zero Hard GUI Dependencies on the Binary:**
  - `micdrop-host` loads GTK3, GDK3, Cairo, GIO, GObject, and GLib at runtime via `dlopen` (`-ldl` only). Headless Linux servers and containers can run every CLI subcommand (`stream`, `doctor`, `rtc-check`, `devices`, `capture`, etc.) without GTK3, Wayland, or X11 libraries installed.
- **Themed System Icons & Optional Tray Indicator:**
  - Uses standard freedesktop themed icons (`audio-input-microphone` and `audio-input-microphone-symbolic`). No custom generated icon artwork is bundled.
  - Automatically detects `libayatana-appindicator3.so.1` or `libappindicator3.so.1` **and** checks whether the desktop session actually provides a registered `org.kde.StatusNotifierWatcher` tray host:
    - **With AppIndicator and an active tray host:** Closing the window hides MicDrop to the panel tray (`Open MicDrop`, `Start host`, `Stop host`, `Quit MicDrop`), and `--background` starts hidden in the tray. If the tray host disappears while hidden, MicDrop automatically surfaces as a minimized window.
    - **Without an active tray host (including GNOME with the library installed but the indicator extension disabled):** Closing the window performs a clean host shutdown and exits rather than leaving an unreachable background process, and `--background` starts minimized in the window list/overview.
  - Respects Linux `HighContrast` / `HighContrastInverse` accessibility themes automatically, and follows your POSIX locale (`LC_ALL`, `LC_MESSAGES`, `LANGUAGE`, `LANG`) for **English**, **Spanish**, **German**, and **Japanese** (overrideable via `MICDROP_LANG=en|es|de|ja`; CLI output and session logs stay in English).
  - Tells screen readers which page is open: **Audio**, **Connection**, **Phones**, **Options** and **Get phone app** are toggle buttons, and the one for the open page is reported as pressed.
  - Launching a second desktop instance signals the active instance (`desktop.lock` + `SIGUSR1`) to raise and focus the existing window.
  - **Quit MicDrop** can skip a device check during Refresh or before the host starts. Draft settings stay unsaved and a pending request to enable startup is canceled. Quit still waits for pending remote configuration changes and for the host to finish stopping, including any device checks the host itself started.

## Files and State Locations

- **Desktop preferences, lock, update cache & logs:** `$XDG_CONFIG_HOME/MicDrop/desktop-v1.json` (defaults to `~/.config/MicDrop/desktop-v1.json`), `desktop.lock`, `update-check.json`, and `~/.config/MicDrop/logs/`.
- **Host identity, paired phones & remote config:** `~/.config/MicDrop/identity/` and `~/.config/MicDrop/keystore/` (mode `0700` directories, `0600` AES-256-GCM keystore envelope + `flock`).
- **Optional login autostart:** `~/.config/autostart/micdrop.desktop` (created only when `Start host when I sign in` is enabled; removed when unchecked).
- **Optional application menu launcher:** `~/.local/share/applications/micdrop.desktop` (installed explicitly via `./micdrop-host desktop --install-launcher` and removed via `./micdrop-host desktop --uninstall-launcher`).

## Launching and Desktop Menu Integration

If **Start host when I sign in** stays unchecked, your edits are still on
screen. Refresh the audio devices and choose separate outputs for desktop
audio and microphone return. Check the LAN adapter and, if enabled, the
imported remote config in **Connection**. Then try enabling startup again.

**Desktop and audio packages on Ubuntu and Debian**

- `libgtk-3-0t64` (Ubuntu 24.04+) or `libgtk-3-0` (Ubuntu 22.04 / Debian 12)
- `libpulse0` with an active PipeWire (`pipewire-pulse`) or PulseAudio session
- Optional panel tray indicator: `libayatana-appindicator3-1` (plus AppIndicator/KStatusNotifierItem support in your desktop shell)

```sh
./micdrop-host desktop
```

Keep this terminal open while listening. Closing it can stop the host.
When upgrading, choose **Quit** in the old copy first. Check the version in
the new window's title. Closing the window can leave the old copy in the tray.

**Missing `GLIBCXX` version at startup?** Update the C++ runtime through your
distribution's package manager (`libstdc++6` on Ubuntu and Debian). Prebuilt
Linux downloads (built on Ubuntu 24.04) require `GLIBCXX_3.4.31` from
`libstdc++.so.6` for both `micdrop-host` and `libmicdrop_rtc.so`. If your
distribution lacks that version,
[build both files locally](DEVELOPMENT.md#linux-and-macos-cli-host) from the
same source revision.

For a shell shortcut, you can link the executable as `MicDrop` or
`micdrop-desktop` to open the desktop UI by default. If `~/.local/bin`
is on your path, use `ln -s "$PWD/micdrop-host" ~/.local/bin/micdrop-desktop`.

**Add MicDrop to the application menu** if you want to start it without a
terminal. Run this once from the folder where you plan to keep the extracted
files. Run it again from the new location if you move them.

```sh
./micdrop-host desktop --install-launcher
```

**Remove the menu entry** when you no longer want it.

```sh
./micdrop-host desktop --uninstall-launcher
```

If two outputs would look the same in the default preview, **Audio** adds
numbers such as **Device 1 — USB Audio**.
The same numbers appear in both lists and in the default output preview.
Numbers can change when devices are added or removed. **Refresh devices**
keeps your selection by device ID. Check both lists before starting the host.

## Virtual Microphone Setup (PipeWire / PulseAudio)

Desktop playback capture works out of the box using any output sink's `.monitor` stream. To route your phone's microphone into desktop apps (Discord, Zoom, browsers, OBS) without feedback loops, create a dedicated user-space null sink and remapped virtual mic source:

```sh
pactl load-module module-null-sink sink_name=MicDropCable rate=48000 channels=2 \
  sink_properties=device.description=MicDrop_Cable
pactl load-module module-remap-source source_name=MicDropVirtualMic \
  master=MicDropCable.monitor source_properties=device.description=MicDrop_Virtual_Mic
```

Then click **Refresh devices** in MicDrop, select **MicDrop\_Cable** under *Phone microphone destination*, and choose **MicDrop\_Virtual\_Mic** as the microphone input inside your voice/chat app. See [platform audio](PLATFORM_AUDIO.md#linux-host) for Linux audio-backend details (note that `pactl load-module` entries are session-scoped until reloaded on login or configured in your PipeWire/PulseAudio user configuration).

## UI Preview

Rendered automatically by `xvfb-run go test ./internal/desktop` on `ubuntu-24.04` using synthetic test fixtures:

| Audio | Connection |
| --- | --- |
| ![MicDrop Linux Audio tab](images/linux-desktop/audio.png) | ![MicDrop Linux Connection tab](images/linux-desktop/connection.png) |

| Phones & QR Pairing | Options |
| --- | --- |
| ![MicDrop Linux Phones tab](images/linux-desktop/phones.png) | ![MicDrop Linux Options tab](images/linux-desktop/options.png) |

| Connected Phone Settings Editor |
| --- |
| ![MicDrop Linux Phone Settings editor](images/linux-desktop/device-settings.png) |
