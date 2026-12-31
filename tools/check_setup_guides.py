# SPDX-License-Identifier: MPL-2.0
"""Check that a newly built phone package contains this checkout's offline help."""

import argparse
from pathlib import Path

from store_listings import SETUP_GUIDES, packaged_guides, validate_guides


def check_guides(package):
    store = "apple" if package.suffix.lower() == ".ipa" else "play"
    member, data = packaged_guides(package, store)
    if data != SETUP_GUIDES.read_bytes():
        raise ValueError(f"{member} in {package.name} differs from the setup guides in this checkout")
    # The source itself can predate the sharing action required by both phone apps.
    validate_guides(data, package, require_share=True)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("package", type=Path, help="APK, AAB or IPA built from this checkout")
    args = parser.parse_args()
    try:
        check_guides(args.package)
    except (OSError, ValueError) as error:
        parser.exit(1, f"Setup guide check failed: {error}\n")
    print(f"Verified setup guides in {args.package.name}")
