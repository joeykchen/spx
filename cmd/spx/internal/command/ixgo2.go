// Copyright (c) 2026 The XGo Authors (xgo.dev). All rights reserved.
// Licensed under the Apache License, Version 2.0.

package command

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"github.com/goplus/spx/v4/internal/launchpack"
)

func (cmd *CmdTool) ixSource() string {
	if cmd.Args.SPXRoot != "" {
		return cmd.Args.SPXRoot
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
	assets, err := cmd.resolveInterpretedRuntimeAssets()
	if err != nil {
		return err
	}
	session, err := os.MkdirTemp("", "spx-run-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(session)
	cmd.RuntimePath = assets.EnginePath
	args := append(cmd.engineArgs(session), cmd.engineTail...)
	return cmd.runEngineSession(session, assets.EnginePath, assets.BridgePath, "ixgo2", args...)
}

// Desktop and movie capture run the same compiled host.
func (cmd *CmdTool) sourceRuntime(names launchpack.RuntimeNames) (launchpack.Assets, error) {
	var assets launchpack.Assets
	engine := os.Getenv("IXGO2_SPX_RUNTIME")
	if engine == "" {
		engine = filepath.Join(cmd.BinDir, names.Engine)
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
	assets.BridgePath, err = ixDesktopHost(cmd.Args.SPXRoot, names.Bridge)
	return assets, err
}
