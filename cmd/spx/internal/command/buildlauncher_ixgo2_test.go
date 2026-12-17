// SPDX-License-Identifier: Apache-2.0

package command

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLauncherLocalInterpreter(t *testing.T) {
	goCommand, err := resolveGoCommand()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, env, replace, work, want string
	}{
		{name: "sibling", want: "ixgo2"},
		{name: "explicit root", env: "other", want: "other"},
		{name: "project replacement", env: "missing", replace: "other", want: "other"},
		{name: "relative workspace", work: "replace " + spxModulePath + " => ./spx\n", want: "ixgo2"},
		{name: "workspace module", work: "use ./other\n", env: "missing", want: "other"},
		{name: "invalid override", env: "missing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			t.Setenv("GOPROXY", "off")
			t.Setenv("IXGO2_ROOT", "")
			if tc.env != "" {
				t.Setenv("IXGO2_ROOT", filepath.Join(root, tc.env))
			}
			game := filepath.Join(root, "game")
			mod := filepath.Join(game, "go.mod")
			text := "module example.com/game\ngo 1.25.0\nrequire " + spxModulePath + " v4.0.0\nreplace " + spxModulePath + " => ../spx\n"
			if tc.replace != "" {
				text += "replace " + launcherInterpreterPath + " => ../" + tc.replace + "\n"
			}
			writeCommandTestFile(t, mod, text)
			writeCommandTestFile(t, filepath.Join(root, "spx", "go.mod"),
				"module "+spxModulePath+"\ngo 1.26.0\nrequire "+launcherInterpreterPath+" v0.0.0\n")
			const interpreterMod = "module " + launcherInterpreterPath + "\ngo 1.26.0\n"
			for _, name := range []string{"ixgo2", "other"} {
				writeCommandTestFile(t, filepath.Join(root, name, "go.mod"), interpreterMod)
			}
			query := launcherGraphQuery{goCommand: goCommand, workDir: game, files: []string{mod}, goWork: "off", graphFlags: []string{"-mod=mod"}}
			workText := "go 1.26.0\nuse ./game\n" + tc.work
			if tc.work != "" {
				query.goWork = filepath.Join(root, "go.work")
				query.graphFlags = nil
				writeCommandTestFile(t, query.goWork, workText)
			}
			query.env = launcherGraphEnvironment(os.Environ(), query.goWork)
			_, verifier, err := resolveLauncherGraph(t.Context(), query)
			if tc.want == "" {
				if err == nil || !strings.Contains(err.Error(), "IXGO2_ROOT") {
					t.Fatalf("invalid override: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			want := filepath.Join(root, tc.want)
			var scratch string
			err = query.withInterpreter(verifier.expected.interpreter, func(q launcherGraphQuery) error {
				scratch = q.goWork
				for _, flag := range q.graphFlags {
					if path, ok := launcherModfilePath(flag); ok {
						scratch = path
					}
				}
				dep, err := queryListedModule(t.Context(), q, launcherInterpreterPath)
				if err == nil && filepath.Clean(dep.Dir) != want {
					t.Fatalf("selected %q, want %q", dep.Dir, want)
				}
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(scratch); !filepath.IsAbs(scratch) || !os.IsNotExist(err) {
				t.Fatalf("temporary graph retained: %q", scratch)
			}
			if readTestFile(t, mod) != text || tc.work != "" && readTestFile(t, query.goWork) != workText {
				t.Fatal("project module or workspace was modified")
			}
			for _, sum := range []string{filepath.Join(game, "go.sum"), filepath.Join(root, "go.work.sum")} {
				if _, err := os.Stat(sum); !os.IsNotExist(err) {
					t.Fatalf("created %s", sum)
				}
			}
			writeCommandTestFile(t, filepath.Join(want, "go.mod"), interpreterMod+"// changed\n")
			if err := verifier.verify(t.Context()); err == nil || !strings.Contains(err.Error(), "module input changed") {
				t.Fatalf("interpreter go.mod change: %v", err)
			}
		})
	}
}
