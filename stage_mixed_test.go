package spx

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	coreproject "github.com/goplus/spx/v4/internal/core/project"
)

type mixedStageGame struct {
	Game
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
func (s *scriptStageSprite) SPXClassName() string { return s.class }
func (*scriptStageSprite) SPXCloneMain(Sprite)    { panic("stage item entered clone lifecycle") }

func (*mixedStageGame) SPXGroupClass(name string) string {
	if name == "Scripted" {
		return "Data"
	}
	return ""
}

func (g *mixedStageGame) SPXSetGroup(name string, sprites []Sprite) {
	if name != "Scripted" {
		panic("native group published through script storage")
	}
	if len(sprites) != cap(sprites) {
		panic("group can append over later stage entries")
	}
	g.scriptItems = sprites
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
		model := coreproject.NewObjectModel([]Sprite{s})
		if _, err := coreproject.Preview(model, reflect.ValueOf(&mixedStageGame{}).Elem()); err == nil {
			t.Errorf("accepted invalid registration %#v", s)
		}
	}
}
