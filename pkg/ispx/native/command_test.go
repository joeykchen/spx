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
	"context"
	"errors"
	"flag"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	spxfs "github.com/goplus/spx/v4/fs"
	"github.com/goplus/spx/v4/internal/engine"
	"github.com/goplus/spx/v4/pkg/ispx"
	"github.com/goplus/spx/v4/pkg/ispx/compiler"
	player "github.com/goplus/spx/v4/pkg/ispx/runtime"
	ixgo2 "github.com/joeykchen/ixgo2/runtime"
	"github.com/joeykchen/ixgo2/xgo"
)

func TestMainCommand(t *testing.T) {
	const useDesktop = `package main
import "fmt"
import "example.org/desktop"
func main() { fmt.Println("extension answer", desktop.Answer()) }
`
	const portableConfig = `{"name":"portable test"}`
	if mode := os.Getenv("SPX_NATIVE_TEST_MODE"); mode != "" {
		t.Cleanup(func() { retainProjectRoot(nil) })
		if mode == "bytecode" {
			Main(player.Open)
			return
		}
		if mode == "run twice" {
			if code, err := Run(os.Environ(), compiler.Open); code != 0 || err != nil {
				t.Fatalf("first Run() = (%d, %v), want success", code, err)
			}
			code, err := Run(os.Environ(), compiler.Open)
			if code != 0 || err != nil {
				t.Fatalf("second Run() = (%d, %v), want fresh script state", code, err)
			}
			return
		}
		if mode == "extension" || mode == "paired" {
			// A rejected setup must leave the next project free to register.
			rejected := errors.New("extension unavailable")
			if code, err := Run(os.Environ(), compiler.Open, func(*xgo.Host) error { return rejected }); code != 1 || !errors.Is(err, rejected) {
				t.Fatalf("Run() = (%d, %v), want an extension setup error", code, err)
			}
			const path = "example.org/desktop"
			desktop := xgo.ExtensionSpec{
				PackagePath: path, Declarations: "package desktop\nfunc Answer() int",
				Bindings: func() ixgo2.Bindings {
					return ixgo2.Bindings{path + ".Answer": ixgo2.HostFunc[func() int](func(f ixgo2.CallFrame) { f.SetInt(0, 42) })}
				},
			}
			if mode == "paired" {
				Main(ispx.Open, compiler.ProjectExtension{
					Source: desktop, Runtime: ixgo2.ExtensionSpec{PackagePath: path, Bindings: desktop.Bindings},
				})
			} else {
				Main(compiler.Open, compiler.WithExtensions(desktop))
			}
			return
		}
		Main(compiler.Open)
		if mode == "portable" {
			// A failed replacement must preserve both the engine's asset paths
			// and the snapshot served by the default resource schema.
			index := engine.ToAssetPath("index.json")
			next := testRoots(t)
			writeTestFile(t, filepath.Join(next.AssetDir, "index.json"), "{}")
			if code, err := Run(testEnv(t, next), compiler.Open); code != 1 || err == nil || !strings.Contains(err.Error(), "build project:") {
				t.Fatalf("Run() without a main file = (%d, %v), want build failure", code, err)
			}
			if got := engine.ToAssetPath("index.json"); got == "" || got != index {
				t.Errorf("asset path after failed build = %q, want %q", got, index)
			}
			dir, err := spxfs.Open(".")
			if err != nil {
				t.Fatal(err)
			}
			defer dir.Close()
			config, err := dir.Open(".config")
			if err != nil {
				t.Fatal(err)
			}
			defer config.Close()
			if got, err := io.ReadAll(config); err != nil || string(got) != portableConfig {
				t.Fatalf("deferred config read = (%q, %v), want snapshot", got, err)
			}
		}
		return
	}

	for _, tt := range []struct {
		name          string
		source        string
		mode          string
		missingRoots  bool
		wantOutput    string
		wantExit      int
		wantNoRuntime bool
	}{
		{
			name: "plain XGo project succeeds",
			source: `package main
import "fmt"
import "os"
func main() { fmt.Println("native project executed", os.Getenv("SPX_NATIVE_TEST_MODE")) }
`,
			wantOutput: "native project executed main",
		},
		{
			name: "published project reads only bytecode",
			mode: "bytecode",
			source: `package main
import "fmt"
import "os"
func main() { fmt.Println("loaded", os.Getenv("SPX_NATIVE_TEST_MODE")) }
`,
			wantOutput: "loaded bytecode",
		},
		{
			name:       "desktop host extension",
			mode:       "extension",
			source:     useDesktop,
			wantOutput: "extension answer 42",
		},
		{
			name:       "desktop host paired extension",
			mode:       "paired",
			source:     useDesktop,
			wantOutput: "extension answer 42",
		},
		{
			name: "portable project survives failed replacement",
			source: `package main
import "fmt"
func main() { fmt.Println("portable project executed") }
`,
			mode:       "portable",
			wantOutput: "portable project executed",
		},
		{
			name:         "missing roots",
			missingRoots: true,
			wantOutput:   "ispxnative: interpsession: required environment variable SPX_PROJECT_DIR is not set",
			wantExit:     1,
		},
		{
			name:       "build failure",
			source:     "package main\nfunc main() { missingFunction() }\n",
			wantOutput: "ispxnative: build project:",
			wantExit:   1,
		},
		{
			name:       "interpreter panic",
			source:     "package main\nfunc main() { panic(\"native test panic\") }\n",
			wantOutput: "ispxnative: interpreter exited with code 2: main.xgo:2:1 in main: native test panic",
			wantExit:   2,
		},
		{
			name: "project exit status",
			source: `package main
import "os"
func main() { os.Exit(7) }
`,
			wantExit:      7,
			wantNoRuntime: true,
		},
		{
			name: "initializer exit skips main",
			source: `package main
import "os"
func init() { os.Exit(12) }
func main() { panic("main must not run") }
`,
			wantExit:      12,
			wantNoRuntime: true,
		},
		{
			name:   "each invocation initializes fresh script state",
			source: "package main\nvar runs int\nfunc main() { runs++; if runs != 1 { panic(runs) } }\n",
			mode:   "run twice",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			// Use a subprocess to exercise the command's real os.Exit behavior.
			ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestMainCommand$")
			cmd.Dir = t.TempDir()
			for _, entry := range os.Environ() {
				if !strings.HasPrefix(strings.ToUpper(entry), "SPX_") {
					cmd.Env = append(cmd.Env, entry)
				}
			}
			mode := tt.mode
			if mode == "" {
				mode = "main"
			}
			cmd.Env = append(cmd.Env, "SPX_NATIVE_TEST_MODE="+mode)
			if !tt.missingRoots {
				roots := testRoots(t)
				writeTestFile(t, filepath.Join(roots.AssetDir, "index.json"), "{}")
				if mode == "bytecode" {
					writeTestBytecode(t, roots.ProjectDir, tt.source)
					writeTestFile(t, filepath.Join(roots.ProjectDir, "main.xgo"), "invalid source")
				} else {
					writeTestFile(t, filepath.Join(roots.ProjectDir, "main.xgo"), tt.source)
				}
				cmd.Env = append(cmd.Env, testEnv(t, roots)...)
				if mode == "portable" {
					configDir := makePortableConfigTestDir(t, roots.SessionDir)
					writeTestFile(t, filepath.Join(configDir, ".config"), portableConfig)
					cmd.Env = append(cmd.Env, portableConfigTestEnv(t, configDir)...)
				}
			}
			// Include subprocess execution in the normal go test coverage report.
			if f := flag.Lookup("test.gocoverdir"); f != nil && f.Value.String() != "" {
				dir := f.Value.String()
				cmd.Args = append(cmd.Args, "-test.gocoverdir="+dir)
				cmd.Env = append(cmd.Env, "GOCOVERDIR="+dir)
			}
			output, err := cmd.CombinedOutput()
			if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != tt.wantExit {
				t.Fatalf("main exit = %v, error %v; want %d\n%s", cmd.ProcessState, err, tt.wantExit, output)
			}
			if !strings.Contains(string(output), tt.wantOutput) {
				t.Errorf("main output = %q, want %q", output, tt.wantOutput)
			}
			if tt.wantNoRuntime && strings.Contains(string(output), "ispxnative:") {
				t.Errorf("clean project exit reported an interpreter error: %s", output)
			}
		})
	}
}
