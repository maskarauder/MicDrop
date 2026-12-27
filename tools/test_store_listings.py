# SPDX-License-Identifier: MPL-2.0
"""Check the plain-text fields copied from the store listing drafts."""

from pathlib import Path
import re
import unicodedata
import unittest


LISTINGS = Path(__file__).resolve().parents[1] / "docs" / "store"
LIMITS = {
    "Play title": 30,
    "Play short description": 80,
    "App Store name": 30,
    "App Store subtitle": 30,
    "App Store promotional text": 170,
    "App Store keywords": 100,
    "Description for both stores": 4000,
}


def check_keywords(value):
    if len(value.encode("utf-8")) > 100:
        raise ValueError("App Store keywords exceed 100 UTF-8 bytes")
    words = value.split(",")
    if any(len(word) < 3 or word != word.strip() for word in words):
        raise ValueError("Each keyword must have at least three characters and no surrounding spaces")
    if len({word.casefold() for word in words}) != len(words):
        raise ValueError("Duplicate keyword")


class StoreListingsTests(unittest.TestCase):
    def test_copy_blocks_fit_both_stores(self):
        index = (LISTINGS / "README.md").read_text(encoding="utf-8")
        linked = re.findall(r"\]\(([a-z]{2}-[A-Z]{2}\.md)\)", index)
        files = sorted(LISTINGS.glob("??-??.md"))
        self.assertTrue(files)
        self.assertCountEqual(linked, [path.name for path in files])
        for path in files:
            with self.subTest(locale=path.stem):
                text = path.read_text(encoding="utf-8")
                fields = re.findall(r"^## (.+?)\n\n```text\n([\s\S]*?)\n```$", text, re.MULTILINE)
                self.assertCountEqual([key for key, value in fields], LIMITS.keys())
                self.assertEqual(text.count("```"), 2 * len(LIMITS))
                for key, value in fields:
                    with self.subTest(field=key):
                        self.assertTrue(value.strip())
                        self.assertEqual(value, value.strip())
                        self.assertEqual(value, unicodedata.normalize("NFC", value))
                        if key != "Description for both stores":
                            self.assertNotIn("\n", value)
                        if key == "App Store keywords":
                            check_keywords(value)
                        else:
                            self.assertLessEqual(len(value), LIMITS[key])
                description = dict(fields)["Description for both stores"]
                self.assertIn("maskarauder.com/micdrop/", description)
                self.assertIn("Windows 11 x64", description)
                self.assertIn("Pair a phone", description)

    def test_keywords_use_bytes_and_distinct_terms(self):
        check_keywords("é" * 50)
        check_keywords("one,two,three")
        for value in ("é" * 51, "pc,headphones", "sound,Sound", "audiobook, wifi", "speaker,"):
            with self.subTest(keywords=value), self.assertRaises(ValueError):
                check_keywords(value)

    def test_publishing_guide_keywords_match_english(self):
        guide = (LISTINGS.parent / "STORE_PUBLISHING.md").read_text(encoding="utf-8")
        match = re.search(r"Keywords \((\d+) / 100 bytes\).*?\n  ```text\n  ([^\n]+)\n  ```", guide)
        self.assertIsNotNone(match)
        count, keywords = match.groups()
        check_keywords(keywords)
        self.assertEqual(int(count), len(keywords.encode("utf-8")))
        english = (LISTINGS / "en-US.md").read_text(encoding="utf-8")
        self.assertIn(f"## App Store keywords\n\n```text\n{keywords}\n```", english)


if __name__ == "__main__":
    unittest.main()
