# SPDX-License-Identifier: MPL-2.0
"""Check the plain-text fields copied from the store listing drafts."""

import json
from pathlib import Path
import re
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch
import xml.etree.ElementTree as ET
from zipfile import ZipFile

sys.path.insert(0, str(Path(__file__).resolve().parent))
import check_setup_guides  # noqa: E402
import store_listings as listings  # noqa: E402


class StoreListingsTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        setup = listings.LISTINGS.parents[1] / "apps/shared/setup/micdrop-setup.json"
        cls.guides = json.loads(setup.read_text(encoding="utf-8"))

    def test_export_against_the_guide_set_in_each_store_build(self):
        with tempfile.TemporaryDirectory() as tmp:
            for store, suffix, member in (
                ("play", "apk", "assets/micdrop-setup.json"),
                ("play", "aab", "base/assets/micdrop-setup.json"),
                ("apple", "ipa", "Payload/MicDrop.app/micdrop-setup.json"),
            ):
                package = Path(tmp) / f"candidate.{suffix}"
                with ZipFile(package, "w") as archive:
                    archive.writestr(member, json.dumps(self.guides))
                out = Path(tmp) / suffix
                locales = [locale for locale, (apple, _) in listings.LOCALES.items()
                           if store == "play" or apple is not None]
                count = listings.export(out, locales, store=store, descriptions_only=True, package=package)
                self.assertEqual(count, len(locales))
                self.assertEqual(len(list(out.rglob("*.txt"))), count)
                self.assertFalse((out / "play/es-AR").exists())

    def test_build_checks_the_packaged_guide_against_its_own_checkout(self):
        # An older file can have all 39 picker names but no desktop share labels.
        # Old store copies are still valid inputs for the listing exporter.
        root = Path(__file__).resolve().parents[1]
        checker = root / "tools/check_setup_guides.py"
        source = (root / "apps/shared/setup/micdrop-setup.json").read_bytes()
        old = [{k: v for k, v in g.items() if k != "shareDesktopApp"} for g in self.guides]
        stale = [dict(self.guides[0], listen=["Outdated step"]), *self.guides[1:]]
        with tempfile.TemporaryDirectory() as tmp:
            for store, suffix, member in (
                ("play", "apk", "assets/micdrop-setup.json"),
                ("play", "aab", "base/assets/micdrop-setup.json"),
                ("apple", "ipa", "Payload/MicDrop.app/micdrop-setup.json"),
            ):
                package = Path(tmp) / f"candidate.{suffix}"
                for label, data in (("match", source), ("missing", None), ("duplicate", source),
                                    ("older", json.dumps(old)), ("stale", json.dumps(stale))):
                    with self.subTest(suffix=suffix, case=label):
                        with ZipFile(package, "w") as archive:
                            archive.writestr("other/micdrop-setup.json", source)
                            if data is not None:
                                archive.writestr(member, data)
                            if label == "duplicate":
                                with self.assertWarnsRegex(UserWarning, "Duplicate name"):
                                    archive.writestr(member, data)
                        if label == "older":
                            listings.check_package(package, store, ["en-US"])
                        run = subprocess.run([sys.executable, str(checker), str(package)], cwd=tmp,
                                             capture_output=True, text=True)
                        if label == "match":
                            self.assertEqual(run.returncode, 0, run.stderr)
                        else:
                            self.assertNotEqual(run.returncode, 0)
                            self.assertIn(member, run.stderr)
                            self.assertNotIn("Traceback", run.stderr)

    def test_new_build_cannot_drop_the_share_label_from_both_source_and_package(self):
        # Reverting just the JSON keeps all the picker names, but both current
        # phone apps discard every guide if the sharing label is missing.
        old = [{k: v for k, v in g.items() if k != "shareDesktopApp"} for g in self.guides]
        with tempfile.TemporaryDirectory() as tmp:
            source = Path(tmp) / "micdrop-setup.json"
            source.write_text(json.dumps(old), encoding="utf-8")
            package = Path(tmp) / "candidate.aab"
            with ZipFile(package, "w") as archive:
                archive.write(source, "base/assets/micdrop-setup.json")
            listings.check_package(package, "play", ["en-US"])
            with patch.object(check_setup_guides, "SETUP_GUIDES", source):
                with self.assertRaisesRegex(ValueError, "shareDesktopApp"):
                    check_setup_guides.check_guides(package)

    def test_older_build_keeps_its_original_guides_but_cannot_advertise_new_ones(self):
        with tempfile.TemporaryDirectory() as tmp:
            package = Path(tmp) / "older.apk"
            first = {"en", "es-AR", "es-419", "es-ES", "pt-BR", "de", "ja"}
            with ZipFile(package, "w") as archive:
                archive.writestr("assets/micdrop-setup.json", json.dumps(
                    [g for g in self.guides if g["id"] in first]))
            out = Path(tmp) / "preview"
            with self.assertRaisesRegex(ValueError, "ko-KR"):
                listings.export(out, ["en-US", "ko-KR"], store="play", package=package)
            self.assertFalse(out.exists())
            self.assertEqual(listings.export(out, ["en-US", "es-MX", "ja-JP"], store="play", package=package), 9)

    def test_picker_needs_english_when_the_phone_language_is_unsupported(self):
        # A phone set to an unsupported language has no way to choose Japanese
        # if its fallback guide is missing. Both apps hide the picker then.
        with tempfile.TemporaryDirectory() as tmp:
            for store, suffix, member in (
                ("play", "apk", "assets/micdrop-setup.json"),
                ("apple", "ipa", "Payload/MicDrop.app/micdrop-setup.json"),
            ):
                with self.subTest(store=store):
                    package = Path(tmp) / f"candidate.{suffix}"
                    out = Path(tmp) / store
                    with ZipFile(package, "w") as archive:
                        archive.writestr(member, json.dumps([g for g in self.guides if g["id"] != "en"]))
                    with self.assertRaisesRegex(ValueError, "English fallback"):
                        listings.export(out, ["ja-JP"], store=store, package=package)
                    self.assertFalse(out.exists())

    def test_desktop_share_label_is_optional_only_for_the_entire_guide_set(self):
        with tempfile.TemporaryDirectory() as tmp:
            package = Path(tmp) / "candidate.aab"
            old = [dict(g) for g in self.guides]
            for g in old:
                g.pop("shareDesktopApp", None)
            new = [dict(g, shareDesktopApp="Share") for g in old]
            idx = next(j for j, g in enumerate(old) if g["id"] == "ko")
            # A missing label in an unrelated language can stop the whole
            # guide file loading even if the selected language is complete.
            for i, label in enumerate((None, "  ", 42)):
                with self.subTest(label=label):
                    out = Path(tmp) / f"preview-{i}"
                    entries = list(new)
                    entries[idx] = old[idx] if label is None else dict(old[idx], shareDesktopApp=label)
                    with ZipFile(package, "w") as archive:
                        archive.writestr("base/assets/micdrop-setup.json", json.dumps(entries))
                    with self.assertRaisesRegex(ValueError, "shareDesktopApp"):
                        listings.export(out, ["en-US"], store="play", package=package)
                    self.assertFalse(out.exists())
            for name, entries in (("old", old), ("new", new)):
                with ZipFile(package, "w") as archive:
                    archive.writestr("base/assets/micdrop-setup.json", json.dumps(entries))
                self.assertEqual(listings.export(Path(tmp) / name, ["en-US"], store="play", package=package), 3)

    def test_package_must_match_store_and_contain_valid_complete_guide_options(self):
        with tempfile.TemporaryDirectory() as tmp:
            out = Path(tmp) / "preview"
            package = Path(tmp) / "phone.ipa"
            package.write_bytes(b"bad zip")
            with self.assertRaises(ValueError):
                listings.export(out, ["es-MX"], store="apple", package=package)
            latam = next(g for g in self.guides if g["id"] == "es-419")
            argentina = next(g for g in self.guides if g["id"] == "es-AR")
            english = next(g for g in self.guides if g["id"] == "en")
            for entries in ([], [latam], [argentina], [latam, argentina, latam],
                            [latam, argentina, {"id": "other"}], [dict(latam, mic=[]), argentina],
                            [dict(latam, name="Unknown language"), argentina]):
                with ZipFile(package, "w") as archive:
                    archive.writestr("Payload/MicDrop.app/micdrop-setup.json", json.dumps([english, *entries]))
                with self.assertRaises(ValueError):
                    listings.export(out, ["es-MX"], store="apple", package=package)
                self.assertFalse(out.exists())
            with ZipFile(package, "w") as archive:
                archive.writestr("Payload/MicDrop.app/micdrop-setup.json", json.dumps(self.guides))
            for store in ("both", "play"):
                with self.assertRaises(ValueError):
                    listings.export(out, ["es-MX"], store=store, package=package)
            self.assertFalse(out.exists())

    def test_check_reads_only_the_app_asset_and_preserves_an_existing_export(self):
        with tempfile.TemporaryDirectory() as tmp:
            package = Path(tmp) / "app.aab"
            out = Path(tmp) / "preview"
            member = "base/assets/micdrop-setup.json"
            for data in (None, b"{", b"\xff", b"{}"):
                with ZipFile(package, "w") as archive:
                    archive.writestr("feature/assets/micdrop-setup.json", json.dumps(self.guides))
                    if data is not None:
                        archive.writestr(member, data)
                with self.assertRaises(ValueError):
                    listings.export(out, ["ja-JP"], store="play", package=package)
                self.assertFalse(out.exists())
            with ZipFile(package, "w") as archive:
                archive.writestr(member, json.dumps(self.guides))
            out.mkdir()
            (out / "keep.txt").write_text("original", encoding="utf-8")
            with self.assertRaises(FileExistsError):
                listings.export(out, ["ja-JP"], store="play", package=package)
            self.assertEqual((out / "keep.txt").read_text(encoding="utf-8"), "original")
            self.assertFalse((out / "play").exists())

    def test_copy_blocks_fit_both_stores(self):
        index = (listings.LISTINGS / "README.md").read_text(encoding="utf-8")
        linked = re.findall(r"\]\(([a-z]{2}-[A-Z]{2}\.md)\)", index)
        files = sorted(listings.LISTINGS.glob("??-??.md"))
        self.assertCountEqual(linked, [path.name for path in files])
        self.assertCountEqual(listings.LOCALES, [path.stem for path in files])
        for path in files:
            with self.subTest(locale=path.stem):
                fields = listings.parse_listing(path.read_text(encoding="utf-8"), play_only=path.stem == "zh-HK")
                description = fields["Description for both stores"]
                self.assertIn("maskarauder.com/micdrop/", description)
                self.assertIn("Windows 11 x64", description)
                self.assertIn("Pair a phone", description)

    def test_keywords_use_bytes_and_distinct_terms(self):
        listings.check_keywords("é" * 50)
        listings.check_keywords("one,two,three")
        for value in ("é" * 51, "pc,headphones", "sound,Sound", "audiobook, wifi", "speaker,"):
            with self.subTest(keywords=value), self.assertRaises(ValueError):
                listings.check_keywords(value)

    def test_reject_missing_duplicate_overlong_or_multiline_fields(self):
        text = (listings.LISTINGS / "en-US.md").read_text(encoding="utf-8")
        first = text.index("## Play title")
        second = text.index("## Play short description")
        title = listings.parse_listing(text)["Play title"]
        for bad in (text[second:], text + text[first:second], text.replace(title, "x" * 31),
                    text.replace(title, "one\ntwo"), text.replace(title, "")):
            with self.assertRaises(ValueError):
                listings.parse_listing(bad)

    def test_reject_hidden_line_breaks_controls_and_direction_overrides(self):
        text = (listings.LISTINGS / "he-IL.md").read_text(encoding="utf-8")
        for char in ("\x00", "\t", "\r", "\x85", "\u2028", "\u2029", "\u202d", "\u202e"):
            for label in ("MicDrop Audio", "Scan pairing QR"):
                with self.subTest(code=ord(char), label=label), self.assertRaises(ValueError):
                    listings.parse_listing(text.replace(label, label[:4] + char + label[4:]))
        # Keep natural mixed-direction text, punctuation and script-specific joining.
        title = "עברית · MicDrop"
        fields = listings.parse_listing(text.replace("MicDrop Audio", title))
        self.assertEqual(fields["App Store name"], title)
        self.assertIn("Scan pairing QR", fields["Description for both stores"])
        headphones = "ഹെഡ്\u200cഫോൺ"
        fields = listings.parse_listing(text.replace("MicDrop Audio", headphones))
        self.assertEqual(fields["App Store name"], headphones)

    def test_selected_locales_and_fields_are_separate_and_not_overwritten(self):
        with tempfile.TemporaryDirectory() as tmp:
            output = Path(tmp) / "export"
            self.assertEqual(listings.export(output, ["es-MX", "ja-JP"]), 16)
            self.assertCountEqual((output / "apple").iterdir(), [output / "apple/es-MX", output / "apple/ja"])
            self.assertCountEqual((output / "play").iterdir(), [output / "play/es-419", output / "play/ja-JP"])
            text = (listings.LISTINGS / "es-MX.md").read_text(encoding="utf-8")
            fields = listings.parse_listing(text)
            for filename, key in [
                ("apple/es-MX/name.txt", "App Store name"),
                ("apple/es-MX/keywords.txt", "App Store keywords"),
                ("apple/es-MX/subtitle.txt", "App Store subtitle"),
                ("apple/es-MX/promotional_text.txt", "App Store promotional text"),
                ("apple/es-MX/description.txt", "Description for both stores"),
                ("play/es-419/title.txt", "Play title"),
                ("play/es-419/short_description.txt", "Play short description"),
                ("play/es-419/full_description.txt", "Description for both stores"),
            ]:
                self.assertEqual((output / filename).read_bytes(), fields[key].encode("utf-8"))
            self.assertEqual(len(list(output.rglob("*.txt"))), 16)
            with self.assertRaises(FileExistsError):
                listings.export(output, ["en-US"])
            self.assertFalse((output / "apple/en-US").exists())

    def test_argentina_custom_copy_is_separate_from_default_store_uploads(self):
        argentina = listings.LISTINGS / "argentina"
        self.assertNotIn("es-AR", listings.LOCALES)
        fields = {
            "play/title.txt": "Play title",
            "play/short_description.txt": "Play short description",
            "play/full_description.txt": "Description for both stores",
            "apple/promotional_text.txt": "App Store promotional text",
        }
        self.assertCountEqual([p.relative_to(argentina).as_posix() for p in argentina.rglob("*.txt")], fields)
        for path, field in fields.items():
            text = (argentina / path).read_text(encoding="utf-8").strip()
            self.assertTrue(text)
            self.assertLessEqual(len(text), listings.LIMITS[field])
            if field != "Description for both stores":
                self.assertNotIn("\n", text)
        with tempfile.TemporaryDirectory() as tmp:
            output = Path(tmp) / "default"
            self.assertEqual(listings.export(output, ["es-MX"]), 8)
            for path in fields:
                store, filename = path.split("/")
                regular = output / store / ("es-MX" if store == "apple" else "es-419") / filename
                self.assertNotEqual(regular.read_text(encoding="utf-8"), (argentina / path).read_text(encoding="utf-8").strip())

    def test_description_export_limits_both_store_and_fields(self):
        for store, expected in [
            ("play", ["play/es-419/full_description.txt", "play/ja-JP/full_description.txt"]),
            ("apple", ["apple/es-MX/description.txt", "apple/ja/description.txt"]),
            ("both", ["play/es-419/full_description.txt", "play/ja-JP/full_description.txt",
                      "apple/es-MX/description.txt", "apple/ja/description.txt"]),
        ]:
            with self.subTest(store=store), tempfile.TemporaryDirectory() as tmp:
                out = Path(tmp) / "descriptions"
                count = listings.export(out, ["es-MX", "ja-JP"], store=store, descriptions_only=True)
                self.assertEqual(count, len(expected))
                self.assertCountEqual((p.relative_to(out).as_posix() for p in out.rglob("*") if p.is_file()), expected)
                for name in expected:
                    source = "es-MX" if "/es-" in name else "ja-JP"
                    text = (listings.LISTINGS / f"{source}.md").read_text(encoding="utf-8")
                    self.assertEqual((out / name).read_bytes(),
                                     listings.parse_listing(text)["Description for both stores"].encode("utf-8"))
                with self.assertRaises(FileExistsError):
                    listings.export(out, ["en-US"], store=store, descriptions_only=True)

    def test_one_store_can_still_export_all_its_fields(self):
        with tempfile.TemporaryDirectory() as tmp:
            for store, fields in [("apple", listings.APPLE), ("play", listings.PLAY)]:
                out = Path(tmp) / store
                self.assertEqual(listings.export(out, ["en-US"], store=store), len(fields))
                self.assertCountEqual((p.relative_to(out).as_posix() for p in out.rglob("*.txt")),
                                      [f"{store}/en-US/{name}.txt" for name in fields])
            invalid = Path(tmp) / "invalid"
            with self.assertRaises(ValueError):
                listings.export(invalid, ["es-MX"], store="other")
            self.assertFalse(invalid.exists())

    def test_new_locales_have_distinct_store_destinations(self):
        locales = ["zh-CN", "zh-TW", "zh-HK", "hi-IN", "bn-BD", "ta-IN", "te-IN", "ko-KR"]
        with tempfile.TemporaryDirectory() as tmp:
            out = Path(tmp) / "both"
            self.assertEqual(listings.export(out, locales), 59)
            self.assertCountEqual((p.name for p in (out / "play").iterdir()), locales)
            apple = ["zh-Hans", "zh-Hant", "hi", "bn-BD", "ta-IN", "te-IN", "ko"]
            self.assertCountEqual((p.name for p in (out / "apple").iterdir()), apple)
            for source, target in zip([loc for loc in locales if loc != "zh-HK"], apple):
                play = (out / "play" / source / "full_description.txt").read_bytes()
                self.assertEqual((out / "apple" / target / "description.txt").read_bytes(), play)
            hk = (out / "play/zh-HK/full_description.txt").read_text(encoding="utf-8")
            self.assertIn("繁體中文（香港）", hk)
            self.assertNotIn("繁體中文（香港）",
                             (out / "apple/zh-Hant/description.txt").read_text(encoding="utf-8"))
            play_only = Path(tmp) / "hk"
            self.assertEqual(listings.export(play_only, ["zh-HK"], store="play", descriptions_only=True), 1)
            self.assertEqual((play_only / "play/zh-HK/full_description.txt").read_text(encoding="utf-8"), hk)
            self.assertFalse((play_only / "apple").exists())

    def test_european_and_southeast_asian_listings_reach_the_right_store_folders(self):
        locales = {
            "fr-FR": ("fr-FR", "fr-FR"), "it-IT": ("it", "it-IT"),
            "nl-NL": ("nl-NL", "nl-NL"), "pl-PL": ("pl", "pl-PL"),
            "ru-RU": ("ru", "ru-RU"), "tr-TR": ("tr", "tr-TR"),
            "vi-VN": ("vi", "vi"), "id-ID": ("id", "id"),
        }
        self._check_listing_exports(locales)

    def test_more_european_and_asian_listings_reach_the_right_store_folders(self):
        locales = {
            "pt-PT": ("pt-PT", "pt-PT"), "uk-UA": ("uk", "uk"),
            "th-TH": ("th", "th"), "ms-MY": ("ms", "ms-MY"),
            "mr-IN": ("mr-IN", "mr-IN"), "gu-IN": ("gu-IN", "gu"),
            "kn-IN": ("kn-IN", "kn-IN"), "ml-IN": ("ml-IN", "ml-IN"),
        }
        self._check_listing_exports(locales)

    def test_arabic_hebrew_and_european_listings_use_each_stores_language_codes(self):
        locales = {
            "ar-SA": ("ar-SA", "ar"), "he-IL": ("he", "iw-IL"),
            "ro-RO": ("ro", "ro"), "cs-CZ": ("cs", "cs-CZ"),
            "el-GR": ("el", "el-GR"), "hu-HU": ("hu", "hu-HU"),
            "sv-SE": ("sv", "sv-SE"), "da-DK": ("da", "da-DK"),
        }
        self._check_listing_exports(locales)

    def _check_listing_exports(self, locales):
        with tempfile.TemporaryDirectory() as tmp:
            out = Path(tmp) / "both"
            self.assertEqual(listings.export(out, locales), 8 * len(locales))
            for source, (apple, play) in locales.items():
                with self.subTest(locale=source):
                    text = (listings.LISTINGS / f"{source}.md").read_text(encoding="utf-8")
                    fields = listings.parse_listing(text)
                    for store, target, names in [("apple", apple, listings.APPLE), ("play", play, listings.PLAY)]:
                        for name, key in names.items():
                            path = out / store / target / f"{name}.txt"
                            self.assertEqual(path.read_bytes(), fields[key].encode("utf-8"))
                    description = fields["Description for both stores"]
                    for term in ("Wi-Fi", "Send microphone", "Bluetooth", "TURN", "MPL-2.0"):
                        self.assertIn(term, description)

    def test_reject_invalid_store_or_duplicate_locale_before_writing_any_output(self):
        with tempfile.TemporaryDirectory() as tmp:
            out = Path(tmp) / "bad"
            with self.assertRaisesRegex(ValueError, "Play only"):
                listings.export(out, ["zh-TW", "zh-HK"], store="apple")
            self.assertFalse(out.exists())
            with self.assertRaisesRegex(ValueError, "Duplicate destination"):
                listings.export(out, ["hi-IN", "hi-IN"])
            self.assertFalse(out.exists())
        text = (listings.LISTINGS / "zh-HK.md").read_text(encoding="utf-8")
        with self.assertRaises(ValueError):
            listings.parse_listing(text)
        with self.assertRaises(ValueError):
            listings.parse_listing(text.replace("Play full description", "App Store subtitle"), play_only=True)
        fields = listings.parse_listing(text, play_only=True)
        with self.assertRaises(ValueError):
            listings.parse_listing(text.replace(fields["Description for both stores"], "字" * 4001), play_only=True)

    def test_listings_point_to_real_guide_options_and_pair_in_order(self):
        guides = {guide["id"]: guide["name"] for guide in self.guides}
        options = {"en-US": "en", "es-ES": "es-ES", "es-MX": "es-419", "pt-BR": "pt-BR",
                   "de-DE": "de", "ja-JP": "ja", "es-AR": "es-AR"}
        # Listing drafts can precede a release. Pin the exact picker names
        # now and compare all of them once the new guide set is bundled.
        upcoming = {
            "zh-CN": ("zh-Hans", "简体中文"), "zh-TW": ("zh-Hant", "繁體中文"),
            "zh-HK": ("zh-Hant-HK", "繁體中文（香港）"), "hi-IN": ("hi", "हिन्दी"),
            "bn-BD": ("bn", "বাংলা"), "ta-IN": ("ta", "தமிழ்"),
            "te-IN": ("te", "తెలుగు"), "ko-KR": ("ko", "한국어"),
            "fr-FR": ("fr", "Français"), "it-IT": ("it", "Italiano"),
            "nl-NL": ("nl", "Nederlands"), "pl-PL": ("pl", "Polski"),
            "ru-RU": ("ru", "Русский"), "tr-TR": ("tr", "Türkçe"),
            "vi-VN": ("vi", "Tiếng Việt"), "id-ID": ("id", "Bahasa Indonesia"),
            "pt-PT": ("pt-PT", "Português (Portugal)"), "uk-UA": ("uk", "Українська"),
            "th-TH": ("th", "ไทย"), "ms-MY": ("ms", "Bahasa Melayu"),
            "mr-IN": ("mr", "मराठी"), "gu-IN": ("gu", "ગુજરાતી"),
            "kn-IN": ("kn", "ಕನ್ನಡ"), "ml-IN": ("ml", "മലയാളം"),
            "ar-SA": ("ar", "العربية"), "he-IL": ("he", "עברית"),
            "ro-RO": ("ro", "Română"), "cs-CZ": ("cs", "Čeština"),
            "el-GR": ("el", "Ελληνικά"), "hu-HU": ("hu", "Magyar"),
            "sv-SE": ("sv", "Svenska"), "da-DK": ("da", "Dansk"),
        }
        if any(key in guides for key, _ in upcoming.values()):
            for key, name in upcoming.values():
                self.assertEqual(guides.get(key), name)
        options = {locale: guides[key] for locale, key in options.items()}
        options.update({locale: name for locale, (_, name) in upcoming.items()})
        self.assertEqual(set(options), set(listings.LOCALES) | {"es-AR"})
        for locale, option in options.items():
            with self.subTest(locale=locale):
                if locale == "es-AR":
                    copy = (listings.LISTINGS / "argentina/play/full_description.txt").read_text(encoding="utf-8")
                else:
                    self.assertEqual(guides[listings.guide_ids(locale)[0]], option)
                    text = (listings.LISTINGS / f"{locale}.md").read_text(encoding="utf-8")
                    fields = listings.parse_listing(text, play_only=locale == "zh-HK")
                    copy = fields["Description for both stores"]
                self.assertIn(option, copy)
                self.assertIn("Connection setup", copy)
                self.assertIn("Scan pairing QR", copy)
                offset = 0
                for label in ("Start host", "Pair a phone", "Connect", "Approve", "Reconnect"):
                    match = re.search(rf"(?<![a-zA-Z]){re.escape(label)}(?![a-zA-Z])", copy[offset:])
                    self.assertIsNotNone(match, f"Missing or out of order: {label}")
                    offset += match.end()

    def test_publishing_guide_keywords_match_english(self):
        guide = (listings.LISTINGS.parent / "STORE_PUBLISHING.md").read_text(encoding="utf-8")
        match = re.search(r"Keywords \((\d+) / 100 bytes\).*?\n  ```text\n  ([^\n]+)\n  ```", guide)
        self.assertIsNotNone(match)
        count, keywords = match.groups()
        listings.check_keywords(keywords)
        self.assertEqual(int(count), len(keywords.encode("utf-8")))
        english = (listings.LISTINGS / "en-US.md").read_text(encoding="utf-8")
        self.assertEqual(listings.parse_listing(english)["App Store keywords"], keywords)


class StoreReviewTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.root = listings.LISTINGS.parents[1]
        cls.guide = (cls.root / "docs/STORE_PUBLISHING.md").read_text(encoding="utf-8")

    def blocks(self, section):
        start = re.search(rf"^### {re.escape(section)} ", self.guide, re.M)
        self.assertIsNotNone(start, f"Missing publishing section {section}")
        text = re.split(r"^#{2,3} ", self.guide[start.end():], maxsplit=1, flags=re.M)[0]
        return re.findall(r"^```text\n(.*?)\n```$", text, re.M | re.S)

    def assert_in_order(self, text, labels):
        offset = 0
        for label in labels:
            match = re.search(rf"(?<![a-zA-Z]){re.escape(label)}(?![a-zA-Z])", text[offset:])
            self.assertIsNotNone(match, f"Missing or out of order: {label}")
            offset += match.end()

    def test_store_publishing_field_counts_and_pairing(self):
        fields = re.findall(
            r"^- \*\*([^(\n]+) \(([\d,]+) / ([\d,]+) (chars|bytes)\):\*\*[^\n]*\n  ```text\n"
            r"(.*?)\n  ```$", self.guide, re.S | re.M,
        )
        limits = {"App Name": 30, "Short Description": 80, "Full Description": 4000,
                  "Name": 30, "Subtitle": 30, "Promotional Text": 170, "Keywords": 100, "Description": 4000}
        self.assertCountEqual([name for name, *_ in fields], limits)
        for name, count, limit, unit, raw in fields:
            with self.subTest(field=name):
                copy = re.sub(r"^  ", "", raw, flags=re.M)
                self.assertEqual(unit, "bytes" if name == "Keywords" else "chars")
                size = len(copy.encode("utf-8")) if unit == "bytes" else len(copy)
                self.assertEqual(size, int(count.replace(",", "")))
                self.assertEqual(limits[name], int(limit.replace(",", "")))
                self.assertLessEqual(size, limits[name])
                if limits[name] == 4000:
                    self.assert_in_order(copy, ["Start host", "Pair a phone", "Scan pairing QR", "Connect",
                                                "request IDs match", "Approve", "Reconnect"])

    def test_play_declarations_cover_foreground_services(self):
        manifest = ET.parse(self.root / "apps/android/app/src/main/AndroidManifest.xml")
        attr = "{http://schemas.android.com/apk/res/android}"
        declared = {
            service.get(attr + "name").split(".")[-1]: set(types.split("|"))
            for service in manifest.findall("application/service")
            if (types := service.get(attr + "foregroundServiceType"))
        }
        justifications = re.findall(
            r"\*\*`(\w+)` justification\*\*\n +```text\n(.*?)\n +```", self.guide, re.S,
        )
        self.assertTrue(declared)
        self.assertCountEqual([key for key, _ in justifications], set.union(*declared.values()))
        for key, explanation in justifications:
            with self.subTest(service_type=key):
                self.assertTrue(any(name in explanation and key in types for name, types in declared.items()))
                self.assertRegex(explanation, r"(?i)\b(delay|defer)")
                self.assertRegex(explanation, r"(?i)\binterrupt")

    def test_pending_pairing_names_the_desktop_tab_and_action(self):
        android = self.root / "apps/android/app/src/main/res"
        ios = self.root / "apps/ios/MicDropKit/Sources/MicDropCore/Resources"
        for locale in ("en", "es", "de", "ja"):
            desktop = json.loads((self.root / f"internal/i18n/locales/{locale}.json").read_text(encoding="utf-8"))
            folder = "values" if locale == "en" else f"values-{locale}"
            xml = ET.parse(android / folder / "strings.xml")
            catalog = (ios / f"{locale}.lproj/Localizable.strings").read_text(encoding="utf-8")
            ios_pending = re.search(r'^"pairing\.pending_text"\s*=\s*"(.*)";$', catalog, re.M)
            for platform, placeholder, message in (
                ("Android", "%1$s", xml.findtext("string[@name='pairing_pending']")),
                ("iOS", "%1$@", ios_pending[1] if ios_pending else None),
            ):
                with self.subTest(locale=locale, platform=platform):
                    self.assertIsNotNone(message)
                    self.assertEqual(message.count(placeholder), 1)
                    self.assert_in_order(message, [placeholder, desktop["tabs.phones"], desktop["phones.approve"]])

    def test_reviewer_steps_match_the_apps(self):
        play = self.blocks("2.4")
        self.assertEqual(len(play), 3)
        self.assertTrue(all(0 < len(block) <= 500 for block in play))  # Keep individual instructions brief.
        apple, = self.blocks("3.4")
        self.assertLessEqual(len(apple.encode("utf-8")), 4000)
        self.assertNotIn("attached demo", apple.lower())
        phone = ["Diagnostics", "Start local output test", "Play click", "Stop"]
        pc = ["Desktop audio source", "LAN adapter", "Save settings", "Start host", "Pair a phone"]
        pair = ["Play desktop audio", "Send microphone", "Scan pairing QR", "Connect", "request IDs", "Approve"]
        mic = ["Stop host", "Phone microphone destination", "CABLE Input", "Save settings", "Start host",
               "CABLE Output", "Send microphone", "Reconnect", "input meter", "Stop"]
        for notes in ["\n".join(play), apple]:
            self.assert_in_order(notes, phone + pc + pair + ["Stop", "Reconnect", "Stop"] + mic)
            self.assertIn("https://github.com/maskarauder/MicDrop/releases/", notes)
        android = self.root / "apps/android/app/src/main"
        ios = self.root / "apps/ios/MicDropKit/Sources/MicDropCore/Presentation/Strings.swift"
        ios_en = self.root / "apps/ios/MicDropKit/Sources/MicDropCore/Resources/en.lproj/Localizable.strings"
        xml = (android / "res/values/strings.xml").read_text(encoding="utf-8")
        strings = ios.read_text(encoding="utf-8")
        ios_catalog = ios_en.read_text(encoding="utf-8")
        for label in phone + pair[:4] + ["Connection setup"]:
            self.assertIn(f">{label}<", xml)
            self.assertIn(f'fallback: "{label}"', strings)
            self.assertIn(f'= "{label}";', ios_catalog)
        state = android / "java/com/maskarauder/micdrop/MainUiState.kt"
        self.assertIn('RECONNECT_LABEL = "Reconnect"', state.read_text(encoding="utf-8"))
        self.assertIn('fallback: "Reconnect"', strings)
        self.assertIn('= "Reconnect";', ios_catalog)
        desktop_labels = pc + ["Approve", "Stop host", "Phone microphone destination"]
        en_catalog = json.loads((self.root / "internal/i18n/locales/en.json").read_text(encoding="utf-8"))
        en_values = {v.replace("&", "") for v in en_catalog.values()}
        for label in desktop_labels:
            self.assertIn(label, en_values)
        desktop_keys = {
            "ui_windows.go": [
                "audio.capture_label.win", "connection.adapter_label.win", "footer.save.win",
                "header.start_host.win", "phones.pair", "phones.approve", "header.stop_host.win",
                "audio.mic_label.win",
            ],
            "ui_darwin_arm64.go": [
                "audio.capture_label", "connection.adapter_label", "footer.save",
                "header.start_host", "phones.pair", "phones.approve", "header.stop_host",
                "audio.mic_label",
            ],
        }
        for source, keys in desktop_keys.items():
            desktop = (self.root / "internal/desktop" / source).read_text(encoding="utf-8")
            for key in keys:
                self.assertIn(f'"{key}"', desktop)
                self.assertIn(en_catalog[key].replace("&", ""), desktop_labels)

    def test_localized_setup_guides_match_desktop_and_mobile_catalogs(self):
        guides = {g["id"]: g for g in json.loads(
            (self.root / "apps/shared/setup/micdrop-setup.json").read_text(encoding="utf-8")
        )}
        guide_locales = {
            "en": "en",
            "es-AR": "es",
            "es-419": "es",
            "es-ES": "es",
            "de": "de",
            "ja": "ja",
        }
        mobile_keys = (
            ("audio_output", "ui.audio_output"),
            ("enable_audio", "ui.enable_audio"),
            ("microphone", "ui.microphone"),
            ("enable_microphone", "ui.enable_microphone"),
            ("connection_setup", "ui.connection_setup"),
            ("scan_pairing", "ui.scan_pairing"),
            ("invitation_hint", "ui.invitation_hint"),
            ("connect", "ui.connect"),
            ("reconnect", "ui.reconnect"),
            ("stop", "ui.stop"),
        )
        for guide_id, ui_locale in guide_locales.items():
            with self.subTest(guide=guide_id, locale=ui_locale):
                desktop = json.loads(
                    (self.root / f"internal/i18n/locales/{ui_locale}.json").read_text(encoding="utf-8")
                )
                android_dir = "values" if ui_locale == "en" else f"values-{ui_locale}"
                android_root = ET.parse(
                    self.root / f"apps/android/app/src/main/res/{android_dir}/strings.xml"
                ).getroot()
                android = {el.get("name"): (el.text or "") for el in android_root.findall("string")}
                ios_text = (
                    self.root / f"apps/ios/MicDropKit/Sources/MicDropCore/Resources/{ui_locale}.lproj/Localizable.strings"
                ).read_text(encoding="utf-8")
                ios = dict(re.findall(r'^"([^"]+)"\s*=\s*"((?:[^"\\]|\\.)*)";$', ios_text, re.M))

                mobile = {}
                for android_key, ios_key in mobile_keys:
                    self.assertEqual(
                        android[android_key],
                        ios[ios_key],
                        f"{ui_locale}: Android {android_key} != iOS {ios_key}",
                    )
                    mobile[android_key] = android[android_key]

                entry = guides[guide_id]
                listen = "\n".join(entry["listen"])
                mic = "\n".join(entry["mic"])
                audio_path = f"{mobile['audio_output']} → {mobile['enable_audio']}"
                mic_path = f"{mobile['microphone']} → {mobile['enable_microphone']}"
                scan_path = f"{mobile['connection_setup']} → {mobile['scan_pairing']}"
                firewall_path = f"{desktop['tabs.connection']} → {desktop['connection.firewall_windows']}"
                refresh_path = f"{desktop['tabs.audio']} → {desktop['audio.refresh']}"

                for label in (
                    desktop["audio.capture_label"],
                    desktop["connection.adapter_label"],
                    desktop["footer.save"],
                    desktop["header.start_host"],
                    firewall_path,
                    desktop["phones.pair"],
                    desktop["phones.approve"],
                    desktop["phones.copy_link"],
                    desktop["header.undeafen"],
                    audio_path,
                    mic_path,
                    scan_path,
                    mobile["invitation_hint"],
                    mobile["connect"],
                    mobile["reconnect"],
                ):
                    self.assertIn(label, listen, f"{guide_id} listen missing {label!r}")

                for label in (
                    desktop["header.stop_host"],
                    refresh_path,
                    desktop["audio.mic_label"],
                    desktop["footer.save"],
                    desktop["header.start_host"],
                    desktop["header.unmute"],
                    mic_path,
                    mobile["stop"],
                    mobile["reconnect"],
                    mobile["enable_audio"],
                ):
                    self.assertIn(label, mic, f"{guide_id} mic missing {label!r}")

                self.assertNotIn(desktop["header.unmute"], listen)
                self.assertNotIn(desktop["header.undeafen"], mic)


if __name__ == "__main__":
    unittest.main()
