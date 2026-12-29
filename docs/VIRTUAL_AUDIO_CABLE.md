# Desktop microphone return (virtual audio cable)

To use your phone as a microphone in a computer app, you need a separate
virtual audio cable or sink. MicDrop sends your voice into one end. Your
chat or recording app listens at the other. MicDrop doesn't install a
cable for you. You can listen to desktop audio without one.

## Platform setup

### Windows 11

If you're already listening on the phone, tap **Stop**. On the PC, click
**Stop host** if it's running. This disconnects all phones. Install a virtual
audio cable if needed, following its vendor's instructions and license.

With VB-CABLE, open **Audio** in MicDrop and click **Refresh devices**.

| Where to choose | What to select |
| --- | --- |
| MicDrop → **Desktop audio source** | For two-way audio, choose the speakers or headphones your PC app plays through. |
| MicDrop → **Phone microphone destination** | **CABLE Input** to send your voice into the cable. |
| Discord or OBS on the PC → microphone input | **CABLE Output** to receive your voice. |

If **Default Windows output** points to **CABLE Input**, switch the Windows
output back to your usual speakers or headphones. MicDrop requires different
devices for the desktop audio source and microphone destination to prevent
feedback. Keep Windows **Listen to this device** and audible input monitoring off
so your voice doesn't play back through the PC.

For a first connection, put both devices on the same home network and
choose its **LAN adapter** under **Connection**. Click **Save settings**,
then **Start host** in MicDrop.

#### Check your phone mic in Audacity without recording

Use one phone and close any call or streaming apps first. This check sends
your voice to the PC. You can watch the level without saving a recording
or hearing yourself through the speakers.

1. Follow the [Windows setup](#windows-11) above. In Audacity, open
   **Audio setup**. Set **Recording device** to **CABLE Output** and
   **Playback device** to your headphones. A loopback input would measure
   desktop sound. If the cable is missing, try **Rescan audio devices**.
2. Show the meter for your version. Leave **Record** off.
   - [Audacity 4.0](https://www.audacityteam.org/manual/getting-started/connect-your-microphone/).
     Click the microphone in the toolbar. Check **Show mic metering when
     not recording** and leave **Turn on input monitoring** unchecked.
     Leave the level slider alone. It changes the system input level.
   - [Audacity 3.7](https://manual.audacityteam.org/man/audio_setup_toolbar.html).
     Under **Transport → Transport Options**, leave
     [Enable audible input monitoring](https://manual.audacityteam.org/man/transport_menu_transport_options.html)
     unchecked. Right-click the [recording meter](https://manual.audacityteam.org/man/meter_toolbar.html)
     and select **Enable Silent Monitoring**.
3. [Connect the phone](#connecting-from-the-phone) with **Send microphone**
   on and **Play desktop audio** off. Say a few words as you tap **Mute**
   and **Unmute** on the phone. The moving bars should fall and return.
   Tap **Stop** on the phone and check that the bars fall again. The peak
   marker can stay put. Restore your previous meter and device settings.

If the bars still follow your voice after **Stop**, check that Audacity
isn't using the PC mic. If they never move, check whether the computer
has muted that phone and confirm MicDrop sends to **CABLE Input**.

### Linux (PipeWire / PulseAudio)

1. Create a dedicated user-space null sink and remapped virtual microphone
   source (no root privileges or kernel module required):
   ```sh
   pactl load-module module-null-sink sink_name=MicDropCable rate=48000 channels=2 \
     sink_properties=device.description=MicDrop_Cable
   pactl load-module module-remap-source source_name=MicDropVirtualMic \
     master=MicDropCable.monitor source_properties=device.description=MicDrop_Virtual_Mic
   ```
2. With the MicDrop host stopped, click **Refresh devices**, select
   **MicDrop\_Cable** under *Phone microphone destination*, save, and
   start the host.
3. Select **MicDrop\_Virtual\_Mic** as the microphone input inside your voice or
   recording application. See [Linux desktop](LINUX_DESKTOP.md#virtual-microphone-setup-pipewire--pulseaudio)
   and [platform audio](PLATFORM_AUDIO.md#linux-host) for Linux audio details
   (note that `pactl load-module` commands apply to the current desktop session
   unless added to your PipeWire/PulseAudio user configuration).

### macOS 14.2+ (Apple Silicon)

1. Install a user-space CoreAudio HAL virtual cable (such as BlackHole 2ch)
   following its project instructions and license terms.
2. With `MicDrop.app` stopped, click **Refresh devices**, select **BlackHole 2ch**
   under *Phone microphone destination*, save, and start the host. Keep
   your normal headphones or speakers—not BlackHole—selected as your macOS
   system output so phone mic audio is not mixed back into desktop playback.
3. Select **BlackHole 2ch** as the microphone input inside your voice or
   recording application. See [macOS desktop](MACOS_DESKTOP.md) and
   [platform audio](PLATFORM_AUDIO.md#macos-host).

## Connecting from the phone

1. If you're listening without a microphone, tap **Stop** first. On Android
   or iPhone, choose your microphone and turn on **Send microphone**.
   Leave **Play desktop audio** on to listen and talk, or turn it off to
   send only your voice.
2. Tap **Reconnect** for a saved computer. For a new phone, choose
   **Phones → Pair a phone** on the computer, scan the private QR code
   in MicDrop and tap **Connect**. Click **Approve** on the computer only
   if the request IDs match. If the phone saves the pairing but stays idle,
   tap **Reconnect**. Allow microphone access when prompted. If you're
   also listening, wear headphones to reduce echo.
3. Test privately with one phone before joining a call or going live.
   Speak and check the microphone meter in your PC app. Mute the phone's
   microphone, unmute it, then tap **Stop**. Your voice should drop out,
   return, then drop out again. [Other unmuted phones](SHARE_PC_AUDIO.md#can-both-phones-be-microphones-too)
   can still be heard in the same mix.

Keep the desktop host and phone app on matching builds. If the selected cable
is missing or disabled, MicDrop won't send your voice to the desktop speakers
as a fallback. The cable and receiving app both add processing time. Network
statistics alone can't tell you how long it takes your voice to reach the app.

Developers can test a render endpoint independently with `windows-host.exe` or
`micdrop-host` (`bridge-devices` and `bridge-check --render-device <id> --duration 10s`),
which sends a quiet synthetic test signal through the selected cable endpoint
without activating phone capture.
