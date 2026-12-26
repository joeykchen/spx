package compiler

import (
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/goplus/spx/v4"
	"github.com/goplus/spx/v4/pkg/ispx/internal/hostgen"
	ispx "github.com/goplus/spx/v4/pkg/ispx/runtime"
	sc "github.com/goplus/spx/v4/pkg/scratchcompat"
	ixgo2 "github.com/joeykchen/ixgo2/runtime"
)

const valueScript = `package main

import (
	"github.com/goplus/spx/v4"
	"github.com/goplus/spx/v4/pkg/scratchcompat"
)

func Particles() float64 {
	particles := spx.NewList(1, 5, 2, 8)
	gas := spx.NewList("", 1, 2, 3)
	colours := spx.NewList("7.5", 21, 43, 64, 255)
	var swap spx.Value
	if swap.Raw()!=nil || swap.Float()!=0 || !gas.Contains(particles.At(-100)) { return -1 }
	if !gas.Contains(particles.At(0)) || gas.Contains(particles.At(1)) { return -2 }
	swap.Set(particles.At(0))
	particles.Set(0, particles.At(1))
	particles.Set(1, swap)
	if !scratchcompat.Equal(particles.At(0),"5") || scratchcompat.Compare(particles.At(1), 2) != -1 { return -3 }
	if scratchcompat.Rand(swap, "1") != 1 || !spx.Equal(swap,1) { return -4 }
	return colours.At(particles.At(1).Int()-1).Float()
}

type Actor struct { Items spx.List; Score spx.Value }
func Watch() any {
	a:=new(Actor)
	first:=a.Items.XgoPtr()
	a.Items.Init(4)
	a.Items.Append(spx.NewValue(7))
	a.Items.Insert(1,"2")
	a.Items.Delete(0)
	a.Items.Set(0,spx.NewValue(1))
	a.Score.Set("a")
	copy:=*a
	copy.Items.XgoClone()
	copy.Items.Set(0,100)
	copy.Items.Append(8)
	copy.Score.Set("b")
	if a.Score.String()!="a"||copy.Score.String()!="b"||a.Items.Len()!=2 || a.Items.At(0).Int()!=1 { return nil }
	if first != a.Items.XgoPtr() || first == copy.Items.XgoPtr() { return nil }
	copy.Items.Clear()
	return first
}

func Values() any {
	v := spx.NewValue("3.5")
	var data = []any{v,"42"}
	x := spx.NewList(data...)
	y := x
	y.Append(3)
	if x.Len()!=2 || y.Len()!=3 || x.IndexOf(42)!=1 { return nil }
	if _,ok:=data[0].(spx.Value); !ok { return nil }
	return x.At(0).XgoNative()
}

func ValueMethods() bool {
	type reader interface {
		Raw() any
		String() string
		Int() int
		Float() float64
		Equal(any) bool
	}
	var v reader = spx.NewValue("7.5")
	if v.Raw()!="7.5" || v.String()!="7.5" || v.Int()!=7 || v.Float()!=7.5 || !v.Equal(spx.NewValue(7.5)) {
		return false
	}
	var missing *spx.Value
	missing.Set(1)
	var empty spx.Value
	var game spx.Game
	// A host result carries a native Value instead of a plain script payload.
	if game.GetTargetProperty("", "").Raw()!=nil { return false }
	items := spx.NewList("05")
	return empty.Raw()==nil && empty.String()=="" && empty.Int()==0 &&
		items.At(0).Equal(spx.NewValue(5))
}

func ValueWatch() any {
	a := new(Actor)
	p := a.Score.XgoPtr()
	a.Score.Set(3)
	a.Score = spx.NewValue(4)
	if p != a.Score.XgoPtr() { return nil }
	return p
}

func Nested() any {
	var l spx.List
	l.Init(spx.NewValue(7))
	if l.At(0).Int() != 0 { return nil }
	return l.At(0).Raw()
}

func Colour() any {
	if spx.HSB(0,100,100) != spx.NewColor("#ff0000") { return nil }
	return spx.NewColor(255).XgoNative()
}
`

func TestValues(t *testing.T) {
	src := mustCompileGo(t, "values.go", valueScript, hostgen.Bindings())
	loaded := rebind(t, src, hostgen.Bindings())
	for _, p := range []*ixgo2.Program{src, loaded} {
		i := newScript(t, p)
		for _, tc := range []struct {
			name string
			want any
		}{
			{"Particles", 7.5},
			{"Values", spx.NewValue("3.5")},
			{"ValueMethods", true},
			{"Nested", spx.NewValue(7)},
			{"Colour", spx.NewColor(255)},
		} {
			t.Run(tc.name, func(t *testing.T) {
				if got := callScript(t, i, tc.name).Interface(); got != tc.want {
					t.Fatalf("got %#v, want %#v", got, tc.want)
				}
			})
		}
		t.Run("Watch", func(t *testing.T) {
			got := callScript(t, i, "Watch").Interface()
			if l, ok := got.(*spx.List); !ok || l.Len() != 2 || l.At(0).Int() != 1 || l.At(1).Int() != 7 {
				t.Fatalf("monitor %v", got)
			}
		})
		t.Run("ValueWatch", func(t *testing.T) {
			got := callScript(t, i, "ValueWatch").Interface()
			if p, ok := got.(*any); !ok || *p != 4 {
				t.Fatalf("scalar pointer %v", got)
			}
		})
	}
}

func TestListExpressions(t *testing.T) {
	const source = `package main

import (
	s "github.com/goplus/spx/v4"
	c "github.com/goplus/spx/v4/pkg/scratchcompat"
)

type other struct{}
func (other) At(i int) s.Value { return s.NewValue(2) }
func unused(a,b s.List) { go a.Set(0,b.At(0)) }

func Run() int {
	a,b:=s.NewList(4, "5", "text"),s.NewList(2)
	if !a.Contains(a.At(0)) || !c.Equal(a.At(1), "5") || c.Equal(a.At(2), "1") { return -1 }
	if a.At(1).Float()!=5 || !c.Equal(a.At(0), "04") { return -2 }
	if (other{}).At(0).Int()!=2 {return -3}
	var threshold float64 = 4
	if !c.Equal(a.At(0), threshold) || c.Compare(threshold, a.At(1))>=0 { return -7 }
	if c.Equal(a.At(1), a.At(2)) { return -8 }
	var wrapped any=s.NewValue(4)
	if !c.Equal(a.At(0), wrapped) { return -9 }
	mutate:=func()string{a.Set(0,7); return "4"}
	if !c.Equal(a.At(0),mutate()) {return -4}
	replace:=func()int{b=s.NewList(9); return 0}
	a.Set(0,b.At(replace()))
	if a.At(0).Int()!=9 {return -5}
	var swap s.Value
	swap.Set(b.At(0))
	a.Set(1,swap)
	swap.Set(1)
	if a.At(1).Int()!=9 {return -6}
	delay:=func(){defer a.Set(0,b.At(0)); b.Set(0,6)}
	delay()
	return a.At(0).Int()
}
`
	p := mustCompile(t, map[string][]byte{"main.xgo": []byte(source)})
	i := newScript(t, p.Code)
	if got := callScript(t, i, "Run").Int(); got != 9 {
		t.Fatalf("list expressions = %d, want 9", got)
	}
}

func TestScriptRuntimeValues(t *testing.T) {
	g := loadClass(t, map[string][]byte{"main.spx": []byte(`
func snapshot() string {
    s := GetInputSessionStatus()
    return string(s.Mode) + "/" + string(s.Phase)
}
func compatible() bool {
    c := HSBA(0, 100, 100, 25)
    return c.X_0 == 1 && c.X_1 == 0 && c.X_2 == 0 && c.X_3 == 0.25 &&
        KeyFromString("A") == KeyA && KeyFromString("no such key") == KeyMax &&
        CharAt("中文", 1) == "文" && LimitPrecision(1.00000000001) == 1 &&
        AllOtherScripts != AllSprites && TimeSinceLevelLoad() >= 0 && SchedNow() == 0
}
println SchedNow
println GetInputSessionStatus()
`)}, `
func Snapshot() string { return stage.snapshot() }
func Compatible() bool { return stage.compatible() }
`)
	if !g.call(t, "Compatible").Bool() {
		t.Fatal("script constants or values differ from SPX")
	}
	check := func(want string) {
		t.Helper()
		if got := g.call(t, "Snapshot").Text(); got != want {
			t.Fatalf("snapshot %q, want %q", got, want)
		}
	}
	check("idle/")
	recording, err := spx.PrepareInputRecording(30)
	if err != nil {
		t.Fatal(err)
	}
	defer recording.Cancel()
	check("recording/prepared")
}

func TestScratchListAlias(t *testing.T) {
	p := mustCompile(t, map[string][]byte{"main.spx": []byte(`
import c "github.com/goplus/spx/v4/pkg/scratchcompat"
var (
    items c.List = c.NewList(4, NewValue(7))
    copyList List
    result int
)
copyList = items
copyList.Set(c.ListIndex(NewValue(1)), 9)
if c.Invalid == Invalid && c.Random == Random && c.All == All {
    result = items.At(0).Int()*10 + items.At(c.Last).Int()
}
items.Delete(c.ListIndex("all"))
`)})
	for _, program := range []*ispx.Program{p, reload(t, p)} {
		g := mustGame(t, program)
		items := g.SPXFieldPtr("items").(*spx.List)
		copyList := g.SPXFieldPtr("copyList").(*spx.List)
		g.MainEntry()
		if got := *g.SPXFieldPtr("result").(*int); got != 97 || items.Len() != 0 || copyList.Len() != 2 {
			t.Fatalf("result=%d, items=%v, copy=%v", got, items, copyList)
		}
	}
}

func TestClassListReads(t *testing.T) {
	g := loadClass(t, map[string][]byte{"main.spx": []byte(`
import "github.com/goplus/spx/v4/pkg/scratchcompat"
var (
	cells List = NewList(7, 9, "7")
	allowed List = NewList(9, "")
	cursor int
)
func matches() bool { return scratchcompat.Equal(cells.At(cursor+2-3), "7") }
func member() bool { return allowed.Contains(cells.At(cursor-1)) }
func indirect(delta int) bool { return allowed.Contains(cells.At(cursor+delta)) }
func replaceCell(n int) { cells.Set(cursor-1,n) }
`)}, `
func Reads()(bool,bool,bool){return stage.matches(),stage.member(),stage.indirect(-1)}
func Replace(n int){stage.replaceCell(n)}
`)
	cursor := g.SPXFieldPtr("cursor").(*int)
	cells, allowed := spx.NewList(7, 9, "7"), spx.NewList(9, "")
	t.Cleanup(spx.ResetRandomSeed)
	check := func(index int) {
		t.Helper()
		*cursor = index + 1
		// The next random draw detects omitted or duplicated list accesses.
		spx.SetRandomSeed(729)
		want := [3]bool{sc.Equal(cells.At(index), "7"), allowed.Contains(cells.At(index)), allowed.Contains(cells.At(index))}
		next := spx.Rand__1(0, 1)
		spx.SetRandomSeed(729)
		got := g.call(t, "Reads").Results()
		for i, v := range want {
			if got[i].Bool() != v {
				t.Fatalf("index %d, read %d: got %v, want %v", index, i, got[i].Bool(), v)
			}
		}
		if n := spx.Rand__1(0, 1); n != next {
			t.Fatalf("index %d changed random stream: got %g, want %g", index, n, next)
		}
	}
	for _, index := range []int{0, 1, 2, 3, 99, -1, int(spx.Last), int(spx.Random)} {
		check(index)
	}
	check(0)
	g.call(t, "Replace", ixgo2.Int(9))
	cells.Set(0, 9)
	check(0)
}

func TestListComparison(t *testing.T) {
	items := []any{1, 0, -1, math.Nextafter(1, 2), "", nil, "1", "A", true, math.NaN(), spx.NewValue(1)}
	if strconv.IntSize == 64 {
		n := int64(1) << 53
		items = append(items, int(n), int(n+1), int(n+2), math.MaxInt)
	}
	for _, text := range []string{"1", "0", "-1", "01", "", "a", "NaN", "1.0", "9007199254740993", "9223372036854775807"} {
		q := strconv.Quote(text)
		g := loadClass(t, map[string][]byte{"main.spx": []byte(`
import "github.com/goplus/spx/v4/pkg/scratchcompat"
var (
	cells List = NewList()
	cursor int
)
func exact() bool { return scratchcompat.Equal(cells.At(cursor), ` + q + `) }
func exactAt(i int) bool { return scratchcompat.Equal(cells.At(i), ` + q + `) }
func legacyAt(i int) bool { return Equal(cells.At(i), ` + q + `) }
func legacy() bool { return Equal(cells.At(cursor), ` + q + `) }
`)}, `
func CompareItem(v any) (bool,bool,bool,bool) {
    stage.cells.Init(v)
    return stage.exact(),stage.exactAt(0),stage.legacy(),stage.legacyAt(0)
}
`)
		for _, v := range items {
			var cells spx.List
			cells.Init(v)
			got := g.call(t, "CompareItem", ixgo2.Any(v)).Results()
			for i, want := range []bool{sc.Equal(cells.At(0), text), spx.Equal(cells.At(0), text)} {
				if got[i*2].Bool() != want || got[i*2+1].Bool() != want {
					t.Fatalf("comparison %d (%T %v, %q): got %v %v want %v", i, v, v, text, got[i*2].Bool(), got[i*2+1].Bool(), want)
				}
			}
		}
	}
}

// A list may store any Go value. Calling Raw twice would expose this method.
type customElement int

func (customElement) Raw() any { panic("unwrapped the list payload twice") }

func TestListReadConsumers(t *testing.T) {
	s := loadClass(t, map[string][]byte{"main.spx": []byte(`
import "fmt"
var (
	items List
	copies List
	saved Value
)
func directInt(i int) int { return items.At(i).Int() }
func directFloat(i int) float64 { return items.At(i).Float() }
func snapshot(i int) Value { return items.At(i) }
func inspectValue(v Value) float64 { return v.Float() }
func throughCall(i int) float64 { return inspectValue(items.At(i)) }
func formatItem(i int) string { return fmt.Sprintf("%T:%v", items.At(i), items.At(i)) }
func copyItem(i int) {
	saved.Set(items.At(i))
	copies.Init(items.At(i), items.At(i).Int(), items.At(i).Float())
}
`)}, `
func Put(items any){stage.items.Init(items.([]any)...)}
func Read(i int)(int,float64,float64,any,any,string){
    stage.copyItem(i)
    return stage.directInt(i),stage.directFloat(i),stage.throughCall(i),stage.snapshot(i).Raw(),stage.saved.Raw(),stage.formatItem(i)
}
`)
	copies := s.SPXFieldPtr("copies").(*spx.List)
	values := []any{nil, true, " --3.75 ", "word", int64(1<<54 + 1), uint64(1 << 63), 3.25, customElement(7), spx.NewValue("8")}
	s.call(t, "Put", ixgo2.Any(values))
	var items spx.List
	items.Init(values...)
	for i := -1; i <= items.Len(); i++ {
		at := items.At(i)
		got := s.call(t, "Read", ixgo2.Int(i)).Results()
		for j, want := range []any{at.Int(), at.Float(), at.Float(), at.Raw(), at.Raw()} {
			if v := got[j].Interface(); !reflect.DeepEqual(v, want) {
				t.Fatalf("read(%d) result %d = %#v, want %#v", i, j, v, want)
			}
		}
		// The script type is spx.Value. Its Go alias names scratch.Value.
		typ, text, _ := strings.Cut(got[5].Text(), ":")
		if !strings.HasSuffix(typ, ".Value") || text != fmt.Sprint(at) {
			t.Fatalf("format(%d) = %q, want a Value displaying %q", i, got[5].Text(), at)
		}
		// Init keeps the Value wrapper, unlike NewList and Append.
		for j, want := range []any{at, at.Int(), at.Float()} {
			if v := copies.At(j).Raw(); !reflect.DeepEqual(v, want) {
				t.Fatalf("copyItem(%d)[%d] = %#v, want %#v", i, j, v, want)
			}
		}
	}
}

func TestClassComparisonRules(t *testing.T) {
	s := loadClass(t, map[string][]byte{"main.spx": []byte(`
import "github.com/goplus/spx/v4/pkg/scratchcompat"
func precise(x,y float64) bool { return scratchcompat.Equal(x,y) }
func legacy(x,y float64) bool { return Equal(x,y) }
func order(x,y float64) int { return scratchcompat.Compare(x,y) }
func oldOrder(x,y float64) int { return Compare(x,y) }
`)}, `
func Check(x float64)(bool,bool,int,int){return stage.precise(x,1),stage.legacy(x,1),stage.order(x,1),stage.oldOrder(x,1)}
`)
	for _, x := range []float64{1, math.Nextafter(1, 2), math.NaN(), math.Inf(-1)} {
		got := s.call(t, "Check", ixgo2.Float(x)).Results()
		for i, want := range []any{sc.Equal(x, 1), spx.Equal(x, 1), sc.Compare(x, 1), spx.Compare(x, 1)} {
			if got[i].Interface() != want {
				t.Errorf("compare %v to 1: result %d = %v, want %v", x, i, got[i].Interface(), want)
			}
		}
	}
}
