package compiler

import (
	"strings"
	"testing"
	"testing/synctest"

	"github.com/goplus/spx/v4"
	"github.com/goplus/spx/v4/internal/core/clock"
	"github.com/goplus/spx/v4/internal/engine"
	"github.com/goplus/spx/v4/internal/engine/coroutine"
	"github.com/goplus/spx/v4/pkg/ispx/internal/hostgen"
	ispx "github.com/goplus/spx/v4/pkg/ispx/runtime"
	ixgo2 "github.com/joeykchen/ixgo2/runtime"
)

// Standalone replays have no scheduler. Replace the same engine call for
// freshly compiled projects and bytecode loaded into another host.
func disableLoopYield(bindings ixgo2.Bindings) {
	bindings[spxPath+"/internal/engine.YieldLoop"] = func() {}
}

func TestScheduledXGo(t *testing.T) {
	const script = `package main
import (
    "github.com/goplus/spx/v4"
    "github.com/goplus/spx/v4/pkg/scratchcompat"
    "github.com/qiniu/x/stringutil"
    "strconv"
    "strings"
)
func Run() int {
    v, err := strconv.Atoi(strings.Map(func(r rune) rune { return r+1 }, stringutil.Concat("3", "/")))
    if err != nil || !spx.Equal("42", 42) || scratchcompat.Compare(1, 2) >= 0 { return -1 }
    spx.Repeat 2, => { v++ }
    spx.RepeatUntil v >= 44, => { v++ }
    checks := 0
    check := func() bool { checks++; return checks == 2 }
    spx.WaitUntil check()
    spx.Warp => {
        spx.Repeat 2, => {
            if spx.IsRunWithoutScreenRefresh() { v-- }
        }
    }
    if spx.IsRunWithoutScreenRefresh() || checks != 2 { return -2 }
    return v
}
func Spin() {
    spx.Forever => {}
}
`
	p := mustCompile(t, map[string][]byte{"main.xgo": []byte(script)})
	check := func(t *testing.T, code *ixgo2.Program) {
		inTestFrame(t, func(t *testing.T) { runScheduled(t, code) })
	}
	t.Run("fresh", func(t *testing.T) { check(t, p.Code) })
	t.Run("relinked", func(t *testing.T) { check(t, reload(t, p).Code) })
}

// Keep the scheduler's wall-clock frame deadline independent of machine
// load when counting VM instructions or loop rounds.
func inTestFrame(t *testing.T, f func(*testing.T)) {
	t.Helper()
	defer clock.Start()
	synctest.Test(t, f)
}

func testScheduler(t *testing.T) *coroutine.Scheduler {
	t.Helper()
	clock.Start()
	s := coroutine.New(func(r coroutine.PanicReport) { t.Error(r.Value) })
	engine.SetScheduler(s)
	t.Cleanup(func() {
		s.RunAfterStop(nil)
		engine.SetScheduler(nil)
	})
	return s
}

func runScheduled(t *testing.T, p *ixgo2.Program) {
	t.Helper()
	s := testScheduler(t)
	inst := newScript(t, p)
	run := bindScript(t, inst, "Run")
	run.Budget = 1
	var n, steps int
	th := s.Create(nil, func(coroutine.Thread) {
		v, e := run.Call()
		for e == ixgo2.ErrBudget && steps < 1000 {
			steps++
			v, e = run.Resume()
		}
		if e != nil {
			t.Error(e)
			return
		}
		n = v.Int()
	})
	s.JoinFirstSlice(th)
	s.Update()
	if n != 42 || steps < 2 {
		t.Fatalf("result=%d, budget stops=%d", n, steps)
	}
	spin := bindScript(t, inst, "Spin")
	spin.Budget = 32
	var canceled bool
	th = s.Create(nil, func(coroutine.Thread) {
		if _, err := spin.Call(); err != ixgo2.ErrBudget {
			t.Errorf("spin: %v", err)
		}
		if err := spin.Cancel(); err != nil {
			t.Error(err)
			return
		}
		canceled = true
	})
	s.JoinFirstSlice(th)
	s.Update()
	if !canceled {
		t.Fatal("bounded Forever did not return control")
	}
}

func firstLoopSlice(t *testing.T, body string) (*coroutine.Scheduler, coroutine.Thread, *int) {
	t.Helper()
	p := mustCompile(t, map[string][]byte{"main.spx": []byte("var n int\n" + body)})
	g := mustGame(t, p)
	s := testScheduler(t)
	th := s.Create(nil, func(coroutine.Thread) { g.MainEntry() })
	s.JoinFirstSlice(th)
	return s, th, g.XGoFieldPtr("n").(*int)
}

func TestStandaloneEntryBudget(t *testing.T) {
	p := mustCompile(t, map[string][]byte{
		"main.spx": []byte("var n int\nfor i:=0; i<10000; i++ { n++ }"),
	})
	for _, program := range []*ispx.Program{p, reload(t, p)} {
		game := mustGame(t, program)
		// Without an engine coroutine there is no owner for another slice.
		func() {
			defer func() {
				if got := recover(); got != ixgo2.ErrBudget {
					t.Errorf("standalone entry: got %v, want ErrBudget", got)
				}
			}()
			game.MainEntry()
		}()
		// A headless tool can explicitly choose a larger finite limit.
		program.OnInstance = func(i *ixgo2.Instance) { i.SetCallbackYield(ixgo2.DefaultBudget, nil) }
		game = mustGame(t, program)
		game.MainEntry()
		if got := *game.XGoFieldPtr("n").(*int); got != 10000 {
			t.Fatalf("standalone count = %d", got)
		}
	}
}

func TestRetainedLoopScheduling(t *testing.T) {
	inTestFrame(t, func(t *testing.T) {
		s, _, n := firstLoopSlice(t, `repeat 2, => {
    for i:=0;i<2000;i++ { n++ }
}
warp => { repeat 2000, => { n++ } }
n++
`)
		// A polling boundary inside the body must not end the script's turn.
		if *n != 2000 {
			t.Fatalf("first slice: n=%d", *n)
		}
		clock.Update(1.0/30, 30)
		s.Update()
		// Only the second Repeat edge advances the round within this frame.
		if *n != 6001 || s.ScriptRound() != 1 {
			t.Fatalf("n=%d rounds=%d", *n, s.ScriptRound())
		}
	})
}

func TestRetainedLoopCancellation(t *testing.T) {
	s, th, n := firstLoopSlice(t, `for {
    n++
    if n>0 {
        continue
    }
}
`)
	before := *n
	s.Stop(th)
	s.Join(th)
	if before == 0 || *n != before {
		t.Fatalf("before stop=%d after=%d", before, *n)
	}
}

func TestBuildAutoClosureConditions(t *testing.T) {
	mustCompile(t, map[string][]byte{
		"main.spx": []byte(`n := 0
repeatUntil n > 0, => {
    n++
}
waitUntil n > 1
`),
		"SpEvent.spx": []byte(`var score int
onCond score >= 3, => {
    score++
}
`),
	})
}

func TestStopProcedure(t *testing.T) {
	b := hostgen.Bindings()
	b[spxPath+".Stop"] = func() { new(spx.Game).Stop(spx.ThisScript) }
	p := mustCompileGo(t, "stop.go", `package main
import "github.com/goplus/spx/v4"
func Run() int {
	n:=0
	spx.Procedure(nil)
	spx.Warp(nil)
	spx.Procedure(func(){})
	spx.Procedure(func(){
		n++
		spx.Procedure(func(){ defer func(){ n += 10 }(); spx.Stop(); n+=100 })
		n+=2
		spx.Stop()
		n+=100
	})
	return n
}
func Fail() { spx.Procedure(func(){panic("ordinary panic")}) }
func NilPanic() (caught bool) {
	defer func() { caught = recover()!=nil }()
	spx.Procedure(func(){panic(nil)})
	return false
}
`, b)
	i := newScript(t, p)
	if got := callScript(t, i, "Run").Int(); got != 13 {
		t.Fatalf("run: %d", got)
	}
	fail := bindScript(t, i, "Fail")
	defer fail.Release()
	if _, err := fail.Call(); err == nil || !strings.Contains(err.Error(), "ordinary panic") {
		t.Fatalf("panic: %v", err)
	}
	if !callScript(t, i, "NilPanic").Bool() {
		t.Fatal("panic(nil) did not leave the procedure")
	}
}

func TestProcedureArgumentEffects(t *testing.T) {
	s := loadClass(t, map[string][]byte{"main.spx": []byte(`
var count int
func next() int { count++; return count }
@procedure
func note(n int) { stop ThisScript }
@procedure
func add(n int) { count+=n; stop ThisScript }
func run() int { note(next()); add(3); return count }
`)}, `func Run() int{return stage.run()}`)
	for _, want := range []int{4, 8} {
		if got := s.call(t, "Run").Int(); got != want {
			t.Fatalf("run = %d, want %d", got, want)
		}
	}
}

func TestProcedureExit(t *testing.T) {
	files := map[string][]byte{
		"main.spx": []byte(`var result int
func next() int { result++; return result }

@procedure
func leave(n int) {
    stop ThisScript
    result += n*10
}

@procedure
func more() {
    defer func(){ result+=100 }()
    leave(next())
    result+=1000
    stop ThisScript
    result+=10000
}

more()
Hero.leave()
`),
		"Hero.spx": []byte(`@procedure
func leave(){ stop ThisScript; result+=100000 }
`),
	}
	run := func(p *ispx.Program, want int) {
		t.Helper()
		g := mustGame(t, p)
		g.MainEntry()
		if got := *g.XGoFieldPtr("result").(*int); got != want {
			t.Fatalf("got %d, want %d", got, want)
		}
	}
	p := mustCompile(t, files)
	run(p, 1101)
	var trace []string
	p.WatchMethods = []string{"Procedure", "Stop"}
	p.AfterMethod = func(name string) { trace = append(trace, name) }
	run(p, 1101)
	if len(trace) != 6 {
		t.Fatalf("lost watched calls: %v", trace)
	}
	p.WatchMethods = nil
	p.AfterMethod = nil
	trace = nil
	p.OnInstance = func(i *ixgo2.Instance) {
		i.SetFuncHookFor([]string{"Stop"}, nil, func(d ixgo2.DebugInfo) { trace = append(trace, d.Function) })
	}
	run(p, 1101)
	if len(trace) != 3 {
		t.Fatalf("lost instance hook: %v", trace)
	}

	override := func(b ixgo2.Bindings) {
		for _, name := range []string{"XgoGameStop", "XgoSpriteImplStop"} {
			b[spxPath+"."+name] = ixgo2.HostFunc[func(any, int)](func(f ixgo2.CallFrame) {})
		}
	}
	run(reload(t, p, override), 111111)
	run(mustCompile(t, files, WithBindings(override)), 111111)

	// An extension can change the scope or its recovery predicate without
	// replacing either exit. All three nested procedures must still run.
	for _, name := range []string{"source", "predicate"} {
		t.Run(name, func(t *testing.T) {
			calls := 0
			p := mustCompile(t, files, WithBindings(func(b ixgo2.Bindings) {
				if name == "source" {
					src := b[spxPath].(ixgo2.SourcePackage)
					const start = "func Procedure(call func()) {"
					for name, text := range src {
						if strings.Contains(text, start) {
							src[name] = strings.Replace(text, start, start+" RecordCall();", 1)
							break
						}
					}
					b[spxPath+".RecordCall"] = func() { calls++ }
				} else {
					const key = spxPath + "/internal/engine.IsStopThisScriptError"
					host := b[key].(ixgo2.HostSpec)
					invoke := host.Invoke
					host.Invoke = func(f ixgo2.CallFrame) { calls++; invoke(f) }
					b[key] = host
				}
			}))
			run(p, 1101)
			if calls != 3 {
				t.Fatalf("observed %d procedure calls", calls)
			}
		})
	}
}

func TestProcedureNilReceiver(t *testing.T) {
	p := mustCompile(t, map[string][]byte{"main.spx": []byte(`var result int
@procedure
func leave() { stop ThisScript }

func test() {
    defer func(){ if recover()!=nil{ result++ } }()
    var g *Game
    g.leave()
    result+=100
}
test()
`)})
	g := mustGame(t, p)
	g.MainEntry()
	if got := *g.XGoFieldPtr("result").(*int); got != 1 {
		t.Fatalf("nil receiver gave %d", got)
	}
}

// Count actual host calls so a silent fallback to allocating closures and
// recovering every Stop cannot pass just by producing the same script state.
func TestProcedureAttachedActors(t *testing.T) {
	p := new(ispx.Program)
	h, err := NewHost().With(WithBindings(func(b ixgo2.Bindings) { b["example.org/lib.Notify"] = func() {} }))
	if err != nil {
		t.Fatal(err)
	}
	const src = `@procedure
func leave(n int) { stop ThisScript; println n }
`
	files := map[string][]byte{
		"main.spx": []byte(src + `
leave(1)
Hero.leave(2)
any(&Hero.SpriteImpl).(interface{ XgoAttach(any, bool) }).XgoAttach(nil, false)
Hero.leave(3)
Hero.leave(4)
`),
		"Hero.spx": []byte(src),
	}
	if len(h.Options.ScopedExits) != 2 {
		t.Fatal("adding an unrelated binding disabled procedure exits")
	}
	calls := make(map[string]int)
	for j, spec := range h.Options.ScopedExits {
		host := spec.Host.(ixgo2.HostSpec)
		invoke := host.Invoke
		host.Invoke = func(f ixgo2.CallFrame) {
			calls[spec.Exit]++
			invoke(f)
		}
		h.Options.ScopedExits[j].Host = host
		h.Bindings[spec.Exit] = host
	}
	code, err := h.Compile(files)
	if err != nil {
		t.Fatal(err)
	}
	p.Code = code
	// Web hosts watch selected script methods. Watching the caller should
	// preserve the optimization of unobserved nested procedures.
	p.WatchMethods = []string{"MainEntry"}
	var entries int
	p.AfterMethod = func(string) { entries++ }
	g := mustGame(t, p)
	// Only the first call on the detached sprite needs to initialize a handle.
	g.MainEntry()
	if entries != 1 {
		t.Fatalf("observed %d entries", entries)
	}
	if len(calls) != 1 || calls[spxPath+".XgoSpriteImplStop"] != 1 {
		t.Fatalf("unexpected host exits: %v", calls)
	}
}

func BenchmarkProcedureExit(b *testing.B) {
	files := map[string][]byte{"main.spx": []byte(`var calls int
func next() int { calls++; return calls }
@procedure
func leave(n int) { stop ThisScript }
leave(next())
`)}
	for _, name := range []string{"Standard", "Custom"} {
		b.Run(name, func(b *testing.B) {
			var opts []Option
			if name == "Custom" {
				opts = []Option{WithBindings(func(ixgo2.Bindings) {})}
			}
			p := mustCompile(b, files, opts...)
			g := mustGame(b, p)
			b.ReportAllocs()
			for b.Loop() {
				g.MainEntry()
			}
			if got := *g.XGoFieldPtr("calls").(*int); got != b.N {
				b.Fatalf("got %d argument evaluations", got)
			}
		})
	}
}
