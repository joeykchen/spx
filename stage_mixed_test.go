package spx

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	coreproject "github.com/goplus/spx/v4/internal/core/project"
	"github.com/goplus/spx/v4/internal/engine"
)

type mixedStageGame struct {
	Game
	InterfaceBall     interface{ NotImplementedByBall() }
	nativeStageSprite *nativeStageSprite
	Cache             *nativeStageSprite
	Native            []*nativeStageSprite
	Scripted          []*nativeStageSprite // A declared group shadows this field.
	Data              any                  // Host storage can have the same name as a script class.
	scriptItems       []Sprite
}

type nativeStageSprite struct {
	SpriteImpl
	*mixedStageGame
}

func (*nativeStageSprite) Main() {}

type scriptStageSprite struct {
	SpriteImpl
	*mixedStageGame
	class string
	state *int
}

func (*scriptStageSprite) Main()                  {}
func (s *scriptStageSprite) XGoClassName() string { return s.class }
func (*scriptStageSprite) XGoCloneMain(Sprite)    { panic("stage item entered clone lifecycle") }

func (*mixedStageGame) XGoGroupClass(name string) string {
	if name == "Scripted" {
		return "Data"
	}
	return ""
}

func (g *mixedStageGame) XGoSetGroup(name string, sprites []Sprite) {
	if name != "Scripted" {
		panic("native group published through script storage")
	}
	if len(sprites) != cap(sprites) {
		panic("group can append over later stage entries")
	}
	g.scriptItems = sprites
}

type emptyScriptGame struct {
	Game
	Cache *nativeStageSprite
}

func (*emptyScriptGame) XGoFieldPtr(string) any { return nil }

func TestEmptyScriptProjectKeepsHostStorage(t *testing.T) {
	cache := &nativeStageSprite{}
	g := &emptyScriptGame{Cache: cache}
	root := reflect.ValueOf(g).Elem()
	plan, err := g.prepareProject(gameTestFS{}, &coreproject.ProjectConfig{}, root)
	if err != nil {
		t.Fatal(err)
	}
	g.applySpriteFields(root, &plan)
	if g.Cache != cache {
		t.Fatal("an empty project allocated a host field")
	}
}

// Under -race, copying the whole game during preflight races with the
// atomic write. Only declared fields are part of the load plan.
func TestPrepareProjectIgnoresConcurrentGameState(t *testing.T) {
	g := new(mixedStageGame)
	done := make(chan struct{})
	go func() {
		g.sayBubbleSequence.Add(1)
		close(done)
	}()
	_, err := g.prepareProject(gameTestFS{}, &coreproject.ProjectConfig{}, reflect.ValueOf(g).Elem())
	<-done
	if err != nil {
		t.Fatal(err)
	}
}

func TestMixedStageSprites(t *testing.T) {
	files := gameTestFS{
		"sprites/nativeStageSprite/index.json": testSpriteConfig,
		"sprites/Data/index.json":              testSpriteConfig,
	}
	previous := &nativeStageSprite{}
	state := new(int)
	script := &scriptStageSprite{class: "Data", state: state}
	g := &mixedStageGame{nativeStageSprite: previous, Cache: previous, Data: state}
	base := setupGameTestRuntime(t, files, g, []Sprite{previous, script}, false)
	rv := reflect.ValueOf(g).Elem()
	group := func(target string, items ...any) coreproject.StageShape {
		return coreproject.StageShape{"type": "sprites", "target": target, "items": items}
	}
	stages := []any{
		coreproject.StageShape{"type": "sprite", "target": "nativeStageSprite", "x": 1.0},
		group("Scripted", coreproject.StageShape{"x": 2.0}),
		coreproject.StageShape{"type": "sprite", "target": "Data", "x": 3.0},
		group("Native", coreproject.StageShape{"x": 4.0}),
	}
	for _, target := range []string{"Native", "Scripted"} {
		bad := append(slices.Clone(stages), group(target, 42))
		_, err := base.prepareProject(files, &coreproject.ProjectConfig{Zorder: bad}, rv)
		if err == nil || !strings.Contains(err.Error(), "zorder[4]: stage sprites target") {
			t.Fatalf("wanted the late group error, got %v", err)
		}
	}
	plan, err := base.prepareProject(files, &coreproject.ProjectConfig{Zorder: stages}, rv)
	if err != nil {
		t.Fatal(err)
	}
	if g.nativeStageSprite != previous || g.scriptItems != nil || g.Native != nil || g.Data != state || script.mixedStageGame != nil || len(base.spritePrototypes) != 0 {
		t.Fatal("preparation published live fields, groups or prototypes")
	}
	base.applySpriteFields(rv, &plan)
	stage := base.applyStageEntries(rv, &plan)
	if len(stage) != 4 || len(g.Native) != 1 || len(g.scriptItems) != 1 || !slices.Equal(stage, []Sprite{g.nativeStageSprite, g.scriptItems[0], script, g.Native[0]}) {
		t.Fatal("wrong mixed stage order or group publication")
	}
	if g.nativeStageSprite == previous || g.Cache != previous || g.Scripted != nil || g.Data != state || script.state != state || script.mixedStageGame != g || g.nativeStageSprite.mixedStageGame != g {
		t.Fatal("lost native owner, script identity or host data")
	}
	if base.spritePrototypes["Data"] != script || base.spritePrototypes["nativeStageSprite"] != g.nativeStageSprite || g.scriptItems[0] == script || g.Native[0] == g.nativeStageSprite {
		t.Fatal("stage items must be distinct from their original prototypes")
	}
	for i, s := range stage {
		if got := spriteOf(s).Xpos(); got != float64(i+1) {
			t.Fatalf("sprite %d x=%v", i, got)
		}
	}
	// A host can retain and edit its group after publication. The pending
	// bootstrap must still visit the original stage members in order.
	g.scriptItems[0] = nil
	if stage[1] == nil {
		t.Fatal("publishing the group exposed the stage's bootstrap slice")
	}

	empty := []any{group("Native"), group("Scripted")}
	plan, err = base.prepareProject(files, &coreproject.ProjectConfig{Zorder: empty}, rv)
	if err != nil || len(g.Native) != 1 || len(g.scriptItems) != 1 {
		t.Fatalf("empty group preview changed live storage: %v", err)
	}
	base.applyStageEntries(rv, &plan)
	if g.Native == nil || len(g.Native) != 0 || len(g.scriptItems) != 0 || g.Scripted != nil {
		t.Fatal("empty groups did not replace their previous contents")
	}
}

func TestMixedStageInferredGroupTouchLayers(t *testing.T) {
	files := gameTestFS{
		"sprites/nativeStageSprite/index.json": testSpriteConfig,
		"sprites/Data/index.json":              testSpriteConfig,
	}
	g := new(mixedStageGame)
	base := setupGameTestRuntime(t, files, g, []Sprite{&scriptStageSprite{class: "Data"}}, false)
	setupLayerSorting(t)
	root := reflect.ValueOf(g).Elem()
	prepare := func(entry any) *projectPlan {
		t.Helper()
		plan, err := base.prepareProject(files, &coreproject.ProjectConfig{Zorder: []any{entry}}, root)
		if err != nil {
			t.Fatal(err)
		}
		base.applySystemSettings(&plan)
		return &plan
	}
	group := coreproject.StageShape{"type": "sprites", "target": "Native", "items": []any{coreproject.StageShape{}}}
	plan := prepare(group)
	native, script := base.touchFilters["nativeStageSprite"], base.touchFilters["Data"]
	if native == nil || script == nil || native.Layer == script.Layer {
		t.Fatalf("expected distinct layers before sprite creation, got %v", base.touchFilters)
	}
	base.applySpriteFields(root, plan)
	base.setupTouchEntries(base.applyStageEntries(root, plan))
	if len(base.touchEntries) != 1 || base.touchEntries[0].filter != native {
		t.Fatal("group member did not use its inferred class layer")
	}

	// A cached prototype skips preparation but still needs a layer if used.
	prepare(group)
	if base.touchFilters["nativeStageSprite"] == nil {
		t.Fatal("lost the layer for a group with a cached prototype")
	}

	g.Cache = g.Native[0]
	live := coreproject.StageShape{"type": "sprite", "target": "Cache"}
	prepare(live)
	if base.touchFilters["nativeStageSprite"] == nil || base.touchFilters["Cache"] != nil {
		t.Fatal("a live sprite must use its class name, not its field name")
	}
	cfg := &coreproject.ProjectConfig{Zorder: []any{group, live, "Data"}}
	both, err := base.prepareProject(files, cfg, root)
	if err != nil || !slices.Equal(both.touchClasses, []string{"Data", "nativeStageSprite"}) {
		t.Fatalf("expected one layer per class across all targets, got %v, %v", both.touchClasses, err)
	}
	cfg.Physics, cfg.AutoSetCollisionLayer = true, new(false)
	manual, err := base.prepareProject(files, cfg, root)
	if err != nil || manual.touchClasses != nil {
		t.Fatalf("manual physics prepared automatic layers %v, %v", manual.touchClasses, err)
	}

	group["items"] = []any{}
	prepare(group)
	if base.spriteTypes["nativeStageSprite"] != nil || base.touchFilters["nativeStageSprite"] != nil {
		t.Fatal("inferred group type leaked into the next load")
	}
}

func TestMixedStageDuplicateClass(t *testing.T) {
	const name = "nativeStageSprite"
	files := gameTestFS{"sprites/" + name + "/index.json": testSpriteConfig}
	native := &nativeStageSprite{}
	script := &scriptStageSprite{class: name}
	for scenario, sprites := range map[string][]Sprite{
		"native first":       {native, script},
		"script first":       {script, native},
		"two scripts":        {script, script},
		"third registration": {native, script, native},
	} {
		t.Run(scenario, func(t *testing.T) {
			g := &mixedStageGame{nativeStageSprite: native}
			base := setupGameTestRuntime(t, files, g, sprites, false)
			_, err := base.prepareProject(files, &coreproject.ProjectConfig{}, reflect.ValueOf(g).Elem())
			if err == nil || !strings.Contains(err.Error(), "duplicate sprite") || !strings.Contains(err.Error(), name) {
				t.Fatalf("expected conflicting class registration, got %v", err)
			}
		})
	}
}

func TestMixedStageInvalidRegistration(t *testing.T) {
	for _, s := range []Sprite{nil, (*scriptStageSprite)(nil), &scriptStageSprite{}} {
		g := &mixedStageGame{}
		g.spriteErr = g.registerSprites([]Sprite{s})
		if _, err := g.prepareProject(gameTestFS{}, &coreproject.ProjectConfig{}, reflect.ValueOf(g).Elem()); err == nil {
			t.Errorf("accepted invalid registration %#v", s)
		}
	}
}

type InterfaceBall struct {
	SpriteImpl
	*mixedStageGame
}

func (*InterfaceBall) Main() {}

// The type registration is valid on its own, but cannot initialize this
// native interface. Detect that before a string placement loads a prototype.
func TestNativeStageRejectsIncompatibleInterface(t *testing.T) {
	g := new(mixedStageGame)
	g.spriteErr = g.registerSprites([]Sprite{&InterfaceBall{}})
	files := new(recordingProjectFS)
	_, err := g.prepareProject(files, &coreproject.ProjectConfig{Zorder: []any{"InterfaceBall"}}, reflect.ValueOf(g).Elem())
	if err == nil || !strings.Contains(err.Error(), "InterfaceBall") || !strings.Contains(err.Error(), "cannot be assigned") {
		t.Fatalf("expected interface assignment error, got %v", err)
	}
	if len(files.reads) != 0 || g.InterfaceBall != nil || len(g.spritePrototypes) != 0 {
		t.Fatal("invalid registration read assets or published live state")
	}
}

func TestNativeStageRejectsConflictingRegistration(t *testing.T) {
	for _, root := range []any{
		&struct{ projectTestSprite *conflictingSprite }{},
		&struct{ projectTestSprite conflictingSprite }{},
	} {
		var game Game
		game.spriteErr = game.registerSprites([]Sprite{&projectTestSprite{}})
		fs := new(recordingProjectFS)
		_, err := game.prepareProject(fs, &coreproject.ProjectConfig{}, reflect.ValueOf(root).Elem())
		if err == nil || !strings.Contains(err.Error(), "projectTestSprite") || !strings.Contains(err.Error(), "conflictingSprite") || len(fs.reads) != 0 {
			t.Fatalf("expected a class mismatch before reading assets for %T, got %v, reads %v", root, err, fs.reads)
		}
	}
}

func TestMountedSpriteKeepsOwner(t *testing.T) {
	files := gameTestFS{"sprites/Data/index.json": testSpriteConfig}
	first, second := new(mixedStageGame), new(mixedStageGame)
	sprite := &scriptStageSprite{mixedStageGame: first, class: "Data"}
	for _, g := range []*mixedStageGame{second, first} {
		g.spriteErr = g.registerSprites([]Sprite{sprite})
		_, err := g.prepareProject(files, &coreproject.ProjectConfig{}, reflect.ValueOf(g).Elem())
		if g == first && err != nil {
			t.Fatal(err)
		}
		if g == second && (err == nil || !strings.Contains(err.Error(), "Data")) {
			t.Fatalf("expected to reject the other game's sprite, got %v", err)
		}
		if sprite.mixedStageGame != first {
			t.Fatal("preparation changed sprite ownership")
		}
	}
}

func TestMountedStageShadowsIncompatibleInterface(t *testing.T) {
	g := new(mixedStageGame)
	s := &scriptStageSprite{class: "InterfaceBall"}
	files := gameTestFS{"sprites/InterfaceBall/index.json": testSpriteConfig}
	base := setupGameTestRuntime(t, files, g, []Sprite{s}, false)
	root := reflect.ValueOf(g).Elem()
	plan, err := base.prepareProject(files, &coreproject.ProjectConfig{Zorder: []any{"InterfaceBall"}}, root)
	if err != nil {
		t.Fatal(err)
	}
	base.applySpriteFields(root, &plan)
	stage := base.applyStageEntries(root, &plan)
	if len(stage) != 1 || stage[0] != s || g.InterfaceBall != nil {
		t.Fatal("mounted sprite touched an unrelated host field")
	}
}

func TestMountedPrototypeWithoutCache(t *testing.T) {
	files := gameTestFS{"sprites/Data/index.json": testSpriteConfig}
	state := 42
	script := &scriptStageSprite{class: "Data", state: &state}
	g := new(mixedStageGame)
	base := setupGameTestRuntime(t, files, g, []Sprite{script}, false)
	root := reflect.ValueOf(g).Elem()
	plan, err := base.prepareProject(files, &coreproject.ProjectConfig{Zorder: []any{"Data"}}, root)
	if err != nil {
		t.Fatal(err)
	}
	placed := base.applyStageEntries(root, &plan)
	if len(placed) != 1 || placed[0] != script || base.spritePrototypes["Data"] != script {
		t.Fatal("prototype lost its mounted original")
	}
	if script.class != "Data" || script.state != &state || script.mixedStageGame != g || !base.isLiveStageSprite(&script.SpriteImpl) {
		t.Fatal("prototype lost its script state or game owner")
	}
}

func TestMountedStageTargetUsesRegisteredObject(t *testing.T) {
	for name, mode := range map[string]coreproject.LayerSortMode{"normal": coreproject.LayerSortNone, "vertical": coreproject.LayerSortVertical} {
		t.Run(name, func(t *testing.T) {
			files := gameTestFS{"sprites/Data/index.json": testSpriteConfig}
			script := &scriptStageSprite{class: "Data"}
			g := &mixedStageGame{}
			base := setupGameTestRuntime(t, files, g, []Sprite{script}, false)
			setupLayerSorting(t)
			engine.SetLayerSortMode(mode)
			cfg := coreproject.ProjectConfig{Zorder: []any{coreproject.StageShape{"type": "sprite", "target": "Data", "x": 23.0}}}
			root := reflect.ValueOf(g).Elem()
			plan, err := base.prepareProject(files, &cfg, root)
			if err != nil {
				t.Fatal(err)
			}
			if plan.stage[0].kind != "sprite" {
				t.Fatalf("shape reclassified as %q", plan.stage[0].kind)
			}
			base.applySpriteFields(root, &plan)
			// Object lookup must still find the original without a prototype.
			delete(base.spritePrototypes, "Data")
			placed := base.applyStageEntries(root, &plan)
			if len(placed) != 1 || placed[0] != script || len(base.spritePrototypes) != 0 {
				t.Fatal("object placement looked up or created a prototype")
			}
			if script.runtimeState.layer != firstSpriteLayer || script.Xpos() != 23 {
				t.Fatalf("initial layer = %d, x = %v", script.runtimeState.layer, script.Xpos())
			}
		})
	}
}

func TestStageRejectsUnboundFieldBeforeApplication(t *testing.T) {
	for _, tc := range []struct {
		name  string
		mixed bool
		lazy  bool
	}{
		{"native", false, false},
		{"mixed", true, false},
		{"group_prepared_same_name", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			files := gameTestFS{
				"sprites/Data/index.json":              testSpriteConfig,
				"sprites/nativeStageSprite/index.json": testSpriteConfig,
			}
			cache := &nativeStageSprite{}
			g := &mixedStageGame{Cache: cache, nativeStageSprite: cache}
			var sprites []Sprite
			if tc.mixed {
				sprites = []Sprite{&scriptStageSprite{class: "Data"}}
			}
			base := setupGameTestRuntime(t, files, g, sprites, false)
			if !tc.mixed {
				// A live pointer cannot be placed if field initialization will replace it.
				cache.g = base
				cache.components.initComponents(&cache.SpriteImpl, &coreproject.SpriteConfig{})
			}
			var cfg coreproject.ProjectConfig
			target := "Cache"
			want := "zorder[0]"
			if tc.lazy {
				target = "nativeStageSprite"
				want = "zorder[1]"
				cfg.Zorder = append(cfg.Zorder, coreproject.StageShape{"type": "sprites", "target": "Native", "items": []any{coreproject.StageShape{}}})
			}
			cfg.Zorder = append(cfg.Zorder, coreproject.StageShape{"type": "sprite", "target": target, "x": 23.0})
			_, err := base.prepareProject(files, &cfg, reflect.ValueOf(g).Elem())
			if err == nil || !strings.Contains(err.Error(), want+`: stage sprite target "`+target+`" has no sprite value`) {
				t.Fatalf("unbound field accepted or wrong error: %v", err)
			}
			if g.Cache != cache || g.nativeStageSprite != cache || g.Native != nil || len(base.spritePrototypes) != 0 {
				t.Fatal("preparation changed live fields")
			}
		})
	}
}
