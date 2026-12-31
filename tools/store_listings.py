# SPDX-License-Identifier: MPL-2.0
"""Export MicDrop listing text to separate Fastlane deliver and supply directories."""

import argparse
import json
from pathlib import Path
import re
import unicodedata
from zipfile import BadZipFile, ZipFile


LISTINGS = Path(__file__).resolve().parents[1] / "docs" / "store"
SETUP_GUIDES = LISTINGS.parents[1] / "apps/shared/setup/micdrop-setup.json"
# Input file stem -> (App Store, Google Play). Never use user-provided path components.
LOCALES = {
    "en-US": ("en-US", "en-US"),
    "es-ES": ("es-ES", "es-ES"),
    "es-MX": ("es-MX", "es-419"),
    "pt-BR": ("pt-BR", "pt-BR"),
    "de-DE": ("de-DE", "de-DE"),
    "ja-JP": ("ja", "ja-JP"),
    "zh-CN": ("zh-Hans", "zh-CN"),
    "zh-TW": ("zh-Hant", "zh-TW"),
    "zh-HK": (None, "zh-HK"),
    "hi-IN": ("hi", "hi-IN"),
    "bn-BD": ("bn-BD", "bn-BD"),
    "ta-IN": ("ta-IN", "ta-IN"),
    "te-IN": ("te-IN", "te-IN"),
    "ko-KR": ("ko", "ko-KR"),
    "fr-FR": ("fr-FR", "fr-FR"),
    "it-IT": ("it", "it-IT"),
    "nl-NL": ("nl-NL", "nl-NL"),
    "pl-PL": ("pl", "pl-PL"),
    "ru-RU": ("ru", "ru-RU"),
    "tr-TR": ("tr", "tr-TR"),
    "vi-VN": ("vi", "vi"),
    "id-ID": ("id", "id"),
    "pt-PT": ("pt-PT", "pt-PT"),
    "uk-UA": ("uk", "uk"),
    "th-TH": ("th", "th"),
    "ms-MY": ("ms", "ms-MY"),
    "mr-IN": ("mr-IN", "mr-IN"),
    "gu-IN": ("gu-IN", "gu"),
    "kn-IN": ("kn-IN", "kn-IN"),
    "ml-IN": ("ml-IN", "ml-IN"),
    "ar-SA": ("ar-SA", "ar"),
    "he-IL": ("he", "iw-IL"),
    "ro-RO": ("ro", "ro"),
    "cs-CZ": ("cs", "cs-CZ"),
    "el-GR": ("el", "el-GR"),
    "hu-HU": ("hu", "hu-HU"),
    "sv-SE": ("sv", "sv-SE"),
    "da-DK": ("da", "da-DK"),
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


def parse_listing(text, *, play_only=False):
    fields = re.findall(r"^## ([^\n]+)\n\n```text\n([\s\S]*?)\n```$", text, re.MULTILINE)
    # The Hong Kong Play listing has no separate Apple slot. Normalize the
    # description key only after verifying the three Play fields exactly.
    if play_only:
        expected = {"Play title", "Play short description", "Play full description"}
    else:
        expected = LIMITS.keys()
    if len(fields) != len(expected) or dict(fields).keys() != expected or text.count("```") != 2 * len(expected):
        raise ValueError("Expected exactly one plain text block per listing field")
    fields = dict(fields)
    if play_only:
        fields["Description for both stores"] = fields.pop("Play full description")
    for key, value in fields.items():
        if not value or value != value.strip() or unicodedata.normalize("NFC", value) != value:
            raise ValueError(f"Check whitespace and Unicode normalization in {key}")
        # Keep script-specific joiners. A pasted override can reverse an English
        # control name in an RTL description even when the label check passes.
        if any(c != "\n" and (unicodedata.category(c) in {"Cc", "Zl", "Zp"}
                              or unicodedata.bidirectional(c) in {"LRO", "RLO"}) for c in value):
            raise ValueError(f"Unexpected control, line separator or direction override in {key}")
        if key != "Description for both stores" and "\n" in value:
            raise ValueError(f"{key} must fit on one line")
        if key == "App Store keywords":
            check_keywords(value)
        elif len(value) > LIMITS[key]:
            raise ValueError(f"{key} exceeds {LIMITS[key]} characters")
    return fields


def guide_ids(locale):
    # English names the original seven choices. The Latin American listing
    # also tells readers how to switch to the separate Argentine option.
    overrides = {
        "en-US": ("en", "es-AR", "es-419", "es-ES", "pt-BR", "de", "ja"),
        "es-MX": ("es-419", "es-AR"), "es-ES": ("es-ES",),
        "pt-BR": ("pt-BR",), "pt-PT": ("pt-PT",),
        "zh-CN": ("zh-Hans",), "zh-TW": ("zh-Hant",), "zh-HK": ("zh-Hant-HK",),
    }
    return overrides.get(locale, (locale.split("-")[0],))


def packaged_guides(package, store):
    members = {
        ("play", ".apk"): "assets/micdrop-setup.json",
        ("play", ".aab"): "base/assets/micdrop-setup.json",
        ("apple", ".ipa"): "Payload/MicDrop.app/micdrop-setup.json",
    }
    member = members.get((store, package.suffix.lower()))
    if member is None:
        raise ValueError("Choose --store apple for an IPA or --store play for an AAB or APK")
    try:
        with ZipFile(package) as archive:
            if archive.namelist().count(member) != 1:
                raise ValueError(f"Expected one copy of {member} in {package.name}")
            return member, archive.read(member)
    except BadZipFile as error:
        raise ValueError(f"Cannot read setup guides in {package.name}") from error


def validate_guides(data, package, *, require_share):
    try:
        guides = json.loads(data.decode("utf-8"))
    except (UnicodeDecodeError, json.JSONDecodeError) as error:
        raise ValueError(f"Cannot read setup guides in {package.name}") from error
    if not isinstance(guides, list):
        raise ValueError("Expected a list of setup guides")
    # One malformed entry can prevent the entire picker from loading.
    names = {}
    labels = ("id", "name", "languages", "automatic", "listenTitle", "micTitle")
    # Older builds have no share action. Newer phone decoders require
    # its label in every guide, even those outside this store export.
    if require_share or any(isinstance(g, dict) and "shareDesktopApp" in g for g in guides):
        labels += ("shareDesktopApp",)
    for guide in guides:
        if not isinstance(guide, dict):
            raise ValueError("Expected a setup guide object")
        for key in labels:
            if not isinstance(guide.get(key), str) or not guide[key].strip():
                raise ValueError(f"Missing {key} in setup guide {guide.get('id', '?')}")
        for key in ("listen", "mic"):
            lines = guide.get(key)
            if not isinstance(lines, list) or not lines or not all(isinstance(s, str) and s.strip() for s in lines):
                raise ValueError(f"Missing {key} instructions for {guide['id']}")
        if guide["id"] in names:
            raise ValueError(f"Duplicate setup guide {guide['id']}")
        names[guide["id"]] = guide["name"]
    if "en" not in names:
        raise ValueError(f"Missing English fallback guide in {package.name}")
    return names


def check_package(package, store, locales):
    _, data = packaged_guides(package, store)
    names = validate_guides(data, package, require_share=False)
    expected = {g["id"]: g["name"] for g in json.loads(SETUP_GUIDES.read_text(encoding="utf-8"))}
    for locale in locales:
        for key in guide_ids(locale):
            if key not in names or names[key] != expected.get(key):
                raise ValueError(f"{locale} needs the {key} guide and its matching picker name in {package.name}")


def export(output, locales, *, store="both", descriptions_only=False, package=None):
    # A Play rollout and App Review can finish on different days. Build a
    # separate set of files for the store and fields ready to change.
    if store not in ("both", "apple", "play"):
        raise ValueError("Choose apple, play or both")
    if package is not None:
        locales = list(locales)
        check_package(Path(package), store, locales)
    files = {}
    for locale in locales:
        apple, play = LOCALES[locale]
        if apple is None and store == "apple":
            raise ValueError(f"{locale} is Play only. Use zh-TW for Apple's shared Traditional Chinese listing.")
        try:
            text = (LISTINGS / f"{locale}.md").read_text(encoding="utf-8")
            fields = parse_listing(text, play_only=apple is None)
        except ValueError as error:
            raise ValueError(f"{locale} — {error}") from error
        for folder, code, names in [("apple", apple, APPLE), ("play", play, PLAY)]:
            if code is None or store not in ("both", folder):
                continue
            for name, key in names.items():
                if descriptions_only and key != "Description for both stores":
                    continue
                path = output / folder / code / f"{name}.txt"
                if path in files:
                    raise ValueError(f"Duplicate destination for {locale} at {path}")
                files[path] = fields[key]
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
    parser.add_argument("--package", type=Path,
                        help="Check the selected guide languages against a local IPA, AAB or APK before exporting.")
    args = parser.parse_args()
    try:
        count = export(args.output, args.locales, store=args.store, descriptions_only=args.descriptions_only,
                       package=args.package)
    except (ValueError, OSError) as error:
        parser.error(str(error))
    print(f"Exported {count} text files to {args.output}. Nothing uploaded.")


if __name__ == "__main__":
    main()
