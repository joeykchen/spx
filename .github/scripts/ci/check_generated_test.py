#!/usr/bin/env python3
"""Exercise generation ordering, drift policy, and local-edit protection."""

import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest


SCRIPT = Path(__file__).with_name("check_generated.sh").resolve()
BINDINGS = (
    "pkg/ispx/internal/hostgen/bindings_gen.go",
    "pkg/ispx/internal/hostgen/runtime/bindings_gen.go",
    "pkg/ispx/internal/hostgen/api.zip",
    "pkg/ispx/classes/classes_gen.go",
)


class GeneratedFilesTest(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory(prefix="spx generated check ")
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name).resolve()
        self.script = self.root / ".github/scripts/ci/check_generated.sh"
        self.script.parent.mkdir(parents=True)
        self.script.write_text(SCRIPT.read_text())
        lock = self.root / "internal/release/runtime.lock.json"
        lock.parent.mkdir(parents=True)
        lock.write_text(json.dumps({"toolchain": {"go": "1.26.7"}}))
        for binding in BINDINGS:
            path = self.root / binding
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_text("committed binding\n")
        self.generated = self.root / "internal/gdengine/manager.gen.go"
        self.generated.parent.mkdir(parents=True)
        self.generated.write_text("package gdengine\n")
        (self.root / "internal/cmd/codegen").mkdir(parents=True)
        (self.root / ".gitignore").write_text("*.out\n")
        self.git("init", "-q")
        self.git("add", ".")
        self.git("-c", "user.name=CI", "-c", "user.email=ci@example.com", "-c", "commit.gpgsign=false",
                 "commit", "--no-verify", "-qm", "fixture")
        self.bin = self.root / "bin"
        self.bin.mkdir()
        self.trace = self.root / "go-calls.jsonl"
        go = self.bin / "go"
        go.write_text(f"#!{sys.executable}\n" + r'''import json, os, sys
from pathlib import Path
root = Path(os.environ["FIXTURE_ROOT"])
trace = root / "go-calls.jsonl"
with trace.open("a") as output:
    output.write(json.dumps({"args": sys.argv[1:], "cwd": str(Path.cwd().relative_to(root)),
                             "module": os.environ.get("SPX_MODULE_SRC"),
                             "go": os.environ.get("GOTOOLCHAIN")}) + "\n")
index = len(trace.read_text().splitlines())
if index == 3:
    if binding := os.environ.get("DRIFT"):
        (root / binding).parent.mkdir(parents=True, exist_ok=True)
        (root / binding).write_text("generated binding\n")
    generated = root / "internal/gdengine/manager.gen.go"
    change = os.environ.get("CHANGE", "none")
    if change == "modified": generated.write_text("package changed\n")
    elif change == "deleted": generated.unlink()
    elif change == "untracked": generated.with_name("new.gen.go").write_text("package gdengine\n")
    elif change == "ignored": generated.with_name("coverage.out").write_text("coverage\n")
    elif change == "unrelated": (root / "local-notes.txt").write_text("unrelated work\n")
if index == int(os.environ.get("FAIL_CALL", "0")):
    sys.exit(17)
''')
        go.chmod(0o755)

    def git(self, *args):
        return subprocess.run(["git", *args], cwd=self.root, check=True, capture_output=True, text=True)

    def run_check(self, *args, **env):
        return subprocess.run(["bash", str(self.script), *args], cwd=self.bin, capture_output=True, text=True,
                              env={**os.environ, "PATH": f"{self.bin}{os.pathsep}{os.environ['PATH']}",
                                   "FIXTURE_ROOT": str(self.root), "GOTOOLCHAIN": "local",
                                   "SPX_MODULE_SRC": "external-module", **env})

    def calls(self):
        return [json.loads(line) for line in self.trace.read_text().splitlines()] if self.trace.exists() else []

    def test_generation_order_and_locked_host_compiler(self):
        result = self.run_check()
        self.assertEqual(result.returncode, 0, result.stderr + result.stdout)
        self.assertEqual(self.calls(), [
            {"args": ["run", "."], "cwd": "internal/cmd/codegen",
             "module": str(self.root / "godot_modules/spx"), "go": "local"},
            {"args": ["generate", "./cmd/spx/internal/command/..."], "cwd": ".",
             "module": "external-module", "go": "local"},
            {"args": ["generate", "./pkg/ispx"], "cwd": ".",
             "module": "external-module", "go": "go1.26.7"},
        ])

    def test_rejects_drift_in_host_outputs(self):
        for binding in BINDINGS:
            with self.subTest(binding=binding):
                self.git("restore", "--", *BINDINGS)
                self.trace.unlink(missing_ok=True)
                result = self.run_check(DRIFT=binding)
                self.assertEqual(result.returncode, 1, result.stderr)
                self.assertIn(binding, result.stdout)
                self.assertEqual(len(self.calls()), 3)

    def test_other_generated_changes_fail_and_unrelated_files_do_not(self):
        for change, expected in (("modified", 1), ("deleted", 1), ("untracked", 1),
                                 ("ignored", 0), ("unrelated", 0)):
            with self.subTest(change=change):
                self.git("restore", "--", "internal/gdengine")
                self.generated.with_name("new.gen.go").unlink(missing_ok=True)
                self.trace.unlink(missing_ok=True)
                result = self.run_check(CHANGE=change)
                self.assertEqual(result.returncode, expected, result.stderr + result.stdout)

    def test_generator_failure_stops_following_phases(self):
        for index in (1, 2, 3):
            with self.subTest(index=index):
                self.trace.unlink(missing_ok=True)
                result = self.run_check(FAIL_CALL=str(index))
                self.assertEqual(result.returncode, 17, result.stderr)
                self.assertEqual(len(self.calls()), index)

    def test_local_or_staged_binding_edits_are_preserved_before_generation(self):
        for binding in BINDINGS:
            for staged in (False, True):
                with self.subTest(binding=binding, staged=staged):
                    self.git("restore", "--source=HEAD", "--staged", "--worktree", "--", *BINDINGS)
                    path = self.root / binding
                    path.write_text("local changes\n")
                    if staged:
                        self.git("add", binding)
                    result = self.run_check()
                    self.assertEqual(result.returncode, 1)
                    self.assertIn(binding, result.stderr)
                    self.assertEqual(path.read_text(), "local changes\n")
                    staged_text = "local changes\n" if staged else "committed binding\n"
                    self.assertEqual(self.git("show", f":{binding}").stdout, staged_text)
                    self.assertEqual(self.calls(), [])

    def test_untracked_host_output_fails(self):
        self.git("rm", "-q", *BINDINGS)
        self.git("-c", "user.name=CI", "-c", "user.email=ci@example.com",
                 "-c", "commit.gpgsign=false", "commit", "--no-verify", "-qm", "missing outputs")
        for binding in BINDINGS:
            with self.subTest(binding=binding):
                self.trace.unlink(missing_ok=True)
                result = self.run_check(DRIFT=binding)
                self.assertEqual(result.returncode, 1, result.stdout)
                self.assertIn("Generated files are not tracked", result.stderr)
                self.assertIn(binding, result.stderr)
                (self.root / binding).unlink()

    def test_invalid_arguments_fail_before_generation(self):
        result = self.run_check("--unknown")
        self.assertEqual(result.returncode, 2)
        self.assertEqual(self.calls(), [])


if __name__ == "__main__":
    unittest.main()
