# SPDX-License-Identifier: MPL-2.0
"""Contract tests ensuring signing and store-publishing secrets stay main-only and environment-gated."""

from pathlib import Path
import re
import unittest

REPO_ROOT = Path(__file__).resolve().parent.parent
WORKFLOWS_DIR = REPO_ROOT / ".github" / "workflows"
BUILD_WORKFLOW = WORKFLOWS_DIR / "build.yml"
IOS_WORKFLOW = WORKFLOWS_DIR / "ios.yml"

MAIN_REF_EXPR = "github.ref == 'refs/heads/main'"
NON_PR_EXPR = "github.event_name != 'pull_request'"
DISPATCH_EXPR = "github.event_name == 'workflow_dispatch'"

SIGNING_JOBS = {
    "build.yml:host",
    "build.yml:android",
    "ios.yml:ios",
}
DEDICATED_SIGNING_JOBS = {
    "build.yml:sign-windows",
}
STORE_PUBLISH_JOBS = {
    "build.yml:publish-play",
    "ios.yml:publish-testflight",
}


def parse_workflow(text):
    """Return {job_id: {'header': str, 'steps': [str, ...]}} for a GitHub Actions workflow."""
    lines = text.splitlines()
    raw_jobs = {}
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
                raw_jobs[current_job] = job_lines
            current_job = match.group(1)
            job_lines = []
        elif current_job is not None:
            job_lines.append(line)

    if current_job is not None:
        raw_jobs[current_job] = job_lines

    parsed = {}
    for job_id, body_lines in raw_jobs.items():
        header_lines = []
        steps = []
        in_steps = False
        current_step = []
        for line in body_lines:
            if not in_steps:
                if re.match(r"^    steps:\s*$", line):
                    in_steps = True
                else:
                    header_lines.append(line)
                continue
            if re.match(r"^    [A-Za-z0-9_-]+:", line):
                if current_step:
                    steps.append("\n".join(current_step))
                    current_step = []
                in_steps = False
                header_lines.append(line)
                continue
            if re.match(r"^      -\s", line):
                if current_step:
                    steps.append("\n".join(current_step))
                current_step = [line]
            elif current_step:
                current_step.append(line)
        if current_step:
            steps.append("\n".join(current_step))
        parsed[job_id] = {
            "header": "\n".join(header_lines),
            "steps": steps,
        }
    return parsed


def header_field(header, field):
    match = re.search(rf"^    {re.escape(field)}:\s*(.+)$", header, re.MULTILINE)
    return match.group(1).strip() if match else ""


def step_if_condition(step_text):
    match = re.search(r"^        if:\s*(.+)$", step_text, re.MULTILINE)
    return match.group(1).strip() if match else ""


def step_run_body(step_text):
    lines = step_text.splitlines()
    for idx, line in enumerate(lines):
        match = re.match(r"^        run:\s*(.*)$", line)
        if not match:
            continue
        first = match.group(1).strip()
        if first in ("|", ">", "|-", ">-", "|+", ">+"):
            body = []
            for sub in lines[idx + 1 :]:
                if sub and not sub.startswith("          "):
                    break
                body.append(sub)
            return "\n".join(body)
        return first
    return ""


class ReleaseWorkflowHardeningTests(unittest.TestCase):
    def test_ios_simulator_requires_a_verified_bundle_but_not_artifact_retention(self):
        steps = parse_workflow(IOS_WORKFLOW.read_text(encoding="utf-8"))["ios"]["steps"]
        verify, = (s for s in steps if "tools/check_ios_bundle.py build/ios/MicDrop.ipa" in s)
        retain, = (s for s in steps if "id: ios_ipa" in s)
        simulator, = (s for s in steps if "id: simulator" in s)
        evidence, = (s for s in steps if "name: ios-simulator-results" in s)
        self.assertLess(steps.index(verify), steps.index(retain))
        self.assertLess(steps.index(retain), steps.index(simulator))
        self.assertNotIn("continue-on-error", retain)
        self.assertIn("id: verify_ipa", verify)
        self.assertEqual(
            step_if_condition(simulator),
            "${{ !cancelled() && steps.verify_ipa.outcome == 'success' && "
            "(github.event_name == 'pull_request' || github.event_name == 'push' || inputs.simulator_tests) }}",
        )
        self.assertLess(steps.index(simulator), steps.index(evidence))
        self.assertEqual(
            step_if_condition(evidence),
            "${{ !cancelled() && (steps.simulator.outcome == 'success' || steps.simulator.outcome == 'failure') }}",
        )
        self.assertIn(
            "upload-to-github: ${{ github.event_name == 'push' || inputs.upload_artifacts == true "
            "|| steps.simulator.outcome == 'failure' }}",
            evidence,
        )

    def test_optional_iphone_run_is_pinned_before_draft_creation_and_rechecked_before_download(self):
        jobs = parse_workflow((WORKFLOWS_DIR / "draft-release.yml").read_text(encoding="utf-8"))
        prepare = jobs["prepare"]
        step, = (s for s in prepare["steps"] if "draft_release.py prepare" in s)
        self.assertIn("IOS_RUN_ID: ${{ inputs.ios_run_id }}", step)
        self.assertIn('--ios-run-id "$IOS_RUN_ID"', step_run_body(step))
        for name in ("ios_run_id", "ios_attempt"):
            self.assertIn(name + ": ${{ steps.prepare.outputs." + name + " }}", prepare["header"])

        packages = jobs["packages"]
        self.assertEqual(header_field(packages["header"], "needs"), "prepare")
        steps = packages["steps"]
        check, = (s for s in steps if "id: ios_meta" in s)
        download, = (s for s in steps if "name: ios-ipa-retained" in s)
        upload, = (s for s in steps if "--platform ios --ios-ipa" in s)
        self.assertLess(steps.index(check), steps.index(download))
        self.assertLess(steps.index(download), steps.index(upload))
        for step in (check, download, upload):
            self.assertEqual(step_if_condition(step), "matrix.platform == 'android' && inputs.ios_run_id != ''")
            self.assertIn("${{ needs.prepare.outputs.ios_run_id }}", step)
        for step in (check, upload):
            self.assertIn("IOS_ATTEMPT: ${{ needs.prepare.outputs.ios_attempt }}", step)
        self.assertIn('str(run.get("run_attempt")) != os.environ["IOS_ATTEMPT"]', step_run_body(check))
        self.assertIn('dr.retained(', step_run_body(upload))

    def test_every_workflow_secret_reference_is_main_only_and_environment_scoped(self):
        seen_secret_jobs = set()
        for workflow_path in sorted(WORKFLOWS_DIR.glob("*.yml")):
            jobs = parse_workflow(workflow_path.read_text(encoding="utf-8"))
            for job_id, job in jobs.items():
                label = f"{workflow_path.name}:{job_id}"
                job_env = header_field(job["header"], "environment")
                job_if = header_field(job["header"], "if")

                for step in job["steps"]:
                    step_if = step_if_condition(step)
                    for line in step.splitlines():
                        stripped = line.strip()
                        if stripped.startswith("#") or "secrets." not in stripped:
                            continue
                        # GITHUB_TOKEN is the automatic per-job token, not a signing/store secret.
                        if re.fullmatch(r".*secrets\.GITHUB_TOKEN.*", stripped):
                            continue
                        seen_secret_jobs.add(label)
                        if label in STORE_PUBLISH_JOBS:
                            self.assertEqual(
                                job_env,
                                "store-publish",
                                f"{label} must bind environment: store-publish",
                            )
                            self.assertIn(DISPATCH_EXPR, job_if, f"{label} must require workflow_dispatch")
                            self.assertIn(MAIN_REF_EXPR, job_if, f"{label} must require refs/heads/main")
                        elif label in DEDICATED_SIGNING_JOBS:
                            self.assertEqual(
                                job_env,
                                "release-signing",
                                f"{label} must bind environment: release-signing",
                            )
                            self.assertIn(NON_PR_EXPR, job_if, f"{label} must exclude pull_request")
                            self.assertIn(MAIN_REF_EXPR, job_if, f"{label} must require refs/heads/main")
                        elif label in SIGNING_JOBS:
                            self.assertIn("'release-signing'", job_env, f"{label} must bind release-signing on main")
                            self.assertIn(NON_PR_EXPR, job_env, f"{label} environment must exclude pull_request")
                            self.assertIn(MAIN_REF_EXPR, job_env, f"{label} environment must require refs/heads/main")
                            inline_guarded = NON_PR_EXPR in stripped and MAIN_REF_EXPR in stripped
                            step_guarded = NON_PR_EXPR in step_if and MAIN_REF_EXPR in step_if
                            self.assertTrue(
                                inline_guarded or step_guarded,
                                f"{label} secret reference must be gated on non-PR refs/heads/main: {stripped}",
                            )
                        else:
                            self.fail(f"Unexpected secret reference in unhardened job {label}: {stripped}")

        self.assertEqual(seen_secret_jobs, SIGNING_JOBS | DEDICATED_SIGNING_JOBS | STORE_PUBLISH_JOBS)

    def test_release_signing_environments_bind_main_non_pr_only(self):
        build_jobs = parse_workflow(BUILD_WORKFLOW.read_text(encoding="utf-8"))
        ios_jobs = parse_workflow(IOS_WORKFLOW.read_text(encoding="utf-8"))

        host_env = header_field(build_jobs["host"]["header"], "environment")
        self.assertIn(NON_PR_EXPR, host_env)
        self.assertIn(MAIN_REF_EXPR, host_env)
        self.assertIn("matrix.os == 'macos-26'", host_env)
        self.assertIn("'release-signing'", host_env)

        sign_win_header = build_jobs["sign-windows"]["header"]
        self.assertEqual(header_field(sign_win_header, "environment"), "release-signing")
        sign_win_if = header_field(sign_win_header, "if")
        self.assertIn(NON_PR_EXPR, sign_win_if)
        self.assertIn(MAIN_REF_EXPR, sign_win_if)

        android_env = header_field(build_jobs["android"]["header"], "environment")
        self.assertIn(NON_PR_EXPR, android_env)
        self.assertIn(MAIN_REF_EXPR, android_env)
        self.assertIn("'release-signing'", android_env)

        ios_env = header_field(ios_jobs["ios"]["header"], "environment")
        self.assertIn(NON_PR_EXPR, ios_env)
        self.assertIn(MAIN_REF_EXPR, ios_env)
        self.assertIn("'release-signing'", ios_env)

    def test_oidc_id_token_write_is_restricted_to_main_only_windows_signing_job(self):
        oidc_jobs = set()
        for workflow_path in sorted(WORKFLOWS_DIR.glob("*.yml")):
            text = workflow_path.read_text(encoding="utf-8")
            top_level = text.split("\njobs:", 1)[0]
            self.assertNotIn("id-token: write", top_level, f"Top-level OIDC permission in {workflow_path.name}")
            jobs = parse_workflow(text)
            for job_id, job in jobs.items():
                if "id-token: write" in job["header"]:
                    oidc_jobs.add(f"{workflow_path.name}:{job_id}")
        self.assertEqual(oidc_jobs, {"build.yml:sign-windows"})

    def test_latency_pip_install_requires_hashes_and_wheels(self):
        build_text = BUILD_WORKFLOW.read_text(encoding="utf-8")
        self.assertIn("--require-hashes --only-binary=:all: --requirement tools/latency/requirements.txt", build_text)
        req_text = (REPO_ROOT / "tools" / "latency" / "requirements.txt").read_text(encoding="utf-8")
        self.assertIn("--hash=sha256:", req_text)

    def test_android_debug_keystore_is_not_exposed_on_pull_requests_or_feature_branches(self):
        build_jobs = parse_workflow(BUILD_WORKFLOW.read_text(encoding="utf-8"))
        android_steps = "\n".join(build_jobs["android"]["steps"])
        matches = [
            line.strip()
            for line in android_steps.splitlines()
            if "secrets.MICDROP_DEBUG_KEYSTORE_BASE64" in line
        ]
        self.assertEqual(len(matches), 1)
        self.assertIn(NON_PR_EXPR, matches[0])
        self.assertIn(MAIN_REF_EXPR, matches[0])
        self.assertIn("|| ''", matches[0])

    def test_play_publish_is_main_only_gated_and_fails_early_off_main(self):
        build_jobs = parse_workflow(BUILD_WORKFLOW.read_text(encoding="utf-8"))
        android_steps = build_jobs["android"]["steps"]
        guard_indices = [
            i for i, step in enumerate(android_steps) if "Require main branch for Google Play publication" in step
        ]
        self.assertEqual(len(guard_indices), 1)
        guard_step = android_steps[guard_indices[0]]
        self.assertIn("github.ref != 'refs/heads/main'", step_if_condition(guard_step))
        self.assertIn(DISPATCH_EXPR, step_if_condition(guard_step))
        self.assertNotIn("${{", step_run_body(guard_step), "Guard step must not interpolate expressions into shell")

        signing_indices = [i for i, step in enumerate(android_steps) if "Prepare Android" in step]
        self.assertTrue(signing_indices)
        self.assertLess(guard_indices[0], signing_indices[0], "Play ref guard must fail before signing steps")

        publish_header = build_jobs["publish-play"]["header"]
        self.assertEqual(header_field(publish_header, "environment"), "store-publish")
        publish_if = header_field(publish_header, "if")
        self.assertIn(DISPATCH_EXPR, publish_if)
        self.assertIn(MAIN_REF_EXPR, publish_if)
        self.assertIn("inputs.play_track != 'none'", publish_if)

    def test_testflight_publish_is_split_behind_store_publish_and_least_privileged(self):
        ios_jobs = parse_workflow(IOS_WORKFLOW.read_text(encoding="utf-8"))
        ios_steps = ios_jobs["ios"]["steps"]
        ios_joined = "\n".join(ios_steps)

        for secret_name in ("APPLE_API_PRIVATE_KEY_BASE64", "APPLE_API_KEY_ID", "APPLE_API_ISSUER_ID"):
            self.assertNotIn(
                secret_name,
                ios_joined,
                f"ios build job must not access {secret_name}; keep App Store Connect API keys in publish-testflight",
            )

        guard_indices = [
            i for i, step in enumerate(ios_steps) if "Require main branch for TestFlight publication" in step
        ]
        self.assertEqual(len(guard_indices), 1)
        guard_step = ios_steps[guard_indices[0]]
        self.assertIn("github.ref != 'refs/heads/main'", step_if_condition(guard_step))
        self.assertIn(DISPATCH_EXPR, step_if_condition(guard_step))
        self.assertIn("inputs.upload_testflight == true", step_if_condition(guard_step))
        self.assertNotIn("${{", step_run_body(guard_step), "Guard step must not interpolate expressions into shell")

        signing_indices = [i for i, step in enumerate(ios_steps) if "Prepare iOS App Store signing" in step]
        self.assertEqual(len(signing_indices), 1)
        self.assertLess(guard_indices[0], signing_indices[0], "TestFlight ref guard must fail before signing")

        self.assertIn("publish-testflight", ios_jobs)
        pub_header = ios_jobs["publish-testflight"]["header"]
        self.assertEqual(header_field(pub_header, "environment"), "store-publish")
        self.assertIn("ios", header_field(pub_header, "needs"))
        pub_if = header_field(pub_header, "if")
        self.assertIn(DISPATCH_EXPR, pub_if)
        self.assertIn(MAIN_REF_EXPR, pub_if)
        self.assertIn("inputs.upload_testflight == true", pub_if)

        pub_steps = "\n".join(ios_jobs["publish-testflight"]["steps"])
        self.assertIn("needs.ios.outputs.signed-ipa-sha256", pub_steps)
        self.assertIn("shasum -a 256 --check --strict", pub_steps)
        self.assertIn("tools/check_ios_bundle.py", pub_steps)
        self.assertIn("--signed", pub_steps)
        self.assertIn("codesign --verify --deep --strict", pub_steps)
        self.assertIn("tools/apple_signing.py upload-testflight", pub_steps)

    def test_required_branch_protection_check_names_are_preserved(self):
        build_jobs = parse_workflow(BUILD_WORKFLOW.read_text(encoding="utf-8"))
        expected = {
            "host": "Host and native contracts (${{ matrix.os }})",
            "rendezvous": "Remote rendezvous contracts and service",
            "android-pairing": "Android pairing platform contracts",
            "android": "Android arm64 app",
            "ios-package": "iPhone portable Swift contracts",
            "ios-format": "iPhone Swift formatting",
        }
        for job_id, expected_name in expected.items():
            self.assertEqual(
                header_field(build_jobs[job_id]["header"], "name"),
                expected_name,
                f"build.yml:{job_id} must preserve required branch-protection check name",
            )

    def test_android_build_requires_the_webrtc_runtime_in_both_packages(self):
        steps = parse_workflow(BUILD_WORKFLOW.read_text(encoding="utf-8"))["android"]["steps"]
        for artifact, retention in (
            ("apk/debug/app-debug.apk", "android_apk"),
            ("bundle/release/app-release.aab", "android_bundle_identity"),
        ):
            with self.subTest(artifact=artifact):
                package = f"apps/android/app/build/outputs/{artifact}"
                command = f"tools/check_android_page_sizes.py {package}"
                check, = (s for s in steps if command in step_run_body(s))
                retain, = (s for s in steps if f"id: {retention}" in s)
                self.assertIn(f"{command} --require-webrtc", step_run_body(check))
                self.assertLess(steps.index(check), steps.index(retain))
                self.assertNotIn("continue-on-error", check)

    def test_offline_guides_are_checked_before_retaining_each_phone_build(self):
        for workflow, job, package, retention in (
            (BUILD_WORKFLOW, "android", "apps/android/app/build/outputs/apk/debug/app-debug.apk", "android_apk"),
            (BUILD_WORKFLOW, "android", "apps/android/app/build/outputs/bundle/release/app-release.aab", "android_bundle_identity"),
            (IOS_WORKFLOW, "ios", "build/ios/MicDrop.ipa", "ios_ipa"),
            (IOS_WORKFLOW, "ios", "build/ios/MicDrop-signed.ipa", "ios_signed_ipa"),
        ):
            with self.subTest(package=package):
                steps = parse_workflow(workflow.read_text(encoding="utf-8"))[job]["steps"]
                check, = (s for s in steps if f"tools/check_setup_guides.py {package}" in step_run_body(s))
                retain, = (s for s in steps if f"id: {retention}" in s)
                self.assertLess(steps.index(check), steps.index(retain))
                self.assertNotIn("continue-on-error", check)


if __name__ == "__main__":
    unittest.main()
