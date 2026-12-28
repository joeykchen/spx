//go:build cgo && (darwin || linux || windows)

package compiler

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/goplus/spx/v4/internal/interpsession"
	"github.com/goplus/spx/v4/internal/launchpack"
	"github.com/goplus/spx/v4/internal/release"
)

func TestDesktopExtension(t *testing.T) {
	engine, root := os.Getenv("IXGO2_SPX_RUNTIME"), os.Getenv("SPX_ROOT")
	if engine == "" || root == "" {
		t.Skip("set IXGO2_SPX_RUNTIME to the desktop engine and SPX_ROOT to the checkout")
	}
	names, err := launchpack.RuntimeNamesFor(release.DefaultRuntimeLock().RuntimeVersion, runtime.GOOS, runtime.GOARCH)
	if err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(root, "test", "CI")
	fixture := desktopEventProject(t, project)
	sand := os.Getenv("SAND_ROOT")
	tags := "ixgo2_noreflect"
	if sand != "" {
		tags += ",ixgo2_trace"
	}
	buildBridge := func(t *testing.T, pkg string) string {
		t.Helper()
		bridge := filepath.Join(t.TempDir(), names.Bridge)
		build := exec.CommandContext(t.Context(), "go", "build", "-mod=readonly", "-buildmode=c-shared", "-tags", tags, "-o", bridge, pkg)
		if output, err := build.CombinedOutput(); err != nil {
			t.Fatalf("build %s: %v\n%s", pkg, err, output)
		}
		return bridge
	}
	bridge := buildBridge(t, "../../../cmd/ispxnative")
	if sand != "" {
		t.Run("Sand", func(t *testing.T) {
			// A startup render alone does not prove that the event loop runs.
			const tick, render = "tick_particles_1a092697", "render_entire_screen_ae2cb0a6"
			t.Setenv("IXGO2_TRACE_METHODS", tick+" "+render)
			output := runDesktopProject(t, engine, bridge, sand)
			for _, name := range []string{tick, render} {
				n := bytes.Count(output, []byte("IXGO2_DONE "+name))
				t.Logf("%s completed %d times", name, n)
				if n < 3 {
					t.Errorf("expected repeated calls to %s", name)
				}
			}
		})
	}
	if os.Getenv("IXGO2_RUN_EXAMPLES") == "1" {
		t.Run("Examples", func(t *testing.T) { runExamples(t, root, engine, bridge) })
	}
	t.Run("CI", func(t *testing.T) { runDesktopProject(t, engine, bridge, project, "SPX_CI_TEST_OK") })
	t.Run("Published", func(t *testing.T) {
		// The player receives only the published pair and matching resources.
		dir := t.TempDir()
		if err := os.CopyFS(filepath.Join(dir, "assets"), os.DirFS(filepath.Join(project, "assets"))); err != nil {
			t.Fatal(err)
		}
		image := filepath.Join(dir, "program.ixb")
		publish := exec.CommandContext(t.Context(), "go", "run", "-mod=readonly", "../../../cmd/ispx/compiler",
			"-o", image, "-manifest", image+".json", "-runtime-tags", tags, project)
		if output, err := publish.CombinedOutput(); err != nil {
			t.Fatalf("publish: %v\n%s", err, output)
		}
		player := buildBridge(t, "../../../cmd/ispxnative/runtime")
		runDesktopProject(t, engine, player, dir, "SPX_CI_TEST_OK")
	})
	t.Run("Widget", func(t *testing.T) { runWidgetProject(t, root, engine, bridge) })
	t.Run("Callbacks", func(t *testing.T) {
		runDesktopProject(t, engine, bridge, fixture,
			"SPX_MESSAGE_OK", "SPX_ASYNC_OK", "SPX_ACTOR_OK", "SPX_CLONE_OK", "SPX_TOUCH_OK",
			"SPX_GROUP_OK", "SPX_STATE_OK", "SPX_CAPTURE_OK", "SPX_CALLBACK_DONE")
	})
}

func desktopEventProject(t *testing.T, project string) string {
	t.Helper()
	fixture := t.TempDir()
	src := os.DirFS(filepath.Join(project, "assets", "sprites", "Calf"))
	for _, name := range []string{"Mover", "Ball", "Fruit"} {
		if err := os.CopyFS(filepath.Join(fixture, "assets", "sprites", name), src); err != nil {
			t.Fatal(err)
		}
	}
	for name, data := range map[string]string{
		"assets/index.json": `{"map":{"width":480,"height":360},"zorder":["Mover","Ball",
    {"type":"sprites","target":"Fruits","items":[{"x":-80,"y":120},{"x":100,"y":120}]}]}`,
		"main.spx": `var (
    Fruits []*Fruit
    score int = 20
)
func bindTimer() {
    ticks := 0
    onTimer 0.1, => { ticks++ }
    onCond ticks == 2, => { println "SPX_CAPTURE_OK" }
    ticks++
}
bindTimer
`,
		"Fruit.spx": "",
		"Mover.spx": `
onStart => {
    setXYpos -170,0
    wait 0.1
    if Fruits[0].Xpos() == -80 && Fruits[1].Xpos() == 100 { println "SPX_GROUP_OK" }
    broadcastAndWait "actor", Fruits[0]
    broadcastAndWait "deliver",42
    wait 0.1
    broadcast "queued","async"
    setXYpos 0,0
    wait 0.5
    if score == 22 { println "SPX_STATE_OK" }
    println "SPX_CALLBACK_DONE"
    exit 0
}
onTouchStart "Ball", peer => {
    if peer == Ball && peer.Name() == "Ball" { println "SPX_TOUCH_OK" }
}
`,
		"Ball.spx": `
var counter int = 10

onStart => { setXYpos 0,0 }
onMsg (name, data) => {
    if name == "actor" && data == Fruits[0] { println "SPX_ACTOR_OK" }
    if name == "deliver" && data == 42 && counter == 10 && score == 20 {
        counter = 42
        score++
        println "SPX_MESSAGE_OK"
        clone Fruits[0]
    }
    if name == "queued" && data == "async" && !isCloned && counter == 42 { println "SPX_ASYNC_OK" }
}
onCloned data => {
    if data == Fruits[0] && counter == 42 && score == 21 {
        counter = 99
        score++
        println "SPX_CLONE_OK"
    } else {
        println "unexpected clone data, counter, score",data,counter,score
    }
}
`,
	} {
		if err := os.WriteFile(filepath.Join(fixture, name), []byte(data), 0644); err != nil {
			t.Fatal(err)
		}
	}
	return fixture
}

// Append the same probes to a private copy of Dragon. The engine loads the
// original stage, including monitor-1 bound to the Dragon's score.
func runWidgetProject(t *testing.T, root, engine, bridge string) {
	t.Helper()
	src := filepath.Join(root, "tutorial", "02-Dragon")
	dst := t.TempDir()
	if err := os.CopyFS(filepath.Join(dst, "assets"), os.DirFS(filepath.Join(src, "assets"))); err != nil {
		t.Fatal(err)
	}
	files := readProject(t, src)
	// XGo class methods must precede the first event registration.
	dragon := files["Dragon.spx"]
	pos := bytes.Index(dragon, []byte("onStart"))
	if pos < 0 {
		t.Fatal("Dragon.spx has no start handler")
	}
	files["Dragon.spx"] = []byte(string(dragon[:pos]) + widgetSprite + string(dragon[pos:]))
	files["main.spx"] = append(files["main.spx"], widgetStage+`
onStart => {
    problem := probeWidget("monitor-1")
    if problem != "" { println problem } else { println "SPX_WIDGET_OK" }
    exit 0
}
`...)
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dst, name), data, 0644); err != nil {
			t.Fatal(err)
		}
	}
	runDesktopProject(t, engine, bridge, dst, "SPX_WIDGET_OK")
}

func runDesktopProject(t *testing.T, engine, bridge, project string, markers ...string) []byte {
	t.Helper()
	roots := interpsession.Roots{ProjectDir: project, AssetDir: filepath.Join(project, "assets"), SessionDir: t.TempDir()}
	if err := interpsession.PrepareSession(interpsession.SessionConfig{Roots: roots, BridgePath: bridge}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	cmd, err := interpsession.PrepareCommand(ctx, interpsession.CommandConfig{
		Roots: roots, Executable: engine, Env: os.Environ(),
		Args: []string{"--headless", "--fixed-fps", "30", "--quit-after", "180", "--disable-vsync", "--print-fps"},
	})
	if err != nil {
		t.Fatal(err)
	}
	output, err := cmd.CombinedOutput()
	if err != nil || bytes.Contains(output, []byte("[ERROR] [SPX]")) {
		t.Fatalf("run %s (process error %v)\n%s", project, err, output)
	}
	for _, want := range markers {
		if !bytes.Contains(output, []byte(want)) {
			t.Fatalf("missing %s in %s\n%s", want, project, output)
		}
		t.Log(want)
	}
	return output
}

// Exercise each original project with an isolated writable copy. This smoke
// test checks startup and scheduler progress. Dummy rendering cannot certify
// pixel comparisons, so surface those results separately.
func runExamples(t *testing.T, root, engine, bridge string) {
	for _, path := range exampleProjects(t, root) {
		t.Run(filepath.Base(path), func(t *testing.T) {
			tmp := t.TempDir()
			if err := os.CopyFS(tmp, os.DirFS(path)); err != nil {
				t.Fatal(err)
			}
			out := runDesktopProject(t, engine, bridge, tmp)
			if bytes.Contains(out, []byte("PEN_DEMO_FAIL")) {
				if bytes.Contains(out, []byte("rendering/dummy/")) {
					t.Skipf("dummy renderer cannot read pen textures\n%s", out)
				}
				t.Fatalf("pen self-check failed\n%s", out)
			}
		})
	}
}
