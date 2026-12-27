package compiler

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"go/types"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/goplus/spx/v4/pkg/ispx/classes"
	"github.com/goplus/spx/v4/pkg/ispx/internal/memfs"
	ispx "github.com/goplus/spx/v4/pkg/ispx/runtime"
	ixgo2 "github.com/joeykchen/ixgo2/runtime"
	"github.com/joeykchen/ixgo2/xgo"
	"github.com/joeykchen/ixgo2/xgofront"
)

const spxPath = "github.com/goplus/spx/v4"

func mustCompile(t testing.TB, files map[string][]byte, opts ...Option) *ispx.Program {
	t.Helper()
	p, err := Compile(files, opts...)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func mustGame(t testing.TB, p *ispx.Program) *classes.Game {
	t.Helper()
	g, err := p.Instantiate()
	if err != nil {
		t.Fatal(err)
	}
	if g == nil {
		t.Fatal("no game instance")
	}
	return g
}

func rebind(t testing.TB, p *ixgo2.Program, bindings ixgo2.Bindings) *ixgo2.Program {
	t.Helper()
	image, err := ixgo2.MarshalBytecode(p)
	if err != nil {
		t.Fatal(err)
	}
	q, err := (xgo.Host{Bindings: bindings}).LoadBytecode(image)
	if err != nil {
		t.Fatal(err)
	}
	return q
}

func reload(t testing.TB, p *ispx.Program, extensions ...ispx.Registration) *ispx.Program {
	t.Helper()
	data, err := ixgo2.MarshalBytecode(p.Code)
	if err != nil {
		t.Fatal(err)
	}
	q, err := ispx.LoadBytecode(data, extensions...)
	if err != nil {
		t.Fatal(err)
	}
	return q
}

func TestCompilerReusesProgram(t *testing.T) {
	var c Compiler
	files := map[string][]byte{"main.spx": []byte("var x int\nx += 1\n"), "assets/f": []byte("old")}
	compile := func() *ispx.Program {
		t.Helper()
		p, e := c.Compile(files)
		if e != nil {
			t.Fatal(e)
		}
		return p
	}
	first := compile()
	state := mustGame(t, first)
	call := func(g *classes.Game) int {
		g.MainEntry()
		return *g.SPXFieldPtr("x").(*int)
	}
	if call(state) != 1 || call(state) != 2 {
		t.Fatal("state did not advance")
	}
	files["assets/f"] = []byte("new")
	files["thumbnail.png"] = []byte("new")
	files["notes_test.spx"] = []byte("ignored")
	next := compile()
	if next != first || call(mustGame(t, next)) != 1 {
		t.Fatal("reused game state or invalidated code on an asset edit")
	}
	// Mutate the original input in place without changing its length.
	src := files["main.spx"]
	src[bytes.IndexByte(src, '1')] = '2'
	changed := compile()
	if changed == next || call(mustGame(t, changed)) != 2 {
		t.Fatal("stale edit")
	}
	files["helper.xgo"] = nil
	if c.editor.Matches(files) {
		t.Fatal("missed empty file")
	}
	delete(files, "helper.xgo")
	other := []byte("var y int\n")
	files["Other.spx"] = other
	extra := compile()
	if extra == changed {
		t.Fatal("ignored new class")
	}
	delete(files, "Other.spx")
	if c.editor.Matches(files) {
		t.Fatal("ignored removed class")
	}
	delete(files, "main.spx")
	if p, err := c.Compile(files); err == nil || p != nil {
		t.Fatal("kept failed build")
	}
	// Restore exactly the last valid input. A failed edit must evict it.
	files["main.spx"], files["Other.spx"] = src, other
	if p := compile(); p == extra || call(mustGame(t, p)) != 2 {
		t.Fatal("did not rebuild after a failed edit")
	}
}

func TestCompilerSnapshotsParsedInput(t *testing.T) {
	files := map[string][]byte{projectEntry: []byte("var n int\nn=1")}
	calls := 0
	c := New(WithHost(func(h *xgo.Host) {
		h.OnSource = func(_ *xgofront.Source, _ *types.Info) error {
			calls++
			if calls == 1 {
				// The editor has already applied its next change after parsing.
				src := files[projectEntry]
				src[len(src)-1] = '2'
			}
			return nil
		}
	}))
	for _, want := range []int{1, 2, 2} {
		p, err := c.Compile(files)
		if err != nil {
			t.Fatal(err)
		}
		g := mustGame(t, p)
		g.MainEntry()
		if got := *g.SPXFieldPtr("n").(*int); got != want {
			t.Fatalf("got %d, want %d", got, want)
		}
	}
	if calls != 2 {
		t.Fatalf("compiled %d times", calls)
	}
}

func TestCompilerUsesConfiguredSources(t *testing.T) {
	const tagged = "//go:build scenario\n\npackage main\nconst answer = "
	files := memfs.FS{
		"main.spx":  []byte("println answer"),
		"answer.go": []byte(tagged + "42"),
	}
	opt := WithHost(func(h *xgo.Host) {
		h.Options.BuildTags = []string{"scenario"}
		h.Frontend.GoxMod = []byte(`xgo 1.8.0
project main.spx Game github.com/goplus/spx/v4
class -embed *.unit SpriteImpl
`)
	})
	c := New(opt)
	if _, err := c.Compile(files); err != nil {
		t.Fatal(err)
	}
	files["ignored.go"] = []byte("//go:build !scenario\n\ninvalid")
	if !c.editor.Matches(files) {
		t.Fatal("a file excluded by the host invalidated the program")
	}
	files["Part.unit"] = []byte("println answer")
	if c.editor.Matches(files) {
		t.Fatal("missed work extension installed by the host")
	}
	p, err := Open(files, opt)
	if err != nil {
		t.Fatal(err)
	}
	if mustGame(t, p).Sprites["Part"] == nil {
		t.Fatal("Open ignored work extension installed by host")
	}
	delete(files, "Part.unit")
	files["answer.go"] = []byte(tagged + "43")
	if c.editor.Matches(files) {
		t.Fatal("ignored an edit to a selected file")
	}
}

func runTwice(t *testing.T, p *ispx.Program) {
	t.Helper()
	for n := 1; n <= 2; n++ {
		if code, err := p.RunMain(); err != nil || code != 0 {
			t.Fatalf("run %d: exit %d, %v", n, code, err)
		}
	}
}

// A plain XGo program and a game use the same host configuration. Hooks are
// installed before init, and replaying a compiled program resets its globals.
func TestPlainEntryIsolation(t *testing.T) {
	for _, name := range []string{"main.xgo", "main.gop"} {
		t.Run(name, func(t *testing.T) {
			var events []int
			files := map[string][]byte{name: []byte(`var state int
func init() { state++; report(state) }
func main() { state++; report(state) }
`)}
			p := mustCompile(t, files, WithBindings(func(b ixgo2.Bindings) {
				b["report"] = func(n int) { events = append(events, n) }
			}))
			p.OnInstance = func(*ixgo2.Instance) { events = append(events, 0) }
			runTwice(t, p)
			data, err := MarshalBytecode(p)
			if err != nil {
				t.Fatal(err)
			}
			dir := fstest.MapFS{"program.ixb": {Data: data}, "main.xgo": {Data: []byte("invalid source")}}
			plain, err := ispx.Open(dir, func(b ixgo2.Bindings) { b["report"] = func(int) {} })
			if err != nil {
				t.Fatal(err)
			}
			if _, err := plain.Instantiate(); err == nil {
				t.Fatal("plain program created a game")
			}
			runTwice(t, plain)
			if !slices.Equal(events, []int{0, 1, 2, 0, 1, 2}) {
				t.Fatal(events)
			}
			if _, err := Compile(files); err == nil {
				t.Fatal("host extension leaked to another build")
			}
		})
	}
}

// RunMain goes through the generated launcher. Constructing a game for
// the host to configure must leave that launcher untouched.
func TestGameEntryIsolation(t *testing.T) {
	var starts []int
	var g *classes.Game
	p := mustCompile(t, map[string][]byte{
		"main.spx": []byte("var total int\ntotal += 2\n"),
		"Part.spx": []byte("total++\n"),
	}, WithBindings(func(b ixgo2.Bindings) {
		b[spxPath+".XgoLaunch"] = ixgo2.HostFunc[func(any)](func(f ixgo2.CallFrame) {
			g = f.Any(0).(*classes.Game)
			g.MainEntry()
			g.Sprites["Part"].Main()
			starts = append(starts, *g.SPXFieldPtr("total").(*int))
		})
	}))
	mustGame(t, p)
	if len(starts) != 0 {
		t.Fatalf("Instantiate launched the game: %v", starts)
	}
	runTwice(t, p)
	if !slices.Equal(starts, []int{3, 3}) {
		t.Fatal(starts)
	}
	// Native main returns before the engine delivers its events.
	g.Sprites["Part"].Main()
	if total := *g.SPXFieldPtr("total").(*int); total != 4 {
		t.Fatalf("sprite after RunMain: total = %d", total)
	}
}

func TestProjectExtension(t *testing.T) {
	const path = "example.org/tools"
	register := func(h *xgo.Host) {
		h.AddPackage(path, "package tools\nfunc Double(int) int", ixgo2.Bindings{
			path + ".Double": ixgo2.HostFunc[func(int) int](func(f ixgo2.CallFrame) { f.SetInt(0, f.Int(0)*2) }),
		})
	}
	ext := WithExtension(register, "tools", path)
	spec := xgo.ExtensionSpec{
		PackagePath:  path,
		Declarations: "package tools\nfunc Double(int) int",
		Bindings: func() ixgo2.Bindings {
			return ixgo2.Bindings{
				path + ".Double": ixgo2.HostFunc[func(int) int](func(f ixgo2.CallFrame) { f.SetInt(0, f.Int(0)*2) }),
			}
		},
	}
	specOpt := WithExtensionSpec(spec, "tools")
	files := map[string][]byte{
		projectEntry: []byte("var result int\nresult = tools.double(10)"),
		"Ball.spx":   []byte("result += tools.double(11)"),
	}
	p := mustCompile(t, files, ext)
	g := mustGame(t, p)
	g.MainEntry()
	g.Sprites["Ball"].Main()
	if got := *g.SPXFieldPtr("result").(*int); got != 42 {
		t.Fatal(got)
	}
	if _, err := Compile(files, ext, WithExtension(func(*xgo.Host) {}, "tools", "example.org/other")); err == nil || !strings.Contains(err.Error(), "already imports") {
		t.Fatalf("alias conflict: %v", err)
	}
	if _, err := Compile(files); err == nil {
		t.Fatal("extension leaked into a default compilation")
	}
	if p := mustCompile(t, files, specOpt); *mustGame(t, p).SPXFieldPtr("result").(*int) != 0 {
		t.Fatal("spec compilation ran before the game")
	}
	unexpected := func(*xgo.Host) { t.Fatal("invalid import reached registration") }
	for name, opt := range map[string]Option{
		"nil option":               nil,
		"nil bindings":             WithBindings(nil),
		"nil registration":         WithExtension(nil, "tools", path),
		"nil checked registration": WithCheckedExtension(nil, "tools", path),
		"invalid alias":            WithExtension(unexpected, "bad-name", path),
		"empty path":               WithExtension(unexpected, "tools", ""),
		"invalid spec alias":       WithExtensionSpec(spec, "bad-name"),
	} {
		if _, err := Compile(map[string][]byte{projectEntry: []byte("println 1")}, opt); err == nil {
			t.Errorf("accepted %s", name)
		}
	}
}

// A host extension can edit a generated source file or its export archive.
// Neither edit may affect later builds or the default host's type cache.
func TestHostExtensionIsolation(t *testing.T) {
	host := func(opts ...Option) *xgo.Host {
		t.Helper()
		h, err := NewHost().With(opts...)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	base := host()
	const file = "extension.go"
	original := base.Frontend.API[0]
	p := mustCompile(t, map[string][]byte{projectEntry: []byte("println 1")})
	for range 2 {
		reload(t, p, func(b ixgo2.Bindings) {
			if _, ok := b[spxPath].(ixgo2.SourceFingerprint); !ok {
				t.Fatal("missing bytecode source fingerprint on fresh load")
			}
			delete(b, spxPath)
		})
	}
	custom := host(WithHost(func(h *xgo.Host) {
		h.Bindings[spxPath].(ixgo2.SourcePackage)[file] = "package spx"
		h.Frontend.API[0] ^= 1
	}))
	for _, h := range []*xgo.Host{base, host(), host(WithHost(func(*xgo.Host) {}))} {
		if _, ok := h.Bindings[spxPath].(ixgo2.SourcePackage)[file]; ok || h.Frontend.API[0] != original {
			t.Fatal("extension changed another host's source or type archive")
		}
	}
	if custom.Bindings[spxPath].(ixgo2.SourcePackage)[file] == "" || custom.Frontend.API[0] == original {
		t.Fatal("extension not applied")
	}
}

func checkPanicLog(t *testing.T, buf *bytes.Buffer, message, function, file string, line int) {
	t.Helper()
	var got struct {
		Level, Msg, Error, Function, File string
		Line, Column                      int
	}
	// Reject duplicate records, including a second report during unwinding.
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil || got.Level != "ERROR" || got.Msg != "panic" ||
		got.Error != message || got.Function != function || got.File != file || got.Line != line || got.Column != 1 {
		t.Fatalf("unexpected panic record %q (%v)", buf.String(), err)
	}
	buf.Reset()
}

func TestUnhandledEvents(t *testing.T) {
	p := mustCompile(t, map[string][]byte{"main.spx": []byte(`var n int
func divide(x int) int {
    return 40/x
}
onStart => {
    n++
    if n==1 {
        defer func(){ if recover()=="handled" { n++ } }()
        panic("handled")
    }
    if n==3 {
        panic("event")
    }
    println divide(0)
}
`)})
	var start func()
	p = reload(t, p, func(b ixgo2.Bindings) {
		b[spxPath+".XgoIEventSinksOnStart"] = ixgo2.HostFunc[func(any, func())](func(f ixgo2.CallFrame) {
			if start != nil {
				panic("host failure")
			}
			cb := f.Callback(1)
			start = func() { cb() }
		})
	})
	var buf bytes.Buffer
	p.PanicOutput = &buf
	g, err := p.Instantiate()
	if err != nil {
		t.Fatal(err)
	}
	g.MainEntry()
	start()
	if n := *g.SPXFieldPtr("n").(*int); n != 2 || buf.Len() != 0 {
		t.Fatal(n, buf.String())
	}
	invoke := func(run func()) (v any) {
		defer func() { v = recover() }()
		run()
		return nil
	}
	if v := invoke(start); v != "event" {
		t.Fatal(v)
	}
	checkPanicLog(t, &buf, "event", "main.MainEntry$1", "main.spx", 12)
	const divide = "runtime error: integer divide by zero"
	if v := invoke(start); fmt.Sprint(v) != divide {
		t.Fatal(v)
	}
	checkPanicLog(t, &buf, divide, "main.divide", "main.spx", 3)

	// The second registration fails in the host binding. The call passes
	// through generated code before reaching the script.
	if v := invoke(g.MainEntry); v != "host failure" {
		t.Fatal(v)
	}
	checkPanicLog(t, &buf, "host failure", "main.MainEntry", "main.spx", 5)
}

func TestUnhandledInit(t *testing.T) {
	for _, tc := range []struct {
		name, script, message string
		line                  int
	}{
		{"script", `package main
func init(){
    panic("init")
}
`, "init", 3},
		{"binding", `package main
import "github.com/goplus/spx/v4"
func init(){
    var stage spx.Game
    stage.OnStart(func(){})
}
`, "host failure", 5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := mustCompile(t, map[string][]byte{
				"main.spx": []byte(`println "unexpected"`),
				"pkg.xgo":  []byte(tc.script),
			})
			p = reload(t, p, func(b ixgo2.Bindings) {
				b[spxPath+".XgoIEventSinksOnStart"] = ixgo2.HostFunc[func(any, func())](func(ixgo2.CallFrame) { panic("host failure") })
			})
			var buf bytes.Buffer
			p.PanicOutput = &buf
			_, err := p.Instantiate()
			var fault *ixgo2.PanicError
			if !errors.As(err, &fault) || fault.Value != tc.message {
				t.Fatal(err)
			}
			if len(slices.Collect(fault.Frames())) == 0 {
				t.Error("initializer panic lost its script stack")
			}
			checkPanicLog(t, &buf, tc.message, "main.init", "pkg.xgo", tc.line)

			var reports int
			p.OnInstance = func(i *ixgo2.Instance) {
				i.SetUnhandledPanic(func(ixgo2.PanicError) { reports++ })
			}
			if _, err := p.Instantiate(); err == nil || reports != 1 || buf.Len() != 0 {
				t.Fatalf("custom panic hook got %d reports, default log %q, error %v", reports, buf.String(), err)
			}
		})
	}
}

func TestExitDuringInit(t *testing.T) {
	for _, code := range []int{0, 7} {
		p := mustCompile(t, map[string][]byte{
			"main.spx": []byte(`println "unexpected"`),
			"pkg.xgo":  []byte(fmt.Sprintf("package main\nimport \"os\"\nfunc init(){ os.Exit(%d) }", code)),
		})
		for _, program := range []*ispx.Program{p, reload(t, p)} {
			game, err := program.Instantiate()
			var exit *ixgo2.ExitError
			if game != nil || !errors.As(err, &exit) || exit.Code != code {
				t.Errorf("Instantiate after os.Exit(%d) returned game %t, error %v", code, game != nil, err)
			}
			if got, err := program.RunMain(); got != code || err != nil {
				t.Errorf("RunMain after os.Exit(%d) returned %d, %v", code, got, err)
			}
		}
	}
}

func TestFailedReleaseKeepsMetadata(t *testing.T) {
	m := ispx.Release{SourceSHA256: "old source", APISHA256: "old api"}
	files := memfs.FS{"main.spx": []byte("missing()")}
	if p, err := OpenForRelease(files, &m); p != nil || err == nil || m.SourceSHA256 != "old source" || m.APISHA256 != "old api" {
		t.Fatal("failed compile published metadata", err, m)
	}
}

func TestExtensionSpecRoundTrip(t *testing.T) {
	const path = "example.org/ledger/v2"
	const key = path + ".Double"
	adapter := func(multiplier int) any {
		return ixgo2.HostFunc[func(int) int](func(f ixgo2.CallFrame) { f.SetInt(0, multiplier*f.Int(0)) })
	}
	src := xgo.ExtensionSpec{PackagePath: path, Declarations: "package ledger\nfunc Double(int) int",
		Bindings: func() ixgo2.Bindings { return ixgo2.Bindings{key: adapter(2)} }}
	// The implicit import uses the declared name. Binding keys retain /v2.
	opt := WithExtensionSpec(src, "")
	p := mustCompile(t, map[string][]byte{"main.spx": []byte("var n int\nn=ledger.double(21)")}, opt)
	data, err := MarshalBytecode(p)
	if err != nil {
		t.Fatal(err)
	}
	specs := []ixgo2.ExtensionSpec{{
		PackagePath: path,
		Bindings:    func() ixgo2.Bindings { return ixgo2.Bindings{path: ixgo2.SourceFingerprint("v1"), key: adapter(3)} },
		Contracts:   func() map[string]string { return map[string]string{key: "v1"} },
	}}
	host := ispx.NewReleaseHost(specs...)
	specs[0] = ixgo2.ExtensionSpec{}
	if paths := host.ExtensionPaths(); !slices.Equal(paths, []string{path}) {
		t.Fatal(paths)
	}
	_, manifest, err := host.Inspect(data, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(manifest.Imports, func(r ixgo2.BindingRequirement) bool { return r.Name == key && r.Contract == "v1" }) {
		t.Fatal("missing runtime contract")
	}
	if manifest.Target != "js/wasm" {
		t.Fatal(manifest.Target)
	}
	override := host
	override.Registrations = []ispx.Registration{func(b ixgo2.Bindings) {
		if b[key] == nil {
			t.Fatal("registration ran before the generated extension")
		}
		b[key] = adapter(4)
	}}
	override.Contracts = func() map[string]string { return map[string]string{key: "v2"} }
	changed, m, err := override.Inspect(data, []string{"main"})
	if err != nil || !slices.Equal(m.Entries, []string{"main"}) ||
		!slices.ContainsFunc(m.Imports, func(r ixgo2.BindingRequirement) bool { return r.Name == key && r.Contract == "v2" }) {
		t.Fatal("missing private overrides", m.Entries, err)
	}
	if _, again, err := host.Inspect(data, nil); err != nil || !slices.Equal(again.Imports, manifest.Imports) || !slices.Equal(again.Entries, manifest.Entries) {
		t.Fatal("override leaked to the original publisher", err)
	}
	q, err := host.LoadBytecode(data)
	if err != nil {
		t.Fatal(err)
	}
	for code, want := range map[*ispx.Program]int{p: 42, q: 63, {Code: changed}: 84} {
		game := mustGame(t, code)
		game.MainEntry()
		if got := *game.SPXFieldPtr("n").(*int); got != want {
			t.Fatalf("got %d, want %d", got, want)
		}
	}
	if _, err := ispx.LoadBytecode(data); err == nil {
		t.Fatal("extension leaked to default runtime")
	}
}
