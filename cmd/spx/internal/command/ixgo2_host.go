// Copyright (c) 2026 The XGo Authors (xgo.dev). All rights reserved.
// Licensed under the Apache License, Version 2.0.

package command

import (
	"debug/buildinfo"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/goplus/spx/v4/internal/base/fileutil"
	"github.com/goplus/spx/v4/internal/base/webmode"
	"golang.org/x/mod/modfile"
)

const (
	ixDesktopTags = "ixgo2_noreflect"
	// A project-specific runtime uses the same tags but cannot preview source.
	ixPreviewMarker = "preview " + webmode.InterpreterTags
	ixgo2ModulePath = "github.com/joeykchen/ixgo2"
)

// A local Go replacement can silently substitute an unrelated module.
func ixgo2ModuleDir(root string) (string, error) {
	dir, err := canonicalDirectory(root)
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		return "", err
	}
	if modfile.ModulePath(data) != ixgo2ModulePath {
		return "", fmt.Errorf("expected module %s in %s", ixgo2ModulePath, dir)
	}
	return dir, nil
}

// Let the Go build cache track source dependencies, including go:embed and
// local modules. Standalone installations can use a matching prebuilt host.
func ixBuildFromSource(root string) bool {
	if os.Getenv("IXGO2_ROOT") != "" {
		return true
	}
	if !ixRegularFile(filepath.Join(root, "go.mod")) {
		return false
	}
	_, err := exec.LookPath("go")
	return err == nil
}

// The checkout's host is distinct from a bridge installed with a standalone CLI.
func ixDesktopHost(spx, name string) (string, error) {
	root, err := canonicalDirectory(spx)
	if err != nil {
		return "", fmt.Errorf("set --spx or SPX_ROOT to build the ixgo2 host: %w", err)
	}
	bridge := filepath.Join(root, "bin", "ixgo2-runtime", name)
	if ixBuildFromSource(root) || !ixBridgeReady(bridge) {
		if err := buildIxHost(root, bridge, false); err != nil {
			return "", err
		}
	}
	return bridge, nil
}

// Normal web builds use only the checkout's matching host and runner.
// Prebuilt-only staging can also use an installation beside the CLI.
func ixWebHost(root string, dirs []string, build bool) (string, error) {
	if path := os.Getenv("IXGO2_BUILDER_WASM"); path != "" {
		return canonicalFile(path)
	}
	bin := filepath.Join(root, "bin")
	if !build {
		if wasm := findIxFile(append([]string{bin}, dirs...), "ispx.wasm", ixWebReady); wasm != "" {
			return canonicalFile(wasm)
		}
		return "", fmt.Errorf("missing or outdated ispx.wasm, wasm_exec.js or ispx.wasm.tags in SPX_ROOT/bin or beside spx; run tools/ixgo2/build.sh or set IXGO2_BUILDER_WASM")
	}
	wasm := filepath.Join(bin, "ispx.wasm")
	if ixBuildFromSource(root) || !ixWebReady(wasm) {
		if err := buildIxHost(root, wasm, true); err != nil {
			return "", err
		}
	}
	return wasm, nil
}

// Build only the shared host. No project files enter its dependency graph.
func buildIxHost(spx, out string, web bool) error {
	target, tags := "./cmd/ispxnative", ixDesktopTags
	if web {
		target, tags = "./cmd/ispx", webmode.InterpreterTags
	}
	work := "off"
	if root := os.Getenv("IXGO2_ROOT"); root != "" {
		root, err := ixgo2ModuleDir(root)
		if err != nil {
			return fmt.Errorf("IXGO2_ROOT: %w", err)
		}
		dir, err := os.MkdirTemp("", "spx-host-*")
		if err != nil {
			return err
		}
		defer os.RemoveAll(dir)
		work = filepath.Join(dir, "go.work")
		config := fmt.Sprintf("go 1.26.0\nuse %q\nreplace %s => %q\n", filepath.ToSlash(spx), ixgo2ModulePath, filepath.ToSlash(root))
		if err := os.WriteFile(work, []byte(config), 0600); err != nil {
			return err
		}
	}
	args := []string{"build", "-mod=readonly", "-tags", tags, "-trimpath", "-buildvcs=false", "-o", out}
	env := []string{"GOWORK=" + work}
	if web {
		args = append(args, "-ldflags=-s -w")
		env = append(env, "GOOS=js", "GOARCH=wasm", "CGO_ENABLED=0")
	} else {
		args = append(args, "-buildmode=c-shared")
		env = append(env, "CGO_ENABLED=1")
	}
	cmd := exec.Command("go", append(args, target)...)
	cmd.Dir = spx
	cmd.Env = append(cmd.Environ(), env...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("build SPX host: %w", err)
	}
	if !web {
		return nil
	}
	goenv := exec.Command("go", "env", "GOROOT")
	goenv.Dir, goenv.Env = cmd.Dir, cmd.Env
	data, err := goenv.Output()
	if err != nil {
		return err
	}
	runner, err := os.ReadFile(filepath.Join(strings.TrimSpace(string(data)), "lib/wasm/wasm_exec.js"))
	if err != nil {
		return err
	}
	if err := fileutil.WriteFileAtomic(ixRunner(out), func(f *os.File) error {
		_, err := f.Write(runner)
		return err
	}, nil); err != nil {
		return err
	}
	return os.WriteFile(out+".tags", []byte(ixPreviewMarker+"\n"), 0o644)
}

func ixRunner(wasm string) string { return filepath.Join(filepath.Dir(wasm), "wasm_exec.js") }

func ixRegularFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// Unlike Wasm, a native Go extension carries build tags readable by debug/buildinfo.
func ixBridgeReady(path string) bool {
	if !ixRegularFile(path) {
		return false
	}
	info, err := buildinfo.ReadFile(path)
	if err != nil {
		return false
	}
	for _, s := range info.Settings {
		if s.Key == "-tags" {
			return s.Value == ixDesktopTags
		}
	}
	return false
}

// build.sh and buildIxHost write this marker last. Replacing either file
// invalidates the pair, including hosts built before the marker existed.
func ixWebReady(wasm string) bool {
	marker := wasm + ".tags"
	stamp, err := os.Stat(marker)
	if err != nil || !stamp.Mode().IsRegular() {
		return false
	}
	for _, path := range []string{wasm, ixRunner(wasm)} {
		info, err := os.Stat(path)
		if err != nil || !info.Mode().IsRegular() || info.ModTime().After(stamp.ModTime()) {
			return false
		}
	}
	data, err := os.ReadFile(marker)
	return err == nil && strings.TrimSpace(string(data)) == ixPreviewMarker
}

func ixToolDirs() []string {
	if cli, err := os.Executable(); err == nil {
		return []string{filepath.Dir(cli)}
	}
	return nil
}

func findIxFile(paths []string, name string, ready func(string) bool) string {
	for _, dir := range paths {
		path := filepath.Join(dir, name)
		if ready(path) {
			return path
		}
	}
	return ""
}
