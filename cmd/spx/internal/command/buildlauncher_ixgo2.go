// SPDX-License-Identifier: Apache-2.0

package command

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/mod/modfile"
)

const launcherInterpreterPath = "github.com/goplus/ixgo2"

type launcherInterpreter struct {
	dir    string
	inject bool
}

// Go ignores replace directives in dependencies. Only supply the unpublished
// interpreter when the project selects a local SPX and has no mapping of its own.
func (q launcherGraphQuery) localInterpreter(ctx context.Context, spx launcherModuleIdentity) (launcherInterpreter, error) {
	if spx.Main || spx.LocalDir == "" {
		return launcherInterpreter{}, nil
	}
	// Ask Go to honor version-specific replacements and all workspace modules.
	// The placeholder need not exist in the module cache or on a proxy.
	q.graphFlags = append(slices.Clone(q.graphFlags), "-mod=readonly", "-e")
	q.env = append(slices.Clone(q.env), "GOPROXY=off")
	dep, err := queryListedModule(ctx, q, launcherInterpreterPath)
	if err != nil {
		return launcherInterpreter{}, err
	}
	if dep.Main || dep.Replace != nil && dep.Replace.Version == "" {
		dir, err := canonicalDirectory(dep.Dir)
		return launcherInterpreter{dir: dir}, err
	}
	if dep.Replace != nil || dep.Version != "v0.0.0" {
		return launcherInterpreter{}, nil
	}
	root := launcherEnvValue(q.env, "IXGO2_ROOT")
	if root == "" {
		root = filepath.Join(spx.LocalDir, "..", "ixgo2")
	}
	dir, err := canonicalDirectory(root)
	if err != nil {
		return launcherInterpreter{}, fmt.Errorf("locate ixgo2 (check IXGO2_ROOT or ../ixgo2): %w", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	if err != nil {
		return launcherInterpreter{}, err
	}
	if modfile.ModulePath(data) != launcherInterpreterPath {
		return launcherInterpreter{}, fmt.Errorf("expected module %s in %s", launcherInterpreterPath, dir)
	}
	return launcherInterpreter{dir: dir, inject: true}, nil
}

// Recreate the same isolated graph for each selection check and for the build.
// A verifier must read the original inputs again to catch changes during builds.
func (q launcherGraphQuery) withInterpreter(interpreter launcherInterpreter, run func(launcherGraphQuery) error) error {
	if interpreter.dir == "" {
		return run(q)
	}
	dir, err := os.MkdirTemp("", "spx-launcher-go-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)

	var src, dst, sumSrc, sumDst string
	workspace := q.goWork != "" && q.goWork != "off"
	if workspace {
		src, dst = q.goWork, filepath.Join(dir, "go.work")
		sumSrc, sumDst = src+".sum", dst+".sum"
		q.goWork = dst
		q.env = launcherGraphEnvironment(q.env, dst)
	} else {
		if len(q.files) == 0 {
			return fmt.Errorf("missing launcher module file")
		}
		src, dst = q.files[0], filepath.Join(dir, "go.mod")
		var flags []string
		hasMode := false
		for _, flag := range q.graphFlags {
			if path, ok := launcherModfilePath(flag); ok {
				src = path
				continue
			}
			hasMode = hasMode || strings.HasPrefix(strings.TrimLeft(flag, "-"), "mod=")
			flags = append(flags, flag)
		}
		if !hasMode {
			flags = append(flags, "-mod=mod")
		}
		q.graphFlags = append(flags, "-modfile="+dst)
		sumSrc, sumDst = strings.TrimSuffix(src, ".mod")+".sum", filepath.Join(dir, "go.sum")
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	if workspace {
		data, err = relocateLauncherWorkspace(src, data)
		if err != nil {
			return err
		}
	}
	if interpreter.inject {
		data = fmt.Appendf(data, "\nreplace %s => %q\n", launcherInterpreterPath, filepath.ToSlash(interpreter.dir))
	}
	if err := os.WriteFile(dst, data, 0600); err != nil {
		return err
	}
	if sums, err := os.ReadFile(sumSrc); err == nil {
		if err := os.WriteFile(sumDst, sums, 0600); err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	return run(q)
}

// Unlike -modfile, GOWORK resolves relative paths against the copied file.
func relocateLauncherWorkspace(src string, data []byte) ([]byte, error) {
	work, err := modfile.ParseWork(src, data, nil)
	if err != nil {
		return nil, err
	}
	absolute := func(path string) string { return filepath.ToSlash(filepath.Join(filepath.Dir(src), path)) }
	for _, use := range work.Use {
		if !filepath.IsAbs(use.Path) {
			work.AddNewUse(absolute(use.Path), use.ModulePath)
			if err := work.DropUse(use.Path); err != nil {
				return nil, err
			}
		}
	}
	for _, r := range work.Replace {
		if r.New.Version == "" && !filepath.IsAbs(r.New.Path) {
			if err := work.AddReplace(r.Old.Path, r.Old.Version, absolute(r.New.Path), ""); err != nil {
				return nil, err
			}
		}
	}
	work.Cleanup()
	return modfile.Format(work.Syntax), nil
}
