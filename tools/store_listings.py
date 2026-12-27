# SPDX-License-Identifier: MPL-2.0
"""Export MicDrop listing text to separate Fastlane deliver and supply directories."""

import argparse
from pathlib import Path
import re
import unicodedata


LISTINGS = Path(__file__).resolve().parents[1] / "docs" / "store"
# Input file stem -> (App Store, Google Play). Never use user-provided path components.
LOCALES = {
    "en-US": ("en-US", "en-US"),
    "es-ES": ("es-ES", "es-ES"),
    "es-MX": ("es-MX", "es-419"),
    "pt-BR": ("pt-BR", "pt-BR"),
    "de-DE": ("de-DE", "de-DE"),
    "ja-JP": ("ja", "ja-JP"),
}
LIMITS = {
    "Play title": 30,
    "Play short description": 80,
    "App Store name": 30,
    "App Store subtitle": 30,
    "App Store promotional text": 170,
    "App Store keywords": 100,
    "Description for both stores": 4000,
}
APPLE = {
    "name": "App Store name",
    "subtitle": "App Store subtitle",
    "keywords": "App Store keywords",
    "promotional_text": "App Store promotional text",
    "description": "Description for both stores",
}
PLAY = {
    "title": "Play title",
    "short_description": "Play short description",
    "full_description": "Description for both stores",
}


def check_keywords(value):
    if len(value.encode("utf-8")) > LIMITS["App Store keywords"]:
        raise ValueError("App Store keywords exceed 100 UTF-8 bytes")
    words = value.split(",")
    if any(len(word) < 3 or word != word.strip() for word in words):
        raise ValueError("Each keyword must have at least three characters and no surrounding spaces")
    if len({word.casefold() for word in words}) != len(words):
        raise ValueError("Duplicate keyword")


def parse_listing(text):
    fields = re.findall(r"^## ([^\n]+)\n\n```text\n([\s\S]*?)\n```$", text, re.MULTILINE)
    if len(fields) != len(LIMITS) or dict(fields).keys() != LIMITS.keys() or text.count("```") != 2 * len(LIMITS):
        raise ValueError("Expected exactly one plain text block per listing field")
    for key, value in fields:
        if not value or value != value.strip() or unicodedata.normalize("NFC", value) != value:
            raise ValueError(f"Check whitespace and Unicode normalization in {key}")
        if key != "Description for both stores" and "\n" in value:
            raise ValueError(f"{key} must fit on one line")
        if key == "App Store keywords":
            check_keywords(value)
        elif len(value) > LIMITS[key]:
            raise ValueError(f"{key} exceeds {LIMITS[key]} characters")
    return dict(fields)


def export(output, locales, *, store="both", descriptions_only=False):
    # A Play rollout and App Review can finish on different days. Build a
    # separate set of files for the store and fields ready to change.
    if store not in ("both", "apple", "play"):
        raise ValueError("Choose apple, play or both")
    files = {}
    for locale in locales:
        apple, play = LOCALES[locale]
        try:
            fields = parse_listing((LISTINGS / f"{locale}.md").read_text(encoding="utf-8"))
        except ValueError as error:
            raise ValueError(f"{locale} — {error}") from error
        for folder, code, names in [("apple", apple, APPLE), ("play", play, PLAY)]:
            if store not in ("both", folder):
                continue
            for name, key in names.items():
                if descriptions_only and key != "Description for both stores":
                    continue
                files[output / folder / code / f"{name}.txt"] = fields[key]
    output.mkdir(parents=True, exist_ok=False)
    for path, value in files.items():
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_bytes(value.encode("utf-8"))
    return len(files)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("output", type=Path, help="New directory to create. Existing files are never replaced.")
    parser.add_argument("locales", nargs="+", choices=LOCALES, help="Select only the languages to export.")
    parser.add_argument("--store", choices=("both", "apple", "play"), default="both",
                        help="Export only for the selected storefront. Defaults to both.")
    parser.add_argument("--descriptions-only", action="store_true",
                        help="Write only full descriptions. Leave titles, short text and keywords out.")
    args = parser.parse_args()
    try:
        count = export(args.output, args.locales, store=args.store, descriptions_only=args.descriptions_only)
    except (ValueError, OSError) as error:
        parser.error(str(error))
    print(f"Exported {count} text files to {args.output}. Nothing uploaded.")


if __name__ == "__main__":
    main()
