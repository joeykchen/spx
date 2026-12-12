package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// UI labels are baked into sprites, so missing chapter art can pass compilation.
func TestCampaignAssets(t *testing.T) {
	type frame struct{ Name, Path string }
	type index struct {
		ZOrder              []string
		Backdrops, Costumes []frame
		Path                string
	}
	read := func(dir string) index {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(dir, "index.json"))
		if err != nil {
			t.Fatal(err)
		}
		var idx index
		if err := json.Unmarshal(data, &idx); err != nil {
			t.Fatal(dir, err)
		}
		return idx
	}
	check := func(name string) {
		t.Helper()
		if info, err := os.Stat(name); err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			t.Errorf("missing or empty asset %s", name)
		}
	}
	base := filepath.Join("..", "assets")
	stage := read(base)
	if len(stage.Backdrops) != len(voyages) {
		t.Fatal("expected one backdrop per chapter")
	}
	for _, bg := range stage.Backdrops {
		check(filepath.Join(base, bg.Path))
	}
	frames := map[string]map[string]bool{}
	for _, sprite := range stage.ZOrder {
		check(filepath.Join("..", sprite+".spx"))
		dir := filepath.Join(base, "sprites", sprite)
		frames[sprite] = map[string]bool{}
		for _, f := range read(dir).Costumes {
			if frames[sprite][f.Name] {
				t.Errorf("%s duplicates %q", sprite, f.Name)
			}
			frames[sprite][f.Name] = true
			check(filepath.Join(dir, f.Path))
		}
	}
	if len(frames["Card"]) != 2*(len(recipes)-1) || len(frames["Port"]) != 5*len(voyages) {
		t.Error("toolbar and chart need a frame for each state")
	}
	for i := range voyages {
		for _, kind := range []string{"brief", "guide", "win", "watch"} {
			if kind == "watch" && i != bay && i != cape {
				continue
			}
			name := fmt.Sprintf("%s%d", kind, i)
			if !frames["Dialog"][name] {
				t.Errorf("missing dialog %s", name)
			}
		}
	}
	for _, list := range [][]Price{fares[:], orders[:]} {
		for _, p := range list {
			if p.shortage != "" && !frames["Hint"][p.shortage] {
				t.Errorf("missing price hint %s", p.shortage)
			}
		}
	}
	sounds, err := os.ReadDir(filepath.Join(base, "sounds"))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range sounds {
		if s.IsDir() {
			dir := filepath.Join(base, "sounds", s.Name())
			check(filepath.Join(dir, read(dir).Path))
		}
	}
}
