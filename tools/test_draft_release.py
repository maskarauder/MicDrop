import base64
import copy
import hashlib
import io
import json
import os
from pathlib import Path
import re
import struct
import tempfile
import unittest
from unittest.mock import patch
import urllib.error
from urllib.parse import urlsplit
import zipfile

import draft_release as release
import macos_app_bundle
import package_unix_host
import release_version as version
import store_artifact
from test_ios_bundle import APP, entries as ios_entries, info_plist as ios_info_plist
import test_macos_app_bundle
import test_package_unix_host
import windows_payload

SHA = "a" * 40
IDENTITY = {"version": "0.1.0-beta.1", "android_version_code": 2}
REQUIRED_SUFFIXES = (
    "-windows-x64-setup.exe",
    "-windows-x64-portable.zip",
    "-windows-build.json",
    "-linux-x64-host.tar.gz",
    "-linux-build.json",
    "-macos-arm64-app.zip",
    "-macos-arm64-host.tar.gz",
    "-macos-build.json",
    "-android-arm64-dev.apk",
    "-android-build.json",
)
RUN = {"id": 42, "run_attempt": 1, "head_sha": SHA, "status": "completed", "conclusion": "success",
       "event": "push", "head_branch": "main", "path": ".github/workflows/build.yml",
       "head_repository": {"full_name": "test/MicDrop"}, "html_url": "https://github.com/test/MicDrop/actions/runs/42"}
NOTES = "Development preview."


def build_manifest_bytes(platform, *, win_signed=False, mac_notarized=False, mac_dev_id=False, overrides=None):
    payload = {
        "schema": 1,
        **IDENTITY,
        "source_sha": SHA,
        "build_run_id": str(RUN["id"]),
        "build_attempt": str(RUN["run_attempt"]),
    }
    if platform == "windows":
        payload["authenticode_signed"] = win_signed
        payload["signing"] = (
            "Authenticode-signed and timestamped Windows x64 installer and portable payload"
            if win_signed
            else "unsigned Windows development packages"
        )
        if win_signed:
            payload["signer_subject"] = "CN=Noah Seymour, O=Noah Seymour, C=US"
            payload["certificate_sha256"] = "d" * 64
    elif platform == "linux":
        payload["signing"] = "unsigned Linux x64 CLI and GTK3 desktop bundle"
    elif platform == "macos":
        payload["bundle_id"] = "com.maskarauder.micdrop.mac"
        payload["developer_id_signed"] = bool(mac_notarized or mac_dev_id)
        payload["notarized"] = mac_notarized
        if mac_notarized:
            payload["signing"] = "Developer ID signed and Apple-notarized macOS arm64 app bundle and CLI host"
            payload["signer_authority"] = "Developer ID Application: Noah Seymour (ABCDE12345)"
            payload["team_id"] = "ABCDE12345"
        elif mac_dev_id:
            payload["signing"] = "Developer ID signed macOS arm64 app bundle and CLI host (not notarized)"
            payload["signer_authority"] = "Developer ID Application: Noah Seymour (ABCDE12345)"
            payload["team_id"] = "ABCDE12345"
        else:
            payload["signing"] = "ad-hoc signed macOS arm64 app bundle and CLI host"
    elif platform == "android":
        payload["application_id"] = "com.maskarauder.micdrop.dev"
        payload["signing"] = "development keystore"
        payload["certificate_sha256"] = "c" * 64
    elif platform == "ios":
        payload["bundle_id"] = "com.maskarauder.micdrop"
        payload["signing"] = "unsigned development archive for user sideloading"
    else:
        raise ValueError(f"Unknown test platform: {platform}")
    prefix = "MicDrop-" + IDENTITY["version"]
    payload["assets"] = [
        {
            "name": prefix + suffix,
            "bytes": len(suffix.encode("utf-8")),
            "sha256": hashlib.sha256(suffix.encode("utf-8")).hexdigest(),
        }
        for suffix in release.PLATFORM_PACKAGE_SUFFIXES[platform]
    ]
    if overrides:
        payload.update(overrides)
    return (json.dumps(payload, indent=2, sort_keys=True) + "\n").encode("utf-8")


class FakeGitHub:
    repository = "test/MicDrop"

    def __init__(self):
        self.run = copy.deepcopy(RUN)
        self.release = None
        self.assets = []
        self._asset_blobs = {}
        self._next_asset_id = 100
        self.writes = []
        self.tag = None

    def listing(self, path):
        return ([copy.deepcopy(self.release)] if self.release else []) if path == "/releases" else copy.deepcopy(self.assets)

    def asset_bytes(self, asset, *, max_bytes=262144):
        asset_id = asset.get("id")
        if not isinstance(asset_id, int) or asset_id not in self._asset_blobs:
            raise ValueError(f"Missing release asset id: {asset.get('name')}")
        raw = self._asset_blobs[asset_id]
        if len(raw) > max_bytes:
            raise ValueError(f"Release asset exceeds size limit: {asset.get('name')}")
        actual_digest = "sha256:" + hashlib.sha256(raw).hexdigest()
        if asset.get("state") != "uploaded" or len(raw) != asset.get("size") or actual_digest != asset.get("digest"):
            raise ValueError(f"Downloaded release asset failed SHA-256 verification: {asset.get('name')}")
        return raw

    def request(self, method, path, data=None, file=None):
        if method == "GET":
            if path.startswith("/actions/runs/"):
                return self.run
            if path.startswith("/compare/"):
                return {"status": "ahead"}
            if path.startswith("/contents/"):
                text = "version=0.1.0-beta.1\nandroid_version_code=2\n" if version.VERSION_PATH in path else NOTES
                return {"encoding": "base64", "content": base64.b64encode(text.encode()).decode(), "size": len(text)}
            if path.startswith("/git/ref/"):
                return self.tag
            return copy.deepcopy(self.release)
        self.writes.append((method, path, data))
        if method == "POST" and path == "/releases":
            self.release = {"id": 7, "upload_url": "https://uploads.github.com/repos/test/MicDrop/releases/7/assets{?name,label}", **data}
            return copy.deepcopy(self.release)
        if file:
            raw = file.read_bytes()
            asset_id = self._next_asset_id
            self._next_asset_id += 1
            asset = {
                "id": asset_id,
                "name": file.name,
                "state": "uploaded",
                "digest": "sha256:" + release.digest(file),
                "size": len(raw),
            }
            self._asset_blobs[asset_id] = raw
            self.assets.append(asset)
            return asset
        if method == "PATCH":
            # GitHub resets a draft's pending tag when an update omits it.
            self.release["tag_name"] = data.get("tag_name", "untagged-test")
        self.release.update(data)
        return copy.deepcopy(self.release)


def desktop_image(manifest, *, machine=0x8664, subsystem=2, kind=24, resource_id=1):
    """Minimal PE32+ headers and one resource, with no executable code."""
    image = bytearray(0x200)
    image[:2] = b"MZ"
    struct.pack_into("<I", image, 0x3C, 0x80)
    struct.pack_into("<4sHH12xHH", image, 0x80, b"PE\0\0", machine, 1, 240, 2)
    struct.pack_into("<H", image, 0x98, 0x20B)
    struct.pack_into("<H", image, 0x98 + 68, subsystem)
    struct.pack_into("<I", image, 0x98 + 108, 16)
    size = 88 + len(manifest)
    struct.pack_into("<II", image, 0x98 + 128, 0x2000, size)
    struct.pack_into("<8sIIII", image, 0x98 + 240, b".rsrc", size, 0x2000, size, len(image))
    for key, target in ((kind, 0x80000018), (resource_id, 0x80000030), (1033, 72)):
        image.extend(struct.pack("<12xHHII", 0, 1, key, target))
    image.extend(struct.pack("<II8x", 0x2000 + 88, len(manifest)))
    image.extend(manifest)
    return image


class DraftReleaseTests(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.root = Path(self.temp.name)
        self.workspace = self.root / "work"
        self.workspace.mkdir()
        self.artifacts = self.root / "retained"

    def retain(self, name, files):
        folder = self.workspace / name
        folder.mkdir()
        for path, content in files.items():
            target = folder / path
            target.parent.mkdir(parents=True, exist_ok=True)
            target.write_bytes(content if isinstance(content, bytes) else content.encode())
        with patch.dict(os.environ, {"GITHUB_SHA": SHA}):
            return store_artifact.store(self.workspace, self.artifacts, name, "42", "1", name + "/**/*")

    def windows(self, change=None, *, replace=None):
        files = {name: name.encode() for name in release.PORTABLE}
        for name in ("README.md", "BETA_TESTING.md", "LICENSE", "NOTICE", "QR-CODE-NOTICE.txt",
                     "DISCOVERY-NOTICES.txt", "WEBSOCKET-NOTICE.txt"):
            files[name] = (release.ROOT / release.PORTABLE[name]).read_bytes()
        if replace:
            files.update(replace)
        self.retain("windows-x64-harness", {**files, "windows-host.exe": b"cli",
            "M3_CLOSEOUT.md": b"internal history", "not-for-distribution.dpapi": b"unrelated"})
        files["INNOSETUP-NOTICE.txt"] = (release.ROOT / "third_party/INNOSETUP-NOTICE.txt").read_bytes()
        files["MicDrop-maintenance.exe"] = b"helper"
        entries = [{"path": name, "size": len(data), "sha256": release.hashlib.sha256(data).hexdigest()} for name, data in files.items()]
        if change:
            change(entries)
        self.retain("windows-x64-installer", {f"MicDrop-{IDENTITY['version']}-{SHA}-windows-x64-setup.exe": b"setup",
            "payload-manifest.json": json.dumps({"schema": 1, "platform": "windows-x64",
                "app_version": IDENTITY["version"], "build_revision": SHA, "files": entries})})

    def windows_command(self, args):
        if args[0] == "pwsh" and ".ProductVersion" in args[-1]:
            # Inno stores only the first 36 revision digits after this beta label.
            return "0.1.0-beta.1 (" + SHA[:36] + "\r\n"
        if args[0] == "pwsh":
            return json.dumps([
                {"file": "MicDrop.exe", "status": "NotSigned", "status_message": "", "subject": "", "issuer": "", "sha256": "", "timestamped": False},
                {"file": "micdrop_rtc.dll", "status": "NotSigned", "status_message": "", "subject": "", "issuer": "", "sha256": "", "timestamped": False},
                {"file": f"MicDrop-{IDENTITY['version']}-windows-x64-setup.exe", "status": "NotSigned", "status_message": "", "subject": "", "issuer": "", "sha256": "", "timestamped": False},
            ])
        return json.dumps({**IDENTITY, "revision": SHA, "modified": False, "platform": "windows/amd64"})

    def test_portable_and_installer_share_verified_curated_payload(self):
        self.windows()
        first = release.stage("windows", self.artifacts, self.root / "out1", 42, 1, SHA, IDENTITY, self.windows_command)
        second = release.stage("windows", self.artifacts, self.root / "out2", 42, 1, SHA, IDENTITY, self.windows_command)
        self.assertEqual([release.digest(p) for p in first], [release.digest(p) for p in second])
        self.assertEqual(json.loads(first[-1].read_text())["signing"], "unsigned Windows development packages")
        with zipfile.ZipFile(first[1]) as archive:
            self.assertEqual(set(archive.namelist()), {"MicDrop.exe", "micdrop_rtc.dll", "README.md", "BETA_TESTING.md",
                "LICENSE", "NOTICE", "WEBRTC-NOTICE.txt", "WEBRTC-VERSIONS.txt",
                "QR-CODE-NOTICE.txt", "DISCOVERY-NOTICES.txt", "WEBSOCKET-NOTICE.txt"})
            for name in ("README.md", "BETA_TESTING.md", "LICENSE", "NOTICE"):
                self.assertEqual(archive.read(name), (release.ROOT / release.PORTABLE[name]).read_bytes())

    def windows_inputs(self):
        for source in release.PORTABLE.values():
            path = self.workspace / source
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_bytes(b"input")

    def test_windows_preparation_rejects_empty_input_before_copying(self):
        self.windows_inputs()
        (self.workspace / release.PORTABLE["BETA_TESTING.md"]).write_bytes(b"")
        with self.assertRaisesRegex(ValueError, "BETA_TESTING.md"):
            windows_payload.prepare(self.workspace)
        self.assertFalse((self.workspace / "build/host/micdrop_rtc.dll").exists())

    def test_windows_preparation_checks_the_gui_resource_before_copying(self):
        self.windows_inputs()
        source = Path("apps/windows-host/resources/desktop.manifest")
        manifest = (release.ROOT / source).read_bytes()
        (self.workspace / source).parent.mkdir(parents=True)
        (self.workspace / source).write_bytes(manifest)
        app = self.workspace / "build/host/MicDrop.exe"
        dll = app.with_name("micdrop_rtc.dll")
        valid = desktop_image(manifest)
        no_resources = valid.copy()
        struct.pack_into("<II", no_resources, 0x98 + 128, 0, 0)
        bad_leaf = valid.copy()
        struct.pack_into("<I", bad_leaf, 0x200 + 72, 0x1FFF)
        app.with_name("windows-host.exe").write_bytes(valid)
        for reason, image in (
            ("console", desktop_image(manifest, subsystem=3)),
            ("arm64", desktop_image(manifest, machine=0xAA64)),
            ("no resource directory", no_resources),
            ("invalid manifest address", bad_leaf),
            ("missing manifest", desktop_image(manifest, kind=16)),
            ("wrong ID", desktop_image(manifest, resource_id=2)),
            ("stale with correct bytes elsewhere", desktop_image(b"old") + manifest),
            ("different line endings", desktop_image(manifest.replace(b"\n", b"\r\n"))),
            ("truncated headers", valid[:100]),
            ("truncated manifest", valid[:-1]),
        ):
            with self.subTest(reason=reason):
                app.write_bytes(image)
                with self.assertRaisesRegex(ValueError, "MicDrop.exe"):
                    windows_payload.prepare(self.workspace)
                self.assertFalse(dll.exists())
        app.write_bytes(valid)
        app.with_name("windows-host.exe").write_bytes(b"diagnostic host")
        windows_payload.prepare(self.workspace)
        self.assertEqual(dll.read_bytes(), b"input")

    def test_rejects_stale_guide_even_when_both_windows_packages_agree(self):
        self.windows(replace={"README.md": b"Instructions from a previous release"})
        with self.assertRaisesRegex(ValueError, "README.md"):
            release.stage("windows", self.artifacts, self.root / "out", 42, 1, SHA, IDENTITY, self.windows_command)

    def test_rejects_empty_webrtc_notice_even_when_both_windows_packages_agree(self):
        self.windows(replace={"WEBRTC-NOTICE.txt": b""})
        with self.assertRaisesRegex(ValueError, "WEBRTC-NOTICE.txt"):
            release.stage("windows", self.artifacts, self.root / "out", 42, 1, SHA, IDENTITY, self.windows_command)

    def test_rejects_stale_installer_notice(self):
        self.windows(lambda entries: next(e for e in entries if e["path"] == "INNOSETUP-NOTICE.txt").update(sha256="0" * 64))
        with self.assertRaisesRegex(ValueError, "INNOSETUP-NOTICE.txt"):
            release.stage("windows", self.artifacts, self.root / "out", 42, 1, SHA, IDENTITY, self.windows_command)

    def test_rejects_empty_installer_helper(self):
        def empty_helper(entries):
            helper = next(e for e in entries if e["path"] == "MicDrop-maintenance.exe")
            helper.update(size=0, sha256=hashlib.sha256(b"").hexdigest())

        self.windows(empty_helper)
        with self.assertRaisesRegex(ValueError, "MicDrop-maintenance.exe"):
            release.stage("windows", self.artifacts, self.root / "out", 42, 1, SHA, IDENTITY, self.windows_command)

    def test_quick_start_runs_the_host_from_each_extracted_folder(self):
        # Release filenames include the version, but the folders inside
        # the tarballs do not. A bare micdrop-host only prints usage.
        for doc in ("README.md", "docs/BETA_TESTING.md"):
            text = (release.ROOT / doc).read_text(encoding="utf-8")
            for platform in ("linux-x64", "macos-arm64"):
                with self.subTest(document=doc, platform=platform):
                    folder = package_unix_host.PLATFORMS[platform]["top_dir"]
                    command = f"cd {folder} && ./micdrop-host desktop"
                    self.assertIn(command, re.findall(r"`([^`\n]+)`", text))

    def test_windows_help_does_not_link_to_unbundled_guides(self):
        # Both Windows packages flatten docs/ into the application directory.
        # Relative links in the shipped help must work without a source checkout.
        repository = "https://github.com/maskarauder/MicDrop/blob/main/"
        for name, source in release.PORTABLE.items():
            if not name.endswith(".md"):
                continue
            text = (release.ROOT / source).read_text(encoding="utf-8")
            for link in re.findall(r"\]\(([^)\s]+)\)", text):
                with self.subTest(document=name, link=link):
                    target = urlsplit(link)
                    if not target.scheme and target.path:
                        self.assertIn(target.path.removeprefix("./"), release.PORTABLE)
                    elif link.startswith(repository):
                        path = target.path.removeprefix(urlsplit(repository).path)
                        self.assertTrue((release.ROOT / path).is_file(), path)

    def test_windows_authenticode_signatures_are_inspected(self):
        self.windows()
        base_records = [
            {
                "file": name,
                "status": "Valid",
                "status_message": "Signature verified.",
                "subject": "CN=Noah Seymour, O=Noah Seymour, C=US",
                "issuer": "CN=Microsoft ID Verified CS EOC CA 01",
                "sha256": "d" * 64,
                "timestamped": True,
            }
            for name in ("MicDrop.exe", "micdrop_rtc.dll", "MicDrop-0.1.0-beta.1-windows-x64-setup.exe")
        ]

        def make_cmd(records):
            def _cmd(args):
                if args[0] == "pwsh" and ".ProductVersion" not in args[-1]:
                    return json.dumps(records)
                return self.windows_command(args)
            return _cmd

        signed = release.stage("windows", self.artifacts, self.root / "win-signed", 42, 1, SHA, IDENTITY, make_cmd(base_records))
        meta = json.loads(signed[-1].read_text())
        self.assertEqual(meta["signing"], "Authenticode-signed and timestamped Windows x64 installer and portable payload")
        self.assertEqual(meta["signer_subject"], "CN=Noah Seymour, O=Noah Seymour, C=US")
        self.assertEqual(meta["certificate_sha256"], "d" * 64)

        bad_cases = [
            ("mixed", [{**base_records[0], "status": "NotSigned"}, base_records[1], base_records[2]], "Inconsistent Windows Authenticode"),
            ("invalid", [base_records[0], {**base_records[1], "status": "HashMismatch"}, base_records[2]], "Invalid Windows Authenticode"),
            ("untimestamped", [base_records[0], base_records[1], {**base_records[2], "timestamped": False}], "missing an RFC 3161 timestamp"),
            ("mismatched_subject", [base_records[0], base_records[1], {**base_records[2], "subject": "CN=Other"}], "Mismatched Windows Authenticode"),
        ]
        for label, records, pattern in bad_cases:
            with self.subTest(label=label), self.assertRaisesRegex(ValueError, pattern):
                release.stage("windows", self.artifacts, self.root / f"win-bad-{label}", 42, 1, SHA, IDENTITY, make_cmd(records))

    def assert_invalid_windows_manifest(self, change):
        self.windows(change)
        with self.assertRaisesRegex(ValueError, "allowlist|payloads differ"):
            release.stage("windows", self.artifacts, self.root / "out", 42, 1, SHA, IDENTITY, self.windows_command)

    def test_rejects_legacy_console_in_installer_manifest(self):
        self.assert_invalid_windows_manifest(lambda entries: entries.append(
            {"path": "windows-host.exe", "size": 3, "sha256": release.hashlib.sha256(b"cli").hexdigest()}))

    def test_rejects_private_file_even_when_manifest_and_artifact_agree(self):
        self.assert_invalid_windows_manifest(lambda entries: entries.append(
            {"path": "not-for-distribution.dpapi", "size": 9, "sha256": release.hashlib.sha256(b"unrelated").hexdigest()}))

    def test_rejects_missing_license(self):
        self.assert_invalid_windows_manifest(lambda entries: entries.remove(
            next(entry for entry in entries if entry["path"] == "LICENSE")))

    def test_rejects_missing_beta_guide(self):
        self.assert_invalid_windows_manifest(lambda entries: entries.remove(
            next(entry for entry in entries if entry["path"] == "BETA_TESTING.md")))

    def test_rejects_duplicate_manifest_entry(self):
        self.assert_invalid_windows_manifest(lambda entries: entries.append(entries[0].copy()))

    def test_rejects_different_installer_payload_bytes(self):
        self.assert_invalid_windows_manifest(lambda entries: entries[0].update(sha256="0" * 64))

    def test_rejects_tampering_wrong_build_paths_and_symlinks(self):
        directory = self.retain("android-apk", {"app-debug.apk": b"apk"})
        with self.assertRaises(ValueError):
            release.retained(self.artifacts, "android-apk", 42, 1, "b" * 40)
        manifest = directory / "manifest.json"
        original = json.loads(manifest.read_text())
        for path in ["../outside", "/absolute", "C:/windows", "nested\\escape"]:
            changed = copy.deepcopy(original)
            changed["files"][0]["path"] = path
            manifest.write_text(json.dumps(changed))
            with self.assertRaises(ValueError):
                release.retained(self.artifacts, "android-apk", 42, 1, SHA)
        manifest.write_text(json.dumps(original))
        apk = directory / "files/app-debug.apk"
        apk.write_bytes(b"bad")
        with self.assertRaises(ValueError):
            release.retained(self.artifacts, "android-apk", 42, 1, SHA)
        apk.unlink()
        try:
            apk.symlink_to(manifest)
        except OSError:
            return  # Windows developer mode may not permit a symlink.
        with self.assertRaises(ValueError):
            release.retained(self.artifacts, "android-apk", 42, 1, SHA)

    def test_embedded_windows_version_must_match(self):
        self.windows()
        with self.assertRaises(ValueError):
            release.stage("windows", self.artifacts, self.root / "out", 42, 1, SHA, IDENTITY,
                          lambda args: json.dumps({**IDENTITY, "revision": "b" * 40, "modified": False, "platform": "windows/amd64"}))

    def test_windows_setup_must_match_even_when_filename_and_manifest_are_current(self):
        self.windows()
        for label, stamp in (
            ("missing", ""),
            ("other-beta", "0.1.0-beta.2 (" + SHA[:36]),
            ("other-commit", "0.1.0-beta.1 (" + SHA[:35] + "b"),
            ("short", "0.1.0-beta.1 (" + SHA[:35]),
        ):
            def command(args):
                if args[0] == "pwsh" and ".ProductVersion" in args[-1]:
                    self.assertIn(f"MicDrop-0.1.0-beta.1-{SHA}-windows-x64-setup.exe", args[-1])
                    return stamp + "\r\n"
                return self.windows_command(args)

            with self.subTest(label=label), self.assertRaisesRegex(ValueError, "Windows setup"):
                release.stage("windows", self.artifacts, self.root / label, 42, 1, SHA, IDENTITY, command)

    def test_windows_setup_accepts_padded_stable_product_version(self):
        with patch.dict(IDENTITY, version="0.1.8"):
            self.windows()

            def command(args):
                if args[0] == "pwsh" and ".ProductVersion" in args[-1]:
                    return f"0.1.8 ({SHA})  \r\n"
                return self.windows_command(args)

            release.stage("windows", self.artifacts, self.root / "stable", 42, 1, SHA, IDENTITY, command)

    def test_android_version_and_signer_are_inspected(self):
        self.retain("android-apk", {"app-debug.apk": b"apk"})
        def command(args):
            if "badging" in args:
                return ("package: name='com.maskarauder.micdrop.dev' versionCode='2' versionName='0.1.0-beta.1'\n"
                        "minSdkVersion:'31'\ntargetSdkVersion:'36'\nnative-code: 'arm64-v8a'\n")
            return "Signer #1 certificate SHA-256 digest: " + "c" * 64 + "\n"
        with patch.dict(os.environ, {"ANDROID_HOME": str(self.root)}):
            paths = release.stage("android", self.artifacts, self.root / "good", 42, 1, SHA, IDENTITY, command)
            self.assertEqual(json.loads(paths[-1].read_text())["certificate_sha256"], "c" * 64)
            legacy_paths = release.stage(
                "android", self.artifacts, self.root / "legacy-key", 42, 1, SHA, IDENTITY,
                lambda args: command(args).replace("minSdkVersion:'31'", "sdkVersion:'31'"),
            )
            self.assertEqual(json.loads(legacy_paths[-1].read_text())["certificate_sha256"], "c" * 64)
            for name, original, replacement, problem in (
                ("version", "versionCode='2'", "versionCode='1'", "package/version"),
                ("newer", "minSdkVersion:'31'", "minSdkVersion:'33'", "minimum SDK"),
                ("newer-legacy", "minSdkVersion:'31'", "sdkVersion:'33'", "minimum SDK"),
                ("conflicting-min", "minSdkVersion:'31'", "minSdkVersion:'31'\nsdkVersion:'33'", "minimum SDK"),
                ("missing-min", "minSdkVersion:'31'", "", "minimum SDK"),
                ("wrong-cpu", "native-code: 'arm64-v8a'", "native-code: 'x86_64'", "arm64-v8a"),
                ("missing-cpu", "native-code: 'arm64-v8a'", "", "arm64-v8a"),
            ):
                with self.subTest(name=name), self.assertRaisesRegex(ValueError, problem):
                    release.stage("android", self.artifacts, self.root / name, 42, 1, SHA, IDENTITY,
                                  lambda args: command(args).replace(original, replacement))

    def write_ipa(self, path, **info_overrides):
        defaults = {
            "CFBundleShortVersionString": "0.1.0",
            "CFBundleVersion": "2",
            "MicDropVersionName": "0.1.0-beta.1",
            "MicDropRevision": SHA[:12],
        }
        defaults.update(info_overrides)
        files = ios_entries(**{APP + "Info.plist": ios_info_plist(**defaults)})
        with zipfile.ZipFile(path, "w", zipfile.ZIP_DEFLATED) as package:
            for name, content in files.items():
                if content is None:
                    package.writestr(zipfile.ZipInfo(name), b"")
                else:
                    package.writestr(name, content)
        return path.read_bytes()

    def test_ios_bundle_and_version_are_inspected(self):
        ipa_path = self.root / "MicDrop.ipa"
        self.retain("ios-ipa", {"MicDrop.ipa": self.write_ipa(ipa_path)})
        paths = release.stage("ios", self.artifacts, self.root / "ios-good", 42, 1, SHA, IDENTITY)
        self.assertEqual([p.name for p in paths], [
            "MicDrop-0.1.0-beta.1-ios-arm64-unsigned.ipa",
            "MicDrop-0.1.0-beta.1-ios-build.json",
        ])
        metadata = json.loads(paths[-1].read_text())
        self.assertEqual(metadata["bundle_id"], "com.maskarauder.micdrop")
        self.assertEqual(metadata["minimum_os"], "17.0")
        for overrides in (
            {"CFBundleShortVersionString": "0.2.0"},
            {"CFBundleVersion": "1"},
            {"MicDropVersionName": "0.1.0-beta.2"},
            {"MicDropRevision": "b" * 12},
        ):
            with self.subTest(overrides=overrides):
                shutil_dir = self.artifacts / "ios-ipa"
                if shutil_dir.exists():
                    for child in sorted(shutil_dir.rglob("*"), reverse=True):
                        if child.is_file():
                            child.unlink()
                        else:
                            child.rmdir()
                    shutil_dir.rmdir()
                folder = self.workspace / "ios-ipa"
                for child in sorted(folder.rglob("*"), reverse=True):
                    if child.is_file():
                        child.unlink()
                    else:
                        child.rmdir()
                folder.rmdir()
                self.retain("ios-ipa", {"MicDrop.ipa": self.write_ipa(ipa_path, **overrides)})
                with self.assertRaises(ValueError):
                    release.stage(
                        "ios", self.artifacts,
                        self.root / ("ios-bad-" + next(iter(overrides))),
                        42, 1, SHA, IDENTITY)

    def test_downloaded_ipa_can_be_uploaded_without_runner_retention(self):
        ipa_path = self.root / "downloaded.ipa"
        self.write_ipa(ipa_path)
        api = FakeGitHub()
        release.prepare(api, RUN, IDENTITY, NOTES)
        args = ["draft_release.py", "upload", "--platform", "ios", "--ios-ipa", str(ipa_path),
                "--run-id", "42", "--release-id", "7", "--output", str(self.root / "ios-upload")]
        with patch("sys.argv", args), patch.object(release, "GitHub", return_value=api), \
                patch.object(release, "read", return_value=IDENTITY), \
                patch.object(release, "artifact_root", side_effect=AssertionError("No VM artifacts for downloaded IPA")), \
                patch.dict(os.environ, {"GITHUB_REPOSITORY": api.repository, "GH_TOKEN": "test-only"}, clear=True):
            release.main()
        self.assertEqual({asset["name"] for asset in api.assets}, {
            "MicDrop-0.1.0-beta.1-ios-arm64-unsigned.ipa", "MicDrop-0.1.0-beta.1-ios-build.json"})
        metadata = json.loads((self.root / "ios-upload/MicDrop-0.1.0-beta.1-ios-build.json").read_text())
        self.assertEqual(metadata["ipa_provenance"], "downloaded; bundle identity checked locally")
        self.assertEqual(metadata["source_sha"], SHA)
        for overrides in ({"MicDropRevision": "b" * 12}, {"CFBundleVersion": "1"},
                          {"CFBundleShortVersionString": "0.2.0"}, {"MicDropVersionName": "0.1.0-beta.2"}):
            with self.subTest(overrides=overrides):
                self.write_ipa(ipa_path, **overrides)
                with self.assertRaises(ValueError):
                    release.stage("ios", None, self.root / ("download-bad-" + next(iter(overrides))),
                                  42, 1, SHA, IDENTITY, ios_ipa=ipa_path)

    def test_downloaded_ipa_is_rejected_for_other_platforms(self):
        with self.assertRaisesRegex(ValueError, "only supported for ios"):
            release.stage("android", self.artifacts, self.root / "wrong-platform", 42, 1, SHA, IDENTITY,
                          ios_ipa=self.root / "downloaded.ipa")

    def test_downloaded_ipa_can_be_staged_outside_a_runner(self):
        ipa = self.root / "downloaded.ipa"
        self.write_ipa(ipa)
        args = ["draft_release.py", "stage", "--platform", "ios", "--ios-ipa", str(ipa),
                "--run-id", "73", "--attempt", "4", "--sha", SHA, "--output", str(self.root / "offline-ios")]
        with patch("sys.argv", args), patch.object(release, "read", return_value=IDENTITY), \
                patch.object(release, "GitHub", side_effect=AssertionError("Offline stage must not call GitHub")), \
                patch.object(release, "artifact_root", side_effect=AssertionError("No runner environment")):
            release.main()
        self.assertEqual((self.root / "offline-ios/MicDrop-0.1.0-beta.1-ios-arm64-unsigned.ipa").read_bytes(),
                         ipa.read_bytes())
        meta = json.loads(next((self.root / "offline-ios").glob("*-ios-build.json")).read_bytes())
        self.assertEqual((meta["build_run_id"], meta["build_attempt"]), ("73", "4"))

    def test_ipa_build_identifies_its_own_run_and_refuses_different_retries(self):
        api = self._draft_for_finalization()
        ipa = self.root / "downloaded.ipa"
        self.write_ipa(ipa)
        args = ["draft_release.py", "upload", "--run-id", "42", "--release-id", "7",
                "--platform", "ios", "--ios-ipa", str(ipa), "--output", str(self.root / "first")]
        env = {"GITHUB_REPOSITORY": api.repository, "GH_TOKEN": "test-only",
               "IOS_RUN_ID": "73", "IOS_ATTEMPT": "4"}
        with patch.object(release, "GitHub", return_value=api), patch.object(release, "read", return_value=IDENTITY), \
                patch("sys.argv", args), patch.dict(os.environ, env, clear=True):
            release.main()
            meta = json.loads(next((self.root / "first").glob("*-ios-build.json")).read_bytes())
            self.assertEqual((meta["build_run_id"], meta["build_attempt"]), ("73", "4"))
            writes = list(api.writes)
            args[-1] = str(self.root / "retry")
            release.main()
            for key, value in (("IOS_RUN_ID", "74"), ("IOS_ATTEMPT", "5")):
                with self.subTest(key=key), patch.dict(os.environ, {key: value}):
                    args[-1] = str(self.root / key)
                    with self.assertRaisesRegex(ValueError, "Existing asset differs"):
                        release.main()
            self.assertEqual(api.writes, writes)

            output = self.root / "verified"
            args[1:] = ["finish", "--run-id", "42", "--release-id", "7", "--output", str(output),
                        "--ios-assets", "required"]
            for key, value in (("IOS_RUN_ID", "74"), ("IOS_ATTEMPT", "5"), ("IOS_ATTEMPT", ""), ("IOS_RUN_ID", "0")):
                with self.subTest(key=key, value=value), patch.dict(os.environ, {key: value}):
                    with self.assertRaisesRegex(ValueError, "iPhone"):
                        release.main()
                    self.assertFalse(output.exists())
                    self.assertEqual(api.writes, writes)
            release.main()
            manifest = json.loads((output / "release-manifest.json").read_bytes())
            self.assertEqual((manifest["build_run_id"], manifest["build_attempt"]), ("42", "1"))
            self.assertTrue(api.release["draft"])

    def test_ios_assets_cannot_be_added_after_manifest_finalization(self):
        api = FakeGitHub()
        release.prepare(api, RUN, IDENTITY, NOTES)
        api.assets.append({"name": "release-manifest.json", "state": "uploaded"})
        ipa = self.root / "MicDrop-0.1.0-beta.1-ios-arm64-unsigned.ipa"
        ipa.write_bytes(b"ipa")
        before = len(api.writes)
        with self.assertRaisesRegex(ValueError, "before finalization"):
            release.upload(api, 7, RUN, IDENTITY, ipa)
        self.assertEqual(len(api.writes), before)
        # An exact retry of an already included iPhone package remains harmless.
        api.assets.append({"name": ipa.name, "state": "uploaded", "digest": "sha256:" + release.digest(ipa),
                           "size": ipa.stat().st_size})
        release.upload(api, 7, RUN, IDENTITY, ipa)
        self.assertEqual(len(api.writes), before)

    def test_only_successful_main_builds_can_be_promoted(self):
        api = FakeGitHub()
        self.assertEqual(release.source_run(api, 42)[1], IDENTITY)
        for field, value in [("conclusion", "failure"), ("status", "in_progress"), ("event", "pull_request"),
                             ("head_branch", "feature/foo"), ("path", ".github/workflows/other.yml"),
                             ("head_repository", {"full_name": "other/MicDrop"})]:
            api.run = {**copy.deepcopy(RUN), field: value}
            with self.assertRaises(ValueError):
                release.source_run(api, 42)
        api.run = copy.deepcopy(RUN)
        api.tag = {"object": {"type": "commit", "sha": "b" * 40}}
        with self.assertRaises(ValueError):
            release.source_run(api, 42)
        self.assertEqual(api.writes, [])

    def test_draft_creation_and_rerun_do_not_publish_or_replace(self):
        api = FakeGitHub()
        draft = release.prepare(api, RUN, IDENTITY, NOTES)
        self.assertTrue(draft["draft"])
        self.assertTrue(draft["prerelease"])
        self.assertEqual(release.prepare(api, RUN, IDENTITY, NOTES)["id"], draft["id"])
        path = self.root / "asset.apk"
        path.write_bytes(b"original")
        release.upload(api, 7, RUN, IDENTITY, path)
        release.upload(api, 7, RUN, IDENTITY, path)
        self.assertEqual(len(api.assets), 1)
        path.write_bytes(b"changed")
        with self.assertRaises(ValueError):
            release.upload(api, 7, RUN, IDENTITY, path)
        api.release["draft"] = False
        with self.assertRaises(ValueError):
            release.prepare(api, RUN, IDENTITY, NOTES)
        with self.assertRaises(ValueError):
            release.upload(api, 7, RUN, IDENTITY, path)
        self.assertFalse(any(method == "DELETE" for method, _, _ in api.writes))

    def test_incomplete_or_different_source_draft_is_not_finalized(self):
        api = FakeGitHub()
        release.prepare(api, RUN, IDENTITY, NOTES)
        with self.assertRaises(ValueError):
            release.finish(api, 7, RUN, IDENTITY, NOTES, self.root / "finish")
        with self.assertRaises(ValueError):
            release.owned_draft(api, 7, {**RUN, "head_sha": "b" * 40}, IDENTITY)
        self.assertTrue(api.release["body"].startswith(release.marker(RUN)))
        self.assertIn("INCOMPLETE", api.release["body"])

    def make_unix_tarball(self, platform):
        stage_dir = self.root / f"stage-{platform}"
        if stage_dir.exists():
            for child in sorted(stage_dir.rglob("*"), reverse=True):
                child.unlink() if child.is_file() else child.rmdir()
            stage_dir.rmdir()
        stage_dir.mkdir(parents=True)
        exe = stage_dir / "micdrop-host"
        if platform == "linux-x64":
            exe.write_bytes(test_package_unix_host.fake_elf_x64(package_unix_host.ET_DYN))
            lib = stage_dir / "libmicdrop_rtc.so"
            lib.write_bytes(test_package_unix_host.fake_elf_x64(package_unix_host.ET_DYN))
        else:
            exe.write_bytes(test_macos_app_bundle.make_macho(macos_app_bundle.MH_EXECUTE))
            lib = stage_dir / "libmicdrop_rtc.dylib"
            lib.write_bytes(test_macos_app_bundle.make_macho(macos_app_bundle.MH_DYLIB))
        exe.chmod(0o755)
        lib.chmod(0o755)
        for notice in test_package_unix_host.CLI_HOST_NOTICES:
            (stage_dir / notice).write_text(f"{notice}\n", encoding="utf-8")
        out_tar = self.root / f"MicDrop-{platform}-host.tar.gz"
        package_unix_host.package_host_tarball(stage_dir, out_tar, platform=platform)
        return out_tar.read_bytes()

    def _suffix_payload(self, suffix, *, win_signed=False, mac_notarized=False, mac_dev_id=False):
        if suffix.endswith("-build.json"):
            platform = suffix[1 : -len("-build.json")]
            return build_manifest_bytes(
                platform,
                win_signed=win_signed,
                mac_notarized=mac_notarized,
                mac_dev_id=mac_dev_id,
            )
        return suffix.encode("utf-8")

    def make_macos_app_zip(self, *, revision=SHA[:12], identity=IDENTITY, stapled=False):
        src_dir = self.root / "macos-src"
        src_dir.mkdir(exist_ok=True)
        exe = src_dir / "MicDrop"
        dylib = src_dir / "libmicdrop_rtc.dylib"
        notice = src_dir / "WEBRTC-NOTICE.txt"
        versions = src_dir / "WEBRTC-VERSIONS.txt"
        exe.write_bytes(test_macos_app_bundle.make_macho(macos_app_bundle.MH_EXECUTE))
        dylib.write_bytes(test_macos_app_bundle.make_macho(macos_app_bundle.MH_DYLIB))
        notice.write_text("WebRTC notice\n", encoding="utf-8")
        versions.write_text("webrtc=m137\n", encoding="utf-8")
        app_out = self.root / "macos-build" / "MicDrop.app"
        zip_out = self.root / "macos-dist" / "MicDrop-macos-arm64-app.zip"
        macos_app_bundle.build_app_bundle(
            exe, dylib, notice, versions, app_out,
            revision=revision, shared_identity=identity,
        )
        if stapled:
            (app_out / "Contents" / "CodeResources").write_bytes(b"stapled-ticket")
        macos_app_bundle.zip_app_bundle(
            app_out, zip_out,
            revision=revision, shared_identity=identity,
        )
        return zip_out.read_bytes()

    def test_linux_draft_rejects_an_incorrect_launch_command(self):
        # A stale help file can have a valid mode, size and artifact checksum.
        guide = package_unix_host._launch_guide("linux-x64", "14.2")
        old = guide.replace(b"./micdrop-host desktop", b"./micdrop-host version")
        self.assertNotEqual(guide, old)
        self.assertEqual(len(guide), len(old))
        with patch.object(package_unix_host, "_launch_guide", return_value=old):
            package = self.make_unix_tarball("linux-x64")
        self.retain("linux-x64-host", {"MicDrop-linux-x64-host.tar.gz": package})
        with self.assertRaisesRegex(ValueError, "README.txt"):
            release.stage("linux", self.artifacts, self.root / "wrong-help", 42, 1, SHA, IDENTITY,
                          lambda args: json.dumps({**IDENTITY, "revision": SHA, "modified": False, "platform": "linux/amd64"}))

    def test_linux_host_tarball_and_version_are_inspected(self):
        self.retain("linux-x64-host", {"MicDrop-linux-x64-host.tar.gz": self.make_unix_tarball("linux-x64")})

        def linux_command(args):
            exe_path = Path(args[0])
            self.assertTrue(exe_path.is_file())
            self.assertTrue((exe_path.parent / "libmicdrop_rtc.so").is_file())
            return json.dumps({**IDENTITY, "revision": SHA, "modified": False, "platform": "linux/amd64"})

        paths = release.stage("linux", self.artifacts, self.root / "linux-good", 42, 1, SHA, IDENTITY, linux_command)
        self.assertEqual([p.name for p in paths], [
            "MicDrop-0.1.0-beta.1-linux-x64-host.tar.gz",
            "MicDrop-0.1.0-beta.1-linux-build.json",
        ])
        metadata = json.loads(paths[-1].read_text())
        self.assertEqual(metadata["signing"], "unsigned Linux x64 CLI and GTK3 desktop bundle")
        with self.assertRaisesRegex(ValueError, "Embedded Linux build identity mismatch"):
            release.stage("linux", self.artifacts, self.root / "linux-bad-rev", 42, 1, SHA, IDENTITY,
                          lambda args: json.dumps({**IDENTITY, "revision": "b" * 40, "modified": False, "platform": "linux/amd64"}))

    def _replace_retained_macos_app(self, **zip_kwargs):
        for folder in (self.artifacts / "macos-arm64-app", self.workspace / "macos-arm64-app"):
            if folder.exists():
                for child in sorted(folder.rglob("*"), reverse=True):
                    child.unlink() if child.is_file() else child.rmdir()
                folder.rmdir()
        self.retain("macos-arm64-app", {"MicDrop-macos-arm64-app.zip": self.make_macos_app_zip(**zip_kwargs)})

    def test_run_command_returns_stderr_only_when_stdout_is_empty(self):
        import sys

        stderr_only = release.run_command(
            [sys.executable, "-c", "import sys; sys.stderr.write('Signature=adhoc\\nTeamIdentifier=not set\\n')"]
        )
        self.assertEqual(stderr_only, "Signature=adhoc\nTeamIdentifier=not set\n")
        both = release.run_command(
            [sys.executable, "-c", "import sys; sys.stdout.write('{\"ok\":true}'); sys.stderr.write('warning\\n')"]
        )
        self.assertEqual(both, '{"ok":true}')

    def test_macos_app_and_cli_host_are_inspected(self):
        self.retain("macos-arm64-app", {"MicDrop-macos-arm64-app.zip": self.make_macos_app_zip(stapled=True)})
        self.retain("macos-arm64-host", {"MicDrop-macos-arm64-host.tar.gz": self.make_unix_tarball("macos-arm64")})

        dev_id_details = (
            "Executable=/tmp/MicDrop\n"
            "CodeDirectory v=20500 size=1024 flags=0x10000(runtime) hashes=10+5 location=embedded\n"
            "Authority=Developer ID Application: Noah Seymour (ABCDE12345)\n"
            "Authority=Developer ID Certification Authority\n"
            "Authority=Apple Root CA\n"
            "Timestamp=Nov 13, 2026 at 3:40:12 PM\n"
            "TeamIdentifier=ABCDE12345\n"
        )
        adhoc_details = (
            "Executable=/tmp/MicDrop\n"
            "CodeDirectory v=20400 size=1024 flags=0x2(adhoc) hashes=10+3 location=embedded\n"
            "Signature=adhoc\n"
            "TeamIdentifier=not set\n"
        )

        def make_macos_cmd(details_for_target, *, embed_modified=False, verify_log=None, stapler_log=None):
            def _cmd(args):
                if args[0] == "codesign" and "--verify" in args:
                    targets = [Path(a) for a in args[1:] if not str(a).startswith("-")]
                    for target in targets:
                        self.assertTrue(target.exists(), target)
                    if verify_log is not None:
                        verify_log.append([t.name for t in targets])
                    return ""
                if args[:3] == ["codesign", "-dv", "--verbose=4"]:
                    target = Path(args[3])
                    self.assertTrue(target.exists(), target)
                    return details_for_target(target) if callable(details_for_target) else details_for_target
                if args[:3] == ["xcrun", "stapler", "validate"]:
                    if stapler_log is not None:
                        stapler_log.append(Path(args[3]).name)
                    return ""
                exe_path = Path(args[0])
                self.assertTrue(exe_path.is_file())
                return json.dumps({**IDENTITY, "revision": SHA, "modified": embed_modified, "platform": "darwin/arm64"})

            return _cmd

        # 1. Developer ID signed + stapled notarization ticket.
        verify_targets = []
        stapler_targets = []
        paths = release.stage(
            "macos", self.artifacts, self.root / "macos-good", 42, 1, SHA, IDENTITY,
            make_macos_cmd(dev_id_details, verify_log=verify_targets, stapler_log=stapler_targets),
        )
        self.assertEqual([p.name for p in paths], [
            "MicDrop-0.1.0-beta.1-macos-arm64-app.zip",
            "MicDrop-0.1.0-beta.1-macos-arm64-host.tar.gz",
            "MicDrop-0.1.0-beta.1-macos-build.json",
        ])
        self.assertEqual(verify_targets, [["MicDrop.app"], ["libmicdrop_rtc.dylib", "micdrop-host"]])
        self.assertEqual(stapler_targets, ["MicDrop.app"])
        metadata = json.loads(paths[-1].read_text())
        self.assertEqual(metadata["bundle_id"], "com.maskarauder.micdrop.mac")
        self.assertEqual(metadata["minimum_os"], "14.2")
        self.assertIs(metadata["developer_id_signed"], True)
        self.assertIs(metadata["notarized"], True)
        self.assertEqual(metadata["signer_authority"], "Developer ID Application: Noah Seymour (ABCDE12345)")
        self.assertEqual(metadata["team_id"], "ABCDE12345")
        self.assertEqual(
            metadata["signing"],
            "Developer ID signed and Apple-notarized macOS arm64 app bundle and CLI host",
        )

        # Ad-hoc signed bundle with a stapled ticket is impossible and must be rejected.
        with self.assertRaisesRegex(ValueError, "cannot carry a stapled notarization ticket"):
            release.stage(
                "macos", self.artifacts, self.root / "macos-adhoc-stapled", 42, 1, SHA, IDENTITY,
                make_macos_cmd(adhoc_details),
            )

        # 2. Developer ID signed WITHOUT notarization (unstapled) must NOT be labeled ad-hoc.
        self._replace_retained_macos_app(stapled=False)
        unstapled_stapler_calls = []
        dev_only_paths = release.stage(
            "macos", self.artifacts, self.root / "macos-dev-id-unnotarized", 42, 1, SHA, IDENTITY,
            make_macos_cmd(dev_id_details, stapler_log=unstapled_stapler_calls),
        )
        self.assertEqual(unstapled_stapler_calls, [])
        dev_only_meta = json.loads(dev_only_paths[-1].read_text())
        self.assertIs(dev_only_meta["developer_id_signed"], True)
        self.assertIs(dev_only_meta["notarized"], False)
        self.assertEqual(dev_only_meta["signer_authority"], "Developer ID Application: Noah Seymour (ABCDE12345)")
        self.assertEqual(dev_only_meta["team_id"], "ABCDE12345")
        self.assertEqual(
            dev_only_meta["signing"],
            "Developer ID signed macOS arm64 app bundle and CLI host (not notarized)",
        )
        self.assertNotIn("ad-hoc", dev_only_meta["signing"].lower())

        # 3. Ad-hoc signed WITHOUT notarization.
        adhoc_stapler_calls = []
        adhoc_paths = release.stage(
            "macos", self.artifacts, self.root / "macos-adhoc", 42, 1, SHA, IDENTITY,
            make_macos_cmd(adhoc_details, stapler_log=adhoc_stapler_calls),
        )
        self.assertEqual(adhoc_stapler_calls, [])
        adhoc_meta = json.loads(adhoc_paths[-1].read_text())
        self.assertIs(adhoc_meta["developer_id_signed"], False)
        self.assertIs(adhoc_meta["notarized"], False)
        self.assertNotIn("signer_authority", adhoc_meta)
        self.assertNotIn("team_id", adhoc_meta)
        self.assertEqual(adhoc_meta["signing"], "ad-hoc signed macOS arm64 app bundle and CLI host")

        # 4. Invalid or inconsistent macOS signature combinations are rejected.
        bad_sig_cases = [
            (
                "mixed_adhoc_cli",
                lambda t: adhoc_details if t.name == "micdrop-host" else dev_id_details,
                "Inconsistent macOS code-signing state",
            ),
            (
                "missing_runtime",
                dev_id_details.replace("flags=0x10000(runtime)", "flags=0x0(none)"),
                "missing Hardened Runtime",
            ),
            (
                "missing_timestamp",
                dev_id_details.replace("Timestamp=Nov 13, 2026 at 3:40:12 PM\n", ""),
                "missing a secure timestamp",
            ),
            (
                "mismatched_team",
                lambda t: dev_id_details.replace("TeamIdentifier=ABCDE12345", "TeamIdentifier=ZYXWV98765")
                if t.name == "micdrop-host"
                else dev_id_details,
                "Mismatched Developer ID signer identity",
            ),
            (
                "wrong_cert_type",
                dev_id_details.replace("Authority=Developer ID Application:", "Authority=Apple Development:"),
                "Unsupported macOS signing authority",
            ),
        ]
        for label, details_spec, pattern in bad_sig_cases:
            with self.subTest(label=label), self.assertRaisesRegex(ValueError, pattern):
                release.stage(
                    "macos", self.artifacts, self.root / f"macos-bad-{label}", 42, 1, SHA, IDENTITY,
                    make_macos_cmd(details_spec),
                )

        with self.assertRaisesRegex(ValueError, "Embedded macOS build identity mismatch"):
            release.stage(
                "macos", self.artifacts, self.root / "macos-bad-embed", 42, 1, SHA, IDENTITY,
                make_macos_cmd(adhoc_details, embed_modified=True),
            )
        # Also verify Info.plist revision mismatch is rejected before command execution.
        self._replace_retained_macos_app(revision="b" * 12)
        with self.assertRaisesRegex(ValueError, "MicDropRevision"):
            release.stage(
                "macos", self.artifacts, self.root / "macos-bad-plist", 42, 1, SHA, IDENTITY,
                make_macos_cmd(adhoc_details),
            )

    def test_complete_draft_gets_verified_checksums_but_remains_unpublished(self):
        api = FakeGitHub()
        release.prepare(api, RUN, IDENTITY, NOTES)
        self.assertIn(
            "Package signing: pending package verification during draft assembly.",
            api.release["body"],
        )
        self.assertNotIn("Authenticode-signed", api.release["body"])
        self.assertNotIn("Apple-notarized", api.release["body"])
        for suffix in REQUIRED_SUFFIXES:
            if suffix.startswith("-linux"):
                continue
            path = self.root / ("MicDrop-" + IDENTITY["version"] + suffix)
            path.write_bytes(self._suffix_payload(suffix))
            release.upload(api, 7, RUN, IDENTITY, path)
        with self.assertRaisesRegex(ValueError, "missing or unexpected assets"):
            release.finish(api, 7, RUN, IDENTITY, NOTES, self.root / "missing-linux")
        for suffix in REQUIRED_SUFFIXES:
            if not suffix.startswith("-linux"):
                continue
            path = self.root / ("MicDrop-" + IDENTITY["version"] + suffix)
            path.write_bytes(self._suffix_payload(suffix))
            release.upload(api, 7, RUN, IDENTITY, path)
        release.finish(api, 7, RUN, IDENTITY, NOTES, self.root / "done")
        self.assertTrue(api.release["draft"])
        self.assertEqual(api.release["tag_name"], "v" + IDENTITY["version"])
        self.assertNotIn("INCOMPLETE", api.release["body"])
        # Unsigned Windows + ad-hoc macOS builds must NEVER claim Authenticode signing or Apple notarization.
        self.assertIn("Windows x64 packages are unsigned", api.release["body"])
        self.assertIn(
            "macOS arm64 (`com.maskarauder.micdrop.mac`) is ad-hoc signed without Apple notarization",
            api.release["body"],
        )
        self.assertNotIn("Authenticode-signed", api.release["body"])
        self.assertNotIn("Apple-notarized", api.release["body"])
        self.assertEqual(len(api.assets), len(REQUIRED_SUFFIXES) + 2)
        self.assertEqual(len((self.root / "done/SHA256SUMS").read_text().splitlines()), len(REQUIRED_SUFFIXES) + 1)
        assets = copy.deepcopy(api.assets)
        self.assertEqual(release.prepare(api, RUN, IDENTITY, NOTES)["id"], 7)
        release.finish(api, 7, RUN, IDENTITY, NOTES, self.root / "repeat")
        self.assertEqual(api.assets, assets)
        self.assertEqual([path for method, path, _ in api.writes if method == "POST"].count("/releases"), 1)
        api.release["body"] += "\nManual reviewer notes"
        with self.assertRaises(ValueError):
            release.finish(api, 7, RUN, IDENTITY, NOTES, self.root / "edited")

    def _draft_for_finalization(self):
        api = FakeGitHub()
        release.prepare(api, RUN, IDENTITY, NOTES)
        for suffix in REQUIRED_SUFFIXES:
            path = self.root / ("MicDrop-" + IDENTITY["version"] + suffix)
            path.write_bytes(self._suffix_payload(suffix))
            release.upload(api, 7, RUN, IDENTITY, path)
        return api

    def test_finish_requires_the_iphone_selection_before_writing_checksums_or_notes(self):
        for present in (False, True):
            with self.subTest(present=present):
                api = self._draft_for_finalization()
                if present:
                    for suffix in ("-ios-arm64-unsigned.ipa", "-ios-build.json"):
                        path = self.root / ("MicDrop-" + IDENTITY["version"] + suffix)
                        path.write_bytes(self._suffix_payload(suffix))
                        release.upload(api, 7, RUN, IDENTITY, path)
                writes = list(api.writes)
                output = self.root / f"finish-{present}"
                summary = self.root / f"summary-{present}.md"
                args = ["draft_release.py", "finish", "--run-id", "42", "--release-id", "7",
                        "--output", str(output), "--ios-assets", "absent" if present else "required"]
                env = {"GITHUB_REPOSITORY": api.repository, "GH_TOKEN": "test-only",
                       "GITHUB_STEP_SUMMARY": str(summary)}
                with patch("sys.argv", args), patch.object(release, "GitHub", return_value=api), \
                        patch.object(release, "source_run", return_value=(RUN, IDENTITY, NOTES)), \
                        patch.dict(os.environ, env, clear=True):
                    with self.assertRaisesRegex(ValueError, "iPhone assets"):
                        release.main()
                    self.assertEqual(writes, api.writes)
                    self.assertFalse(output.exists())
                    self.assertFalse(summary.exists())

                    args[-1] = "required" if present else "absent"
                    # Source checkouts predating the IPA run fix wrote the desktop run instead.
                    with patch.dict(os.environ, {"IOS_RUN_ID": "73", "IOS_ATTEMPT": "4"} if present else {}):
                        release.main()
                    if present:
                        self.assertIn("iPhone run 73 (attempt 4)", summary.read_text(encoding="utf-8"))
                self.assertTrue(api.release["draft"])
                self.assertIn("Packages verified", api.release["body"])
                manifest = json.loads((output / "release-manifest.json").read_text(encoding="utf-8"))
                self.assertEqual(any(a["name"].endswith(".ipa") for a in manifest["assets"]), present)

    def test_finish_summary_guides_manual_publication_without_changing_draft_flags(self):
        for ver in ("0.1.8", "0.1.9-rc.1"):
            with self.subTest(ver=ver), patch.dict(IDENTITY, version=ver):
                api = self._draft_for_finalization()
                summary = self.root / f"summary-{ver}.md"
                summary.write_text("Prior checks\n", encoding="utf-8")
                args = ["draft_release.py", "finish", "--run-id", "42", "--release-id", "7",
                        "--output", str(self.root / f"done-{ver}")]
                env = {"GITHUB_REPOSITORY": api.repository, "GH_TOKEN": "test-only",
                       "GITHUB_STEP_SUMMARY": str(summary)}
                with patch("sys.argv", args), patch.object(release, "GitHub", return_value=api), \
                        patch.object(release, "source_run", return_value=(RUN, IDENTITY, NOTES)), \
                        patch.dict(os.environ, env):
                    missing = api.assets.pop()
                    with self.assertRaisesRegex(ValueError, "missing or unexpected assets"):
                        release.main()
                    self.assertEqual(summary.read_text(encoding="utf-8"), "Prior checks\n")
                    api.assets.append(missing)
                    release.main()
                self.assertIs(api.release["draft"], True)
                self.assertIs(api.release["prerelease"], True)
                self.assertEqual(api.release["make_latest"], "false")
                review = summary.read_text(encoding="utf-8")
                self.assertTrue(review.startswith("Prior checks\n"))
                self.assertIn(ver, review)
                self.assertIn("Latest", review)
                if "-" in ver:
                    self.assertIn("keep the prerelease", review)
                    self.assertNotIn("clear the prerelease", review)
                else:
                    self.assertIn("clear the prerelease", review)
                    self.assertIn("release-manifest.json", review)

    def test_finish_observes_installed_updater_size_limit_for_stable_releases(self):
        limit = 128 * 1024 * 1024
        for ver, size, valid in (("0.1.0", 0, False), ("0.1.0", limit, True), ("0.1.0", limit + 1, False),
                                 ("0.1.0-beta.1", limit + 1, True)):
            with self.subTest(ver=ver, size=size), patch.dict(IDENTITY, version=ver):
                api = self._draft_for_finalization()
                # The desktop updater checks the optional iPhone record too. Simulate
                # its listing and matching build JSON without allocating a large IPA.
                ipa = {"name": f"MicDrop-{ver}-ios-arm64-unsigned.ipa", "bytes": size, "sha256": "a" * 64}
                api.assets.append({"name": ipa["name"], "size": size, "state": "uploaded",
                                   "digest": "sha256:" + ipa["sha256"]})
                path = self.root / f"MicDrop-{ver}-ios-build.json"
                path.write_bytes(build_manifest_bytes("ios", overrides={
                    "assets": [ipa], "build_run_id": "99", "build_attempt": "2"}))
                release.upload(api, 7, RUN, IDENTITY, path)
                out = self.root / f"size-{ver}-{size}"
                if valid:
                    release.finish(api, 7, RUN, IDENTITY, NOTES, out)
                else:
                    writes = len(api.writes)
                    with self.assertRaisesRegex(ValueError, "asset size"):
                        release.finish(api, 7, RUN, IDENTITY, NOTES, out)
                    self.assertEqual(len(api.writes), writes)

    def test_finish_rechecks_packages_and_notes_before_marking_verified(self):
        upload = release.upload
        for edit in ("package", "sums", "removed", "notes"):
            with self.subTest(edit=edit):
                api = self._draft_for_finalization()

                def race(api, release_id, run, identity, path):
                    upload(api, release_id, run, identity, path)
                    if path.name == "SHA256SUMS":
                        if edit == "notes":
                            api.release["body"] += "\nReviewer comment"
                        elif edit == "removed":
                            api.assets.pop()
                        else:
                            api.assets[0 if edit == "package" else -1]["digest"] = "sha256:" + "c" * 64

                with patch.object(release, "upload", side_effect=race), self.assertRaisesRegex(ValueError, "changed"):
                    release.finish(api, 7, RUN, IDENTITY, NOTES, self.root / edit)
                self.assertIn("INCOMPLETE", api.release["body"])
                self.assertFalse(any(method == "PATCH" for method, _, _ in api.writes))

    def test_release_notes_report_signed_and_notarized_only_when_verified(self):
        api = FakeGitHub()
        release.prepare(api, RUN, IDENTITY, NOTES)
        signed_dir = self.root / "signed-upload"
        signed_dir.mkdir()
        for suffix in REQUIRED_SUFFIXES:
            path = signed_dir / ("MicDrop-" + IDENTITY["version"] + suffix)
            path.write_bytes(self._suffix_payload(suffix, win_signed=True, mac_notarized=True))
            release.upload(api, 7, RUN, IDENTITY, path)
        release.finish(api, 7, RUN, IDENTITY, NOTES, self.root / "finish-signed")
        self.assertIn(
            "Windows x64 (`MicDrop.exe`, `micdrop_rtc.dll`, and setup/uninstaller) is Authenticode-signed and timestamped",
            api.release["body"],
        )
        self.assertIn(
            "macOS arm64 (`com.maskarauder.micdrop.mac`) is Developer ID signed and Apple-notarized",
            api.release["body"],
        )
        self.assertIn("no iPhone `.ipa` is attached to this draft", api.release["body"])

        # Developer ID signed macOS without notarization must be reported accurately (neither ad-hoc nor notarized).
        dev_id_api = FakeGitHub()
        release.prepare(dev_id_api, RUN, IDENTITY, NOTES)
        dev_id_dir = self.root / "dev-id-upload"
        dev_id_dir.mkdir()
        for suffix in REQUIRED_SUFFIXES:
            path = dev_id_dir / ("MicDrop-" + IDENTITY["version"] + suffix)
            path.write_bytes(self._suffix_payload(suffix, win_signed=True, mac_notarized=False, mac_dev_id=True))
            release.upload(dev_id_api, 7, RUN, IDENTITY, path)
        release.finish(dev_id_api, 7, RUN, IDENTITY, NOTES, self.root / "finish-dev-id")
        self.assertIn(
            "macOS arm64 (`com.maskarauder.micdrop.mac`) is Developer ID signed without Apple notarization",
            dev_id_api.release["body"],
        )
        self.assertNotIn("ad-hoc", dev_id_api.release["body"].lower())
        self.assertNotIn("Apple-notarized", dev_id_api.release["body"])

        # Contradictory signing flags vs descriptions are rejected during finish().
        for label, bad_platform, overrides, pattern in (
            (
                "wrong_sha",
                "windows",
                {"source_sha": "b" * 40},
                "Build manifest identity or signing metadata mismatch",
            ),
            (
                "notarized_but_not_dev_id",
                "macos",
                {"developer_id_signed": False, "notarized": True, "signing": "Developer ID signed and Apple-notarized macOS arm64 app bundle and CLI host"},
                "Inconsistent macOS signing metadata",
            ),
            (
                "dev_id_flag_with_adhoc_text",
                "macos",
                {"developer_id_signed": True, "notarized": False, "signing": "ad-hoc signed macOS arm64 app bundle and CLI host"},
                "Unrecognized or inconsistent macOS signing metadata",
            ),
            (
                "win_false_flag_with_signed_text",
                "windows",
                {"authenticode_signed": False, "signing": "Authenticode-signed and timestamped Windows x64 installer and portable payload"},
                "Unrecognized or inconsistent Windows signing metadata",
            ),
        ):
            with self.subTest(label=label):
                bad_api = FakeGitHub()
                release.prepare(bad_api, RUN, IDENTITY, NOTES)
                bad_dir = self.root / f"bad-manifest-{label}"
                bad_dir.mkdir()
                for suffix in REQUIRED_SUFFIXES:
                    path = bad_dir / ("MicDrop-" + IDENTITY["version"] + suffix)
                    if suffix == f"-{bad_platform}-build.json":
                        path.write_bytes(build_manifest_bytes(bad_platform, overrides=overrides))
                    else:
                        path.write_bytes(self._suffix_payload(suffix))
                    release.upload(bad_api, 7, RUN, IDENTITY, path)
                with self.assertRaisesRegex(ValueError, pattern):
                    release.finish(bad_api, 7, RUN, IDENTITY, NOTES, self.root / f"finish-bad-{label}")

    def test_finish_rejects_assets_mismatching_build_manifest(self):
        prefix = "MicDrop-" + IDENTITY["version"]
        for label, mutate_package, manifest_overrides in (
            ("digest_mismatch", True, None),
            ("missing_assets", False, {"assets": None}),
            (
                "size_mismatch",
                False,
                {
                    "assets": [
                        {
                            "name": prefix + "-windows-x64-setup.exe",
                            "bytes": 999999,
                            "sha256": hashlib.sha256(b"-windows-x64-setup.exe").hexdigest(),
                        },
                        {
                            "name": prefix + "-windows-x64-portable.zip",
                            "bytes": len(b"-windows-x64-portable.zip"),
                            "sha256": hashlib.sha256(b"-windows-x64-portable.zip").hexdigest(),
                        },
                    ]
                },
            ),
            ("empty_assets", False, {"assets": []}),
            (
                "duplicate_asset",
                False,
                {
                    "assets": [
                        {
                            "name": prefix + "-windows-x64-setup.exe",
                            "bytes": len(b"-windows-x64-setup.exe"),
                            "sha256": hashlib.sha256(b"-windows-x64-setup.exe").hexdigest(),
                        },
                        {
                            "name": prefix + "-windows-x64-setup.exe",
                            "bytes": len(b"-windows-x64-setup.exe"),
                            "sha256": hashlib.sha256(b"-windows-x64-setup.exe").hexdigest(),
                        },
                    ]
                },
            ),
        ):
            with self.subTest(label=label):
                api = FakeGitHub()
                release.prepare(api, RUN, IDENTITY, NOTES)
                upload_dir = self.root / f"asset-mismatch-{label}"
                upload_dir.mkdir()
                for suffix in REQUIRED_SUFFIXES:
                    path = upload_dir / (prefix + suffix)
                    if suffix == "-windows-x64-setup.exe" and mutate_package:
                        path.write_bytes(b"different-setup-bytes")
                    elif suffix == "-windows-build.json" and manifest_overrides is not None:
                        overrides = dict(manifest_overrides)
                        if overrides.get("assets") is None:
                            raw = json.loads(build_manifest_bytes("windows").decode("utf-8"))
                            raw.pop("assets", None)
                            path.write_bytes((json.dumps(raw, indent=2, sort_keys=True) + "\n").encode("utf-8"))
                        else:
                            path.write_bytes(build_manifest_bytes("windows", overrides=overrides))
                    else:
                        path.write_bytes(self._suffix_payload(suffix))
                    release.upload(api, 7, RUN, IDENTITY, path)
                with self.assertRaisesRegex(ValueError, "(?i)build manifest"):
                    release.finish(api, 7, RUN, IDENTITY, NOTES, self.root / f"finish-mismatch-{label}")

    def test_github_asset_bytes_follows_signed_redirect_without_forwarding_token(self):
        payload = b'{"schema":1}'
        digest_hex = hashlib.sha256(payload).hexdigest()
        asset = {
            "id": 321,
            "name": "MicDrop-0.1.0-beta.1-windows-build.json",
            "state": "uploaded",
            "size": len(payload),
            "digest": "sha256:" + digest_hex,
        }
        seen_requests = []
        redirect_url = {"value": "https://objects.githubusercontent.com/github-production-release-asset/blob?sig=1"}

        class _FakeResp:
            def __init__(self, body):
                self._buf = io.BytesIO(body)

            def read(self, size=-1):
                return self._buf.read(size)

            def __enter__(self):
                return self

            def __exit__(self, exc_type, exc, tb):
                return False

        def fake_build_opener(*handlers):
            class _Opener:
                def open(self, req, timeout=60):
                    seen_requests.append((req.full_url, dict(req.header_items())))
                    if req.full_url.startswith("https://api.github.com/"):
                        for handler in handlers:
                            if hasattr(handler, "location"):
                                handler.redirect_request(
                                    req, None, 302, "Found", {}, redirect_url["value"]
                                )
                        raise urllib.error.HTTPError(
                            req.full_url, 302, "Found", {"Location": redirect_url["value"]}, None
                        )
                    return _FakeResp(payload)

            return _Opener()

        gh = release.GitHub("test/MicDrop", "ghs_super_secret_token")
        with patch("urllib.request.build_opener", side_effect=fake_build_opener):
            out = gh.asset_bytes(asset)
            self.assertEqual(out, payload)
            self.assertEqual(len(seen_requests), 2)
            self.assertEqual(
                seen_requests[0][0],
                "https://api.github.com/repos/test/MicDrop/releases/assets/321",
            )
            self.assertEqual(seen_requests[0][1].get("Authorization"), "Bearer ghs_super_secret_token")
            # Redirected download to objects.githubusercontent.com must NEVER receive Authorization!
            self.assertNotIn("Authorization", seen_requests[1][1])

            # Untrusted redirect origins are rejected without fetching.
            redirect_url["value"] = "https://evil.example.com/steal"
            with self.assertRaisesRegex(ValueError, "Unexpected redirect origin"):
                gh.asset_bytes(asset)

            # SHA-256 mismatch is rejected.
            redirect_url["value"] = "https://objects.githubusercontent.com/github-production-release-asset/blob"
            bad_asset = {**asset, "digest": "sha256:" + "0" * 64}
            with self.assertRaisesRegex(ValueError, "SHA-256 verification"):
                gh.asset_bytes(bad_asset)

    def test_finalization_rejects_an_unexpected_returned_tag(self):
        api = FakeGitHub()
        release.prepare(api, RUN, IDENTITY, NOTES)
        tag_dir = self.root / "tag-upload"
        tag_dir.mkdir()
        for suffix in REQUIRED_SUFFIXES:
            path = tag_dir / ("MicDrop-" + IDENTITY["version"] + suffix)
            path.write_bytes(self._suffix_payload(suffix))
            release.upload(api, 7, RUN, IDENTITY, path)
        request = api.request

        def reset_tag(method, path, data=None, file=None):
            response = request(method, path, data, file)
            if method == "PATCH":
                response["tag_name"] = "untagged-test"
            return response

        with patch.object(api, "request", side_effect=reset_tag):
            with self.assertRaisesRegex(ValueError, "tag changed"):
                release.finish(api, 7, RUN, IDENTITY, NOTES, self.root / "unexpected-tag")

    def test_optional_ios_assets_are_included_only_when_complete(self):
        api = FakeGitHub()
        release.prepare(api, RUN, IDENTITY, NOTES)
        for suffix in [*REQUIRED_SUFFIXES, "-ios-arm64-unsigned.ipa"]:
            path = self.root / ("MicDrop-" + IDENTITY["version"] + suffix)
            path.write_bytes(self._suffix_payload(suffix))
            release.upload(api, 7, RUN, IDENTITY, path)
        with self.assertRaisesRegex(ValueError, "missing or unexpected assets"):
            release.finish(api, 7, RUN, IDENTITY, NOTES, self.root / "half-ios")
        ios_meta = self.root / ("MicDrop-" + IDENTITY["version"] + "-ios-build.json")
        ios_meta.write_bytes(build_manifest_bytes("ios"))
        release.upload(api, 7, RUN, IDENTITY, ios_meta)
        release.finish(api, 7, RUN, IDENTITY, NOTES, self.root / "with-ios")
        self.assertEqual(len(api.assets), len(REQUIRED_SUFFIXES) + 4)
        self.assertEqual(len((self.root / "with-ios/SHA256SUMS").read_text().splitlines()), len(REQUIRED_SUFFIXES) + 3)
        self.assertIn(
            "the included iPhone `.ipa` (`com.maskarauder.micdrop`) is unsigned for Apple ID sideloading",
            api.release["body"],
        )
        manifest = json.loads((self.root / "with-ios/release-manifest.json").read_text())
        self.assertIn("MicDrop-0.1.0-beta.1-ios-arm64-unsigned.ipa", [a["name"] for a in manifest["assets"]])
        self.assertIn("MicDrop-0.1.0-beta.1-ios-build.json", [a["name"] for a in manifest["assets"]])

    def _prepare_ios(self, api, ios_run_id, ios_run):
        output = self.root / "ios-output.txt"
        request = api.request

        def route(method, path, *args, **kwargs):
            if method == "GET" and path.startswith("/actions/runs/") and path != "/actions/runs/42":
                self.assertTrue(ios_run_id)
                self.assertEqual(path, "/actions/runs/73")
                return ios_run
            return request(method, path, *args, **kwargs)

        args = ["draft_release.py", "prepare", "--run-id", "42", "--ios-run-id", ios_run_id]
        with patch("sys.argv", args), patch.object(release, "GitHub", return_value=api), \
                patch.object(api, "request", side_effect=route), \
                patch.dict(os.environ, {"GITHUB_REPOSITORY": api.repository, "GH_TOKEN": "test-only",
                                        "GITHUB_OUTPUT": str(output)}):
            release.main()
        return output.read_text(encoding="utf-8")

    def test_prepare_checks_optional_iphone_run_before_writing_a_draft(self):
        valid = dict(RUN, id=73, run_attempt=4, path=".github/workflows/ios.yml", event="workflow_dispatch")
        for run_id, run in (
            ("0", valid), ("   ", valid), ("73/other", valid), ("73", None),
            ("73", dict(valid, head_sha="b" * 40)), ("73", dict(valid, event="pull_request")),
            ("73", dict(valid, status="in_progress")), ("73", dict(valid, conclusion="failure")),
            ("73", dict(valid, head_branch="feature")), ("73", dict(valid, path=RUN["path"])),
            ("73", dict(valid, head_repository={"full_name": "other/MicDrop"})),
            ("73", dict(valid, id=74)), ("73", dict(valid, run_attempt=0)),
            ("73", dict(valid, head_repository=None)), ("73", dict(valid, run_attempt=True)),
        ):
            with self.subTest(run_id=run_id, run=run):
                api = FakeGitHub()
                with self.assertRaisesRegex(ValueError, "iPhone"):
                    self._prepare_ios(api, run_id, run)
                self.assertEqual(api.writes, [])
                self.assertFalse((self.root / "ios-output.txt").exists())
        api = FakeGitHub()
        self.assertEqual(self._prepare_ios(api, " 73 ", valid),
                         f"release_id=7\nsource_sha={SHA}\nrun_attempt=1\nios_run_id=73\nios_attempt=4\n")
        self.assertTrue(api.release["draft"])

    def test_prepare_blank_iphone_input_keeps_desktop_and_android_draft(self):
        api = FakeGitHub()
        self.assertEqual(self._prepare_ios(api, "", None), f"release_id=7\nsource_sha={SHA}\nrun_attempt=1\n")
        self.assertTrue(api.release["draft"])

    def test_prepare_writes_run_attempt_and_tolerates_os_ancestor_symlinks(self):
        api = FakeGitHub()
        api.run["run_attempt"] = 3
        gh_out = self.root / "github_output.txt"
        args = ["draft_release.py", "prepare", "--run-id", "42"]
        with patch("sys.argv", args), patch.object(release, "GitHub", return_value=api), \
                patch.dict(os.environ, {"GITHUB_REPOSITORY": api.repository, "GH_TOKEN": "test-only",
                                        "GITHUB_OUTPUT": str(gh_out)}):
            release.main()
        self.assertEqual(
            gh_out.read_text(encoding="utf-8"),
            f"release_id=7\nsource_sha={SHA}\nrun_attempt=3\n",
        )
        real = self.root / "private_var"
        real.mkdir()
        alias = self.root / "var"
        try:
            alias.symlink_to(real, target_is_directory=True)
        except (OSError, NotImplementedError):
            return
        ipa_real = real / "downloaded.ipa"
        self.write_ipa(ipa_real)
        staged = release.stage("ios", None, alias / "ios-out", 42, 1, SHA, IDENTITY, ios_ipa=alias / "downloaded.ipa")
        self.assertEqual(staged[0].name, "MicDrop-0.1.0-beta.1-ios-arm64-unsigned.ipa")

    def test_source_run_handles_prefix_matching_tag_list_from_github_api(self):
        # When exact tag does not exist yet, GitHub's /git/ref/tags/<tag> returns a JSON list of prefix matches.
        api = FakeGitHub()
        api.tag = [
            {"ref": "refs/tags/v0.1.0-beta.1-rc.1", "object": {"type": "commit", "sha": "b" * 40}},
        ]
        run, identity, _ = release.source_run(api, 42)
        self.assertEqual(run["head_sha"], SHA)
        self.assertEqual(identity["version"], IDENTITY["version"])

        # A list containing the exact tag pointing at a different commit must still fail closed.
        api.tag = [
            {"ref": "refs/tags/v0.1.0-beta.1-rc.1", "object": {"type": "commit", "sha": "b" * 40}},
            {"ref": "refs/tags/v0.1.0-beta.1", "object": {"type": "commit", "sha": "b" * 40}},
        ]
        with self.assertRaisesRegex(ValueError, "existing tag does not point directly"):
            release.source_run(api, 42)

        # A list containing the exact tag pointing at the selected commit is accepted.
        api.tag[1]["object"]["sha"] = SHA
        run2, _, _ = release.source_run(api, 42)
        self.assertEqual(run2["head_sha"], SHA)


class VersionTests(unittest.TestCase):
    def test_higher_build_number_cannot_hide_a_desktop_downgrade(self):
        # These are ordered the same way as internal/updater.CompareVersions.
        versions = (
            "0.1.9", "0.1.10-alpha.1", "0.1.10-alpha.10", "0.1.10-beta.1",
            "0.1.10-rc.2", "0.1.10-rc.10", "0.1.10", "0.2.0-alpha.1", "1.0.0",
        )
        for older, newer in zip(versions, versions[1:]):
            with self.subTest(older=older, newer=newer):
                previous = {"version": older, "android_version_code": 16}
                current = {"version": newer, "android_version_code": 17}
                version.check_upgrade(current, previous)
                with self.assertRaisesRegex(ValueError, "version must not decrease"):
                    version.check_upgrade({**current, "version": older}, {**previous, "version": newer})

    def test_unchanged_versions_and_first_shared_version_are_allowed(self):
        version.check_upgrade(IDENTITY, IDENTITY)
        version.check_upgrade({**IDENTITY, "android_version_code": 3}, IDENTITY)
        legacy = {"version": "0.1.0-dev", "android_version_code": 1}
        version.check_upgrade(IDENTITY, legacy)
        with self.assertRaises(ValueError):
            version.check_upgrade({**IDENTITY, "android_version_code": 1}, legacy)

    def test_prerelease_number_must_fit_desktop_updater(self):
        version.parse("version=1.2.3-rc.18446744073709551615\nandroid_version_code=2")
        with self.assertRaises(ValueError):
            version.parse("version=1.2.3-rc.18446744073709551616\nandroid_version_code=2")

    def test_invalid_or_non_increasing_android_versions_are_rejected(self):
        for value in ["01.2.3", "1.2.3-beta.0", "65536.0.0", "1.2.3\nextra=value"]:
            with self.subTest(value=value), self.assertRaises(ValueError):
                version.parse(f"version={value}\nandroid_version_code=2")
        for code in ["0", "02", "2100000001"]:
            with self.subTest(code=code), self.assertRaises(ValueError):
                version.parse(f"version=1.2.3\nandroid_version_code={code}")
        with self.assertRaises(ValueError):
            version.check_upgrade({"version": "0.1.0-beta.2", "android_version_code": 2}, IDENTITY)
        with self.assertRaises(ValueError):
            version.check_upgrade({**IDENTITY, "android_version_code": 1}, IDENTITY)
        version.check_upgrade({"version": "0.1.0-beta.2", "android_version_code": 3}, IDENTITY)
        self.assertTrue(version.is_null_revision("0" * 40))
        self.assertFalse(version.is_null_revision(SHA))
        self.assertFalse(version.is_null_revision(None))


if __name__ == "__main__":
    unittest.main()
