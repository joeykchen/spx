package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestPlayerGetterImports(t *testing.T) {
	out := filepath.Join("..", "..", "core", "project", "method_player_gen.go")
	imports := map[string]string{"reflect": "reflect"}
	if err := checkPlayer(out, render(imports, map[string][]string{"Zoom": {"float64"}})); err != nil {
		t.Fatalf("valid player getter: %v", err)
	}
	// spx already imports project. Check the candidate in memory so a
	// rejected return type cannot break subsequent generator invocations.
	imports["github.com/goplus/spx/v4"] = "spx"
	err := checkPlayer(out, render(imports, map[string][]string{"View": {"spx.Camera"}}))
	if err == nil || !strings.Contains(err.Error(), "cycle") {
		t.Fatalf("expected import cycle for spx.Camera, got %v", err)
	}
}
