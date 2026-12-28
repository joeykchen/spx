/*
 * Copyright (c) 2021-2026 The XGo Authors (xgo.dev). All rights reserved.
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package compiler

import (
	"slices"
	"testing"

	"github.com/goplus/spx/v4/pkg/ispx/internal/hostgen"
	ispx "github.com/goplus/spx/v4/pkg/ispx/runtime"
	ixgo2 "github.com/joeykchen/ixgo2/runtime"
)

// Exercise bindings and type identity here; semantic matrices live in internal/core/scratch.
const scratchCompatSource = `import (
	"github.com/goplus/spx/v4"
	compat "github.com/goplus/spx/v4/pkg/scratchcompat"
)

type UserSprite struct { spx.SpriteImpl }
func (*UserSprite) Main() {}
type CustomSprite struct { UserSprite }
func (*CustomSprite) ResolveCostumeIndex(name string) int { return len(name) }
type customBackdrop struct{}
func (*customBackdrop) ResolveBackdropIndex(name string) int { return len(name) }
func stringify(v interface { String() string }) string { return v.String() }

func main() {
	const all int8 = compat.All
	if all != -3 || compat.Invalid != spx.Invalid || compat.Last != spx.Last || compat.Random != spx.Random {
		panic("list constant exports")
	}
	if compat.PenColorParamFromString("COLOR") != spx.PenHue || compat.KeyFromString("space") != spx.KeySpace {
		panic("compatible constants and parsing")
	}
	var sprite spx.Sprite = &UserSprite{}
	for _, resolver := range []compat.CostumeResolver{&spx.SpriteImpl{}, sprite} {
		if compat.ResolveCostumeIndex(resolver, "3") != 2 || compat.ResolveCostumeIndex(resolver, 3) != 2 {
			panic("native and interpreted costume resolvers")
		}
		if compat.ResolveCostumeIndex(resolver, " 2.5 ") != 2 || compat.ResolveCostumeIndex(resolver, "next costume") != 1 {
			panic("dynamic costume selectors")
		}
	}
	var game spx.Game
	var backdrop compat.BackdropResolver = &game
	if compat.ResolveBackdropIndex(backdrop, "3") != 2 {
		panic("native and interpreted backdrop resolvers")
	}
	var customStage compat.BackdropResolver = &customBackdrop{}
	if compat.ResolveBackdropIndex(customStage, "stage") != 5 {
		panic("custom backdrop resolver")
	}
	var custom spx.Sprite = &CustomSprite{}
	var resolver compat.CostumeResolver = custom
	if compat.ResolveCostumeIndex(resolver, "-1") != 2 {
		panic("string selector must call the interpreted override")
	}
	if compat.ResolveCostumeIndex(resolver, -1) != -2 || compat.ResolveCostumeIndex(resolver, spx.NewValue(-1.0)) != -2 {
		panic("integer selector must call the embedded sprite's numeric resolver")
	}
	if compat.ResolveCostumeIndex(resolver, 1.5) != -1 || compat.ResolveCostumeIndex(resolver, false) != -1 {
		panic("invalid costume selector")
	}
	var nested spx.List
	nested.Init(spx.NewValue(-1.0), spx.NewValue("-1"))
	if compat.ResolveCostumeIndex(resolver, nested.At(0)) != -1 || compat.ResolveCostumeIndex(resolver, nested.At(1)) != -1 {
		panic("costume selector unwrapped a nested value twice")
	}
	if compat.ResolveCostumeIndex(resolver, nested.At(0).Raw()) != -2 || compat.ResolveCostumeIndex(resolver, nested.At(1).Raw()) != 2 {
		panic("native value selectors must preserve numeric and string dispatch")
	}
	pointer := spx.NewValue(-1.0)
	if compat.ResolveCostumeIndex(resolver, &pointer) != -1 {
		panic("costume selector unwrapped a pointer")
	}
	if !spx.Equal(pointer, -1) || spx.Equal(&pointer, -1) {
		panic("comparison lost the distinction between a value and its pointer")
	}
	defer spx.ResetRandomSeed()
	spx.SetRandomSeed(17)
	want := spx.Rand__1(1, 2)
	spx.SetRandomSeed(17)
	if compat.Rand(spx.NewValue("1.0"), 2) != want {
		panic("wrapped random operand and runtime source")
	}
	if compat.CharAt("中文", 1) != "中" {
		panic("character binding")
	}
	number := spx.NewValue("03.5")
	var legacy spx.List = compat.NewList("APPLE", number)
	var items compat.List = legacy
	var valueNumber interface { Float() float64 } = number
	items.Set(compat.Last, number)
	if stringify(&items) != "APPLE 03.5" || valueNumber.Float() != 3.5 || items.At(1).Raw() != "03.5" {
		panic("alias identity and methods")
	}
	numbers := compat.NewList(1, 2)
	letters := spx.NewList("你", "好")
	if numbers.String() != "1 2" || letters.String() != "你好" {
		panic("list contents separators")
	}
	var copied compat.List
	copied.Init([]any{"init", 7}...)
	if copied.String() != "init 7" {
		panic("variadic list initialization")
	}
	copied.InitFrom(&legacy)
	var restored spx.List
	restored.InitFrom(&copied)
	if copied.At(1).Raw() != "03.5" || restored.String() != "APPLE 03.5" {
		panic("InitFrom pointer arguments across aliases")
	}
	if !compat.Equal(number, 3.5) || compat.Compare(items.At(0), "apple") != 0 {
		panic("wrapped operator arguments")
	}
	if compat.Equal(spx.NewValue("116.00000000000001"), 116) || compat.Compare(116.00000000000001, 116) != 1 {
		panic("exact numeric comparison")
	}
	if !compat.Equal("0x10", 16) || compat.Equal("--1", 1) {
		panic("number coercion")
	}
	numberText := compat.NewList(1e-7, "x")
	if spx.NewValue(1e6).String() != "1000000" || numberText.String() != "1e-7 x" {
		panic("Scratch number text")
	}
	if compat.Iround(-1.5) != -1 {
		panic("negative rounding tie")
	}
	if !compat.Equal(spx.NewValue("İ"), "i\u0307") || !compat.Contains("ΟΣ", "οσ") || compat.Compare("😀", "\ue000") != -1 {
		panic("Unicode operator bindings")
	}
	unicodeItems := compat.NewList("İ", "ΟΣ")
	if !unicodeItems.Contains("i") || unicodeItems.IndexOf("οσ") != 1 {
		panic("Unicode list lookup bindings")
	}
	if !spx.Equal("İ", "i") || !spx.Contains("ΟΣ", "οσ") || spx.Compare("😀", "\ue000") != -1 {
		panic("legacy Unicode operator bindings")
	}
	if !compat.Equal(compat.Quotient(0, 0), "NaN") || compat.Div(0, 0) != 0 || compat.FloorMod(-7, 3) != 2 || compat.LimitPrecision(42 + 5e-10) != 42 {
		panic("numeric operator bindings")
	}
	target := &volumeTarget{}
	compat.SetVolume(target, 42)
	if target.volume != 42 {
		panic("set volume binding")
	}
	compat.ChangeVolume(target, 3)
	if target.delta != 3 {
		panic("change volume binding")
	}
	compat.SetSoundEffect(target, spx.SoundPanEffect, 4)
	if target.kind != spx.SoundPanEffect || target.effect != 4 {
		panic("set sound effect binding")
	}
	compat.ChangeSoundEffect(target, spx.SoundPitchEffect, 5)
	if target.kind != spx.SoundPitchEffect || target.delta != 5 {
		panic("change sound effect binding")
	}
	probe := spx.NewValue("probe")
	list := compat.NewList(probe)
	if list.String() != "probe" || stringify(&list) != "probe" || probe.String() != "probe" || stringify(probe) != "probe" {
		panic("static and interface method dispatch")
	}
}

type volumeTarget struct {
	volume float64
	delta  float64
	kind   spx.SoundEffectKind
	effect float64
}

func (t *volumeTarget) SetVolume(volume float64) { t.volume = volume }
func (t *volumeTarget) ChangeVolume(delta float64) { t.delta = delta }
func (t *volumeTarget) SetSoundEffect(kind spx.SoundEffectKind, value float64) {
	t.kind, t.effect = kind, value
}
func (t *volumeTarget) ChangeSoundEffect(kind spx.SoundEffectKind, delta float64) {
	t.kind, t.delta = kind, delta
}
`

func TestScratchCompatScript(t *testing.T) {
	p := mustCompile(t, map[string][]byte{"main.xgo": []byte(scratchCompatSource)})
	for _, program := range []*ispx.Program{p, reload(t, p)} {
		if code, err := program.RunMain(); code != 0 || err != nil {
			t.Fatalf("RunMain = %d,%v", code, err)
		}
	}
}

func TestInterpretedScratchListIndices(t *testing.T) {
	const source = `package main
import (
"github.com/goplus/spx/v4"
"github.com/goplus/spx/v4/pkg/scratchcompat"
)
func Run() string {
 list := scratchcompat.NewList("a", "b")
 index := spx.NewValue(-2)
 list.Delete(scratchcompat.ListIndex(index))
 list.Insert(scratchcompat.ListIndex(-2), "x")
 list.Insert(scratchcompat.ListIndex(999), "x")
 list.Set(scratchcompat.ListIndex("last"), "c")
 return list.String()
}`

	p := mustCompileGo(t, "main.go", source, hostgen.Bindings())
	i := newScript(t, p)
	if got := callScript(t, i, "Run").Text(); got != "ac" {
		t.Fatalf("interpreted list operations = %q, want ac", got)
	}
}

// Substitute only the rendering calls. The selectors go through the actual
// stage, sprite and generated overloads, including after bytecode reload.
func TestScratchBackdropOverloads(t *testing.T) {
	var got []int
	s := loadClass(t, map[string][]byte{
		"main.spx": []byte(`import c "github.com/goplus/spx/v4/pkg/scratchcompat"
func choose() { setBackdrop c.ResolveBackdropIndex(this, "3") }
`),
		"Actor.spx": []byte(`import c "github.com/goplus/spx/v4/pkg/scratchcompat"
func choose() { setBackdropAndWait c.ResolveBackdropIndex(this.Game, "3.5") }
`),
	}, `func Choose() { stage.choose(); stage.Actor.choose() }`, func(b ixgo2.Bindings) {
		for _, name := range []string{"SetBackdrop__2", "SetBackdropAndWait__2"} {
			key := spxPath + ".XgoGame" + name
			if _, ok := b[key].(ixgo2.HostSetter[int]); !ok {
				t.Fatalf("%s has adapter %T, want HostSetter[int]", name, b[key])
			}
			b[key] = ixgo2.HostSetter[int](func(_ any, value int) { got = append(got, value) })
		}
	})
	s.call(t, "Choose")
	if !slices.Equal(got, []int{2, 3}) {
		t.Fatalf("backdrop indices = %v, want [2 3]", got)
	}
}

func TestBuildScratchCompatSelectors(t *testing.T) {
	mustCompile(t, map[string][]byte{
		"main.spx": []byte(`import "github.com/goplus/spx/v4/pkg/scratchcompat"
selector := "next backdrop"
setBackdrop scratchcompat.ResolveBackdropIndex(this, selector)
`),
		"Actor.spx": []byte(`import "github.com/goplus/spx/v4/pkg/scratchcompat"
selector := "2"
setCostume scratchcompat.ResolveCostumeIndex(this, selector)
costumeNumber := costumeIndex + 1
setCostume scratchcompat.ResolveCostumeIndex(this, costumeNumber)
setBackdrop scratchcompat.ResolveBackdropIndex(this.Game, selector)
`),
	})
}
