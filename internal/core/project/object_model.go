package project

import (
	"fmt"
	"iter"
	"reflect"
	"slices"
)

// ObjectModel binds registered classes to storage on a project. Ordinary
// classes use Go fields. Already mounted objects retain their own identity.
// S is the framework's sprite interface. Keep the operations as package
// functions so exporting a game does not also export generic method bodies.
type ObjectModel[S any] struct {
	Types   map[string]reflect.Type
	mounted map[string]S
	order   []string
	err     error
}

// NewObjectModel records class names once. A project may register the same
// native type repeatedly, but two distinct objects cannot own the same name.
func NewObjectModel[S any](sprites []S) ObjectModel[S] {
	m := ObjectModel[S]{Types: make(map[string]reflect.Type, len(sprites))}
	for _, s := range sprites {
		v := reflect.ValueOf(s)
		if v.Kind() != reflect.Pointer {
			m.err = fmt.Errorf("invalid sprite registration %T", s)
			break
		}
		typ := v.Type().Elem()
		name := typ.Name()
		obj, mounted := any(s).(DynamicSprite[S])
		if mounted {
			if v.IsNil() {
				m.err = fmt.Errorf("nil mounted sprite %T", s)
				break
			}
			name = obj.SPXClassName()
			if name == "" {
				m.err = fmt.Errorf("empty sprite class name for %T", s)
				break
			}
		}
		_, exists := m.mounted[name]
		if prev, ok := m.Types[name]; ok && (mounted || exists || prev != typ) {
			m.err = fmt.Errorf("duplicate sprite registration %q", name)
			break
		}
		if mounted {
			if m.mounted == nil {
				m.mounted = make(map[string]S)
			}
			m.mounted[name] = s
			m.order = append(m.order, name)
		}
		m.Types[name] = typ
	}
	return m
}

// Preview makes a shallow copy for field allocation. Validation must never publish
// new pointers, slices or owners to the live project.
func Preview[S any](m ObjectModel[S], root reflect.Value) (reflect.Value, error) {
	if m.err != nil {
		return reflect.Value{}, m.err
	}
	if !root.CanAddr() {
		return reflect.Value{}, fmt.Errorf("game value is not addressable")
	}
	v := reflect.New(root.Type()).Elem()
	v.Set(root)
	return v, nil
}

// Fields yields mounted objects in registration order and ordinary fields
// in declaration order. Both preparation and loading use the same traversal.
func Fields[S any](m ObjectModel[S], root reflect.Value) iter.Seq2[string, S] {
	return func(yield func(string, S) bool) {
		for _, name := range m.order {
			if !yield(name, m.mounted[name]) {
				return
			}
		}
		for i := range root.NumField() {
			name := root.Type().Field(i).Name
			typ := m.Types[name]
			// A mounted project can hold unrelated wrapper fields and caches.
			if _, owned := m.mounted[name]; owned || m.mounted != nil && typ == nil {
				continue
			}
			field := WritableField(root.Field(i))
			value := field.Addr()
			switch field.Kind() {
			case reflect.Pointer:
				if field.Type().Implements(reflect.TypeFor[S]()) {
					value = reflect.New(field.Type().Elem())
					field.Set(value)
				}
			case reflect.Interface:
				if typ != nil {
					value = reflect.New(typ)
					field.Set(value)
				}
			}
			if typ != nil {
				if sprite, ok := reflect.TypeAssert[S](value); ok && !yield(name, sprite) {
					return
				}
			}
		}
	}
}

// BindOwner resets engine state, preserving the fields of mounted objects.
func BindOwner[S any](sprite S, root reflect.Value, base, owner int) reflect.Value {
	v := reflect.ValueOf(sprite).Elem()
	if _, ok := any(sprite).(DynamicSprite[S]); ok {
		WritableField(v.Field(base)).SetZero()
	} else {
		v.SetZero()
	}
	WritableField(v.Field(owner)).Set(root.Addr())
	return v
}

// CloneMain runs the mounted class hook with the immediate source. Native
// clones keep their ordinary field save and restore around initialization.
func CloneMain[S any](target, source S, run func(func()), native func()) {
	if obj, ok := any(target).(DynamicSprite[S]); ok {
		run(func() { obj.SPXCloneMain(source) })
		return
	}
	native()
}

// ObjectTarget keeps the field index or mount name, never a pointer into
// the preview. Class names a prototype for a single object or a slice.
type ObjectTarget struct {
	Class string
	Type  reflect.Type
	field int
	group string
}

func targetField(root reflect.Value, kind, name string) (int, error) {
	if root.IsValid() {
		if f, ok := root.Type().FieldByName(name); ok && len(f.Index) == 1 {
			return f.Index[0], nil
		}
	}
	return 0, fmt.Errorf("stage %s target %q is not defined", kind, name)
}

// ResolveObject finds the backing field or a previously mounted class.
func ResolveObject[S any](m ObjectModel[S], root reflect.Value, name string) (ObjectTarget, error) {
	if _, mounted := m.mounted[name]; mounted {
		return ObjectTarget{Class: name}, nil
	}
	field, err := targetField(root, "sprite", name)
	return ObjectTarget{field: field}, err
}

// Field returns a single object in the supplied project.
func (t ObjectTarget) Field(root reflect.Value) any {
	v := WritableField(root.Field(t.field))
	if v.Kind() != reflect.Pointer && v.Kind() != reflect.Interface {
		v = v.Addr()
	}
	return v.Interface()
}

// ResolveGroup prefers a declared group over a native slice of the same name.
func ResolveGroup[S any](m ObjectModel[S], root reflect.Value, name string) (ObjectTarget, error) {
	var t ObjectTarget
	if m.mounted != nil && root.CanAddr() {
		if groups, ok := reflect.TypeAssert[DynamicGroups[S]](root.Addr()); ok {
			t.Class = groups.SPXGroupClass(name)
		}
	}
	if t.Class != "" {
		t.group, t.Type = name, m.Types[t.Class]
		if t.Type == nil {
			return t, fmt.Errorf("stage sprites target %q is not defined", name)
		}
		return t, nil
	}
	field, err := targetField(root, "sprites", name)
	if err != nil {
		return t, err
	}
	slice := root.Field(field).Type()
	if slice.Kind() != reflect.Slice {
		return t, fmt.Errorf("stage sprites target %q is not a slice", name)
	}
	typ := slice.Elem()
	if typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	if typ.Kind() != reflect.Struct || !reflect.PointerTo(typ).Implements(reflect.TypeFor[S]()) {
		return t, fmt.Errorf("stage sprites target %q has invalid item type %s", name, slice.Elem())
	}
	return ObjectTarget{Class: typ.Name(), Type: typ, field: field}, nil
}

// AppendGroup constructs each item directly in its final storage and
// publishes the whole group in stage order, including empty groups.
func AppendGroup[S any](t ObjectTarget, root reflect.Value, dst []S, n int, init func(reflect.Value, int) S) []S {
	if t.group != "" {
		start := len(dst)
		for i := range n {
			dst = append(dst, init(reflect.New(t.Type).Elem(), i))
		}
		root.Addr().Interface().(DynamicGroups[S]).SPXSetGroup(t.group, slices.Clip(dst[start:]))
		return dst
	}
	field := WritableField(root.Field(t.field))
	items := reflect.MakeSlice(field.Type(), n, n)
	for i := range n {
		item := items.Index(i)
		if item.Kind() == reflect.Pointer {
			item.Set(reflect.New(t.Type))
			item = item.Elem()
		}
		dst = append(dst, init(item, i))
	}
	field.Set(items)
	return dst
}
