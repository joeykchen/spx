//go:build !js || !wasm

/*
 * Copyright (c) 2026 The XGo Authors (xgo.dev). All rights reserved.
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

package native

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/goplus/spx/v4/internal/interpsession"
	"github.com/goplus/spx/v4/internal/portableconfig"
)

type portableConfigOverlay struct {
	present bool
	data    []byte
}

func loadPortableConfigOverlay(env []string, roots interpsession.Roots) (*portableConfigOverlay, error) {
	configDir, expectedIdentity, found, err := interpsession.PortableConfigFromEnv(env)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, nil
	}
	if err := validatePortableConfigDir(roots.SessionDir, configDir); err != nil {
		return nil, err
	}
	configRoot, err := openPortableConfigRoot(roots.SessionDir, configDir)
	if err != nil {
		return nil, err
	}
	defer configRoot.Close()
	snapshot, err := portableconfig.SnapshotPortableConfigRoot(configRoot)
	if err != nil {
		return nil, fmt.Errorf("load portable config snapshot: %w", err)
	}
	identity, err := snapshot.Identity()
	if err != nil {
		return nil, fmt.Errorf("identify portable config snapshot: %w", err)
	}
	if identity != expectedIdentity {
		return nil, fmt.Errorf("portable config identity mismatch")
	}
	return &portableConfigOverlay{present: snapshot.Present(), data: snapshot.Bytes()}, nil
}

func validatePortableConfigDir(sessionDir, configDir string) error {
	if configDir == "" {
		return fmt.Errorf("portable config directory is empty")
	}
	if !filepath.IsAbs(configDir) {
		return fmt.Errorf("portable config directory %q is not absolute", configDir)
	}
	if clean := filepath.Clean(configDir); clean != configDir {
		return fmt.Errorf("portable config directory %q is not clean (want %q)", configDir, clean)
	}
	info, err := os.Lstat(configDir)
	if err != nil {
		return fmt.Errorf("inspect portable config directory %q: %w", configDir, err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return fmt.Errorf("portable config directory %q must be a real directory", configDir)
	}
	canonicalSession, err := filepath.EvalSymlinks(sessionDir)
	if err != nil {
		return fmt.Errorf("canonicalize session directory %q: %w", sessionDir, err)
	}
	canonicalConfig, err := filepath.EvalSymlinks(configDir)
	if err != nil {
		return fmt.Errorf("canonicalize portable config directory %q: %w", configDir, err)
	}
	if _, ok := childPath(canonicalSession, canonicalConfig); !ok {
		return fmt.Errorf("portable config directory %q must be below session directory %q", configDir, sessionDir)
	}
	return nil
}

func childPath(parent, dir string) (string, bool) {
	rel, err := filepath.Rel(parent, dir)
	return rel, err == nil && rel != "." && filepath.IsLocal(rel)
}

func openPortableConfigRoot(sessionDir, configDir string) (*os.Root, error) {
	rel, ok := childPath(sessionDir, configDir)
	if !ok {
		return nil, fmt.Errorf("portable config directory %q is outside session directory %q", configDir, sessionDir)
	}
	session, err := openPinnedDir(nil, sessionDir, "session directory")
	if err != nil {
		return nil, err
	}
	root, err := openPinnedDir(session, rel, "portable config directory")
	closeErr := session.Close()
	if err != nil {
		return nil, err
	}
	if closeErr != nil {
		_ = root.Close()
		return nil, fmt.Errorf("close session directory: %w", closeErr)
	}
	return root, nil
}
