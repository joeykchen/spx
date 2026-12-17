// Copyright (c) 2026 The XGo Authors (xgo.dev). All rights reserved.
// Licensed under the Apache License, Version 2.0.

package command

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"

	"github.com/goplus/spx/v4/internal/launchpack"
)

type ixRunOptions struct {
	spx       string
	quitAfter int
	tail      []string
}

func (cmd *CmdTool) bindIxgo2Flags(f *flag.FlagSet) {
	root := os.Getenv("SPX_ROOT")
	if cmd.Args.CmdName == "run" {
		f.IntVar(&cmd.ixrun.quitAfter, "quit-after", 0, "exit Godot after this many frames")
	}
	if root == "" && !cmd.installedDesktopHost() {
		// Source builds use the same host for run, debug and export.
		if src := cmd.ixrun.source(); src != "" && ixRegularFile(filepath.Join(src, "cmd", "ispx", "go.mod")) {
			root = src
		}
	}
	f.StringVar(&cmd.ixrun.spx, "spx", root, "SPX source checkout")
}

// A CLI installation can include a bridge with Go debugging information.
// Preserve that build even if runtime.Caller still points to a checkout.
func (cmd *CmdTool) installedDesktopHost() bool {
	if cmd.Args.CmdName != "run" && cmd.Args.CmdName != "debug" {
		return false
	}
	names, err := launchpack.RuntimeNamesFor(cmd.Version, runtime.GOOS, runtime.GOARCH)
	return err == nil && findIxFile(ixToolDirs(), names.Bridge, ixBridgeReady) != ""
}

func (o ixRunOptions) source() string {
	if o.spx != "" {
		return o.spx
	}
	if _, file, _, ok := runtime.Caller(0); ok && filepath.IsAbs(file) {
		return filepath.Join(filepath.Dir(file), "../../../..")
	}
	return ""
}

func (cmd *CmdTool) runIxgo2Desktop() error {
	if cmd.Args.Mode != "" && cmd.Args.Mode != "none" {
		return fmt.Errorf("unsupported run mode %q", cmd.Args.Mode)
	}
	if cmd.Args.Output != "" {
		return fmt.Errorf("use --mode web with -o to export a site")
	}
	if cmd.ixrun.quitAfter < 0 {
		return fmt.Errorf("--quit-after must be nonnegative")
	}
	assets, err := cmd.resolveInterpretedRuntimeAssets()
	if err != nil {
		return err
	}
	session, err := os.MkdirTemp("", "spx-run-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(session)
	args := cmd.Args
	args.Path = ""
	flags := args.String()
	if n := cmd.ixrun.quitAfter; n > 0 {
		flags = append(flags, "--quit-after", strconv.Itoa(n))
	}
	return cmd.runEngineSession(session, assets.EnginePath, assets.BridgePath, "ixgo2", append(flags, cmd.ixrun.tail...)...)
}

// Desktop, movie capture and the debugger run the same compiled host.
func (cmd *CmdTool) sourceRuntime(names launchpack.RuntimeNames) (launchpack.Assets, error) {
	var assets launchpack.Assets
	engine := os.Getenv("IXGO2_SPX_RUNTIME")
	if engine == "" {
		engine = filepath.Join(cmd.GoBinPath, names.Engine)
	}
	var err error
	assets.EnginePath, err = canonicalFile(engine)
	if err != nil {
		return assets, fmt.Errorf("locate SPX runtime: %w", err)
	}
	assets.PackPath, err = canonicalFile(filepath.Join(filepath.Dir(assets.EnginePath), names.Pack))
	if err != nil {
		return assets, fmt.Errorf("locate SPX runtime pack: %w", err)
	}
	assets.BridgePath, err = cmd.ixrun.desktopHost(names.Bridge)
	return assets, err
}
