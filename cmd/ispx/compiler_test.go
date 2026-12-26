//go:build !js && !wasip1

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	ispx "github.com/goplus/spx/v4/pkg/ispx/runtime"
)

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
	if score := *game.SPXFieldPtr("score").(*int); score != 42 {
		t.Fatalf("score = %d, want 42", score)
	}
}
