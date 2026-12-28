package classes

import (
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/goplus/spx/v4"
	coreproject "github.com/goplus/spx/v4/internal/core/project"
	"github.com/joeykchen/ixgo2/xgo/dynamic"
)

// Check the optional loader hooks against the generated host at compile time.
var (
	_ coreproject.DynamicFields             = (*Game)(nil)
	_ coreproject.DynamicFields             = (*Sprite)(nil)
	_ coreproject.DynamicSprite[spx.Sprite] = (*Sprite)(nil)
	_ coreproject.DynamicGroups[spx.Sprite] = (*Game)(nil)
)

func TestInstanceLifecycle(t *testing.T) {
	g := New("Ball", "Pen")
	original := g.Sprites["Ball"]
	if len(g.order) != 2 || g.order[0] != original || g.order[1] != g.Sprites["Pen"] {
		t.Fatal("class registration order changed")
	}
	entries := 0
	g.Data = dynamic.NewInstance(g, func() { entries++ }, nil, "Ball", &entries)
	g.MainEntry()
	if entries != 1 || g.XGoFieldPtr("Ball") != original {
		t.Fatal("missing entry or sprite shadowed by a variable")
	}
	var attach func(*Sprite, int)
	attach = func(s *Sprite, n int) {
		s.Data = dynamic.NewInstance(s, func() {
			if s.Game != g || s.XGoClassName() != "Ball" {
				t.Fatal("missing class or owner")
			}
			n++
		}, func(next any) {
			child := next.(*Sprite)
			if child.Data != nil || child == s {
				t.Fatal("clone inherited source data")
			}
			attach(child, n)
		}, "n", &n)
	}
	attach(original, 6)
	original.Main()
	first := &Sprite{Game: g, Class: original.Class, Data: original.Data}
	first.XGoCloneMain(original)
	second := &Sprite{Game: g, Class: first.Class, Data: first.Data}
	second.XGoCloneMain(first)
	for i, s := range []*Sprite{original, first, second} {
		if s.IXGoScriptObject() != s || *s.XGoFieldPtr("n").(*int) != 7+i {
			t.Fatal("wrong identity, source or callback ordering")
		}
	}
}

func TestInstanceReplacement(t *testing.T) {
	g := New("Ball")
	s := g.Sprites["Ball"]
	unexpected := func() { t.Fatal("invoked replaced instance") }
	n := 0
	original := dynamic.NewInstance(s, unexpected, func(any) { unexpected() }, "n", &n)
	Register(g, original)
	Register(s, original)
	Register(g, dynamic.NewInstance(g, func() { n++ }, nil))
	Register(s, dynamic.NewInstance(s, func() { n++ }, func(target any) {
		Register(target, dynamic.NewInstance(target, func() { n++ }, nil))
	}))
	g.MainEntry()
	s.Main()
	child := &Sprite{Game: g, Data: original}
	child.XGoCloneMain(s)
	if n != 3 || child.IXGoScriptObject() != child || g.XGoFieldPtr("n") != nil || s.XGoFieldPtr("n") != nil {
		t.Fatal("replacement must cover entry, clone, identity and fields")
	}
	Register(s, original)
	if s.XGoFieldPtr("n") != &n {
		t.Fatal("replacement changed the original field storage")
	}
	Register(s, dynamic.NewInstance(s, unexpected, nil))
	child.XGoCloneMain(s)
	if child.Data != nil {
		t.Fatal("unsupported clone reused data")
	}
	Register(s, nil)
	s.Main()
	child.Data = original
	child.XGoCloneMain(s)
	if child.Data != nil || s.IXGoScriptObject() != nil || s.XGoFieldPtr("n") != nil {
		t.Fatal("detached source leaked into clone")
	}
}

func TestInstanceFields(t *testing.T) {
	for _, n := range []int{4, 32} {
		g := New()
		var first, last int
		fields := []any{"n", &first, "missing", (*int)(nil), "invalid", 10, "n", &last}
		for i := 4; i < n; i++ {
			fields = append(fields, strconv.Itoa(i), new(int))
		}
		g.Data = dynamic.NewInstance(nil, nil, nil, fields...)
		clear(fields)
		if g.XGoFieldPtr("n") != &last || g.XGoFieldPtr("missing") != nil || g.XGoFieldPtr("invalid") != nil {
			t.Fatalf("invalid address table for %d fields", n)
		}
	}
}

func TestMonitorBindingsStayLive(t *testing.T) {
	g := New("pen")
	var fps float64
	var x int
	var value spx.Value
	var list spx.List
	Register(g, dynamic.NewInstance(g, nil, nil, "fps", &fps, "items", &list, "value", &value, "bad", 0))
	pen := g.Sprites["pen"]
	Register(pen, dynamic.NewInstance(pen, nil, nil, "x", &x))
	game := reflect.ValueOf(g).Elem()
	target := coreproject.FindFieldPtr(game, "pen", 0)
	if target != g.Sprites["pen"] {
		t.Fatal("wrong monitor target")
	}
	sprite := reflect.ValueOf(target).Elem()
	setFPS := coreproject.ResolveMemberNumberSetter(game, "fps", 1)
	setX := coreproject.ResolveMemberNumberSetter(sprite, "x", 2)
	readX := coreproject.ResolveMemberValueEval(sprite, "x", 2)
	readList := coreproject.ResolveMemberValueEval(game, "items", 1)
	readValue := coreproject.ResolveMemberValueEval(game, "value", 1)
	if setFPS == nil || setX == nil || readX == nil || readValue == nil || readList == nil {
		t.Fatal("monitor did not bind")
	}
	if !setFPS(60.25) || fps != 60.25 || !setX(12) || x != 12 {
		t.Fatal("slider update did not reach typed storage")
	}
	x = 27
	list = spx.NewList(1, 2)
	value = spx.NewValue(37)
	items := readList().(spx.List)
	if readX() != 27 || readValue().(spx.Value).Int() != 37 || items.Len() != 2 {
		t.Fatal("bound monitor returned stale data")
	}
	for _, name := range []string{"Data", "Lookup", "missing", "bad"} {
		if ptr := coreproject.FindFieldPtr(game, name, 0); ptr != nil {
			t.Fatalf("unexpected field %q = %v", name, ptr)
		}
	}
}

func TestMonitorDoesNotWaitForFrames(t *testing.T) {
	g := New("Pen")
	v := reflect.ValueOf(g).Elem()
	for _, name := range []string{"WaitNextFrame", "waitNextFrame"} {
		if coreproject.ResolveMemberValueEval(v, name, 0) != nil {
			t.Fatalf("monitor can schedule a frame through %q", name)
		}
	}
	// The restriction applies to methods only. Explicit variables still win.
	value := 17
	Register(g, dynamic.NewInstance(g, nil, nil, "waitNextFrame", &value))
	if read := coreproject.ResolveMemberValueEval(v, "waitNextFrame", 1); read == nil || read() != value {
		t.Fatal("monitor lost a variable named waitNextFrame")
	}
}

func TestStaticFieldLookupInsidePrivateStorage(t *testing.T) {
	var outer struct{ hidden struct{ Count int } }
	target := reflect.ValueOf(&outer).Elem().Field(0)
	if got := coreproject.FindFieldPtr(target, "Count", 0); got != &outer.hidden.Count {
		t.Fatalf("wrong static field pointer: %v", got)
	}
}

// Enumerate the native API independently of the player generator. Binding a
// getter must never invoke it, since some getters need a running engine.
func TestPlayerProperties(t *testing.T) {
	// Enumerate promoted methods with a receiver, then bind through the
	// interface field used by Game.Camera. No getter needs to run.
	var camera spx.Camera = new(struct{ spx.Camera })
	for _, tc := range []struct{ api, target any }{
		{new(spx.Game), new(Game)},
		{camera, &camera},
		{new(spx.SpriteImpl), new(Sprite)},
		{new(spx.List), new(spx.List)},
		{new(spx.Value), new(spx.Value)},
	} {
		api := reflect.TypeOf(tc.api)
		v := reflect.ValueOf(tc.target).Elem()
		for i := range api.NumMethod() {
			m := api.Method(i)
			if !coreproject.IsMonitorGetter(m.Name, m.Type.NumIn()-1, m.Type.NumOut()) {
				continue
			}
			if coreproject.ResolveMemberValueEval(v, m.Name, 0) == nil {
				t.Errorf("missing getter %T.%s", tc.target, m.Name)
			}
		}
	}
}

type propertyTarget struct {
	x     float64
	reads int
}

func (p *propertyTarget) Xpos() float64 {
	p.reads++
	return p.x
}

func TestPlayerPropertyBinding(t *testing.T) {
	var p propertyTarget
	v := reflect.ValueOf(&p).Elem()
	alias := coreproject.ResolveMemberTextEval(v, "xpos", 0)
	explicit := coreproject.ResolveMemberTextEval(v, "Xpos", 0)
	if alias == nil || explicit == nil || coreproject.ResolveMemberValueEval(v, "Ypos", 0) != nil {
		t.Fatal("wrong property set")
	}
	if text, raw := explicit(); !strings.HasPrefix(text, "0x") || raw != nil || p.reads != 0 {
		t.Fatalf("explicit method invoked: %q %v (%d reads)", text, raw, p.reads)
	}
	p.x = 9.126
	if text, raw := alias(); text != "9.13" || raw != p.x || p.reads != 1 {
		t.Fatalf("stale property: %q %v (%d reads)", text, raw, p.reads)
	}
	g := New("pen")
	pen := g.Sprites["pen"]
	x := 42
	Register(pen, dynamic.NewInstance(pen, nil, nil, "xpos", &x))
	if read := coreproject.ResolveMemberValueEval(reflect.ValueOf(pen).Elem(), "xpos", 2); read == nil || read() != x {
		t.Fatal("getter shadowed a script field")
	}
}
