package command

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRunIxgo2Flags(t *testing.T) {
	t.Setenv("SPX_ROOT", "")
	setTestCommandLine(t, "spx", "runweb")
	web := new(CmdTool)
	if err := web.parseCommandLineArgs(web.initializeFlags()); err != nil {
		t.Fatal(err)
	}
	if web.Args.SPXRoot != "" {
		t.Fatalf("runweb must default to installed assets, got checkout %q", web.Args.SPXRoot)
	}

	t.Setenv("SPX_ROOT", "my checkout")
	for _, args := range [][]string{{"my game"}, {"--path", "my game"}} {
		setTestCommandLine(t, append([]string{"spx", "run", "--quit-after", "42", "--headless"}, args...)...)
		cmd := new(CmdTool)
		if err := cmd.parseCommandLineArgs(cmd.initializeFlags()); err != nil {
			t.Fatal(err)
		}
		if cmd.ixSource() != "my checkout" || cmd.Args.QuitAfter != 42 || !cmd.Args.HeadlessMode || cmd.Args.Path != "my game" {
			t.Fatalf("lost arguments: %+v", cmd.Args)
		}
	}
}

// A relocated interpreter is selected without leaving a replacement or
// generated package in either checkout.
func TestBuildIxgo2Host(t *testing.T) {
	dir := t.TempDir()
	root, spx := filepath.Join(dir, "custom checkout"), filepath.Join(dir, "spx")
	tools := filepath.Join(spx, "cmd", "ispx")
	mod := filepath.Join(root, "go.mod")
	writeCommandTestFile(t, mod, "module example.org/unrelated\n\ngo 1.26.0\n")
	writeCommandTestFile(t, filepath.Join(root, "runtime", "value.go"), "package runtime\nconst Version = 2\n")
	const original = "module example.org/spx\n\ngo 1.26.0\nrequire " + ixgo2ModulePath + " v0.1.0\nreplace " + ixgo2ModulePath + " => ../local\n"
	writeCommandTestFile(t, filepath.Join(spx, "go.mod"), original)
	t.Setenv("IXGO2_BUILDER_WASM", "")
	t.Setenv("IXGO2_ROOT", root)
	t.Setenv("GOPROXY", "off")
	t.Setenv("GOWORK", filepath.Join(dir, "missing.work"))
	t.Setenv("GOFLAGS", "")
	writeCommandTestFile(t, filepath.Join(tools, "main.go"), `//go:build ixgo2_noreflect && ixgo2_nomemo && js

package main
import (
 _ "embed"
 ixgo2 "`+ixgo2ModulePath+`/runtime"
)
//go:embed _script/input.go
var input string
func main(){println(ixgo2.Version, input)}`)
	embedded := filepath.Join(tools, "_script/input.go")
	writeCommandTestFile(t, embedded, "package example")
	if _, err := ixWebHost(spx, nil, true); err == nil || !strings.Contains(err.Error(), "IXGO2_ROOT") || !strings.Contains(err.Error(), ixgo2ModulePath) {
		t.Fatalf("expected module diagnostic for an unrelated checkout, got %v", err)
	}
	writeCommandTestFile(t, mod, "module "+ixgo2ModulePath+"\n\ngo 1.26.0\n")
	wasm, err := ixWebHost(spx, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	if wasm != filepath.Join(spx, "bin", "ispx.wasm") || !ixWebReady(wasm) {
		t.Fatalf("missing host, loader or build tags for %s", wasm)
	}
	if readTestFile(t, filepath.Join(spx, "go.mod")) != original {
		t.Fatal("modified module")
	}

	t.Setenv("IXGO2_ROOT", "")
	t.Run("reuse without Go", func(t *testing.T) {
		t.Setenv("PATH", t.TempDir())
		if got, err := ixWebHost(spx, nil, true); err != nil || got != wasm {
			t.Fatalf("reuse: %q %v", got, err)
		}
	})
	previous := readTestFile(t, wasm)
	writeCommandTestFile(t, filepath.Join(root, "runtime", "value.go"), "package runtime\nconst Version = 3\n")
	writeCommandTestFile(t, wasm+".tags", "ixgo2\n")
	if err := os.Rename(root, filepath.Join(dir, "local")); err != nil {
		t.Fatal(err)
	}
	if _, err := ixWebHost(spx, nil, true); err != nil {
		t.Fatal(err)
	}
	if !ixWebReady(wasm) || readTestFile(t, wasm) == previous {
		t.Fatal("reused an obsolete Web runtime")
	}
	// A valid old host should remain usable for prebuilt-only exports.
	// A source run must see changes even when tags and filenames match.
	previous = readTestFile(t, wasm)
	writeCommandTestFile(t, embedded, "package example\nconst Added = true")
	if _, err := ixWebHost(spx, nil, false); err != nil || readTestFile(t, wasm) != previous {
		t.Fatalf("prebuilt-only export: %v", err)
	}
	if _, err := ixWebHost(spx, nil, true); err != nil {
		t.Fatal(err)
	}
	if readTestFile(t, wasm) == previous {
		t.Fatal("reused Wasm with stale go:embed data")
	}
}

func TestIxDesktopHost(t *testing.T) {
	dir, err := canonicalDirectory(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cli, checkout := filepath.Join(dir, "installed"), filepath.Join(dir, "SPX source")
	src := filepath.Join(dir, "main.go")
	bridge := filepath.Join("ixgo2-runtime", "bridge")
	bin := filepath.Join(cli, bridge)
	writeCommandTestFile(t, src, "package main\nfunc main() {}\n")
	t.Setenv("GOWORK", "off")
	t.Setenv("GOFLAGS", "")
	for _, tags := range []string{"ixgo2", ixDesktopTags} {
		cmd := exec.Command("go", "build", "-tags", tags, "-o", bin, src)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("build %s: %s: %v", tags, out, err)
		}
		if ixBridgeReady(bin) != (tags == ixDesktopTags) {
			t.Fatalf("incorrect cache decision for %s", tags)
		}
	}

	// Explicit checkouts also work with a prebuilt bridge and no compiler.
	local := filepath.Join(checkout, "bin", bridge)
	writeCommandTestFile(t, local, readTestFile(t, bin))
	t.Setenv("PATH", t.TempDir())
	t.Setenv("IXGO2_ROOT", "")
	missing := filepath.Join(dir, "missing")
	for _, tc := range []struct{ env, flag, want string }{
		{"", "", ""},
		{checkout, "", local},
		{missing, checkout, local},
		{checkout, missing, ""},
	} {
		t.Setenv("SPX_ROOT", tc.env)
		args := []string{"spx", "run"}
		if tc.flag != "" || tc.env == "" {
			args = append(args, "--spx="+tc.flag)
		}
		setTestCommandLine(t, args...)
		cmd := new(CmdTool)
		if err := cmd.parseCommandLineArgs(cmd.initializeFlags()); err != nil {
			t.Fatal(err)
		}
		if tc.env == "" && tc.flag == "" {
			if cmd.Args.SPXRoot != "" {
				t.Fatal("explicit --spx= must select the installed runtime")
			}
			continue
		}
		got, err := ixDesktopHost(cmd.Args.SPXRoot, "bridge")
		if got != tc.want || (err != nil) != (tc.want == "") {
			t.Errorf("SPX_ROOT=%q --spx=%q: got %q, %v; want %q", tc.env, tc.flag, got, err, tc.want)
		}
	}
}

func writeIxWebHost(t *testing.T, wasm string) {
	t.Helper()
	writeCommandTestFile(t, wasm, "ixgo2")
	writeCommandTestFile(t, ixRunner(wasm), "matching Go loader")
	writeCommandTestFile(t, wasm+".tags", "preview ixgo2_noreflect,ixgo2_nomemo,spx_interpreter\n")
}

func TestIxWebCache(t *testing.T) {
	t.Setenv("IXGO2_BUILDER_WASM", "")
	root, err := canonicalDirectory(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	wasm := filepath.Join(root, "bin", "ispx.wasm")
	writeCommandTestFile(t, wasm, "old")
	writeCommandTestFile(t, ixRunner(wasm), "old loader")
	if _, err := ixWebHost(root, nil, false); err == nil || !strings.Contains(err.Error(), "tools/ixgo2/build.sh") {
		t.Fatalf("no upgrade instructions for unmarked host: %v", err)
	}

	// The published runtime has the same build tags but only runs its own image.
	for _, marker := range []string{ixDesktopTags, "preview ixgo2_noreflect,ixgo2_nomemo", "ixgo2_noreflect,ixgo2_nomemo,spx_interpreter"} {
		writeCommandTestFile(t, wasm+".tags", marker+"\n")
		if ixWebReady(wasm) {
			t.Errorf("accepted non-preview or outdated host %q", marker)
		}
	}
	writeIxWebHost(t, wasm)
	if !ixWebReady(wasm) {
		t.Fatal("rejected the preview marker")
	}

	for _, path := range []string{wasm, ixRunner(wasm)} {
		writeIxWebHost(t, wasm)
		after := time.Now().Add(time.Minute)
		if err := os.Chtimes(path, after, after); err != nil {
			t.Fatal(err)
		}
		if ixWebReady(wasm) {
			t.Errorf("accepted replaced %s", path)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if ixWebReady(wasm) {
			t.Errorf("accepted missing %s", path)
		}
	}

	override := filepath.Join(root, "custom.wasm")
	writeCommandTestFile(t, override, "explicit")
	t.Setenv("IXGO2_BUILDER_WASM", override)
	t.Setenv("IXGO2_ROOT", filepath.Join(root, "missing"))
	for _, build := range []bool{true, false} {
		if got, err := ixWebHost(root, nil, build); err != nil || got != override {
			t.Fatalf("override: %s %v", got, err)
		}
	}
}
