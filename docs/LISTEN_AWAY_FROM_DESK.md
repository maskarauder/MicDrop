# How to hear Windows 11 audio on your phone away from your desk

[Español (Argentina)](es-AR/ESCUCHAR_LA_COMPU.md)

Want to keep listening to a tutorial while you make coffee, or hear when a video
finishes exporting? [MicDrop](https://maskarauder.com/micdrop/) plays the sound
from a Windows output on your iPhone or Android phone. You can lock the phone
and listen through your headphones. Keep the PC awake and the host running.

**Already paired at home?** Turn on **Play desktop audio**, leave **Send microphone**
off and tap **Reconnect**. Try a short export before you leave the room.
If the editor only shows a banner or changes a progress bar, there is no sound
to stream. MicDrop doesn't monitor jobs or send completion notifications.

## Set up listening on your home network

1. Get the [free Windows 11 x64 host](https://github.com/maskarauder/MicDrop/releases/latest)
   and MicDrop for [iPhone with iOS 17+](https://apps.apple.com/us/app/micdrop-audio/id6834570593)
   or [Android 12+ on arm64](https://play.google.com/store/apps/details?id=com.maskarauder.micdrop).
   The store apps are one-time purchases. [Developer builds](../README.md#download--quick-start)
   are free. No microphone permission or virtual audio cable is needed to listen.
2. Put both devices on the same home network. The PC can use Ethernet.
   Play something on the PC. In MicDrop, set **Audio → Desktop audio source**
   to the output you hear. In **Connection**, choose your home **LAN adapter**,
   click **Save settings**, then **Start host**. For a firewall prompt, see
   [Windows setup](WINDOWS_DESKTOP.md#start-without-a-console).
3. On the phone, turn on **Audio output → Play desktop audio** and leave
   **Microphone → Send microphone** off. Allow local network access on iPhone.
   On the PC, choose **Phones → Pair a phone**. On the phone, tap
   **Connection setup → Scan pairing QR**, scan the private code and tap **Connect**.
   Click **Approve** on the PC only if the request IDs match. If the pairing
   is saved and the phone is idle, tap **Reconnect**.
4. Start with the phone volume low. Play the [stereo test](https://maskarauder.com/tools/stereo-test/)
   in the **PC browser**, then try the actual app with the phone locked.
   Tap **Stop** when you're done. Your pairing stays saved.

Other sounds on the same PC output can reach [everyone listening](SHARE_PC_AUDIO.md).
Connecting a phone leaves the PC speakers playing. To
[keep the room quiet](SHARE_PC_AUDIO.md#how-do-i-keep-the-pc-speakers-quiet),
try the speakers' own volume knob or route the app to a spare PC headset.
Test the actual tutorial or export alert before you walk away.

## I hear the test but miss the alert

**Using Adobe Media Encoder?** In [Edit → Preferences → General](https://helpx.adobe.com/media-encoder/desktop/encoding-quick-start-and-basics/preferences.html),
enable **Play chime when finished encoding**. Try a queue with one short clip.
Listen for the chime on the PC first, then repeat with the phone locked.
Adobe plays [a different alert for errors](https://helpx.adobe.com/media-encoder/desktop/encoding-and-exporting/encode-export-video-audio.html).
A call or a Wi-Fi drop can hide a brief sound. Check the job status on the PC.

Check that the app plays a sound for this event and isn't muted in the
[Windows volume mixer](https://support.microsoft.com/en-us/windows/hardware/audio/fix-app-audio-not-working-while-system-sounds-work-in-windows).
A browser on the speakers and an editor on a USB headset use different
[Windows outputs](https://learn.microsoft.com/en-us/windows/win32/coreaudio/loopback-recording).
To change what MicDrop captures, click **Stop host**. This disconnects everyone.
Click **Audio → Refresh devices** and wait for the list to update. Under
**Desktop audio source**, select the output your app uses. Click **Save settings**,
then **Start host**. Tap **Reconnect** on each paired phone.

If the phone says **Deafened by computer**, select that phone on the PC and
choose **Undeafen** to restore its sound. Otherwise,
[check the playback route](https://maskarauder.com/guides/micdrop-no-sound/).
If Android goes quiet only when locked, check
[background battery settings](BETA_TESTING.md#background-battery-and-permission-settings).

## Can I use this with a remote desktop app?

Use your remote desktop app to see and control the PC. If you already hear
the sound you want there, you may only need that app. To keep listening
through MicDrop after you close the remote view, try this while you're
still near the PC.

1. Start a video on the PC and check that you hear it in MicDrop.
2. If you're using Microsoft's **Windows App** on iPhone or Android, press and
   hold the saved PC. Choose **Edit → Device & audio redirection → Sound →
   Play on Remote PC** in the
   [remote PC settings](https://learn.microsoft.com/en-us/windows-app/device-audio-folder-redirection-teams).
   Sound can still play in the room.
3. Connect to the remote PC, then disconnect without signing out. Listen
   during both steps. Windows can [change the audio output for a remote session](https://learn.microsoft.com/en-us/windows/win32/coreaudio/loopback-recording).
   If sound drops out, check that the video is playing on the output MicDrop
   uses. With **Default Windows output**, tap **Stop** and **Reconnect** in
   MicDrop on the phone to pick up the current default.

To use MicDrop on cellular, follow the separate setup below, even if your
remote desktop app already works away from home.

## What if I'm away from home?

For a phone on cellular or another network, set up the
[self-hosted connection service](REMOTE_ACCESS.md#self-hosted-service-setup)
and [pair using a remote invitation](REMOTE_ACCESS.md#connect-the-apps) before
leaving. You need a TURN relay if a direct audio connection fails or you
choose relay-only mode. Hosting and data charges may apply. Test on your
second network while you still have access to the PC. Cellular handoffs on
iPhone still need [more device testing](REMOTE_ACCESS.md).
