"""Check Android native libraries against their ABI folders and 16 KB page alignment."""
import argparse
import struct
import zipfile
from pathlib import Path, PurePosixPath

PAGE_SIZE = 16 * 1024
ELF_HEADER = struct.Struct("<16sHHIQQQIHHHHHH")
ABI_BY_MACHINE = {62: "x86_64", 183: "arm64-v8a"}
PROGRAM_HEADER = struct.Struct("<IIQQQQQQ")
PT_LOAD = 1
PT_GNU_RELRO = 0x6474E552


def check_elf(data, *, expected_abi=None):
    if len(data) < ELF_HEADER.size:
        raise ValueError("Truncated ELF header")
    header = ELF_HEADER.unpack_from(data)
    abi = ABI_BY_MACHINE.get(header[2])
    if data[:7] != b"\x7fELF\x02\x01\x01" or header[1] != 3 or abi is None:
        raise ValueError("Expected an Android x86_64 or arm64 ELF64 shared library")
    if expected_abi is not None and abi != expected_abi:
        raise ValueError(f"ELF architecture {abi} does not match package ABI {expected_abi}")
    offset, entry_size, count = header[5], header[9], header[10]
    if (offset < ELF_HEADER.size or entry_size != PROGRAM_HEADER.size or count == 0
            or offset + entry_size * count > len(data)):
        raise ValueError("Invalid ELF program-header table")
    loads = 0
    for index in range(count):
        kind, _, file_offset, address, _, file_size, memory_size, alignment = (
            PROGRAM_HEADER.unpack_from(data, offset + index * entry_size))
        if kind == PT_LOAD:
            loads += 1
            if alignment < PAGE_SIZE or alignment & (alignment - 1):
                raise ValueError(f"LOAD alignment 0x{alignment:x} is not compatible with 16 KB pages")
            if file_offset % alignment != address % alignment:
                raise ValueError("LOAD file/virtual offsets are not congruent with their alignment")
            if file_size > memory_size or file_offset + file_size > len(data):
                raise ValueError("Invalid LOAD segment size")
        elif kind == PT_GNU_RELRO and (address + memory_size) % PAGE_SIZE:
            raise ValueError("RELRO end is not aligned to 16 KB")
    if not loads:
        raise ValueError("ELF has no LOAD segments")


def is_packaged_native_library(filename):
    if not filename.endswith(".so"):
        return False
    parts = PurePosixPath(filename).parts
    if len(parts) == 3 and parts[0] == "lib":
        return True
    if len(parts) == 4 and parts[0] != "BUNDLE-METADATA" and parts[1] == "lib":
        return True
    return False


def check_apk(path, *, require_webrtc=False):
    failures = []
    with zipfile.ZipFile(path) as apk:
        libraries = [entry for entry in apk.infolist()
                     if is_packaged_native_library(entry.filename)]
        if require_webrtc:
            # Only the base app can supply the library needed at stream startup.
            runtime = "lib/arm64-v8a/libjingle_peerconnection_so.so"
            if Path(path).suffix.lower() == ".aab":
                runtime = "base/" + runtime
            if sum(entry.filename == runtime for entry in libraries) != 1:
                raise ValueError(f"Expected exactly one WebRTC library at {runtime}")
        if not libraries:
            raise ValueError("APK/AAB contains no native libraries")
        for entry in libraries:
            try:
                # APK lib/<abi> and AAB <module>/lib/<abi> use the same final directory.
                check_elf(apk.read(entry), expected_abi=PurePosixPath(entry.filename).parent.name)
            except ValueError as error:
                failures.append(f"{entry.filename}: {error}")
            else:
                print(f"16 KB ELF alignment passed: {entry.filename}")
    if failures:
        raise ValueError("\n".join(failures))


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("apk", type=Path)
    parser.add_argument("--require-webrtc", action="store_true",
                        help="Require the MicDrop arm64 WebRTC runtime in the APK or AAB base module.")
    arguments = parser.parse_args()
    try:
        check_apk(arguments.apk, require_webrtc=arguments.require_webrtc)
    except (ValueError, zipfile.BadZipFile) as error:
        parser.exit(1, f"Android 16 KB compatibility check failed: {error}\n")
