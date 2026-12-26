import os
from pathlib import Path
import subprocess
import tempfile
import unittest


class BuildTest(unittest.TestCase):
    def test_publish_checks_destinations_before_replacing_files(self):
        script = Path(__file__).resolve().with_name("build.sh")
        with tempfile.TemporaryDirectory() as temp:
            out = Path(temp) / "previous build"
            (out / "ispx.wasm.tags").mkdir(parents=True)
            files = [out / name for name in ("program.ixb", "program.ixb.json", "ispx.wasm", "wasm_exec.js")]
            for file in files:
                file.write_bytes(b"previous")
            result = subprocess.run(
                ["sh", script, "--publish", temp, out], env=dict(os.environ, IXGO2_ROOT=""),
                capture_output=True, text=True,
            )
            self.assertNotEqual(result.returncode, 0)
            self.assertIn("ispx.wasm.tags", result.stderr)
            for file in files:
                self.assertEqual(file.read_bytes(), b"previous")

    def test_local_interpreter(self):
        script = Path(__file__).resolve().with_name("workspace.sh")
        with tempfile.TemporaryDirectory(prefix="spx workspace ") as temp:
            base = Path(temp).resolve()
            spx, interpreter = base / "spx", base / "custom @ixgo2"
            module = "github.com/joeykchen/ixgo2"
            for path, name in (
                (spx, "sample.org/spx"),
                (spx / "cmd/ispx", "sample.org/web"),
                (spx / "cmd/ispx/ai", "sample.org/ai"),
                (interpreter, module),
            ):
                path.mkdir(parents=True)
                text = f"module {name}\n\ngo 1.26.0\n"
                if name != module:
                    text += f"require {module} v0.1.0\n"
                (path / "go.mod").write_text(text)
            original = {p: p.read_bytes() for p in base.rglob("go.mod")}

            def execute(root, command, host=""):
                env = dict(os.environ, GOPROXY="off", GOWORK="off", TMPDIR=temp, SPX_ROOT=str(spx), IXGO2_ROOT=root)
                result = subprocess.run(
                    ["sh", "-eu", "-c", '. "$0"; ixgo2_workspace "$SPX_ROOT" "$1"; ' + command, str(script), host],
                    env=env, cwd=base, capture_output=True, text=True,
                )
                self.assertFalse(list(base.glob("spx-ixgo2.*")))
                self.assertEqual(original, {p: p.read_bytes() for p in base.rglob("go.mod")})
                return result

            query = "go list -m -f '{{.Dir}}' " + module
            for host, extra in (("", []), ("cmd/ispx", ["sample.org/web"]), ("cmd/ispx/ai", ["sample.org/ai"])):
                with self.subTest(host=host):
                    command = f'cd "$SPX_ROOT"; go list -m; cd "{host or "."}"; {query}'
                    result = execute(interpreter.name, command, str(spx / host) if host else "")
                    self.assertEqual(result.returncode, 0, result.stderr)
                    self.assertEqual(result.stdout.splitlines(), ["sample.org/spx", *extra, str(interpreter)])
            self.assertEqual(execute("", 'echo "$GOWORK"').stdout, "off\n")
            self.assertEqual(execute(str(interpreter), "exit 42").returncode, 42)
            for invalid in ["missing", spx.name]:
                result = execute(invalid, "true")
                self.assertNotEqual(result.returncode, 0)
                self.assertIn("IXGO2_ROOT", result.stderr)
                self.assertIn(module, result.stderr)
                self.assertIn(invalid, result.stderr)


if __name__ == "__main__":
    unittest.main()
