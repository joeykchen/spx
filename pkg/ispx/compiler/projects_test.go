package compiler

import (
	"cmp"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/goplus/spx/v4"
	ispx "github.com/goplus/spx/v4/pkg/ispx/runtime"
	ixgo2 "github.com/joeykchen/ixgo2/runtime"
)

func spxRoot() string { return cmp.Or(os.Getenv("SPX_ROOT"), "../../..") }

func readProject(t testing.TB, dir string) map[string][]byte {
	t.Helper()
	files, err := ReadFiles(os.DirFS(dir))
	if err != nil {
		t.Fatalf("read %s: %v", dir, err)
	}
	return files
}

func exampleProjects(t *testing.T, root string) []string {
	t.Helper()
	var projects []string
	for _, dir := range []string{"test", "tutorial"} {
		files, err := filepath.Glob(filepath.Join(root, dir, "*", "main.spx"))
		if err != nil || len(files) == 0 {
			t.Fatalf("no %s projects under %q (%v)", dir, root, err)
		}
		for _, f := range files {
			projects = append(projects, filepath.Dir(f))
		}
	}
	return projects
}

// Exercise both the public entry point and the bytecode loader on original scripts.
func TestOriginalSPXProjects(t *testing.T) {
	dirs := exampleProjects(t, spxRoot())
	if sand := os.Getenv("SAND_ROOT"); sand != "" {
		dirs = append(dirs, sand)
	}
	for _, project := range dirs {
		t.Run(filepath.Base(project), func(t *testing.T) {
			files := readProject(t, project)
			before := make(map[string][32]byte, len(files))
			for name, data := range files {
				before[name] = sha256.Sum256(data)
			}
			p := mustCompile(t, files)
			mustGame(t, p)
			data, err := MarshalBytecode(p)
			if err != nil {
				t.Fatal(err)
			}
			loaded, err := ispx.LoadBytecode(data)
			if err != nil {
				t.Fatal(err)
			}
			mustGame(t, loaded)
			if len(before) != len(files) {
				t.Fatal("project file set changed")
			}
			for name, sum := range before {
				if data, ok := files[name]; !ok || sha256.Sum256(data) != sum {
					t.Errorf("compiler modified %s", name)
				}
			}
		})
	}
}

func TestMixedSourceProject(t *testing.T) {
	files := map[string][]byte{
		"main.spx":          []byte("var count int\n"),
		"Ball.spx":          []byte("onStart => { count = twice(5); say count }\n"),
		"helper.xgo":        []byte("package main\nfunc twice(n int) int { return n*2 }\n"),
		"assets/unused.spx": []byte("invalid nested asset"),
		"unused_test.xgo":   []byte("invalid test"),
	}
	mustCompile(t, files)
	delete(files, "helper.xgo")
	if _, err := Compile(files); err == nil {
		t.Fatal("stale symbol from previous compilation")
	}
	delete(files, "main.spx")
	if _, err := Compile(files); err == nil {
		t.Fatal("compiled without main.spx")
	}
}

func TestReadmeTutorialExamplesMatchSource(t *testing.T) {
	readme, err := os.ReadFile("../../../README.md")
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
			source, err := os.ReadFile("../../../tutorial/" + path)
			if err != nil {
				t.Fatal(err)
			}
			if !examples[normalize(string(source))] {
				t.Errorf("README must include the complete current source of tutorial/%s", path)
			}
		})
	}
}

// The test bridge exposes the original project's entry points and state.
// Both initialization and simulation still run the unmodified XGo methods.
const sandBridge = `package main

var scene *Game
func Setup() any {
	scene = new(Game)
	scene.Main()
	scene.XGo_Init()
	scene.initialise_box_9833803f()
	return any(&scene.particles).(interface{ XgoPtr() any }).XgoPtr()
}
func Tick() { scene.tick_particles_1a092697() }
func State() (int, int, int, int, int, any, string) {
	return scene.i,scene.j,scene.list,scene.x,scene.y,scene.swap.Raw(),scene.swap1.String()
}
`

func compileSand(t testing.TB) *ispx.Program {
	t.Helper()
	// The replay runs without an engine coroutine.
	files := readSand(t)
	files["sand_bridge.xgo"] = []byte(sandBridge)
	p := mustCompile(t, files, WithBindings(disableLoopYield))
	t.Cleanup(spx.ResetRandomSeed)
	return p
}

type sandStage struct {
	tick, state *ixgo2.Func
	cells       *spx.List
}

func mixedSand(t testing.TB, p *ixgo2.Program) sandStage {
	t.Helper()
	inst := newScript(t, p)
	bind := func(name string) *ixgo2.Func { return bindScript(t, inst, name) }
	spx.SetRandomSeed(141421)
	out := sandCall(t, bind("Setup"))
	cells, ok := out.Interface().(*spx.List)
	if !ok || cells.Len() != 6000 {
		t.Fatal("expected 6,000 initialized Sand cells")
	}
	// Independent input RNG keeps SPX's simulation stream intact.
	rng := rand.New(rand.NewSource(271828))
	for row := 1; row < 29; row++ {
		for col := 1; col < 49; col++ {
			cell := 1
			if rng.Intn(10) < 4 {
				cell = 2 + rng.Intn(10)
			}
			cells.Set(row*100+col, cell)
		}
	}
	return sandStage{bind("Tick"), bind("State"), cells}
}

func sandCall(t testing.TB, fn *ixgo2.Func) ixgo2.Value {
	t.Helper()
	out, err := fn.Call()
	for n := 0; err == ixgo2.ErrBudget && n < 50; n++ {
		out, err = fn.Resume()
	}
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestSandTick(t *testing.T) {
	p := compileSand(t)
	t.Run("fresh", func(t *testing.T) { checkSandTrace(t, p.Code) })
	t.Run("relinked", func(t *testing.T) {
		checkSandTrace(t, publishedSand(t, p))
	})
}

func checkSandTrace(t *testing.T, p *ixgo2.Program) {
	g := mixedSand(t, p)
	trace := sha256.New()
	for step := 1; step <= 12; step++ {
		sandCall(t, g.tick)
		state := sandCall(t, g.state).Interface().([]any)
		h := sha256.New()
		fmt.Fprintf(h, "%d %d %d %d %d %v %s\n", state...)
		for j := range g.cells.Len() {
			v := g.cells.At(j).Raw()
			fmt.Fprintf(h, "%T:%v\n", v, v)
		}
		sum := h.Sum(nil)
		trace.Write(sum)
		t.Logf("step=%d digest=%x", step, sum[:8])
	}
	fmt.Fprintf(trace, "next random=%g", spx.Rand__1(0, 1))
	// Reference captured with the original standalone XGo interpreter.
	const want = "66ecd9682672c12c976eb90e1c657b6760dd9270e54a3d1ae00a4e67a7bd49c3"
	if got := fmt.Sprintf("%x", trace.Sum(nil)); got != want {
		t.Fatalf("12-step digest %s, want %s", got, want)
	}
}

func publishedSand(t testing.TB, p *ispx.Program) *ixgo2.Program {
	t.Helper()
	data, err := ixgo2.MarshalEntryPoints(p.Code, "Setup", "Tick", "State")
	if err != nil {
		t.Fatal(err)
	}
	q, err := ispx.LoadBytecode(data, disableLoopYield)
	if err != nil {
		t.Fatal(err)
	}
	for _, fn := range q.Code.ExplainPlan() {
		if fn.FastPath == "scope" {
			return q.Code
		}
	}
	t.Fatal("published Sand lost its procedure exit plan")
	return nil
}

func BenchmarkSandTick(b *testing.B) {
	p := compileSand(b)
	b.Run("fresh", func(b *testing.B) { benchmarkSandTick(b, p.Code) })
	b.Run("published", func(b *testing.B) { benchmarkSandTick(b, publishedSand(b, p)) })
}

func benchmarkSandTick(b *testing.B, p *ixgo2.Program) {
	g := mixedSand(b, p)
	steps := 0
	b.ReportAllocs()
	for b.Loop() {
		if steps > 0 && steps%12 == 0 {
			b.StopTimer()
			g = mixedSand(b, p)
			b.StartTimer()
		}
		sandCall(b, g.tick)
		steps++
	}
}

func readSand(t testing.TB) map[string][]byte {
	t.Helper()
	root := os.Getenv("SAND_ROOT")
	if root == "" {
		t.Skip("set SAND_ROOT to the unpacked Sand project")
	}
	return readProject(t, root)
}

// Recompile an unchanged source snapshot in the same runtime. File I/O,
// engine startup and the first compilation are outside the timed loop.
func BenchmarkSandCompile(b *testing.B) {
	files := readSand(b)
	if _, err := Compile(files); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		_, err := Compile(files)
		if err != nil {
			b.Fatal(err)
		}
	}
}

func TestReadProjectFiles(t *testing.T) {
	files, err := ReadFiles(fstest.MapFS{
		"main.spx":          {Data: []byte("var a int")},
		"Hero.spx":          {Data: []byte("var b int")},
		"helper.xgo":        {Data: []byte("func f() {}")},
		"assets/ignore.spx": {},
		"assets/index.json": {},
		"link.spx":          {Mode: fs.ModeSymlink},
	})
	if err != nil || len(files) != 3 || string(files["main.spx"]) != "var a int" || string(files["Hero.spx"]) != "var b int" || string(files["helper.xgo"]) != "func f() {}" {
		t.Fatal(files, err)
	}
}
