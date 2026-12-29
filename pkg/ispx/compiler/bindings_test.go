package compiler

import (
	"go/types"
	"slices"
	"strings"
	"testing"

	"github.com/goplus/spx/v4"
	"github.com/goplus/spx/v4/pkg/ispx/classes"
	"github.com/goplus/spx/v4/pkg/ispx/internal/hostgen"
	hostrt "github.com/goplus/spx/v4/pkg/ispx/internal/hostgen/runtime"
	ispx "github.com/goplus/spx/v4/pkg/ispx/runtime"
	"github.com/joeykchen/ixgo2/compiler"
	ixgo2 "github.com/joeykchen/ixgo2/runtime"
)

func mustCompileGo(t testing.TB, filename, source string, bindings ixgo2.Bindings) *ixgo2.Program {
	t.Helper()
	p, err := compiler.Compile(filename, source, bindings)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func newScript(t testing.TB, p *ixgo2.Program) *ixgo2.Instance {
	t.Helper()
	i, err := p.New()
	if err != nil {
		t.Fatal(err)
	}
	return i
}

func bindScript(t testing.TB, i *ixgo2.Instance, name string) *ixgo2.Func {
	t.Helper()
	f, err := i.Bind(name)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func callScript(t *testing.T, i *ixgo2.Instance, name string, args ...ixgo2.Value) ixgo2.Value {
	t.Helper()
	f := bindScript(t, i, name)
	defer f.Release()
	v, err := f.Call(args...)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return v
}

type cameraProbe struct {
	spx.Camera
	followed spx.Sprite
}

func (*cameraProbe) ViewportRect() (float64, float64, float64, float64) { return 1, 2, 3, 4 }

func (c *cameraProbe) Follow__0(s spx.Sprite) { c.followed = s }

func TestGeneratedMethods(t *testing.T) {
	b := hostgen.Bindings()
	for _, name := range []string{"SpriteImplMain", "SpriteImplInitFrom", "GameOnEngineUpdate"} {
		if _, ok := b[spxPath+".Xgo"+name]; ok {
			t.Errorf("unexpected host hook %s", name)
		}
	}
	g := classes.New("Cat", "Dog")
	cat, dog := g.Original("Cat"), g.Original("Dog")
	// Inspect calls that need a running engine at the host boundary.
	// Retain the generated signatures and the real engine-free methods.
	calls := make(map[string]int)
	observe := func(name string, fn ixgo2.HostInvoker) {
		key := spxPath + ".Xgo" + name
		calls[name] = 0
		switch b[key].(type) {
		case ixgo2.HostSpec:
			h := b[key].(ixgo2.HostSpec)
			h.Invoke = func(f ixgo2.CallFrame) { calls[name]++; fn(f) }
			b[key] = h
		case ixgo2.HostGetter[float64]:
			b[key] = ixgo2.HostFunc[func(any) float64](func(f ixgo2.CallFrame) {
				calls[name]++
				fn(f)
			})
		default:
			t.Fatalf("%s has unsupported generated adapter %T", name, b[key])
		}
	}
	observe("SpriteImplVolume", func(f ixgo2.CallFrame) {
		if f.Any(0) != cat {
			t.Fatal("sprite receiver")
		}
		f.SetFloat64(0, 20)
	})
	// The script binding preserves the underlying width of spx.Key.
	key := spxPath + ".XgoGameKeyPressed"
	decls, err := compiler.FuncSignatures(ixgo2.Bindings{"KeyPressed": b[key]})
	if sig := decls["KeyPressed"]; err != nil || sig == nil || sig.String() != "func(any, int64) bool" {
		t.Fatalf("KeyPressed signature %v: %v", sig, err)
	}
	calls["GameKeyPressed"] = 0
	b[key] = ixgo2.HostQuery[spx.Key, bool](func(owner any, k spx.Key) bool {
		calls["GameKeyPressed"]++
		return owner == g && k == spx.KeySpace
	})
	observe("GameVolume", func(f ixgo2.CallFrame) {
		if f.Any(0) != g {
			t.Fatal("game receiver")
		}
		f.SetFloat64(0, 22)
	})
	observe("SpriteImplStepToTarget", func(f ixgo2.CallFrame) {
		opts, _ := f.Any(2).(*spx.MotionOptions)
		if f.Any(0) != cat || f.Any(1) != dog || opts == nil || opts.Speed != 2 || opts.Animation != "run" {
			t.Fatal("motion arguments")
		}
	})
	observe("SpriteImplTurnToXYpos", func(f ixgo2.CallFrame) {
		if f.Any(0) != cat || f.Any(3) != nil {
			t.Fatal("nil motion options")
		}
	})
	// Messages, clones and display calls all receive the same native handle.
	// Event delivery resolves its registered script object on reentry.
	for _, name := range []string{"GameBroadcast__1", "GameBroadcastAndWait__1"} {
		observe(name, func(f ixgo2.CallFrame) {
			if f.Any(0) != g || f.String(1) != "peer" || f.Any(2) != dog {
				t.Errorf("%s received the wrong native handle", name)
			}
		})
	}
	for _, name := range []string{"SpriteImplClone__1", "SpriteImplCloneWith"} {
		observe(name, func(f ixgo2.CallFrame) {
			if f.Any(0) != cat || f.Any(1) != dog {
				t.Fatal("clone received the wrong native handle")
			}
		})
	}
	observe("SpriteImplSetPenColor__0", func(f ixgo2.CallFrame) {
		if f.Any(0) != cat || f.Any(1).(spx.Color) != spx.HSB(30, 80, 90) {
			t.Fatal("pen color")
		}
	})
	observe("SpriteImplSay__1", func(f ixgo2.CallFrame) {
		if f.Any(0) != cat || f.Any(1) != dog || f.Float64(2) != 1.5 {
			t.Fatal("native display arguments")
		}
	})
	observe("SpriteImplTouching__2", func(f ixgo2.CallFrame) {
		f.SetBool(0, f.Any(0) == cat && f.Int(1) == int(spx.EdgeRight))
	})
	p := mustCompileGo(t, "methods.go", `package main
import "github.com/goplus/spx/v4"
type Game struct{ spx.Game }
type Cat struct{ spx.SpriteImpl; *Game }
func Run(stage, first, second any) float64 {
    g := new(Game)
    g.Game.XgoAttach(stage)
    a, b := &Cat{Game:g}, &Cat{Game:g}
    a.SpriteImpl.XgoAttach(first, false)
    b.SpriteImpl.XgoAttach(second, false)
    var key spx.Key = spx.KeySpace
    if !g.KeyPressed(key) { return -1 }
    if spx.Right/4 != 22.5 || spx.Left/4 != -22.5 { return -1 }
    g.Broadcast__1("peer", b)
    g.BroadcastAndWait__1("peer", b)
    a.Clone__1(b)
    a.CloneWith(b)
    x, y, w, h := a.Camera.ViewportRect()
    if x != 1 || y != 2 || w != 3 || h != 4 { return -1 }
    a.Camera.Follow__0(b)
    a.TurnToXYpos(1, 2, nil)
    a.StepToTarget(b, &spx.MotionOptions{Speed:2, Animation:"run"})
    a.SetPenColor__0(spx.HSB(30,80,90))
    a.Say__1(b, 1.5)
    a.SetDragMode(spx.Draggable)
    if a.IsCloned() || a.Name() != "" || !a.Touching__2(spx.EdgeRight) { return -1 }
    return a.Volume() + g.Volume()
}`, b)
	for _, prog := range []*ixgo2.Program{p, rebind(t, p, b)} {
		i := newScript(t, prog)
		camera := new(cameraProbe)
		g.Camera = camera
		got := callScript(t, i, "Run", ixgo2.Any(g), ixgo2.Any(cat), ixgo2.Any(dog))
		if got.Float() != 42 {
			t.Fatalf("got %v", got)
		}
		if camera.followed != dog {
			t.Fatal("camera did not receive the live sprite")
		}
	}
	for name, count := range calls {
		if count != 2 {
			t.Errorf("%s called %d times, want 2", name, count)
		}
	}
}

func TestScriptExports(t *testing.T) {
	// The archive lists all native exports, including host controls. Probe
	// every unreviewed package function against the actual VM bindings.
	reviewed := strings.Fields(`
		CharAt Compare Contains DeltaTime Div Equal Exit__0 Exit__1 FloorMod Forever
		GetInputSessionStatus GetWidget HSB HSBA Iround IsRunWithoutScreenRefresh
		KeyFromString LimitPrecision NewColor NewList NewValue PenColorParamFromString
		Procedure Rand__0 Rand__1 Repeat RepeatUntil ResetRandomSeed Sched SchedNow
		SetRandomSeed SetRunWithoutScreenRefresh TimeSinceLevelLoad WaitUntil Warp
		XGot_Game_Main XGot_Game_XGox_GetWidget
	`)
	h := NewHost()
	src, err := h.Frontend.AST(map[string][]byte{"probe.xgo": []byte("package main")})
	if err != nil {
		t.Fatal(err)
	}
	pkg, err := src.Imports.Import(spxPath)
	if err != nil {
		t.Fatal(err)
	}
	scope := pkg.Scope()
	for _, name := range reviewed {
		if _, ok := scope.Lookup(name).(*types.Func); !ok {
			t.Errorf("remove stale script export spx.%s", name)
		}
	}
	const probe = "package main\nimport \"" + spxPath + "\"\nvar _ = spx."
	for _, name := range scope.Names() {
		fn, ok := scope.Lookup(name).(*types.Func)
		if !ok || !fn.Exported() || slices.Contains(reviewed, name) {
			continue
		}
		_, err := compiler.Compile("probe.go", probe+name, h.Bindings)
		if err == nil {
			t.Errorf("review spx.%s for scripts or exclude it in generate.go", name)
		} else if !strings.Contains(err.Error(), "undefined: spx."+name) {
			t.Errorf("checking spx.%s failed with %v", name, err)
		}
	}
}

// The generated host is sufficient for project construction, including
// field registration and class assignment, without Program overrides.
func TestGeneratedHost(t *testing.T) {
	h := NewHost()
	code, err := h.Compile(map[string][]byte{
		"main.spx": []byte("var items List = NewList(4,5)\nitems.append 6\n"),
		"Ball.spx": []byte("var score int = 10\nscore++\n"),
	})
	if err != nil {
		t.Fatal(err)
	}
	g, err := hostrt.XgoNewGame(newScript(t, code))
	if err != nil {
		t.Fatal(err)
	}
	g.MainEntry()
	ball := g.Original("Ball")
	ball.Main()
	if got := g.XGoFieldPtr("items").(*spx.List).Len(); got != 3 {
		t.Fatal(got)
	}
	if got := *ball.XGoFieldPtr("score").(*int); got != 11 {
		t.Fatal(got)
	}
}

func TestScriptImports(t *testing.T) {
	p := mustCompile(t, map[string][]byte{"main.spx": []byte(`
import (
    "bytes"
    "encoding/json"
    "regexp"
    "sort"
    "strconv"
)
var result string
v := []int{9, 3, 7}
sort.Ints(v)
if !bytes.Equal(nil, nil) || !json.Valid([]byte("[1]")) || json.Valid([]byte("[")) {
    panic("byte arguments")
}
if regexp.QuoteMeta("a.b") != "a\\.b" || sort.SearchInts(v, 7) != 1 {
    panic("string or slice argument")
}
words := ["hello", "world"]
f, err := "2.5".float
if err != nil || f != 2.5 || "hello".capitalize != "Hello" || words.capitalize.join(" ").replaceAll(" ", "-") != "Hello-World" {
    panic("XGo string methods")
}
result = strconv.Itoa(v[0]) + strconv.Itoa(v[2])
`)})
	for _, program := range []*ispx.Program{p, reload(t, p)} {
		g := mustGame(t, program)
		g.MainEntry()
		if got := *g.XGoFieldPtr("result").(*string); got != "39" {
			t.Errorf("got %q, want 39", got)
		}
	}
}

// Exercise the generated command and getter adapters on an attached actor
// without starting the engine or charging the benchmark for class setup.
func BenchmarkSpriteMethods(b *testing.B) { benchmarkActor(b, "Run", 64) }
func BenchmarkSpriteQuery(b *testing.B)   { benchmarkActor(b, "Query", 2016) }

func benchmarkActor(b *testing.B, entry string, want int) {
	p := mustCompileGo(b, "actor.go", `package main
import "github.com/goplus/spx/v4"
var actor spx.SpriteImpl
func Init(native any){actor.XgoAttach(native,false)}
func Run() int {
	count:=0
	for i:=0;i<64;i++{
		actor.SetDragMode(spx.Draggable)
		if !actor.IsCloned() && actor.Name()=="" {count++}
	}
	return count
}
func Query() int {
	total:=0
	for i:=1;i<=64;i++ {total+=actor.ResolveCostumeNumber(i)}
	return total
}`, hostgen.Bindings())
	i := newScript(b, p)
	g := classes.New("Ball")
	if _, err := i.CallOnce("Init", ixgo2.Any(g.Original("Ball"))); err != nil {
		b.Fatal(err)
	}
	f := bindScript(b, i, entry)
	defer f.Release()
	b.ReportAllocs()
	for b.Loop() {
		if v, err := f.Call(); err != nil || v.Int() != want {
			b.Fatal(v, err)
		}
	}
}

// Include both a scalar consumer and a write to a second element. The latter
// exercises argument conversion and the same list through two receiver paths.
func BenchmarkValueMethods(b *testing.B) {
	p := mustCompileGo(b, "values.go", `package main
import "github.com/goplus/spx/v4"
var items = spx.NewList(4, 5)
func Read() int {
	n := 0
	for i := 0; i < 64; i++ { n += items.At(0).Int() }
	return n
}
func Transfer() int {
	for i := 0; i < 64; i++ { items.Set(1, items.At(0)) }
	return items.At(1).Int()
}`, hostgen.Bindings())
	for _, tc := range []struct {
		name string
		want int
	}{{"Read", 256}, {"Transfer", 4}} {
		b.Run(tc.name, func(b *testing.B) {
			f := bindScript(b, newScript(b, p), tc.name)
			defer f.Release()
			b.ReportAllocs()
			for b.Loop() {
				if v, err := f.Call(); err != nil || v.Int() != tc.want {
					b.Fatal(v, err)
				}
			}
		})
	}
}
