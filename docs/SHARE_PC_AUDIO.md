# How to share PC audio with two, three or four phones over Wi-Fi

**English** · [Español (Argentina)](es-AR/COMPARTIR_AUDIO.md)

Two people want to hear the same PC through their own headphones. One has an
iPhone, the other has an Android phone. Connect each headset to its owner's phone
and use [MicDrop](https://maskarauder.com/micdrop/) to stream the same Windows 11
audio to both. You can have up to **four active phones** on one paired desktop
host. Each listener controls their own phone volume.

This works best with headphones. The phones buffer audio independently, so
speakers in the same room may sound like an echo. MicDrop does not synchronize
the speakers or silence your PC's speakers. Here's
[how to keep the room quiet](#how-do-i-keep-the-pc-speakers-quiet).

## What do I need?

- A Windows 11 x64 PC with the [free MicDrop desktop app](https://github.com/maskarauder/MicDrop/releases/latest).
  Choose the Windows setup installer or extract the entire portable ZIP.
- MicDrop on each phone. The [Android app on Google Play](https://play.google.com/store/apps/details?id=com.maskarauder.micdrop)
  needs Android 12+ on arm64. The [iPhone app on the App Store](https://apps.apple.com/us/app/micdrop-audio/id6834570593)
  needs iOS 17+. The stores sell one-time downloads with updates. Free
  [developer builds and installation instructions](../README.md#download--quick-start)
  are also available.
- One local network. The PC can use Ethernet while the phones use Wi-Fi.
  Avoid guest networks that keep devices apart. There is no MicDrop account
  to create, and listening requires no virtual audio cable or microphone access.

## Do I need to buy it for each phone?

It depends on the store and account. Install MicDrop and pair each phone
separately. The free PC app handles up to **four phones at once**.

- **Two iPhones or two Android phones?** Use the account that bought MicDrop to
  [download it again on another compatible iPhone](https://support.apple.com/en-us/102417)
  or [reinstall it on another compatible Android phone](https://support.google.com/googleplay/answer/113410?hl=en)
  without paying again.
- **An iPhone and an Android phone?** They can listen together. App Store
  and Google Play purchases are separate. Buying in one store does not
  unlock the other store's download.
- **Different accounts in one family?** Before buying again, check your
  shared purchases. MicDrop supports [Apple Family Sharing with Purchase Sharing enabled](https://support.apple.com/en-us/108774).
  On Android, look for the
  [Family Library](https://support.google.com/googleplay/answer/7007852?hl=en)
  icon on the Google Play listing. Availability varies by country.

## Get sound on the first phone

1. Open MicDrop on the PC. In **Audio**, choose the Windows output playing
   your audio. Leave the phone microphone destination disabled.
2. In **Connection**, choose the adapter and address for your home network.
   Save and select **Start host**. See the [Windows setup guide](WINDOWS_DESKTOP.md)
   for the first-run firewall prompt.
3. On the phone, leave **Audio output → Play desktop audio** on and
   **Microphone → Send microphone** off. On iPhone, allow local network access.
4. On the PC, open **Phones → Pair a phone**. On the phone, tap
   **Connection setup → Scan pairing QR** and scan the private code,
   or paste the private pairing link. Tap **Connect** and keep
   MicDrop open. Compare the request IDs on both screens and approve on the
   PC only if they match. If **Paired computer** shows this PC but the phone
   stays idle, tap **Reconnect**.
5. Start with the phone volume low. Play the
   [left and right stereo test](https://maskarauder.com/tools/stereo-test/)
   in the **PC browser**. Check both sides of the headphones connected to
   the phone. A test on the phone itself would skip the PC audio path.

## Add another phone without disconnecting the first

Leave the first phone playing. Repeat steps 3–5 for each unpaired phone.
Each needs its own QR code and approval. Keep codes and links private
even after use.

Check the active count on the PC. Select the second phone and choose
**Deafen**. Its audio should go quiet while the first phone keeps playing.
Undo **Deafen** and listen again. Repeat for a third or fourth phone.
Next time, use **Reconnect** on each saved phone.

| What you want | Which control to use |
| --- | --- |
| Change one listener's volume | Adjust that phone's media volume. |
| Silence PC audio for one phone | Select that phone on the PC and use **Deafen**. |
| Keep one phone's voice out of the PC mix | Use **Mute** for that phone on the PC. To stop sending from the phone, turn off **Send microphone** there. |
| Free a spot for another listener | Tap **Stop** on a connected phone. Its pairing stays saved. |
| End someone's access | Verify the device under **Phones** and choose **Remove phone**. This also closes any open invitation. |

## How do I keep the PC speakers quiet?

If your speakers have their own volume knob, turn it down while leaving
Windows and the player unmuted. Check that you can still hear the movie on
each phone. **Deafen** silences a phone, so it won't help here.

If your PC has built-in speakers, plug a spare USB headset into the **PC**.
Keep the headphones you're listening through connected to the phones.

1. Play a short clip at low volume. In Windows 11, open **Settings → System →
   Sound → Volume mixer**. Under **Apps**, note the player's current
   [output device](https://support.microsoft.com/en-us/windows/hardware/audio/fix-app-audio-not-working-while-system-sounds-work-in-windows)
   and switch it to the USB headset.
2. In MicDrop on the PC, choose **Stop host** if it's running. This
   disconnects everyone. Click **Audio → Refresh devices** and wait for the
   list to update. Under **Desktop audio source**, select the same headset.
   Click **Save settings**, then **Start host**. Tap **Reconnect** on each
   paired phone.
3. Try the movie itself. Listen in the room too. The PC headset still plays,
   and other apps on that [same output](https://learn.microsoft.com/en-us/windows/win32/coreaudio/loopback-recording)
   can reach every phone. A browser test on a different output won't tell
   you whether the movie works.

Pause the movie before unplugging the PC headset. Windows may switch back
to the speakers. Restore the player's previous output and the original
MicDrop source when you're done.

## Why can only one phone hear my PC?

- **Only one phone shows Connected.** If the other phone already has this PC
  saved, try **Reconnect** first. If it still won't connect, check the
  [local network checklist](https://maskarauder.com/guides/micdrop-connection-troubleshooting/).
  The Windows host can remember 16 phones, but only four can stream at once.
- **Both phones show Connected.** If one works, start on the silent phone.
  Check **Deafened by computer**, **Play desktop audio**, the selected output
  and media volume. Host mute and deafen settings can persist across restarts.
  If neither works, [check the PC audio source](https://maskarauder.com/guides/micdrop-no-sound/).
- **One listener hears the sound later.** Try wired headphones on both phones
  to isolate Bluetooth delay. [Compare the playback paths](https://maskarauder.com/guides/reduce-pc-to-phone-audio-latency/)
  before changing network settings.

## Can both phones be microphones too?

Yes. For voice chat or recording, first set up a
[virtual audio cable](VIRTUAL_AUDIO_CABLE.md) on the computer. On each
participating phone, stop playback, enable **Send microphone** and reconnect.
Use headphones to reduce feedback. The computer receives **one mix** of the
unmuted phones, so a recording app cannot recover individual tracks from that
input. Leave each listener's microphone off unless they want to speak.
