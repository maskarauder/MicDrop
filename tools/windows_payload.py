"""Prepare the explicit Windows release payload after building the desktop app.

The console diagnostic host may coexist in build/host for CI, but is not part
of the public installer or portable ZIP. Both consume windows_payload.json.
"""
# SPDX-License-Identifier: MPL-2.0
import json
from pathlib import Path
import shutil
import struct

from store_artifact import anchor_nonlink, reject_links

ROOT = Path(__file__).resolve().parents[1]
POLICY = json.loads(Path(__file__).with_suffix(".json").read_text(encoding="utf-8"))
PORTABLE = POLICY["portable"]
INSTALLER_ONLY = set(POLICY["installer_only"])
# The draft job checks out the build's source but has neither its compiled
# binaries nor its downloaded WebRTC tree. Compare the checked-in files only.
SOURCE_FILES = {name: source for name, source in PORTABLE.items()
                if not source.startswith(("build/", ".deps/"))}
SOURCE_FILES["INNOSETUP-NOTICE.txt"] = "third_party/INNOSETUP-NOTICE.txt"


def _desktop_manifest(image):
    """Read resource 24/1 from the x64 GUI build without loading the program."""
    pe, = struct.unpack_from("<I", image, 0x3C)
    signature, machine, sections, optional_size, flags = struct.unpack_from("<4sHH12xHH", image, pe)
    opt = pe + 24
    magic, subsystem, directories = struct.unpack_from("<H66xH38xI", image, opt)
    # Require IMAGE_FILE_EXECUTABLE_IMAGE without IMAGE_FILE_DLL.
    if (image[:2] != b"MZ" or signature != b"PE\0\0" or machine != 0x8664
            or (flags & 0x2002) != 2 or optional_size < 136 or magic != 0x20B or subsystem != 2):
        raise ValueError("Expected an x64 GUI executable for MicDrop.exe")

    # The third PE32+ data directory gives a virtual address, not a file offset.
    base, size = struct.unpack_from("<II", image, opt + 128)
    if not 3 <= directories <= (optional_size - 112) // 8 or not base or not size:
        raise ValueError("Missing MicDrop.exe resource directory")
    for i in range(sections):
        section = opt + optional_size + i * 40
        virtual_size, address, raw_size, offset = struct.unpack_from("<IIII", image, section + 8)
        delta = base - address
        if 0 <= delta and delta + size <= min(virtual_size, raw_size):
            resources = memoryview(image)[offset + delta:offset + delta + size]
            if len(resources) == size:
                break
    else:
        raise ValueError("Invalid MicDrop.exe resource section")

    # Directory links are relative to the resource root. desktop.rc has one
    # language for the application manifest. Only the leaf holds a data RVA.
    table = 0
    for wanted in (24, 1, None):
        named, ids = struct.unpack_from("<HH", resources, table + 12)
        matches = []
        for i in range(named, named + ids):
            key, entry = struct.unpack_from("<II", resources, table + 16 + 8 * i)
            if wanted is None or key == wanted:
                matches.append(entry)
        if len(matches) != 1 or bool(matches[0] & 0x80000000) != (wanted is not None):
            raise ValueError("Expected MicDrop.exe manifest resource 24/1")
        table = matches[0] & 0x7FFFFFFF
    rva, length = struct.unpack_from("<II8x", resources, table)
    start = rva - base
    if start < 0 or not length or start + length > size:
        raise ValueError("Invalid MicDrop.exe manifest data")
    return bytes(resources[start:start + length])


def prepare(root=ROOT):
    root, root_parent = anchor_nonlink(root)
    output = root / "build/host"
    # Validate all inputs before copying anything. Missing notices fail the build.
    for name, source in PORTABLE.items():
        reject_links(root / source, stop=root_parent)
        reject_links(output / name, stop=root_parent)
        if not (root / source).is_file():
            raise ValueError(f"Missing Windows package input: {source}")
        if (root / source).stat().st_size == 0:
            raise ValueError(f"Empty Windows package input: {source}")
    manifest = root / "apps/windows-host/resources/desktop.manifest"
    reject_links(manifest, stop=root_parent)
    if not manifest.is_file():
        raise ValueError("Missing Windows package input: desktop.manifest")
    try:
        embedded = _desktop_manifest((root / PORTABLE["MicDrop.exe"]).read_bytes())
    except struct.error as exc:
        raise ValueError("Malformed MicDrop.exe headers or resources") from exc
    if embedded != manifest.read_bytes():
        raise ValueError("MicDrop.exe does not embed this checkout's desktop.manifest")
    output.mkdir(parents=True, exist_ok=True)
    for name, source in PORTABLE.items():
        if (root / source).resolve() != (output / name).resolve():
            shutil.copyfile(root / source, output / name)


if __name__ == "__main__":
    prepare()
