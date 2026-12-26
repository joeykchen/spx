package classes

import (
	"reflect"
	"strconv"
	"testing"

	"github.com/goplus/spx/v4"
	coreproject "github.com/goplus/spx/v4/internal/core/project"
)

// Keep the generated class hooks in sync with each optional engine contract.
var (
	_ coreproject.DynamicSprite[spx.Sprite] = (*Sprite)(nil)
	_ coreproject.DynamicGroups[spx.Sprite] = (*Game)(nil)
	_ coreproject.DynamicFields             = (*Game)(nil)
	_ coreproject.DynamicFields             = (*Sprite)(nil)
)

func TestInstanceLifecycle(t *testing.T) {
	g := NewWithInstances("Ball")
	original := g.Sprites["Ball"]
	entries := 0
	g.Data = NewInstance(g, func() { entries++ }, nil, "Ball", &entries)
	g.MainEntry()
	if entries != 1 || g.SPXFieldPtr("Ball") != original {
		t.Fatal("missing entry or sprite shadowed by a variable")
	}
	var attach func(*Sprite, int)
	attach = func(s *Sprite, n int) {
		s.Data = NewInstance(s, func() { n++ }, func(next any) {
			child := next.(*Sprite)
			if child.Data != nil {
				t.Fatal("clone inherited source data")
			}
			attach(child, n)
		}, "n", &n)
	}
	attach(original, 6)
	original.Main()
	first := &Sprite{Game: g, Data: original.Data}
	run := func(fn func()) { fn() }
	native := func() { t.Fatal("mounted clone ran native initialization") }
	coreproject.CloneMain[spx.Sprite](first, original, run, native)
	second := &Sprite{Game: g, Data: first.Data}
	coreproject.CloneMain[spx.Sprite](second, first, run, native)
	for i, s := range []*Sprite{original, first, second} {
		if s.Data.(*Instance).Self != s || *s.SPXFieldPtr("n").(*int) != 7+i {
			t.Fatal("wrong identity, source or callback ordering")
		}
	}
}

func TestInstanceOverrides(t *testing.T) {
	g := NewWithInstances("Ball")
	s := g.Sprites["Ball"]
	unexpected := func() { t.Fatal("invoked default callback") }
	n := 0
	g.Data = NewInstance(g, unexpected, nil, "n", &n)
	s.Data = NewInstance(s, unexpected, func(any) { unexpected() }, "n", &n)
	lookup := g.Lookup
	g.Entry = func(*Game) { n++ }
	g.Bind = func(*Sprite, *Sprite) { n++ }
	g.Lookup = func(*Sprite, string) (any, bool) { return nil, false }
	g.MainEntry()
	s.Main()
	child := &Sprite{Game: g, Data: s.Data}
	child.SPXCloneMain(s)
	if n != 3 || child.Data != nil || g.SPXFieldPtr("n") != nil || s.SPXFieldPtr("n") != nil {
		t.Fatal("custom callbacks must replace the corresponding defaults")
	}
	g.Lookup = lookup
	if g.SPXFieldPtr("n") != &n || s.SPXFieldPtr("n") != &n {
		t.Fatal("custom lookup changed registered fields")
	}
}

func TestInstanceFields(t *testing.T) {
	for _, n := range []int{4, 32} {
		g := NewWithInstances()
		var first, last int
		fields := []any{"n", &first, "missing", (*int)(nil), "invalid", 10, "n", &last}
		for i := 4; i < n; i++ {
			fields = append(fields, strconv.Itoa(i), new(int))
		}
		g.Data = NewInstance(nil, nil, nil, fields...)
		clear(fields)
		if g.SPXFieldPtr("n") != &last || g.SPXFieldPtr("missing") != nil || g.SPXFieldPtr("invalid") != nil {
			t.Fatalf("invalid address table for %d fields", n)
		}
	}
}

func TestMainAndCloneState(t *testing.T) {
	g := New("button", "pen")
	if len(g.order) != 2 || g.order[0] != g.Sprites["button"] || g.order[1] != g.Sprites["pen"] {
		t.Fatal("class registration order changed")
	}
	var entries int
	g.Entry = func(game *Game) {
		entries++
		if game != g {
			t.Fatal("game instance changed")
		}
	}
	g.MainEntry()
	if entries != 1 {
		t.Fatalf("got %d entries", entries)
	}
	original := g.Sprites["button"]
	count := 41
	original.Data = &count
	g.Bind = func(s, source *Sprite) {
		if s.Game != g || s.SPXClassName() != "button" {
			t.Fatal("missing class or owner")
		}
		if source == nil {
			if s != original || s.Data != &count {
				t.Fatal("original storage changed")
			}
			return
		}
		if s.Data != nil || s == source {
			t.Fatal("clone reused source storage")
		}
		n := *source.Data.(*int) + 1
		s.Data = &n
	}
	original.Main()
	clone := &Sprite{Game: g, Class: original.Class, Data: original.Data}
	clone.SPXCloneMain(original)
	child := &Sprite{Game: g, Class: clone.Class, Data: clone.Data}
	child.SPXCloneMain(clone)
	if count != 41 || *clone.Data.(*int) != 42 || *child.Data.(*int) != 43 {
		t.Fatal("clone data must be independent and descend from the immediate source")
	}
}

func TestMonitorBindingsStayLive(t *testing.T) {
	g := New("pen")
	var fps float64
	var x int
	var value spx.Value
	var list spx.List
	g.Lookup = func(s *Sprite, name string) (any, bool) {
		if s == nil {
			switch name {
			case "fps":
				return &fps, true
			case "items":
				return &list, true
			case "value":
				return &value, true
			case "bad":
				return 0, true
			}
		} else if s == g.Sprites["pen"] && name == "x" {
			return &x, true
		}
		return nil, false
	}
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

func TestStaticFieldLookupInsidePrivateStorage(t *testing.T) {
	var outer struct{ hidden struct{ Count int } }
	target := reflect.ValueOf(&outer).Elem().Field(0)
	if got := coreproject.FindFieldPtr(target, "Count", 0); got != &outer.hidden.Count {
		t.Fatalf("wrong static field pointer: %v", got)
	}
}
