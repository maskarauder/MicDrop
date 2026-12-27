# SPDX-License-Identifier: MPL-2.0
"""Keep screenshot CI sensitive to visible changes without rebuilding for every audio edit."""

from pathlib import Path
import re
import unittest

ROOT = Path(__file__).resolve().parents[1]
ANDROID = "apps/android/app/src/main/java/com/maskarauder/micdrop/"
CORE = "apps/ios/MicDropKit/Sources/MicDropCore/"


def screenshot_paths(platform, event):
    text = (ROOT / ".github/workflows" / f"{platform}-screenshots.yml").read_text(encoding="utf-8")
    # Read just this event's paths, not workflow steps that also mention these files.
    block = text.split(f"\n  {event}:\n", 1)[1]
    block = re.split(r"\n {0,2}\S", block, maxsplit=1)[0]
    return set(re.findall(r"^      - '([^']+)'$", block.split("    paths:\n", 1)[1], re.M))


def selected(paths, source):
    # The workflows use literal paths, single-segment * and recursive **.
    for pattern in paths:
        regex = re.escape(pattern).replace(r"\*\*", ".*").replace(r"\*", "[^/]*")
        if re.fullmatch(regex, source):
            return True
    return False


class ScreenshotPathsTests(unittest.TestCase):
    def test_android_scene_inputs(self):
        paths = screenshot_paths("android", "pull_request")
        for path in (
            "internal/version/version.properties",
            "apps/android/app/src/main/AndroidManifest.xml",
            "apps/android/gradle.properties",
            "apps/android/gradlew",
            ANDROID + "OutputSelection.kt",
            ANDROID + "MicrophoneSelection.kt",
            ANDROID + "MainActivity.kt",
            "apps/android/app/src/main/res/values/strings.xml",
        ):
            with self.subTest(path=path):
                self.assertTrue(selected(paths, path))
        self.assertFalse(selected(paths, ANDROID + "StreamReceiver.kt"))
        self.assertFalse(selected(paths, ANDROID + "MicrophoneService.kt"))

    def test_ios_scene_inputs_on_both_events(self):
        paths = screenshot_paths("ios", "pull_request")
        self.assertEqual(paths, screenshot_paths("ios", "push"))
        for path in (
            "internal/version/version.properties",
            CORE + "Output/OutputKind.swift",
            CORE + "Microphone/MicrophoneKind.swift",
            CORE + "Presentation/ControlsDeriver.swift",
            "apps/ios/MicDrop/UI/DiagnosticsSectionView.swift",
        ):
            with self.subTest(path=path):
                self.assertTrue(selected(paths, path))
        self.assertFalse(selected(paths, "apps/ios/MicDrop/Session/SessionController.swift"))
        self.assertFalse(selected(paths, CORE + "Microphone/MicrophoneView.swift"))
