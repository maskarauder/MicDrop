# Versioning and draft releases

This workflow assembles **unpublished draft releases** from the exact packages
that passed the main-branch build. It marks every draft as a prerelease,
including versions without a suffix. It never publishes a release or replaces
an existing asset. First-party source is licensed under
[MPL-2.0](LICENSING.md). Public delivery still requires accessible matching source
and notices, appropriate signing/distribution preparation, and documented
clean-system acceptance and security-review status.

## Shared version

Edit `internal/version/version.properties` and add matching notes at
`docs/releases/<version>.md`. Windows, Linux, macOS, the Windows installer,
Android and the draft package names read that same version; `MicDrop.app` uses
`tools/macos_app_bundle.py` and the iPhone build uses `tools/ios_version.py`.
Set the same version and build number as the local defaults in
`apps/ios/project.yml`; a tools test compares them.
Current metadata is `0.1.10` with Android version code `18`.

Use `MAJOR.MINOR.PATCH`, optionally followed by `-alpha.N`, `-beta.N` or `-rc.N`.
Each numeric Windows component is at most 65535. Prerelease numbers must be
positive and fit in an unsigned 64-bit integer. CI compares the version and
build number against the PR base or preceding main commit. Neither may decrease.
For a given numeric version, the desktop updater orders alpha before beta, then
rc, then the final release. Within each stage, `rc.10` follows `rc.9`, for
example. A larger mobile build number alone cannot make an older release
appear as an update on desktops.

Increase `android_version_code` whenever the version changes. A mobile rebuild
can increase just the build number. Ordinary development commits can keep both
values unchanged. After assembling a draft, use a new version and build number
for different source so each tag still identifies one build.

```sh
python tools/release_version.py
```

`windows-host.exe version` and `micdrop-host version` print the embedded
version, Android version code, source revision, modified-tree flag and platform
as JSON. Desktop window titles and session log headers also include the app
version. Android and iPhone display their version and source revision in
reports.

GitHub release drafts retain `com.maskarauder.micdrop.dev` on Android with the
existing stable Android development signing secret (`MICDROP_DEBUG_KEYSTORE_BASE64`)
so existing sideloaded development APK installations update in place without
losing pairings or settings (while `Build and audio contracts` separately
builds, 16 KB-verifies, and signs the production Google Play `app-release.aab`
for `com.maskarauder.micdrop` via `MICDROP_ANDROID_UPLOAD_*` secrets and
optionally uploads it via a `main`-only `workflow_dispatch` `play_track` /
`play_release_status` gated by the `store-publish` GitHub Environment; see
[STORE_PUBLISHING.md](STORE_PUBLISHING.md)). All signing secrets are restricted
to non-`pull_request` runs on `refs/heads/main` via the `main`-only
`release-signing` GitHub Environment; pull requests and non-`main` branches
receive no signing secrets (including `MICDROP_DEBUG_KEYSTORE_BASE64`). Linux
x64 packages remain unsigned. On non-PR `main` builds (`push` to `main` or
`workflow_dispatch` on `main`) with Azure Artifact Signing secrets configured in
`release-signing`, the dedicated `sign-windows` job (`needs: [host]`,
`environment: release-signing`, `permissions: id-token: write`) downloads the
unsigned Windows payload from `host (windows-2022)` and Authenticode-signs and
RFC 3161 timestamps the Windows x64 packages (`MicDrop.exe`, `micdrop_rtc.dll`,
`MicDrop-maintenance.exe`, `unins000.exe`, and
`MicDrop-<version>-windows-x64-setup.exe`) via `tools/windows_signing.py` (see
[WINDOWS_SECURITY.md](WINDOWS_SECURITY.md)), keeping OIDC tokens and Azure
credentials isolated from the `host` matrix, while pull-request and non-`main`
builds package unsigned outputs inside `host` without exposing secrets. Likewise, on non-PR `main` builds with Apple signing secrets
configured in `release-signing`, macOS arm64 packages
(`com.maskarauder.micdrop.mac`) are signed with `Developer ID Application` +
Hardened Runtime and notarized with Apple (`MicDrop.app` includes a stapled
notarization ticket), while pull-request and non-`main` builds fall back to
ad-hoc signing without exposing secrets. On iPhone, the app uses the production
bundle ID `com.maskarauder.micdrop`: GitHub Releases optionally include the
unsigned sideload `.ipa` (`MicDrop-<version>-ios-arm64-unsigned.ipa`), while
`ios.yml` also archives and verifies an `Apple Distribution` signed `.ipa`
(`MicDrop-signed.ipa`, artifact `ios-signed-ipa`) on non-PR `main` runs and
submits it to App Store Connect / TestFlight through the `store-publish`-gated
`publish-testflight` job when manually dispatched **from `main`** with
`upload_testflight: true`. Both Google Play and TestFlight publishing dispatches
must run from `main` (non-`main` publishing dispatches fail early before signing)
and require manual reviewer approval in the `store-publish` environment. No
signing secret is needed inside `draft-release.yml` itself, and private signing
keys are never retained as artifacts. The Android build retains its installable
dev APK only on `main` when `MICDROP_DEBUG_KEYSTORE_BASE64` is configured and
verified.

## Assemble a draft

1. Merge the version/notes and desired changes to `main`.
2. Wait for **Build and audio contracts** on that `main` commit to pass all jobs
   (and optionally wait for **iPhone app** on that same `main` commit if you want
   to include the unsigned iPhone IPA). PR merge-test builds are not eligible. A
   manual build dispatched on `main` is also eligible. Copy the numeric workflow
   run ID(s) from GitHub Actions.
3. Open **Actions → Assemble draft release → Run workflow**, select **main**,
   enter `build_run_id` (and optional `ios_run_id`), and run the workflow.
4. The workflow validates the source run(s), commit SHA, version, notes and
   retained artifact manifests (`windows-x64-harness-retained`,
   `windows-x64-installer-retained`, `linux-x64-host-retained`,
   `macos-arm64-app-retained`, `macos-arm64-host-retained`,
   `android-apk-retained`, and optional `ios-ipa-retained`). It
   creates a draft marked **INCOMPLETE**, then the Windows, Linux, macOS, and
   Android (plus optional iOS) matrix jobs verify and upload their packages
   directly to that draft.
5. The final job requires every selected package, checks GitHub's SHA-256 digests,
   adds `release-manifest.json` and `SHA256SUMS`, then marks the draft ready for
   human review. **It stays a draft and is not marked as Latest.** Do not publish
   it while assembly is running or while any job has failed.

Drafts are visible only to repository collaborators with write access until
manually published. Public publication is a separate manual decision after the
remaining release requirements are addressed.

Leave the prerelease flag in place until assembly and review are complete.
When publishing a preview (`-alpha.N`, `-beta.N` or `-rc.N`), keep that flag and
leave Latest on the current stable release. For an approved update that should
reach installed desktops, use a version without a suffix, clear the prerelease
flag and mark it as Latest when publishing. Then verify that the repository's
`releases/latest/download/release-manifest.json` reports the intended version
and source SHA. The desktop updater reads this path and rejects preview versions.

Main-branch builds automatically upload `*-retained` artifact bundles with 14-day
GitHub Actions retention so ephemeral GitHub-hosted runners (`ubuntu-24.04`,
`windows-2022`, `macos-26`, and `xcode-27` for `ios.yml`) can verify and promote
exact build outputs without rebuilding. Release assets are uploaded through the
GitHub Releases API using the job's short-lived `GITHUB_TOKEN`; no personal
token is required. Write access is scoped to the draft workflow, while normal CI
builds retain read-only permissions.

## Contents

| Asset | Purpose |
| --- | --- |
| `MicDrop-<version>-windows-x64-setup.exe` | Per-user Windows installer with uninstaller and maintenance helper (Authenticode-signed and timestamped when Azure signing credentials are configured; see `windows-build.json`) |
| `MicDrop-<version>-windows-x64-portable.zip` | `MicDrop.exe` and `micdrop_rtc.dll` (Authenticode-signed when configured), required notices, README and testing guide |
| `MicDrop-<version>-windows-build.json` | Windows source/build identity, verified Authenticode signing status/signer metadata, and package hashes |
| `MicDrop-<version>-linux-x64-host.tar.gz` | Linux x64 CLI and GTK3 desktop host, WebRTC `.so`, notices and `README.txt` with launch and upgrade steps |
| `MicDrop-<version>-linux-build.json` | Linux source/build identity and archive hash |
| `MicDrop-<version>-macos-arm64-app.zip` | macOS 14.2+ arm64 `MicDrop.app` desktop bundle (Developer ID signed, and Apple-notarized with stapled ticket, when Apple credentials are configured; ad-hoc signed otherwise) |
| `MicDrop-<version>-macos-arm64-host.tar.gz` | macOS 14.2+ arm64 CLI and desktop host, WebRTC `.dylib`, notices and `README.txt` with launch and upgrade steps. Binaries use Developer ID signing and Apple notarization when configured, otherwise ad-hoc signing. |
| `MicDrop-<version>-macos-build.json` | macOS bundle/source identity, verified Developer ID signing and notarization status, minimum OS, and package hashes |
| `MicDrop-<version>-android-arm64-dev.apk` | Existing development identity, with the new version code |
| `MicDrop-<version>-android-build.json` | Android identity, public signer fingerprint and package hash |
| `MicDrop-<version>-ios-arm64-unsigned.ipa` | Optional unsigned iPhone bundle (`com.maskarauder.micdrop`) for Apple ID sideloading |
| `MicDrop-<version>-ios-build.json` | Optional iPhone bundle identity, minimum iOS version and IPA hash |
| `release-manifest.json` | Complete package/build-manifest inventory with SHA-256 hashes |
| `SHA256SUMS` | Hashes for all assets except the checksum file itself |

The portable archive is built from the installer's curated payload list, not a
live installation or user profile. Windows, Linux, and macOS executables,
`MicDrop.app` metadata/signatures (and stapled notarization ticket when present),
and installer metadata must match the selected version and source revision.
Before upload, staging checks the development APK's package name, version name
and code, signature, Android 12 minimum (API 31) and `arm64-v8a` support.
The normal CI build exercises this staging path across Windows, Linux,
macOS, and Android without creating a release or uploading release assets.

New Linux and macOS host tarballs must include the launch guide generated
for that platform and revision. Draft staging checks the exact text.
The standalone archive check still accepts older downloads without a guide.

### Include an optional iPhone IPA

To include the optional iPhone assets in **Assemble draft release**, supply the
`ios_run_id` input from a successful **iPhone app** (`ios.yml`) run on the
**exact same `main` commit** as `build_run_id` (leave `ios_run_id` blank for a
desktop + Android draft). A PR merge-build IPA or a run from another commit
is rejected before creating or modifying the draft. The workflow records the
iPhone run and attempt at that point and checks them again before download.
If the iPhone build was rerun in the meantime, restart draft assembly with the
intended build. Leave the draft unpublished while assembly is incomplete.

The workflow downloads `ios-ipa-retained` from that Apple run and verifies the
unsigned `MicDrop.ipa` through `tools/check_ios_bundle.py`: executable and
framework contracts, unsigned state, bundle ID, minimum iOS version, embedded
source revision and all three version fields must match the selected `main`
build. Before writing the manifest or checksums, the workflow requires both
the IPA and its build JSON if you supplied `ios_run_id`, and neither if you
left it blank. If the draft differs, inspect it and retry with the original
inputs. Once `release-manifest.json` or `SHA256SUMS` exists, only exact retries
of already included iPhone assets are allowed.

For new builds, `build_run_id` and `build_attempt` in `*-ios-build.json`
identify the **iPhone app** run. The final step checks both values against
the selection. The top-level release manifest still identifies the desktop
build. Older source checkouts recorded that desktop build in the iPhone
file too. If the workflow summary flags an older file, compare the selected
iPhone run and attempt with the original assembly before publishing.

To inspect an unsigned IPA locally without GitHub access or creating a draft,
run `stage` from a checkout of the matching source commit:

```sh
python3 tools/draft_release.py stage \
  --platform ios \
  --ios-ipa /path/to/MicDrop.ipa \
  --run-id "$IOS_RUN_ID" --attempt "$IOS_ATTEMPT" \
  --sha "$FULL_SOURCE_SHA" \
  --output build/draft-ios-preview
```

Offline staging checks local bundle identity and records the run ID and
attempt you supply. The workflow also verifies on GitHub that the selected
builds succeeded. `finish` includes both optional
iPhone assets in `release-manifest.json` and `SHA256SUMS`.

The Windows allowlist is `tools/windows_payload.json`. Both installer and
portable ZIP require `MicDrop.exe`, `micdrop_rtc.dll`, LICENSE, NOTICE, WebRTC
notice/version provenance, QR/discovery/WebSocket notices, `README.md` and
`BETA_TESTING.md`. Setup additionally installs its maintenance helper, Inno
notice, payload manifest and uninstaller. `windows-host.exe`, developer ADB
instructions and latency tools stay in developer/source artifacts.

Upgrades remove the known old package files from the installed app folder.
Portable users should extract to a fresh folder. Do not manually remove required
notices from a candidate or ZIP the entire developer harness. Release staging
rejects extra/missing/duplicate installer-manifest paths and mismatched bytes.

A Defender file-scan pass does not establish behavior-based installation
acceptance. Follow [Windows security detections](WINDOWS_SECURITY.md), retain the
exact candidate hashes and Microsoft submission outcome, and smoke-test install,
running-app upgrade, launch, repair and uninstall with normal protection enabled.

## Retries and troubleshooting

- Rerun **Assemble draft release** with the same `build_run_id` (and same
  `ios_run_id`, if used) after a transient upload failure. Matching uploaded
  assets are reused. Different or incomplete assets are rejected and never
  overwritten or automatically deleted.
- A published release, an unrelated draft, a moved tag, or a draft for another
  build/attempt is rejected. A human can inspect/remove an incomplete draft or
  choose a new version; the workflow does neither automatically.
- Do not edit the generated release notes until assembly finishes. Finalization
  refuses to overwrite notes edited by a reviewer.
- If the asset check fails during finalization, compare the draft files with
  the original build before retrying. The final check covers names, sizes
  and digests, including the manifest and checksums. Keep the draft unchanged
  through the last update. GitHub handles these as separate requests.
- Keep each file in a stable release at or below 128 MiB. The desktop
  updater validates every entry, including phone packages, before it
  selects the download for this computer.
- Retained `*-retained` Actions artifacts expire after 14 days on GitHub. Missing
  or checksum-mismatched files fail the workflow; it does not fall back to a newer
  or older package.
- Windows, Linux, macOS, and Android packages must come from the same build
  attempt. If only failed build jobs were rerun, rerun **all** build jobs before
  selecting that run, or dispatch a fresh `main` build. Optional iPhone packages
  come from a separate **iPhone app** run of the same `main` commit. Do not
  reuse a completed draft for different bits.
- Manual dispatch requires the workflow on the default branch. Local contract
  tests and CI package staging do not substitute for checking the actual draft
  and its uploaded assets.

## Focused validation

For each new release candidate, verify the version/source shown by the
applications, an in-place APK update from the previous installed development
build (and same-Apple-ID sideload refresh when testing iPhone), and the draft's
complete matching asset set and notices. Confirm that existing settings and
pairings survive the update. After changes to the draft workflow, retry the same
draft to check that assets are reused and it stays unpublished.

Carry forward documented device checks only where the relevant behavior has not
changed. Runtime changes still need their own focused regression checks;
assembling a draft does not validate audio, handoffs, or new hardware.

## Release delivery and store distribution

GitHub Releases distribute the matching desktop host packages (Windows,
experimental Linux x64, and experimental Apple Silicon macOS) alongside the
optional free sideloadable mobile artifacts (Android `.dev` APK and unsigned
iPhone IPA), while production mobile releases are distributed through **Google
Play** (`android-play-aab` / `publish-play`) and the **Apple App Store**
(`ios-signed-ipa` / `upload_testflight: true`; see
[STORE_PUBLISHING.md](STORE_PUBLISHING.md)). Check the generated **Package
signing** line in the release notes and the platform `*-build.json` manifests
for each release's verified signing status: when CI signing credentials are
configured, Windows is Authenticode-signed (newly issued certificates may still
show a SmartScreen reputation prompt until download reputation builds) and macOS
is Developer ID signed (and Apple-notarized when API credentials are configured);
otherwise Windows is unsigned and macOS is ad-hoc signed. Linux is unsigned, the
GitHub Releases Android APK is a debuggable development APK, and the GitHub
Releases iPhone IPA is unsigned for Apple ID self-signing. Preserve the stable
Android dev signer (`MICDROP_DEBUG_KEYSTORE_BASE64`) and Play upload signer
(`MICDROP_ANDROID_UPLOAD_*`); replacing them breaks in-place updates or Play
uploads.

Choose a new version/code and notes before the build. A draft already tied to one
source build cannot be reused for a different build, and both Google Play and
App Store Connect / TestFlight reject duplicate version/build numbers.

After publishing a stable release, update the Windows desktop version and
release link near the top of the [README](../README.md). Copy the published
installer and portable ZIP URLs from that release into the `windows-setup`
and `windows-zip` link definitions. Check that both filenames and both URL
tags match the displayed version. Keep these links on the last public stable
release while a new build is a draft or prerelease.

### Build and assemble from PowerShell

After merging the candidate changes to `main`, use the push-triggered `main`
workflow runs or dispatch fresh `main` builds:

```powershell
$ErrorActionPreference = 'Stop'
$MicDropRepo = 'maskarauder/MicDrop'
$MicDropVersion = '0.1.10'
$MicDropTag = "v$MicDropVersion"

gh workflow run build.yml --repo $MicDropRepo --ref main
if ($LASTEXITCODE -ne 0) { throw 'Could not dispatch the build.' }
gh run list --repo $MicDropRepo --workflow build.yml --branch main --limit 5
```

Optionally dispatch `ios.yml` on `main` if it did not already run for that commit
(add `-f upload_testflight=true` when submitting a new version/build number to
App Store Connect / TestFlight; store-publishing dispatches for both `play_track`
and `upload_testflight=true` must use `--ref main` and pause for manual approval
in the `store-publish` GitHub Environment):

```powershell
gh workflow run ios.yml --repo $MicDropRepo --ref main
gh run list --repo $MicDropRepo --workflow ios.yml --branch main --limit 5
```

Wait for the `main` build run(s) to succeed, then dispatch draft assembly (omit
`-f "ios_run_id=..."` if assembling desktop hosts and Android without the
unsigned iPhone IPA):

```powershell
$MicDropBuildRun = Read-Host 'Main build.yml run ID'
gh run watch $MicDropBuildRun --repo $MicDropRepo --exit-status
if ($LASTEXITCODE -ne 0) { throw 'Build failed; inspect it before assembling.' }

$MicDropIosRun = Read-Host 'Optional main ios.yml run ID (press Enter to skip)'
$DraftArgs = @('workflow', 'run', 'draft-release.yml', '--repo', $MicDropRepo, '--ref', 'main', '-f', "build_run_id=$MicDropBuildRun")
if ($MicDropIosRun) {
    gh run watch $MicDropIosRun --repo $MicDropRepo --exit-status
    if ($LASTEXITCODE -ne 0) { throw 'iPhone build failed; inspect it before assembling.' }
    $DraftArgs += @('-f', "ios_run_id=$MicDropIosRun")
}
& gh @DraftArgs
if ($LASTEXITCODE -ne 0) { throw 'Could not dispatch draft assembly.' }

$MicDropAssemblyRun = Read-Host 'Draft assembly run ID'
gh run watch $MicDropAssemblyRun --repo $MicDropRepo --exit-status
if ($LASTEXITCODE -ne 0) { throw 'Draft assembly failed; inspect it before sharing.' }
```

### Download and verify

Use a fresh output folder, then download every release asset from the draft:

```powershell
$MicDropBetaFolder = Join-Path ([Environment]::GetFolderPath('Desktop')) "MicDrop-$MicDropVersion-beta"
if (Test-Path -LiteralPath $MicDropBetaFolder) { throw 'Choose a fresh beta folder.' }
New-Item -ItemType Directory -Path $MicDropBetaFolder | Out-Null

gh release download $MicDropTag --repo $MicDropRepo --dir $MicDropBetaFolder
if ($LASTEXITCODE -ne 0) { throw 'Release download failed.' }

Get-Content -LiteralPath (Join-Path $MicDropBetaFolder 'SHA256SUMS') | ForEach-Object {
    if ($_ -notmatch '^([0-9a-fA-F]{64})  ([^/\\]+)$') { throw 'Invalid checksum entry.' }
    $expectedHash = $Matches[1]
    $assetName = $Matches[2]
    $actualHash = (Get-FileHash -Algorithm SHA256 -LiteralPath (Join-Path $MicDropBetaFolder $assetName)).Hash
    if ($actualHash -ne $expectedHash) { throw "Checksum mismatch: $assetName" }
    Write-Host "Verified $assetName"
}

$MicDropManifest = Get-Content -LiteralPath (Join-Path $MicDropBetaFolder 'release-manifest.json') -Raw | ConvertFrom-Json
$MicDropSourceSha = $MicDropManifest.source_sha
if ($MicDropManifest.version -ne $MicDropVersion -or
    $MicDropManifest.build_run_id -ne $MicDropBuildRun -or
    $MicDropSourceSha -notmatch '^[0-9a-f]{40}$') {
    throw 'Downloaded release does not match the selected candidate/build.'
}
```

### Include source and the tester guide

Keep the matching MPL-covered source and notices accessible to recipients.
The [MPL FAQ](https://www.mozilla.org/en-US/MPL/2.0/FAQ/) explains distribution
to recipients; see also [Licensing](LICENSING.md).

When sharing an unpublished draft bundle outside GitHub Releases, include a
source archive from the exact commit recorded in `release-manifest.json` along
with `BETA_TESTING.md`, `LICENSE`, and `NOTICE`:

```powershell
$MicDropSourceFolder = Join-Path ([IO.Path]::GetTempPath()) ("MicDrop-source-" + [guid]::NewGuid().ToString('N'))
gh repo clone $MicDropRepo $MicDropSourceFolder -- --no-checkout --depth 1
if ($LASTEXITCODE -ne 0) { throw 'Source clone failed.' }
git -C $MicDropSourceFolder fetch --depth 1 origin $MicDropSourceSha
if ($LASTEXITCODE -ne 0) { throw 'Could not fetch the matching source commit.' }
git -C $MicDropSourceFolder checkout --detach $MicDropSourceSha
if ($LASTEXITCODE -ne 0) { throw 'Could not check out the matching source.' }

$MicDropSourceZip = Join-Path $MicDropBetaFolder "MicDrop-$MicDropVersion-source.zip"
git -C $MicDropSourceFolder archive --format=zip `
    "--prefix=MicDrop-$MicDropVersion-source/" `
    "--output=$MicDropSourceZip" `
    $MicDropSourceSha
if ($LASTEXITCODE -ne 0) { throw 'Source archive failed.' }

Copy-Item -LiteralPath (Join-Path $MicDropSourceFolder 'docs/BETA_TESTING.md') `
    -Destination (Join-Path $MicDropBetaFolder 'BETA_TESTING.md')
Copy-Item -LiteralPath (Join-Path $MicDropSourceFolder 'LICENSE'), (Join-Path $MicDropSourceFolder 'NOTICE') `
    -Destination $MicDropBetaFolder
```

Keep the build scripts/configuration and required notices intact. The extra
source ZIP and standalone tester guide are separate from the workflow-generated
binary inventory in `SHA256SUMS` and `release-manifest.json`.

Smoke-test the exact installer and phone build(s) yourself: install/update,
confirm versions, pair/reconnect, and play audio. Check retained settings and
pairings for your existing installation before sharing with volunteers.

The [tester guide](BETA_TESTING.md) covers setup, basic checks, optional microphone
testing, known limits, and useful reports. Have testers complete the basic
checks on their own hardware and record unavailable hardware checks as skipped.
