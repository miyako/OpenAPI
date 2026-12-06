#!/usr/bin/env python3
"""Create an inspectable compiled ZIP and evidence without publishing a release."""
import argparse
from datetime import datetime, timezone
import json
import os
from pathlib import Path
import platform
import subprocess
import sys
import time

from build_provenance import commit, sha256, verify
from ci_config import ROOT, TARGETS, assemble, load_config, require_tool4d_host, tool4d_version
from compile_component import compile_component
from package_component import package, unpack_for_test, validate_compile
from release_assets import verify_signing_proof
from test_4d import test_4d


def accept(root, repository, tool4d, tag=None, require_apple_signing=False):
    root = Path(root).resolve()
    output = root / "build/hosted-acceptance.json"
    if any(path.is_symlink() for path in (output, *output.parents)):
        raise ValueError("hosted evidence must not traverse symlinks")
    output.parent.mkdir(parents=True, exist_ok=True)
    report = {
        "schema": 1, "scope": "hosted", "commit": commit(root),
        "host": {"system": platform.system(), "machine": platform.machine()},
        "started_at": datetime.now(timezone.utc).isoformat(),
        "result": "failed", "finished": False, "release_ready": False,
        "steps": {name: {"status": "not_run", "reason": "not exercised"} for name in (
            *("cli_test_" + target for target in TARGETS), "assembly", "source_host",
            "compile", "package", "unsigned_compiled_host", "compiled_host", "native_intel_4d", "windows_4d",
            "signing", "signing_proof", "release_download")},
    }

    def save():
        output.write_text(json.dumps(report, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")

    def root_watch(label):
        target = root / "workflow-contract.json"
        try:
            info = os.lstat(target)
            report.setdefault("root_watch", {})[label] = {
                "mode": oct(info.st_mode), "size": info.st_size,
                "mtime_ns": info.st_mtime_ns, "nlink": info.st_nlink}
        except OSError as watch_error:
            report.setdefault("root_watch", {})[label] = "unreachable: " + repr(watch_error)
        save()

    def traced(action):
        """Debug helper: capture the macOS filesystem trace of one step.

        Temporary instrumentation to identify an external process deleting
        root files during the hosted acceptance window; remove once resolved.
        """
        trace = root / "build/fs-usage.txt"
        import threading

        state = {"vanished": None}
        target = root / "workflow-contract.json"

        def watchdog():
            while state["vanished"] is None:
                if not target.exists():
                    state["vanished"] = time.time()
                    try:
                        state["ps"] = subprocess.run(
                            ["ps", "-ef"], capture_output=True, text=True, timeout=10).stdout
                    except (OSError, subprocess.SubprocessError) as ps_error:
                        state["ps"] = "ps failed: " + repr(ps_error)
                    return
                time.sleep(0.005)

        watcher = threading.Thread(target=watchdog, daemon=True)
        watcher.start()
        try:
            handle = trace.open("wb")
        except OSError:
            handle = None
        tracer = None
        if handle is not None:
            try:
                subprocess.run(["sudo", "-n", "mdutil", "-a", "-i", "off"],
                               capture_output=True, timeout=30)
                tracer = subprocess.Popen(["sudo", "-n", "fs_usage", "-w", "-b", "65536",
                                           "-f", "filesys"],
                                          stdout=handle, stderr=subprocess.DEVNULL)
            except (OSError, subprocess.SubprocessError):
                handle.close()
                handle = None
        if tracer is not None:
            time.sleep(0.5)
            if tracer.poll() is not None:
                tracer.terminate()
                tracer.wait(timeout=10)
                handle.close()
                tracer = None
                handle = None

        def run():
            try:
                return action()
            finally:
                if tracer is not None:
                    tracer.terminate()
                    try:
                        tracer.wait(timeout=10)
                    except subprocess.TimeoutExpired:
                        tracer.kill()
                        tracer.wait(timeout=10)
                    handle.close()
                watcher.join(timeout=15)
                if state["vanished"] is not None:
                    (root / "build/watchdog.json").write_text(json.dumps(
                        {key: state[key] for key in ("vanished", "ps")}, indent=2) + "\n",
                        encoding="utf-8")
        return run

    def step(name, action):
        report["steps"][name] = {"status": "failed", "reason": "step did not complete"}
        save()
        result = action()
        report["steps"][name] = {"status": "passed"}
        if isinstance(result, dict):
            report["steps"][name]["details"] = result
        save()
        return result

    save()
    try:
        config = load_config(root, initialized=True, repository=repository, tag=tag)
        report["configuration"] = config
        require_tool4d_host()
        tool = Path(tool4d).resolve()
        version, attempts = tool4d_version(tool)
        report["tool4d"] = {"version": version, "binary_sha256": sha256(tool), "version_attempts": attempts}
        for target in TARGETS:
            executable = root / "build" / target / (config["cli"] + (
                ".exe" if target == "windows-x64" else ""))
            manifest = verify(root, target, executable)
            if manifest.get("execution") != "passed":
                raise ValueError("hosted acceptance requires native CLI execution: " + target)
            report["steps"]["cli_test_" + target] = {"status": "passed", "details": manifest}
        step("assembly", lambda: assemble(root))
        source = step("source_host", lambda: test_4d(root, tool))
        (output.parent / "source-host-status.json").write_text(json.dumps(source, indent=2) + "\n")
        step("compile", lambda: compile_component(root, tool))
        archive = step("package", lambda: package(
            root, repository=repository, tag=tag or config["version"]))
        root_watch("after_package")
        assets = [archive]
        if require_apple_signing:
            unsigned_hash = sha256(archive)
            root_watch("before_unsigned")
            unsigned = step("unsigned_compiled_host", traced(lambda: test_4d(
                root, tool, unpack_for_test(root, archive))))
            root_watch("after_unsigned")
            (output.parent / "unsigned-compiled-host-status.json").write_text(
                json.dumps(unsigned, indent=2) + "\n")
            if sha256(archive) != unsigned_hash:
                raise ValueError("unsigned ZIP changed during host acceptance")
            report["unsigned_artifact"] = {
                "path": "dist/" + archive.name, "sha256": unsigned_hash, "bytes": archive.stat().st_size}

            def sign():
                helper = root / "scripts/sign_release.py"
                if not helper.is_file() or helper.is_symlink():
                    raise ValueError("Apple signing requires the verified scripts/sign_release.py helper")
                completed = subprocess.run([sys.executable, str(helper), "sign", "--root", str(root),
                                            "--require-apple-signing"], cwd=root, check=False,
                                           capture_output=True, text=True, timeout=1800)
                (root / "build/sign-output.txt").write_text(
                    "returncode: " + str(completed.returncode) + "\n--- stdout ---\n"
                    + completed.stdout + "\n--- stderr ---\n" + completed.stderr + "\n",
                    encoding="utf-8")
                if completed.returncode != 0:
                    completed.check_returncode()
                validate_compile(root, root / "component" / config["repository"], config["repository"])
                for suffix in (".dmg", "-signing.json"):
                    asset = archive.parent / (config["repository"] + suffix)
                    if not asset.is_file() or asset.is_symlink() or asset.stat().st_size == 0:
                        raise ValueError("signing did not produce a regular nonempty asset: " + asset.name)
                    assets.append(asset)

            root_watch("before_signing")
            step("signing", traced(sign))
            root_watch("after_signing")
        for asset in assets:
            if (not asset.is_file() or asset.stat().st_size == 0
                    or any(path.is_symlink() for path in (asset, *asset.parents))):
                raise ValueError("final asset must be a regular nonempty file: " + asset.name)
        report["assets"] = [
            {"path": "dist/" + asset.name, "sha256": sha256(asset), "bytes": asset.stat().st_size}
            for asset in assets]
        report["artifact"] = report["assets"][0]
        if require_apple_signing:
            step("signing_proof", lambda: verify_signing_proof(
                root, config, report["commit"], report["steps"]["compile"]["details"]["input_sha256"],
                report["unsigned_artifact"]["sha256"], report["assets"]))
        unpacked = unpack_for_test(root, archive)
        compiled = step("compiled_host", lambda: test_4d(root, tool, unpacked))
        (output.parent / "compiled-host-status.json").write_text(json.dumps(compiled, indent=2) + "\n")
        for asset, evidence in zip(assets, report["assets"]):
            if sha256(asset) != evidence["sha256"]:
                raise ValueError("final asset changed during host acceptance: " + asset.name)
        report.update(result="partial", finished=True,
                      finished_at=datetime.now(timezone.utc).isoformat(),
                      reason="Verified package; native Intel/Windows 4D and published download remain separate checks")
        save()
        evidence = archive.with_suffix(".acceptance.json")
        if any(path.is_symlink() for path in (evidence, *evidence.parents)):
            raise ValueError("stable hosted evidence must not traverse symlinks")
        evidence.write_text(json.dumps(report, indent=2, ensure_ascii=False) + "\n", encoding="utf-8")
        return report
    except (ValueError, OSError, KeyError, TypeError, subprocess.SubprocessError) as error:
        root_watch("on_failure")
        report.update(result="failed", finished=False, error=str(error))
        save()
        raise


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--root", type=Path, default=ROOT)
    parser.add_argument("--repository", required=True)
    parser.add_argument("--tool4d", type=Path, required=True)
    parser.add_argument("--tag", help="prefix-free SemVer version tag; no tag is created or published")
    parser.add_argument("--require-apple-signing", action="store_true",
                        help="require the Apple signing helper before exact final ZIP host acceptance")
    args = parser.parse_args()
    try:
        report = accept(args.root, args.repository, args.tool4d, args.tag, args.require_apple_signing)
    except (ValueError, OSError, KeyError, TypeError, subprocess.SubprocessError) as error:
        parser.exit(2, f"hosted acceptance failed (see build/hosted-acceptance.json): {error}\n")
    print(json.dumps({"artifact": report["artifact"], "finished": report["finished"],
                      "release_ready": report["release_ready"]}, indent=2))


if __name__ == "__main__":
    main()
