import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[1]
VERSION_RESPONSE = b'{"protocol":1,"version":"1.1.10"}\n'
sys.path.insert(0, str(ROOT / "scripts"))
from build_cli import smoke_test
from bump_release import plan


class OpenAPICLI(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        if os.environ.get("TEST_CLI_LANGUAGE") == "none":
            raise unittest.SkipTest("native CLI execution explicitly disabled")
        cls.temp = tempfile.TemporaryDirectory(prefix="openapi test ")
        cls.addClassCleanup(cls.temp.cleanup)
        cls.binary = Path(cls.temp.name) / ("openapi.exe" if os.name == "nt" else "openapi")
        subprocess.run(["go", "build", "-o", str(cls.binary), "."], cwd=ROOT / "cli",
                       check=True, capture_output=True, timeout=180)

    def test_native_contract(self):
        config = json.loads((ROOT / "template.json").read_text())
        smoke_test(self.binary, config["version"], ROOT / "tests/cli-contract.json")

    def test_version(self):
        result = subprocess.run([str(self.binary), "--version"], check=True,
                                capture_output=True, timeout=10)
        self.assertEqual(result.stdout, VERSION_RESPONSE)

    def test_destination_version_surfaces(self):
        config = json.loads((ROOT / "template.json").read_text())
        _, changes = plan(ROOT, config["version"], "miyako/OpenAPI")
        self.assertEqual(changes, {})

    def test_literal_arguments(self):
        for value in ['日本語 "quoted" \\backslash; \'$()\'', "line\nbreak", "trailing\\", "<>&", " "]:
            with self.subTest(value=value):
                result = subprocess.run([str(self.binary), "probe", "--text", value],
                                        check=True, capture_output=True, timeout=10)
                self.assertEqual(json.loads(result.stdout)["text"], value)
                self.assertEqual(result.stderr, b"")

    def run_cli(self, *args, timeout=15):
        result = subprocess.run([str(self.binary), *args],
                                capture_output=True, timeout=timeout)
        self.assertEqual(
            result.returncode, 0,
            f"exit {result.returncode} for {args}\n"
            f"stdout: {result.stdout.decode(errors='replace')}\n"
            f"stderr: {result.stderr.decode(errors='replace')}")
        return result

    def test_inspect_generate_validate_export_protocol(self):
        demo = ROOT / "examples/demo-project"
        with tempfile.TemporaryDirectory(prefix="openapi-proto-") as tmp:
            spec = Path(tmp) / "openapi.json"
            inspect_res = self.run_cli("inspect", "--project", str(demo), "--protocol")
            inspect_json = json.loads(inspect_res.stdout)
            self.assertEqual(inspect_json["protocol"], 1)
            self.assertIsInstance(inspect_json["project"], dict)

            gen_res = self.run_cli("generate", "--project", str(demo),
                                   "--output", str(spec), "--format", "json", "--protocol")
            self.assertTrue(spec.exists())
            self.assertGreater(len(json.loads(gen_res.stdout)["spec"]), 0)

            val_res = self.run_cli("validate", "--file", str(spec), "--protocol")
            self.assertTrue(json.loads(val_res.stdout)["valid"])

            exp_res = self.run_cli("export", "--file", str(spec),
                                   "--target", "typescript", "--protocol")
            self.assertIn("interface Company", json.loads(exp_res.stdout)["code"])

    def test_eof_shuts_down(self):
        result = subprocess.run([str(self.binary), "serve", "--protocol", "--file",
                                 str(ROOT / "examples/demo-project/openapi.yaml"),
                                 "--listen", "127.0.0.1:0"],
                                input=b"", capture_output=True, timeout=10)
        self.assertEqual(result.returncode, 0, result.stderr)
        frames = [json.loads(line) for line in result.stdout.decode("utf-8").splitlines() if line]
        self.assertEqual([frame.get("kind") for frame in frames], ["ready"])


if __name__ == "__main__":
    unittest.main()
