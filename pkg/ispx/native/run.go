//go:build !js || !wasm

/*
 * Copyright (c) 2021 The XGo Authors (xgo.dev). All rights reserved.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

// Package native runs an SPX project in a desktop interpreter session.
// Use [Main] as a shared library entry point or [Run] to handle exits in Go.
package native

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sync/atomic"

	spxfs "github.com/goplus/spx/v4/fs"
	"github.com/goplus/spx/v4/internal/base/fileutil"
	coreproject "github.com/goplus/spx/v4/internal/core/project"
	"github.com/goplus/spx/v4/internal/engine"
	"github.com/goplus/spx/v4/internal/interpsession"
	"github.com/goplus/spx/v4/pkg/ispx/internal/runner"
	ispx "github.com/goplus/spx/v4/pkg/ispx/runtime"
)

// pinnedProjectFiles preserves os.Root.FS's optional file operations.
type pinnedProjectFiles interface {
	fs.ReadDirFS
	fs.ReadFileFS
	fs.ReadLinkFS
	fs.StatFS
}

type directProjectFS struct {
	pinnedProjectFiles
	spxfs.NativeResourcePaths
}

var retainedProjectRoot atomic.Pointer[os.Root]

var traceMethods func(*ispx.Program)

// Main registers the Godot flags, runs the session from the process
// environment and exits the process on failure or a nonzero script exit.
// Pass ispx.Open to accept either a release or source, including generated
// extension pairs. Use compiler.Open or runtime.Open for a single mode.
func Main[T any](open func(fs.FS, ...T) (*ispx.Program, error), opts ...T) {
	// SPX parses Godot's command line again when the game loads.
	flag.Int("quit-after", 0, "Godot frame limit")
	flag.Int("max-fps", 0, "Godot FPS limit")
	flag.Int("fixed-fps", 0, "Godot fixed time step")
	flag.Bool("disable-vsync", false, "disable Godot vertical sync")
	flag.Bool("print-fps", false, "print Godot frame rates")
	flag.String("audio-driver", "", "Godot audio driver")

	exitCode, err := Run(os.Environ(), open, opts...)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ispxnative: %v\n", err)
		if exitCode == 0 {
			exitCode = 1
		}
	}
	if exitCode != 0 {
		os.Exit(exitCode)
	}
}

// Run opens a fresh program and returns its exit code. Pass entries in
// [os.Environ] format with SPX_PROJECT_DIR, SPX_ASSET_DIR and SPX_SESSION_DIR
// set to absolute paths. A launcher may also supply a portable config snapshot.
// Scripts default to [os.Getenv] unless the loader supplies an environment.
// The engine and its resource filesystem are process-wide. Run sessions serially.
func Run[T any](env []string, open func(fs.FS, ...T) (*ispx.Program, error), opts ...T) (int, error) {
	if open == nil {
		return 1, errors.New("ispx: nil project loader")
	}
	roots, err := interpsession.RootsFromEnv(env)
	if err != nil {
		return 1, err
	}
	if err := validateAssetIndex(roots.AssetDir); err != nil {
		return 1, err
	}
	overlay, err := loadPortableConfigOverlay(env, roots)
	if err != nil {
		return 1, err
	}
	var program *ispx.Program
	err = buildPinnedProject(roots.ProjectDir, overlay, func(fsys fs.FS) error {
		var err error
		program, err = runner.Prepare(open(fsys, opts...))
		if err != nil {
			return err
		}
		// Publish both resource paths only after the replacement builds.
		if err := engine.SetFilesystemRoots(roots.ProjectDir, roots.AssetDir); err != nil {
			return fmt.Errorf("configure filesystem roots: %w", err)
		}
		ispx.RegisterResources(fsys)
		return nil
	})
	if err != nil {
		return 1, fmt.Errorf("build project: %w", err)
	}

	if traceMethods != nil {
		traceMethods(program)
	}
	code, err := program.RunMain()
	if err != nil {
		return code, fmt.Errorf("interpreter exited with code %d: %w", code, err)
	}
	return code, nil
}

// buildPinnedProject keeps the root open for deferred resource loads.
func buildPinnedProject(projectDir string, overlay *portableConfigOverlay, build func(fs.FS) error) error {
	root, err := openPinnedProjectRoot(projectDir)
	if err != nil {
		return err
	}
	// Keep the previous project alive if an extension rejects the build or panics.
	defer func() {
		if root != nil {
			_ = root.Close()
		}
	}()
	fsys := root.FS()
	if overlay != nil {
		fsys = newPortableConfigFS(fsys, overlay)
	} else {
		fsys = directProjectFS{pinnedProjectFiles: fsys.(pinnedProjectFiles)}
	}
	if err := build(fsys); err != nil {
		return err
	}
	retainProjectRoot(root)
	root = nil
	return nil
}

func retainProjectRoot(root *os.Root) {
	if previous := retainedProjectRoot.Swap(root); previous != nil {
		_ = previous.Close()
	}
}

func validateAssetIndex(assetDir string) error {
	found := false
	for _, name := range []string{coreproject.PackedIndexFile, "index.json"} {
		indexPath := filepath.Join(assetDir, name)
		exists, err := validateStableRegularFile(indexPath)
		if err != nil {
			return fmt.Errorf("validate asset index %q: %w", indexPath, err)
		}
		found = found || exists
	}
	if !found {
		return fmt.Errorf("validate asset index: neither %q nor %q exists", filepath.Join(assetDir, coreproject.PackedIndexFile), filepath.Join(assetDir, "index.json"))
	}
	return nil
}

func validateStableRegularFile(name string) (bool, error) {
	return validateStableFile(name, fileutil.StableReader{AllowMissing: true})
}

func validateStableFile(name string, reader fileutil.StableReader) (bool, error) {
	info, err := reader.Copy(name, io.Discard)
	if err == fileutil.ErrChangedOpening || err == fileutil.ErrChangedReading {
		return false, fmt.Errorf("changed while it was read")
	}
	return info != nil, err
}

func openPinnedProjectRoot(projectDir string) (*os.Root, error) {
	return openPinnedDir(nil, projectDir, "project root")
}

// Open relative to a pinned parent when present. The path must refer to the
// same real directory before and after the handle is acquired.
func openPinnedDir(parent *os.Root, dir, label string) (*os.Root, error) {
	lstat, open := os.Lstat, os.OpenRoot
	if parent != nil {
		lstat, open = parent.Lstat, parent.OpenRoot
	}
	before, err := lstat(dir)
	if err != nil {
		return nil, fmt.Errorf("inspect %s %q: %w", label, dir, err)
	}
	if before.Mode()&os.ModeSymlink != 0 || !before.IsDir() {
		return nil, fmt.Errorf("%s %q must be a real directory", label, dir)
	}
	root, err := open(dir)
	if err != nil {
		return nil, fmt.Errorf("open %s %q: %w", label, dir, err)
	}
	opened, statErr := root.Stat(".")
	after, pathErr := lstat(dir)
	if statErr != nil || pathErr != nil || !opened.IsDir() || !os.SameFile(before, opened) || !os.SameFile(opened, after) {
		_ = root.Close()
		return nil, fmt.Errorf("%s %q changed while opening", label, dir)
	}
	return root, nil
}
