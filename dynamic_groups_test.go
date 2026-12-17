//go:build !js && !packmode

package spx

import (
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/goplus/spbase/mathf"
	coreproject "github.com/goplus/spx/v4/internal/core/project"
	pkgengine "github.com/goplus/spx/v4/pkg/spx/pkg/engine"
)

type groupedTestSprites struct{ pkgengine.ISpriteMgr }

func (groupedTestSprites) SetTextureAtlas(pkgengine.Object, string, mathf.Rect2) {}

type groupedTestResources struct {
	gameTestResMgr
	t *testing.T
}

func (m *groupedTestResources) GetImageSize(path string) mathf.Vec2 {
	f, err := os.Open(filepath.Join("test", "Bananas", "assets", "shared-assets", filepath.Base(path)))
	if err != nil {
		m.t.Fatal(err)
	}
	defer f.Close()
	conf, err := png.DecodeConfig(f)
	if err != nil {
		m.t.Fatal(err)
	}
	return mathf.NewVec2(float64(conf.Width), float64(conf.Height))
}

func (m *groupedTestResources) GetImageLogicalSize(path string) mathf.Vec2 {
	return m.GetImageSize(path)
}

type groupedTestGame struct {
	Game
	items []Sprite
}
type groupedTestSprite struct {
	SpriteImpl
	*groupedTestGame
	class string
}

func (*groupedTestSprite) Main()                  {}
func (s *groupedTestSprite) SPXClassName() string { return s.class }
func (*groupedTestSprite) SPXCloneMain(Sprite)    { panic("stage items are not clones") }
func (*groupedTestGame) SPXGroupClass(name string) string {
	if name == "Bananas" {
		return "Banana"
	}
	return ""
}
func (g *groupedTestGame) SPXSetGroup(name string, sprites []Sprite) {
	if name != "Bananas" {
		panic("unexpected group: " + name)
	}
	g.items = sprites
}

func TestDynamicStageGroup(t *testing.T) {
	// All three classes have the same Go wrapper type. Resolve the declared
	// element class and use the original project's actual item properties.
	files := gameTestFS{}
	var originals []Sprite
	for _, class := range []string{"Banana", "Monkey", "Red"} {
		originals = append(originals, &groupedTestSprite{class: class})
	}
	for _, name := range []string{"index.json", "sprites/Banana/index.json", "sprites/Monkey/index.json", "sprites/Red/index.json"} {
		data, err := os.ReadFile(filepath.Join("test", "Bananas", "assets", name))
		if err != nil {
			t.Fatal(err)
		}
		files[name] = string(data)
	}
	var project coreproject.ProjectConfig
	if err := json.Unmarshal([]byte(files["index.json"]), &project); err != nil {
		t.Fatal(err)
	}
	g := new(groupedTestGame)
	base := setupGameTestRuntime(t, files, g, originals, false)
	pkgengine.ResMgr = &groupedTestResources{t: t}
	pkgengine.SpriteMgr = groupedTestSprites{pkgengine.SpriteMgr}
	rv := reflect.ValueOf(g).Elem()
	plan, err := base.prepareProject(files, &project, rv)
	if err != nil {
		t.Fatal(err)
	}
	if g.items != nil {
		t.Fatal("preparation published live sprites")
	}
	base.applySpriteFields(rv, &plan)
	stage := base.applyStageEntries(rv, &plan)
	if len(stage) != 4 || len(g.items) != 2 || stage[0] != g.items[0] || stage[1] != g.items[1] || stage[2] != originals[1] || stage[3] != originals[2] {
		t.Fatalf("wrong stage order, got %d sprites and %d items", len(stage), len(g.items))
	}
	for i, want := range []int{0, 46} {
		s := g.items[i].(*groupedTestSprite)
		if s == originals[0] || s.class != "Banana" || s.groupedTestGame != g || s.CostumeIndex() != want {
			t.Fatalf("item %d: class %q costume %d, want Banana costume %d", i, s.class, s.CostumeIndex(), want)
		}
	}
}
