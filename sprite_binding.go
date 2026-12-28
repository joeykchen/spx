package spx

import (
	"fmt"
	"reflect"
	"slices"

	coreproject "github.com/goplus/spx/v4/internal/core/project"
)

// A script host supplies originals through the same entry point as Go
// projects. Their class names and identities need not match their Go types.
type scriptSprite = coreproject.DynamicSprite[Sprite]
type scriptGroups = coreproject.DynamicGroups[Sprite]

var spriteInterfaceType = reflect.TypeFor[Sprite]()

// A binding names either an existing object or a direct Go field. Field
// discovery never copies the Game or writes live storage.
type spriteBinding struct {
	name    string
	typ     reflect.Type
	field   int
	mounted Sprite
}

type stageSprite struct {
	spriteBinding
	seedLayer   bool   // Initialize the layer even if sorting defers the final order.
	scriptGroup string // Empty for a native slice.
	properties  []spriteOverrides
}

func (p *Game) registerSprites(sprites []Sprite) error {
	p.spriteTypes = make(map[string]reflect.Type, len(sprites))
	p.scriptSprites = nil
	for _, sprite := range sprites {
		v := reflect.ValueOf(sprite)
		if v.Kind() != reflect.Pointer || v.Type().Elem().Kind() != reflect.Struct {
			return fmt.Errorf("invalid sprite registration %T", sprite)
		}
		typ := v.Type().Elem()
		name := typ.Name()
		script, mounted := sprite.(scriptSprite)
		if mounted {
			if v.IsNil() {
				return fmt.Errorf("nil mounted sprite %T", sprite)
			}
			name = script.XGoClassName()
		}
		if name == "" {
			return fmt.Errorf("empty sprite class name for %T", sprite)
		}
		if prev := p.spriteTypes[name]; prev != nil && (prev != typ || mounted) {
			return fmt.Errorf("duplicate sprite registration %q", name)
		}
		if mounted {
			p.scriptSprites = append(p.scriptSprites, spriteBinding{name: name, typ: typ, mounted: sprite})
		}
		p.spriteTypes[name] = typ
	}
	return nil
}

func (p *Game) spriteFields(root reflect.Value) ([]spriteBinding, error) {
	if p.spriteErr != nil {
		return nil, p.spriteErr
	}
	if root.Kind() != reflect.Struct || !root.CanAddr() || !root.CanInterface() {
		return nil, fmt.Errorf("game value is not addressable")
	}
	// A script project owns its storage even when it declares no sprites.
	// Only explicit native registrations may bind fields in a mixed game.
	fields := slices.Clip(p.scriptSprites)
	_, dynamic := reflect.TypeAssert[coreproject.DynamicFields](root.Addr())
	scripted := dynamic || len(fields) != 0
	if scripted && len(fields) == len(p.spriteTypes) {
		return fields, nil
	}
	for f := range root.Type().Fields() {
		registered := p.spriteTypes[f.Name]
		if scripted && (registered == nil || reflect.PointerTo(registered).Implements(reflect.TypeFor[scriptSprite]())) {
			continue
		}
		typ := registered
		switch f.Type.Kind() {
		case reflect.Pointer:
			if !f.Type.Implements(spriteInterfaceType) {
				continue
			}
			typ = f.Type.Elem()
		case reflect.Interface:
			if typ == nil {
				continue
			}
			if !reflect.PointerTo(typ).AssignableTo(f.Type) {
				return nil, fmt.Errorf("sprite %q: *%s cannot be assigned to %s", f.Name, typ, f.Type)
			}
		default:
			if typ == nil || !reflect.PointerTo(f.Type).Implements(spriteInterfaceType) {
				continue
			}
			typ = f.Type
		}
		if registered != nil && registered != typ {
			return nil, fmt.Errorf("sprite %q: registered type %s conflicts with field type %s", f.Name, registered, f.Type)
		}
		fields = append(fields, spriteBinding{name: f.Name, typ: typ, field: f.Index[0]})
	}
	return fields, nil
}

func (b spriteBinding) needsConfig(p *Game) bool {
	return p.spriteTypes[b.name] != nil && reflect.PointerTo(b.typ).Implements(spriteInterfaceType)
}

func (b spriteBinding) init(root reflect.Value) Sprite {
	if b.mounted != nil {
		return b.mounted
	}
	f := coreproject.WritableField(root.Field(b.field))
	v := f.Addr()
	if f.Kind() == reflect.Pointer || f.Kind() == reflect.Interface {
		v = reflect.New(b.typ)
		f.Set(v)
	}
	sp, _ := reflect.TypeAssert[Sprite](v)
	return sp
}

// A mounted class owns its original independently of the prototype cache.
// Allocating its Go type would lose the class identity and script storage.
func (prepared *spritePlan) prototype() Sprite {
	if b := prepared.binding; b != nil && b.mounted != nil {
		return b.mounted
	}
	return reflect.New(prepared.typ).Interface().(Sprite)
}

// A native field starts fresh. A mounted original retains its script state.
func (prepared *spritePlan) bindOwner(sprite Sprite, gamer reflect.Value) *SpriteImpl {
	v := reflect.ValueOf(sprite).Elem()
	base := prepared.base(v)
	if prepared.binding != nil && prepared.binding.mounted != nil {
		*base = SpriteImpl{}
	} else {
		v.SetZero()
	}
	coreproject.WritableField(v.Field(spriteOwnerField)).Set(gamer.Addr())
	return base
}

func (s spriteBinding) object(root reflect.Value) (Sprite, bool) {
	if s.mounted != nil {
		return s.mounted, true
	}
	f := coreproject.WritableField(root.Field(s.field))
	if f.Kind() != reflect.Pointer && f.Kind() != reflect.Interface {
		f = f.Addr()
	}
	return reflect.TypeAssert[Sprite](f)
}

func (p *Game) isLiveStageSprite(base *SpriteImpl) bool {
	return base != nil && base.g == p && base.transform() != nil
}

func directStageField(root reflect.Value, kind, name string) (int, error) {
	if root.Kind() == reflect.Struct {
		if f, ok := root.Type().FieldByName(name); ok && len(f.Index) == 1 {
			return f.Index[0], nil
		}
	}
	return 0, fmt.Errorf("stage %s target %q is not defined", kind, name)
}

// Resolve the target before parsing overrides, but report a missing value
// afterwards so malformed properties retain their original error priority.
func (p *Game) bindStageObject(root reflect.Value, name string, plan *projectPlan) (stageSprite, bool, error) {
	if binding := plan.sprites[name].binding; binding != nil {
		return stageSprite{spriteBinding: *binding, seedLayer: binding.mounted != nil}, true, nil
	}
	i, err := directStageField(root, "sprite", name)
	if err != nil {
		return stageSprite{}, false, err
	}
	s := stageSprite{spriteBinding: spriteBinding{field: i}}
	live, ok := s.object(root)
	if !ok {
		return s, false, fmt.Errorf("stage sprite target %q is not a sprite field", name)
	}
	// A lazy prototype cannot stand in for a field. An existing sprite
	// must belong to this game and survive pending field allocations.
	base := spriteOf(live)
	ready := p.isLiveStageSprite(base) && !slices.ContainsFunc(plan.fields, func(f spriteBinding) bool {
		return f.name == name
	})
	if ready {
		s.name = base.name
	}
	return s, ready, nil
}

func scriptGroupClass(root reflect.Value, name string) string {
	if root.CanAddr() {
		if groups, ok := reflect.TypeAssert[scriptGroups](root.Addr()); ok {
			return groups.XGoGroupClass(name)
		}
	}
	return ""
}

// A declared group shadows native storage. Record only its name so application
// publishes through the live receiver without retaining a bound callback.
func (p *Game) bindStageGroup(root reflect.Value, name string) (stageSprite, error) {
	var s stageSprite
	if class := scriptGroupClass(root, name); class != "" {
		s.name, s.typ, s.scriptGroup = class, p.spriteTypes[class], name
		if s.typ == nil {
			return s, fmt.Errorf("stage sprites target %q is not defined", name)
		}
		return s, nil
	}
	i, err := directStageField(root, "sprites", name)
	if err != nil {
		return s, err
	}
	f := root.Field(i)
	if f.Kind() != reflect.Slice {
		return s, fmt.Errorf("stage sprites target %q is not a slice", name)
	}
	typ := f.Type().Elem()
	if typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	if typ.Kind() != reflect.Struct || !reflect.PointerTo(typ).Implements(spriteInterfaceType) {
		return s, fmt.Errorf("stage sprites target %q has invalid item type %s", name, f.Type().Elem())
	}
	s.field, s.name, s.typ = i, typ.Name(), typ
	return s, nil
}

// Initialize value elements in their final slice slots. Publish both kinds
// of group only after all members are ready, including the empty case.
func (s stageSprite) appendGroup(root reflect.Value, dst []Sprite, init func(reflect.Value, spriteOverrides) Sprite) []Sprite {
	if s.scriptGroup != "" {
		items := make([]Sprite, len(s.properties))
		for i, props := range s.properties {
			items[i] = init(reflect.New(s.typ).Elem(), props)
		}
		// Host edits must not reorder the stage's pending startup callbacks.
		dst = append(dst, items...)
		root.Addr().Interface().(scriptGroups).XGoSetGroup(s.scriptGroup, items)
		return dst
	}
	field := coreproject.WritableField(root.Field(s.field))
	items := reflect.MakeSlice(field.Type(), len(s.properties), len(s.properties))
	for i, props := range s.properties {
		item := items.Index(i)
		if item.Kind() == reflect.Pointer {
			item.Set(reflect.New(s.typ))
			item = item.Elem()
		}
		dst = append(dst, init(item, props))
	}
	field.Set(items)
	return dst
}

// Native initialization restores a snapshot. A mounted clone instead
// inherits the immediate parent's script state through the host.
func runCloneMain(target, source Sprite, native func()) {
	if script, ok := target.(scriptSprite); ok {
		runMain(func() { script.XGoCloneMain(source) })
		return
	}
	native()
}
