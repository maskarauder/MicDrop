# SPDX-License-Identifier: MPL-2.0
"""Check the plain-text fields copied from the store listing drafts."""

from pathlib import Path
import re
import sys
import tempfile
import unittest
import xml.etree.ElementTree as ET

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
        xml = (android / "res/values/strings.xml").read_text(encoding="utf-8")
        strings = ios.read_text(encoding="utf-8")
        for label in phone + pair[:4] + ["Connection setup"]:
            self.assertIn(f">{label}<", xml)
            self.assertIn(f'= "{label}"', strings)
        state = android / "java/com/maskarauder/micdrop/MainUiState.kt"
        self.assertIn('RECONNECT_LABEL = "Reconnect"', state.read_text(encoding="utf-8"))
        self.assertIn('= "Reconnect"', strings)
        for source in ("ui_windows.go", "ui_darwin_arm64.go"):
            desktop = (self.root / "internal/desktop" / source).read_text(encoding="utf-8").replace("&", "")
            for label in pc + ["Approve", "Stop host", "Phone microphone destination"]:
                self.assertIn(f'"{label}"', desktop)


if __name__ == "__main__":
    unittest.main()
