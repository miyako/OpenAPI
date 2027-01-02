"""Central Windows signing artifacts and their provenance chain stay bound."""
import hashlib
import json
import os
from pathlib import Path
import shutil
import sys
import tempfile
import unittest
from unittest.mock import patch

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT / "scripts"))
import verify_signed_windows_artifact as verifier
from build_provenance import record, signed_chain, verify

CENTRAL_WORKFLOW = (
    "miyako/4d-windows-signing/.github/workflows/sign-windows.yml"
    "@64b109de5473650452815bffe045dc2006abfaf4"
)
HEAD_SHA = "c" * 40
POLICY_SHA = "b" * 40


def synthetic_pe(marker):
    """A minimal x64 PE32+ header image, distinct per marker."""
    data = bytearray(128)
    data[0:2] = b"MZ"
    data[0x3C:0x40] = (64).to_bytes(4, "little")
    data[64:68] = b"PE\0\0"
    data[68:70] = (0x8664).to_bytes(2, "little")
    data[88:90] = (0x20B).to_bytes(2, "little")
    data[-len(marker):] = marker
    return bytes(data)


def evidence_files(executable="openapi.exe", unsigned=b"unsigned bytes", signed=b"signed bytes"):
    return {
        "original_sha256": hashlib.sha256(unsigned).hexdigest(),
        "signed_sha256": hashlib.sha256(signed).hexdigest(),
    }


def source_binding(**overrides):
    source = {
        "repository": "miyako/OpenAPI",
        "repository_id": "1462232414",
        "owner_id": "1725068",
        "workflow_ref": "miyako/OpenAPI/.github/workflows/build.yml@refs/heads/main",
        "service_workflow_ref": CENTRAL_WORKFLOW,
        "ref": "refs/heads/main",
        "event": "workflow_dispatch",
        "commit": HEAD_SHA,
        "run_id": "123",
        "run_attempt": "1",
        "artifact_id": "42",
        "artifact_sha256": "sha256:" + "d" * 64,
        "policy_ref": "miyako/4d-windows-signing@refs/heads/main",
        "policy_sha": POLICY_SHA,
    }
    source.update(overrides)
    return source


def evidence(source=None, signature=None, files=None):
    unsigned, signed = synthetic_pe(b"original"), synthetic_pe(b"signed!!")
    signature = dict(signature) if signature is not None else {
        "valid": True, "timestamped": True, "subject": verifier.PUBLISHER_SUBJECT,
        "profile_eku": verifier.PROFILE_EKU,
        "signer_root_sha256": verifier.SIGNER_ROOT_SHA256,
        "timestamp_root_sha256": verifier.TIMESTAMP_ROOT_SHA256,
    }
    item = dict(evidence_files(unsigned=unsigned, signed=signed),
                path=files[0] if files else "openapi.exe", signature=signature)
    return {
        "schema_version": 1,
        "source": dict(source_binding(), **(source or {})),
        "files": [item],
    }


def artifact(root, document=None, executable="openapi.exe"):
    root = Path(root)
    (root / "original").mkdir(parents=True, exist_ok=True)
    (root / "signed").mkdir(parents=True, exist_ok=True)
    (root / f"original/{executable}").write_bytes(synthetic_pe(b"original"))
    (root / f"signed/{executable}").write_bytes(synthetic_pe(b"signed!!"))
    (root / "evidence.json").write_text(
        json.dumps(evidence() if document is None else document), encoding="utf-8")
    return root


class VerifySignedWindowsArtifactTests(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary.cleanup)
        self.root = Path(self.temporary.name)
        self.expected = {
            "run_id": "123", "run_attempt": "1", "head_sha": HEAD_SHA,
            "artifact_id": "77", "artifact_digest": "sha256:" + "e" * 64,
            "unsigned_artifact_id": "42", "unsigned_artifact_digest": "d" * 64,
        }

    def artifact(self, document=None):
        return artifact(self.root, document)

    def check(self, document=None):
        return verifier._verify_artifact_files(self.artifact(document), self.expected)

    def test_well_formed_artifact_binds_publisher_and_policy(self):
        evidence = self.check()
        self.assertEqual(evidence["files"][0]["path"], "openapi.exe")
        self.assertEqual(evidence["source"]["policy_sha"], POLICY_SHA)

    def test_run_and_artifact_metadata_must_match_this_run(self):
        artifact = {
            "id": "77", "expired": False,
            "name": "windows-signed-123-1",
            "digest": "sha256:" + "e" * 64,
            "workflow_run": {"id": "123", "head_sha": HEAD_SHA, "repository_id": 1462232414},
        }
        verifier._verify_artifact_metadata(artifact, self.expected)
        for mutation in (
            lambda a: a.update(id="78"),
            lambda a: a.update(expired=True),
            lambda a: a.update(name="windows-signed-123-2"),
            lambda a: a.update(digest="sha256:" + "0" * 64),
            lambda a: a["workflow_run"].update(head_sha="f" * 40),
            lambda a: a["workflow_run"].update(repository_id=999),
        ):
            with self.subTest(mutation=mutation):
                mutated = json.loads(json.dumps(artifact))
                mutation(mutated)
                with self.assertRaises(ValueError):
                    verifier._verify_artifact_metadata(mutated, self.expected)

    def test_source_binding_rejects_foreign_identity_or_artifact(self):
        for override in (
            {"repository": "miyako/shadow"},
            {"repository_id": "1463546635"},
            {"owner_id": "999"},
            {"workflow_ref": "miyako/OpenAPI/.github/workflows/ci.yml@refs/heads/main"},
            {"service_workflow_ref": CENTRAL_WORKFLOW[:-1] + "0"},
            {"ref": "refs/heads/feature"},
            {"event": "push"},
            {"commit": "f" * 40},
            {"run_id": "124"},
            {"run_attempt": "2"},
            {"artifact_id": "43"},
            {"artifact_sha256": "sha256:" + "0" * 64},
            {"policy_sha": "zz"},
        ):
            with self.subTest(override=override):
                with self.assertRaises(ValueError):
                    self.check(dict(source_binding(), **override))

    def test_signature_evidence_must_be_complete_and_pinned(self):
        for mutation in (
            {"valid": False},
            {"timestamped": False},
            {"subject": "CN=Someone Else"},
            {"profile_eku": "1.2.3"},
            {"signer_root_sha256": "0" * 64},
            {"timestamp_root_sha256": "0" * 64},
        ):
            with self.subTest(mutation=mutation):
                document = evidence()
                document["files"][0]["signature"].update(mutation)
                with self.assertRaises(ValueError):
                    self.check(document)

    def test_payload_bytes_are_verified_against_recorded_hashes(self):
        document = evidence()
        document["files"][0]["signed_sha256"] = hashlib.sha256(b"tampered").hexdigest()
        with self.assertRaises(ValueError):
            self.check(document)

    def test_identical_original_and_signed_payloads_are_rejected(self):
        document = evidence()
        same = synthetic_pe(b"identical")
        document["files"][0]["original_sha256"] = hashlib.sha256(same).hexdigest()
        document["files"][0]["signed_sha256"] = hashlib.sha256(same).hexdigest()
        self.artifact(document)
        (self.root / "signed/openapi.exe").write_bytes(same)
        with self.assertRaises(ValueError):
            verifier._verify_artifact_files(self.root, self.expected)

    def test_unexpected_layouts_and_non_pe_payloads_are_rejected(self):
        self.check()  # canonical layout passes
        cases = (
            lambda root: (root / "extra.txt").write_text("surprise"),
            lambda root: (root / "signed/openapi.exe.pdb").write_bytes(b"debug"),
            lambda root: os.symlink("evidence.json", str(root / "signed/link.json")),
            lambda root: (root / "signed/openapi.exe").write_bytes(b"not a PE at all"),
        )
        for index, mutation in enumerate(cases):
            with self.subTest(index=index):
                target = Path(self.temporary.name) / f"case-{index}"
                shutil.rmtree(target, ignore_errors=True)
                artifact(target)
                mutation(target)
                with self.assertRaises(ValueError):
                    verifier._verify_artifact_files(target, self.expected)

    def test_renamed_or_missing_executable_records_are_rejected(self):
        document = evidence(files=["shadow-cli.exe"])
        with self.assertRaises(ValueError):
            self.check(document)
        with self.subTest(case="two files"):
            document = evidence()
            document["files"].append(dict(document["files"][0], path="other.exe"))
            with self.assertRaises(ValueError):
                self.check(document)

    def test_main_verifies_api_metadata_and_prints_the_publisher(self):
        run = {"id": "123", "run_attempt": 1, "event": "workflow_dispatch",
               "path": ".github/workflows/build.yml", "head_branch": "main",
               "head_sha": HEAD_SHA, "repository": {"id": 1462232414}}
        signed_artifact = {
            "id": "77", "expired": False, "name": "windows-signed-123-1",
            "digest": "sha256:" + "e" * 64,
            "workflow_run": {"id": "123", "head_sha": HEAD_SHA, "repository_id": 1462232414},
        }
        environment = {
            "GITHUB_REPOSITORY": "miyako/OpenAPI",
            "GITHUB_WORKFLOW_REF": "miyako/OpenAPI/.github/workflows/build.yml@refs/heads/main",
            "GITHUB_RUN_ID": "123", "GITHUB_RUN_ATTEMPT": "1", "GITHUB_SHA": HEAD_SHA,
            "SIGNED_ARTIFACT_ID": "77", "SIGNED_ARTIFACT_DIGEST": "sha256:" + "e" * 64,
            "UNSIGNED_ARTIFACT_ID": "42", "UNSIGNED_ARTIFACT_DIGEST": "d" * 64,
            "GH_TOKEN": "token", "GITHUB_API_URL": "https://api.github.com",
        }
        responses = [run, signed_artifact]
        with patch.dict(os.environ, environment), patch.object(
                verifier, "_get_json", side_effect=lambda *args: responses.pop(0)):
            root = self.root / "main-run"
            artifact(root)
            with patch.object(verifier.sys, "argv", ["verify", str(root)]):
                self.assertEqual(verifier.main(), 0)
        for mutation in ({"path": ".github/workflows/ci.yml"}, {"event": "push"},
                         {"head_branch": "feature"}, {"head_sha": "f" * 40}):
            with self.subTest(mutation=mutation):
                bad_run = dict(run, **mutation)
                with patch.dict(os.environ, environment), patch.object(
                        verifier, "_get_json", side_effect=lambda *args: bad_run):
                    with patch.object(verifier.sys, "argv", ["verify", str(self.root)]):
                        self.assertEqual(verifier.main(), 1)


class ProvenanceChainTests(unittest.TestCase):
    def setUp(self):
        self.temporary = tempfile.TemporaryDirectory()
        self.addCleanup(self.temporary.cleanup)
        self.root = Path(self.temporary.name)
        (self.root / "template.json").write_text(json.dumps(
            {"schema": 1, "initialized": True, "repository": "example"}))
        (self.root / "package.json").write_text(json.dumps({"name": "example", "version": "0.1.0"}))
        executable = self.root / "build/windows-x64/openapi.exe"
        executable.parent.mkdir(parents=True)
        executable.write_bytes(synthetic_pe(b"unsigned"))
        record(self.root, "windows-x64", executable, True, "synthetic test compiler")
        self.executable = executable
        self.manifest = json.loads((executable.parent / "build-manifest.json").read_text())

    def evidence(self, signed_hash=None, **overrides):
        """Evidence binding the recorded unsigned manifest to a signed shipment."""
        signed = signed_hash or hashlib.sha256(self.executable.read_bytes()).hexdigest()
        document = {
            "schema_version": 1,
            "source": source_binding(commit=self.manifest["commit"]),
            "files": [dict(
                path="openapi.exe",
                original_sha256=self.manifest["binary_sha256"],
                signed_sha256=signed,
                signature={"valid": True, "timestamped": True},
            )],
        }
        if overrides:
            document["source"].update(overrides)
        return document

    def write_evidence(self, document=None):
        (self.executable.parent / "openapi.exe.signing-evidence.json").write_text(
            json.dumps(document if document is not None else self.evidence()), encoding="utf-8")

    def apply_shipment(self):
        """Replace the recorded build output with its signed counterpart."""
        signed = synthetic_pe(b"signed!!")
        self.signed_hash = hashlib.sha256(signed).hexdigest()
        self.write_evidence(self.evidence(signed_hash=self.signed_hash))
        self.executable.write_bytes(signed)

    def test_unsigned_builds_keep_the_recorded_manifest_binding(self):
        self.assertIsNone(signed_chain(self.executable, self.manifest))
        self.assertEqual(verify(self.root, "windows-x64", self.executable)["target"], "windows-x64")

    def test_matching_evidence_binds_the_signed_shipment(self):
        self.apply_shipment()
        chain = signed_chain(self.executable, self.manifest)
        self.assertEqual(chain["files"][0]["path"], "openapi.exe")
        verify(self.root, "windows-x64", self.executable)

    def test_dispatch_commit_is_accepted_when_recorded(self):
        signed = synthetic_pe(b"signed!!")
        self.signed_hash = hashlib.sha256(signed).hexdigest()
        dispatch = "d" * 40
        document = self.evidence(signed_hash=self.signed_hash)
        document["source"]["commit"] = dispatch
        self.write_evidence(document)
        self.executable.write_bytes(signed)
        with patch.dict(os.environ, {"DISPATCH_SHA": dispatch}):
            self.assertIsNotNone(signed_chain(self.executable, self.manifest))
        with patch.dict(os.environ, {"DISPATCH_SHA": "e" * 40}):
            with self.assertRaises(ValueError):
                signed_chain(self.executable, self.manifest)

    def test_evidence_sha256_prefixes_are_accepted(self):
        self.apply_shipment()
        document = self.evidence(signed_hash=self.signed_hash)
        document["files"][0]["original_sha256"] = "sha256:" + document["files"][0]["original_sha256"]
        self.write_evidence(document)
        self.assertIsNotNone(signed_chain(self.executable, self.manifest))

    def test_tampered_shipments_and_evidence_fail_closed(self):
        self.apply_shipment()
        cases = (
            lambda d: d["files"][0].update(signed_sha256="0" * 64),
            lambda d: d["files"][0].update(original_sha256="0" * 64),
            lambda d: d["files"][0].update(path="other.exe"),
            lambda d: d["files"][0]["signature"].update(valid=False),
            lambda d: d["files"][0]["signature"].update(timestamped=False),
            lambda d: d["files"][0]["signature"].pop("valid"),
            lambda d: d.update(files=[]),
            lambda d: d.update(schema_version=2),
            lambda d: d.update(source=None),
            lambda d: d["source"].update(commit="f" * 40),
        )
        for index, mutation in enumerate(cases):
            with self.subTest(index=index):
                document = self.evidence(signed_hash=self.signed_hash)
                mutation(document)
                self.write_evidence(document)
                with self.assertRaises(ValueError):
                    signed_chain(self.executable, self.manifest)
        with self.subTest(case="not JSON"):
            (self.executable.parent / "openapi.exe.signing-evidence.json").write_text("{broken")
            with self.assertRaises(ValueError):
                signed_chain(self.executable, self.manifest)

    def test_signed_shipment_must_replace_the_recorded_binary(self):
        signed = synthetic_pe(b"signed!!")
        self.write_evidence(self.evidence(signed_hash=hashlib.sha256(signed).hexdigest()))
        with self.assertRaises(ValueError):
            signed_chain(self.executable, self.manifest)

    def test_symlinked_evidence_is_rejected(self):
        document = self.root / "elsewhere.json"
        document.write_text(json.dumps(self.evidence()))
        link = self.executable.parent / "openapi.exe.signing-evidence.json"
        link.symlink_to(document)
        with self.assertRaises(ValueError):
            signed_chain(self.executable, self.manifest)


if __name__ == "__main__":
    unittest.main()
