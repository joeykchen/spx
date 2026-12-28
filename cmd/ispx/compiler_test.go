//go:build !js && !wasip1

package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	ispx "github.com/goplus/spx/v4/pkg/ispx/runtime"
)

// Check the bytecode-only player with all bindings retained. The source
// preview also embeds a compiler and has a different dependency graph.
func TestPlayerMethodLookup(t *testing.T) {
	wasm := filepath.Join(t.TempDir(), "player.wasm")
	cmd := exec.Command("go", "build", "-mod=readonly", "-trimpath", "-ldflags=-s -w",
		"-tags=ixgo2_noreflect,ixgo2_nomemo,spx_interpreter", "-o", wasm, "./runtime")
	cmd.Env = append(os.Environ(), "GOOS=js", "GOARCH=wasm", "CGO_ENABLED=0")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build Web player: %v\n%s", err, out)
	}
	data, err := os.ReadFile(wasm)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"reflect.Value.MethodByName", "reflect.(*rtype).MethodByName"} {
		if bytes.Contains(data, []byte(name)) {
			t.Errorf("Web player retains %s", name)
		}
	}
}

// The offline compiler and Web runtime exchange only program.ixb.
func TestOfflineCompiler(t *testing.T) {
	src, out := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "main.spx"), []byte("var score int\nscore = 42\n"), 0644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("go", "run", "-mod=readonly", "./compiler", "-o", filepath.Join(out, "program.ixb"), src)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("compile project: %v\n%s", err, output)
	}
	p, err := ispx.Open(os.DirFS(out))
	if err != nil {
		t.Fatal(err)
	}
	game, err := p.Instantiate()
	if err != nil {
		t.Fatal(err)
	}
	game.MainEntry()
	if score := *game.XGoFieldPtr("score").(*int); score != 42 {
		t.Fatalf("score = %d, want 42", score)
	}
}
