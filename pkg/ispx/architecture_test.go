//go:build !js && !wasip1

package ispx_test

import (
	"go/build"
	"os"
	"os/exec"
	"strings"
	"testing"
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
	for _, tc := range []struct{ target, path string }{
		{"player", "./runtime"},
		{"player-wasm", "./runtime"},
		{"native", "../../cmd/ispxnative/runtime"},
		{"wasm", "./web"},
		{"cmd-wasm", "../../cmd/ispx/runtime"},
		{"core", "../.."},
		{"core-wasm", "../.."},
	} {
		t.Run(tc.target, func(t *testing.T) {
			cmd := exec.Command("go", "list", "-deps", "-tags=", "-mod=readonly", tc.path)
			cmd.Env = os.Environ()
			if strings.HasSuffix(tc.target, "wasm") {
				cmd.Env = append(cmd.Env, "GOOS=js", "GOARCH=wasm", "CGO_ENABLED=0")
			}
			data, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("go list %s: %v\n%s", tc.path, err, data)
			}
			for dep := range strings.Lines(string(data)) {
				dep = strings.TrimSpace(dep)
				// Native gameplay and project storage remain usable without
				// a scripting engine, including in a Web build.
				if tc.path == "../.." {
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
