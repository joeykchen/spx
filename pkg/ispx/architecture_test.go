//go:build !js && !wasip1

package ispx_test

import (
	"bytes"
	"go/build"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goplus/spx/v4/internal/base/webmode"
)

// Launchers select a loader and manage the engine. Binding and instance
// details belong to the compiler and runtime packages.
func TestLauncherImports(t *testing.T) {
	for _, tc := range []struct {
		web  bool
		dirs []string
	}{
		{false, []string{".", "native", "../../cmd/ispxnative", "../../cmd/ispxnative/runtime"}},
		{true, []string{".", "web", "../../cmd/ispx", "../../cmd/ispx/runtime"}},
	} {
		ctx := build.Default
		if tc.web {
			ctx.GOOS, ctx.GOARCH, ctx.CgoEnabled = "js", "wasm", false
		}
		for _, dir := range tc.dirs {
			pkg, err := ctx.ImportDir(dir, 0)
			if err != nil {
				t.Fatal(err)
			}
			for _, dep := range pkg.Imports {
				if strings.HasPrefix(dep, "github.com/joeykchen/ixgo2/") {
					t.Errorf("%s on %s imports %s directly", dir, ctx.GOOS, dep)
				}
			}
		}
	}
}

// A host that only opens program.ixb must stay independent of source tooling,
// even when other commands in the same module compile scripts.
func TestRuntimeImports(t *testing.T) {
	const spx = "github.com/goplus/spx/v4/pkg/ispx/"
	const ixgo = "github.com/joeykchen/ixgo2/"
	const project = "../../internal/core/project"
	for _, tc := range []struct{ target, path string }{
		{"player", "./runtime"},
		{"player-wasm", "./runtime"},
		{"native", "../../cmd/ispxnative/runtime"},
		{"wasm", "./web"},
		{"cmd-wasm", "../../cmd/ispx/runtime"},
		{"interpreter-wasm", "../../cmd/ispx/runtime"},
		{"core", "../.."},
		{"core-wasm", "../.."},
		{"project", project},
		{"project-wasm", project},
	} {
		t.Run(tc.target, func(t *testing.T) {
			var tags string
			if tc.target == "interpreter-wasm" {
				tags = webmode.InterpreterTags
			}
			cmd := exec.Command("go", "list", "-deps", "-tags="+tags, "-mod=readonly", tc.path)
			cmd.Env = os.Environ()
			if strings.HasSuffix(tc.target, "wasm") {
				cmd.Env = append(cmd.Env, "GOOS=js", "GOARCH=wasm", "CGO_ENABLED=0")
			}
			data, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("go list %s: %v\n%s", tc.path, err, data)
			}
			deps := string(data)
			for _, dep := range []string{"github.com/goplus/spx/v4/fs/asset", "github.com/goplus/spx/v4/fs/zip"} {
				present := strings.Contains(deps, dep+"\n")
				if tc.target == "interpreter-wasm" && present {
					t.Errorf("Web interpreter registers %s", dep)
				}
				if tc.path == "../.." && !present {
					t.Errorf("Go projects lost the default %s handler", dep)
				}
			}
			for dep := range strings.Lines(deps) {
				dep = strings.TrimSpace(dep)
				if tc.target == "interpreter-wasm" && dep == "net/http" {
					t.Error("Web interpreter links the Go HTTP client")
				}
				// Native gameplay and project storage remain usable without
				// a scripting engine, including in a Web build.
				if tc.path == "../.." || tc.path == project {
					if dep == strings.TrimSuffix(ixgo, "/") || strings.HasPrefix(dep, ixgo) ||
						dep == strings.TrimSuffix(spx, "/") || strings.HasPrefix(dep, spx) {
						t.Errorf("game core imports %s", dep)
					}
					continue
				}
				switch dep {
				case "go/types", "go/parser", "go/ast", ixgo + "compiler", ixgo + "xgo", ixgo + "xgofront", spx + "compiler", spx + "internal/hostgen":
					t.Errorf("%s imports %s", tc.path, dep)
				}
			}
		})
	}
}

// A single unconstrained method lookup retains every exported Go method.
// Check the linked player, since import graphs include reflect for storage.
func webBinary(t *testing.T, target string) []byte {
	t.Helper()
	binary := filepath.Join(t.TempDir(), "ispx.wasm")
	cmd := exec.Command("go", "build", "-mod=readonly", "-trimpath", "-tags="+webmode.InterpreterTags, "-ldflags=-w", "-o", binary, target)
	cmd.Env = append(os.Environ(), "GOOS=js", "GOARCH=wasm", "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build %s: %v\n%s", target, err, out)
	}
	data, err := os.ReadFile(binary)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(data, []byte("/internal/engine/image.decodeProgram")) {
		t.Fatal("missing bytecode decoder symbol")
	}
	if bytes.Contains(data, []byte("/internal/engine/image.encodeProgram")) {
		t.Errorf("%s links the bytecode writer", target)
	}
	return data
}

func TestWebPreviewSymbols(t *testing.T) {
	data := webBinary(t, "../../cmd/ispx")
	for _, symbol := range []string{"/internal/hostgen/runtime.BindingContract", "/spx/v4/internal/release."} {
		if bytes.Contains(data, []byte(symbol)) {
			t.Errorf("source preview links %s", symbol)
		}
	}
}

func TestWebPlayerSymbols(t *testing.T) {
	data := webBinary(t, "../../cmd/ispx/runtime")
	for _, symbol := range []string{"reflect.(*rtype).MethodByName", "reflect.Value.MethodByName", "reflect.Value.Call", "reflect.Value.call", "reflect.callReflect"} {
		if bytes.Contains(data, []byte(symbol)) {
			t.Errorf("Web player links %s", symbol)
		}
	}
}
