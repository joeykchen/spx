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

package ispx

import (
	"errors"
	"go/types"
	"io"
	"os"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/goplus/ixgo"
	"github.com/goplus/ixgo/xgobuild"
	"github.com/goplus/ixgo/xgodebug"
	"github.com/goplus/reflectx"
	"github.com/goplus/spx/v4"
	spxfs "github.com/goplus/spx/v4/fs"
	"github.com/goplus/spx/v4/fs/asset"
	"golang.org/x/tools/go/ssa"
)

type interpreterImportFailure struct {
	types.Importer
	err error
}

func TestNewContextMethodChecker(t *testing.T) {
	type stage struct{ spx.Game }
	receiver := reflect.TypeFor[stage]()
	host := reflect.TypeFor[spx.Game]().PkgPath()
	ctx := NewContext(0)
	check := ctx.MethodChecker(ctx, nil)
	capacity, _, _ := ixgo.IcallStat()
	for _, tc := range []struct {
		name, pkg string
		funcID    int
		want      bool
	}{
		{"getAllShapes", host, 1, true}, // ShapeGetter, used by GetWidget
		{"onUpdate", host, 1, true},     // anonymous host interface
		{"privateHelper", host, 1, capacity == 0},
		{"privateHelper", host, 0, true},
		{"privateHelper", "other/pkg", 1, true},
		{"privateHelper", receiver.PkgPath(), 0, false}, // ixgo's default
		{"Show", host, 1, true},
		{"MainEntry", receiver.PkgPath(), 0, true},
	} {
		method := reflectx.Method{Name: tc.name, PkgPath: tc.pkg, FuncId: tc.funcID}
		if got := check(receiver, method); got != tc.want {
			t.Errorf("check(%s.%s, FuncId %d) = %v, want %v", tc.pkg, tc.name, tc.funcID, got, tc.want)
		}
	}
}

func TestNewContextLoadAllImethod(t *testing.T) {
	if ctx := NewContext(ixgo.OptionLoadAllImethod); ctx.MethodChecker != nil {
		t.Fatal("OptionLoadAllImethod installed a method filter")
	}
}

func TestInterpreterInit(t *testing.T) {
	for _, name := range []string{"default", "custom", "missing lookup"} {
		t.Run(name, func(t *testing.T) {
			isolateInterpreter(t)
			custom := name == "custom"
			var ctx *ixgo.Context
			var options []InitOption
			if name != "default" {
				ctx = ixgo.NewContext(ixgo.SupportMultipleInterp | xgobuild.StaticLoad)
				ctx.Lookup = nil
			}
			if custom {
				ctx.Lookup = func(root, path string) (string, bool) { return "custom-lookup", false }
				options = append(options, WithSSAOptimization())
			}
			if err := Init(ctx, options...); err != nil {
				t.Fatal(err)
			}
			if ixgoCtx == nil || ixgoCtx.Lookup == nil || buildOptions.optimizeSSA != custom {
				t.Fatalf("initialization state: context=%v, optimize=%v", ixgoCtx, buildOptions.optimizeSSA)
			}
			if custom {
				if ixgoCtx != ctx {
					t.Fatal("Init replaced the supplied context")
				}
				if dir, ok := ctx.Lookup("root", "pkg"); dir != "custom-lookup" || ok {
					t.Fatalf("custom lookup = %q, %v", dir, ok)
				}
			} else if name == "missing lookup" {
				if dir, ok := ixgoCtx.Lookup("root", "missing"); dir != "" || ok {
					t.Fatalf("default lookup = %q, %v", dir, ok)
				}
			}
			if ixgoCtx.SourcePackage("github.com/goplus/spx/v4@patch") == nil {
				t.Fatal("Init did not register the generic widget patch")
			}
			requireInterpreterPanic(t, "ispx: already initialized", func() { _ = Init(nil) })
		})
	}
}

func TestInitKeepsSuppliedMethodChecker(t *testing.T) {
	isolateInterpreter(t)
	ctx := ixgo.NewContext(0)
	if err := Init(ctx); err != nil {
		t.Fatal(err)
	}
	method := reflectx.Method{Name: "privateHelper", PkgPath: reflect.TypeFor[spx.Game]().PkgPath(), FuncId: 1}
	if !ctx.MethodChecker(ctx, nil)(reflect.TypeFor[testing.T](), method) {
		t.Fatal("Init filtered a method allowed by the supplied context")
	}
}

func TestConfigureFilesystemRoots(t *testing.T) {
	isolateInterpreter(t)
	if err := ConfigureFilesystemRoots("", ""); err == nil || !strings.Contains(err.Error(), "project root is empty") {
		t.Fatalf("empty roots = %v, want engine validation error", err)
	}
	ixgoCtx = &ixgo.Context{}
	if err := ConfigureFilesystemRoots("/unused/project", "/unused/assets"); err == nil || !strings.Contains(err.Error(), "before Init") {
		t.Fatalf("initialized roots = %v, want lifecycle rejection", err)
	}
	ixgoCtx = nil
}

func TestInterpreterLifecycleGuards(t *testing.T) {
	isolateInterpreter(t)
	requireInterpreterPanic(t, "ispx: not initialized", func() { _ = Build(nil) })
	requireInterpreterPanic(t, "ispx: not built", func() { _, _ = Run() })
	if err := Shutdown(); err != nil {
		t.Fatalf("idle Shutdown() = %v", err)
	}
}

type recordingScriptDebugger struct {
	source     string
	references int
	entered    int
	returned   int
}

func (d *recordingScriptDebugger) Bind(source []byte, _ *ssa.Package) { d.source = string(source) }
func (d *recordingScriptDebugger) Unbind()                            { d.source = "" }
func (d *recordingScriptDebugger) Debug(*ixgo.DebugInfo)              { d.references++ }
func (d *recordingScriptDebugger) Enter(*ixgo.FuncInfo)               { d.entered++ }
func (d *recordingScriptDebugger) Leave(*ixgo.FuncInfo)               { d.returned++ }

func TestScriptDebuggerSurvivesInterpreterRebuild(t *testing.T) {
	d := new(recordingScriptDebugger)
	initTestInterpreter(t, WithScriptDebugger(d))
	for _, text := range []string{"first", "second"} {
		d.references, d.entered, d.returned = 0, 0, 0
		src := "var value string\nfunc main() { value = " + strconv.Quote(text) + " }"
		if err := Build(map[string][]byte{"main.xgo": []byte(src)}); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(d.source, strconv.Quote(text)) {
			t.Fatalf("debugger received wrong generated source: %s", d.source)
		}
		if code, err := Run(); err != nil || code != 0 {
			t.Fatalf("Run = %d, %v", code, err)
		}
		if d.references == 0 {
			t.Fatal("interpreter ran without debug references")
		}
		if d.entered == 0 || d.entered != d.returned {
			t.Fatalf("unbalanced debugger hooks: entered %d, returned %d", d.entered, d.returned)
		}
	}
}

func TestScriptDebuggerBindsOptimizedLines(t *testing.T) {
	const source = `func main() {
	n := 1
	if n == 1 {
		println("live")
	} else {
		println("dead")
	}
}`
	var lines []int
	d := xgodebug.New(xgodebug.Config{
		OnLoad: func(locations map[string][]int) { lines = locations["main.xgo"] },
	})
	defer d.Close()
	initTestInterpreter(t, WithScriptDebugger(d), WithSSAOptimization())
	if err := Build(map[string][]byte{"main.xgo": []byte(source)}); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(lines, 4) || slices.Contains(lines, 6) {
		t.Fatalf("executable lines = %v, expected only the live branch", lines)
	}
}

type failingScriptDebugger struct{ unbinds int }

func (*failingScriptDebugger) Debug(*ixgo.DebugInfo) {}
func (d *failingScriptDebugger) Unbind() {
	d.unbinds++
	if d.unbinds == 1 {
		panic("Unbind failed")
	}
}

func TestScriptDebuggerUnbindPanic(t *testing.T) {
	files := fstest.MapFS{"main.xgo": {Data: []byte("func main() {}")}}
	build := func() error { return BuildFS(files) }
	for _, tc := range []struct {
		name string
		run  bool
		stop func() error
	}{
		{"shutdown", true, Shutdown},
		{"rebuild before run", false, build},
		{"rebuild after run", true, build},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := new(failingScriptDebugger)
			initTestInterpreter(t, WithScriptDebugger(d))
			if err := build(); err != nil {
				t.Fatal(err)
			}
			if tc.run {
				if code, err := Run(); code != 0 || err != nil {
					t.Fatalf("Run = %d, %v", code, err)
				}
			}
			requireInterpreterPanic(t, "Unbind failed", func() { _ = tc.stop() })

			// This test owns the idle interpreter. Release even a leaked lock
			// so isolateInterpreter's cleanup can finish on a regression.
			unlocked := mu.TryLock()
			mu.Unlock()
			if !unlocked {
				t.Fatal("Unbind panic left the interpreter locked")
			}
			if err := build(); err != nil {
				t.Fatal(err)
			}
			if d.unbinds != 1 {
				t.Fatalf("released the same binding %d times", d.unbinds)
			}
		})
	}
}

func TestInterpreterBuildMissingFunctionBody(t *testing.T) {
	d := new(recordingScriptDebugger)
	initTestInterpreter(t, WithScriptDebugger(d))
	if err := Build(map[string][]byte{"main.xgo": []byte("func main() {}")}); err != nil {
		t.Fatal(err)
	}
	if err := Shutdown(); err != nil || d.source == "" {
		t.Fatalf("idle Shutdown lost the pending program: %v", err)
	}
	err := Build(map[string][]byte{"main.xgo": []byte("func missing()\nfunc main() { missing() }\n")})
	if err == nil || !strings.Contains(err.Error(), "failed to create interp") || !strings.Contains(err.Error(), "missing function body") {
		t.Fatalf("Build() = %v, want missing function body error", err)
	}
	if ixgoInterp != nil {
		t.Fatal("failed Build published an interpreter")
	}
	if d.source != "" {
		t.Fatal("failed rebuild left a released program bound to the debugger")
	}
}

func TestInterpreterBuildLoadError(t *testing.T) {
	initTestInterpreter(t)
	failure := errors.New("interpreter import unavailable")
	ixgoCtx.Importer = interpreterImportFailure{ixgoCtx.Importer, failure}
	err := Build(map[string][]byte{"main.xgo": []byte("import \"fmt\"\nfunc main() { fmt.Println(42) }\n")})
	if err == nil || !strings.Contains(err.Error(), "failed to load XGo source") || !strings.Contains(err.Error(), failure.Error()) {
		t.Fatalf("Build() = %v, want interpreter load error", err)
	}
	if ixgoInterp != nil {
		t.Fatal("failed LoadFile published an interpreter")
	}
}

func TestInterpreterBuildRunAndRebuild(t *testing.T) {
	for _, optimized := range []bool{false, true} {
		name := "default"
		if optimized {
			name = "optimized"
		}
		t.Run(name, func(t *testing.T) {
			var options []InitOption
			if optimized {
				options = append(options, WithSSAOptimization())
			}
			initTestInterpreter(t, options...)
			files := fstest.MapFS{
				"main.xgo":           {Data: []byte("var result int\nfunc main() { result = 6 * 7 }\nfunc Result() int { return result }\n")},
				"assets/message.txt": {Data: []byte("first")},
			}
			assertResource := func(want string) {
				t.Helper()
				dir, err := spxfs.Open("assets")
				if err != nil {
					t.Fatal(err)
				}
				defer dir.Close()
				file, err := dir.Open("message.txt")
				if err != nil {
					t.Fatal(err)
				}
				defer file.Close()
				data, err := io.ReadAll(file)
				if err != nil || string(data) != want {
					t.Fatalf("resource = %q, %v, want %q", data, err, want)
				}
			}
			if err := BuildFS(files); err != nil {
				t.Fatal(err)
			}
			assertResource("first")
			// Resource reads are lazy: BuildFS borrows the supplied filesystem.
			files["assets/message.txt"].Data = []byte("updated")
			assertResource("updated")
			if code, err := Run(); code != 0 || err != nil {
				t.Fatalf("Run() = %d, %v", code, err)
			}
			if result, err := ixgoInterp.RunFunc("Result"); result != 42 || err != nil || runDone != nil {
				t.Fatalf("completed run: result=%v, error=%v, done=%v", result, err, runDone)
			}
			if err := Build(map[string][]byte{"main.xgo": []byte("this is not valid code")}); err == nil || !strings.Contains(err.Error(), "failed to build XGo source") {
				t.Fatalf("invalid rebuild = %v", err)
			}
			if ixgoInterp != nil {
				t.Fatal("failed rebuild retained the released interpreter")
			}
			assertResource("updated")
			if err := Build(map[string][]byte{
				"main.xgo":           []byte("var result int\nfunc main() { result = 7 }\nfunc Result() int { return result }\n"),
				"assets/message.txt": []byte("second"),
			}); err != nil {
				t.Fatal(err)
			}
			assertResource("second")
			if code, err := Run(); code != 0 || err != nil {
				t.Fatalf("rebuilt Run() = %d, %v", code, err)
			}
			if result, err := ixgoInterp.RunFunc("Result"); result != 7 || err != nil {
				t.Fatalf("rebuilt result = %v, %v", result, err)
			}
		})
	}
}

func TestProjectTutorials(t *testing.T) {
	for _, name := range []string{"01-Weather", "02-Dragon", "03-Clone"} {
		t.Run(name, func(t *testing.T) {
			initTestInterpreter(t)
			if err := BuildFS(os.DirFS("../../tutorial/" + name)); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestReadmeTutorialExamplesMatchSource(t *testing.T) {
	readme, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	// Ignore presentation indentation, but preserve the source text on each line.
	normalize := func(source string) string {
		lines := strings.Split(strings.TrimSpace(source), "\n")
		for i := range lines {
			lines[i] = strings.TrimSpace(lines[i])
		}
		return strings.Join(lines, "\n")
	}
	examples := make(map[string]bool)
	for _, block := range strings.Split(string(readme), "```coffee\n")[1:] {
		code, _, ok := strings.Cut(block, "\n```")
		if !ok {
			t.Fatal("unclosed README code block")
		}
		examples[normalize(code)] = true
	}
	// These examples are presented as complete source files in the README.
	for _, path := range []string{
		"02-Dragon/Dragon.spx",
		"03-Clone/main.spx",
		"03-Clone/Arrow.spx",
		"04-Bullet/MyAircraft.spx",
		"04-Bullet/Bullet.spx",
	} {
		t.Run(path, func(t *testing.T) {
			source, err := os.ReadFile("../../tutorial/" + path)
			if err != nil {
				t.Fatal(err)
			}
			if !examples[normalize(string(source))] {
				t.Errorf("README must include the complete current source of tutorial/%s", path)
			}
		})
	}
}

func TestBuildAutoClosureConditions(t *testing.T) {
	ctx := ixgo.NewContext(xgobuild.StaticLoad)
	for _, path := range preloadImportPaths {
		if _, err := ctx.Loader.Import(path); err != nil {
			t.Fatalf("import %q: %v", path, err)
		}
	}

	source, err := xgobuild.BuildFSDir(ctx, parserFS{fstest.MapFS{
		"main.spx": {Data: []byte(`n := 0
repeatUntil n > 0, => {
	n++
}
waitUntil n > 1
`)},
		"SpEvent.spx": {Data: []byte(`var score int
onCond score >= 3, => {
	score++
}
`)},
	}}, ".")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(source), "spx.RepeatUntil(func() bool") {
		t.Fatalf("repeatUntil condition was not compiled as a closure:\n%s", source)
	}
	if !strings.Contains(string(source), "spx.WaitUntil(func() bool") {
		t.Fatalf("waitUntil condition was not compiled as a closure:\n%s", source)
	}
	if !strings.Contains(string(source), ".OnCond(func() bool") {
		t.Fatalf("onCond condition was not compiled as a closure:\n%s", source)
	}
}

func TestBuildSpriteDragMode(t *testing.T) {
	initTestInterpreter(t)
	if err := Build(map[string][]byte{
		"main.spx": []byte(""),
		"Tile.spx": []byte(`setDragMode Draggable
onKey KeySpace, => {
	setDragMode NotDraggable
}
`),
	}); err != nil {
		t.Fatalf("build sprite drag modes with embedded runtime types: %v", err)
	}
}

func (i interpreterImportFailure) Import(path string) (*types.Package, error) {
	if path == "fmt" {
		return nil, i.err
	}
	return i.Importer.Import(path)
}

func initTestInterpreter(t *testing.T, options ...InitOption) {
	t.Helper()
	isolateInterpreter(t)
	if err := Init(nil, options...); err != nil {
		t.Fatal(err)
	}
}

// Lifecycle tests own the package singleton and release every interpreter they
// build. None may run in parallel with another interpreter lifecycle test.
func isolateInterpreter(t *testing.T) {
	t.Helper()
	mu.Lock()
	previousCtx, previousInterp, previousDone := ixgoCtx, ixgoInterp, runDone
	previousOptions, previousBinding := buildOptions, binding
	ixgoCtx, ixgoInterp, runDone = nil, nil, nil
	buildOptions, binding = initOptions{}, debuggerBinding{}
	mu.Unlock()
	t.Cleanup(func() {
		mu.Lock()
		defer mu.Unlock()
		if runDone != nil {
			t.Error("test left an interpreter running")
		}
		if ixgoInterp != nil {
			ixgoInterp.UnsafeRelease()
		}
		ixgoCtx, ixgoInterp, runDone = previousCtx, previousInterp, previousDone
		buildOptions, binding = previousOptions, previousBinding
		spxfs.RegisterSchema("", asset.Open)
	})
}

func requireInterpreterPanic(t *testing.T, want string, fn func()) {
	t.Helper()
	defer func() {
		if got := recover(); got != want {
			t.Errorf("panic = %v, want %q", got, want)
		}
	}()
	fn()
}
