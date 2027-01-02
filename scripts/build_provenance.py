"""Content identity for same-source CLI builds, independent of checkout directory."""
import hashlib
import json
import os
from pathlib import Path
import subprocess


# Central Windows Authenticode evidence is written beside the executable by the
# hosted Build workflow after the pinned signing service returns the signed PE.
SIGNING_EVIDENCE_SUFFIX = ".signing-evidence.json"


def sha256(path):
    return hashlib.sha256(Path(path).read_bytes()).hexdigest()


def _digest(value):
    """Normalize a recorded SHA-256 so either digest spelling binds."""
    text = str(value or "").strip()
    if text.startswith("sha256:"):
        text = text[len("sha256:"):]
    if len(text) != 64 or any(character not in "0123456789abcdefABCDEF" for character in text):
        return None
    return text.lower()


def source_digest(root):
    root = Path(root).resolve()
    files = [root / "template.json", root / "package.json"]
    if (root / "workflow-contract.json").exists():
        files.append(root / "workflow-contract.json")
    if (root / "go.mod").is_file():
        files.append(root / "go.mod")
    for extra in ("internal", "assets/docs"):
        folder = root / extra
        if folder.is_dir():
            files += sorted(path for path in folder.rglob("*") if path.is_file())
    files += sorted(path for path in (root / "cli").rglob("*")
                    if path.is_file() and path.relative_to(root / "cli").parts[0] not in {"target", "build"})
    digest = hashlib.sha256()
    for path in files:
        if any(parent.is_symlink() for parent in [path, *path.parents]):
            raise ValueError("CLI source inputs must not traverse symlinks")
        digest.update(path.relative_to(root).as_posix().encode("utf-8") + b"\0" + path.read_bytes() + b"\0")
    return digest.hexdigest()


def commit(root):
    result = subprocess.run(["git", "rev-parse", "--show-toplevel", "HEAD"], cwd=root,
                            capture_output=True, text=True)
    if result.returncode:
        return None  # Disposable Use-this-template validation fixtures may have no .git.
    lines = result.stdout.splitlines()
    if len(lines) != 2:
        return None
    # A component may be hosted inside a larger worktree (monorepo): the
    # enclosing repository's HEAD is its release revision, matching the exact
    # dispatch SHA the workflows bind evidence to. Only reject roots outside
    # any repository (or outside the resolved toplevel).
    toplevel = Path(lines[0]).resolve()
    if not Path(root).resolve().is_relative_to(toplevel):
        return None
    return lines[1]


def record(root, target, executable, tested, toolchain):
    status = {"schema": 1, "target": target, "source_sha256": source_digest(root),
              "commit": commit(root), "binary_sha256": sha256(executable),
              "execution": "passed" if tested else "not_run", "toolchain": toolchain}
    executable.with_name("build-manifest.json").write_text(json.dumps(status, indent=2) + "\n")
    return status


def signed_chain(executable, status):
    """Bind a centrally signed Windows binary to its recorded unsigned build.

    The build manifest keeps proving that the *unsigned* executable came from
    the recorded source revision. When the central signing service evidence is
    present beside the executable, the shipped binary must be exactly the
    signed transformation of that recorded build: the evidence's original hash
    binds the manifest binary and its signed hash binds the shipped bytes.
    Returns the parsed evidence, or None when the build is unsigned.
    """
    evidence_path = executable.with_name(executable.name + SIGNING_EVIDENCE_SUFFIX)
    if not evidence_path.exists():
        return None
    if evidence_path.is_symlink() or not evidence_path.is_file():
        raise ValueError("Windows signing evidence must be a regular file")
    try:
        evidence = json.loads(evidence_path.read_text(encoding="utf-8"))
    except (UnicodeDecodeError, json.JSONDecodeError) as error:
        raise ValueError("Windows signing evidence is not valid JSON") from error
    source = evidence.get("source") if isinstance(evidence, dict) else None
    files = evidence.get("files") if isinstance(evidence, dict) else None
    if (not isinstance(evidence, dict) or evidence.get("schema_version") != 1
            or not isinstance(source, dict) or not isinstance(files, list)):
        raise ValueError("Windows signing evidence is malformed")
    if len(files) != 1:
        raise ValueError("Windows signing evidence must record exactly one file")
    item = files[0] if isinstance(files[0], dict) else {}
    signature = item.get("signature") if isinstance(item.get("signature"), dict) else None
    original_hash = _digest(status["binary_sha256"])
    signed_hash = sha256(executable)
    # The central signing service records the dispatch revision (the run's
    # head SHA). The combined Build flow prepares an immutable child commit
    # after version bumping and builds from that prepared commit. Accept the
    # signed evidence when it names either the manifest commit or the recorded
    # dispatch commit that the prepared manifest commit descends from.
    dispatch_commit = os.environ.get("DISPATCH_SHA")
    commit_bound = source.get("commit") == status["commit"] or (
        bool(dispatch_commit) and source.get("commit") == dispatch_commit)
    if (item.get("path") != executable.name
            or _digest(item.get("original_sha256")) != original_hash
            or _digest(item.get("signed_sha256")) != signed_hash
            or original_hash == signed_hash
            or not commit_bound
            or not isinstance(signature, dict)
            or signature.get("valid") is not True
            or signature.get("timestamped") is not True):
        raise ValueError(
            "shipped Windows binary does not match the recorded central signing evidence")
    return evidence


def verify(root, target, executable):
    manifest = executable.with_name("build-manifest.json")
    if not manifest.is_file() or manifest.is_symlink():
        raise ValueError("missing build-manifest.json; rebuild all targets from the current source")
    status = json.loads(manifest.read_text())
    evidence_path = executable.with_name(executable.name + SIGNING_EVIDENCE_SUFFIX)
    shipped = evidence_path.exists() or evidence_path.is_symlink()
    if (status.get("target") != target or status.get("source_sha256") != source_digest(root)
            or status.get("commit") != commit(root)
            or (not shipped and status.get("binary_sha256") != sha256(executable))):
        raise ValueError("stale or mixed-source CLI build manifest: " + target)
    if shipped:
        # The shipped bytes are the signed transformation of the recorded
        # build; the evidence chain, not the raw manifest, binds them.
        signed_chain(executable, status)
    return status
