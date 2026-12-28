/*
 * Copyright (c) 2021 The XGo Authors (xgo.dev). All rights reserved.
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
	"reflect"

	spxlog "github.com/goplus/spx/v4/internal/base/log"
	coreproject "github.com/goplus/spx/v4/internal/core/project"
	"github.com/goplus/spx/v4/internal/engine"
	"github.com/goplus/spx/v4/internal/engine/platform"
	"github.com/goplus/spx/v4/internal/engine/ui"
)

func (p *Game) applySpriteFields(gamer reflect.Value, plan *projectPlan) {
	for _, field := range plan.fields {
		sprite := field.init(gamer)
		if prepared := plan.sprites[field.name]; prepared.binding != nil {
			p.loadPreparedSprite(sprite, field.name, gamer, &prepared)
		}
	}
}

func (p *Game) applyPreparedStage(g reflect.Value, proj *coreproject.ProjectConfig, generation uint64, plan *projectPlan) {
	p.applyDebugMode(plan.display.Debug)
	p.setupWorldAndWindow(proj)
	p.setupPlatformAndCamera(plan.display)
	p.applyTilemap(plan.tilemap)
	p.setupAudio(proj)
	sprites := p.applyStageEntries(g, plan)
	p.setupStageBootstrap(sprites, proj, g, generation)
}

func (p *Game) applySpritePrototype(name string, gamer reflect.Value, plan *projectPlan) Sprite {
	if sprite := p.spritePrototypes[name]; sprite != nil {
		return sprite
	}
	prepared := plan.sprites[name]
	sprite := prepared.prototype()
	p.loadPreparedSprite(sprite, name, gamer, &prepared)
	return sprite
}

// The plan validates the layout and owner before application allocates live sprites.
func (p *Game) loadPreparedSprite(sprite Sprite, name string, gamer reflect.Value, prepared *spritePlan) {
	base := prepared.bindOwner(sprite, gamer)
	// Paths in config are already normalized by coreproject.LoadSpriteConfig.
	config := &prepared.config
	base.initSpriteCostumes(config, prepared.layout)
	base.spriteState.defaultCostumeIndex = base.costumeIndex
	base.scriptEventBindings.bind(&p.scriptEvents, base)

	base.g, base.name, base.sprite = p, name, sprite
	base.runtimeState.scale = config.Size
	base.spriteState.isVisible = config.Visible
	base.spriteState.isDraggable = config.IsDraggable

	base.components.initComponents(base, config)
	base.initRuntimeProxy()
	p.spritePrototypes[name] = sprite
}

// Display Setup.
func (p *Game) applyDebugMode(enabled bool) {
	p.debugState.Debug = enabled
	if enabled {
		spxlog.SetLevel(spxlog.LevelDebug)
	} else {
		spxlog.SetLevel(spxlog.LevelInfo)
	}
	engine.SetDebugMode(enabled)
}

func (p *Game) setupPlatformAndCamera(display coreproject.DisplaySettings) {
	platformMgr := engine.Managers().PlatformMgr

	layout := coreproject.ResolvePlatformLayout(coreproject.PlatformLayoutInput{
		WindowWidth:       p.displayState.WindowWidth,
		WindowHeight:      p.displayState.WindowHeight,
		WindowScale:       display.WindowScale,
		Fullscreen:        display.Fullscreen,
		IsMobile:          platform.IsMobile(),
		IsWeb:             platform.IsWeb(),
		CurrentWindowSize: platformMgr.GetWindowSize(),
	})
	if layout.Fullscreen {
		platformMgr.SetWindowFullscreen(true)
	}
	p.displayState.WindowScale = layout.WindowScale
	platformMgr.SetWindowSize(layout.WindowWidth, layout.WindowHeight, true)
	platformMgr.SetMaxFps(int64(display.MaxFPS))
	platformMgr.SetStretch(display.StretchMode, layout.ContentWidth, layout.ContentHeight)

	p.camera = &cameraImpl{}
	p.Camera = p.camera
	p.camera.init(p)

	engine.SetWindowScale(layout.WindowScale)
	ui.SetBaseScreenSize(baseScreenWidth, baseScreenHeight)

	p.runtimeState.proxy = engine.NewBackdropProxy(p, p.getCostumePath(), p.getCostumeRenderScale())
	p.applyBackdropLayout()
}

// Stage Items.
func (p *Game) setupAudio(proj *coreproject.ProjectConfig) {
	p.stageSoundObject()
	if proj.Bgm != "" {
		p.Play__1(proj.Bgm, true)
	}
}

func (p *Game) syncPenCanvasToWorld() {
	width := int64(p.displayState.WorldWidth)
	height := int64(p.displayState.WorldHeight)
	p.penCommandBarrier(func() {
		engine.Managers().PenMgr.SetCanvasSize(width, height)
	})
}

// Bootstrap.
func (p *Game) setupStageBootstrap(sprites []Sprite, proj *coreproject.ProjectConfig, g reflect.Value, generation uint64) {
	// Bootstrap hooks may override the initial camera target.
	if proj.Camera != nil && proj.Camera.On != "" {
		p.Camera.Follow__1(proj.Camera.On)
	}
	p.lifecycle.queue(generation, func() {
		p.setupTouchEntries(sprites)
	})
	for _, sprite := range sprites {
		if spr := spriteOf(sprite); spr != nil {
			p.lifecycle.queue(generation, spr.awake)
		}
	}
	p.lifecycle.queue(generation, func() {
		// Start each Main in stage order.
		for _, sprite := range sprites {
			if spr := spriteOf(sprite); spr != nil {
				runMainUntilYield(spr.owner, sprite.Main)
			}
		}
	})
	if loader, ok := reflect.TypeAssert[interface{ OnLoaded() }](g.Addr()); ok {
		p.lifecycle.queue(generation, loader.OnLoaded)
	}
}

func (p *Game) applyStageEntries(gamer reflect.Value, plan *projectPlan) []Sprite {
	sprites := make([]Sprite, 0, len(plan.stage))
	for layer, entry := range plan.stage {
		switch entry.kind {
		case "prototype":
			sp := p.applySpritePrototype(entry.prototype, gamer, plan)
			dest := spriteOf(sp)
			dest.setLayer(layer + firstSpriteLayer)
			p.scene.add(dest)
			sprites = append(sprites, sp)
		case "sprite":
			sp := p.applySpriteObject(gamer, entry.sprite, layer+firstSpriteLayer)
			sprites = append(sprites, sp)
		case "sprites":
			sprites = p.applySpriteGroup(gamer, entry.sprite, plan, sprites)
		case "stageMonitor", "monitor":
			monitor, err := newMonitor(gamer, entry.monitor)
			if err != nil {
				spxlog.Error("Skip monitor %q: %v", entry.monitor.config.Name, err)
				continue
			}
			p.scene.add(monitor)
		case "measure":
			p.scene.add(ui.NewMeasureShape(entry.measure))
		}
	}
	// Expanded groups keep contiguous layers above the pen canvas.
	p.scene.updateRenderLayers()
	return sprites
}

func (p *Game) applySpriteObject(root reflect.Value, s stageSprite, layer int) Sprite {
	sp, ok := s.object(root)
	base := spriteOf(sp)
	if !ok || !p.isLiveStageSprite(base) {
		panic("spx: validated sprite field changed before application")
	}
	applySpriteOverrides(base, s.properties[0])
	if s.seedLayer {
		base.setLayer(layer)
	}
	p.scene.add(base)
	return sp
}

func (p *Game) applySpriteGroup(root reflect.Value, s stageSprite, plan *projectPlan, dst []Sprite) []Sprite {
	var prototype Sprite
	if len(s.properties) != 0 {
		prototype = p.applySpritePrototype(s.name, root, plan)
	}
	return s.appendGroup(root, dst, func(item reflect.Value, props spriteOverrides) Sprite {
		dest, sp := instantiateStageSprite(item, prototype, props)
		p.scene.add(dest)
		return sp
	})
}
