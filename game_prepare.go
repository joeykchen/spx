/*
 * Copyright (c) 2026 The XGo Authors (xgo.dev). All rights reserved.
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

package spx

import (
	"cmp"
	"fmt"
	"maps"
	"math"
	"reflect"
	"slices"

	spxfs "github.com/goplus/spx/v4/fs"
	coreproject "github.com/goplus/spx/v4/internal/core/project"
	"github.com/goplus/spx/v4/internal/core/tilemap"
)

// projectPlan owns parsed input. Preparing it neither changes live game
// fields nor allocates engine objects; applying it consumes the same input.
type projectPlan struct {
	settings     coreproject.SystemSettings
	display      coreproject.DisplaySettings
	fields       []spriteBinding
	sprites      map[string]spritePlan
	stage        []stageEntry
	touchClasses []string
	tilemap      tilemap.LoadResult
}

type spritePlan struct {
	binding *spriteBinding // nil for lazy prototypes.
	*spriteTypeInfo
	preparedSprite
}

type preparedSprite struct {
	config coreproject.SpriteConfig
	layout *coreproject.CostumeLayout
}

type stageEntry struct {
	kind      string
	prototype string
	sprite    stageSprite
	monitor   preparedMonitor
	measure   coreproject.MeasureShape
}

// Include classes inferred from live fields and nonempty groups even when
// their prototypes are cached. A stable order makes layer reuse repeatable.
func (p *Game) collectTouchClasses(stage []stageEntry) []string {
	names := slices.Collect(maps.Keys(p.spriteTypes))
	for i := range stage {
		entry := &stage[i]
		name := entry.prototype
		if len(entry.sprite.properties) != 0 {
			name = entry.sprite.name
		}
		if name != "" && p.spriteTypes[name] == nil {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}

func (p *Game) prepareProject(fs spxfs.Dir, proj *coreproject.ProjectConfig, gamer reflect.Value) (projectPlan, error) {
	if i := slices.Index(proj.Backdrops, nil); i >= 0 {
		return projectPlan{}, fmt.Errorf("project config: backdrops[%d] is null", i)
	}
	settings, err := coreproject.ResolveSystemSettings(proj)
	if err != nil {
		return projectPlan{}, fmt.Errorf("project config: %w", err)
	}
	plan := projectPlan{
		settings: settings,
		display:  coreproject.ResolveDisplaySettings(proj),
		sprites:  make(map[string]spritePlan),
	}
	if gamer.IsValid() {
		plan.fields, err = p.spriteFields(gamer)
		if err != nil {
			return plan, err
		}
		for i, field := range plan.fields {
			if !field.needsConfig(p) {
				continue
			}
			prepared, err := prepareSprite(fs, field.name, field.typ, gamer)
			if err != nil {
				return plan, fmt.Errorf("load sprite %q: %w", field.name, err)
			}
			// prepareSprite checked the slot and its type. An unbound
			// original may join this game, but a live one cannot move.
			if field.mounted != nil {
				owner := reflect.ValueOf(field.mounted).Elem().Field(spriteOwnerField)
				if !owner.IsZero() && !owner.Equal(gamer.Addr().Convert(owner.Type())) {
					return plan, fmt.Errorf("sprite %q belongs to another game", field.name)
				}
			}
			prepared.binding = &plan.fields[i]
			plan.sprites[field.name] = prepared
		}
	}
	plan.tilemap, err = tilemap.Load(fs, proj.TilemapPath)
	if err != nil {
		return plan, fmt.Errorf("load tilemap %q: %w", proj.TilemapPath, err)
	}
	plan.stage, err = p.prepareStageEntries(fs, gamer, proj.Zorder, &plan)
	if err == nil && !settings.PhysicsEnabled {
		plan.touchClasses = p.collectTouchClasses(plan.stage)
	}
	return plan, err
}

func (p *Game) prepareSpritePrototype(fs spxfs.Dir, name string, typ reflect.Type, gamer reflect.Value, plan *projectPlan) error {
	var actual reflect.Type
	if prepared, ok := plan.sprites[name]; ok {
		actual = prepared.typ
	} else if sprite, ok := p.spritePrototypes[name]; ok {
		if spriteOf(sprite) == nil {
			return fmt.Errorf("sprite %q has no valid prototype", name)
		}
		actual = reflect.TypeOf(sprite).Elem()
	} else {
		if typ == nil {
			return fmt.Errorf("sprite %q is not defined", name)
		}
		prepared, err := prepareSprite(fs, name, typ, gamer)
		if err != nil {
			return fmt.Errorf("load sprite %q: %w", name, err)
		}
		plan.sprites[name] = prepared
		return nil
	}
	if typ != nil && actual != typ {
		return fmt.Errorf("sprite %q prototype type %s does not match %s", name, actual, typ)
	}
	return nil
}

func (p *Game) prepareStageEntries(fs spxfs.Dir, gamer reflect.Value, entries []any, plan *projectPlan) ([]stageEntry, error) {
	prepared := make([]stageEntry, len(entries))
	for layer, raw := range entries {
		// Prepare each prototype before parsing the next entry: a later shape
		// error must not hide an earlier missing or invalid sprite config.
		entry, err := p.prepareStageEntry(fs, gamer, raw, plan)
		if err != nil {
			return nil, fmt.Errorf("zorder[%d]: %w", layer, err)
		}
		prepared[layer] = entry
	}
	return prepared, nil
}

func (p *Game) prepareStageEntry(fs spxfs.Dir, gamer reflect.Value, raw any, plan *projectPlan) (stageEntry, error) {
	var entry stageEntry
	if name, ok := raw.(string); ok {
		entry.kind, entry.prototype = "prototype", name
		return entry, p.prepareSpritePrototype(fs, name, p.spriteTypes[name], gamer, plan)
	}
	shape, ok := raw.(coreproject.StageShape)
	if !ok {
		return entry, fmt.Errorf("invalid zorder entry type %T", raw)
	}
	entry.kind, ok = shape["type"].(string)
	if !ok {
		return entry, fmt.Errorf("invalid stage shape type")
	}
	var err error
	switch entry.kind {
	case "sprite", "sprites":
		name, ok := shape["target"].(string)
		if !ok || name == "" {
			return entry, fmt.Errorf("stage shape target must be a non-empty string")
		}
		if entry.kind == "sprite" {
			entry.sprite, err = p.prepareSpriteObject(gamer, name, shape, plan)
			break
		}
		entry.sprite, err = p.prepareSpriteGroup(gamer, name, shape["items"])
		if err != nil || len(entry.sprite.properties) == 0 {
			return entry, err
		}
		target := entry.sprite
		if err = p.prepareSpritePrototype(fs, target.name, target.typ, gamer, plan); err == nil {
			_, err = inspectCloneType(target.typ)
		}
	case "stageMonitor", "monitor":
		entry.monitor, err = prepareMonitor(shape)
	case "measure":
		entry.measure, err = coreproject.ParseMeasureShape(shape)
	default:
		err = fmt.Errorf("unknown shape - %s", entry.kind)
	}
	return entry, err
}

func prepareSprite(fs spxfs.Dir, name string, typ reflect.Type, gamer reflect.Value) (spritePlan, error) {
	config, err := coreproject.LoadSpriteConfig(fs, name)
	if err != nil {
		return spritePlan{}, err
	}
	prepared, err := prepareSpriteConfig(&config)
	if err != nil {
		return spritePlan{}, fmt.Errorf("sprite config %q: %w", name, err)
	}
	layout, err := inspectSpriteType(typ)
	if err != nil {
		return spritePlan{}, err
	}
	if err := layout.validateOwner(gamer.Type()); err != nil {
		return spritePlan{}, err
	}
	if !gamer.CanAddr() {
		return spritePlan{}, fmt.Errorf("sprite %s owner game is not addressable", typ)
	}
	return spritePlan{spriteTypeInfo: layout, preparedSprite: prepared}, nil
}

func prepareSpriteConfig(config *coreproject.SpriteConfig) (preparedSprite, error) {
	layout, err := coreproject.PrepareCostumeLayout(config)
	if err != nil {
		return preparedSprite{}, err
	}
	preparedAnimations, err := prepareFrameAnimations(config.FAnimations, layout)
	if err != nil {
		return preparedSprite{}, err
	}
	preparedConfig := *config
	preparedConfig.FAnimations = preparedAnimations
	return preparedSprite{config: preparedConfig, layout: layout}, nil
}

func prepareFrameAnimations(animations map[string]*coreproject.AniConfig, layout *coreproject.CostumeLayout) (map[string]*coreproject.AniConfig, error) {
	if animations == nil {
		return nil, nil
	}
	prepared := make(map[string]*coreproject.AniConfig, len(animations))
	for _, name := range slices.Sorted(maps.Keys(animations)) {
		animation := animations[name]
		if animation == nil {
			return nil, fmt.Errorf("fAnimations[%q] is null", name)
		}
		frameFrom, err := prepareAnimationFrame(name, "frameFrom", animation.FrameFrom, layout)
		if err != nil {
			return nil, err
		}
		frameTo, err := prepareAnimationFrame(name, "frameTo", animation.FrameTo, layout)
		if err != nil {
			return nil, err
		}

		definition := *animation
		definition.FrameFps = cmp.Or(animation.FrameFps, 25)
		definition.TurnToDuration = cmp.Or(animation.TurnToDuration, 1)
		definition.StepDuration = cmp.Or(animation.StepDuration, 0.01)
		definition.IFrameFrom = frameFrom
		definition.IFrameTo = frameTo
		definition.Speed = 1
		definition.Duration = (math.Abs(float64(frameFrom-frameTo)) + 1) / float64(definition.FrameFps)
		prepared[name] = &definition
	}
	return prepared, nil
}

func prepareAnimationFrame(animation, field string, value any, layout *coreproject.CostumeLayout) (int, error) {
	index, ok := layout.ResolveFrameIndex(value)
	if !ok {
		return 0, fmt.Errorf("fAnimations[%q].%s references missing costume %q", animation, field, value)
	}
	costumeCount := len(layout.Frames)
	if index < 0 || index >= costumeCount {
		return 0, fmt.Errorf("fAnimations[%q].%s index %d is outside %d costumes", animation, field, index, costumeCount)
	}
	return index, nil
}

func (p *Game) prepareSpriteObject(root reflect.Value, name string, shape coreproject.StageShape, plan *projectPlan) (stageSprite, error) {
	s, ready, err := p.bindStageObject(root, name, plan)
	if err != nil {
		return s, err
	}
	props, err := parseSpriteOverrides(shape)
	if err != nil {
		return s, err
	}
	if !ready {
		return s, fmt.Errorf("stage sprite target %q has no sprite value", name)
	}
	s.properties = []spriteOverrides{props}
	return s, nil
}

func (p *Game) prepareSpriteGroup(root reflect.Value, name string, raw any) (stageSprite, error) {
	items, ok := raw.([]any)
	if !ok {
		return stageSprite{}, fmt.Errorf("stage shape items must be an array")
	}
	s, err := p.bindStageGroup(root, name)
	if err != nil {
		return s, err
	}
	s.properties = make([]spriteOverrides, len(items))
	for i, item := range items {
		shape, ok := item.(coreproject.StageShape)
		if !ok {
			return s, fmt.Errorf("stage sprites target %q item[%d] has invalid type %T", name, i, item)
		}
		props, err := parseSpriteOverrides(shape)
		if err != nil {
			return s, fmt.Errorf("stage sprites target %q item[%d]: %w", name, i, err)
		}
		s.properties[i] = props
	}
	return s, nil
}
