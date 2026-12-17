// Copyright (c) 2026 The XGo Authors (xgo.dev). All rights reserved.
// Licensed under the Apache License, Version 2.0.

package command

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

// Web preview owns its temporary site. Explicit exports stay on disk.
func (cmd *CmdTool) runIxgo2Web() error {
	if len(cmd.ixrun.tail) != 0 {
		return fmt.Errorf("unexpected engine arguments %q", cmd.ixrun.tail)
	}
	if cmd.Args.Mode == "builder" && cmd.Args.Output == "" {
		return fmt.Errorf("specify a new or empty site directory with -o")
	}
	if info, err := os.Lstat(filepath.Join(cmd.TargetDir, "main.spx")); err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("missing regular main.spx in %q", cmd.TargetDir)
	}
	output := cmd.Args.Output
	if output == "" {
		tmp, err := os.MkdirTemp("", "spx-web-*")
		if err != nil {
			return err
		}
		defer os.RemoveAll(tmp)
		output = tmp
	}
	site, err := ixWebSite(cmd.TargetDir, output)
	if err != nil {
		return err
	}
	root, err := canonicalDirectory(cmd.ixrun.source())
	if err != nil {
		return fmt.Errorf("set --spx or SPX_ROOT to the SPX source directory: %w", err)
	}
	script, wasm, err := ixWebTools(root, ixToolDirs(), cmd.Args.Mode == "web")
	if err != nil {
		return err
	}
	node, err := exec.LookPath("node")
	if err != nil {
		return fmt.Errorf("Node.js is needed to prepare the static preview: %w", err)
	}
	prepare := exec.Command(node, script, wasm, cmd.TargetDir, site)
	prepare.Env = append(os.Environ(), "SPX_ROOT="+root)
	// prepare.cjs checks WASM_EXEC before the loader beside the Wasm.
	if os.Getenv("IXGO2_BUILDER_WASM") == "" {
		prepare.Env = append(prepare.Env, "WASM_EXEC="+ixRunner(wasm))
	}
	prepare.Stdout, prepare.Stderr = os.Stdout, os.Stderr
	if err := prepare.Run(); err != nil {
		return fmt.Errorf("prepare preview: %w", err)
	}
	if cmd.Args.Output == "" {
		return cmd.serveWebPreview(site)
	}
	return nil
}

// Resolve the nearest existing parent even for a deeply nested new output.
// A link to a subdirectory of assets can otherwise bypass a string prefix test.
func ixWebSite(project, output string) (string, error) {
	site, err := filepath.Abs(output)
	if err != nil {
		return "", err
	}
	if info, err := os.Lstat(site); err == nil {
		if !info.IsDir() || launcherOutputIsReparse(info) {
			return "", fmt.Errorf("output must be a directory, not a file or symlink: %q", site)
		}
		entries, err := os.ReadDir(site)
		if err != nil {
			return "", err
		}
		if len(entries) != 0 {
			return "", fmt.Errorf("output directory must be empty: %q", site)
		}
	} else if !os.IsNotExist(err) {
		return "", err
	}
	ancestor := site
	for {
		resolved, err := filepath.EvalSymlinks(ancestor)
		if err == nil {
			for _, root := range []string{project, filepath.Join(project, "assets")} {
				inside, err := launcherPathWithinFilesystem(root, resolved)
				if err != nil {
					return "", err
				}
				if inside {
					return "", fmt.Errorf("output must be outside the project and its assets: %q", site)
				}
			}
			return site, nil
		}
		if !os.IsNotExist(err) || ancestor == filepath.Dir(ancestor) {
			return "", err
		}
		ancestor = filepath.Dir(ancestor)
	}
}

// Resolve only from explicit configuration or installed tool directories,
// never from the game being opened.
func ixWebTools(spx string, dirs []string, build bool) (script, wasm string, err error) {
	wasm, err = ixWebHost(spx, dirs, build)
	if err != nil {
		return "", "", err
	}
	roots := append([]string{filepath.Join(spx, "tools", "ixgo2")}, dirs...)
	script = findIxFile(roots, filepath.Join("web", "prepare.cjs"), ixRegularFile)
	if script == "" {
		return "", "", fmt.Errorf("missing tools/ixgo2/web/prepare.cjs under %q or web/prepare.cjs beside spx", spx)
	}
	script, err = filepath.Abs(script)
	return script, wasm, err
}
