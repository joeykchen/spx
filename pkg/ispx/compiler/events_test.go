package compiler

import (
	"github.com/joeykchen/ixgo2/xgo/dynamic"
	"slices"
	"testing"

	"github.com/goplus/spx/v4"
	"github.com/goplus/spx/v4/pkg/ispx/classes"
	"github.com/goplus/spx/v4/pkg/ispx/internal/hostgen"
	ixgo2 "github.com/joeykchen/ixgo2/runtime"
)

type eventRecorder struct {
	spx.Sprite
	start func()
	test  func() bool
	body  func()
	msg   func(string, any)
	touch func(spx.Sprite)
	keys  []spx.Key
	key   func(spx.Key)
}

func (r *eventRecorder) OnStart(cb func())                                { r.start = cb }
func (r *eventRecorder) OnCond(pred func() bool, cb func())               { r.test, r.body = pred, cb }
func (r *eventRecorder) OnMsg__0(cb func(string, any))                    { r.msg = cb }
func (r *eventRecorder) OnKey__1(keys []spx.Key, cb func(spx.Key))        { r.keys, r.key = keys, cb }
func (r *eventRecorder) OnTouchStart__1(name string, cb func(spx.Sprite)) { r.touch = cb }

func TestEventBindings(t *testing.T) {
	b := hostgen.Bindings()
	var peers []any
	b[spxPath+".SavePeer"] = ixgo2.HostFunc[func(any)](func(f ixgo2.CallFrame) { peers = append(peers, f.Any(0)) })
	p := mustCompileGo(t, "event.go", `package main

import "github.com/goplus/spx/v4"

type Peer struct {
	spx.SpriteImpl
	name string
}

func (p *Peer) Name() string { return p.name }

var got int

func Register(native any) {
	s := new(spx.SpriteImpl)
	s.XgoAttach(native, false)
	n := 0
	s.OnStart(func() { n++ })
	s.OnCond(func() bool { return n == 1 }, func() { n++ })
	s.OnKey__1([]spx.Key{3, 4}, func(key spx.Key) { n += int(key) })
	s.OnMsg__0(func(name spx.MsgName, data any) {
		if name == "abc" {
			n += data.(int)
		}
	})
	clone := &Peer{name: "same name"}
	s.OnTouchStart__1("peer", func(peer spx.Sprite) {
		if peer == nil {
			got = -1
		} else if peer == clone && peer.Name() == clone.name {
			got = n
		} else {
			got = -2
		}
	})
	spx.SavePeer(clone)
}
func Read() int { return got }
`, b)
	i := newScript(t, p)
	register := bindScript(t, i, "Register")
	defer register.Release()
	read := bindScript(t, i, "Read")
	defer read.Release()
	a, z := new(eventRecorder), new(eventRecorder)
	for _, r := range []*eventRecorder{a, z} {
		if _, err := register.Call(ixgo2.Any(r)); err != nil {
			t.Fatal(err)
		}
	}
	a.start()
	if !a.test() || z.test() {
		t.Fatal("registration captured the wrong counter")
	}
	a.body()
	if a.test() || len(a.keys) != 2 || a.keys[1] != 4 {
		t.Fatal("condition or key list not preserved")
	}
	a.key(a.keys[1])
	a.msg("abc", 7)
	// The two instances have the same type and name. Only their identity differs.
	peer := func(value any) *classes.Sprite {
		s := new(classes.Sprite)
		classes.Model().Register(s, dynamic.NewInstance(value, nil, nil))
		return s
	}
	for _, tc := range []struct {
		peer spx.Sprite
		want int
	}{
		{peer(peers[1]), -2},
		{peer(peers[0]), 13},
		{nil, -1},
		{(*classes.Sprite)(nil), -1},
		{new(classes.Sprite), -1},
		{&struct{ spx.Sprite }{}, -1},
	} {
		a.touch(tc.peer)
		if got, err := read.Call(); err != nil || got.Int() != tc.want {
			t.Fatalf("touch(%T) got %v, %v, want %d", tc.peer, got, err, tc.want)
		}
	}
}

func TestEventPayloadRoundTrip(t *testing.T) {
	p := mustCompile(t, map[string][]byte{
		"main.spx": []byte(`
var result string
type Note struct{ Text string }
saved := &Note{Text:"from script"}
onMsg (msg, data) => {
    if msg == "actor" {
        if peer, ok := data.(*Cat); ok && peer == Cat { result += "actor " }
    }
    if msg == "list" {
        if items, ok := data.(List); ok && items.Len() == 2 && items.At(1).Int() == 5 { result += "list " }
    }
    if msg == "color" {
        if c, ok := data.(Color); ok && c == HSB(30,80,90) { result += "color " }
    }
    if msg == "custom" {
        if item, ok := data.(*Note); ok && item == saved && item.Text == "from script" { result += "custom " }
    }
    if msg == "empty" && any(data) == nil { result += "nil " }
}
broadcastAndWait "actor", Cat
broadcast "list", NewList(4,5)
broadcast "color", HSB(30,80,90)
broadcast "custom", saved
broadcast "empty", nil
`),
		"Cat.spx": []byte(`
onCloned data => {
    if value, ok := data.(Value); ok && value.Int() == 3 { result += "clone" }
}
clone NewValue(3)
`),
	})
	// Capture the engine calls and deliver the retained callbacks later.
	// All generated script wrappers and argument conversions stay in place.
	var message, cloned ixgo2.HostCallback
	var actor any
	var pending []func()
	q := reload(t, p, func(b ixgo2.Bindings) {
		b[spxPath+".XgoIEventSinksOnMsg__0"] = ixgo2.HostFunc[func(any, func(string, any))](func(f ixgo2.CallFrame) {
			message = f.Callback(1)
		})
		b[spxPath+".XgoSpriteOnCloned__1"] = ixgo2.HostFunc[func(any, func(any))](func(f ixgo2.CallFrame) {
			cloned = f.Callback(1)
		})
		send := ixgo2.HostFunc[func(any, string, any)](func(f ixgo2.CallFrame) {
			name, payload := f.String(1), f.Any(2)
			switch name {
			case "actor":
				actor = payload
			case "color":
				if payload != spx.HSB(30, 80, 90) {
					t.Errorf("color entered host as %T", payload)
				}
			case "list":
				if _, ok := payload.(spx.List); !ok {
					t.Errorf("list entered host as %T", payload)
				}
			}
			pending = append(pending, func() { message(ixgo2.String(name), ixgo2.Any(payload)) })
		})
		b[spxPath+".XgoGameBroadcastAndWait__1"] = send
		b[spxPath+".XgoGameBroadcast__1"] = send
		b[spxPath+".XgoSpriteImplClone__1"] = ixgo2.HostFunc[func(any, any)](func(f ixgo2.CallFrame) {
			payload := f.Any(1)
			if value, ok := payload.(spx.Value); !ok || value.Int() != 3 {
				t.Errorf("clone entered host as %T", payload)
			}
			pending = append(pending, func() { cloned(ixgo2.Any(payload)) })
		})
	})
	g := mustGame(t, q)
	g.MainEntry()
	g.Original("Cat").Main()
	if actor != g.Original("Cat") {
		t.Fatalf("actor entered host as %T", actor)
	}
	for _, deliver := range pending {
		deliver()
	}
	if got := *g.XGoFieldPtr("result").(*string); got != "actor list color custom nil clone" {
		t.Fatalf("received typed payloads %q, want actor list color custom nil clone", got)
	}
}

func TestNilEventCallbacks(t *testing.T) {
	p := mustCompileGo(t, "event.go", `package main
import "github.com/goplus/spx/v4"

func Register(native any, empty bool) {
	s := new(spx.SpriteImpl)
	s.XgoAttach(native, false)
	s.OnStart(nil)
	s.OnCond(nil, nil)
	if empty {
		s.OnKey__1([]spx.Key{}, nil)
	} else {
		s.OnKey__1(nil, nil)
	}
	s.OnTouchStart__1("peer", nil)
}
`, hostgen.Bindings())
	i := newScript(t, p)
	register := bindScript(t, i, "Register")
	defer register.Release()
	sink := &eventRecorder{start: func() {}, body: func() {}, test: func() bool { return true }, key: func(spx.Key) {}, touch: func(spx.Sprite) {}}
	if _, err := register.Call(ixgo2.Any(sink), ixgo2.Bool(false)); err != nil {
		t.Fatal(err)
	}
	if sink.start != nil || sink.test != nil || sink.body != nil || sink.key != nil || sink.touch != nil {
		t.Fatal("typed nil callback was wrapped")
	}
	if sink.keys != nil {
		t.Fatal("nil key list was converted to an empty slice")
	}
	if _, err := register.Call(ixgo2.Any(sink), ixgo2.Bool(true)); err != nil {
		t.Fatal(err)
	}
	if sink.keys == nil || len(sink.keys) != 0 {
		t.Fatal("empty key list was not preserved")
	}
}

type eventProbe struct {
	eventRecorder
	start, click          []func()
	keysClick, touchClick func()
	backdrop              func(string)
	clone                 func(any)
	timer, swipe          func()
	seconds, direction    float64
	names                 []string
	filtered              func()
}

func (p *eventProbe) OnStart(run func())                   { p.start = append(p.start, run) }
func (p *eventProbe) OnClick(run func())                   { p.click = append(p.click, run) }
func (p *eventProbe) OnKey__2(_ []spx.Key, run func())     { p.keysClick = run }
func (p *eventProbe) OnTouchStart__0(_ string, run func()) { p.touchClick = run }

func (p *eventProbe) OnBackdrop__0(run func(string))         { p.backdrop = run }
func (p *eventProbe) OnCloned__1(run func(any))              { p.clone = run }
func (p *eventProbe) OnAnyKey(run func(spx.Key))             { p.key = run }
func (p *eventProbe) OnTimer(sec float64, run func())        { p.seconds, p.timer = sec, run }
func (p *eventProbe) OnSwipe__0(dir float64, run func())     { p.direction, p.swipe = dir, run }
func (p *eventProbe) OnTouchStart__2(_ []string, run func()) { p.filtered = run }
func (p *eventProbe) OnTouchStart__3(names []string, run func(spx.Sprite)) {
	p.names, p.touch = names, run
}

// Only substitute the event sink. The original registration wrappers retain
// real script closures and use the same argument conversions as the engine.
func eventStage(t *testing.T, script, bind string) (classStage, *eventProbe, *int) {
	t.Helper()
	s := loadClass(t, map[string][]byte{"main.spx": []byte(script)}, `
func Attach(v any){any(&stage.Game).(interface{XgoAttach(any)}).XgoAttach(v)}
`+bind)
	r := new(eventProbe)
	s.call(t, "Attach", ixgo2.Any(r))
	return s, r, s.XGoFieldPtr("total").(*int)
}

func TestEventSharedLocals(t *testing.T) {
	s, probe, total := eventStage(t, `
var total int
func bind(n int) {
    x := n
    onStart => { x++; n++ }
    onClick => { total = 10*x+n }
    x+=2
}
`, `func Bind(n int){stage.bind(n)}`)
	s.call(t, "Bind", ixgo2.Int(1))
	s.call(t, "Bind", ixgo2.Int(4))
	for _, step := range []struct{ i, want int }{{0, 42}, {1, 75}, {0, 53}} {
		probe.start[step.i]()
		probe.click[step.i]()
		if *total != step.want {
			t.Fatalf("bound callback %d read %d, want %d", step.i, *total, step.want)
		}
	}
}

func TestEventNestedRegistration(t *testing.T) {
	s, probe, total := eventStage(t, `
var total int
func bind() {
    n := 0
    onCond n>=2, => { n--; total = n }
    onKey [KeyUp, KeyDown], key => {
        step := 1
        if key == KeyUp { step = 3 }
        onClick => { n+=step; step++ }
    }
}
`, `func Bind(){stage.bind()}`)
	s.call(t, "Bind")
	probe.key(spx.KeyDown)
	probe.key(spx.KeyUp)
	probe.click[0]()
	if probe.test() {
		t.Fatal("key callbacks share a local")
	}
	probe.click[1]()
	if !probe.test() {
		t.Fatal("condition missed captured update")
	}
	probe.body()
	if *total != 3 {
		t.Fatalf("condition action read %d, want 3", *total)
	}
	probe.click[0]()
	probe.body()
	if *total != 4 {
		t.Fatalf("nested callback lost previous increment, got %d", *total)
	}
}

func TestEventRepeatIteration(t *testing.T) {
	s, probe, total := eventStage(t, `
var total int
func bind() {
    count := 0
    repeat 2, => {
        count++
        local := count
        onClick => { total=local; local+=2 }
    }
}
`, `func Bind(){stage.bind()}`)
	s.call(t, "Bind")
	for i := range 4 {
		probe.click[i%2]()
		if *total != i+1 {
			t.Fatalf("iteration %d read %d", i, *total)
		}
	}
}

func TestEventReentry(t *testing.T) {
	s, probe, total := eventStage(t, `
var total int
func bind() {
    count := 0
    onClick => {
        count++
        local := count
        repeat 1, => { total = 10*local + count }
    }
}
`, `func Bind(){stage.bind()}`)
	s.call(t, "Bind")
	var nested bool
	s.inst.SetFuncHookFor([]string{"Repeat"}, func(ixgo2.DebugInfo) {
		if !nested {
			nested = true
			probe.click[0]()
			if *total != 22 {
				t.Errorf("nested callback read %d", *total)
			}
		}
	}, nil)
	probe.click[0]()
	if *total != 12 {
		t.Fatalf("outer callback read %d", *total)
	}
}

func TestEventArguments(t *testing.T) {
	g := loadClass(t, map[string][]byte{"main.spx": []byte(`
var (
  total int
  label string
  payload any
)
`), "Ball.spx": nil, "Tile.spx": nil, "Watcher.spx": []byte(`
onMsg (msg,data) => { label=msg; payload=data }
onCloned data => { payload=data }
onBackdrop name => { label=name }
onAnyKey key => { if key==KeySpace {total++} }
onTimer 1.5, => {total+=2}
onSwipe Right, => {total+=4}
onTouchStart ["Ball","Tile"], => {total+=8}
onTouchStart ["Tile","Ball"], other => {
    if other==Ball {total+=16}
    payload=other
}
`)}, `
func Attach(v any){any(&stage.Watcher.SpriteImpl).(interface{XgoAttach(any,bool)}).XgoAttach(v,false)}
func Peer() any {return stage.payload.(interface{XgoNative()any}).XgoNative()}
`)
	sink := new(eventProbe)
	g.call(t, "Attach", ixgo2.Any(sink))
	g.Original("Watcher").Main()
	label := g.XGoFieldPtr("label").(*string)
	payload := g.XGoFieldPtr("payload").(*any)
	total := g.XGoFieldPtr("total").(*int)
	for _, data := range []any{42, nil, "payload", new(int)} {
		sink.msg("announce", data)
		if *label != "announce" || *payload != data {
			t.Fatalf("message %q %v", *label, *payload)
		}
	}
	sink.clone(false)
	sink.backdrop("scene")
	if *label != "scene" || *payload != false {
		t.Fatal("backdrop or clone payload")
	}
	if sink.seconds != 1.5 || sink.direction != spx.Right || !slices.Equal(sink.names, []string{"Tile", "Ball"}) {
		t.Fatalf("filters %v %v %v", sink.seconds, sink.direction, sink.names)
	}
	sink.key(spx.KeySpace)
	sink.timer()
	sink.swipe()
	sink.filtered()
	ball := g.Original("Ball")
	sink.touch(ball)
	clone := g.NewWork(ball.XGoClassName())
	clone.XGoCloneMain(ball)
	sink.touch(clone)
	if *total != 31 || g.call(t, "Peer").Interface() != clone {
		t.Fatalf("callback count %d or clone identity mismatch", *total)
	}
}

func TestControlParameterLifetime(t *testing.T) {
	s := loadClass(t, map[string][]byte{
		"main.spx": []byte(`
var (
    total int
    items List
)
func step(n int) int {
    repeat 1, => { items.Append(n + iround(1.0)) }
    return items.At(0).Int()
}
func bind(n int) {
    repeat 1, => { onStart => { total = n } }
}
`),
		"Marker.spx": []byte(`
onKey [KeyUp, KeyDown], key => { if key == KeyUp { total++ } }
onKey [KeyEnter, KeyS], => { total += 10 }
onTouchStart "Ball", => { total += 100 }
`),
		"Ball.spx": nil,
	}, `
func Attach(v any) {
    any(&stage.Game).(interface{XgoAttach(any)}).XgoAttach(v)
    any(&stage.Marker.SpriteImpl).(interface{XgoAttach(any,bool)}).XgoAttach(v,false)
}
func Register(n int) int {stage.bind(n); return stage.step(n)}
`)
	p := new(eventProbe)
	s.call(t, "Attach", ixgo2.Any(p))
	s.Original("Marker").Main()
	args := []ixgo2.Value{ixgo2.Int(4)}
	if got := s.call(t, "Register", args...).Int(); got != 5 {
		t.Fatal(got)
	}
	args[0] = ixgo2.Int(9)
	p.start[0]()
	total := s.XGoFieldPtr("total").(*int)
	if *total != 4 {
		t.Fatalf("delayed callback read %d, want 4", *total)
	}
	if !slices.Equal(p.keys, []spx.Key{spx.KeyUp, spx.KeyDown}) {
		t.Fatalf("keys = %v", p.keys)
	}
	p.key(spx.KeyDown)
	p.key(spx.KeyUp)
	p.keysClick()
	p.touchClick()
	if *total != 115 {
		t.Fatalf("event total %d, want 115", *total)
	}
}
