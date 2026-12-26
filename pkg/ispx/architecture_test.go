//go:build !js && !wasip1

package ispx_test

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// A host that only opens program.ixb must stay independent of source tooling,
// even when other commands in the same module compile scripts.
func TestRuntimeImports(t *testing.T) {
	const spx = "github.com/goplus/spx/v4/pkg/ispx/"
	const ixgo = "github.com/joeykchen/ixgo2/"
	for _, tc := range []struct{ target, path string }{
		{"native", "../../cmd/ispxnative/runtime"},
		{"wasm", "./web"},
	} {
		t.Run(tc.target, func(t *testing.T) {
			cmd := exec.Command("go", "list", "-deps", "-tags=", "-mod=readonly", tc.path)
			cmd.Env = os.Environ()
			if tc.target == "wasm" {
				cmd.Env = append(cmd.Env, "GOOS=js", "GOARCH=wasm", "CGO_ENABLED=0")
			}
			data, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("go list %s: %v\n%s", tc.path, err, data)
			}
			for dep := range strings.Lines(string(data)) {
				switch strings.TrimSpace(dep) {
				case "go/types", "go/parser", "go/ast", ixgo + "compiler", ixgo + "xgo", ixgo + "xgofront", spx + "compiler", spx + "internal/hostgen":
					t.Errorf("%s imports %s", tc.path, dep)
				}
			}
		})
	}
}
