# SPDX-License-Identifier: MPL-2.0
import os
from pathlib import Path
import re
import shutil
import subprocess
import tempfile
import unittest

REPO_ROOT = Path(__file__).resolve().parent.parent
WORKFLOWS_DIR = REPO_ROOT / ".github" / "workflows"
INIT_SCRIPT_PATH = REPO_ROOT / ".github" / "gradle" / "maven-central-mirror.init.gradle"
GRADLE_PROPERTIES_PATH = REPO_ROOT / "apps" / "android" / "gradle.properties"
ANDROID_SETTINGS_PATH = REPO_ROOT / "apps" / "android" / "settings.gradle.kts"
SCREENSHOTS_WORKFLOW_PATH = WORKFLOWS_DIR / "android-screenshots.yml"

GOOGLE_MIRROR_URL = "https://maven-central.storage-download.googleapis.com/maven2/"
MAVEN_CENTRAL_URL = "https://repo.maven.apache.org/maven2/"
EXPECTED_CACHE_READ_ONLY = "cache-read-only: ${{ github.event_name != 'push' || github.ref != 'refs/heads/main' }}"


def parse_workflow_jobs(text):
    """Extract top-level jobs and their raw step blocks from a GitHub Actions workflow."""
    lines = text.splitlines()
    jobs = {}
    in_jobs = False
    current_job = None
    job_lines = []

    for line in lines:
        if not in_jobs:
            if line == "jobs:":
                in_jobs = True
            continue
        if line and not line[0].isspace() and not line.startswith("#"):
            break
        match = re.match(r"^  ([A-Za-z0-9_-]+):\s*$", line)
        if match:
            if current_job is not None:
                jobs[current_job] = "\n".join(job_lines)
            current_job = match.group(1)
            job_lines = []
        elif current_job is not None:
            job_lines.append(line)

    if current_job is not None:
        jobs[current_job] = "\n".join(job_lines)

    parsed = {}
    for job_id, body in jobs.items():
        steps = []
        in_steps = False
        current_step = []
        for line in body.splitlines():
            if not in_steps:
                if re.match(r"^    steps:\s*$", line):
                    in_steps = True
                continue
            if re.match(r"^    [A-Za-z0-9_-]+:", line):
                break
            if re.match(r"^      -\s", line):
                if current_step:
                    steps.append("\n".join(current_step))
                current_step = [line]
            elif current_step:
                current_step.append(line)
        if current_step:
            steps.append("\n".join(current_step))
        parsed[job_id] = steps
    return parsed


class AndroidBuildToolsTests(unittest.TestCase):
    def test_gradle_and_ci_use_supported_build_tools(self):
        # AGP 9.5 ignores older pins and requests 36.0.0 even on a provisioned runner.
        version = "36.0.0"
        for module in ("app", "pairing-check"):
            with self.subTest(module=module):
                script = ANDROID_SETTINGS_PATH.parent / module / "build.gradle.kts"
                self.assertRegex(
                    script.read_text(encoding="utf-8"),
                    rf'(?m)^\s*buildToolsVersion\s*=\s*"{re.escape(version)}"\s*$',
                )

        for workflow, job in (
            ("build.yml", "android"),
            ("build.yml", "android-pairing"),
            ("android-screenshots.yml", "screenshots"),
            ("draft-release.yml", "packages"),
        ):
            with self.subTest(workflow=workflow, job=job):
                jobs = parse_workflow_jobs((WORKFLOWS_DIR / workflow).read_text(encoding="utf-8"))
                installs = [step for step in jobs[job] if "bash tools/ci_sdkmanager_install.sh" in step]
                self.assertEqual(len(installs), 1)
                self.assertIn(f'"build-tools;{version}"', installs[0])
                if job == "android":
                    for tool in ("zipalign", "apksigner"):
                        self.assertIn(f"$ANDROID_HOME/build-tools/{version}/{tool}", "\n".join(jobs[job]))

        draft_release = (REPO_ROOT / "tools" / "draft_release.py").read_text(encoding="utf-8")
        self.assertIn(f'/ "build-tools" / "{version}"', draft_release)


class CiGradleMirrorTests(unittest.TestCase):
    def test_init_script_exists_and_declares_google_mirror_and_central_fallback(self):
        self.assertTrue(INIT_SCRIPT_PATH.is_file(), f"Missing {INIT_SCRIPT_PATH}")
        content = INIT_SCRIPT_PATH.read_text(encoding="utf-8")
        self.assertIn("SPDX-License-Identifier: MPL-2.0", content)
        self.assertIn(GOOGLE_MIRROR_URL, content)
        self.assertIn(MAVEN_CENTRAL_URL, content)
        self.assertIn("gradle.beforeSettings", content)
        self.assertIn("gradle.settingsEvaluated", content)
        self.assertIn("gradle.allprojects", content)

    def test_android_gradle_properties_keeps_default_repository_retries(self):
        content = GRADLE_PROPERTIES_PATH.read_text(encoding="utf-8")
        active_lines = [
            line.strip()
            for line in content.splitlines()
            if line.strip() and not line.lstrip().startswith("#")
        ]
        for forbidden in (
            "org.gradle.internal.repository.max.tentatives",
            "org.gradle.internal.repository.initial.backoff",
        ):
            for line in active_lines:
                self.assertNotIn(
                    forbidden,
                    line,
                    f"{GRADLE_PROPERTIES_PATH.name} must not override {forbidden}",
                )

    def test_local_android_settings_do_not_hardcode_ci_mirror(self):
        content = ANDROID_SETTINGS_PATH.read_text(encoding="utf-8")
        self.assertNotIn(GOOGLE_MIRROR_URL, content)
        self.assertIn("mavenCentral()", content)

    def test_all_gradle_ci_jobs_enable_main_only_cache_and_install_mirror_init_script(self):
        checked_jobs = set()
        for workflow_path in sorted(WORKFLOWS_DIR.glob("*.yml")):
            jobs = parse_workflow_jobs(workflow_path.read_text(encoding="utf-8"))
            for job_id, steps in jobs.items():
                joined = "\n".join(steps)
                uses_gradle = (
                    "gradle/actions/setup-gradle@" in joined
                    or "./gradlew" in joined
                    or "capture_emulator_screenshots.sh" in joined
                )
                if not uses_gradle:
                    continue
                job_label = f"{workflow_path.name}:{job_id}"
                checked_jobs.add(job_label)

                setup_indices = [
                    i for i, step in enumerate(steps) if "gradle/actions/setup-gradle@" in step
                ]
                self.assertEqual(
                    len(setup_indices),
                    1,
                    f"{job_label} must invoke gradle/actions/setup-gradle exactly once",
                )
                setup_idx = setup_indices[0]
                setup_step = steps[setup_idx]
                self.assertNotIn(
                    "cache-disabled: true",
                    setup_step,
                    f"{job_label} must enable main-only Gradle caching instead of cache-disabled: true",
                )
                self.assertIn(
                    EXPECTED_CACHE_READ_ONLY,
                    setup_step,
                    f"{job_label} must restrict Gradle cache writes to pushes on refs/heads/main",
                )

                mirror_indices = [
                    i
                    for i, step in enumerate(steps)
                    if ".github/gradle/maven-central-mirror.init.gradle" in step
                    and "init.d/maven-central-mirror.init.gradle" in step
                ]
                self.assertEqual(
                    len(mirror_indices),
                    1,
                    f"{job_label} must install the CI Maven Central mirror init script into init.d",
                )
                mirror_idx = mirror_indices[0]
                self.assertGreater(
                    mirror_idx,
                    setup_idx,
                    f"{job_label} must install the init script after gradle/actions/setup-gradle",
                )

                gradle_run_indices = [
                    i
                    for i, step in enumerate(steps)
                    if "./gradlew" in step or "capture_emulator_screenshots.sh" in step
                ]
                self.assertTrue(gradle_run_indices, f"{job_label} should run Gradle")
                self.assertLess(
                    mirror_idx,
                    gradle_run_indices[0],
                    f"{job_label} must install the init script before invoking Gradle",
                )

        self.assertEqual(
            checked_jobs,
            {
                "build.yml:android-pairing",
                "build.yml:android",
                "android-screenshots.yml:screenshots",
            },
        )

    def test_android_screenshots_workflow_watches_gradle_init_scripts(self):
        content = SCREENSHOTS_WORKFLOW_PATH.read_text(encoding="utf-8")
        self.assertIn("'.github/gradle/**'", content)

    @unittest.skipIf(
        os.name == "nt" or shutil.which("gradle") is None,
        "Requires local POSIX Gradle binary to exercise the init script",
    )
    def test_init_script_rewrites_repositories_and_keeps_fallback_last(self):
        gradle_bin = shutil.which("gradle")
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            gradle_home = root / "gradle-home"
            init_d = gradle_home / "init.d"
            init_d.mkdir(parents=True)
            shutil.copy2(INIT_SCRIPT_PATH, init_d / INIT_SCRIPT_PATH.name)

            env = dict(os.environ)
            env["GRADLE_USER_HOME"] = str(gradle_home)

            def run_project(name, settings_gradle, build_gradle):
                project_dir = root / name
                project_dir.mkdir()
                (project_dir / "settings.gradle").write_text(settings_gradle, encoding="utf-8")
                (project_dir / "build.gradle").write_text(build_gradle, encoding="utf-8")
                result = subprocess.run(
                    [gradle_bin, "--no-daemon", "--offline", "-q", "dumpRepos"],
                    cwd=project_dir,
                    env=env,
                    capture_output=True,
                    text=True,
                    check=False,
                )
                self.assertEqual(
                    result.returncode,
                    0,
                    f"Gradle failed for {name}:\nSTDOUT:\n{result.stdout}\nSTDERR:\n{result.stderr}",
                )
                parsed = {}
                for line in result.stdout.splitlines():
                    if "=" in line:
                        key, value = line.split("=", 1)
                        parsed[key] = value
                return parsed

            def normalize_portal(urls):
                return [
                    "https://plugins.gradle.org/m2"
                    if u.rstrip("/") == "https://plugins.gradle.org/m2"
                    else u
                    for u in urls
                ]

            # 1. Exact MicDrop settings shape with FAIL_ON_PROJECT_REPOS.
            micdrop = run_project(
                "micdrop",
                """
pluginManagement {
  repositories {
    google()
    mavenCentral()
    gradlePluginPortal()
  }
}
dependencyResolutionManagement {
  repositoriesMode.set(RepositoriesMode.FAIL_ON_PROJECT_REPOS)
  repositories {
    google()
    mavenCentral()
  }
}
rootProject.name = 'MicDropMirrorTest'
gradle.settingsEvaluated {
  println('PLUGIN=' + pluginManagement.repositories.collect { it.url.toString() }.join(','))
  println('DEP=' + dependencyResolutionManagement.repositories.collect { it.url.toString() }.join(','))
}
""",
                "tasks.register('dumpRepos') {}\n",
            )
            self.assertEqual(
                normalize_portal(micdrop["PLUGIN"].split(",")),
                [
                    "https://dl.google.com/dl/android/maven2/",
                    GOOGLE_MIRROR_URL,
                    "https://plugins.gradle.org/m2",
                    MAVEN_CENTRAL_URL,
                ],
            )
            self.assertEqual(
                micdrop["DEP"].split(","),
                [
                    "https://dl.google.com/dl/android/maven2/",
                    GOOGLE_MIRROR_URL,
                    MAVEN_CENTRAL_URL,
                ],
            )

            # 2. Empty pluginManagement gets Google mirror first, Portal second, Central fallback last.
            empty_pm = run_project(
                "empty-pm",
                """
rootProject.name = 'EmptyPluginMgmtTest'
gradle.settingsEvaluated {
  println('PLUGIN=' + pluginManagement.repositories.collect { it.url.toString() }.join(','))
}
""",
                "tasks.register('dumpRepos') {}\n",
            )
            self.assertEqual(
                normalize_portal(empty_pm["PLUGIN"].split(",")),
                [
                    GOOGLE_MIRROR_URL,
                    "https://plugins.gradle.org/m2",
                    MAVEN_CENTRAL_URL,
                ],
            )

            # 3. repo1.maven.org, duplicate mavenCentral(), and trailing custom repos keep one fallback last.
            project_repos = run_project(
                "project-repos",
                "rootProject.name = 'ProjectReposTest'\n",
                """
buildscript {
  repositories {
    mavenCentral()
    maven { name = 'extra'; url = uri('https://example.invalid/repo/') }
  }
}
repositories {
  maven { name = 'repo1'; url = uri('https://repo1.maven.org/maven2') }
  mavenCentral()
  google()
}
tasks.register('dumpRepos') {
  def bs = buildscript.repositories.collect { it.url.toString() }.join(',')
  def pr = repositories.collect { it.url.toString() }.join(',')
  doLast {
    println('BUILDSCRIPT=' + bs)
    println('PROJECT=' + pr)
  }
}
""",
            )
            self.assertEqual(
                project_repos["BUILDSCRIPT"].split(","),
                [
                    GOOGLE_MIRROR_URL,
                    "https://example.invalid/repo/",
                    MAVEN_CENTRAL_URL,
                ],
            )
            self.assertEqual(
                project_repos["PROJECT"].split(","),
                [
                    GOOGLE_MIRROR_URL,
                    GOOGLE_MIRROR_URL,
                    "https://dl.google.com/dl/android/maven2/",
                    MAVEN_CENTRAL_URL,
                ],
            )


if __name__ == "__main__":
    unittest.main()
