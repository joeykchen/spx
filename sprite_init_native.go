//go:build !spx_interpreter || !js || !wasm

package spx

import (
	"fmt"
	"reflect"
)

// A native field can define an InitFrom method accepting an interface or
// a variadic argument. Bind the unbound method once and ignore its results.
func (l *spriteTypeInfo) inspectInitializer(field reflect.StructField, i int) {
	ptr := reflect.PointerTo(field.Type)
	method, ok := ptr.MethodByName("InitFrom")
	if !ok {
		return
	}
	inputs, variadic := method.Type.NumIn(), method.Type.IsVariadic()
	valid := inputs == 2 || variadic && inputs == 3
	if valid {
		arg := method.Type.In(1)
		if variadic && inputs == 2 {
			arg = arg.Elem()
		}
		valid = ptr.AssignableTo(arg)
	}
	if !valid {
		if l.cloneErr == nil {
			l.cloneErr = fmt.Errorf("sprite %s field %s InitFrom must accept one %s argument", l.typ, field.Name, ptr)
		}
		return
	}
	fn := method.Func
	l.initFields = append(l.initFields, spriteInitField{field: i, init: func(dst, src reflect.Value) { fn.Call([]reflect.Value{dst, src}) }})
}
