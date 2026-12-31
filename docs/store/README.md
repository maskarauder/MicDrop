# MicDrop store listings for shared listening

These descriptions apply to builds with the [offline setup guides](../../apps/shared/setup/micdrop-setup.json)
introduced in [0.1.8](../releases/0.1.8.md) (seven guide choices, including
separate Rioplatense Spanish) and expanded to all 39 languages in
[0.1.10](../releases/0.1.10.md) (supporting all 38 listings below plus the
Argentina custom listing).
The phone controls are in English. Each translation explains where to find
the guide and uses the control names a customer will see.

| Copy | App Store Connect | Play Console |
| --- | --- | --- |
| [English](en-US.md) | English (US) | en-US |
| [Español de España](es-ES.md) | Spanish (Spain) | es-ES |
| [Español de México](es-MX.md) | Spanish (Mexico) | es-419 (Latin America) |
| [Português do Brasil](pt-BR.md) | Portuguese (Brazil) | pt-BR |
| [Deutsch](de-DE.md) | German | de-DE |
| [日本語](ja-JP.md) | Japanese | ja-JP |

**Argentina** has a [separate Rioplatense Spanish listing and quick start](argentina/README.md).
Use its three Play fields only in a country-specific custom listing and its
Apple promotional text only on a custom product page linked from the campaign.
These four fields deliberately stay out of the default metadata exports.
Do not replace the general `es-419` or `es-MX` text with this variant.

## Chinese, Hindi, Bangla, Tamil, Telugu and Korean

| Listing language | App Store Connect | Play Console |
| --- | --- | --- |
| [简体中文](zh-CN.md) | zh-Hans | zh-CN |
| [繁體中文](zh-TW.md) | zh-Hant | zh-TW |
| [繁體中文（香港）](zh-HK.md) | Shared zh-Hant, use the preceding row | zh-HK |
| [हिन्दी](hi-IN.md) | hi | hi-IN |
| [বাংলা](bn-BD.md) | bn-BD | bn-BD |
| [தமிழ்](ta-IN.md) | ta-IN | ta-IN |
| [తెలుగు](te-IN.md) | te-IN | te-IN |
| [한국어](ko-KR.md) | ko | ko-KR |

Use [Apple's locale codes](https://developer.apple.com/documentation/appstoreconnectapi/managing-metadata-in-your-app-by-using-locale-shortcodes)
and [Play's translation options](https://support.google.com/googleplay/android-developer/answer/9844778?hl=en).
A language code selects copy. It does not enable distribution in any country.

- **Chinese.** Prefer Simplified Chinese for readers who select it, including in
  Singapore. Apple shares Traditional Chinese across Hong Kong, Macao and
  Taiwan. Use the general Traditional Chinese text there. Play has a distinct
  Hong Kong slot for the Cantonese wording. An Apple-only export rejects
  `zh-HK` before creating files. A combined export includes those three Play
  fields and leaves Apple's shared text alone.
- **India.** English can remain the default. Add Hindi, Bangla, Tamil or
  Telugu for readers using that language. Both stores use `bn-BD` for
  Bangla. The app also recognizes `bn-IN`. Do not use a country setting to
  infer a reader's language.
- **Korea.** The same Korean copy goes to `ko` on Apple and `ko-KR` on Play.

Run the following after checking the guide names and controls on the target
build. The combined export contains 35 Apple files and 24 Play files. The
second command prepares just eight Play descriptions for a separate test.

```sh
python tools/store_listings.py build/asia zh-CN zh-TW zh-HK hi-IN bn-BD ta-IN te-IN ko-KR
python tools/store_listings.py build/asia-play zh-CN zh-TW zh-HK hi-IN bn-BD ta-IN te-IN ko-KR --store play --descriptions-only
```

The new descriptions use a concrete example of listening while away from the
desk. Keep the distinction between audio, screen control and off-network use
with a [self-hosted service](../REMOTE_ACCESS.md). Check line wrapping on a
small phone and with large text, especially for the Indian scripts.

## French, Italian, Dutch, Polish, Russian, Turkish, Vietnamese and Indonesian

Use these eight listings only with a build that includes the matching guide
in both the listening and microphone sections. The app controls remain in
English. These are AI translations. Check the wording and line breaks on a
phone with a fluent reader before publishing.

| Listing language | App Store Connect | Play Console |
| --- | --- | --- |
| [Français](fr-FR.md) | fr-FR | fr-FR |
| [Italiano](it-IT.md) | it | it-IT |
| [Nederlands](nl-NL.md) | nl-NL | nl-NL |
| [Polski](pl-PL.md) | pl | pl-PL |
| [Русский](ru-RU.md) | ru | ru-RU |
| [Türkçe](tr-TR.md) | tr | tr-TR |
| [Tiếng Việt](vi-VN.md) | vi | vi |
| [Bahasa Indonesia](id-ID.md) | id | id |

The exporter takes the file stem as input. For instance, `id-ID` produces
`apple/id` and `play/id`. To test descriptions first, the second command
writes eight Play files without changing any other fields. The first command
prepares 40 Apple files and 24 Play files.

```sh
python tools/store_listings.py build/europe-sea fr-FR it-IT nl-NL pl-PL ru-RU tr-TR vi-VN id-ID
python tools/store_listings.py build/europe-sea-play fr-FR it-IT nl-NL pl-PL ru-RU tr-TR vi-VN id-ID --store play --descriptions-only
```

## Portuguese for Portugal, Ukrainian, Thai, Malay, Marathi, Gujarati, Kannada and Malayalam

These AI translations include a listening example, microphone requirements
and pairing instructions with the English button names. Confirm the wording
with a fluent reader. Check both help topics on a small phone with large text
before publishing. In particular, check line breaks in Thai and the rendering
of consonant clusters in the Indian scripts.

| Listing language | App Store Connect | Play Console |
| --- | --- | --- |
| [Português (Portugal)](pt-PT.md) | pt-PT | pt-PT |
| [Українська](uk-UA.md) | uk | uk |
| [ไทย](th-TH.md) | th | th |
| [Bahasa Melayu](ms-MY.md) | ms | ms-MY |
| [मराठी](mr-IN.md) | mr-IN | mr-IN |
| [ગુજરાતી](gu-IN.md) | gu-IN | gu |
| [ಕನ್ನಡ](kn-IN.md) | kn-IN | kn-IN |
| [മലയാളം](ml-IN.md) | ml-IN | ml-IN |

Keep the Brazilian and European Portuguese listings separate. In the apps,
`pt-PT` selects the Portugal guide. The existing `pt` and `pt-BR` choices
still open the Brazilian guide. For Gujarati, pass `gu-IN` to the exporter
to get `apple/gu-IN` and `play/gu`. For Malay, `ms-MY` produces `apple/ms`
and `play/ms-MY`.

The first command exports 40 Apple fields and 24 Play fields. The second
writes just the eight Play descriptions for a separate test. Neither command
uploads anything.

```sh
python tools/store_listings.py build/more-guides pt-PT uk-UA th-TH ms-MY mr-IN gu-IN kn-IN ml-IN
python tools/store_listings.py build/more-guides-play pt-PT uk-UA th-TH ms-MY mr-IN gu-IN kn-IN ml-IN --store play --descriptions-only
```

## Arabic, Hebrew, Romanian, Czech, Greek, Hungarian, Swedish and Danish

Use the file stem as the input for each language. The exporter writes the
codes used by [App Store Connect](https://developer.apple.com/documentation/appstoreconnectapi/managing-metadata-in-your-app-by-using-locale-shortcodes)
and [Google Play](https://support.google.com/googleplay/android-developer/answer/9844778?hl=en).

| Listing language | App Store Connect | Play Console |
| --- | --- | --- |
| [العربية](ar-SA.md) | ar-SA | ar |
| [עברית](he-IL.md) | he | iw-IL |
| [Română](ro-RO.md) | ro | ro |
| [Čeština](cs-CZ.md) | cs | cs-CZ |
| [Ελληνικά](el-GR.md) | el | el-GR |
| [Magyar](hu-HU.md) | hu | hu-HU |
| [Svenska](sv-SE.md) | sv | sv-SE |
| [Dansk](da-DK.md) | da | da-DK |

Hebrew uses `he` in the phone guide and on Apple, and `iw-IL` on Play.
For Arabic and Hebrew, preview the description on a narrow screen and
try both help sections in the corresponding build. Read the English button
names and menu paths from left to right within each right-to-left paragraph.
Switch back to English in the guide and check both sections again.
When editing the drafts, use ordinary line breaks in descriptions. The
exporter rejects hidden line separators, control characters and explicit
direction overrides that can reverse a label such as `Scan pairing QR`.
It preserves joining characters used in Kannada and Malayalam.

To review the eight descriptions on each store, export just those fields
first. Omit `--descriptions-only` and pick a fresh directory for all 64 fields.

```sh
python tools/store_listings.py build/guide-previews ar-SA he-IL ro-RO cs-CZ el-GR hu-HU sv-SE da-DK --descriptions-only
```

## Use the copy

1. Check the selected language in [Apple’s localization table](https://developer.apple.com/help/app-store-connect/reference/app-information/app-store-localizations/)
   or [Play Console](https://support.google.com/googleplay/android-developer/answer/9867158?hl=en).
   Compare the current regional listing before replacing anything. The
   [Mexican](https://apps.apple.com/mx/app/micdrop-audio/id6834570593) and
   [Brazilian](https://apps.apple.com/br/app/micdrop-audio/id6834570593)
   iPhone pages already have local copy. Check control names against the
   release candidate and preserve region-specific vocabulary.
2. Save the original fields and screenshot order privately for rollback.
   Use the [publishing guide](../STORE_PUBLISHING.md) for account, review,
   privacy and build steps. Test one field at a time. Each code block
   contains plain text. The last block is the long description. The Hong Kong
   file is for Google Play only.
3. Keep the platform-specific OS limits in the listing settings. Check
   [Windows playback](../WINDOWS_DESKTOP.md), the [optional virtual cable](../VIRTUAL_AUDIO_CABLE.md)
   and the [experimental platforms](../ROADMAP.md) against the shipping build.
   Preserve the price and account model in the publishing guide. Keep exact
   prices out of the copy so the store can show local pricing.
4. Run `python -B -m unittest discover -s tools -p 'test_store_listings.py' -v`
   before submitting. It runs offline and uploads nothing. [Apple](https://developer.apple.com/help/app-store-connect/reference/app-information/platform-version-information/)
   counts **bytes** for keywords. [Google](https://support.google.com/googleplay/android-developer/answer/9859152?hl=en)
   sets the title, short and full description limits. Also review [Apple’s metadata rules](https://developer.apple.com/app-store/review/guidelines/#accurate-metadata)
   and [Google’s metadata policy](https://support.google.com/googleplay/android-developer/answer/9898842?hl=en).

## Update one store without replacing other fields

Check what a new customer can actually install in that country. A GitHub
release, internal Play upload or TestFlight build alone cannot confirm this.
In **Connection setup**, open the guide below **Scan pairing QR**. Select
the language named in the copy and confirm that the microphone guide changes
too. If a store is still distributing the earlier version, keep its current
description until the guide is available there.

When you have the candidate package, add `--package` to the export for
that store. Replace the example path with your local IPA for Apple or AAB
or APK for Play. The check runs offline before creating any output.

```sh
python tools/store_listings.py build/play-ko ko-KR --store play --package build/app-release.aab --descriptions-only
python tools/store_listings.py build/apple-ko ko-KR --store apple --package build/MicDrop.ipa --descriptions-only
```

The exporter checks that the package includes both help sections and the
expected language names for the selected descriptions. For example, an older
0.1.8 seven-guide build cannot pass the Korean check. The Latin American Spanish
description also mentions the Argentina option, so it needs both.

Both apps need the English guide to show the language picker when none
of the phone's preferred languages match. If one guide has a label for
sharing the Windows app link, every guide needs one. The check accepts
older packages with no such labels. Verify the sharing action on the
phone, the translation and the version the store is serving separately.
Without `--package`, you can still prepare drafts ahead of a release.

For a **new build**, run `python tools/check_setup_guides.py build/app-release.aab`
from the checkout that produced the package. Supply the actual APK, AAB or
IPA path. CI checks that the packaged help matches the source file byte for
byte and includes both topics, the English fallback and all required labels.
Restoring an older guide file can hide all help in a new build if it lacks
the Windows app sharing label. Use the listing exporter's `--package` check
for an older store build.

For example, to prepare only the German and Japanese long descriptions for
Google Play, run this from the repository root with a new output path.

```sh
python tools/store_listings.py build/play-help de-DE ja-JP --store play --descriptions-only
```

This writes `play/de-DE/full_description.txt` and
`play/ja-JP/full_description.txt`. For App Store Connect, use a different
output path and `--store apple`. The Japanese file there is
`apple/ja/description.txt`. Neither command exports titles, short descriptions,
subtitles, keywords, promotional text or release notes. Omit
`--descriptions-only` to prepare all listing fields for the selected store.

Keep the [Argentina campaign](argentina/README.md) separate. Its description
is for a custom Play listing targeting Argentina. Apple's custom page can
use the separate promotional text. Do not upload the Rioplatense description
as the default for all Spanish-speaking customers.

## Export only the translations you want to submit

Run this from the repository root to create 40 plain UTF-8 files for the
five earlier translated listings. The output path must be new. Remove locale codes
to export fewer translations. English stays out unless you include `en-US`.

```sh
python tools/store_listings.py build/listing-translations es-ES es-MX pt-BR de-DE ja-JP
```

Use the files directly for console entry or as inputs to the release team's
metadata workflow. The `apple` folder uses [deliver field names and locale codes](https://docs.fastlane.tools/actions/deliver/),
including `ja`. The `play` folder uses [supply field names](https://docs.fastlane.tools/actions/supply/)
and [Play listing locales](https://support.google.com/googleplay/android-developer/answer/9844778?hl=en),
including `ja-JP` and `es-419`. Check that the selected app ID is
`com.maskarauder.micdrop`. Preserve the existing support and privacy links,
release notes, screenshots, prices and binaries. The exporter does not
include those assets, sign in or submit anything.

## Which screenshot shows that the mic is optional?

Lead with **01** to show that the mic is off by default before pairing.
**02** shows a separate example with the microphone enabled. Check the
live order for each store, language and phone size. The numbers identify
scenes in the [Android](../../apps/android/app/src/androidTest/java/com/maskarauder/micdrop/PlayStoreScreenshotsTest.kt)
and [iPhone](../../apps/ios/MicDropAppTests/ScreenshotFixtureTests.swift) tests.

| Image | What to look for |
| --- | --- |
| 01 · Setup | **Ready**, **Listen · On** and **Mic · Off**. Both **Scan pairing QR** and **Find computer on Wi-Fi** fit on screen. |
| 02 · Connected | **Listen · On** and **Mic · On** demonstrate listening and talking together. |
| 03 · Microphone | Look for **Microphone selected for the next connection** above **Send microphone**. **Reconnect** is available and **Stop** is disabled. |
| 04 · Diagnostics | **Play click** tests local playback. Check the visible version and build ID against the release candidate. |

For a connected example of listening alone, start a new session with
**Play desktop audio** on and **Send microphone** off. Capture
**Connected**, **Listen · On** and **Mic · Off** together. Muting a
two-way session shows **Mic · Muted**.

In GitHub Actions captures, **Build** shows the first 12 characters of
the workflow commit. A pull request can show a temporary merge ID even
when the version matches. Unpack the release candidate’s
[screenshot artifacts](../STORE_PUBLISHING.md) under `build/`, each in a
folder named after the artifact.
From the repository root, run the checks for the sets you captured.
The [Android](../../tools/play_store_screenshots.py) and
[iPhone](../../tools/app_store_screenshots.py) tools verify PNGs offline.
Inspect each image for the controls above. Exclude any image with private
pairing details.

```sh
python -B tools/play_store_screenshots.py check build/android-play-screenshots
python -B tools/app_store_screenshots.py check build/ios-app-store-screenshots/iphone-6.3 --display-class iphone-6.3
python -B tools/app_store_screenshots.py check build/ios-app-store-screenshots/iphone-6.9 --display-class iphone-6.9
```

## Which change should we try first?

Start in the language with enough recent store visits to evaluate a difference.
Record the original listing, release version, dates, country, traffic source
and baseline before any change. For a new translation, do a staged rollout
and review local feedback. Do not pool new locales into a screenshot test.

- **Swap the middle two images.** If the live order is **01, 02, 03, 04**,
  test **01, 03, 02, 04** with the same four images. This shows the optional
  **Send microphone** setting before the example with **Mic · On**. Keep the
  release, price and text fixed. Refresh outdated screenshots separately.
  Compare conversion and watch for questions about whether listening
  requires microphone access.
- **Play text.** In a separate experiment compare the current short description
  with the translated short field. Keep the title, price, long description
  and images unchanged. Use the title suggestion only in a later release.
- **Apple text.** Review the localized name, subtitle and keywords at version
  submission. Use promotional text for the use case. Apple describes how
  [search and promotional text differ](https://developer.apple.com/app-store/product-page/).
  The [product page test](https://developer.apple.com/help/app-store-connect/create-product-page-optimization-tests/overview-of-product-page-optimization/)
  is for visual assets. An ordinary metadata edit has no randomized control.

Keep the same release and price during a test when possible. Follow the
console’s sample estimates and confidence guidance. Cover at least a full
week on [Play](https://play.google.com/console/about/store-listing-experiments/).
If traffic is too low to decide, keep the control and record the uncertainty.
Review paid units, refunds, proceeds and setup complaints alongside conversion.
A lift in downloads alone does not establish an increase in paid sales.
