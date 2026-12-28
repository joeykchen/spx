package compiler

import (
	"github.com/joeykchen/ixgo2/xgo/dynamic"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/goplus/spx/v4"
	"github.com/goplus/spx/v4/internal/core/clock"
	"github.com/goplus/spx/v4/internal/engine/coroutine"
	"github.com/goplus/spx/v4/pkg/ispx/classes"
	ixgo2 "github.com/joeykchen/ixgo2/runtime"
)

// Register fields for an original or a clone. The engine resolves addresses
// while binding monitors, then reads the pointed-to storage directly.
func BenchmarkActorFields(b *testing.B) {
	for _, n := range []int{1, 4, 8, 32} {
		g := classes.New("Ball")
		s := g.Sprites["Ball"]
		pairs := make([]any, 0, n*2)
		for i := range n {
			pairs = append(pairs, "value"+strconv.Itoa(i), new(int))
		}
		name := strconv.Itoa(n)
		b.Run("register/"+name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				classes.Register(s, dynamic.NewInstance(s, nil, nil, pairs...))
			}
		})
		classes.Register(s, dynamic.NewInstance(s, nil, nil, pairs...))
		b.Run("lookup/"+name, func(b *testing.B) {
			b.ReportAllocs()
			i := 0
			for b.Loop() {
				if s.XGoFieldPtr(pairs[i].(string)) != pairs[i+1] {
					b.Fatal("lost field")
				}
				i += 2
				if i == len(pairs) {
					i = 0
				}
			}
		})
	}
}

type monitorStage struct {
	watch func(string) any
	start func(ready func() bool)
	press func(spx.Key)
}

func loadMonitorStage(t *testing.T, name string) monitorStage {
	t.Helper()
	files := readProject(t, filepath.Join(spxRoot(), "test", name))
	return bindMonitorStage(t, files)
}

// Bind the project to its real monitor storage before MainEntry.
// Only event delivery is driven by the test. Use the same callback scheduler
// as a running game, including budget renewals during the 10,000 appends.
func bindMonitorStage(t *testing.T, files map[string][]byte) monitorStage {
	t.Helper()
	p := mustCompile(t, files)
	var start ixgo2.HostCallback
	keys := map[spx.Key]ixgo2.HostCallback{}
	stage := reload(t, p, func(b ixgo2.Bindings) {
		b[spxPath+".XgoIEventSinksOnStart"] = ixgo2.HostFunc[func(any, func())](func(f ixgo2.CallFrame) { start = f.Callback(1) })
		b[spxPath+".XgoIEventSinksOnKey__0"] = ixgo2.HostFunc[func(any, int64, func())](func(f ixgo2.CallFrame) { keys[spx.Key(f.Int(1))] = f.Callback(2) })
	})
	g := mustGame(t, stage)
	s := testScheduler(t)
	run := func(cb ixgo2.HostCallback, ready func() bool) {
		t.Helper()
		if cb == nil {
			t.Fatal("missing event callback")
		}
		done := make(chan struct{})
		th := s.Create(nil, func(coroutine.Thread) { defer close(done); cb() })
		s.JoinFirstSlice(th)
		for range 256 {
			if ready != nil && ready() {
				return
			}
			select {
			case <-done:
				return
			default:
				clock.Update(1.0/30, 30)
				s.Update()
			}
		}
		th.Cancel()
		t.Fatal("event did not finish")
	}
	return monitorStage{
		watch: g.XGoFieldPtr,
		start: func(ready func() bool) { g.MainEntry(); run(start, ready) },
		press: func(key spx.Key) { run(keys[key], nil) },
	}
}

func TestMonitorBeforeAttachment(t *testing.T) {
	g := classes.New("Ball")
	ball := g.Sprites["Ball"]
	if g.XGoFieldPtr("score") != nil || ball.XGoFieldPtr("score") != nil {
		t.Fatal("unbound monitor returned a pointer")
	}
	gameScore, ballScore := 1, 2
	classes.Register(g, dynamic.NewInstance(nil, nil, nil, "score", &gameScore))
	classes.Register(ball, dynamic.NewInstance(nil, nil, nil, "score", &ballScore))
	if g.XGoFieldPtr("score") != &gameScore || ball.XGoFieldPtr("score") != &ballScore {
		t.Fatal("monitor missed late attachment")
	}
}

func TestStageListMonitor(t *testing.T) {
	stage := loadMonitorStage(t, "StageListMonitor")
	items := stage.watch("items").(*spx.List)
	empty := stage.watch("empty").(*spx.List)
	// onStart keeps polling the keyboard after the list is populated.
	stage.start(func() bool { return items.Len() == 10007 })
	if items.Len() != 10007 || items.At(0).String() != "苹果" || items.At(10006).Int() != 10007 || empty.Len() != 0 {
		t.Fatalf("unexpected initial lists, lengths %d and %d", items.Len(), empty.Len())
	}
	stage.press(spx.KeyA)
	if items.Len() != 10008 || items.At(10007).String() != "added" {
		t.Fatal("append did not update list monitor")
	}
	stage.press(spx.KeyR)
	if items.At(0).String() != "changed" {
		t.Fatal("replace did not update list monitor")
	}
	stage.press(spx.KeyD)
	if items.Len() != 10007 || items.At(0).Float() != 1.23456789 {
		t.Fatal("delete did not update list monitor")
	}
	stage.press(spx.KeyC)
	if items.Len() != 0 || items != stage.watch("items") {
		t.Fatal("clear lost the original list monitor")
	}
}

func TestStageMonitorSlider(t *testing.T) {
	stage := loadMonitorStage(t, "StageMonitorSlider")
	score := stage.watch("score").(*int)
	amount := stage.watch("amount").(*float64)
	dynamic := stage.watch("dynamic").(*any)
	stage.start(nil)
	if *score != 25 || *amount != 0.25 || *dynamic != "hello" {
		t.Fatal("initial monitor values", *score, *amount, *dynamic)
	}
	stage.press(spx.KeyO)
	if *score != 200 {
		t.Fatalf("score after key O = %d, want 200", *score)
	}
	*score, *amount, *dynamic = 90, 0.75, "edited"
	stage.press(spx.KeyR)
	if *score != 25 || *amount != 0.25 || *dynamic != "hello" {
		t.Fatalf("monitor reset got %d, %g, %v", *score, *amount, *dynamic)
	}
}

func TestParallelListMonitors(t *testing.T) {
	stage := bindMonitorStage(t, map[string][]byte{"main.spx": []byte(`
var (
    a List = NewList(1)
    b List = NewList(2)
    calls int
)
func pair() (List, List) {
    calls++
    return NewList(3, 4), NewList(5, 6)
}
func first() *List { calls++; return &a }
onStart => { a, b = pair() }
onKey KeyA, => {
    a, b = b, a
    a.Append(7)
    b.Append(8)
}
onKey KeyB, => {
    *first() = b
    a.Set(0, 9)
    a.Append(0)
}
`)})
	a := stage.watch("a").(*spx.List)
	b := stage.watch("b").(*spx.List)
	stage.start(nil)
	if calls := *stage.watch("calls").(*int); calls != 1 || a.String() != "3 4" || b.String() != "5 6" {
		t.Fatalf("tuple assignment calls=%d a=%v b=%v", calls, a, b)
	}
	stage.press(spx.KeyA)
	if a.String() != "5 6 7" || b.String() != "3 4 8" {
		t.Fatalf("callback swap a=%v b=%v", a, b)
	}
	stage.press(spx.KeyB)
	if calls := *stage.watch("calls").(*int); calls != 2 || a.String() != "9 4 8 0" || b.String() != "9 4 8" {
		t.Fatalf("pointer assignment calls=%d a=%v b=%v", calls, a, b)
	}
}

func TestGroupCloneMonitors(t *testing.T) {
	s := loadClass(t, map[string][]byte{
		"main.spx": []byte("var Row []*Cell\n"),
		"Cell.spx": []byte("var (\nlevel int = 2\nvalues List = NewList(1)\n)\nvalues.Append(level)\n"),
	}, "")
	item := &classes.Sprite{Game: s.Game, Class: "Cell"}
	s.XGoSetGroup("Row", []spx.Sprite{item})
	item.Main()
	level := item.XGoFieldPtr("level").(*int)
	list := item.XGoFieldPtr("values").(*spx.List)
	if *level != 2 || list.Len() != 2 {
		t.Fatal("group item was not initialized")
	}
	*level = 9
	clone := &classes.Sprite{Game: s.Game, Class: "Cell"}
	clone.XGoCloneMain(item)
	v := clone.XGoFieldPtr("level").(*int)
	other := clone.XGoFieldPtr("values").(*spx.List)
	if *v != 9 || other.Len() != 3 || other.At(2).Int() != 9 {
		t.Fatalf("clone reset inherited fields %d %v", *v, other)
	}
	*v = 10
	other.Set(0, 7)
	if *level != 9 || list.Len() != 2 || list.At(0).Int() != 1 {
		t.Fatal("clone shares source monitor storage")
	}
}

// Both tests use the XGo hook from stage and sprite code. Only the desktop
// fixture has a zorder with a named monitor.
const widgetStage = `
func probeWidget(name string) string {
    m := getWidget(Monitor, "monitor-1")
    var widget Widget = m
    if widget.getName != name || !widget.visible { return "initial monitor" }
    widget.hide
    m.setXYpos 10, 20
    m.setSize 2
    if !Dragon.CheckWidget(m) { return "sprite lookup" }
    if !m.visible || m.xpos != 12 || m.ypos != 24 || m.size != 3 { return "stage state" }
    if widgetFailure(false) != "GetWidget: widget not found - Monitor-1" { return "missing name" }
    if widgetFailure(true) != "GetWidget: type mismatch - monitor-1" { return "type mismatch" }
    return ""
}
func widgetFailure(wrong bool) (msg any) {
    defer func(){ msg = recover() }()
    if wrong {
        getWidget(SpriteImpl, "monitor-1")
    } else {
        getWidget(Monitor, "Monitor-1")
    }
    return
}
`

const widgetSprite = `
func CheckWidget(first *Monitor) bool {
    m := getWidget(Monitor, "monitor-1")
    if m != first || m.visible || m.xpos != 10 || m.ypos != 20 || m.size != 2 { return false }
    m.show
    m.setXpos 8
    m.setYpos 18
    m.changeXpos 1
    m.changeYpos 2
    m.changeXYpos 3, 4
    m.changeSize 1
    return true
}
`

func TestWidgetLookup(t *testing.T) {
	monitor := new(spx.Monitor)
	monitor.Show()
	stage := loadClass(t, map[string][]byte{
		"main.spx":   []byte(widgetStage),
		"Dragon.spx": []byte(widgetSprite),
	}, `
func Probe() string { return stage.probeWidget("") }
`, func(b ixgo2.Bindings) {
		// Supply a single live object without loading the renderer. Unknown
		// names still go through the real lookup on the empty stage.
		key := spxPath + ".XgoGetWidget"
		h := b[key].(ixgo2.HostSpec)
		lookup := h.Invoke
		h.Invoke = func(f ixgo2.CallFrame) {
			if f.String(1) == "monitor-1" {
				f.SetAny(0, monitor)
				return
			}
			lookup(f)
		}
		b[key] = h
	})
	if problem := stage.call(t, "Probe").Text(); problem != "" {
		t.Fatal(problem)
	}
	if !monitor.Visible() || monitor.Xpos() != 12 || monitor.Ypos() != 24 || monitor.Size() != 3 {
		t.Fatal("script did not update the host monitor")
	}
}
