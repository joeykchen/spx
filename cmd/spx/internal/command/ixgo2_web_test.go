// Copyright (c) 2026 The XGo Authors (xgo.dev). All rights reserved.
// Licensed under the Apache License, Version 2.0.

package command

import (
	"embed"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunBuilderPreview(t *testing.T) {
	root, err := canonicalDirectory(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(root, "space game")
	output := filepath.Join(root, "preview site")
	target := filepath.Join(root, "game source")
	script := filepath.Join(target, "tools", "ixgo2", "web", "prepare.cjs")
	wasm := filepath.Join(target, "bin", "ispx.wasm")
	readback := filepath.Join(root, "invocation.txt")
	writeCommandTestFile(t, filepath.Join(project, "main.spx"), "")
	writeCommandTestFile(t, filepath.Join(target, "gox.mod"), "")
	writeCommandTestFile(t, script, "")
	writeIxWebHost(t, wasm)
	// No Go or ixspx executable is available. Record argv without running Node.
	installCommandTestTools(t, map[string]string{"node": `printf '%s\n' "$SPX_ROOT" "$WASM_EXEC" "$@" > "$SPX_TEST_LOG"`})
	t.Setenv("SPX_TEST_LOG", readback)
	t.Setenv("IXGO2_BUILDER_WASM", "")
	t.Setenv("SPX_ROOT", "stale")
	t.Setenv("WASM_EXEC", "stale")
	setTestCommandLine(t, "spx", "run", "--mode", "builder", "--spx", target, "-o", output, "--path", project)
	cmd := &CmdTool{}
	if err := cmd.RunCmd("spx", ".spx", "test", embed.FS{}, "", "project"); err != nil {
		t.Fatal(err)
	}
	if got, want := readTestFile(t, readback), strings.Join([]string{target, ixRunner(wasm), script, wasm, project, output, ""}, "\n"); got != want {
		t.Fatalf("preview: got %q want %q", got, want)
	}
	if _, err := os.Stat(cmd.ProjectDir); !os.IsNotExist(err) {
		t.Fatal("created a project build tree")
	}
}

func TestIxWebSiblingTools(t *testing.T) {
	root, err := canonicalDirectory(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("IXGO2_BUILDER_WASM", "")
	spx := filepath.Join(root, "spx checkout")
	cli := filepath.Join(root, "installed tools")
	script := filepath.Join(cli, "web", "prepare.cjs")
	wasm := filepath.Join(cli, "ispx.wasm")
	writeCommandTestFile(t, script, "")
	writeIxWebHost(t, wasm)
	s, w, err := ixWebTools(spx, []string{cli}, false)
	if err != nil || s != script || w != wasm {
		t.Fatalf("sibling tools: %q %q %v", s, w, err)
	}
	// A checkout's own tools take precedence over an installed preview.
	localScript := filepath.Join(spx, "tools", "ixgo2", "web", "prepare.cjs")
	localWasm := filepath.Join(spx, "bin", "ispx.wasm")
	writeCommandTestFile(t, localScript, "")
	writeIxWebHost(t, localWasm)
	s, w, err = ixWebTools(spx, []string{cli}, false)
	if err != nil || s != localScript || w != localWasm {
		t.Fatalf("checkout tools: %q %q %v", s, w, err)
	}
	t.Setenv("IXGO2_BUILDER_WASM", wasm)
	s, w, err = ixWebTools(spx, []string{cli}, false)
	if err != nil || s != localScript || w != wasm {
		t.Fatalf("explicit Wasm: %q %q %v", s, w, err)
	}
	t.Setenv("IXGO2_BUILDER_WASM", filepath.Join(root, "missing"))
	if _, _, err := ixWebTools(spx, []string{cli}, false); err == nil {
		t.Error("ignored explicit missing interpreter")
	}
}

func TestIxWebMissingTools(t *testing.T) {
	root := t.TempDir()
	t.Setenv("IXGO2_BUILDER_WASM", "")
	if _, _, err := ixWebTools(root, nil, false); err == nil || !strings.Contains(err.Error(), "SPX_ROOT/bin") {
		t.Fatalf("missing Wasm: %v", err)
	}
	writeIxWebHost(t, filepath.Join(root, "bin", "ispx.wasm"))
	if _, _, err := ixWebTools(root, nil, false); err == nil || !strings.Contains(err.Error(), "tools/ixgo2/web/prepare.cjs") {
		t.Fatalf("missing preview script: %v", err)
	}
}

func TestIxWebSite(t *testing.T) {
	root := t.TempDir()
	project := filepath.Join(root, "game")
	assets := filepath.Join(project, "assets")
	nested := filepath.Join(assets, "levels")
	empty := filepath.Join(root, "empty")
	file := filepath.Join(root, "used", "file")
	for _, dir := range []string{nested, empty} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	writeCommandTestFile(t, file, "keep")
	for _, out := range []string{empty, filepath.Join(root, "new", "site")} {
		if _, err := ixWebSite(project, out); err != nil {
			t.Errorf("reject %q: %v", out, err)
		}
	}
	for _, out := range []string{project, file, filepath.Dir(file), filepath.Join(project, "preview"), filepath.Join(nested, "a", "b")} {
		if _, err := ixWebSite(project, out); err == nil {
			t.Errorf("accepted unsafe output %q", out)
		}
	}
	if readTestFile(t, file) != "keep" {
		t.Error("overwrote output")
	}
	t.Run("alias", func(t *testing.T) {
		alias := filepath.Join(root, "elsewhere")
		if err := os.Symlink(nested, alias); err != nil {
			t.Skip(err)
		}
		for _, out := range []string{alias, filepath.Join(alias, "a", "b")} {
			if _, err := ixWebSite(project, out); err == nil {
				t.Errorf("accepted alias %q", out)
			}
		}
	})
}

func TestRunBuilderRejectsIncompatibleFlags(t *testing.T) {
	for _, args := range [][]string{
		{"run", "--mode", "builder"},
		{"run", "--mode", "builder", "--headless"},
		{"run", "--mode", "builder", "--movie"},
		{"run", "--mode", "builder", "--quit-after", "30"},
		{"run", "--mode", "builder", "--", "--fixed-fps", "30"},
		{"exportweb", "--mode", "builder"},
	} {
		setTestCommandLine(t, append([]string{"spx"}, args...)...)
		if err := new(CmdTool).RunCmd("spx", ".spx", "test", embed.FS{}, "", "project"); err == nil || !strings.Contains(err.Error(), "builder") {
			t.Errorf("%q: %v", args, err)
		}
	}
}

func TestRunWebPreviewOwnsOnlyTemporarySite(t *testing.T) {
	tmp := t.TempDir()
	for _, key := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(key, tmp)
	}
	root, project := t.TempDir(), t.TempDir()
	t.Setenv("SPX_ROOT", root)
	t.Setenv("IXGO2_BUILDER_WASM", "")
	t.Setenv("IXGO2_ROOT", "")
	writeCommandTestFile(t, filepath.Join(project, "main.spx"), "original")
	writeCommandTestFile(t, filepath.Join(root, "tools/ixgo2/web/prepare.cjs"), "")
	writeIxWebHost(t, filepath.Join(root, "bin/ispx.wasm"))
	log := filepath.Join(root, "site")
	t.Setenv("SPX_TEST_LOG", log)
	// Stop after staging so the test never opens a browser or blocks on a server.
	installCommandTestTools(t, map[string]string{"node": `test -d "$4"; printf %s "$4" > "$SPX_TEST_LOG"; exit 17`})
	setTestCommandLine(t, "spx", "run", "--mode", "web", "--headless", "--path", project)
	err := new(CmdTool).RunCmd("spx", ".spx", "test", embed.FS{}, "", "project")
	if err == nil || !strings.Contains(err.Error(), "--mode web: prepare preview") {
		t.Fatalf("expected staging failure, got %v", err)
	}
	site := readTestFile(t, log)
	if filepath.Dir(site) != tmp || !strings.HasPrefix(filepath.Base(site), "spx-web-") {
		t.Fatalf("unexpected preview site %q", site)
	}
	if _, err := os.Stat(site); !os.IsNotExist(err) {
		t.Fatalf("temporary preview still exists: %v", err)
	}
	if readTestFile(t, filepath.Join(project, "main.spx")) != "original" {
		t.Fatal("changed the project")
	}
}
