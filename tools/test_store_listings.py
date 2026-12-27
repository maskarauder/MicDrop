# SPDX-License-Identifier: MPL-2.0
"""Check the plain-text fields copied from the store listing drafts."""

import json
from pathlib import Path
import re
import sys
import tempfile
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parent))
import store_listings as listings  # noqa: E402


class StoreListingsTests(unittest.TestCase):
    def test_copy_blocks_fit_both_stores(self):
        index = (listings.LISTINGS / "README.md").read_text(encoding="utf-8")
        linked = re.findall(r"\]\(([a-z]{2}-[A-Z]{2}\.md)\)", index)
        files = sorted(listings.LISTINGS.glob("??-??.md"))
        self.assertCountEqual(linked, [path.name for path in files])
        self.assertCountEqual(listings.LOCALES, [path.stem for path in files])
        for path in files:
            with self.subTest(locale=path.stem):
                fields = listings.parse_listing(path.read_text(encoding="utf-8"))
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

    def test_listings_point_to_real_guide_options_and_pair_in_order(self):
        setup = listings.LISTINGS.parents[1] / "apps/shared/setup/micdrop-setup.json"
        guides = {guide["id"]: guide["name"] for guide in json.loads(setup.read_text(encoding="utf-8"))}
        options = {"en-US": "en", "es-ES": "es-ES", "es-MX": "es-419", "pt-BR": "pt-BR",
                   "de-DE": "de", "ja-JP": "ja", "es-AR": "es-AR"}
        self.assertEqual(set(options), set(listings.LOCALES) | {"es-AR"})
        for locale, option in options.items():
            with self.subTest(locale=locale):
                if locale == "es-AR":
                    copy = (listings.LISTINGS / "argentina/play/full_description.txt").read_text(encoding="utf-8")
                else:
                    text = (listings.LISTINGS / f"{locale}.md").read_text(encoding="utf-8")
                    copy = listings.parse_listing(text)["Description for both stores"]
                self.assertIn(guides[option], copy)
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


if __name__ == "__main__":
    unittest.main()
