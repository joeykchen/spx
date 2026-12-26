package compiler

import (
	"io/fs"
	"maps"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/goplus/spx/v4"
	"github.com/goplus/spx/v4/pkg/ispx/classes"
	hostrt "github.com/goplus/spx/v4/pkg/ispx/internal/hostgen/runtime"
	ispx "github.com/goplus/spx/v4/pkg/ispx/runtime"
	ixgo2 "github.com/joeykchen/ixgo2/runtime"
	"github.com/joeykchen/ixgo2/xgo"
)

// Add test-only entry points for unexported class methods. The project
// sources, class bootstrap, image reload and event bindings stay intact.
type classStage struct {
	*classes.Game
	inst *ixgo2.Instance
}

func loadClass(t *testing.T, files map[string][]byte, bridge string, extra ...ispx.Registration) classStage {
	t.Helper()
	files = maps.Clone(files)
	files["test_entry.xgo"] = []byte(`package main
var stage *Game
func SetStage(g any) { stage=g.(*Game) }
` + bridge)
	p := mustCompile(t, files)
	register := append([]ispx.Registration{disableLoopYield}, extra...)
	q := reload(t, p, register...)
	i := newScript(t, q.Code)
	game, err := hostrt.XgoNewGame(i)
	if err != nil {
		t.Fatal(err)
	}
	s := classStage{Game: game, inst: i}
	s.call(t, "SetStage", ixgo2.Any(s.Data.(*classes.Instance).Self))
	s.MainEntry()
	return s
}

func (s classStage) call(t *testing.T, name string, args ...ixgo2.Value) ixgo2.Value {
	t.Helper()
	return callScript(t, s.inst, name, args...)
}

func TestClassRecompile(t *testing.T) {
	files := map[string][]byte{
		"main.spx": []byte("var total int = 3\nfunc adjust(n int) int { return n*2 + 1 }\n"),
		"Meter.spx": []byte(`func accumulate(n int) int {
	if n > 0 && n < 10 { total += adjust(n) } else { total -= 1 }
	return total
}`),
	}
	const bridge = `func Accumulate(n int) int { return stage.Meter.accumulate(n) }`
	first := loadClass(t, files, bridge)
	check := func(s classStage, n, want int) {
		t.Helper()
		if got := s.call(t, "Accumulate", ixgo2.Int(n)).Int(); got != want {
			t.Fatalf("accumulate(%d) = %d, want %d", n, got, want)
		}
	}
	check(first, 4, 12)
	check(first, 0, 11)
	files["Meter.spx"] = []byte("func accumulate(n int) int {\n")
	if _, err := Compile(files); err == nil || !strings.Contains(err.Error(), "Meter.spx") {
		t.Fatalf("bad edit: %v", err)
	}
	files["Meter.spx"] = []byte("func accumulate(n int) int { total *= n; return total }")
	next := loadClass(t, files, bridge)
	check(next, 4, 12)
	check(next, 2, 24)
	check(first, 2, 16)
}

func TestStageSpriteGroup(t *testing.T) {
	g := loadClass(t, map[string][]byte{
		"main.spx":  []byte("var Row []*Fruit\nfunc item(i int) *Fruit { return Row[i] }\n"),
		"Fruit.spx": []byte("var counter int\n"),
	}, `
var previous []*Fruit
func Keep() {previous=stage.Row}
func Native(v *Fruit) any{return any(v).(interface{XgoNative() any}).XgoNative()}
func Item(i int) any{return Native(stage.item(i))}
func First() any{return Native(previous[0])}
func Size() int{if stage.Row==nil{return -1};return len(stage.Row)}
`)
	// A group may exceed a single callback's budget, before scheduling starts.
	g.inst.SetCallbackYield(4096, func() bool { return false })
	if got := g.SPXGroupClass("Row"); got != "Fruit" {
		t.Fatalf("group class %q", got)
	}
	a, b := &classes.Sprite{Game: g.Game, Class: "Fruit"}, &classes.Sprite{Game: g.Game, Class: "Fruit"}
	g.SPXSetGroup("Row", []spx.Sprite{a, b})
	if a.Data == nil || b.Data == nil || a.Data == b.Data || a.Data == g.Sprites["Fruit"].Data {
		t.Fatal("stage item storage not independent")
	}
	for i, want := range []*classes.Sprite{a, b} {
		if got := g.call(t, "Item", ixgo2.Int(i)).Interface(); got != want {
			t.Fatalf("wrong group item at %d", i)
		}
	}
	g.call(t, "Keep")
	g.SPXSetGroup("Row", []spx.Sprite{b, a})
	if !slices.Equal(g.Group("Row"), []*classes.Sprite{b, a}) || g.call(t, "Item", ixgo2.Int(0)).Interface() != b || g.call(t, "First").Interface() != a || g.call(t, "Size").Int() != 2 {
		t.Error("reordered group did not replace the slice independently")
	}
	for _, index := range []int{-1, 2} {
		f := bindScript(t, g.inst, "Item")
		if _, err := f.Call(ixgo2.Int(index)); err == nil || !strings.Contains(err.Error(), "index out of range") {
			t.Errorf("item(%d): %v", index, err)
		}
		f.Release()
	}
	many := make([]spx.Sprite, 256)
	for i := range many {
		many[i] = &classes.Sprite{Game: g.Game, Class: "Fruit"}
	}
	g.SPXSetGroup("Row", many)
	if g.call(t, "Item", ixgo2.Int(len(many)-1)).Interface() != many[len(many)-1] {
		t.Fatal("large group was truncated")
	}
	g.SPXSetGroup("Row", nil)
	if len(g.Group("Row")) != 0 || g.call(t, "Size").Int() != 0 || g.call(t, "First").Interface() != a {
		t.Error("empty group must publish a fresh non-nil slice")
	}
}

func TestClassOverloads(t *testing.T) {
	var got []string
	game := []string{"SetWindowSize", "SetupPathFinder__0", "SetupPathFinder__1"}
	sprite := []string{
		"Move__1", "Move__0", "Move__0", "Move__0", "Play__0", "Play__1",
		"SetCostume__0", "SetCostume__2", "SetCostume__1", "SetCostume__3",
		"SetPenHue", "ChangePenHue", "SetPenShade", "ChangePenShade",
	}
	s := loadClass(t, map[string][]byte{"main.spx": []byte(`
setWindowSize 320, 240
setupPathFinder
setupPathFinder 100, 200, 2, 3, true, false
`), "Marker.spx": []byte(`
func Probe(i int, f float64) {
    move i
    move f
    move 2
    move 2.5
    play "pop"
    play "pop", true
    setCostume "a"
    setCostume i
    setCostume f
    setCostume Next
    setPenHue 42
    changePenHue 2
    setPenShade 42
    changePenShade 12
}
`)},
		`func Probe(){ stage.Marker.Probe(2,2.0) }`, func(b ixgo2.Bindings) {
			trace := func(receiver string, names []string) {
				for _, name := range names {
					key := spxPath + ".Xgo" + receiver + name
					h := b[key].(ixgo2.HostSpec)
					h.Invoke = func(ixgo2.CallFrame) { got = append(got, name) }
					b[key] = h
				}
			}
			trace("Game", game)
			trace("SpriteImpl", sprite)
		})
	s.call(t, "Probe")
	if want := slices.Concat(game, sprite); !slices.Equal(got, want) {
		t.Fatalf("overloads %v, want %v", got, want)
	}
}

func TestSpriteReferences(t *testing.T) {
	s := loadClass(t, map[string][]byte{
		"main.spx": []byte(`
func isOriginal(p Sprite) bool { return p == Marker }
func spriteName(p Sprite) string { return p.Name() }
func next() int { return Marker.Advance() }
`),
		"Marker.spx": []byte(`
var count int
func Advance() int { count++; return count }
func original() bool { return isOriginal(this) }
func label() string { return spriteName(this) }
`),
	}, `
func NextMarker() int{return stage.next()}
func Inspect(v any)(bool,string,int){
    marker:=v.(*Marker)
    return marker.original(),marker.label(),marker.Advance()
}
`)
	original := s.Sprites["Marker"]
	clone := &classes.Sprite{Game: s.Game, Class: original.Class}
	clone.SPXCloneMain(original)
	if s.call(t, "NextMarker").Int() != 1 {
		t.Fatal("first advance")
	}
	for _, sprite := range []*classes.Sprite{original, clone} {
		got := s.call(t, "Inspect", ixgo2.Any(sprite.Data.(*classes.Instance).Self)).Results()
		if got[0].Bool() != (sprite == original) || got[1].Text() != sprite.Name() {
			t.Fatal("sprite identity or name lost")
		}
		if sprite == clone && got[2].Int() != 1 {
			t.Fatal("clone inherited a later update")
		}
	}
	if s.call(t, "NextMarker").Int() != 3 {
		t.Fatal("clone shared original state")
	}
}

func TestClassStorage(t *testing.T) {
	p := mustCompile(t, map[string][]byte{
		"main.spx": []byte(`
var (
    total int
    items List = NewList(4, 5)
    v Value = NewValue(11)
)
total += v.Int()
items.append total
`),
		"Ball.spx": []byte(`
var (
score int = 10
bag List = NewList(7)
)
score++
bag.append score
`),
	})
	for _, program := range []*ispx.Program{p, reload(t, p)} {
		for range 2 {
			g := mustGame(t, program)
			total := g.SPXFieldPtr("total").(*int)
			list := g.SPXFieldPtr("items").(*spx.List)
			v := g.SPXFieldPtr("v").(*any)
			if *total != 0 || list.Len() != 0 || *v != nil || g.SPXFieldPtr("missing") != nil {
				t.Fatal("uninitialized stage leaked state")
			}
			*total = 2
			g.MainEntry()
			if *total != 13 || list.Len() != 3 || list.At(2).Int() != 13 || *v != 11 {
				t.Fatal(*total, list, *v)
			}
			ball := g.Sprites["Ball"]
			score := ball.SPXFieldPtr("score").(*int)
			bag := ball.SPXFieldPtr("bag").(*spx.List)
			ball.Main()
			if *score != 11 || bag.Len() != 2 {
				t.Fatal(*score, bag)
			}
			*score = 41
			child := &classes.Sprite{Game: g, Class: "Ball"}
			child.SPXCloneMain(ball)
			cloneBag := child.SPXFieldPtr("bag").(*spx.List)
			cloneBag.Set(0, 99)
			if *child.SPXFieldPtr("score").(*int) != 42 || *score != 41 ||
				cloneBag.Len() != 3 || cloneBag.At(2).Int() != 42 || bag.Len() != 2 || bag.At(0).Int() != 7 {
				t.Fatal(*score, bag, cloneBag)
			}
		}
	}
}

func TestClassLanguage(t *testing.T) {
	p := mustCompile(t, map[string][]byte{
		"main.spx": []byte(`
var total int
func accumulate(values []int) {
    seen:=make(map[int]bool)
    for _,v:=range values {
        if !seen[v] {
            seen[v]=true
            defer func() { total = total*10 + twice(v) }()
        }
    }
}
accumulate []int{1,2,1,3}
`),
		"helpers.xgo": []byte(`package main
import "example.test/scale"
func twice(n int) int { return scale.By(n, 2) }
`),
	}, WithHost(func(h *xgo.Host) {
		// A reload must retain the dependency without registering it again.
		h.Frontend.SourceDirs = map[string]fs.FS{
			"example.test/scale": fstest.MapFS{
				"scale.go": {Data: []byte("package scale\nfunc By(n, factor int) int { return n * factor }")},
			},
		}
	}))
	for _, program := range []*ispx.Program{p, reload(t, p)} {
		g := mustGame(t, program)
		g.MainEntry()
		if got := *g.SPXFieldPtr("total").(*int); got != 642 {
			t.Fatal(got)
		}
	}
}

func TestBuildSpriteDragMode(t *testing.T) {
	mustCompile(t, map[string][]byte{
		"main.spx": []byte(""),
		"Tile.spx": []byte(`setDragMode Draggable
onKey KeySpace, => {
	setDragMode NotDraggable
}
`),
	})
}
