"""Reject incompatible or malformed native libraries before APK publication."""
import tempfile
import unittest
import zipfile
from pathlib import Path

from check_android_page_sizes import (
    ELF_HEADER, PROGRAM_HEADER, PT_GNU_RELRO, PT_LOAD, check_apk, check_elf)


def library(alignment=0x4000, address=0, relro_end=0x8000, machine=183):
    image = bytearray(512)
    ident = b"\x7fELF\x02\x01\x01" + bytes(9)
    ELF_HEADER.pack_into(image, 0, ident, 3, machine, 1, 0, 64, 0, 0, 64, 56, 2, 0, 0, 0)
    PROGRAM_HEADER.pack_into(image, 64, PT_LOAD, 5, 0, address, 0, len(image), 0x10000, alignment)
    PROGRAM_HEADER.pack_into(image, 120, PT_GNU_RELRO, 4, 0, 0, 0, 0, relro_end, 1)
    return image


class AndroidPageSizeTest(unittest.TestCase):
    def test_accepts_16kb_and_larger_load_alignment(self):
        check_elf(library())
        check_elf(library(alignment=0x10000))

    def test_rejects_load_alignment_and_mapping_incompatibility(self):
        with self.assertRaisesRegex(ValueError, "LOAD alignment"):
            check_elf(library(alignment=0x1000))
        with self.assertRaisesRegex(ValueError, "congruent"):
            check_elf(library(address=0x1000))

    def test_rejects_4kb_relro_even_when_loads_are_16kb_aligned(self):
        with self.assertRaisesRegex(ValueError, "RELRO end"):
            check_elf(library(relro_end=0x9000))

    def test_rejects_truncated_program_headers(self):
        with self.assertRaisesRegex(ValueError, "Truncated ELF"):
            check_elf(b"\x7fELF")
        with self.assertRaisesRegex(ValueError, "program-header table"):
            check_elf(library()[:160])

    def test_aligned_libraries_must_match_the_packaged_abi(self):
        with tempfile.TemporaryDirectory() as directory:
            for filename, folder in (("app.apk", "lib"), ("app.aab", "base/lib")):
                path = Path(directory) / filename
                arm = f"{folder}/arm64-v8a/libaudio.so"
                x86 = f"{folder}/x86_64/libaudio.so"
                with self.subTest(filename=filename):
                    with zipfile.ZipFile(path, "w") as package:
                        package.writestr(arm, library(machine=183))
                        package.writestr(x86, library(machine=62))
                    check_apk(path)
                    with zipfile.ZipFile(path, "w") as package:
                        package.writestr(arm, library(machine=62))
                        package.writestr(x86, library(machine=183))
                    with self.assertRaises(ValueError) as failure:
                        check_apk(path)
                    self.assertIn(arm, str(failure.exception))
                    self.assertIn(x86, str(failure.exception))

    def test_micdrop_requires_one_arm64_webrtc_library_in_the_app(self):
        with tempfile.TemporaryDirectory() as directory:
            for suffix, root, misplaced in (("apk", "", "base/"), ("aab", "base/", "feature/")):
                path = Path(directory) / f"micdrop.{suffix}"
                runtime = "lib/arm64-v8a/libjingle_peerconnection_so.so"
                expected = root + runtime
                for case, extra in (
                    ("missing", []),
                    ("misplaced", [misplaced + runtime]),
                    ("duplicate", [expected, expected]),
                    ("present", [expected]),
                ):
                    with self.subTest(suffix=suffix, case=case):
                        with zipfile.ZipFile(path, "w") as package:
                            # A different, correctly aligned library used to suffice.
                            package.writestr(root + "lib/arm64-v8a/libaux.so", library())
                            for member in extra:
                                if member in package.namelist():
                                    with self.assertWarns(UserWarning):
                                        package.writestr(member, library())
                                else:
                                    package.writestr(member, library())
                        if case == "present":
                            check_apk(path, require_webrtc=True)
                        else:
                            with self.assertRaisesRegex(ValueError, "libjingle_peerconnection_so"):
                                check_apk(path, require_webrtc=True)

    def test_checks_every_packaged_library(self):
        with tempfile.TemporaryDirectory() as directory:
            apk = Path(directory) / "fixture.apk"
            with zipfile.ZipFile(apk, "w") as package:
                package.writestr("lib/arm64-v8a/libjingle_peerconnection_so.so", library())
                package.writestr("lib/arm64-v8a/libdependency.so", library(alignment=0x1000))
            with self.assertRaisesRegex(ValueError, "libdependency.so: LOAD alignment"):
                check_apk(apk)

    def test_checks_app_bundle_module_libraries(self):
        with tempfile.TemporaryDirectory() as directory:
            valid_aab = Path(directory) / "valid.aab"
            with zipfile.ZipFile(valid_aab, "w") as package:
                package.writestr("base/lib/arm64-v8a/libjingle_peerconnection_so.so", library())
                package.writestr(
                    "BUNDLE-METADATA/com.android.tools.build.debugsymbols/arm64-v8a/libjingle_peerconnection_so.so.sym",
                    b"not-a-runtime-elf",
                )
            check_apk(valid_aab)

            bad_aab = Path(directory) / "bad.aab"
            with zipfile.ZipFile(bad_aab, "w") as package:
                package.writestr("base/lib/arm64-v8a/libjingle_peerconnection_so.so", library(alignment=0x1000))
            with self.assertRaisesRegex(ValueError, "base/lib/arm64-v8a/libjingle_peerconnection_so.so: LOAD alignment"):
                check_apk(bad_aab)


if __name__ == "__main__":
    unittest.main()
